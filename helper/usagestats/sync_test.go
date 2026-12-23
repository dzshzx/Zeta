package usagestats

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

func syncEvent(ukey string, ago float64) *Event {
	ev := testEvent(ukey, now()-ago, "s.jsonl", "claude-opus-5", "claude_gpt", 1000)
	ev.OutputTokens = 10
	return ev
}

func syncAddEvent(t *testing.T, ctx *Context, account, ukey string, ago float64) {
	t.Helper()
	mustAddEvent(t, ctx, accountSource(account), syncEvent(ukey, ago))
}

type sent struct{ Events, Readings int }

func syncMessage(t *testing.T, ctx *Context, theirs map[string]int64) (*bytes.Buffer, sent) {
	t.Helper()
	var buf bytes.Buffer
	if err := writeMessage(ctx, newFrameWriter(&buf), theirs, true); err != nil {
		t.Fatal(err)
	}
	var n sent
	for _, line := range strings.Split(syncPlain(t, buf.Bytes()), "\n") {
		switch {
		case strings.HasPrefix(line, `["e",`):
			n.Events++
		case strings.HasPrefix(line, `["r",`):
			n.Readings++
		}
	}
	return &buf, n
}

func syncImport(t *testing.T, ctx *Context, data []byte) *importStats {
	t.Helper()
	stats, _, err := readMessage(ctx, newFrameReader(bytes.NewReader(data)))
	if err != nil {
		t.Fatal(err)
	}
	return stats
}

func syncVector(t *testing.T, ctx *Context) map[string]int64 {
	t.Helper()
	_, vec, err := vector(ctx.DB)
	if err != nil {
		t.Fatal(err)
	}
	return vec
}

func syncPlain(t *testing.T, data []byte) string {
	t.Helper()
	b, err := io.ReadAll(newFrameReader(bytes.NewReader(data)).message())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func syncUkeys(t *testing.T, ctx *Context, account string) string {
	t.Helper()
	var keys []string
	for _, r := range mustQuery(t, ctx, "SELECT ukey FROM events WHERE source=? ORDER BY ukey", account) {
		keys = append(keys, r.Str("ukey"))
	}
	return strings.Join(keys, ",")
}

func TestMessageRoundTrip(t *testing.T) {
	a := newTestContext(t)
	ev := testEvent("m1", 1790000000.123, "proj/s.jsonl", "claude-opus-5", "claude_gpt", 200)
	ev.CachedInputTokens, ev.CacheWrite5mTokens, ev.CacheWrite1hTokens = 1000, 100, 200
	ev.OutputTokens, ev.ReasoningTokens, ev.Agent, ev.Effort = 30, 7, strp("Explore"), strp("high")
	mustAddEvent(t, a, accountSource("agy:agy-a"), ev)
	syncAddEvent(t, a, "agy:work", "m2", 7200)
	syncAddEvent(t, a, targetSourceFor(acctlog.ToolAgy), "m_target", 7200)
	extraEv := testEvent("m_extra", now()-7200, "f", "claude-opus-5", "extra_usage", 500)
	extraEv.Tier = "fast"
	mustAddEvent(t, a, accountSource("agy:agy-a"), extraEv)
	if _, err := a.AddReadingFull("agy:work", "agy", "work", "", "gemini", weekMinutes, 1790000100, 12.5, 0.1, 1790442000, floatp(40)); err != nil {
		t.Fatal(err)
	}
	data, end := syncMessage(t, a, map[string]int64{})
	if end.Events != 3 || end.Readings != 1 {
		t.Fatalf("发出 %d 条请求、%d 条读数，want 3 与 1", end.Events, end.Readings)
	}

	b := newTestContext(t)
	stats := syncImport(t, b, data.Bytes())
	if stats.EventsAdded != 3 || stats.ReadingsAdded != 1 || stats.Received != 4 {
		t.Errorf("导入结果 %+v", stats)
	}
	got := mustQuery(t, b, "SELECT * FROM events WHERE ukey='m1'")[0]
	for col, want := range map[string]any{"ts": 1790000000.123, "file": "proj/s.jsonl", "fresh_input_tokens": int64(200),
		"cached_input_tokens": int64(1000), "cache_write_5m_tokens": int64(100), "cache_write_1h_tokens": int64(200),
		"output_tokens": int64(30), "reasoning_tokens": int64(7), "agent": "Explore", "effort": "high", "limit_id": "claude_gpt"} {
		if got[col] != want {
			t.Errorf("m1.%s = %v，want %v", col, got[col], want)
		}
	}
	if got.IsNull("cost") || got.IsNull("origin") {
		t.Errorf("m1 没有按收方价格表算金额或没记出处: %v", got)
	}
	r := mustQuery(t, b, "SELECT * FROM readings")[0]
	if r.Str("source") != "agy:work" || r.Float("used_percent") != 12.5 || r.Float("step") != 0.1 || r.Float("dropped_from") != 40 {
		t.Errorf("读数 = %v", r)
	}
	if n := count(t, b, "events", "source='@target:agy'"); n != 0 {
		t.Errorf("非账号目标被发了 %d 条", n)
	}
	if n := count(t, b, "events", "ukey='m_extra' AND limit_id='extra_usage'"); n != 1 {
		t.Errorf("extra_usage 请求未全量同步: %d", n)
	}
	again := syncImport(t, b, data.Bytes())
	if again.EventsAdded != 0 || again.ReadingsAdded != 0 || count(t, b, "events", "") != 3 {
		t.Errorf("再收一次: %+v，库里 %d 条", again, count(t, b, "events", ""))
	}
}

func TestMessageSendsOnlyWhatPeerLacks(t *testing.T) {
	a, b := newTestContext(t), newTestContext(t)
	syncAddEvent(t, a, "agy:agy-a", "old", 7200)
	syncAddEvent(t, a, "agy:agy-a", "streaming", 60)
	data, _ := syncMessage(t, a, syncVector(t, b))
	syncImport(t, b, data.Bytes())
	if _, idle := syncMessage(t, a, syncVector(t, b)); idle.Events != 0 || idle.Readings != 0 {
		t.Errorf("对方都有了还发 %+v", idle)
	}
	syncAddEvent(t, a, "agy:agy-a", "new", 30)
	grown := syncEvent("streaming", 60)
	grown.OutputTokens = 500
	mustAddEvent(t, a, accountSource("agy:agy-a"), grown)
	data, end := syncMessage(t, a, syncVector(t, b))
	if plain := syncPlain(t, data.Bytes()); end.Events != 2 || strings.Contains(plain, `"old"`) {
		t.Errorf("增量发了 %d 条:\n%s", end.Events, plain)
	}
	syncImport(t, b, data.Bytes())
	if out := mustQuery(t, b, "SELECT output_tokens FROM events WHERE ukey='streaming'")[0].Int("output_tokens"); out != 500 {
		t.Errorf("补全后的输出 = %d，want 500", out)
	}
	if _, full := syncMessage(t, a, map[string]int64{}); full.Events != 3 {
		t.Errorf("向量为空时应整份 3 条，实际 %d 条", full.Events)
	}
}

func TestMessageInternsRepeatedStrings(t *testing.T) {
	a := newTestContext(t)
	for i := range 50 {
		syncAddEvent(t, a, "agy:agy-a", fmt.Sprintf("m%d", i), 7200)
	}
	data, _ := syncMessage(t, a, map[string]int64{})
	if n := strings.Count(syncPlain(t, data.Bytes()), `"s.jsonl"`); n != 1 {
		t.Errorf("文件名写了 %d 次，want 1", n)
	}
	b := newTestContext(t)
	if stats := syncImport(t, b, data.Bytes()); stats.EventsAdded != 50 {
		t.Errorf("导入 %d 条，want 50", stats.EventsAdded)
	}
}

func TestImportRejectsAndDedupes(t *testing.T) {
	a := newTestContext(t)
	syncAddEvent(t, a, "agy:agy-a", "dup", 7200)
	syncAddEvent(t, a, "agy:agy-a", "fresh", 7200)
	grown := syncEvent("mine", 7200)
	grown.OutputTokens = 900
	mustAddEvent(t, a, accountSource("agy:agy-a"), grown)
	data, _ := syncMessage(t, a, map[string]int64{})

	b := newTestContext(t)
	syncAddEvent(t, b, "agy:agy-b", "dup", 7200)
	syncAddEvent(t, b, "agy:agy-a", "mine", 7200)
	stats := syncImport(t, b, data.Bytes())
	if stats.EventsAdded != 1 || syncUkeys(t, b, "agy:agy-b") != "dup" || syncUkeys(t, b, "agy:agy-a") != "fresh,mine" {
		t.Errorf("导入结果 %+v，agy:agy-b = %q，agy:agy-a = %q", stats, syncUkeys(t, b, "agy:agy-b"), syncUkeys(t, b, "agy:agy-a"))
	}
	if r := mustQuery(t, b, "SELECT output_tokens, origin FROM events WHERE ukey='mine'")[0]; r.Int("output_tokens") != 10 || !r.IsNull("origin") {
		t.Errorf("外来的行改了本机的行: %v", r)
	}
	if _, rest := syncMessage(t, a, syncVector(t, b)); rest.Events != 0 {
		t.Errorf("去重没写入的行下次还要发 %d 条", rest.Events)
	}
	twice := newTestContext(t)
	syncAddEvent(t, twice, "agy:agy-a", "both", 7200)
	syncAddEvent(t, twice, "agy:agy-b", "both", 7200)
	data2, _ := syncMessage(t, twice, map[string]int64{})
	if got := syncImport(t, newTestContext(t), data2.Bytes()); got.EventsAdded != 1 {
		t.Errorf("同一消息两个账号: %+v", got)
	}

	c := newTestContext(t)
	whole := data.Bytes()
	for _, cut := range []int{len(whole) - 4, len(whole) / 2} {
		if _, _, err := readMessage(c, newFrameReader(bytes.NewReader(whole[:cut]))); err == nil || !strings.Contains(err.Error(), "不完整") {
			t.Errorf("截到 %d 字节: err = %v", cut, err)
		}
	}
	if n := count(t, c, "events", ""); n != 0 {
		t.Errorf("不完整的消息写进了 %d 条", n)
	}
	ownA, err := a.DB.instanceID()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DB.setMeta("instance", ownA); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readMessage(c, newFrameReader(bytes.NewReader(whole))); err == nil || !strings.Contains(err.Error(), "库编号相同") {
		t.Errorf("编号相同: err = %v", err)
	}
	if err := c.DB.setMeta("instance", "c"); err != nil {
		t.Fatal(err)
	}

	if err := acctlog.AppendSwitch(a.Args.DataDir, acctlog.SwitchEntry{
		TS: 1790000000, Tool: acctlog.ToolAgy, Account: "agy-a", AccountID: "uuid-1", Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := acctlog.AppendSwitch(c.Args.DataDir, acctlog.SwitchEntry{
		TS: 1790000000, Tool: acctlog.ToolAgy, Account: "agy-a", AccountID: "uuid-2", Action: "switch",
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	data, _ = syncMessage(t, a, map[string]int64{})
	if _, _, err := readMessage(c, newFrameReader(data)); err == nil ||
		!strings.Contains(err.Error(), "账号 agy:agy-a 在两台机器上") ||
		!strings.Contains(err.Error(), "uuid-2") || !strings.Contains(err.Error(), "uuid-1") {
		t.Errorf("账号编号不同: err = %v", err)
	}
	if n := count(t, c, "events", ""); n != 0 {
		t.Errorf("账号编号不同时写进了 %d 条", n)
	}
}

func TestBulkImportMatchesMerge(t *testing.T) {
	sender := newTestContext(t)
	syncAddEvent(t, sender, "agy:agy-a", "grow", 7200)
	early, _ := syncMessage(t, sender, map[string]int64{})
	grow := syncEvent("grow", 7200)
	grow.OutputTokens = 900
	mustAddEvent(t, sender, accountSource("agy:agy-a"), grow)
	for i := range 5 {
		syncAddEvent(t, sender, "agy:agy-a", fmt.Sprintf("m%d", i), 7200)
	}
	syncAddEvent(t, sender, "agy:agy-a", "dup", 7200)
	grown := syncEvent("mine", 7200)
	grown.OutputTokens = 900
	mustAddEvent(t, sender, accountSource("agy:agy-a"), grown)
	data, n := syncMessage(t, sender, map[string]int64{})

	dump := func(ctx *Context) string {
		var rows []string
		for _, r := range mustQuery(t, ctx, "SELECT source, ukey, output_tokens, origin IS NULL AS mine FROM events "+
			"WHERE source != 'agy:pad' ORDER BY ukey") {
			rows = append(rows, fmt.Sprintf("%s:%s:%d:%d", r.Str("source"), r.Str("ukey"), r.Int("output_tokens"), r.Int("mine")))
		}
		return strings.Join(rows, ",")
	}
	run := func(pad int) (string, *importStats) {
		b := newTestContext(t)
		syncImport(t, b, early.Bytes())
		syncAddEvent(t, b, "agy:agy-b", "dup", 7200)
		syncAddEvent(t, b, "agy:agy-a", "mine", 7200)
		for i := range pad {
			syncAddEvent(t, b, "agy:pad", fmt.Sprintf("pad%d", i), 7200)
		}
		stats := syncImport(t, b, data.Bytes())
		if n := count(t, b, "sqlite_master", "tbl_name='events' AND type='index' AND sql IS NOT NULL"); n != int64(len(eventIndexes)) {
			t.Errorf("pad=%d: 导入后 events 有 %d 个索引，want %d", pad, n, len(eventIndexes))
		}
		return dump(b), stats
	}
	want, wantStats := run(n.Events)
	if !strings.Contains(want, "agy:agy-b:dup:10:1") || !strings.Contains(want, "agy:agy-a:mine:10:1") ||
		!strings.Contains(want, "agy:agy-a:grow:900:0") || wantStats.EventsAdded != 6 {
		t.Fatalf("逐批合并: %s %+v", want, wantStats)
	}
	if got, stats := run(0); got != want || stats.EventsAdded != wantStats.EventsAdded {
		t.Errorf("批量写入:\n%s %+v\nwant\n%s %+v", got, stats, want, wantStats)
	}
}

func TestImportIntoFreshDBPricesRowsFirst(t *testing.T) {
	a := newTestContext(t)
	syncAddEvent(t, a, "agy:agy-a", "m1", 7200)
	data, _ := syncMessage(t, a, map[string]int64{})
	for _, offline := range []bool{false, true} {
		args := *a.Args
		args.DataDir, args.Offline = t.TempDir(), offline
		if stats, err := runImport(&args, bytes.NewReader(data.Bytes())); err != nil || stats.EventsAdded != 1 {
			t.Fatalf("offline=%v: %+v %v", offline, stats, err)
		}
		db, err := openDB(args.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		n, err := db.Scalar("SELECT COUNT(*) FROM events WHERE cost IS NOT NULL")
		withPriceID, pidErr := db.Scalar("SELECT COUNT(*) FROM events WHERE price_id IS NOT NULL")
		db.Close()
		if err != nil || toInt(n) != 1 {
			t.Errorf("offline=%v: 有金额的请求 %v 条，want 1（%v）", offline, n, err)
		}
		if pidErr != nil || toInt(withPriceID) != 0 {
			t.Errorf("offline=%v: 内建单价不应写 DB price_id，实际 %v（%v）", offline, withPriceID, pidErr)
		}
	}
}

type fakePeers struct {
	peers map[string]*Context
	calls []string
	down  map[string]bool
}

func (f *fakePeers) install(t *testing.T) {
	saved := remoteRun
	t.Cleanup(func() { remoteRun = saved })
	remoteRun = func(_ *Args, host string, args []string, session func(io.WriteCloser, io.Reader) error) error {
		f.calls = append(f.calls, host)
		if f.down[host] {
			return &unreachableError{msg: "ssh: connect to host " + host + ": No route to host"}
		}
		if !slices.Equal(args, []string{"usage", "peer"}) {
			return errors.New("sync 只该调用 usage peer")
		}
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		done := make(chan error, 1)
		go func() {
			err := servePeer(f.peers[host], inR, outW)
			outW.CloseWithError(err)
			inR.CloseWithError(err)
			done <- err
		}()
		err := session(inW, outR)
		inW.Close()
		outR.Close()
		if remote := <-done; err == nil {
			err = remote
		}
		return err
	}
}

func syncMust(t *testing.T, ctx *Context, host string) *peerSync {
	t.Helper()
	p, err := syncPeer(ctx, host)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSyncAccumulatesAcrossThreeMachines(t *testing.T) {
	a, b, c := newTestContext(t), newTestContext(t), newTestContext(t)
	syncAddEvent(t, a, "agy:agy-a", "from_a", 7200)
	syncAddEvent(t, b, "agy:work", "from_b", 7200)
	syncAddEvent(t, c, "agy:agy-b", "from_c", 7200)
	f := &fakePeers{peers: map[string]*Context{"a": a, "b": b, "c": c}}
	f.install(t)

	if p := syncMust(t, a, "b"); p.Pulled.EventsAdded != 1 || p.Pushed.EventsAdded != 1 {
		t.Errorf("A↔B: 拉 %+v 推 %+v", p.Pulled, p.Pushed)
	}
	if p := syncMust(t, a, "b"); p.Pulled.Received != 0 || p.Pushed.Received != 0 {
		t.Errorf("紧接着再同步还传了 拉 %d 行、推 %d 行", p.Pulled.Received, p.Pushed.Received)
	}
	syncMust(t, c, "b")
	syncMust(t, a, "b")
	for name, ctx := range map[string]*Context{"A": a, "B": b, "C": c} {
		got := syncUkeys(t, ctx, "agy:agy-a") + "|" + syncUkeys(t, ctx, "agy:agy-b") + "|" + syncUkeys(t, ctx, "agy:work")
		if got != "from_a|from_c|from_b" {
			t.Errorf("%s 上的请求 = %q", name, got)
		}
	}
	if p := syncMust(t, a, "c"); p.Pulled.Received != 0 || p.Pushed.Received != 0 {
		t.Errorf("A、C 第一次直连就传了 拉 %d 行、推 %d 行", p.Pulled.Received, p.Pushed.Received)
	}
}

func TestSyncRecoversFromRebuildAndRestore(t *testing.T) {
	a, b := newTestContext(t), newTestContext(t)
	syncAddEvent(t, a, "agy:agy-a", "m1", 7200)
	syncAddEvent(t, a, "agy:agy-a", "m2", 7200)
	f := &fakePeers{peers: map[string]*Context{"b": b}}
	f.install(t)
	syncMust(t, a, "b")

	rebuilt := newTestContext(t)
	f.peers["b"] = rebuilt
	if p := syncMust(t, a, "b"); p.Pushed.EventsAdded != 2 {
		t.Errorf("推给重建的库: %+v", p.Pushed)
	}

	if _, err := a.DB.Exec("DELETE FROM events WHERE ukey='m2'"); err != nil {
		t.Fatal(err)
	}
	if p := syncMust(t, a, "b"); p.Pulled.EventsAdded != 1 {
		t.Errorf("恢复备份后没从对端拿回 m2: %+v", p.Pulled)
	}
	if r := mustQuery(t, a, "SELECT origin FROM events WHERE ukey='m2'"); len(r) != 1 || !r[0].IsNull("origin") {
		t.Errorf("拿回的 m2 应按本机的行收下: %v", r)
	}
	syncAddEvent(t, a, "agy:agy-a", "m3", 60)
	syncMust(t, a, "b")
	if got := syncUkeys(t, rebuilt, "agy:agy-a"); got != "m1,m2,m3" {
		t.Errorf("恢复备份后新写的行没传过去: 对端 = %q", got)
	}
}

func TestAutoSyncRespectsInterval(t *testing.T) {
	a, b := newTestContext(t), newTestContext(t)
	syncAddEvent(t, b, "agy:agy-a", "from_b", 7200)
	f := &fakePeers{peers: map[string]*Context{"b": b}, down: map[string]bool{"phone": true}}
	f.install(t)
	writeJSONL(t, a.Args.ConfigPath, obj{"peers": []string{"b", "phone"}, "auto_sync_minutes": 30})

	if err := autoSync(a); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls, ";"); got != "b;phone" {
		t.Errorf("第一次连了 %q", got)
	}
	if len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], "同步 phone：连不上") {
		t.Errorf("警告 = %v", a.Warnings)
	}
	if syncUkeys(t, a, "agy:agy-a") != "from_b" {
		t.Error("自动同步没有拉回对端的请求")
	}
	f.calls = nil
	if err := autoSync(a); err != nil || len(f.calls) != 0 {
		t.Errorf("30 分钟内再跑不该连任何对端，实际 %q %v", f.calls, err)
	}
	saved := now
	t.Cleanup(func() { now = saved })
	later := saved() + 31*60
	now = func() float64 { return later }
	if err := autoSync(a); err != nil || strings.Join(f.calls, ";") != "b;phone" {
		t.Errorf("过了间隔应再连 b 与 phone，实际 %q %v", f.calls, err)
	}
	writeJSONL(t, a.Args.ConfigPath, obj{"peers": []string{"b"}, "auto_sync_minutes": 0})
	f.calls = nil
	now = func() float64 { return later + 3600 }
	if err := autoSync(a); err != nil || len(f.calls) != 0 {
		t.Errorf("auto_sync_minutes=0 时仍连了对端: %v %v", f.calls, err)
	}
}

func TestSyncCommandExitCodes(t *testing.T) {
	a, b := newTestContext(t), newTestContext(t)
	f := &fakePeers{peers: map[string]*Context{"b": b}, down: map[string]bool{"phone": true}}
	f.install(t)
	writeJSONL(t, a.Args.ConfigPath, obj{"peers": []string{"b", "phone"}})
	writeFile(t, filepath.Join(a.Args.AgyHome, "brain", "44444444-4444-4444-8444-444444444444", ".system_generated", "logs", "transcript.jsonl"),
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+isoOf(now()-3600)+`","model":"gemini-4-neon","input_tokens":1000,"cache_read_tokens":0,"output_tokens":100}`+"\n")
	if err := a.DB.Close(); err != nil {
		t.Fatal(err)
	}
	base := append(cliPathArgs(a), "--text")
	var stdout, stderr bytes.Buffer
	if code := run(append([]string{"sync"}, base...), &stdout, &stderr); code != 0 {
		t.Fatalf("退出码 %d：%s%s", code, stdout.String(), stderr.String())
	}
	if out := stdout.String(); !strings.Contains(out, "b：拉回请求 0 条、读数 0 条；推送请求 1 条") || !strings.Contains(out, "phone：没有同步完") {
		t.Errorf("输出:\n%s", out)
	}
	saved := remoteRun
	remoteRun = func(*Args, string, []string, func(io.WriteCloser, io.Reader) error) error {
		return errors.New("对端 zeta-helper usage peer 失败（exit status 1）：zeta-helper usage: database is locked")
	}
	defer func() { remoteRun = saved }()
	stdout.Reset()
	if code := run(append([]string{"sync", "b"}, base...), &stdout, &stderr); code != 1 {
		t.Errorf("对端报错时退出码 %d，want 1\n%s", code, stdout.String())
	}
}

func TestDefaultRemoteCommandRespectsZetaNameAndOverrides(t *testing.T) {
	t.Setenv("AGENT_USAGE_REMOTE_COMMAND", "")
	t.Setenv("ZETA_NAME", "")
	if got := defaultArgs().RemoteCommand; got != "~/.cache/zeta/bin/zeta-helper" {
		t.Errorf("默认 RemoteCommand = %q，期望 ~/.cache/zeta/bin/zeta-helper", got)
	}
	t.Setenv("ZETA_NAME", "zeta-dev")
	if got := defaultArgs().RemoteCommand; got != "~/.cache/zeta-dev/bin/zeta-helper" {
		t.Errorf("ZETA_NAME=zeta-dev 时 RemoteCommand = %q，期望 ~/.cache/zeta-dev/bin/zeta-helper", got)
	}
	t.Setenv("AGENT_USAGE_REMOTE_COMMAND", "/opt/bin/zeta-helper")
	if got := defaultArgs().RemoteCommand; got != "/opt/bin/zeta-helper" {
		t.Errorf("环境变量覆写 RemoteCommand = %q，期望 /opt/bin/zeta-helper", got)
	}
	var stdout, stderr bytes.Buffer
	args, code := parseArgs([]string{"sync", "--remote-command", "/cli/zeta-helper", "b"}, &stdout, &stderr)
	if code != 0 || args == nil || args.RemoteCommand != "/cli/zeta-helper" {
		t.Errorf("--remote-command 覆写失败: args=%+v code=%d stderr=%s", args, code, stderr.String())
	}
}

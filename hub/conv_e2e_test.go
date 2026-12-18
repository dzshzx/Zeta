package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func TestConversationThroughCore(t *testing.T) {
	e := newE2E(t, `{"title":"假 Claude 起的标题","steps":[{"thinking":"想一想"},{"text":"你好，我是按剧本回话的假 Claude","chunk":4,"delay":5}]}
{"steps":[{"tool":"Bash","input":{"command":"ls","description":"列出文件"},"result":"a.txt","ask":true},{"text":"有一个 a.txt"}]}
{"steps":[{"text":"慢慢说","chunk":2,"delay":200},{"pause":20000}]}
{"steps":[{"text":"收到插话"}]}
{"steps":[{"pause":20000}]}
{"steps":[{"text":"重连后继续"}]}
`)
	h := e.hub

	convID := h.NewChat()
	e.until(t, "打开新对话", func() bool { c := h.Conv(convID); return c != nil && !c.Opening })
	c := h.Conv(convID)
	if c.Conv == nil || c.Problem != nil || c.CwdProblem != nil {
		t.Fatalf("打开：%+v", c)
	}
	e.record("open")

	e.send(t, "你好，介绍一下自己")
	e.until(t, "第一轮答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	e.until(t, "起好标题", func() bool { return e.state.Title == "假 Claude 起的标题" })
	if got := e.texts(); !slices.Equal(got, []string{"user:你好，介绍一下自己", "work:", "answer:你好，我是按剧本回话的假 Claude"}) {
		t.Fatalf("条目：%v", got)
	}
	if steps := e.shown[1].Steps; len(steps) != 1 || steps[0].Kind != items.Thinking || steps[0].Text != "想一想" {
		t.Fatalf("思考步骤：%v", steps)
	}
	if e.state.Busy || !e.state.Process || e.state.Session == "" || e.state.Usage.Model == "" {
		t.Fatalf("状态：%+v", e.state)
	}
	e.record("turn")

	e.send(t, "看看有什么文件")
	e.until(t, "工具确认", func() bool {
		return len(e.state.Prompts) == 1 && len(e.shown) > 0 && e.shown[len(e.shown)-1].Kind == items.Work
	})
	p := e.state.Prompts[0]
	if p.Kind != prompt.KindPermission || p.ToolName != "Bash" || len(p.SuggestionLines) == 0 {
		t.Fatalf("确认：%+v", p)
	}
	e.record("permission")
	e.do(t, func(conv *chat.Conversation) error {
		return conv.Answer(e.ctx(), p.RequestID, prompt.Reply{Kind: prompt.ReplyAllow})
	})
	e.until(t, "确认以后答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	if got := e.texts(); got[len(got)-1] != "answer:有一个 a.txt" {
		t.Fatalf("确认以后的条目：%v", got)
	}
	e.record("permission-answered")

	e.send(t, "说慢点")
	e.until(t, "开始回答", func() bool { return e.state.Busy && strings.HasPrefix(e.last(), "answer:慢") })
	e.send(t, "先说重点")
	e.until(t, "排队", func() bool { return len(e.state.Queued) == 1 })
	if e.state.Queued[0].Text != "先说重点" {
		t.Fatalf("排队的：%+v", e.state.Queued)
	}
	e.record("queued")
	e.do(t, func(conv *chat.Conversation) error { return conv.Steer(e.ctx()) })
	e.until(t, "插话的那条答完", func() bool { return e.last() == "answer:收到插话" && !e.state.Busy })
	if len(e.state.Queued) != 0 {
		t.Fatalf("插话以后还排着：%+v", e.state.Queued)
	}
	e.record("steered")

	e.send(t, "等一下")
	e.until(t, "开始", func() bool { return e.state.Busy && e.scenarioTurn(t) == 5 })
	e.turns = nil
	e.do(t, func(conv *chat.Conversation) error { return conv.Interrupt(e.ctx()) })
	e.until(t, "停下", func() bool { return e.finished(t, chat.OutcomeStopped) })
	e.record("stopped")

	session, before := e.state.Session, e.texts()
	pid := e.hostedPid(t)
	dialed := e.server.Dialed()
	e.server.DropAll()
	e.until(t, "看到断线", func() bool { return h.ConvLinkProblem(convID) != "" })
	e.until(t, "重连以后重新打开", func() bool { return e.reopened(2) })
	if e.fulls != 1 {
		t.Fatalf("重连未变化应跳过 conv.items（期望 fulls=1，实际 %d）", e.fulls)
	}
	if e.server.Dialed() <= dialed {
		t.Fatal("断线以后没有重新连 SSH")
	}
	if e.state.Session != session || !slices.Equal(e.texts(), before) {
		t.Fatalf("重新打开后：会话 %s（原来 %s），条目 %v", e.state.Session, session, e.texts())
	}
	e.record("reopened")
	e.recordColdOpen(t, "history", session, len(before))
	e.turn(t, "重连后继续问", "重连后继续")
	if got := e.hostedPid(t); got != pid {
		t.Fatalf("托管进程换了（%d → %d）：不是接回原来的那个", pid, got)
	}

	e.do(t, func(conv *chat.Conversation) error { return conv.End(e.ctx()) })
	e.until(t, "进程结束", func() bool { return !e.state.Process })
	h.CloseChat()
	e.flush(t)
	if os.Getenv("ZETA_RECORD_DIR") == "" {
		e.verifyRecorded(t)
	}
}

type e2e struct {
	hub        *Hub
	server     *sshtest.Server
	posts      chan func()
	another    func(t *testing.T) *Hub
	anotherTee func(t *testing.T, tee func([]byte)) *Hub

	conv      *chat.Conversation
	itemSeq   uint64
	turnSeq   uint64
	state     chat.State
	connected bool
	connRev   uint64
	shown     []items.Item
	turns     []chat.Turn
	fulls     int

	mu       sync.Mutex
	lines    []string
	recorded map[string][]string
}

func newE2E(t *testing.T, scenario string) *e2e {
	t.Helper()
	if testing.Short() {
		t.Skip("hub SSH/fake-claude e2e tests run only in full gate")
	}
	program := hubtest.LoadProgram(t, hostlink.ZetaHelper)
	key := sshtest.NewKey(t)
	server := sshtest.Start(t, sshtest.ShortHome(t), key.PublicKey())
	hubtest.InstallFakeClaude(t, "../tools/fake-claude/fake-claude.sh", server.Home, scenario)
	x := sshlink.Host{ID: "r-e2e", Target: "zeta@127.0.0.1:" + strconv.Itoa(server.Port), Home: server.Home,
		DefaultCwd: server.Home, HostKey: sshlink.EncodeHostKey(server.HostKey.PublicKey())}
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetHosts([]sshlink.Host{x}); err != nil {
		t.Fatal(err)
	}
	e := &e2e{server: server, posts: make(chan func(), 1000), recorded: map[string][]string{}}
	devices := &teeDevices{Devices: &host.Devices{Links: sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute), Helper: program},
		tee: e.received}
	run, post := func(f func()) { go f() }, func(f func()) { e.posts <- f }
	e.hub = New(s, Ports{Conn: devices, Files: devices}, run, post)
	e.anotherTee = func(t *testing.T, tee func([]byte)) *Hub {
		s, err := settings.Load(t.TempDir())
		if err == nil {
			err = s.SetHosts([]sshlink.Host{x})
		}
		if err != nil {
			t.Fatal(err)
		}
		other := &host.Devices{Links: sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute), Helper: program}
		if tee != nil {
			wrapped := &teeDevices{Devices: other, tee: tee}
			return New(s, Ports{Conn: wrapped, Files: wrapped}, run, post)
		}
		return New(s, Ports{Conn: other, Files: other}, run, post)
	}
	e.another = func(t *testing.T) *Hub { return e.anotherTee(t, nil) }
	t.Cleanup(func() { hubtest.StopCore(server.Home) })
	return e
}

type teeDevices struct {
	*host.Devices
	tee func(line []byte)
}

func (d *teeDevices) OpenChat(h sshlink.Host, push func([]byte), hello func(hostlink.Hello), problem func(string)) host.ChatLink {
	return d.Devices.OpenChat(h, func(line []byte) { d.tee(line); push(line) }, hello, problem)
}

func (e *e2e) received(line []byte) {
	var head struct {
		Conv *string `json:"conv"`
	}
	if json.Unmarshal(line, &head) != nil || head.Conv == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lines = append(e.lines, string(line))
}

func (e *e2e) until(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		e.take(t)
		if done() {
			return
		}
		select {
		case f := <-e.posts:
			f()
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			t.Fatalf("30 秒内没等到%s；条目 %v，状态 busy %v queued %d prompts %d，连接 %q，会话列表 %q", what, e.texts(), e.state.Busy,
				len(e.state.Queued), len(e.state.Prompts), e.hub.ConvLinkProblem(e.hub.ForegroundID()), e.hub.Problem())
		}
	}
}

func (e *e2e) reopened(n int) bool {
	return e.connected && e.hub.ConvLinkProblem(e.hub.ForegroundID()) == "" && e.connRev >= uint64(2*n-1)
}

func (e *e2e) take(t *testing.T) {
	t.Helper()
	c := e.hub.Conv(e.hub.ForegroundID())
	if c == nil || c.Conv == nil {
		return
	}
	if e.conv != c.Conv {
		e.conv = c.Conv
		e.itemSeq, e.turnSeq = 0, 0
	}
	u := c.Conv.ReadSince(e.itemSeq, e.turnSeq, false)
	e.itemSeq, e.turnSeq = u.ItemSeq, u.TurnSeq
	e.state, e.connected, e.connRev = u.State, u.Connected, u.Revs.Connected
	for _, ch := range u.Items {
		if ch.Full {
			e.shown = ch.Items
			e.fulls++
			continue
		}
		if ch.StepPatch != nil {
			next, err := items.ApplyStepPatch(e.shown, ch.At, *ch.StepPatch)
			if err != nil {
				t.Fatal(err)
			}
			e.shown = next
			continue
		}
		if ch.Append != nil {
			next, err := items.ApplyAppend(e.shown, ch.At, *ch.Append)
			if err != nil {
				t.Fatal(err)
			}
			e.shown = next
			continue
		}
		next, err := items.Splice(e.shown, ch.At, ch.Remove, ch.Items)
		if err != nil {
			t.Fatal(err)
		}
		e.shown = next
	}
	e.turns = append(e.turns, u.Turns...)
}

func (e *e2e) finished(t *testing.T, outcome string) bool {
	t.Helper()
	for i, turn := range e.turns {
		if turn.Phase == chat.TurnFinished {
			e.turns = slices.Delete(e.turns, 0, i+1)
			if turn.Outcome != outcome {
				t.Fatalf("一轮以 %s 结束（要 %s）：%s", turn.Outcome, outcome, turn.Text)
			}
			return true
		}
	}
	return false
}

func (e *e2e) scenarioTurn(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.server.Home, ".local/bin/scenario.jsonl.turn"))
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return n
}

func (e *e2e) texts() []string {
	var out []string
	for _, it := range e.shown {
		out = append(out, string(it.Kind)+":"+it.Text)
	}
	return out
}

func (e *e2e) last() string {
	texts := e.texts()
	if len(texts) == 0 {
		return ""
	}
	return texts[len(texts)-1]
}

func (e *e2e) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	go func() { <-ctx.Done(); cancel() }()
	return ctx
}

func (e *e2e) do(t *testing.T, f func(conv *chat.Conversation) error) {
	t.Helper()
	done := make(chan error, 1)
	conv := e.hub.Conv(e.hub.ForegroundID()).Conv
	go func() { done <- f(conv) }()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		case f := <-e.posts:
			f()
		case <-time.After(30 * time.Second):
			t.Fatal("请求 30 秒没有应答")
		}
	}
}

func (e *e2e) send(t *testing.T, text string) {
	t.Helper()
	e.do(t, func(conv *chat.Conversation) error { return conv.Send(e.ctx(), coreapi.Outgoing{Text: text}) })
}

func (e *e2e) turn(t *testing.T, text, answer string) {
	t.Helper()
	e.send(t, text)
	e.until(t, text+" 答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	if got := e.last(); got != "answer:"+answer {
		t.Fatalf("%s 的回答：%q（条目 %v）", text, got, e.texts())
	}
}

func (e *e2e) hostedPid(t *testing.T) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(e.server.Home, ".cache", host.LinuxName, "hosts", "*", "meta.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("托管目录应有一个：%v %v", files, err)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(b, &meta); err != nil || meta.PID <= 0 {
		t.Fatalf("%s：%v", files[0], err)
	}
	return meta.PID
}

var (
	sessionLike  = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	fakeMsgLike  = regexp.MustCompile(`msg_fake_[0-9a-f]+`)
	fakeToolLike = regexp.MustCompile(`toolu_fake_[0-9a-f]+`)
)

var recordedStages = []string{
	"open", "turn", "permission", "permission-answered",
	"queued", "steered", "stopped", "reopened",
}

var recordedStandaloneStages = []string{"history"}

type noopChatCaller struct{}

func (noopChatCaller) Call(context.Context, string, map[string]any) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

type recordedStageSnapshot struct {
	State chat.State   `json:"state"`
	Items []items.Item `json:"items"`
}

func replayStageSnapshots(t *testing.T, stages []string, linesByStage map[string][]string, home string) map[string]string {
	t.Helper()
	cl := chat.NewClient(noopChatCaller{}, func() {})
	conv, err := cl.Open(context.Background(), chat.Spec{})
	if err != nil {
		t.Fatalf("open replay conv: %v", err)
	}
	var shown []items.Item
	idMap := map[string]string{}
	msgMap := map[string]string{}
	toolMap := map[string]string{}
	mapToken := func(m map[string]string, prefix, raw string) string {
		if v, ok := m[raw]; ok {
			return v
		}
		v := fmt.Sprintf("%s%d", prefix, len(m)+1)
		m[raw] = v
		return v
	}

	var itemSeq uint64
	out := make(map[string]string, len(stages))
	for _, stage := range stages {
		for _, line := range linesByStage[stage] {
			if home != "" {
				line = strings.ReplaceAll(line, home, "/home/zeta")
			}
			cl.Handle([]byte(line))
		}
		u := conv.ReadSince(itemSeq, 0, false)
		itemSeq = u.ItemSeq
		shown = applyRecordedItemChanges(t, stage, shown, u.Items)
		snap := normalizeStageSnapshot(stage, u.State, shown)
		raw, err := json.Marshal(snap)
		if err != nil {
			t.Fatalf("marshal stage %s: %v", stage, err)
		}
		norm := sessionLike.ReplaceAllStringFunc(string(raw), func(s string) string { return mapToken(idMap, "UUID_", s) })
		norm = fakeMsgLike.ReplaceAllStringFunc(norm, func(s string) string { return mapToken(msgMap, "MSG_", s) })
		norm = fakeToolLike.ReplaceAllStringFunc(norm, func(s string) string { return mapToken(toolMap, "TOOL_", s) })
		out[stage] = norm
	}
	return out
}

func applyRecordedItemChanges(t *testing.T, stage string, shown []items.Item, changes []chat.ItemsChange) []items.Item {
	t.Helper()
	for _, ch := range changes {
		var err error
		switch {
		case ch.Full:
			shown = ch.Items
		case ch.StepPatch != nil:
			shown, err = items.ApplyStepPatch(shown, ch.At, *ch.StepPatch)
		case ch.Append != nil:
			shown, err = items.ApplyAppend(shown, ch.At, *ch.Append)
		default:
			shown, err = items.Splice(shown, ch.At, ch.Remove, ch.Items)
		}
		if err != nil {
			t.Fatalf("stage %s change: %v", stage, err)
		}
	}
	return shown
}

func normalizeStageSnapshot(stage string, st chat.State, list []items.Item) recordedStageSnapshot {
	st.LastActivity = 0
	st.TurnStartedAt = 0
	// 首字延迟和解码速度依赖本次运行的真实耗时，旧录音也可能没有这些计时数据。
	st.Usage.AvgTTFTMs = nil
	st.Usage.TokensPerSecond = nil
	if len(st.Usage.Turns) > 0 {
		turns := slices.Clone(st.Usage.Turns)
		for i := range turns {
			turns[i].DurationMs = nil
			turns[i].TTFTMs, turns[i].TTFTSteps = 0, 0
			turns[i].DecodeMs, turns[i].DecodeTokens = 0, 0
		}
		st.Usage.Turns = turns
	}
	cloned := slices.Clone(list)
	for i := range cloned {
		if len(cloned[i].Steps) > 0 {
			steps := slices.Clone(cloned[i].Steps)
			for j := range steps {
				if steps[j].StartedAt != 0 {
					steps[j].StartedAt = 1
				}
				if steps[j].EndedAt != 0 {
					steps[j].EndedAt = 1
				}
			}
			cloned[i].Steps = steps
		}
		if cloned[i].Kind == items.Answer && strings.HasPrefix(cloned[i].Text, "慢") && strings.HasPrefix("慢慢说", cloned[i].Text) {
			cloned[i].Text = "慢*"
			if stage == "queued" {
				cloned[i].Streaming = false
			}
		}
	}
	if stage == "queued" || stage == "steered" || stage == "stopped" || stage == "reopened" || stage == "history" {
		st.Usage.ContextTokens = nil
		st.Usage.Fraction = nil
		st.Usage.CostPartial = false
		st.Usage.Total = usage.Tokens{}
		for i := range st.Usage.Turns {
			st.Usage.Turns[i].Tokens = usage.Tokens{}
		}
	}
	return recordedStageSnapshot{State: st, Items: cloned}
}

func (e *e2e) verifyRecorded(t *testing.T) {
	t.Helper()
	e.mu.Lock()
	liveLines := maps.Clone(e.recorded)
	e.mu.Unlock()
	storedLines := make(map[string][]string, len(recordedStages))
	for _, stage := range recordedStages {
		storedLines[stage] = hubtest.Recorded(stage, hubtest.RecordedConv)
	}
	live := replayStageSnapshots(t, recordedStages, liveLines, e.server.Home)
	stored := replayStageSnapshots(t, recordedStages, storedLines, "")
	for _, stage := range recordedStages {
		if live[stage] != stored[stage] {
			t.Errorf("录音阶段 %q 终态与真实核心输出不一致（若协议有意变动，请跑 ZETA_RECORD_DIR=hubtest/recorded go test ./hub -run TestConversationThroughCore 更新录音）：\n实际：%s\n录音：%s",
				stage, live[stage], stored[stage])
		}
	}
	for _, stage := range recordedStandaloneStages {
		liveOne := replayStageSnapshots(t, []string{stage}, map[string][]string{stage: liveLines[stage]}, e.server.Home)
		storedOne := replayStageSnapshots(t, []string{stage}, map[string][]string{stage: hubtest.Recorded(stage, hubtest.RecordedConv)}, "")
		if liveOne[stage] != storedOne[stage] {
			t.Errorf("独立录音阶段 %q 终态与真实核心输出不一致（若协议有意变动，请跑 ZETA_RECORD_DIR=hubtest/recorded go test ./hub -run TestConversationThroughCore 更新录音）：\n实际：%s\n录音：%s",
				stage, liveOne[stage], storedOne[stage])
		}
	}
}

func (e *e2e) recordColdOpen(t *testing.T, name, session string, wantItems int) {
	t.Helper()
	var (
		mu    sync.Mutex
		lines []string
	)
	cold := e.anotherTee(t, func(line []byte) {
		var head struct {
			Conv *string `json:"conv"`
		}
		if json.Unmarshal(line, &head) != nil || head.Conv == nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, string(line))
	})
	coldID := cold.OpenSession(hostlink.Session{ID: session, Backend: "r-e2e", Cwd: e.server.Home})
	e.until(t, "冷客户端打开已有会话", func() bool {
		c := cold.Conv(coldID)
		return c != nil && !c.Opening && c.Conv != nil && len(c.Conv.Items()) == wantItems && c.Conv.State().Session == session
	})
	mu.Lock()
	captured := slices.Clone(lines)
	mu.Unlock()
	cold.CloseChat()
	_ = cold.SetConnected("r-e2e", false)
	e.mu.Lock()
	e.recorded[name] = captured
	e.mu.Unlock()
}

func (e *e2e) record(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.recorded[name] = e.lines
	e.lines = nil
}

func (e *e2e) flush(t *testing.T) {
	dir := os.Getenv("ZETA_RECORD_DIR")
	if dir == "" {
		return
	}
	ids := map[string]string{}
	// 先按字典序输出主流程阶段，再输出独立冷开阶段，保证已有录音的 UUID 稳定编号不漂移。
	var names []string
	for _, name := range slices.Sorted(maps.Keys(e.recorded)) {
		if !slices.Contains(recordedStandaloneStages, name) {
			names = append(names, name)
		}
	}
	for _, name := range slices.Sorted(slices.Values(recordedStandaloneStages)) {
		if _, ok := e.recorded[name]; ok {
			names = append(names, name)
		}
	}
	for _, name := range names {
		lines := e.recorded[name]
		var b bytes.Buffer
		for _, line := range lines {
			line = strings.ReplaceAll(line, e.server.Home, "/home/zeta")
			line = sessionLike.ReplaceAllStringFunc(line, func(id string) string {
				if _, ok := ids[id]; !ok {
					ids[id] = fmt.Sprintf("00000000-0000-4000-8000-%012d", len(ids)+1)
				}
				return ids[id]
			})
			b.WriteString(line + "\n")
		}
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestForegroundActiveConvBackgroundAndReconnectThroughCore(t *testing.T) {
	if testing.Short() {
		t.Skip("real core e2e")
	}
	e := newE2E(t, `{"steps":[{"text":"前半"},{"wait":"go","ms":20000},{"text":"后半"}]}`+"\n"+`{"steps":[{"text":"二号答"}]}`+"\n")
	h := e.hub
	h.SetTrackRunning(true)

	const idBFile = "bbbbbbbb-0000-4000-8000-000000000022"
	dir := filepath.Join(e.server.Home, ".claude/projects/-w")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, idBFile+".jsonl"),
		[]byte(`{"type":"user","cwd":"`+e.server.Home+`","sessionId":"`+idBFile+`","message":{"role":"user","content":"旧消息"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var evMu sync.Mutex
	var idA, idB string
	var fgATurnAnswer string
	var fgATurnFinished bool

	h.OnConvEvent(func(ev ConvEvent) {
		evMu.Lock()
		defer evMu.Unlock()
		if idA != "" && ev.ConvID == idA && ev.Type == EventTurnFinished {
			fgATurnAnswer = ev.Answer
			fgATurnFinished = true
		}
	})

	h.Start()
	e.until(t, "远端连上且 session B 列出", func() bool {
		return len(h.Hosts()) > 0 && h.Hosts()[0].Hostname != "" && find(h, idBFile).ID != ""
	})
	backendID := h.Hosts()[0].ID

	evMu.Lock()
	idA = h.NewChat()
	evMu.Unlock()
	e.until(t, "A 打开就绪", func() bool {
		c := h.Conv(idA)
		return c != nil && !c.Opening && c.Conv != nil && c.Conv.Opened()
	})

	// Start active turn on A; wait until A is busy with "前半".
	e.send(t, "问A")
	e.until(t, "A 正在回答且收到前半", func() bool {
		c := h.Conv(idA)
		if c == nil || c.Conv == nil || !c.Conv.Busy() {
			return false
		}
		for _, it := range c.Conv.Items() {
			if strings.Contains(it.Text, "前半") {
				return true
			}
		}
		return false
	})

	// Switch to B in foreground while A stays active in background.
	idB = h.OpenSession(find(h, idBFile))
	e.until(t, "B 在前台就绪，A 仍在后台忙碌", func() bool {
		ca, cb := h.Conv(idA), h.Conv(idB)
		return h.ForegroundID() == idB && cb != nil && !cb.Opening && cb.Conv != nil && cb.Conv.Connected() &&
			ca != nil && !ca.Opening && ca.Conv != nil && ca.Conv.Busy()
	})

	// Drop SSH/serve connection while A is active background & B is foreground, then wait for reconnect.
	dialed := e.server.Dialed()
	e.server.DropAll()
	e.until(t, "断线重连后 A 与 B 都恢复连接且无错误", func() bool {
		if e.server.Dialed() <= dialed {
			return false
		}
		ca, cb := h.Conv(idA), h.Conv(idB)
		return ca != nil && ca.Conv != nil && ca.Conv.Connected() && h.ConvLinkProblem(idA) == "" &&
			cb != nil && cb.Conv != nil && cb.Conv.Connected() && h.ConvLinkProblem(idB) == ""
	})

	// Unblock fakeclaude for A; background A must receive "后半" and finish turn cleanly!
	marks := filepath.Join(e.server.Home, ".local/bin/marks")
	if err := os.MkdirAll(marks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marks, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = backendID
	e.until(t, "后台 A 收到后半并完成轮次", func() bool {
		evMu.Lock()
		defer evMu.Unlock()
		return fgATurnFinished && strings.Contains(fgATurnAnswer, "后半")
	})
}

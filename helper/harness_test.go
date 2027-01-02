package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestHarnessPicking(t *testing.T) {
	for _, d := range harnessdef.All {
		if got := harness.Of(d); got.Name() != d.Name() {
			t.Errorf("%s 没有自己的实现（拿到的是 %s 的）", d.Name(), got.Name())
		}
	}
	for in, want := range map[string]string{"agy": "agy", " AGY ": "agy", "codex": "codex"} {
		h, err := harness.Lookup(in)
		if err != nil || h.Name() != want {
			t.Errorf("harness.Lookup(%q) = (%v, %v)，应为 %s", in, h, err, want)
		}
	}
	for _, bad := range []string{"", "claude", "other"} {
		if _, err := harness.Lookup(bad); err == nil {
			t.Errorf("harness.Lookup(%q) 应报错", bad)
		}
	}

	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	agyID := "44444444-4444-4444-4444-444444444444"
	agyRecord := filepath.Join(e.Agy, "brain", agyID, ".system_generated", "logs", "transcript.jsonl")
	if got := harness.RecordHarness(agyRecord).Name(); got != sessionproto.HarnessAgy {
		t.Errorf("agy 的记录认成了 %s", got)
	}
	if got := harness.RecordHarness("/somewhere/else/transcript.jsonl"); got != nil {
		t.Errorf("未知记录应返回 nil，实际 %s", got.Name())
	}

	if got := harness.SessionHarness(e, agyID); got != nil {
		t.Errorf("还没有 agy 数据的会话号应返回 nil，实际 %s", got.Name())
	}
	convFile := filepath.Join(e.Agy, "conversations", agyID+".pb")
	if err := os.MkdirAll(filepath.Dir(convFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(convFile, []byte("pb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := harness.SessionHarness(e, agyID).Name(); got != sessionproto.HarnessAgy {
		t.Errorf("有 agy 数据的会话号认成了 %s", got)
	}
	if got := harness.OpenHarness(e, agyID, "/somewhere/else/transcript.jsonl").Name(); got != sessionproto.HarnessAgy {
		t.Errorf("记录路径不规范的 agy 会话打开时认成了 %s", got)
	}
	if got := harness.OpenHarness(e, "", "/somewhere/else/transcript.jsonl"); got != nil {
		t.Errorf("没有会话号、记录认不出时应返回 nil，实际 %s", got.Name())
	}
	if got := harness.OpenHarness(e, agyID, agyRecord).Name(); got != sessionproto.HarnessAgy {
		t.Errorf("agy 的记录打开时认成了 %s", got)
	}
}

func TestMarkEachSplitsByHarness(t *testing.T) {
	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	agyID := "66666666-6666-6666-6666-666666666666"
	codexID := "77777777-7777-7777-7777-777777777777"
	convFile := filepath.Join(e.Agy, "conversations", agyID+".pb")
	if err := os.MkdirAll(filepath.Dir(convFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(convFile, []byte("pb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sessions.PinSessions(e, []string{agyID, codexID}, true); err != nil {
		t.Fatal(err)
	}
	if done, err := harness.Of(harnessdef.Agy).Mark(e, agyID, harness.MarkPinned, true); err != nil || !done {
		t.Fatalf("agy 的会话应记在批注里：%v %v", done, err)
	}
	local := sessions.ReadMarkLines(e.Pinned)
	if _, ok := local[codexID]; !ok {
		t.Errorf("Codex 的会话没记进标记文件：%v", local)
	}
	if _, ok := local[agyID]; ok {
		t.Errorf("agy 的会话不该记进标记文件：%v", local)
	}
}

func TestRecordMethodsFollowTheRecord(t *testing.T) {
	e := testEnv(t)
	agyRecord := seedAgySession(t, e)

	for _, c := range []struct {
		path string
		want bool
	}{
		{agyRecord, true},
		{agystore.TranscriptPath(filepath.Join(t.TempDir(), "antigravity-cli"), agyParentID), false},
	} {
		if got := e.InsideRoot(c.path); got != c.want {
			t.Errorf("insideRoot(%s) = %v，应为 %v", c.path, got, c.want)
		}
	}

	if got := harness.SessionIDOfPath(agyRecord); got != agyParentID {
		t.Errorf("agy 记录的会话号是 %q", got)
	}
	if got := harness.SessionTitle(agyRecord); got != "登录修复" {
		t.Errorf("agy 记录的标题是 %q", got)
	}

	before := harness.RecordMetaStamp(agyRecord, map[string]map[string]string{})
	if _, err := harness.RenameSession(agyRecord, "新标题"); err != nil {
		t.Fatal(err)
	}
	if after := harness.RecordMetaStamp(agyRecord, map[string]map[string]string{}); after == "" || after == before {
		t.Errorf("agy 改名后元数据标记应变：%q → %q", before, after)
	}

	ev := harness.OpenRecord(agyRecord).SubagentUsages(e).Event("call-sub-1")
	if ev == nil || !strings.Contains(fmt.Sprint(ev.Models), "gemini-4-flash") {
		t.Errorf("agy 子代理用量不对：%+v", ev)
	}

	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 16)
	agyBrain := filepath.Join(e.Agy, "brain", agyParentID)
	writeFile(t, filepath.Join(agyBrain, ".zeta_images", "t0-0.png"), png)
	writeFile(t, filepath.Join(agyBrain, ".zeta_images.json"), `[{"turn":0,"file":"t0-0.png","mediaType":"image/png"}]`)
	saved := agystore.ReadUserImages(e.Agy, agyParentID)
	if len(saved) != 1 {
		t.Fatalf("存图没存上：%v", saved)
	}
	img, err := harness.SessionImage(agyRecord, "agy:"+saved[0].File)
	if err != nil || img.MediaType != "image/png" || img.Data != base64.StdEncoding.EncodeToString([]byte(png)) {
		t.Errorf("agy 取图不对：%v %v", img.MediaType, err)
	}
}

func TestDeleteSessionWithoutRecord(t *testing.T) {
	e := testEnv(t)
	convFile := filepath.Join(e.Agy, "conversations", agyParentID+".pb")
	writeFile(t, convFile, "pb")
	c := startSessions(t, e)
	deleted := asObj(c.ok("sessions.delete", `"session":"`+agyParentID+`"`))
	if d := asList(deleted["deleted"]); len(d) != 1 || asObj(d[0])["file"] != agystore.TranscriptPath(e.Agy, agyParentID) {
		t.Fatalf("删除：%v", deleted)
	}
	if lexists(convFile) {
		t.Error("agy 的会话数据还在")
	}
}

func TestSystemHarnesses(t *testing.T) {
	e := testEnv(t)
	got, err := sessions.OneShotHandler{Env: e}.Request(nil, core.Request{Method: "system.harnesses", Raw: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var r sessionproto.HarnessesReply
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Harnesses) != len(harnessdef.All) || !reflect.DeepEqual(r.Harnesses, harnessdef.Infos()) {
		t.Fatalf("下发的工具：%s", b)
	}
	for _, info := range r.Harnesses {
		h, err := harness.Lookup(info.Name)
		if err != nil {
			t.Fatalf("Lookup(%s): %v", info.Name, err)
		}
		if !reflect.DeepEqual(info, h.Info()) {
			t.Errorf("%s 下发的和描述不一样", info.Name)
		}
		parts := h.Conversation(e, func() {})
		if (parts.QueryQuota != nil) != info.Caps.InProcessQuota {
			t.Errorf("%s 的进程内查额度：描述 %v，部件 %v", info.Name, info.Caps.InProcessQuota, parts.QueryQuota != nil)
		}
	}
}

func TestPinAndOrderLiveHostedAgyBeforeTranscriptFlushes(t *testing.T) {
	e := testEnv(t)
	_, _, _ = hosted(t, e, "zeta", handoffID, turnOn...)
	c := startSessions(t, e)

	if got := asObj(c.ok("sessions.pin", `"session":"`+handoffID+`","pinned":true`)); got["pinned"] != true {
		t.Fatalf("置顶未落盘托管会话：%v", got)
	}
	if !agystore.ReadAnnotation(e.Agy, handoffID).Pinned {
		t.Fatal("未写入 agy annotations 置顶标记")
	}
	if _, leaked := sessions.ReadMarkLines(e.Pinned)[handoffID]; leaked {
		t.Fatalf("agy 会话不应误写入通用 pinned 文件：%v", sessions.ReadMarkLines(e.Pinned))
	}
	if got := asObj(c.ok("sessions.order", `"session":"`+handoffID+`","rank":12345`)); fmt.Sprint(got["rank"]) != "12345" {
		t.Fatalf("排序未落盘托管会话：%v", got)
	}
}

func TestEditMarksBatchesHostSnapshotAcrossStaleAndInvalidEntries(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, sessionA, "有效记录")

	dir := filepath.Join(e.Hosts, "k-batch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pid, done := agyProc(t, e, handoffID, "idle", false, harness.HostMark+"=zeta/k-batch")
	mh := startMockHost(t, dir, host.Meta{
		PID:         pid,
		Harness:     "agy",
		BusProtocol: 3,
		Session:     handoffID,
		Cwd:         e.Home,
	}, turnOn, nil)
	_ = done

	// 场景 1：仅含非法会话号时，editMarks 自身不得发起任何 host.sock snapshot RPC（仅 markOwn 校验 sessionA 归属发起 1 次）。
	var invalidLines strings.Builder
	for i := range 5 {
		fmt.Fprintf(&invalidLines, "../bad-%d\n", i)
	}
	writeFile(t, e.Pinned, invalidLines.String())
	beforeInvalid := mh.snapshotCount()
	if err := sessions.PinSessions(e, []string{sessionA}, true); err != nil {
		t.Fatal(err)
	}
	if got := mh.snapshotCount() - beforeInvalid; got != 1 {
		t.Fatalf("清理 5 条非法标记时共发起了 %d 次 host snapshot RPC，期望仅 markOwn 1 次（editMarks 0 次）", got)
	}

	// 场景 2：含 20 条已删过期会话号、5 条非法会话号与在跑未刷盘托管会话号时，editMarks 最多发起 1 次批量 host.sock snapshot RPC（合计 2 次）。
	var mixedLines strings.Builder
	for i := range 20 {
		fmt.Fprintf(&mixedLines, "deadbeef-0000-4000-8000-%012d\n", i)
	}
	for i := range 5 {
		fmt.Fprintf(&mixedLines, "bad/%d\n", i)
	}
	fmt.Fprintf(&mixedLines, "%s\n", handoffID)
	writeFile(t, e.Pinned, mixedLines.String())

	beforeMixed := mh.snapshotCount()
	if err := sessions.PinSessions(e, []string{sessionA}, true); err != nil {
		t.Fatal(err)
	}
	if got := mh.snapshotCount() - beforeMixed; got != 2 {
		t.Fatalf("清理 20 条过期标记共发起了 %d 次 host snapshot RPC，期望 2 次（markOwn 1 次 + editMarks 批量 1 次）", got)
	}
	after := sessions.ReadMarkLines(e.Pinned)
	if _, ok := after[handoffID]; !ok {
		t.Fatalf("在跑托管会话的标记被误删：%v", after)
	}
	if _, ok := after[sessionA]; !ok || len(after) != 2 {
		t.Fatalf("过期或非法标记未清理干净：%v", after)
	}
}

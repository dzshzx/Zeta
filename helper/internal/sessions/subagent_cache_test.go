package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/klauspost/compress/zstd"
)

func writeSessionZst(t *testing.T, path string, lines []string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	body := []byte(strings.Join(lines, "\n") + "\n")
	if err := os.WriteFile(path, enc.EncodeAll(body, nil), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadSubagentAndDeleteSessionIsolateAndReleaseCodexCaches(t *testing.T) {
	setup := func(t *testing.T) (e *harness.Env, parentID, childCall, childID, grandCall, grandID, childPath string) {
		t.Helper()
		e = harness.NewEnvAt(t.TempDir(), "zeta")
		e.TmpDir = t.TempDir()
		codexDir := filepath.Join(e.Home, ".codex")
		parentID = "019c8e12-eeee-7000-8000-000000000001"
		childID = "019c8e12-eeee-7000-8000-000000000002"
		grandID = "019c8e12-eeee-7000-8000-000000000003"
		childCall = "call_child"
		grandCall = "call_grand"

		dayDir := filepath.Join(codexDir, "sessions", "2026", "12", "15")
		parentPath := filepath.Join(dayDir, "rollout-2026-12-15T21-00-00-"+parentID+".jsonl")
		childPath = filepath.Join(dayDir, "rollout-2026-12-15T21-00-01-"+childID+".jsonl")
		grandPath := filepath.Join(codexDir, "archived_sessions", "rollout-2026-12-15T21-00-02-"+grandID+".jsonl.zst")

		writeLinesForTest(t, parentPath,
			`{"ordinal":0,"timestamp":"2026-12-15T21:00:00Z","type":"session_meta","payload":{"id":"`+parentID+`","cwd":"/repo"}}`,
			`{"ordinal":1,"timestamp":"2026-12-15T21:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"`+childCall+`","name":"spawn_agent","arguments":"{\"prompt\":\"child\"}"}}`,
			`{"ordinal":2,"timestamp":"2026-12-15T21:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"`+childCall+`","output":"{\"agent_id\":\"`+childID+`\"}"}}`,
		)
		writeLinesForTest(t, childPath,
			`{"ordinal":0,"timestamp":"2026-12-15T21:00:01Z","type":"session_meta","payload":{"id":"`+childID+`","cli_version":"0.177.3","history_mode":"paginated","source":{"subagent":{"thread_spawn":{"parent_thread_id":"`+parentID+`"}}}}}`,
			`{"ordinal":1,"timestamp":"2026-12-15T21:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"high"}}`,
			`{"ordinal":2,"timestamp":"2026-12-15T21:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"子线程初始提示"}]}}}`,
			`{"ordinal":3,"timestamp":"2026-12-15T21:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"`+grandCall+`","name":"spawn_agent","arguments":"{\"prompt\":\"grand\"}"}}`,
			`{"ordinal":4,"timestamp":"2026-12-15T21:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"`+grandCall+`","output":"{\"agent_id\":\"`+grandID+`\"}"}}`,
		)
		writeSessionZst(t, grandPath, []string{
			`{"ordinal":0,"timestamp":"2026-12-15T21:00:03Z","type":"session_meta","payload":{"id":"` + grandID + `","cli_version":"0.177.3","history_mode":"paginated","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + childID + `"}}}}}`,
			`{"ordinal":1,"timestamp":"2026-12-15T21:00:03Z","type":"turn_context","payload":{"model":"gpt-5.4-mini","effort":"medium"}}`,
			`{"ordinal":2,"timestamp":"2026-12-15T21:00:04Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"归档孙线程"}]}}}`,
			`{"ordinal":3,"timestamp":"2026-12-15T21:00:05Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m2","content":[{"type":"Text","text":"完成"}]}}}`,
		})
		return
	}

	e1, p1, cCall1, cID1, gCall1, gID1, cPath1 := setup(t)
	e2, p2, cCall2, cID2, gCall2, gID2, _ := setup(t)

	// 在 e1 中增量读取 plain .jsonl 与 .jsonl.zst
	r1, err := ReadSubagent(e1, conv.SubagentRequest{ToolUse: cCall1, AgentID: cID1, Sessions: []string{p1}}, SubagentChunk)
	if err != nil || r1.Missing || len(r1.Events) == 0 {
		t.Fatalf("e1 ReadSubagent child = (%+v, %v)", r1, err)
	}
	f, err := os.OpenFile(cPath1, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"ordinal":5,"timestamp":"2026-12-15T21:00:06Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"增量追加"}]}}}` + "\n")
	_ = f.Close()

	r1Inc, err := ReadSubagent(e1, conv.SubagentRequest{Offset: r1.Offset, Line: r1.Line, ToolUse: cCall1, AgentID: cID1, Sessions: []string{p1}}, SubagentChunk)
	if err != nil || len(r1Inc.Events) != 1 || r1Inc.Events[0].Message.Model != "gpt-5.4" {
		t.Fatalf("e1 ReadSubagent child inc = (%+v, %v)", r1Inc, err)
	}

	r1Zst, err := ReadSubagent(e1, conv.SubagentRequest{ToolUse: gCall1, AgentID: gID1, Sessions: []string{p1}}, SubagentChunk)
	if err != nil || r1Zst.Missing || len(r1Zst.Events) != 2 {
		t.Fatalf("e1 ReadSubagent grand zst = (%+v, %v)", r1Zst, err)
	}
	// 同一个 .zst 再读一次，应命中 e1 自身的 .zst 与解析缓存
	_, err = ReadSubagent(e1, conv.SubagentRequest{ToolUse: gCall1, AgentID: gID1, Sessions: []string{p1}}, SubagentChunk)
	if err != nil {
		t.Fatal(err)
	}

	st1 := e1.CodexSubagentCacheStats()
	if st1.StatePaths != 1 || st1.StateHits != 1 || st1.ZstEntries != 1 || st1.ZstHits != 1 || st1.ZstParseHits != 1 || st1.ZstBytes <= 0 {
		t.Fatalf("e1 cache stats unexpected: %+v", st1)
	}
	if st2 := e2.CodexSubagentCacheStats(); st2.StatePaths != 0 || st2.ZstEntries != 0 || st2.ZstBytes != 0 {
		t.Fatalf("e2 初始应无任何缓存: %+v", st2)
	}

	// 在 e2 中读取后，e2 拥有自身独立缓存
	if _, err := ReadSubagent(e2, conv.SubagentRequest{ToolUse: cCall2, AgentID: cID2, Sessions: []string{p2}}, SubagentChunk); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSubagent(e2, conv.SubagentRequest{ToolUse: gCall2, AgentID: gID2, Sessions: []string{p2}}, SubagentChunk); err != nil {
		t.Fatal(err)
	}
	st2 := e2.CodexSubagentCacheStats()
	if st2.StatePaths != 1 || st2.ZstEntries != 1 || st2.ZstHits != 0 || st2.ZstMisses != 1 {
		t.Fatalf("e2 cache stats unexpected: %+v", st2)
	}

	// 通过 sessions.delete 删除 e1 的父会话：必须释放 e1 的所有子线程增量与 .zst 缓存，且不影响 e2
	convs1 := NewConversations(e1, nil, nil, PhoneHooks{})
	t.Cleanup(convs1.Release)
	ops := SessionOps{
		Env:   e1,
		Convs: convs1.Manager,
		Lists: NewSessionsHandler(e1, DefaultWatchOptions),
	}
	reqRaw, _ := json.Marshal(map[string]any{"session": p1})
	if _, err := ops.Request(&core.Client{}, core.Request{Method: "sessions.delete", Raw: reqRaw}); err != nil {
		t.Fatalf("sessions.delete failed: %v", err)
	}

	if after1 := e1.CodexSubagentCacheStats(); after1.StatePaths != 0 || after1.ZstEntries != 0 || after1.ZstBytes != 0 {
		t.Fatalf("sessions.delete 后 e1 缓存未释放: %+v", after1)
	}
	if after2 := e2.CodexSubagentCacheStats(); after2.StatePaths != 1 || after2.ZstEntries != 1 || after2.ZstBytes <= 0 {
		t.Fatalf("删除 e1 会话不得影响 e2 缓存: %+v", after2)
	}
}

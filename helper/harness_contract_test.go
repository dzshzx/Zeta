package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/klauspost/compress/zstd"
)

type harnessContractFixture struct {
	harness       string
	parentID      string
	childID       string
	parentPath    string
	subCallID     string
	childModel    string
	childReply    string
	searchNeedle  string
	projectDir    string
	cleanKind     string
	cleanTarget   string
	hookInput     obj
	wantResumeCmd string
	busyHasInject bool
}

func seedClaudeContract(t *testing.T, e *env) harnessContractFixture {
	t.Helper()
	pid := "11111111-1111-4111-8111-111111111111"
	cid := "subc1"
	parentPath := filepath.Join(e.Root, "-demo", pid+".jsonl")
	writeLines(t, parentPath,
		`{"type":"user","cwd":"/repo/claude","uuid":"u1","message":{"content":"Audit claude contract marker-c"}}`,
		`{"type":"assistant","uuid":"a1","effort":"high","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"call-c-1","name":"Agent","input":{"description":"check"}}]}}`,
		`{"type":"user","uuid":"u2","message":{"content":[{"type":"tool_result","tool_use_id":"call-c-1","content":"child ok"}]},"toolUseResult":{"agentId":"`+cid+`"}}`,
		`{"type":"assistant","uuid":"a2","effort":"high","message":{"id":"m2","model":"claude-opus-5-5","content":[{"type":"text","text":"Claude audit complete"}]}}`,
	)
	subDir := filepath.Join(e.Root, "-demo", pid, "subagents")
	writeLines(t, filepath.Join(subDir, "agent-"+cid+".jsonl"),
		`{"type":"user","message":{"content":"Inspect claude child"}}`,
		`{"type":"assistant","effort":"medium","message":{"id":"cm1","model":"claude-haiku-5-5","content":[{"type":"text","text":"Claude child done"}],"usage":{"input_tokens":400,"output_tokens":40,"cache_read_input_tokens":50}}}`,
	)
	writeFile(t, filepath.Join(subDir, "agent-"+cid+".meta.json"), `{"toolUseId":"call-c-1","agentType":"Explore","description":"check","finished":true}`)

	debugLog := filepath.Join(e.Claude, "debug", "aaaaaaaa-1111-4111-8111-111111111111.txt")
	writeFile(t, debugLog, "old debug log\n")
	age(t, debugLog, 2*time.Hour)

	return harnessContractFixture{
		harness:       sessionproto.HarnessClaude,
		parentID:      pid,
		childID:       cid,
		parentPath:    parentPath,
		subCallID:     "call-c-1",
		childModel:    "claude-haiku-5-5",
		childReply:    "Claude child done",
		searchNeedle:  "marker-c",
		projectDir:    "-demo",
		cleanKind:     "claude-debug",
		cleanTarget:   debugLog,
		hookInput:     obj{"session_id": pid, "source": "resume"},
		wantResumeCmd: "claude --resume",
	}
}

func seedAgyContract(t *testing.T, e *env) harnessContractFixture {
	t.Helper()
	pid := "22222222-2222-4222-8222-222222222222"
	cid := "22222222-2222-4222-8222-333333333333"
	writeLines(t, agystore.TranscriptPath(e.Agy, cid),
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-05T10:00:01Z","content":"<USER_REQUEST>\nInspect agy child\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-05T10:00:02Z","model":"gemini-4-flash","content":"Agy child done","input_tokens":500,"output_tokens":50}`,
	)
	agystore.WriteZetaMeta(e.Agy, cid, agystore.ZetaMeta{Parent: pid})

	parentPath := agystore.TranscriptPath(e.Agy, pid)
	writeLines(t, parentPath,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-05T10:00:00Z","content":"<USER_REQUEST>\nAudit agy contract marker-a\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-05T10:00:01Z","model":"gemini-4-pro","tool_calls":[{"id":"call-a-1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Reviewer\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-05T10:00:03Z","tool_call_id":"call-a-1","output":"conversationId: `+cid+`"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-05T10:00:04Z","model":"gemini-4-pro","content":"Agy audit complete"}`,
	)
	agystore.WriteZetaMeta(e.Agy, pid, agystore.ZetaMeta{Cwd: "/repo/agy", Title: "Agy Initial"})

	logPath := filepath.Join(e.Agy, "log", "old-agy.log")
	writeFile(t, logPath, "old agy log\n")
	age(t, logPath, 2*time.Hour)

	return harnessContractFixture{
		harness:       sessionproto.HarnessAgy,
		parentID:      pid,
		childID:       cid,
		parentPath:    parentPath,
		subCallID:     "call-a-1",
		childModel:    "gemini-4-flash",
		childReply:    "Agy child done",
		searchNeedle:  "marker-a",
		projectDir:    harness.AgyStorageProjectDir,
		cleanKind:     "agy-logs",
		cleanTarget:   logPath,
		hookInput:     obj{"conversationId": pid},
		wantResumeCmd: "agy --conversation",
		busyHasInject: true,
	}
}

func seedCodexContract(t *testing.T, e *env) harnessContractFixture {
	t.Helper()
	codexDir := codexstore.Dir(e.Home)
	pid := "019b1234-5678-7abc-def0-444444444444"
	cid := "019b1234-5678-7abc-def0-555555555555"

	childPath := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T12-00-01-"+cid+".jsonl")
	writeLines(t, childPath,
		`{"ordinal":1,"timestamp":"2026-12-05T12:00:01Z","type":"session_meta","payload":{"id":"`+cid+`","cwd":"/repo/codex","source":{"subagent":{"thread_spawn":{"parent_thread_id":"`+pid+`","agent_nickname":"Worker","agent_role":"explorer"}}}}}`,
		`{"ordinal":2,"timestamp":"2026-12-05T12:00:01Z","type":"turn_context","payload":{"model":"gpt-5.3-codex","effort":"medium"}}`,
		`{"ordinal":3,"timestamp":"2026-12-05T12:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Inspect codex child"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-05T12:00:03Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":900,"cached_input_tokens":200,"output_tokens":80,"total_tokens":980}}}}`,
		`{"ordinal":5,"timestamp":"2026-12-05T12:00:04Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Codex child done"}]}}`,
		`{"ordinal":6,"timestamp":"2026-12-05T12:00:05Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"Codex child done"}}`,
	)

	parentPath := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T12-00-00-"+pid+".jsonl")
	writeLines(t, parentPath,
		`{"ordinal":1,"timestamp":"2026-12-05T12:00:00Z","type":"session_meta","payload":{"id":"`+pid+`","cwd":"/repo/codex","timestamp":"2026-12-05T12:00:00Z"}}`,
		`{"ordinal":2,"timestamp":"2026-12-05T12:00:00Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"xhigh"}}`,
		`{"ordinal":3,"timestamp":"2026-12-05T12:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Audit codex contract marker-x"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-05T12:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"call-x-1","name":"spawn_agent","arguments":"{\"agent_type\":\"explorer\",\"prompt\":\"Inspect codex child\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-05T12:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call-x-1","output":"{\"agent_id\":\"`+cid+`\",\"nickname\":\"Worker\"}"}}`,
		`{"ordinal":6,"timestamp":"2026-12-05T12:00:06Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Codex audit complete"}]}}`,
	)

	logPath := filepath.Join(codexDir, "log", "old-codex.log")
	writeFile(t, logPath, "old codex log\n")
	age(t, logPath, 2*time.Hour)

	return harnessContractFixture{
		harness:       sessionproto.HarnessCodex,
		parentID:      pid,
		childID:       cid,
		parentPath:    parentPath,
		subCallID:     "call-x-1",
		childModel:    "gpt-5.3-codex",
		childReply:    "Codex child done",
		searchNeedle:  "marker-x",
		projectDir:    harness.CodexStorageProjectDir,
		cleanKind:     "codex-logs",
		cleanTarget:   logPath,
		hookInput:     obj{"thread_id": pid, "source": "resume"},
		wantResumeCmd: "codex resume",
	}
}

// TestHarnessRecordUnifiedContract 在统一的 harness/record 黑盒接缝上，用三引擎（Claude / Agy / Codex）临时目录样本
// 一次覆盖历史强类型回放、子代理定位与增量读取（含 Codex 子线程回放与用量）、存储统计与清理、以及 SessionStart 交接识别。
func TestHarnessRecordUnifiedContract(t *testing.T) {
	e := testEnv(t)
	fixtures := []harnessContractFixture{
		seedClaudeContract(t, e),
		seedAgyContract(t, e),
		seedCodexContract(t, e),
	}

	for _, fx := range fixtures {
		t.Run(fx.harness, func(t *testing.T) {
			assertContractRecordOps(t, e, fx)
			assertContractHistoryUsage(t, e, fx)
			assertContractSubagentReplay(t, e, fx)
			assertContractStorage(t, e, fx)
			assertContractSessionStart(t, fx)
		})
	}
}

func assertContractRecordOps(t *testing.T, e *env, fx harnessContractFixture) {
	t.Helper()
	rec := harness.OpenRecord(fx.parentPath)
	h := rec.Harness()
	if h.Name() != fx.harness {
		t.Fatalf("record harness = %q, want %q", h.Name(), fx.harness)
	}
	if !h.HoldsRecord(e, fx.parentPath) || rec.SessionID() != fx.parentID {
		t.Fatalf("HoldsRecord/SessionID failed for %s", fx.parentPath)
	}
	renamed := fx.harness + " Contract Title"
	if err := rec.Rename(renamed); err != nil {
		t.Fatalf("rename: %v", err)
	}
	sum, ok, err := rec.Summarize(nil)
	if err != nil || !ok || sum.Title != renamed || sum.Harness != fx.harness {
		t.Fatalf("summarize = %+v, ok=%v, err=%v", sum, ok, err)
	}
	role, snip, found := rec.Search(harness.SearchQuery{Ctx: context.Background(), Needle: fx.searchNeedle, Lang: "en"})
	if !found || role != "user" || !strings.Contains(strings.ToLower(snip), fx.searchNeedle) {
		t.Fatalf("search = (%q, %q, %v)", role, snip, found)
	}
	md, title, err := sessions.ExportSession(fx.parentPath, "en")
	if err != nil || title != renamed || !strings.Contains(md, "audit complete") {
		t.Fatalf("ExportSession = (%q, %q, %v)", title, md, err)
	}
}

func assertContractHistoryUsage(t *testing.T, e *env, fx harnessContractFixture) {
	t.Helper()
	hist := mustHistory(t, e, conv.HistoryRequest{File: fx.parentPath})
	if hist.Model == "" || len(hist.Events) < 4 {
		t.Fatalf("history = %+v", hist)
	}
	for _, ev := range hist.Events {
		if ev.Type != "subagent_usage" || ev.ToolUseID != fx.subCallID {
			continue
		}
		for _, m := range ev.Models {
			if m.Model == fx.childModel && m.Usage.Input > 0 {
				return
			}
		}
	}
	t.Fatalf("missing subagent_usage for %s (%s): %+v", fx.subCallID, fx.childModel, hist.Events)
}

func assertContractSubagentReplay(t *testing.T, e *env, fx harnessContractFixture) {
	t.Helper()
	for _, hint := range []string{"", fx.childID} {
		subRes, err := sessions.ReadSubagent(e, conv.SubagentRequest{
			ToolUse:  fx.subCallID,
			AgentID:  hint,
			Sessions: []string{fx.parentID},
		}, sessions.SubagentChunk)
		if err != nil || subRes.Missing {
			t.Fatalf("readSubagent(hint=%q): err=%v res=%+v", hint, err, subRes)
		}
		if subRes.Meta.AgentID != fx.childID || !subRes.Meta.Finished {
			t.Fatalf("subagent meta(hint=%q) = %+v", hint, subRes.Meta)
		}
		if len(subRes.Events) < 2 || !subRes.Events[0].Prompt {
			t.Fatalf("subagent events(hint=%q) missing prompt: %+v", hint, subRes.Events)
		}
		if !strings.Contains(fmt.Sprint(subRes.Events), fx.childReply) {
			t.Fatalf("subagent reply missing %q: %+v", fx.childReply, subRes.Events)
		}
	}
}

func assertContractStorage(t *testing.T, e *env, fx harnessContractFixture) {
	t.Helper()
	rep := scanStorage(e, []string{fx.parentID})
	hasProj := false
	for _, p := range rep.Projects {
		if p.Dir == fx.projectDir && p.Sessions >= 1 {
			hasProj = true
		}
	}
	if !hasProj {
		t.Fatalf("scanStorage missing project %q: %+v", fx.projectDir, rep.Projects)
	}
	pu, err := storageSessions(e, fx.projectDir, []string{fx.parentID})
	if err != nil {
		t.Fatalf("storageSessions(%s): %v", fx.projectDir, err)
	}
	foundSess := false
	for _, s := range pu.Sessions {
		if s.ID == fx.parentID && s.Live {
			foundSess = true
		}
	}
	if !foundSess {
		t.Fatalf("storageSessions(%s) missing live %s: %+v", fx.projectDir, fx.parentID, pu.Sessions)
	}
	cl := cleanStorage(e, fx.cleanKind, []string{fx.parentID})
	if cl.Removed != 1 || cl.Failed != 0 {
		t.Fatalf("cleanStorage(%s) = %+v", fx.cleanKind, cl)
	}
	if _, err := os.Stat(fx.cleanTarget); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted", fx.cleanTarget)
	}
	if _, err := os.Stat(fx.parentPath); err != nil {
		t.Fatalf("session record must survive cleanup: %v", err)
	}
}

func assertContractSessionStart(t *testing.T, fx harnessContractFixture) {
	t.Helper()
	target, ok := harness.SessionStartTarget(fx.hookInput)
	if !ok || target.Harness != fx.harness || target.ID != fx.parentID || target.ResumeCmd != fx.wantResumeCmd {
		t.Fatalf("SessionStartTarget = (%+v, %v)", target, ok)
	}
	busyPayload := target.BusyReply("busy test")
	_, hasInject := busyPayload["injectSteps"]
	if hasInject != fx.busyHasInject {
		t.Fatalf("BusyReply shape mismatch: %v", busyPayload)
	}
}

// TestSystemCLIParameterizedRPC 验证 system.cli / system.cli_update 参数化 harness 路由。
func TestSystemCLIParameterizedRPC(t *testing.T) {
	e, c := startOneShots(t)
	t.Setenv("PATH", "/usr/bin:/bin")

	dir := t.TempDir()
	fakeCodex := filepath.Join(dir, "fake-codex")
	writeFile(t, fakeCodex, "#!/bin/bash\nif [ \"$1\" = \"--version\" ]; then echo \"codex-cli 0.174.0\"; fi\n")
	if err := os.Chmod(fakeCodex, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_CODEX_BIN", fakeCodex)

	installFakeClaude(t, e, "2.1.335", "")
	if v := result(c, "system.cli", ""); v["version"] != "2.1.335" {
		t.Fatalf("system.cli default = %v", v)
	}
	if v := result(c, "system.cli", `"harness":"codex"`); v["version"] != "0.174.0" {
		t.Fatalf("system.cli codex = %v", v)
	}
	if v := result(c, "system.codex", ""); v["version"] != "0.174.0" {
		t.Fatalf("legacy system.codex alias = %v", v)
	}
}

// TestCodexSubagentZstGrowthSetsReset 验证压缩子代理 rollout 增大重读时置 Reset=true 避免重复追加。
func TestCodexSubagentZstGrowthSetsReset(t *testing.T) {
	e := testEnv(t)
	parentID := "019d7000-0000-7000-8000-000000000001"
	childID := "019d7000-0000-7000-8000-000000000002"
	dayDir := filepath.Join(codexstore.Dir(e.Home), "sessions", "2026", "12", "06")
	parentPath := filepath.Join(dayDir, "rollout-2026-12-06T10-00-00-"+parentID+".jsonl")
	childPath := filepath.Join(dayDir, "rollout-2026-12-06T10-00-05-"+childID+".jsonl.zst")

	writeFile(t, parentPath, strings.Join([]string{
		`{"timestamp":"2026-12-06T10:00:00Z","type":"session_meta","payload":{"id":"` + parentID + `","cwd":"/proj/codex"}}`,
		`{"timestamp":"2026-12-06T10:00:01Z","type":"response_item","payload":{"type":"function_call","name":"spawn_agent","call_id":"call_zst","arguments":"{\"message\":\"check\"}"}}`,
		`{"timestamp":"2026-12-06T10:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_zst","output":"{\"agent_id\":\"` + childID + `\"}"}}`,
	}, "\n")+"\n")

	writeZst := func(lines []string) {
		t.Helper()
		enc, err := zstd.NewWriter(nil)
		if err != nil {
			t.Fatal(err)
		}
		defer enc.Close()
		compressed := enc.EncodeAll([]byte(strings.Join(lines, "\n")+"\n"), nil)
		if err := os.MkdirAll(filepath.Dir(childPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(childPath, compressed, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	v1 := []string{
		`{"timestamp":"2026-12-06T10:00:05Z","type":"session_meta","payload":{"id":"` + childID + `","cwd":"/proj/codex","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + parentID + `","depth":1}}}}}`,
		`{"timestamp":"2026-12-06T10:00:06Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"check"}]}}`,
		`{"timestamp":"2026-12-06T10:00:07Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"first reply"}]}}`,
	}
	writeZst(v1)

	r1, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "call_zst", AgentID: childID, Sessions: []string{parentID}}, sessions.SubagentChunk)
	if err != nil || r1.Missing || r1.Reset || r1.Offset <= 0 || len(r1.Events) != 2 || !r1.Events[0].Prompt {
		t.Fatalf("initial zst read = (%+v, %v)", r1, err)
	}
	// 文件未变化时再次读取不重头、不重置。
	rSame, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "call_zst", AgentID: childID, Sessions: []string{parentID}, Offset: r1.Offset, Line: r1.Line}, sessions.SubagentChunk)
	if err != nil || rSame.Reset || len(rSame.Events) != 0 || rSame.Offset != r1.Offset {
		t.Fatalf("unchanged zst read = (%+v, %v)", rSame, err)
	}
	// 文件增大后再次读取：无法按压缩偏移续读，必须 Reset=true 返回完整最新事件。
	v2 := append(append([]string(nil), v1...),
		`{"timestamp":"2026-12-06T10:00:08Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"second reply appended later with extra text to ensure compressed size grows"}]}}`,
	)
	writeZst(v2)

	r2, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "call_zst", AgentID: childID, Sessions: []string{parentID}, Offset: r1.Offset, Line: r1.Line}, sessions.SubagentChunk)
	if err != nil || r2.Missing || !r2.Reset || r2.Offset <= r1.Offset || len(r2.Events) != 3 || !r2.Events[0].Prompt {
		t.Fatalf("grown zst read = (%+v, %v)", r2, err)
	}
	if !strings.Contains(fmt.Sprint(r2.Events), "second reply") {
		t.Fatalf("grown zst events missing updated reply: %+v", r2.Events)
	}
}

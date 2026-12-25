package agystore

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestExtractUserRequestAndDecodeArgs(t *testing.T) {
	wrapped := "<USER_REQUEST>\n帮我检查 main.go\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: ...\n</ADDITIONAL_METADATA>"
	if got := ExtractUserRequest(wrapped); got != "帮我检查 main.go" {
		t.Fatalf("ExtractUserRequest = %q", got)
	}
	args := DecodeToolArgs(map[string]any{
		"Path":      `"/workspace/demo/main.go"`,
		"StartLine": `10`,
		"Overwrite": `true`,
		"Plain":     "raw-text",
	})
	if args["Path"] != "/workspace/demo/main.go" || args["Overwrite"] != true || args["Plain"] != "raw-text" {
		t.Fatalf("DecodeToolArgs = %#v", args)
	}
	if n, ok := args["StartLine"].(json.Number); !ok || n.String() != "10" {
		t.Fatalf("StartLine = %#v", args["StartLine"])
	}
}

func TestPbtxtRoundTripAndOctalUnescape(t *testing.T) {
	dir := t.TempDir()
	id := "11111111-2222-3333-4444-555555555555"
	annDir := filepath.Join(dir, "annotations")
	if err := os.MkdirAll(annDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// prototext octal escape for "中文"
	raw := "title: \"\\344\\270\\255\\346\\226\\207\"\npinned: true\n"
	if err := os.WriteFile(AnnotationPath(dir, id), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	ann := ReadAnnotation(dir, id)
	if ann.Title != "中文" || !ann.Pinned || ann.Archived {
		t.Fatalf("ReadAnnotation = %+v", ann)
	}
	if err := SetAnnotationTitle(dir, id, `新标题 "A"`); err != nil {
		t.Fatal(err)
	}
	ann2 := ReadAnnotation(dir, id)
	if ann2.Title != `新标题 "A"` || !ann2.Pinned {
		t.Fatalf("after SetAnnotationTitle = %+v", ann2)
	}
}

func writeTestTranscript(t *testing.T, agyDir, id string, lines ...string) string {
	t.Helper()
	p := TranscriptPath(agyDir, id)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func seedParentAndChild(t *testing.T, agyDir, parentID, childID string) string {
	t.Helper()
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:01Z","content":"<USER_REQUEST>\n检查子模块\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:03Z","model":"gemini-4-flash","content":"子模块正常","input_tokens":1000,"output_tokens":50}`,
	)
	WriteZetaMeta(agyDir, childID, ZetaMeta{Parent: parentID})

	parentPath := writeTestTranscript(t, agyDir, parentID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\n检查仓库结构\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-4-pro","thinking":"先派子代理看一眼","input_tokens":2000,"cache_read_tokens":500,"output_tokens":120,"tool_calls":[{"id":"call-sub-1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Codebase Researcher\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-28T07:00:04Z","output":"conversationId: 99999999-8888-7777-6666-555555555555\n子模块正常"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:05Z","model":"gemini-4-pro","content":"全部检查完毕。","input_tokens":2500,"output_tokens":40}`,
	)
	WriteZetaMeta(agyDir, parentID, ZetaMeta{Cwd: "/workspace/demo", Title: "初始标题"})
	return parentPath
}

func TestSummarizeTimelineRenameDeleteAndSubagent(t *testing.T) {
	agyDir := t.TempDir()
	parentID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	childID := "99999999-8888-7777-6666-555555555555"
	parentPath := seedParentAndChild(t, agyDir, parentID, childID)

	listed := ListedTranscriptFiles(agyDir)
	if len(listed) != 1 || listed[0] != parentPath {
		t.Fatalf("ListedTranscriptFiles = %v, want [%s]", listed, parentPath)
	}
	sum, ok, err := Summarize(agyDir, parentPath)
	if err != nil || !ok || sum.ID != parentID || sum.Cwd != "/workspace/demo" || sum.Title != "初始标题" || sum.Preview != "检查仓库结构" {
		t.Fatalf("Summarize = %+v, ok=%v, err=%v", sum, ok, err)
	}
	tl, err := ReadTimeline(parentPath)
	if err != nil || len(tl.Events) != 4 || tl.Model != "gemini-4-pro" {
		t.Fatalf("Timeline = %+v, err=%v", tl, err)
	}
	blocks := tl.Events[1].Message.Content.Blocks
	if len(blocks) == 0 {
		t.Fatalf("expected planner blocks: %+v", tl.Events[1])
	}
	firstBlock := blocks[0]
	if firstBlock.Type != "thinking" || !firstBlock.Fold {
		t.Fatalf("first planner block = %+v, want folded thinking", firstBlock)
	}
	var parsed struct {
		Message struct {
			Usage struct {
				InputTokens          int64 `json:"input_tokens"`
				CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
				OutputTokens         int64 `json:"output_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if err := json.Unmarshal(tl.Events[1].Raw, &parsed); err != nil {
		t.Fatalf("unmarshal assistant raw: %v", err)
	}
	u := parsed.Message.Usage
	if u.InputTokens != 2000 || u.CacheReadInputTokens != 500 || u.OutputTokens != 120 {
		t.Fatalf("step usage = %+v, want input=2000 cache_read=500 output=120", u)
	}
	verifySubagentAndMutate(t, agyDir, parentID, childID, parentPath)
}

func TestStepUsageKeepsUncachedInputAndAvoidsDoubleCountingThought(t *testing.T) {
	got, outTok := stepUsage(rawStep{
		InputTokens:        9323,
		CacheReadTokens:    25247,
		CacheWrite5mTokens: 120,
		OutputTokens:       413,
		ThoughtTokens:      95,
	})
	if outTok != 413 || got["input_tokens"] != int64(9323) || got["cache_read_input_tokens"] != int64(25247) ||
		got["output_tokens"] != int64(413) || got["cache_creation_input_tokens"] != int64(120) || got["thought_tokens"] != int64(95) {
		t.Fatalf("stepUsage = (%+v, %d), want input=9323 cache_read=25247 cache_write=120 output=413 thought=95", got, outTok)
	}
	fallback, fbOut := stepUsage(rawStep{InputTokens: 100, OutputTokens: 0, ThoughtTokens: 80})
	if fbOut != 80 || fallback["output_tokens"] != int64(80) || fallback["thought_tokens"] != int64(80) {
		t.Fatalf("stepUsage fallback = (%+v, %d), want output=80 thought=80", fallback, fbOut)
	}

	agyDir := t.TempDir()
	childID := "11111111-2222-3333-4444-555555555555"
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-4-neon-high","input_tokens":-10,"cache_read_tokens":500,"output_tokens":0,"thought_tokens":80}`,
	)
	totals, thought := sumDescendantTree(agyDir, childID, map[string]bool{})
	if gotChild := totals["gemini-4-neon-high"]; gotChild != [3]int64{0, 80, 500} || thought != 80 {
		t.Fatalf("sumDescendantTree = (%v, %d), want ([0 80 500], 80)", gotChild, thought)
	}
}

func verifySubagentAndMutate(t *testing.T, agyDir, parentID, childID, parentPath string) {
	t.Helper()
	sub, found := NewAgentTreeReader(nil, nil).FindSubagent(agyDir, "call-sub-1", "", []string{parentID})
	if !found || sub.Meta.AgentID != childID || sub.Meta.AgentType != "research" {
		t.Fatalf("FindSubagent = %+v, found=%v", sub, found)
	}
	if HistoryUsage(agyDir, parentPath).ByCall["call-sub-1"]["gemini-4-flash"][0] != 1000 {
		t.Fatalf("HistoryUsage.ByCall mismatch")
	}
	if err := Rename(agyDir, parentID, "改名后的会话"); err != nil {
		t.Fatal(err)
	}
	if sum2, ok, _ := Summarize(agyDir, parentPath); !ok || sum2.Title != "改名后的会话" {
		t.Fatalf("after Rename = %+v", sum2)
	}
	if had, err := Delete(agyDir, parentID); err != nil || !had || len(ListedTranscriptFiles(agyDir)) != 0 {
		t.Fatalf("Delete had=%v err=%v", had, err)
	}
}

func TestFindSubagentReadsContentField(t *testing.T) {
	agyDir := t.TempDir()
	parentID := "11111111-2222-3333-4444-555555555555"
	childID := "77777777-8888-9999-aaaa-bbbbbbbbbbbb"
	writeTestTranscript(t, agyDir, parentID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","tool_calls":[{"id":"call-sub-content","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"File Reader\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-28T07:00:02Z","content":"Created the following subagent: `+childID+`"}`,
	)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:02Z","content":"read"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:03Z","content":"ok"}`,
	)
	sub, found := NewAgentTreeReader(nil, nil).FindSubagent(agyDir, "call-sub-content", "", []string{parentID})
	if !found || sub.Meta.AgentID != childID || sub.Meta.Description != "File Reader" {
		t.Fatalf("FindSubagent from content = %+v, found=%v", sub, found)
	}
	if got, _ := findByCall(agyDir, parentID, "File Reader", "research", "", nil); got != childID {
		t.Fatalf("FindSubagentsByCalls = %q, want %q", got, childID)
	}
}

func TestSQLiteConversationSummariesSchemaAndStatus(t *testing.T) {
	requireSQLite(t)
	sqliteBin := fsutil.SQLite3Path()
	agyDir := t.TempDir()
	parentID := "11111111-2222-3333-4444-555555555555"
	childID := "66666666-7777-8888-9999-000000000000"
	runningID := "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb"

	parentPath := writeTestTranscript(t, agyDir, parentID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","content":"ok"}`,
	)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:01Z","content":"child"}`,
	)
	writeTestTranscript(t, agyDir, runningID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:01Z","content":"running"}`,
	)

	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	schemaSQL := `
CREATE TABLE conversation_summaries (
  conversation_id text PRIMARY KEY,
  title text NOT NULL DEFAULT "",
  preview text NOT NULL DEFAULT "",
  step_count integer NOT NULL DEFAULT 0,
  last_modified_time datetime NOT NULL,
  workspace_uris text NOT NULL,
  status text NOT NULL DEFAULT "",
  parent_conversation_id text NOT NULL DEFAULT "",
  not_fully_idle numeric NOT NULL DEFAULT false,
  killed numeric NOT NULL DEFAULT false,
  last_user_input_time datetime NOT NULL
);
CREATE TABLE conversations_fts (conversation_id text, title text);
CREATE TABLE conversation_parents (conversation_id TEXT PRIMARY KEY, parent_id TEXT NOT NULL);
INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES
  ('` + parentID + `','DB 标题','DB 预览',5,'2026-11-28 10:33:23.448261955+00:00','["file:///workspace/real-proj"]','CASCADE_RUN_STATUS_IDLE','',0,'2026-11-28 10:19:49.865945581+00:00'),
  ('` + childID + `','','',3,'2026-11-28 10:34:00.000000000+00:00','["file:///workspace/real-proj"]','CASCADE_RUN_STATUS_IDLE','` + parentID + `',0,'0001-01-01 00:00:00+00:00'),
  ('` + runningID + `','运行中','正在执行',2,'2026-11-28 10:35:00.000000000+00:00','["file:///workspace/real-proj"]','CASCADE_RUN_STATUS_RUNNING','',1,'2026-11-28 10:34:30.000000000+00:00');
INSERT INTO conversations_fts VALUES ('` + parentID + `','DB 标题');
INSERT INTO conversation_parents VALUES ('` + childID + `','` + parentID + `');
`
	if out, err := exec.Command(sqliteBin, dbPath, schemaSQL).CombinedOutput(); err != nil {
		t.Fatalf("init sqlite failed: %v %s", err, out)
	}

	if got := SessionRunStatus(agyDir, parentID); got != "idle" {
		t.Fatalf("idle session status = %q, want idle", got)
	}
	if got := SessionRunStatus(agyDir, runningID); got != "busy" {
		t.Fatalf("running session status = %q, want busy", got)
	}

	listed := ListedTranscriptFiles(agyDir)
	if len(listed) != 2 {
		t.Fatalf("ListedTranscriptFiles 应过滤子代理，got %v", listed)
	}
	sum, ok, err := Summarize(agyDir, parentPath)
	if err != nil || !ok {
		t.Fatalf("Summarize failed: ok=%v err=%v", ok, err)
	}
	if sum.Title != "DB 标题" || sum.Preview != "DB 预览" || sum.Cwd != "/workspace/real-proj" || sum.Created == 0 {
		t.Fatalf("Summarize from DB mismatch: %+v", sum)
	}

	if err := Rename(agyDir, parentID, "同步改名"); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(sqliteBin, dbPath, "SELECT title FROM conversation_summaries WHERE conversation_id='"+parentID+"';").Output()
	if err != nil || strings.TrimSpace(string(out)) != "同步改名" {
		t.Fatalf("DB title after Rename = %q err=%v", string(out), err)
	}
	ftsTitleOut, err := exec.Command(sqliteBin, dbPath, "SELECT title FROM conversations_fts WHERE conversation_id='"+parentID+"';").Output()
	if err != nil || strings.TrimSpace(string(ftsTitleOut)) != "同步改名" {
		t.Fatalf("FTS title after Rename = %q err=%v", string(ftsTitleOut), err)
	}

	if _, err := Delete(agyDir, parentID); err != nil {
		t.Fatal(err)
	}
	cntOut, err := exec.Command(sqliteBin, dbPath, "SELECT count(*) FROM conversation_summaries WHERE conversation_id='"+parentID+"';").Output()
	if err != nil || strings.TrimSpace(string(cntOut)) != "0" {
		t.Fatalf("conversation_summaries row not deleted: %q err=%v", string(cntOut), err)
	}
	ftsOut, err := exec.Command(sqliteBin, dbPath, "SELECT count(*) FROM conversations_fts WHERE conversation_id='"+parentID+"';").Output()
	if err != nil || strings.TrimSpace(string(ftsOut)) != "0" {
		t.Fatalf("conversations_fts row not deleted: %q err=%v", string(ftsOut), err)
	}
}

func TestReadTimelineIgnoresInternalOrchestratorWorkerModel(t *testing.T) {
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	sid := "orch-session-1"
	logDir := filepath.Join(agyDir, "brain", sid, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tPath := filepath.Join(logDir, "transcript.jsonl")
	lines := strings.Join([]string{
		`{"step_index":0,"type":"USER_INPUT","content":"<USER_REQUEST>\n实现功能\n</USER_REQUEST>"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","model":"gemini-pro-orchestrator-neon","tool_calls":[{"id":"c1","name":"exit_plan_mode","args":{"plan":"\"step 1\""}}]}`,
		`{"step_index":2,"type":"GENERIC","source":"MODEL","status":"DONE","output":"plan exited"}`,
		`{"step_index":3,"type":"PLANNER_RESPONSE","model":"gemini-flash-worker-agy","content":"执行完成","input_tokens":100,"output_tokens":20}`,
	}, "\n") + "\n"
	if err := os.WriteFile(tPath, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	tl, err := ReadTimeline(tPath)
	if err != nil {
		t.Fatal(err)
	}
	if tl.Model != "gemini-pro-orchestrator-neon" {
		t.Fatalf("tl.Model = %q, want gemini-pro-orchestrator-neon", tl.Model)
	}
	for _, ev := range tl.Events {
		if ev.Message != nil && strings.Contains(ev.Message.Model, "worker-agy") {
			t.Fatalf("assistant event leaked internal worker model: %q", ev.Message.Model)
		}
	}

	lines += `{"step_index":4,"type":"PLANNER_RESPONSE","model":"gemini-4-carbon","content":"切换后"}` + "\n"
	if err := os.WriteFile(tPath, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	tl2, err := ReadTimeline(tPath)
	if err != nil {
		t.Fatal(err)
	}
	if tl2.Model != "gemini-4-carbon" {
		t.Fatalf("tl2.Model = %q, want gemini-4-carbon", tl2.Model)
	}
}

func TestToolResultsPairedByCallIDOutOfOrder(t *testing.T) {
	agyDir := t.TempDir()
	parentID := "aaaaaaaa-1111-2222-3333-444444444444"
	childID := "bbbbbbbb-1111-2222-3333-444444444444"
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-flash","content":"ok","input_tokens":700,"output_tokens":7}`,
	)
	parentPath := writeTestTranscript(t, agyDir, parentID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>go</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-pro","tool_calls":[{"id":"call-view","name":"view_file","args":{"AbsolutePath":"/tmp/a"}},{"id":"call-sub","name":"invoke_subagent","args":{"Role":"research","Prompt":"查一下"}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-sub","content":"subagent `+childID+` finished"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-view","content":"file body"}`,
	)
	if got := HistoryUsage(agyDir, parentPath).ByCall["call-sub"]["gemini-4-flash"][0]; got != 700 {
		t.Fatalf("HistoryUsage.ByCall[call-sub] input = %d, want 700", got)
	}
	scan := NewSharedCache().ReadIncrementalScan(agyDir, parentID)
	if scan == nil || len(scan.invokedCalls) != 1 || scan.invokedCalls[0].callID != "call-sub" || scan.invokedCalls[0].childID != childID {
		t.Fatalf("ReadIncrementalScan calls = %+v", scan)
	}
}

// SessionStart hook 注入的那一步照它在记录里的位置显示：第一条用户消息之后、回答之前（步骤照 agy 1.5.21 写出的样子）。
// PreInvocation hook 注入的、后台任务结果里引到同一句话的都不算。
func TestReadTimelineShowsSessionStartHookInPlace(t *testing.T) {
	const opening = `The following is a <SYSTEM_MESSAGE> not actually sent by the user. It is provided by the system as important information to pay attention to.\n\n<SYSTEM_MESSAGE>\n`
	tPath := writeTestTranscript(t, t.TempDir(), "hook-session-1",
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n你好\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","content":"`+opening+`The following system message was injected by a SessionStart hook:\n仓库信息\n第二行\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":2,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","content":"`+opening+`The following system message was injected by a SessionStart hook:\n仓库信息\n第二行\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":3,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","content":"`+opening+`The following system message was injected by a PreInvocation hook:\n每轮都有的\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-neon","content":"嗯"}`,
		`{"step_index":5,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"`+opening+`[Message] content=Task finished with result:\nwas injected by a SessionStart hook:\n命令输出里引到的\n</SYSTEM_MESSAGE>"}`)
	tl, err := ReadTimeline(tPath)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ev := range tl.Events {
		kind := ev.Type
		if ev.Subtype == "hook_context" {
			kind = "hook:" + ev.HookEvent + ":" + ev.Text
		}
		got = append(got, kind)
	}
	if want := []string{"user", "hook:SessionStart:仓库信息\n第二行", "assistant"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("事件 %q，应为 %q", got, want)
	}
}

func TestPathsUnderRootHome(t *testing.T) {
	for _, home := range []string{"/", ""} {
		for _, tc := range []struct{ name, got, want string }{
			{"Dir", Dir(home), "/.gemini/antigravity-cli"},
			{"ConfigDir", ConfigDir(home), "/.gemini/config"},
			{"MCPConfigPath", MCPConfigPath(home), "/.gemini/config/mcp_config.json"},
			{"ModelCatalogCachePath", ModelCatalogCachePath(home), "/.local/state/zeta-agy-accounts/model-catalog.json"},
		} {
			if tc.got != tc.want {
				t.Errorf("home=%q %s = %q，want %q", home, tc.name, tc.got, tc.want)
			}
		}
	}
	for _, home := range []string{"/home/u", "/home/u/"} {
		if got := Dir(home); got != "/home/u/.gemini/antigravity-cli" {
			t.Errorf("Dir(%q) = %q", home, got)
		}
		if got := ConfigDir(home); got != "/home/u/.gemini/config" {
			t.Errorf("ConfigDir(%q) = %q", home, got)
		}
		if got := MCPConfigPath(home); got != "/home/u/.gemini/config/mcp_config.json" {
			t.Errorf("MCPConfigPath(%q) = %q", home, got)
		}
	}
}

func TestSummarizeFormatsShellPreview(t *testing.T) {
	agyDir := t.TempDir()
	path := writeTestTranscript(t, agyDir, "11111111-1111-4111-8111-111111111199",
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T10:00:00Z","content":"<USER_REQUEST>\n<bash-input>git status</bash-input>\n<bash-stdout>clean\n</bash-stdout><bash-stderr></bash-stderr>\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-07T10:00:02Z","model":"gemini-4-neon","content":"工作区干净"}`,
	)
	sum, ok, err := Summarize(agyDir, path)
	if err != nil || !ok {
		t.Fatalf("Summarize = %+v, %v, %v", sum, ok, err)
	}
	if sum.Preview != "! git status" {
		t.Fatalf("Preview = %q, want %q", sum.Preview, "! git status")
	}
	role, txt, hit := SearchTranscript(context.Background(), path, "! git")
	if !hit || role != "user" || txt != "! git status" {
		t.Fatalf("SearchTranscript = (%q, %q, %v), want (user, ! git status, true)", role, txt, hit)
	}
}

func TestWriteZetaMetaPreservesAndClearsEffort(t *testing.T) {
	agyDir := t.TempDir()
	sid := "11111111-2222-3333-4444-555555555566"
	if err := os.MkdirAll(filepath.Join(agyDir, "brain", sid), 0o755); err != nil {
		t.Fatal(err)
	}

	WriteZetaMeta(agyDir, sid, ZetaMeta{Cwd: "/w", Model: "gemini-4-neon", Effort: "xhigh"})
	WriteZetaMeta(agyDir, sid, ZetaMeta{Title: "新标题"})
	got := ReadZetaMeta(agyDir, sid)
	if got.Title != "新标题" || got.Model != "gemini-4-neon" || got.Effort != "xhigh" {
		t.Fatalf("只更新标题后应保留 Effort：%#v", got)
	}

	UpdateZetaMeta(agyDir, sid, func(m *ZetaMeta) {
		m.Model = "gemini-pro-orchestrator-neon"
		m.Effort = ""
	})
	got = ReadZetaMeta(agyDir, sid)
	if got.Model != "gemini-pro-orchestrator-neon" || got.Effort != "" || got.Title != "新标题" {
		t.Fatalf("UpdateZetaMeta 后应清空 Effort 且保留其余字段：%#v", got)
	}

	done := make(chan struct{}, 2)
	go func() {
		for range 20 {
			WriteZetaMeta(agyDir, sid, ZetaMeta{Title: "并发标题"})
		}
		done <- struct{}{}
	}()
	go func() {
		for range 20 {
			WriteZetaMeta(agyDir, sid, ZetaMeta{Model: "gemini-4-neon", Effort: "high"})
		}
		done <- struct{}{}
	}()
	<-done
	<-done
	got = ReadZetaMeta(agyDir, sid)
	if got.Title != "并发标题" || got.Model != "gemini-4-neon" || got.Effort != "high" {
		t.Fatalf("并发合并写元数据丢失字段：%#v", got)
	}
}

func TestCommandWithTaskIsPreview(t *testing.T) {
	p, _, _, _, _ := scanHead([]byte(`{"type":"USER_INPUT","content":"<USER_REQUEST>/skill 整理数据</USER_REQUEST>"}
{"type":"USER_INPUT","content":"是的"}`))
	if p != "/skill 整理数据" {
		t.Fatal(p)
	}
}

func TestSummarizeSquashesMultilinePreview(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "aaaaaaaa-1111-4222-8333-444444444444"
	tPath := TranscriptPath(agyDir, sid)
	if err := os.MkdirAll(filepath.Dir(tPath), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"USER_INPUT","created_at":"2026-12-08T10:00:00Z","content":"<USER_REQUEST>\n第一行\n\n  第二行\t第三列\n</USER_REQUEST>"}` + "\n"
	if err := os.WriteFile(tPath, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, ok, err := Summarize(agyDir, tPath)
	if err != nil || !ok || sum.Preview != "第一行 第二行 第三列" {
		t.Fatalf("Preview 未压单行：sum=%+v ok=%v err=%v", sum, ok, err)
	}
}

func TestConcurrentAnnotationUpdatesPreserveAllFields(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "aaaaaaaa-1111-4222-8333-444444444455"
	done := make(chan error, 3)
	go func() {
		for range 20 {
			if err := SetAnnotationTitle(agyDir, sid, "新的 名字"); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	go func() {
		for range 20 {
			if err := SetAnnotationArchived(agyDir, sid, true); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	go func() {
		for range 20 {
			if err := SetAnnotationPinned(agyDir, sid, true); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for range 3 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	got := ReadAnnotation(agyDir, sid)
	if got.Title != "新的 名字" || !got.Archived || !got.Pinned {
		t.Fatalf("并发写 annotation 丢失字段：%#v", got)
	}
}

func TestSessionRunStatusWaitingAndDescendantSubagent(t *testing.T) {
	requireSQLite(t)
	sqliteBin := fsutil.SQLite3Path()
	agyDir := t.TempDir()
	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	sqlExec := func(stmt string) {
		t.Helper()
		if out, err := exec.Command(sqliteBin, dbPath, stmt).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3: %v %s", err, out)
		}
		invalidateDBCache(agyDir)
	}
	const (
		waitID       = "10000000-1111-4222-8333-444444444444"
		parentID     = "20000000-1111-4222-8333-444444444444"
		childID      = "30000000-1111-4222-8333-444444444444"
		grandChildID = "40000000-1111-4222-8333-444444444444"
		siblingRunID = "45000000-1111-4222-8333-444444444444"
		cycleA       = "50000000-1111-4222-8333-444444444444"
		cycleB       = "60000000-1111-4222-8333-444444444444"
	)
	sqlExec(`
CREATE TABLE conversation_summaries (
  conversation_id text PRIMARY KEY,
  title text NOT NULL DEFAULT "",
  preview text NOT NULL DEFAULT "",
  step_count integer NOT NULL DEFAULT 0,
  last_modified_time datetime NOT NULL,
  workspace_uris text NOT NULL,
  status text NOT NULL DEFAULT "",
  parent_conversation_id text NOT NULL DEFAULT "",
  not_fully_idle numeric NOT NULL DEFAULT false,
  killed numeric NOT NULL DEFAULT false,
  last_user_input_time datetime NOT NULL
);
INSERT INTO conversation_summaries (conversation_id, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, killed, last_user_input_time) VALUES
  ('` + waitID + `','2026-12-22 01:00:00+00:00','[]','CASCADE_RUN_STATUS_WAITING_FOR_USER','',0,0,'2026-12-22 01:00:00+00:00'),
  ('` + parentID + `','2026-12-22 01:00:00+00:00','[]','CASCADE_RUN_STATUS_IDLE','',0,0,'2026-12-22 01:00:00+00:00'),
  ('` + childID + `','2026-12-22 01:00:01+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + parentID + `',0,0,''),
  ('` + grandChildID + `','2026-12-22 01:00:02+00:00','[]','CASCADE_RUN_STATUS_WAITING_FOR_USER','` + childID + `',0,0,''),
  ('` + siblingRunID + `','2026-12-22 01:00:03+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + childID + `',0,0,''),
  ('` + cycleA + `','2026-12-22 01:00:00+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + cycleB + `',0,0,''),
  ('` + cycleB + `','2026-12-22 01:00:00+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + cycleA + `',0,0,'');
`)

	if isRowRunning(dbSummaryRow{Status: "CASCADE_RUN_STATUS_WAITING_FOR_USER"}) {
		t.Fatal("WAITING_FOR_USER 不应被 isRowRunning 判为活跃运行中")
	}
	if !isRowWaiting(dbSummaryRow{Status: "CASCADE_RUN_STATUS_WAITING_FOR_USER"}) {
		t.Fatal("WAITING_FOR_USER 应被 isRowWaiting 识别")
	}
	if got := SessionRunStatus(agyDir, waitID); got != sessionproto.StatusWaiting {
		t.Fatalf("WAITING_FOR_USER status = %q, want waiting", got)
	}
	if got := SessionRunStatus(agyDir, parentID); got != sessionproto.StatusWaiting {
		t.Fatalf("后代子代理 WAITING_FOR_USER 时父会话应为 waiting，实得 %q", got)
	}
	if got := SessionRunStatus(agyDir, cycleA); got != sessionproto.StatusIdle {
		t.Fatalf("环状 parent_conversation_id 不应死循环且应为 idle，实得 %q", got)
	}

	// 同级后代存在 RUNNING 时，busy 优先级高于 waiting。
	sqlExec(`UPDATE conversation_summaries SET status = 'CASCADE_RUN_STATUS_RUNNING' WHERE conversation_id = '` + siblingRunID + `';`)
	if got := SessionRunStatus(agyDir, parentID); got != sessionproto.StatusBusy {
		t.Fatalf("同时存在 waiting 与 running 后代时父会话应为 busy，实得 %q", got)
	}
	sqlExec(`UPDATE conversation_summaries SET status = 'CASCADE_RUN_STATUS_IDLE' WHERE conversation_id = '` + siblingRunID + `';`)

	// 后代被标记 killed=1 后不应继续把父会话判等待。
	sqlExec(`UPDATE conversation_summaries SET killed = 1 WHERE conversation_id = '` + grandChildID + `';`)
	if got := SessionRunStatus(agyDir, parentID); got != sessionproto.StatusIdle {
		t.Fatalf("后代已 killed 后父会话应为 idle，实得 %q", got)
	}
}

// 回归验证：多子节点且均带孙节点时，hasRunningDescendant 绝不能覆写全局缓存 children[rootID] 的底层数组，且并发读无数据竞争。
func TestHasRunningDescendantDoesNotMutateCachedChildrenSlice(t *testing.T) {
	requireSQLite(t)
	sqliteBin := fsutil.SQLite3Path()
	agyDir := t.TempDir()
	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	const (
		rootID = "10000000-aaaa-4222-8333-444444444444"
		childA = "20000000-aaaa-4222-8333-444444444444"
		childB = "30000000-aaaa-4222-8333-444444444444"
		childC = "40000000-aaaa-4222-8333-444444444444"
		grandA = "50000000-aaaa-4222-8333-444444444444"
		grandB = "60000000-aaaa-4222-8333-444444444444"
		grandC = "70000000-aaaa-4222-8333-444444444444"
	)
	stmt := `
CREATE TABLE conversation_summaries (
  conversation_id text PRIMARY KEY,
  title text NOT NULL DEFAULT "",
  preview text NOT NULL DEFAULT "",
  step_count integer NOT NULL DEFAULT 0,
  last_modified_time datetime NOT NULL,
  workspace_uris text NOT NULL,
  status text NOT NULL DEFAULT "",
  parent_conversation_id text NOT NULL DEFAULT "",
  not_fully_idle numeric NOT NULL DEFAULT false,
  killed numeric NOT NULL DEFAULT false,
  last_user_input_time datetime NOT NULL
);
INSERT INTO conversation_summaries (conversation_id, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, killed, last_user_input_time) VALUES
  ('` + rootID + `','2026-12-22 01:00:00+00:00','[]','CASCADE_RUN_STATUS_IDLE','',0,0,'2026-12-22 01:00:00+00:00'),
  ('` + childA + `','2026-12-22 01:00:01+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + rootID + `',0,0,''),
  ('` + childB + `','2026-12-22 01:00:02+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + rootID + `',0,0,''),
  ('` + childC + `','2026-12-22 01:00:03+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + rootID + `',0,0,''),
  ('` + grandA + `','2026-12-22 01:00:04+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + childA + `',0,0,''),
  ('` + grandB + `','2026-12-22 01:00:05+00:00','[]','CASCADE_RUN_STATUS_IDLE','` + childB + `',0,0,''),
  ('` + grandC + `','2026-12-22 01:00:06+00:00','[]','CASCADE_RUN_STATUS_RUNNING','` + childC + `',0,0,'');
`
	if out, err := exec.Command(sqliteBin, dbPath, stmt).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v %s", err, out)
	}
	invalidateDBCache(agyDir)

	cached := readDB(agyDir).children[rootID]
	before := slices.Clone(cached)
	if len(before) != 3 {
		t.Fatalf("children[rootID] = %v, want 3 direct children", before)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if got := SessionRunStatus(agyDir, rootID); got != sessionproto.StatusBusy {
					t.Errorf("SessionRunStatus = %q, want busy", got)
				}
			}
		}()
	}
	wg.Wait()

	after := readDB(agyDir).children[rootID]
	if !slices.Equal(after, before) {
		t.Fatalf("缓存 children 切片被原地修改：got %v, want %v", after, before)
	}
}

func TestSearchTranscriptStripsNextSuggestion(t *testing.T) {
	agyDir := t.TempDir()
	path := writeTestTranscript(t, agyDir, "11111111-1111-4111-8111-111111111198",
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T10:00:00Z","content":"<USER_REQUEST>\n检查构建\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-07T10:00:02Z","model":"gemini-4-neon","content":"构建已经通过，详见可见正文。\n<!--zeta-next: 仅隐藏建议词XYZ 与 真实后续词-->"}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-07T10:00:05Z","model":"gemini-4-neon","content":"示例：\n    <!--zeta-next: 缩进代码块保留词-->\n`+"```"+`html\n<!--zeta-next: 围栏代码块保留词-->\n`+"```"+`\n<!--zeta-next: 第二隐藏词-->"}`,
		`{"step_index":3,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T10:00:08Z","content":"<USER_REQUEST>\n展开真实后续词的细节\n</USER_REQUEST>"}`,
	)

	if role, txt, hit := SearchTranscript(context.Background(), path, "仅隐藏建议词xyz"); hit {
		t.Fatalf("仅隐藏注释不应命中，实得 (%q, %q)", role, txt)
	}
	if role, txt, hit := SearchTranscript(context.Background(), path, "第二隐藏词"); hit {
		t.Fatalf("第二隐藏注释不应命中，实得 (%q, %q)", role, txt)
	}

	role, txt, hit := SearchTranscript(context.Background(), path, "详见可见正文")
	if !hit || role != "assistant" || strings.Contains(txt, "zeta-next") || strings.Contains(txt, "仅隐藏建议词XYZ") {
		t.Fatalf("命中可见正文不应泄漏隐藏注释：(%q, %q, %v)", role, txt, hit)
	}

	// 代码块与 4 空格缩进代码内的注释必须原样保留可搜
	for _, needle := range []string{"缩进代码块保留词", "围栏代码块保留词"} {
		if r, _, ok := SearchTranscript(context.Background(), path, needle); !ok || r != "assistant" {
			t.Fatalf("代码块内注释 %q 应保留可搜，实得 (%q, %v)", needle, r, ok)
		}
	}

	// 首条助手仅注释命中时应跳过并继续流式命中后续真实用户消息
	role, txt, hit = SearchTranscript(context.Background(), path, "真实后续词")
	if !hit || role != "user" || !strings.Contains(txt, "展开真实后续词的细节") {
		t.Fatalf("应跳过隐藏注释命中后续用户消息：(%q, %q, %v)", role, txt, hit)
	}
}

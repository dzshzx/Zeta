package codexstore

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/klauspost/compress/zstd"
)

const (
	testSID1 = "019b1234-5678-7abc-def0-111111111111"
	testSID2 = "019b1234-5678-7abc-def0-222222222222"
)

func sampleRolloutLines(sid, cwd, userText, assistantText string) string {
	lines := []string{
		`{"ordinal":1,"timestamp":"2026-12-05T10:00:00.000Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sid + `","cwd":"` + cwd + `","timestamp":"2026-12-05T10:00:00.000Z","cli_version":"0.174.0"}}`,
		`{"ordinal":2,"timestamp":"2026-12-05T10:00:01.000Z","type":"turn_context","payload":{"turn_id":"t1","cwd":"` + cwd + `","model":"gpt-5.4","effort":"high"}}`,
		`{"ordinal":3,"timestamp":"2026-12-05T10:00:01.100Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>ignored</environment_context>"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-05T10:00:02.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"` + userText + `"}]}}`,
		`{"ordinal":5,"timestamp":"2026-12-05T10:00:03.000Z","type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"Checking repo files"}]}}`,
		`{"ordinal":6,"timestamp":"2026-12-05T10:00:04.000Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"call_1","name":"exec_command","input":{"cmd":"git status"}}}`,
		`{"ordinal":7,"timestamp":"2026-12-05T10:00:05.000Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_1","output":"On branch master"}}`,
		`{"ordinal":8,"timestamp":"2026-12-05T10:00:06.000Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":1200,"cached_input_tokens":300,"output_tokens":150,"reasoning_output_tokens":50,"total_tokens":1700}}}}`,
		`{"ordinal":9,"timestamp":"2026-12-05T10:00:07.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + assistantText + `"}]}}`,
		`{"ordinal":10,"timestamp":"2026-12-05T10:00:08.000Z","type":"compacted","payload":{}}`,
	}
	return strings.Join(lines, "\n") + "\n"
}

func writeZst(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	if err := os.WriteFile(path, enc.EncodeAll([]byte(content), nil), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseAndListRollouts(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)

	p1 := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-00-00-"+testSID1+".jsonl")
	p2 := filepath.Join(codexDir, "sessions", "2026", "12", "04", "rollout-2026-12-04T09-00-00-"+testSID2+".jsonl.zst")

	if err := os.MkdirAll(filepath.Dir(p1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p1, []byte(sampleRolloutLines(testSID1, "/work/a", "Fix bug alpha", "Fixed alpha")), 0o644); err != nil {
		t.Fatal(err)
	}
	writeZst(t, p2, sampleRolloutLines(testSID2, "/work/b", "Explain zstd rollout", "Compressed response beta"))

	for _, tc := range []struct {
		path string
		id   string
	}{
		{p1, testSID1},
		{p2, testSID2},
	} {
		dir, id, ok := ParseTranscriptPath(tc.path)
		if !ok || dir != codexDir || id != tc.id {
			t.Fatalf("ParseTranscriptPath(%q) = (%q, %q, %v), want (%q, %q, true)", tc.path, dir, id, ok, codexDir, tc.id)
		}
		if gotID, ok := SessionIDFromTranscript(codexDir, tc.path); !ok || gotID != tc.id {
			t.Fatalf("SessionIDFromTranscript = (%q, %v)", gotID, ok)
		}
	}

	if _, _, ok := ParseTranscriptPath("/tmp/not-codex/foo.jsonl"); ok {
		t.Fatal("unexpected parse success for non-codex path")
	}

	listed := ListedTranscriptFiles(codexDir)
	if len(listed) != 2 {
		t.Fatalf("ListedTranscriptFiles = %v, want 2 files", listed)
	}
	if named := RecordsNamed(codexDir, testSID2); len(named) != 1 || named[0] != p2 {
		t.Fatalf("RecordsNamed(%s) = %v, want [%s]", testSID2, named, p2)
	}
	if dirs := WatchDirs(codexDir, 10); len(dirs) < 4 {
		t.Fatalf("WatchDirs too short: %v", dirs)
	}
}

func TestSummarizeTimelineSearchRenameDelete(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)

	p1 := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-00-00-"+testSID1+".jsonl")
	p2 := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T11-00-00-"+testSID2+".jsonl.zst")

	if err := os.MkdirAll(filepath.Dir(p1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p1, []byte(sampleRolloutLines(testSID1, "/work/plain", "Hello plain jsonl", "Plain reply")), 0o644); err != nil {
		t.Fatal(err)
	}
	writeZst(t, p2, sampleRolloutLines(testSID2, "/work/zst", "Hello compressed zstd", "Compressed reply"))

	if err := Rename(codexDir, testSID2, "My Custom Codex Title"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if got := ReadTitle(codexDir, testSID2); got != "My Custom Codex Title" {
		t.Fatalf("ReadTitle = %q", got)
	}
	if IndexStamp(codexDir) == "" {
		t.Fatal("expected non-empty IndexStamp after Rename")
	}

	for _, tc := range []struct {
		path    string
		id      string
		cwd     string
		title   string
		preview string
		needle  string
		role    string
	}{
		{p1, testSID1, "/work/plain", "", "Hello plain jsonl", "plain reply", "assistant"},
		{p2, testSID2, "/work/zst", "My Custom Codex Title", "Hello compressed zstd", "compressed zstd", "user"},
	} {
		sum, ok, err := Summarize(codexDir, tc.path)
		if err != nil || !ok {
			t.Fatalf("Summarize(%s) = %+v, %v, %v", tc.path, sum, ok, err)
		}
		if sum.ID != tc.id || sum.Cwd != tc.cwd || sum.Title != tc.title || sum.Preview != tc.preview || sum.Model != "gpt-5.4" {
			t.Fatalf("unexpected Summary: %+v", sum)
		}
		if sum.Created == 0 || sum.Replied < sum.Created {
			t.Fatalf("unexpected timestamps: created=%d replied=%d", sum.Created, sum.Replied)
		}

		tl, err := ReadTimeline(tc.path)
		if err != nil {
			t.Fatalf("ReadTimeline(%s): %v", tc.path, err)
		}
		if tl.Model != "gpt-5.4" || tl.Effort != "high" {
			t.Fatalf("unexpected timeline meta: model=%q effort=%q", tl.Model, tl.Effort)
		}
		if len(tl.Events) != 6 || len(tl.Owners) != 6 {
			t.Fatalf("got %d events (owners %d), want 6: %+v", len(tl.Events), len(tl.Owners), tl.Events)
		}
		u := tl.fullUsage("", nil, nil).Snapshot(nil)
		if u.Total != (usage.Tokens{Input: 900, CacheRead: 300, Output: 150}) || u.Compactions != 1 {
			t.Fatalf("unexpected usage: %+v", u)
		}

		role, text, found := SearchTranscript(context.Background(), tc.path, tc.needle)
		if !found || role != tc.role || !strings.Contains(strings.ToLower(text), tc.needle) {
			t.Fatalf("SearchTranscript(%q) = (%q, %q, %v)", tc.needle, role, text, found)
		}
	}

	had, err := Delete(codexDir, testSID2)
	if err != nil || !had {
		t.Fatalf("Delete = (%v, %v), want (true, nil)", had, err)
	}
	if len(RecordsNamed(codexDir, testSID2)) != 0 {
		t.Fatal("expected deleted session to have no remaining records")
	}
}

func TestCmdlineMatching(t *testing.T) {
	cases := []struct {
		argv []string
		want bool
		sid  string
	}{
		{[]string{"codex"}, true, ""},
		{[]string{"/usr/local/bin/codex", "app-server", "--listen", "stdio://"}, true, ""},
		{[]string{"codex", "resume", testSID1}, true, testSID1},
		{[]string{"/path/to/zeta-helper", "host-run", "--harness", "codex", "--", "--resume", testSID2}, true, testSID2},
		{[]string{"/path/to/zeta-helper", "host-run", "--harness=codex", "--", "--resume", testSID2}, true, testSID2},
		{[]string{"/path/to/zeta-helper", "host-run", "--harness", "agy", "--", "--resume", testSID2}, false, testSID2},
		{[]string{"codex", "--version"}, false, ""},
		{[]string{"codex", "login", "status"}, false, ""},
		// Codex 自管的远程控制后台服务与看门进程（实机 codex 0.175 的真实命令行）不算会话
		{[]string{"/opt/codex/bin/codex", "app-server", "--remote-control", "--listen", "unix://", "--analytics-default-enabled", "--managed-daemon"}, false, ""},
		{[]string{"/opt/codex/bin/codex", "app-server", "daemon", "pid-update-loop"}, false, ""},
		{[]string{"codex", "app-server", "daemon", "restart"}, false, ""},
		{[]string{"claude", "-p"}, false, ""},
	}
	for _, tc := range cases {
		if got := IsCodexSessionCmdline(tc.argv); got != tc.want {
			t.Errorf("IsCodexSessionCmdline(%v) = %v, want %v", tc.argv, got, tc.want)
		}
		if got := SessionIDFromCmdline(tc.argv); got != tc.sid {
			t.Errorf("SessionIDFromCmdline(%v) = %q, want %q", tc.argv, got, tc.sid)
		}
	}
}

func TestReadTimelineSpecialItemsAndRawTools(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(Dir(home), "sessions", "2026", "12", "05", "rollout-2026-12-05T10-00-00-"+testSID1+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"ordinal":1,"timestamp":"2026-12-05T10:00:00Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"c1","name":"exec","input":"ls -la"}}`,
		`{"ordinal":2,"timestamp":"2026-12-05T10:00:01Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"c2","name":"apply_patch","input":"*** Begin Patch\n*** Update File: foo/bar.go\n@@\n-a\n+b\n*** End Patch"}}`,
		`{"ordinal":3,"timestamp":"2026-12-05T10:00:02Z","type":"response_item","payload":{"type":"web_search_call","call_id":"c3","action":{"type":"open_page","url":"https://example.com"}}}`,
		`{"ordinal":4,"timestamp":"2026-12-05T10:00:03Z","type":"response_item","payload":{"type":"local_shell_call","call_id":"c4","action":{"command":["git","diff"],"working_directory":"/repo"}}}`,
		`{"ordinal":5,"timestamp":"2026-12-05T10:00:04Z","type":"response_item","payload":{"type":"image_generation_call","call_id":"c5","revised_prompt":"blue sky","result":"/tmp/sky.png"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(p)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	if len(tl.Events) != 6 {
		t.Fatalf("got %d events, want 6: %+v", len(tl.Events), tl.Events)
	}
	toolInput := func(idx int) (string, map[string]any) {
		blk := tl.Events[idx].Message.Content.Blocks[0]
		var in map[string]any
		if err := json.Unmarshal(blk.Input, &in); err != nil {
			t.Fatalf("event %d input %s: %v", idx, blk.Input, err)
		}
		return blk.Name, in
	}
	if name, in := toolInput(0); name != "exec" || in["command"] != "ls -la" {
		t.Errorf("event 0 = (%q, %+v)", name, in)
	}
	if name, in := toolInput(1); name != "apply_patch" || in["path"] != "foo/bar.go" {
		t.Errorf("event 1 = (%q, %+v)", name, in)
	}
	if name, in := toolInput(2); name != "_fetch" || in["url"] != "https://example.com" {
		t.Errorf("event 2 = (%q, %+v)", name, in)
	}
	if name, in := toolInput(3); name != "shell_command" || in["command"] != "git diff" {
		t.Errorf("event 3 = (%q, %+v)", name, in)
	}
	if name, in := toolInput(4); name != "image_generation" || in["revisedPrompt"] != "blue sky" {
		t.Errorf("event 4 = (%q, %+v)", name, in)
	}
}

func TestSubagentIncrementalSeedZstAndUsage(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	home := t.TempDir()
	codexDir := Dir(home)
	parentID := testSID1
	childID := testSID2
	grandChildID := "019b1234-5678-7abc-def0-333333333333"

	childLines := []string{
		`{"ordinal":1,"timestamp":"2026-12-05T10:00:01Z","type":"session_meta","payload":{"id":"` + childID + `","cwd":"/repo","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + parentID + `","agent_nickname":"Child","agent_role":"worker"}}}}}`,
		`{"ordinal":2,"timestamp":"2026-12-05T10:00:01Z","type":"turn_context","payload":{"model":"gpt-5.3-codex","effort":"medium"}}`,
		`{"ordinal":3,"timestamp":"2026-12-05T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"First child prompt"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-05T10:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"sub-nested","name":"spawn_agent","arguments":"{\"prompt\":\"nested\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-05T10:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"sub-nested","output":"{\"agent_id\":\"` + grandChildID + `\"}"}}`,
		`{"ordinal":6,"timestamp":"2026-12-05T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":500,"cached_input_tokens":100,"output_tokens":40}}}}`,
		`{"ordinal":7,"timestamp":"2026-12-05T10:00:06Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Child finished"}]}}`,
	}
	childPath := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-00-01-"+childID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(childPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(childPath, []byte(strings.Join(childLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Grandchild stored as compressed .jsonl.zst
	grandLines := strings.Join([]string{
		`{"ordinal":1,"timestamp":"2026-12-05T10:00:03Z","type":"turn_context","payload":{"model":"gpt-5.2-codex","effort":"low","service_tier":"priority"}}`,
		`{"ordinal":2,"timestamp":"2026-12-05T10:00:03Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Nested prompt"}]}}`,
		`{"ordinal":3,"timestamp":"2026-12-05T10:00:04Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":250,"cached_input_tokens":50,"output_tokens":20}}}}`,
		`{"ordinal":4,"timestamp":"2026-12-05T10:00:04Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Nested done"}]}}`,
	}, "\n") + "\n"
	grandPath := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-00-03-"+grandChildID+".jsonl.zst")
	writeZst(t, grandPath, grandLines)

	parentPath := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-00-00-"+parentID+".jsonl")
	parentLines := strings.Join([]string{
		`{"ordinal":1,"timestamp":"2026-12-05T10:00:00Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"high"}}`,
		`{"ordinal":2,"timestamp":"2026-12-05T10:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"call-1","name":"spawn_agent","arguments":"{\"agent_type\":\"worker\",\"prompt\":\"First child prompt\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-05T10:00:06Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call-1","output":"{\"agent_id\":\"` + childID + `\"}"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(parentPath, []byte(parentLines), 0o644); err != nil {
		t.Fatal(err)
	}

	// Incremental chunked parse: split after line 3 so chunk 2 must seed model/effort/hasPrompt from lines 0..2.
	chunk1 := []byte(strings.Join(childLines[:3], "\n") + "\n")
	chunk2 := []byte(strings.Join(childLines[3:], "\n") + "\n")
	ev1, line1 := subagentChunkEventsUncached(childPath, chunk1, 0)
	if line1 != 3 || len(ev1) != 1 || !ev1[0].Prompt {
		t.Fatalf("chunk1 = (%+v, %d)", ev1, line1)
	}
	ev2, line2 := subagentChunkEventsUncached(childPath, chunk2, line1)
	if line2 != 7 || len(ev2) != 3 {
		t.Fatalf("chunk2 = (%+v, %d)", ev2, line2)
	}
	if ev2[1].ToolUseResult == nil || ev2[1].ToolUseResult.AgentID != grandChildID {
		t.Fatalf("expected nested agentId on tool_result: %+v", ev2[1])
	}
	if ev2[2].Message.Model != "gpt-5.3-codex" || ev2[2].Effort != "medium" {
		t.Fatalf("chunk2 lost seeded model/effort: %+v", ev2[2])
	}

	gf, ok := NewAgentTreeReader().FindSubagent(codexDir, "sub-nested", grandChildID, []string{parentID, childID})
	if !ok || gf.Path != grandPath || gf.Meta.AgentID != grandChildID {
		t.Fatalf("FindSubagent(grandchild) = (%+v, %v)", gf, ok)
	}
	zev, _, _, err := (*SubagentCache)(nil).SubagentArchiveEvents(grandPath)
	if err != nil {
		t.Fatalf("SubagentArchiveEvents: %v", err)
	}
	if len(zev) != 2 || !zev[0].Prompt || zev[1].Message.Content.Flatten() != "Nested done" {
		t.Fatalf("zst subagent events = %+v", zev)
	}

	tl, err := ReadTimeline(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	tracker, stats := tl.ConversationUsage(codexDir)
	if got := stats.ByCall["call-1"]["gpt-5.3-codex"]; got != [3]int64{400, 40, 100} {
		t.Fatalf("child usage = %v, want [400 40 100]", got)
	}
	if got := stats.ByCall["call-1"]["gpt-5.2-codex"]; got != [3]int64{200, 20, 50} {
		t.Fatalf("grandchild usage = %v, want [200 20 50]", got)
	}
	if got := tracker.Snapshot(nil).TotalCost; got == nil || math.Abs(*got-0.002555) > 1e-12 {
		t.Fatal("两级子代理的费用之和应为 0.002555 美元")
	}
}

func TestSummarizeFormatsShellPreview(t *testing.T) {
	codexDir := t.TempDir()
	const sid = "019c8e12-3456-7000-8000-000000000099"
	p := filepath.Join(codexDir, "sessions", "2026", "12", "07", "rollout-2026-12-07T10-00-00-"+sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	body := strings.Join([]string{
		`{"ordinal":0,"timestamp":"2026-12-07T10:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cwd":"/w"}}`,
		`{"ordinal":1,"timestamp":"2026-12-07T10:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<bash-input>git status</bash-input>"},{"type":"input_text","text":"<bash-stdout>clean\n</bash-stdout><bash-stderr></bash-stderr>"}]}}`,
		`{"ordinal":2,"timestamp":"2026-12-07T10:00:02Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"干净"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, ok, err := Summarize(codexDir, p)
	if err != nil || !ok {
		t.Fatalf("Summarize = %+v, %v, %v", sum, ok, err)
	}
	if sum.Preview != "! git status" {
		t.Fatalf("Preview = %q, want %q", sum.Preview, "! git status")
	}
	role, txt, hit := SearchTranscript(context.Background(), p, "! git")
	if !hit || role != "user" || txt != "! git status" {
		t.Fatalf("SearchTranscript = (%q, %q, %v), want (user, ! git status, true)", role, txt, hit)
	}
}

func TestReadTimelinePhoneMCPForms(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(Dir(home), "sessions", "2026", "12", "07", "rollout-2026-12-07T10-00-00-"+testSID1+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"ordinal":1,"timestamp":"2026-12-07T10:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"fc-1","name":"mcp__zeta_phone_use__tap","arguments":"{\"match\":\"确定\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-07T10:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"fc-1","output":"ok"}}`,
		`{"ordinal":3,"timestamp":"2026-12-07T10:00:02Z","type":"response_item","payload":{"type":"mcp_tool_call","call_id":"mc-1","server":"zeta-phone-use","tool":"open_app","arguments":"{\"uri\":\"https://example.com\"}","output":"opened"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(p)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	if len(tl.Events) != 4 {
		t.Fatalf("got %d events, want 4: %+v", len(tl.Events), tl.Events)
	}

	b0 := tl.Events[0].Message.Content.Blocks[0]
	if b0.Name != "mcp__zeta_phone_use__tap" {
		t.Fatalf("function_call name = %q, want mcp__zeta_phone_use__tap", b0.Name)
	}
	look0 := transcript.PresentLook(b0.Name, b0.Input, "zh-Hans")
	if look0.PhoneTool != "tap" || look0.Icon != transcript.IconTap {
		t.Fatalf("function_call look = %+v, want PhoneTool=tap Icon=tap", look0)
	}

	b2 := tl.Events[2].Message.Content.Blocks[0]
	if b2.Name != "mcp__zeta-phone-use__open_app" {
		t.Fatalf("mcp_tool_call name = %q, want mcp__zeta-phone-use__open_app", b2.Name)
	}
	look2 := transcript.PresentLook(b2.Name, b2.Input, "zh-Hans")
	if look2.PhoneTool != "open_app" || look2.Icon != transcript.IconLink {
		t.Fatalf("mcp_tool_call look = %+v, want PhoneTool=open_app Icon=link", look2)
	}
}

func TestReadTimelineMCPToolCallObjectArgumentsAndResult(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(Dir(home), "sessions", "2026", "12", "07", "rollout-2026-12-07T11-00-00-"+testSID1+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"ordinal":1,"timestamp":"2026-12-07T11:00:00Z","type":"response_item","payload":{"type":"mcp_tool_call","call_id":"mc-obj","server":"zeta-phone-use","tool":"tap","arguments":{"match":"允许"},"result":{"ok":true}}}` + "\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(p)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	if len(tl.Events) != 2 {
		t.Fatalf("got %d events, want 2: %+v", len(tl.Events), tl.Events)
	}
	b0 := tl.Events[0].Message.Content.Blocks[0]
	var in map[string]any
	if err := json.Unmarshal(b0.Input, &in); err != nil {
		t.Fatalf("unmarshal tool_use input %s: %v", b0.Input, err)
	}
	if b0.Name != "mcp__zeta-phone-use__tap" || in["match"] != "允许" {
		t.Fatalf("unexpected tool_use block: name=%q in=%+v", b0.Name, in)
	}
	b1 := tl.Events[1].Message.Content.Blocks[0]
	if !strings.Contains(b1.Content.Text, `"ok":true`) {
		t.Fatalf("unexpected tool_result block: %+v", b1)
	}
}

func TestReadTimelinePreservesBigIntegersInToolInput(t *testing.T) {
	const big = "9007199254740993"
	home := t.TempDir()
	p := filepath.Join(Dir(home), "sessions", "2026", "12", "07", "rollout-2026-12-07T11-05-00-"+testSID1+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"ordinal":1,"timestamp":"2026-12-07T11:05:00Z","type":"response_item","payload":{"type":"function_call","call_id":"fc-big","name":"mcp__demo__fetch","arguments":"{\"id\":` + big + `}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-07T11:05:01Z","type":"response_item","payload":{"type":"mcp_tool_call","call_id":"mc-big","server":"demo","tool":"fetch","arguments":{"id":` + big + `}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(p)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	if len(tl.Events) < 2 {
		t.Fatalf("events = %+v", tl.Events)
	}
	for i, ev := range tl.Events {
		blk := ev.Message.Content.Blocks[0]
		detail := transcript.PresentTool(blk.Name, blk.Input, "zh-Hans").Detail
		if !strings.Contains(detail, big) || strings.Contains(detail, "9007199254740992") {
			t.Fatalf("event %d 丢失大整数精度：raw=%s detail=%s", i, blk.Input, detail)
		}
	}
}

func TestReadTimelineFiltersInjectedSkillMessage(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(Dir(home), "sessions", "2026", "12", "08", "rollout-2026-12-08T10-00-00-"+testSID1+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"ordinal":1,"timestamp":"2026-12-08T10:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"/demo-skill 帮我检查"}]}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T10:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<skill>\n<name>demo-skill</name>\n<path>/s/SKILL.md</path>\nAlways check.\n</skill>"}]}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T10:00:02Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"检查完成"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T10:00:03Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<skill> 标签怎么用？"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(p)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	if len(tl.Events) != 3 {
		t.Fatalf("应过滤掉注入块并保留用户手写 <skill> 提问，仅留 3 条，实得 %d 条：%+v", len(tl.Events), tl.Events)
	}
	if tl.Events[0].Type != "user" || tl.Events[0].Message.Content.Blocks[0].Text != "/demo-skill 帮我检查" {
		t.Fatalf("首条用户消息不对：%+v", tl.Events[0])
	}
	if tl.Events[2].Type != "user" || tl.Events[2].Message.Content.Blocks[0].Text != "<skill> 标签怎么用？" {
		t.Fatalf("用户手写 <skill> 消息被误滤：%+v", tl.Events[2])
	}
}

func TestReadTimelineSpeed(t *testing.T) {
	settings := func(tier string) string {
		return `{"timestamp":"2026-12-05T10:00:09.000Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol",` + tier + `"cwd":"/w"}}}` + "\n"
	}
	for _, tc := range []struct{ name, extra, want string }{
		{"没记过", "", ""},
		{"取最后一次", settings(`"service_tier":"priority",`) + settings(`"service_tier":"ultrafast",`), "ultrafast"},
		{"切回标准", settings(`"service_tier":"priority",`) + settings(``), sessionproto.SpeedStandard},
	} {
		path := filepath.Join(t.TempDir(), "rollout-2026-12-05T10-00-00-"+testSID1+".jsonl")
		if err := os.WriteFile(path, []byte(sampleRolloutLines(testSID1, "/w", "问", "答")+tc.extra), 0o644); err != nil {
			t.Fatal(err)
		}
		tl, err := ReadTimeline(path)
		if err != nil || tl.Speed != tc.want {
			t.Errorf("%s：速度档 %q，应为 %q（%v）", tc.name, tl.Speed, tc.want, err)
		}
	}
}

func TestConversationUsagePricesEachRecordedSpeed(t *testing.T) {
	lines := []string{
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"ultrafast"}}`,
		`{"type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol","service_tier":"ultrafast"}}}`,
		`{"type":"turn_context","payload":{"turn_id":"ultrafast","model":"gpt-6.2-sol","service_tier":null}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":2000000,"cached_input_tokens":1000000,"output_tokens":100000}}}}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"standard"}}`,
		`{"type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol"}}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":4000000,"cached_input_tokens":2000000,"output_tokens":200000}}}}`,
	}
	path := filepath.Join(t.TempDir(), "rollout-2026-12-05T10-00-00-"+testSID1+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	tracker, _ := tl.ConversationUsage("")
	s := tracker.Snapshot(nil)
	if len(s.Turns) != 2 || s.TotalCost == nil || math.Abs(*s.TotalCost-21.7) > 1e-9 {
		t.Fatalf("两轮总价应为 3.10 × 6 + 3.10：%+v", s)
	}
	for i, want := range []float64{18.6, 3.1} {
		if got := s.Turns[i].CostUSD; got == nil || math.Abs(*got-want) > 1e-9 {
			t.Fatalf("第 %d 轮费用 %+v，应为 %.2f", i+1, s.Turns[i], want)
		}
	}
}

func TestConversationUsageSubagentInheritedSpeedAndForkSpeedReset(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	codexDir := Dir(t.TempDir())
	const guardID = "019b1234-5678-7abc-def0-555555555555"
	const forkID = "019b1234-5678-7abc-def0-666666666666"
	write := func(sid string, lines ...string) string {
		p := filepath.Join(codexDir, "sessions", "2026", "12", "10", "rollout-2026-12-10T10-00-00-"+sid+".jsonl")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// 子代理 1：通过 subagent_history_start_ordinal 继承父会话 thread_settings_applied 的 ultrafast（6×），随后切回标准（1×）
	write(testSID2,
		`{"ordinal":0,"timestamp":"2026-12-10T10:00:01Z","type":"session_meta","payload":{"id":"`+testSID2+`","subagent_history_start_ordinal":2,"source":{"subagent":{"thread_spawn":{"parent_thread_id":"`+testSID1+`","agent_role":"worker"}}}}}`,
		`{"ordinal":1,"timestamp":"2026-12-10T10:00:01Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol","service_tier":"ultrafast"}}}`,
		`{"ordinal":2,"timestamp":"2026-12-10T10:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000000,"output_tokens":100000}}}}`,
		`{"ordinal":3,"timestamp":"2026-12-10T10:00:03Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol"}}}`,
		`{"ordinal":4,"timestamp":"2026-12-10T10:00:04Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":2000000,"output_tokens":200000}}}}`,
	)
	// 子代理 2：guardian_review（自动审批免费 $0）
	write(guardID,
		`{"ordinal":0,"timestamp":"2026-12-10T10:00:01Z","type":"session_meta","payload":{"id":"`+guardID+`","thread_source":"guardian_review","source":{"subagent":{"other":"guardian"}}}}`,
		`{"ordinal":1,"timestamp":"2026-12-10T10:00:01Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"codex-auto-review","service_tier":"priority"}}}`,
		`{"ordinal":2,"timestamp":"2026-12-10T10:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":500000,"output_tokens":50000}}}}`,
	)
	parentPath := write(testSID1,
		`{"ordinal":0,"timestamp":"2026-12-10T10:00:00Z","type":"session_meta","payload":{"id":"`+testSID1+`"}}`,
		`{"ordinal":1,"timestamp":"2026-12-10T10:00:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"ordinal":2,"timestamp":"2026-12-10T10:00:00Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol","service_tier":"ultrafast"}}}`,
		`{"ordinal":3,"timestamp":"2026-12-10T10:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-10T10:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"`+testSID2+`\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-10T10:00:05Z","type":"response_item","payload":{"type":"function_call","call_id":"c2","name":"spawn_agent","arguments":"{}"}}`,
		`{"ordinal":6,"timestamp":"2026-12-10T10:00:06Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c2","output":"{\"agent_id\":\"`+guardID+`\"}"}}`,
	)
	tl, err := ReadTimeline(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	tracker, _ := tl.ConversationUsage(codexDir)
	// 子代理 1 第一笔：(1M*2 + 0.1M*10)/1e6 * 6 = 3 * 6 = 18.0；第二笔：3 * 1 = 3.0；guardian = 0；合计 21.0
	if got := tracker.Snapshot(nil).TotalCost; got == nil || math.Abs(*got-21.0) > 1e-9 {
		t.Fatalf("子代理速度档与自动审批免费折算总价 = %v，应为 21.0", got)
	}

	// 分叉会话通过 history_base 重放父会话前缀后，自身不应沿用父会话的 ultrafast 速度档
	forkPath := write(forkID,
		`{"ordinal":7,"timestamp":"2026-12-10T10:01:00Z","type":"session_meta","payload":{"id":"`+forkID+`","forked_from_id":"`+testSID1+`","history_base":{"thread_id":"`+testSID1+`","end_ordinal_exclusive":3}}}`,
		`{"ordinal":8,"timestamp":"2026-12-10T10:01:01Z","type":"turn_context","payload":{"turn_id":"t2","model":"gpt-6.2-sol"}}`,
		`{"ordinal":9,"timestamp":"2026-12-10T10:01:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000000,"output_tokens":100000}}}}`,
	)
	forkTL, err := ReadTimeline(forkPath)
	if err != nil {
		t.Fatal(err)
	}
	if forkTL.Speed != "" {
		t.Fatalf("分叉会话未设速度档时 Speed = %q，不应继承父会话 ultrafast", forkTL.Speed)
	}
	forkTracker, _ := forkTL.ConversationUsage(codexDir)
	if got := forkTracker.Snapshot(nil).TotalCost; got == nil || math.Abs(*got-3.0) > 1e-9 {
		t.Fatalf("分叉新轮次费用 = %v，应按标准速度 3.0 计", got)
	}
}

func TestReadTimelineEffortModes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout-2026-12-05T10-00-00-"+testSID1+".jsonl")
	lines := sampleRolloutLines(testSID1, "/w", "问", "答")
	for _, mode := range []string{"ultra", "persistent", ""} {
		lines += `{"type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"astra","reasoning_effort":"` + mode + `","service_tier":"priority"}}}` + "\n"
		if err := os.WriteFile(path, []byte(lines), 0600); err != nil {
			t.Fatal(err)
		}
		tl, err := ReadTimeline(path)
		if err != nil || tl.Model != "astra" || tl.Effort != mode || tl.Speed != "priority" {
			t.Fatalf("恢复 %q 失败：%+v，%v", mode, tl, err)
		}
	}
}

func TestReadTitleFallsBackToSQLiteAndRenameSyncs(t *testing.T) {
	sqliteBin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 not available")
	}
	codexDir := t.TempDir()
	dbPath := filepath.Join(codexDir, "state_5.sqlite")
	setup := `
CREATE TABLE threads (id TEXT PRIMARY KEY, name TEXT, title TEXT NOT NULL DEFAULT '');
INSERT INTO threads (id, name, title) VALUES
  ('` + testSID1 + `', 'SQLite 标题', '首句投影'),
  ('` + testSID2 + `', NULL, '仅首句不应作为标题');
`
	cmd := exec.Command(sqliteBin, dbPath)
	cmd.Stdin = strings.NewReader(setup)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("init state_5.sqlite: %v (%s)", err, out)
	}

	if got := ReadTitle(codexDir, testSID1); got != "SQLite 标题" {
		t.Fatalf("SQLite 兜底标题 = %q，应为 SQLite 标题", got)
	}
	if got := ReadTitle(codexDir, testSID2); got != "" {
		t.Fatalf("threads.name 为空时不应读取 threads.title，got %q", got)
	}

	if err := Rename(codexDir, testSID1, "更新后标题"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if got := ReadTitle(codexDir, testSID1); got != "更新后标题" {
		t.Fatalf("session_index 应覆盖 SQLite：got %q", got)
	}
	out, err := exec.Command(sqliteBin, dbPath, "SELECT name FROM threads WHERE id='"+testSID1+"';").Output()
	if err != nil || strings.TrimSpace(string(out)) != "更新后标题" {
		t.Fatalf("Rename 未同步 state_5.sqlite：out=%q err=%v", string(out), err)
	}

	// 后追加的空 thread_name 必须覆盖清空前序记录与 SQLite 中的旧名。
	f, err := os.OpenFile(IndexPath(codexDir), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"id":"` + testSID1 + `","thread_name":"","updated_at":"2026-12-13T00:00:00Z"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if got := ReadTitle(codexDir, testSID1); got != "" {
		t.Fatalf("空 thread_name 未覆盖清空旧标题：got %q", got)
	}
}

func TestRenameSkipsPipe(t *testing.T) {
	dir := t.TempDir()
	path := IndexPath(dir)
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Rename(dir, testSID1, "新名称") }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("向管道写入了会话名称")
		}
	case <-time.After(5 * time.Second):
		if f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			defer f.Close()
		}
		t.Fatal("没有读端的管道阻塞了改名")
	}
}

func TestReadIndexSkipsPipe(t *testing.T) {
	dir := t.TempDir()
	path := IndexPath(dir)
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ReadIndex(dir)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		if w, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
		t.Fatal("没有写端的管道阻塞了索引读取")
	}
}

func TestReadIndexRetriesAfterScanError(t *testing.T) {
	dir := t.TempDir()
	path := IndexPath(dir)
	// 超长单行让扫描中断。修复内容后保留同一文件的大小和时间戳。
	good := `{"id":"abc","thread_name":"restored"}` + "\n"
	bad := strings.Repeat("x", 1024*1024+1)
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(1000, 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write(bad)
	if got := ReadTitle(dir, "abc"); got != "" {
		t.Fatal(got)
	}
	write(good + strings.Repeat(" ", len(bad)-len(good)))
	if got := ReadTitle(dir, "abc"); got != "restored" {
		t.Fatalf("读取失败后没有重试，标题 %q", got)
	}
}

func TestConversationUsageSplitsSubscriptionAPIAndRelay(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	home := t.TempDir()
	codexDir := Dir(home)

	writeSession := func(sid, metaExtra string) string {
		path := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T10-00-00-"+sid+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"timestamp":"2026-12-15T10:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sid + `"` + metaExtra + `}}`,
			`{"timestamp":"2026-12-15T10:00:01Z","type":"turn_context","payload":{"turn_id":"t1","model":"gpt-6.2-astra"}}`,
			`{"timestamp":"2026-12-15T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}}`,
			`{"timestamp":"2026-12-15T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100000,"cached_input_tokens":0,"output_tokens":0,"total_tokens":100000}}}}`,
		}
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	const (
		sidSub      = "33333333-3333-4333-8333-333333333301"
		sidOfficial = "33333333-3333-4333-8333-333333333302"
		sidProvider = "33333333-3333-4333-8333-333333333303"
		sidRelayLog = "33333333-3333-4333-8333-333333333304"
	)

	tlSub, err := ReadTimeline(writeSession(sidSub, `,"account_scoped":true,"creator_account_id":"acct-sub","model_provider":"openai"`))
	if err != nil {
		t.Fatal(err)
	}
	trSub, _ := tlSub.ConversationUsage(codexDir)
	snapSub := trSub.Snapshot(nil)
	if snapSub.TotalCost == nil || math.Abs(*snapSub.TotalCost-1.20) > 1e-12 {
		t.Fatalf("subscription cost = %v, want 1.20 (1.5x)", snapSub.TotalCost)
	}

	tlOfficial, err := ReadTimeline(writeSession(sidOfficial, `,"account_scoped":true,"model_provider":"openai"`))
	if err != nil {
		t.Fatal(err)
	}
	trOfficial, _ := tlOfficial.ConversationUsage(codexDir)
	snapOfficial := trOfficial.Snapshot(nil)
	if snapOfficial.TotalCost == nil || math.Abs(*snapOfficial.TotalCost-0.80) > 1e-12 {
		t.Fatalf("official billing cost = %v, want 0.80 (1.0x)", snapOfficial.TotalCost)
	}

	tlProvider, err := ReadTimeline(writeSession(sidProvider, `,"account_scoped":true,"creator_account_id":"acct-sub","model_provider":"cpa"`))
	if err != nil {
		t.Fatal(err)
	}
	trProvider, _ := tlProvider.ConversationUsage(codexDir)
	snapProvider := trProvider.Snapshot(nil)
	if snapProvider.Total.Input != 100000 || snapProvider.TotalCost != nil {
		t.Fatalf("custom model_provider should keep tokens without cost, got %+v", snapProvider)
	}

	if err := acctlog.AppendSession(acctlog.DataDir(home), acctlog.SessionEntry{
		TS: 1797000000, Tool: acctlog.ToolCodex, SessionID: sidRelayLog, Account: "cpa-relay", Target: true,
	}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	tlRelayLog, err := ReadTimeline(writeSession(sidRelayLog, `,"account_scoped":true,"creator_account_id":"acct-sub","model_provider":"openai"`))
	if err != nil {
		t.Fatal(err)
	}
	trRelayLog, _ := tlRelayLog.ConversationUsage(codexDir)
	snapRelayLog := trRelayLog.Snapshot(nil)
	if snapRelayLog.Total.Input != 100000 || snapRelayLog.TotalCost != nil {
		t.Fatalf("acctlog relay session should keep tokens without cost, got %+v", snapRelayLog)
	}

	// 订阅会话中途某一轮使用带 "/" 前缀的中转模型后切回官方模型，下一轮不应粘滞在 relay 而漏算费用
	const sidMixed = "33333333-3333-4333-8333-333333333305"
	mixedPath := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T11-00-00-"+sidMixed+".jsonl")
	mixedLines := []string{
		`{"timestamp":"2026-12-15T11:00:00Z","type":"session_meta","payload":{"id":"` + sidMixed + `","session_id":"` + sidMixed + `","account_scoped":true,"creator_account_id":"acct-sub","model_provider":"openai"}}`,
		`{"timestamp":"2026-12-15T11:00:01Z","type":"turn_context","payload":{"turn_id":"t1","model":"cpa/gpt-6.2-astra"}}`,
		`{"timestamp":"2026-12-15T11:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"turn1"}]}}`,
		`{"timestamp":"2026-12-15T11:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":50000,"output_tokens":0,"total_tokens":50000}}}}`,
		`{"timestamp":"2026-12-15T11:01:01Z","type":"turn_context","payload":{"turn_id":"t2","model":"gpt-6.2-astra"}}`,
		`{"timestamp":"2026-12-15T11:01:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"turn2"}]}}`,
		`{"timestamp":"2026-12-15T11:01:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":150000,"output_tokens":0,"total_tokens":150000}}}}`,
	}
	if err := os.WriteFile(mixedPath, []byte(strings.Join(mixedLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tlMixed, err := ReadTimeline(mixedPath)
	if err != nil {
		t.Fatal(err)
	}
	trMixed, _ := tlMixed.ConversationUsage(codexDir)
	snapMixed := trMixed.Snapshot(nil)
	if len(snapMixed.Turns) != 2 || snapMixed.Turns[0].CostUSD != nil || snapMixed.Turns[1].CostUSD == nil || math.Abs(*snapMixed.Turns[1].CostUSD-1.20) > 1e-12 {
		t.Fatalf("mixed prefixed->official turns = %+v, want turn0=nil and turn1=1.20", snapMixed.Turns)
	}
}

func TestSearchTranscriptStripsNextSuggestion(t *testing.T) {
	// 1) Legacy response_item 格式（含 4 空格缩进代码块、围栏代码块与隐藏建议）
	codexDir := Dir(t.TempDir())
	legacyPath := filepath.Join(codexDir, "sessions", "2026", "12", "25", "rollout-2026-12-25T10-00-00-"+testSID1+".jsonl")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	legacyBody := strings.Join([]string{
		`{"timestamp":"2026-12-25T10:00:00Z","type":"session_meta","payload":{"id":"` + testSID1 + `","cwd":"/w"}}`,
		`{"timestamp":"2026-12-25T10:00:01Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Codex 正文已整理。\n<!--zeta-next: 仅Codex隐藏词ABC 与 真实后续词-->"}]}}`,
		`{"timestamp":"2026-12-25T10:00:02Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"示例：\n    <!--zeta-next: 缩进保留词-->\n` + "```" + `html\n<!--zeta-next: 围栏保留词-->\n` + "```" + `\n<!--zeta-next: 尾隐藏词-->"}]}}`,
		`{"timestamp":"2026-12-25T10:00:03Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"展开真实后续词的细节"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(legacyPath, []byte(legacyBody), 0o644); err != nil {
		t.Fatal(err)
	}

	if role, txt, hit := SearchTranscript(t.Context(), legacyPath, "仅codex隐藏词abc"); hit {
		t.Fatalf("legacy 隐藏建议不应命中：(%q, %q)", role, txt)
	}
	if role, txt, hit := SearchTranscript(t.Context(), legacyPath, "尾隐藏词"); hit {
		t.Fatalf("legacy 尾隐藏建议不应命中：(%q, %q)", role, txt)
	}
	role, txt, hit := SearchTranscript(t.Context(), legacyPath, "正文已整理")
	if !hit || role != "assistant" || strings.Contains(txt, "zeta-next") {
		t.Fatalf("legacy 可见正文不应泄漏注释：(%q, %q, %v)", role, txt, hit)
	}
	for _, needle := range []string{"缩进保留词", "围栏保留词"} {
		if r, _, ok := SearchTranscript(t.Context(), legacyPath, needle); !ok || r != "assistant" {
			t.Fatalf("legacy 代码块注释 %q 应保留可搜：(%q, %v)", needle, r, ok)
		}
	}
	role, txt, hit = SearchTranscript(t.Context(), legacyPath, "真实后续词")
	if !hit || role != "user" || !strings.Contains(txt, "展开真实后续词的细节") {
		t.Fatalf("legacy 应跳过注释命中后续用户消息：(%q, %q, %v)", role, txt, hit)
	}

	// 2) 新版 byItems event_msg 格式（AgentMessage）
	itemsPath := rollout(t, Dir(t.TempDir()), testSID2, 0,
		meta(testSID2, ""),
		item(`{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"新版可见正文\n<!--zeta-next: 仅Items隐藏词-->"}]}`),
		item(`{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"继续"}]}`),
	)
	if role, txt, hit := SearchTranscript(t.Context(), itemsPath, "仅items隐藏词"); hit {
		t.Fatalf("items 隐藏建议不应命中：(%q, %q)", role, txt)
	}
	role, txt, hit = SearchTranscript(t.Context(), itemsPath, "新版可见正文")
	if !hit || role != "assistant" || strings.Contains(txt, "zeta-next") {
		t.Fatalf("items 可见正文不应泄漏注释：(%q, %q, %v)", role, txt, hit)
	}
}

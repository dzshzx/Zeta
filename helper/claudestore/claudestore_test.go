package claudestore

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestUserTextRestoresCommandsAndDropsInjected(t *testing.T) {
	cases := []struct {
		content any
		want    string
	}{
		{"<command-name>/model</command-name>\n<command-message>model</command-message>\n<command-args>opus</command-args>", "/model opus"},
		{"<command-name>compact</command-name>", "/compact"},
		{"<command-name>　/x </command-name><command-args> a b </command-args>", "/x a b"},
		{"<command-name>", ""},
		{"<command-message>simplify</command-message>\n<command-name>/simplify</command-name>", "/simplify"},
		{"<command-message>simplify</command-message>\n<command-name>/simplify</command-name>\n<command-args>看看改动</command-args>", "/simplify 看看改动"},
		{"<command-message>simplify</command-message>", ""},
		{"<system-reminder>x</system-reminder>", ""},
		{"[Request interrupted by user]", ""},
		{"  hello  ", "hello"},
		{"<bash-input>ls -la</bash-input>", "! ls -la"},
		{"<bash-stdout>out</bash-stdout><bash-stderr></bash-stderr>", ""},
		{[]any{fsutil.Obj{"type": "text", "text": "a"}, fsutil.Obj{"type": "image"}, fsutil.Obj{"type": "text", "text": "b"}}, "a\nb"},
		{[]any{fsutil.Obj{"type": "tool_result", "content": "x"}}, ""},
		{fsutil.Obj{"type": "text"}, ""},
		{nil, ""},
		{`<pasted_content id="1">blob</pasted_content>`, ""},
	}
	for _, c := range cases {
		if got := UserText(c.content); got != c.want {
			t.Errorf("UserText(%#v) = %q, want %q", c.content, got, c.want)
		}
	}
	if got := sessionproto.PromptPreview("[Attached file: /a/b.txt]\n[Attached file: /c]"); got != "b.txt" {
		t.Errorf("previewText only attachments = %q", got)
	}
	if got := sessionproto.PromptPreview("[Attached file: /a/b.txt]\n  看图 "); got != "看图" {
		t.Errorf("previewText = %q", got)
	}
}

func TestClippedToolInputIsMarked(t *testing.T) {
	long := strings.Repeat("长", fsutil.MaxText+10)
	blocks := assistantBlocks([]any{
		fsutil.Obj{"type": "tool_use", "id": "t1", "name": "Write", "input": fsutil.Obj{"file_path": "/a", "content": long}},
		fsutil.Obj{"type": "tool_use", "id": "t2", "name": "Edit", "input": fsutil.Obj{"file_path": "/b", "old_string": "x", "new_string": "y"}},
	})
	cut, whole := blocks[0], blocks[1]
	if !cut.Clipped || whole.Clipped {
		t.Fatalf("clipped：%v %v", cut.Clipped, whole.Clipped)
	}
	var cutInput map[string]any
	if err := json.Unmarshal(cut.Input, &cutInput); err != nil {
		t.Fatal(err)
	}
	if content := cutInput["content"].(string); !strings.HasSuffix(content, fsutil.TruncMark) {
		t.Fatalf("截断的参数没有尾巴：%q", content[len(content)-20:])
	}
	m := transcript.Message{ID: "m1", Content: transcript.Content{Blocks: blocks}}
	r := transcript.New("")
	r.ApplyAssistant(m, true)
	var steps []*transcript.Step
	for _, it := range r.Items {
		steps = append(steps, it.Steps...)
	}
	if len(steps) != 2 || !steps[0].Clipped || steps[1].Clipped {
		t.Fatalf("步骤：%+v", steps)
	}
}

func TestToolDetailFromToolTable(t *testing.T) {
	for _, c := range []struct {
		name string
		in   fsutil.Obj
		want string
	}{
		{"Bash", fsutil.Obj{"command": "ls -la\nwc -l", "description": "list"}, "ls -la …"},
		{"Task", fsutil.Obj{"description": "find bugs", "prompt": "look around"}, "find bugs"},
		{"view_file", fsutil.Obj{"AbsolutePath": "/w/a.go"}, "/w/a.go"},
		{"write_to_file", fsutil.Obj{"TargetFile": "/w/n.txt", "CodeContent": "x"}, "/w/n.txt"},
		{"replace_file_content", fsutil.Obj{"TargetFile": "/w/b.go", "TargetContent": "x"}, "/w/b.go"},
		{"send_message", fsutil.Obj{"Recipient": "worker", "Message": "go"}, "worker"},
		{"mcp__x__y", fsutil.Obj{"a": 1.0}, `{"a": 1}`},
	} {
		if got := ToolDetail(c.name, c.in, nil); got != c.want {
			t.Errorf("ToolDetail(%s) = %q，想要 %q", c.name, got, c.want)
		}
	}
}

func TestClaudeStoreRoundTrip(t *testing.T) {
	home := t.TempDir()
	claudeDir := Dir(home)
	projDir := ProjectsDir(claudeDir)
	id := "11111111-1111-4111-8111-111111111111"
	path := filepath.Join(projDir, "-demo", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := strings.Join([]string{
		`{"type":"user","cwd":"/repo/demo","uuid":"u1","timestamp":"2026-12-06T10:00:00Z","message":{"content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}},{"type":"text","text":"Check claudestore needle"}]}}`,
		`{"type":"assistant","uuid":"a1","effort":"high","timestamp":"2026-12-06T10:00:02Z","message":{"id":"m1","model":"claude-opus-5-5","stop_reason":"end_turn","content":[{"type":"text","text":"Done checking"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	if !HoldsRecord(projDir, path) || SessionID(path) != id {
		t.Fatalf("HoldsRecord/SessionID failed for %s", path)
	}
	if err := Rename(path, "Claude Store Title"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if got := ReadTitle(path); got != "Claude Store Title" {
		t.Fatalf("ReadTitle = %q", got)
	}
	sum, ok, err := Summarize(path, &ReplyMark{})
	if err != nil || !ok || sum.Title != "Claude Store Title" || sum.Replied == 0 {
		t.Fatalf("Summarize = (%+v, %v, %v)", sum, ok, err)
	}
	tl, err := ReadTimeline(path)
	if err != nil || len(tl.Events) != 2 {
		t.Fatalf("ReadTimeline = (%+v, %v)", tl, err)
	}
	role, snip, found := SearchTranscript(context.Background(), path, "needle", "", "en")
	if !found || role != "user" || !strings.Contains(snip, "needle") {
		t.Fatalf("SearchTranscript = (%q, %q, %v)", role, snip, found)
	}
	mt, data, err := ReadSessionImage(path, "0.0")
	if err != nil || mt != "image/png" || data != "aGVsbG8=" {
		t.Fatalf("ReadSessionImage = (%v, %v, %v)", mt, data, err)
	}
	// tool-results/ 下的后台 MCP 图片可通过 claude-tool-result: 前缀安全读取
	toolResults := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "tool-results")
	if err := os.MkdirAll(toolResults, 0o700); err != nil {
		t.Fatal(err)
	}
	pngRaw := append([]byte("\x89PNG\r\n\x1a\n"), []byte("shot")...)
	if err := os.WriteFile(filepath.Join(toolResults, "mcp-task-result-1-shot.png"), pngRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if mt, data, err := ReadSessionImage(path, ToolResultImagePrefix+"mcp-task-result-1-shot.png"); err != nil || mt != "image/png" || data == "" {
		t.Fatalf("ReadSessionImage(tool-result) = (%v, %v, %v)", mt, data, err)
	}
	if _, _, err := ReadSessionImage(path, ToolResultImagePrefix+"../escape.png"); err == nil {
		t.Fatal("路径穿越应被拒绝")
	}
	blocks, _, err := ExportBlocks(path)
	if err != nil || len(blocks) < 2 {
		t.Fatalf("ExportBlocks = (%+v, %v)", blocks, err)
	}
	if _, err := Delete(projDir, path); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted", path)
	}
}

func TestReadTitleIgnoresHalfLineAndPrefersCustom(t *testing.T) {
	file := filepath.Join(t.TempDir(), "eeeeeeee-1111-4222-8333-444444444444.jsonl")
	if got := ReadTitle(""); got != "" {
		t.Fatalf("no file: %q", got)
	}
	writeLines := func(lines ...string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeLines(`{"type":"user"}`, `{"type":"ai-title","aiTitle":"自动的"}`)
	if got := ReadTitle(file); got != "自动的" {
		t.Fatalf("got %q", got)
	}
	appendLine := func(line string) {
		w, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.WriteString(line)
		_ = w.Close()
	}
	appendLine(`{"type":"custom-title","customTitle":"改过的"}` + "\n" + `{"type":"custom-title","customTitle":"半行`)
	if got := ReadTitle(file); got != "改过的" {
		t.Fatalf("got %q", got)
	}
	appendLine(`后半"}` + "\n")
	if got := ReadTitle(file); got != "半行后半" {
		t.Fatalf("the half line: %q", got)
	}
}

func TestSummarizeSquashesPreviewAndMarksCustomTitle(t *testing.T) {
	file := filepath.Join(t.TempDir(), "dddddddd-1111-4222-8333-444444444444.jsonl")
	lines := strings.Join([]string{
		`{"type":"user","cwd":"/repo","uuid":"u1","timestamp":"2026-12-06T10:00:00Z","message":{"content":"第一行\n\n  第二行\t第三列"}}`,
		`{"type":"ai-title","aiTitle":"自动标题"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(file, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, ok, err := Summarize(file, nil)
	if err != nil || !ok {
		t.Fatalf("Summarize: ok=%v err=%v", ok, err)
	}
	if sum.Preview != "第一行 第二行 第三列" {
		t.Fatalf("Preview 未压单行：%q", sum.Preview)
	}
	if sum.Title != "自动标题" || sum.TitleCustom {
		t.Fatalf("仅 ai-title 时 TitleCustom 应为 false：%+v", sum)
	}
	if err := Rename(file, "手工标题"); err != nil {
		t.Fatal(err)
	}
	sum, ok, err = Summarize(file, nil)
	if err != nil || !ok || sum.Title != "手工标题" || !sum.TitleCustom {
		t.Fatalf("custom-title 时 TitleCustom 应为 true：%+v err=%v", sum, err)
	}
}

func TestAgentHandbackStaysOutOfMainConversation(t *testing.T) {
	const wrapped = "<agent-message>完成</agent-message>"
	var r historyReader
	for _, a := range []fsutil.Obj{
		{"type": "queued_command", "prompt": "完成", "origin": fsutil.Obj{"kind": "peer", "handback": true}},
		{"type": "queued_command", "prompt": wrapped, "origin": fsutil.Obj{"kind": "peer"}},
	} {
		o := fsutil.Obj{"type": "attachment", "attachment": a}
		r.record(o, 1)
		if role, text := SpokenText(o, ""); role != "" || text != "" || len(r.Events) != 0 {
			t.Fatalf("交回消息混入了对话：%q %q %v", role, text, r.Events)
		}
		if _, body, ok := AgentPeerMessage(a); !ok || body == "" {
			t.Fatal("子代理页丢失交回消息")
		}
	}
	for _, a := range []fsutil.Obj{
		{"type": "queued_command", "prompt": wrapped},
		{"type": "queued_command", "prompt": "看看", "origin": fsutil.Obj{"kind": "peer", "from": "uds:peer", "name": "review"}},
	} {
		o := fsutil.Obj{"type": "attachment", "attachment": a}
		r.record(o, 2)
		if role, text := SpokenText(o, ""); role == "" || text == "" {
			t.Fatalf("误删真实消息：%v", a)
		}
	}
	if len(r.Events) != 2 || r.Events[1].Peer != "review" {
		t.Fatalf("真实输入或跨会话消息丢失：%+v", r.Events)
	}
}

func TestRepeatedHookContextInHistory(t *testing.T) {
	var r historyReader
	r.hookContext(fsutil.Obj{"hookEvent": "SessionStart", "content": []any{"背景", "背景", "补充"}}, "row")
	r.hookContext(fsutil.Obj{"hookEvent": "SessionStart", "content": []any{"背景"}}, "second")
	r.flushHooks()
	if len(r.Events) != 1 || r.Events[0].Text != "背景\n补充" || len(r.HookSeen) != 2 {
		t.Fatalf("附加内容重复：%+v", r.Timeline)
	}
}

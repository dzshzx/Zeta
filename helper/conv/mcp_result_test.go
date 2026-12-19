package conv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestMCPResultReplayAndFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "session.jsonl")
	path := filepath.Join(dir, "session", "tool-results", "mcp-task-result-123-abc.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	full := strings.Repeat("a", 50000) + "Z"
	if err := os.WriteFile(path, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	preview := "a… [truncated]\n\n[The complete 50001-character output was saved to " + path + "; read or search it for the portion truncated above.]"
	notice := "<task-notification>\n<task-id>k1</task-id>\n<status>completed</status>\n<summary>MCP task k1 (probe/large) completed.</summary>\n<result>\n" + preview + "\n</result>\n</task-notification>"
	line, _ := json.Marshal(map[string]any{"type": "user", "turnOrigin": "task_notification", "message": map[string]string{"content": notice}})
	if err := os.WriteFile(file, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	notices := mcpNotices(file)
	if len(notices) != 1 {
		t.Fatal("未从真实来源读取结果")
	}
	events := []HistoryEvent{histToolUse("msg", "tool", "mcp__probe__large", "{}"), histToolResult("tool", `MCP tool "probe/large" is still running after 1s. It was moved to the background as task k1 and keeps running`, false, "")}
	live := readHistory(HistoryResult{Events: events}, file, "", false).reducer
	if !live.ApplyMCPNotice(notices[0]) || live.ApplyMCPNotice(notices[0]) {
		t.Fatal("通知应只接收一次")
	}
	earlier := readHistory(HistoryResult{Events: events, LaterMCPNotices: []string{notice}}, file, "", false).reducer
	events = append(events, HistoryEvent{Type: "system", Subtype: "mcp_result", Text: notice})
	history := readHistory(HistoryResult{Events: events}, file, "", false).reducer
	for _, items := range [][]*transcript.Item{live.Items, history.Items, earlier.Items} {
		step, ok := findWorkToolStep(items, "", "tool")
		if !ok || step.Result != preview || !step.ResultInDetail || !step.HasDetail {
			t.Fatal("实时或回放未保留结果预览")
		}
	}
	if mcpFullResult(file, path, filepath.Base(path)) != full {
		t.Fatal("未读取完整结果")
	}
	if mcpFullResult(filepath.Join(dir, "other.jsonl"), path, filepath.Base(path)) != "" {
		t.Fatal("跨会话读取")
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".old", path); err != nil {
		t.Fatal(err)
	}
	if mcpFullResult(file, path, filepath.Base(path)) != "" {
		t.Fatal("不应跟随符号链接")
	}

	// 后台 MCP 返回图片落盘到当前会话 tool-results/ 时，ApplyMCPNoticeFor 应挂载 claude-tool-result: 会话图
	imgPath := filepath.Join(dir, "session", "tool-results", "mcp-task-result-99-shot.png")
	if err := os.WriteFile(imgPath, []byte("\x89PNG\r\n\x1a\nshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	otherImg := filepath.Join(dir, "other", "tool-results", "mcp-task-result-99-evil.png")
	imgNotice := "<task-notification>\n<task-id>k2</task-id>\n<status>completed</status>\n<summary>MCP task k2 (probe/shot) completed.</summary>\n<result>\nSaved screenshot to " + imgPath + " (ignore " + otherImg + ")\n</result>\n</task-notification>"
	imgEvents := []HistoryEvent{
		histToolUse("msg2", "tool-img", "mcp__probe__shot", "{}"),
		histToolResult("tool-img", `MCP tool "probe/shot" is still running after 1s. It was moved to the background as task k2 and keeps running`, false, ""),
	}
	imgRed := readHistory(HistoryResult{Events: imgEvents}, file, "", false).reducer
	if !imgRed.ApplyMCPNoticeFor(imgNotice, file) {
		t.Fatal("图片通知应成功命中后台 MCP 步骤")
	}
	imgStep, ok := findWorkToolStep(imgRed.Items, "", "tool-img")
	if !ok || len(imgStep.Images) != 1 || imgStep.Images[0].Kind != "session" ||
		imgStep.Images[0].File != file || imgStep.Images[0].Ref != "claude-tool-result:mcp-task-result-99-shot.png" {
		t.Fatalf("后台 MCP 图片挂载不符合预期：%+v", imgStep.Images)
	}
}

func TestBackgroundMCPDetailRPC(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "demo.jsonl")
	path := filepath.Join(dir, "demo", "tool-results", "mcp-task-result-12-xyz.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	full := strings.Repeat("a", 50000) + "Z"
	if err := os.WriteFile(path, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	var delay atomic.Bool
	h.m.deps.Store.SessionFile = func(string) string {
		if delay.Swap(false) {
			return ""
		}
		return file
	}
	h.call(1, "conv.open", map[string]any{"conv": "w", "cwd": "/w", "options": map[string]any{"lean_steps": true, "step_patch": true}})
	h.call(1, "conv.send", map[string]any{"conv": "w", "text": "go"})
	c, l := h.conv(1, "w"), h.link(0)
	h.feed(c, l, initLine("demo"),
		`{"type":"assistant","message":{"id":"msg","content":[{"type":"tool_use","id":"tool","name":"mcp__probe__large","input":{"mode":"test"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tool","content":[{"type":"text","text":"MCP tool \"probe/large\" is still running after 1s. It was moved to the background as task k1 and keeps running"}]}]}}`)
	key := h.state(1, "key")
	detail := func() string {
		return h.call(3, "conv.tool_detail", map[string]any{"key": key, "step_id": "tool"}).(toolDetailReply).Text
	}
	if strings.Contains(detail(), path) {
		t.Fatal("完成前不应有文件引用")
	}
	preview := "preview\n[The complete 50001-character output was saved to " + path + "; read or search it for the portion truncated above.]"
	notice := "<task-notification>\n<task-id>k1</task-id>\n<status>completed</status>\n<summary>MCP task k1 (probe/large) completed.</summary>\n<result>\n" + preview + "\n</result>\n</task-notification>"
	line, _ := json.Marshal(map[string]any{"type": "user", "turnOrigin": "task_notification", "message": map[string]string{"content": notice}})
	if err := os.WriteFile(file, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	delay.Store(true)
	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"k1","status":"completed","summary":"probe/large","mcp_task":{}}`)
	waitFor(t, "MCP 详情包含原文件路径和全文", func() bool { return strings.HasSuffix(detail(), path+"\n\n"+full) })
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(detail(), preview) {
		t.Fatal("原文件失效后应保留预览和路径")
	}
}

// 命令和它的输出拼在一份详情里，head 标出前面那段，客户端据此分成两块。
func TestToolDetailHeadSplitsCommandAndResult(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "w", "cwd": "/w", "options": map[string]any{"lean_steps": true, "step_patch": true}})
	h.call(1, "conv.send", map[string]any{"conv": "w", "text": "go"})
	c, l := h.conv(1, "w"), h.link(0)
	h.feed(c, l, initLine("demo"),
		`{"type":"assistant","message":{"id":"msg","content":[{"type":"tool_use","id":"tool","name":"Bash","input":{"command":"make test"}}]}}`)
	detail := func() toolDetailReply {
		return h.call(3, "conv.tool_detail", map[string]any{"key": h.state(1, "key"), "step_id": "tool"}).(toolDetailReply)
	}
	if d := detail(); d.Text != "make test" || d.Head != "" {
		t.Fatalf("还在跑时 = %+v", d)
	}
	h.feed(c, l, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tool","content":"3 passed"}]}}`)
	if d := detail(); d.Text != "make test\n\n3 passed" || d.Head != "make test" {
		t.Fatalf("做完后 = %+v", d)
	}
}

func TestBackgroundMCPNoticeChangesDetailVerWire(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "demo.jsonl")
	h.m.deps.Store.SessionFile = func(string) string { return file }

	h.call(1, "conv.open", map[string]any{
		"conv":    "a",
		"cwd":     "/w",
		"options": map[string]any{"lean_steps": true, "step_patch": true},
	})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "跑后台任务"})
	c, l := h.conv(1, "a"), h.link(0)

	initialPreview := `MCP tool "probe/large" is still running after 1s. It was moved to the background as task k1 and keeps running`
	h.feed(c, l,
		initLine("s1"),
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"tool_bg","name":"mcp__probe__large","input":{}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tool_bg","content":`+mustMarshalStr(initialPreview)+`}]}}`,
	)

	getStep := func() map[string]any {
		h.mu.Lock()
		defer h.mu.Unlock()
		items := h.client(1).byConv["a"]
		for _, it := range items {
			m := it.(map[string]any)
			if m["kind"] == "work" {
				steps := m["steps"].([]any)
				return steps[0].(map[string]any)
			}
		}
		return nil
	}

	s1 := getStep()
	v1, _ := s1["detail_ver"].(string)
	if s1["status"] != "success" || s1["result_in_detail"] != true || v1 == "" {
		t.Fatalf("initial background MCP step unexpected: %v", s1)
	}

	finalReport := "Final MCP report payload " + strings.Repeat("b", 600)
	notice := "<task-notification>\n<task-id>k1</task-id>\n<status>completed</status>\n<summary>MCP task k1 (probe/large) completed.</summary>\n<result>\n" + finalReport + "\n</result>\n</task-notification>"
	line, _ := json.Marshal(map[string]any{"type": "user", "turnOrigin": "task_notification", "message": map[string]string{"content": notice}})
	if err := os.WriteFile(file, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"k1","status":"completed","summary":"probe/large","mcp_task":{}}`)

	waitFor(t, "ApplyMCPNotice 更新 wire detail_ver", func() bool {
		h.settle(c)
		s2 := getStep()
		if s2 == nil {
			return false
		}
		v2, _ := s2["detail_ver"].(string)
		return s2["status"] == "success" && s2["result_in_detail"] == true && v2 != "" && v2 != v1
	})
}

func mustMarshalStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

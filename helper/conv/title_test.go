package conv

import (
	"slices"
	"strings"
	"testing"
)

func TestReopenedSessionNeverNamesItselfFromAReply(t *testing.T) {
	for _, tool := range []string{"codex", "claude", "agy"} {
		t.Run(tool, func(t *testing.T) {
			h := newHarness(t)
			h.history = HistoryResult{Preview: "/skill 初始任务", Events: []HistoryEvent{histUser("u1", "/skill 初始任务"), histUser("u2", "是的")}}
			h.historyHold = make(chan struct{})
			h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f", "harness": tool, "options": map[string]any{"auto_title": true}})
			c := h.conv(1, "a")
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
			close(h.historyHold)
			waitLoaded(t, h, c)
			l := h.link(0)
			h.feed(c, l, initLine("s1"), resultOK)
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/more"})
			h.settle(c)
			if got := h.state(1, "preview"); h.state(1, "title") != "" || got != "/skill 初始任务" || h.starts[0].Title != "" || len(l.lines("control_request/generate_session_title")) != 0 {
				t.Fatalf("显示 %q，启动标题 %q", got, h.starts[0].Title)
			}
		})
	}
}

func TestReopenedSessionHasListPreviewWhileLoading(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f", "preview": "来自列表的首句", "harness": "codex"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h.settle(c)
	if h.state(1, "title") != "" || h.state(1, "preview") != "来自列表的首句" || h.starts[0].Title != "" {
		t.Fatal("预览被覆盖或当作了正式名称")
	}
}

func TestReopenWithPreviewReadsSavedTitle(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{Title: "记录中的标题", Preview: "首句"}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f", "preview": "首句"})
	waitLoaded(t, h, h.conv(1, "a"))
	if h.state(1, "title") != "记录中的标题" || h.state(1, "preview") != "首句" {
		t.Fatal("列表中的预览不应阻止从会话记录读取标题")
	}
}

func TestFirstPromptIsOnlyAPreview(t *testing.T) {
	for _, tool := range []string{"codex", "agy"} {
		for _, prepare := range []bool{false, true} {
			h := newHarness(t)
			h.call(1, "conv.open", map[string]any{"conv": "a", "harness": tool})
			if prepare {
				h.call(1, "conv.prepare", map[string]any{"conv": "a"})
			}
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/skill 原始请求"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l, initLine("s1"), resultOK)
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "是的"})
			h.settle(c)
			if got := h.state(1, "preview"); h.state(1, "title") != "" || got != "/skill 原始请求" || slices.Contains(h.starts[0].Args, "--title") || len(l.lines("control_request/rename_session")) != 0 {
				t.Fatalf("%s 预启动 %v，标题 %q，首句只能用于预览", tool, prepare, got)
			}
			h.feed(c, l, `{"type":"system","subtype":"session_title_changed","title":"工具给的标题"}`)
			if got := h.state(1, "title"); got != "工具给的标题" {
				t.Fatalf("%s 没采用原生标题 %q", tool, got)
			}
		}
	}
}

func TestClearSeparatesTitleRequests(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "options": map[string]any{"auto_title": true}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "请整理上一季度的客户回访表"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"), resultOK)
	_, oldID := lastRequest(t, l, "generate_session_title")
	h.feed(c, l, `{"type":"conversation_reset","new_conversation_id":"s2"}`, initLine("s2"), resultOK)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "请计算今年各门店销售总额"})
	h.feed(c, l, initLine("s2"), resultOK)
	req, id := lastRequest(t, l, "generate_session_title")
	if id == oldID || strings.Contains(req["description"].(string), "回访") {
		t.Fatalf("清空后混入旧记录 %v", req)
	}
	h.respond(c, l, oldID, `{"title":"旧标题"}`, "")
	h.respond(c, l, id, `{"title":"销售总额"}`, "")
	if got := h.state(1, "title"); got != "销售总额" {
		t.Fatal(got)
	}
}

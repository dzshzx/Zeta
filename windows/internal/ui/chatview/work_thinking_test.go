package chatview

import (
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
)

func TestCollapsedSingleStepThinkingPreview(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-single",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-1",
			Thinking: true,
			Text:     "",
		}},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.Frame()
	if !tt.HasText(locales.ChatThinking()) {
		t.Fatalf("空思考正文应回退显示「%s」，实际：%q", locales.ChatThinking(), tt.Texts())
	}

	// 流式思考正文到达：折叠状态显示动态单行预览，不显示通用「正在思考」。
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-single",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-1",
			Thinking: true,
			Text:     "## **Checking `bridge.go`**\n",
		}},
	}})
	tt.Frame()
	if !tt.HasText("Checking bridge.go") || tt.HasText(locales.ChatThinking()) {
		t.Fatalf("折叠思考单步未显示动态单行预览：%q", tt.Texts())
	}

	// 刚起新行且不足最小长度时滞回保留上一行；长句到达后推进为最新一句。
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-single",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-1",
			Thinking: true,
			Text:     "## **Checking `bridge.go`**\n先核对协议定义。接下来检查双端队列渲染与撤回逻辑。",
		}},
	}})
	tt.Frame()
	if !tt.HasText("接下来检查双端队列渲染与撤回逻辑。") {
		t.Fatalf("未推进到最新思考句：%q", tt.Texts())
	}

	// 展开单步卡片后标题恢复为「正在思考」并显示思考正文；再次收起恢复动态单行预览。
	uitest.Click(t, tt, "接下来检查双端队列渲染与撤回逻辑。")
	if !tt.HasText(locales.ChatThinking()) || !tt.HasText("先核对协议定义。") {
		t.Fatalf("展开后应恢复「正在思考」并显示正文：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatThinking())
	if !tt.HasText("接下来检查双端队列渲染与撤回逻辑。") || tt.HasText(locales.ChatThinking()) {
		t.Fatalf("收起后应恢复动态单行预览：%q", tt.Texts())
	}

	// 思考结束后恢复「思考已完成 · 用时 N 秒」或「思考已完成」。
	sec := 4
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-single",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-1",
			Thinking: false,
			Seconds:  &sec,
			Text:     "## **Checking `bridge.go`**\n先核对协议定义。接下来检查双端队列渲染与撤回逻辑。",
		}},
	}})
	tt.Frame()
	if !tt.HasText(locales.ChatThinkingDoneIn(4)) || tt.HasText("接下来检查双端队列渲染与撤回逻辑。") {
		t.Fatalf("带秒数完成后应恢复完成标题：%q", tt.Texts())
	}

	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-single",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-1",
			Thinking: false,
			Text:     "## **Checking `bridge.go`**\n先核对协议定义。",
		}},
	}})
	tt.Frame()
	if !tt.HasText(locales.ChatThinkingDone()) || tt.HasText("先核对协议定义。") {
		t.Fatalf("无秒数完成后应恢复「思考已完成」：%q", tt.Texts())
	}
}

func TestCollapsedMultiStepWorkCardThinkingPreviewAndRevert(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-multi",
		Steps: []items.Step{
			{Kind: items.Tool, ID: "s1", Name: "Read", Icon: "file", Title: "读取 work.go", Status: items.ToolSuccess},
			{Kind: items.Thinking, ID: "th2", Thinking: true, Text: "Exploration reports confirm the layout. Evaluating the immediate interruption path."},
		},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.Frame()
	if !tt.HasText("Evaluating the immediate interruption path.") || tt.HasText(locales.ChatThinking()) {
		t.Fatalf("折叠多步工作组思考中未显示动态单行预览：%q", tt.Texts())
	}

	// 展开多步工作组后标题恢复「正在思考」，收起后恢复动态单行预览。
	uitest.Click(t, tt, "Evaluating the immediate interruption path.")
	if !tt.HasText(locales.ChatThinking()) || tt.HasText("Evaluating the immediate interruption path.") {
		t.Fatalf("展开多步工作组后标题应恢复「正在思考」：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatThinking())
	if !tt.HasText("Evaluating the immediate interruption path.") || tt.HasText(locales.ChatThinking()) {
		t.Fatalf("收起多步工作组后未恢复动态单行预览：%q", tt.Texts())
	}

	// 切换为工具步骤执行：标题恢复为「正在处理第 N 步 · ...」。
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-multi",
		Steps: []items.Step{
			{Kind: items.Tool, ID: "s1", Name: "Read", Icon: "file", Title: "读取 work.go", Status: items.ToolSuccess},
			{Kind: items.Thinking, ID: "th2", Thinking: false, Text: "Exploration reports confirm the layout. Evaluating the immediate interruption path."},
			{Kind: items.Tool, ID: "s2", Name: "Bash", Icon: "terminal", Title: "跑单测", Status: items.ToolRunning},
		},
	}})
	tt.Frame()
	if !tt.HasText(locales.ChatWorkRunningStep(2, "跑单测")) || tt.HasText("Evaluating the immediate interruption path.") {
		t.Fatalf("切到工具步骤后未恢复「正在处理第 2 步」：%q", tt.Texts())
	}

	// 全部步骤完成后恢复为「已完成 N 个步骤」。
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-multi",
		Steps: []items.Step{
			{Kind: items.Tool, ID: "s1", Name: "Read", Icon: "file", Title: "读取 work.go", Status: items.ToolSuccess},
			{Kind: items.Thinking, ID: "th2", Thinking: false, Text: "Exploration reports confirm the layout."},
			{Kind: items.Tool, ID: "s2", Name: "Bash", Icon: "terminal", Title: "跑单测", Status: items.ToolSuccess},
		},
	}})
	tt.Frame()
	if !tt.HasText(locales.ChatStepsDone(2)) {
		t.Fatalf("全部完成后未恢复「已完成 2 个步骤」：%q", tt.Texts())
	}
}

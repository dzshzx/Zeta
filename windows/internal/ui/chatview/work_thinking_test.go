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

	// 思考结束后对齐移动端：收起态保持单行完成标题，不露出静态多行摘录；点击标题展开或收起全文。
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
	if !tt.HasText(locales.ChatThinkingDoneIn(4)) || tt.HasText("先核对协议定义。") {
		t.Fatalf("带秒数完成后应只显示单行完成标题：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(4))
	if !tt.HasText("先核对协议定义。") {
		t.Fatalf("点击完成标题应展开思考正文：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(4))
	if tt.HasText("先核对协议定义。") {
		t.Fatalf("再次点击标题应收起思考正文：%q", tt.Texts())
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
		t.Fatalf("无秒数完成后应恢复单行「思考已完成」且不露出摘录：%q", tt.Texts())
	}

	// 仅有时长或无实质正文时只展示完成标题，不渲染空白预览也不展开。
	secOnly := 3
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-empty-done",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-empty",
			Thinking: false,
			Seconds:  &secOnly,
			Text:     "   ",
		}},
	}})
	tt.Frame()
	if !tt.HasText(locales.ChatThinkingDoneIn(3)) {
		t.Fatalf("仅时长纯思考应显示「%s」：%q", locales.ChatThinkingDoneIn(3), tt.Texts())
	}
	if len(tt.Texts()) != 2 { // 仅「对话内容」与标题本身
		t.Fatalf("空思考正文不应渲染多余摘录节点：%q", tt.Texts())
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

	// 切换为工具步骤执行：标题恢复为「正在处理第 N 步 · ...」，收起态不再外露已结束思考的预览行。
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
		t.Fatalf("切到工具步骤后应仅显示单行运行中工具标题：%q", tt.Texts())
	}

	// 全部步骤完成后恢复为干净的单行摘要，不外露历史思考单行；点击摘要展开时间轴后再点思考步看全文。
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-multi",
		Steps: []items.Step{
			{Kind: items.Tool, ID: "s1", Name: "Read", Icon: "file", Title: "读取 work.go", Status: items.ToolSuccess},
			{Kind: items.Thinking, ID: "th2", Thinking: false, Text: "第一段分析：已确认布局边界。\n接下来补充折叠预览与双端回归测试。"},
			{Kind: items.Tool, ID: "s2", Name: "Bash", Icon: "terminal", Title: "跑单测", Status: items.ToolSuccess},
		},
	}})
	tt.Frame()
	if !tt.HasText("思考 1 次 · 调用 2 个工具") || tt.HasText("接下来补充折叠预览与双端回归测试。") {
		t.Fatalf("全部完成后应仅显示单行组级摘要：%q", tt.Texts())
	}
	uitest.Click(t, tt, "思考 1 次 · 调用 2 个工具")
	if !tt.HasText("读取 work.go") || tt.HasText("第一段分析：已确认布局边界。") {
		t.Fatalf("展开工作组后思考步默认仍应收着：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatThinkingDone())
	if !tt.HasText("第一段分析：已确认布局边界。") {
		t.Fatalf("点开思考步骤后应展示思考全文：%q", tt.Texts())
	}
}

func TestCollapsedThinkingPureMultiStepAndMixedEdges(t *testing.T) {
	// 1. 多步纯思考（无工具）：对齐移动端，折叠态仅展示「思考 N 次」单行摘要，不外露合并摘录。
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-pure-multi",
		Steps: []items.Step{
			{Kind: items.Thinking, ID: "th-a", Thinking: false, Text: "先分析公开思考在步骤结束后的折叠行为。"},
			{Kind: items.Thinking, ID: "th-b", Thinking: false, Text: "再核对 Windows 与 Android 两端配色和行高约束。"},
		},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.Frame()
	if !tt.HasText("思考 2 次") || tt.HasText("先分析公开思考在步骤结束后的折叠行为。") {
		t.Fatalf("多步纯思考折叠态应仅展示单行组级摘要：%q", tt.Texts())
	}
	uitest.Click(t, tt, "思考 2 次")
	uitest.Click(t, tt, locales.ChatThinkingDone())
	if !tt.HasText("先分析公开思考在步骤结束后的折叠行为。") {
		t.Fatalf("展开多步纯思考并点开首步应显示正文：%q", tt.Texts())
	}

	// 2. 混合组仅含空思考时，仅显示单行摘要。
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-mixed-empty",
		Steps: []items.Step{
			{Kind: items.Thinking, ID: "th-blank", Thinking: false, Text: "  \n---\n  "},
			{Kind: items.Tool, ID: "t1", Name: "Read", Icon: "file", Title: "读取 main.go", Status: items.ToolSuccess},
		},
	}})
	tt.Frame()
	if !tt.HasText("思考 1 次 · 调用 1 个工具") || len(tt.Texts()) != 2 {
		t.Fatalf("空思考混合组应仅显示单行摘要：%q", tt.Texts())
	}

	// 3. 混合组带多条思考 + 文件改动：对齐移动端，折叠态仅保留单行组级摘要，不外露思考预览与文件改动列表。
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-mixed-diff",
		Steps: []items.Step{
			{Kind: items.Thinking, ID: "th-1", Thinking: false, Text: "第一段旧思考：先读配置文件位置。"},
			{Kind: items.Tool, ID: "t1", Name: "Read", Icon: "file", Title: "读取 config.go", Status: items.ToolSuccess},
			{Kind: items.Thinking, ID: "th-2", Thinking: false, Text: "第二段最新思考：已确认问题根因，准备修改 config.go。"},
			{Kind: items.Thinking, ID: "th-3", Thinking: false, Text: "   "},
			{
				Kind:   items.Tool,
				ID:     "t2",
				Name:   "Edit",
				Icon:   "edit",
				Title:  "编辑 config.go",
				Status: items.ToolSuccess,
				Diff: &items.Diff{
					Path:  "/work/config.go",
					Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "return ok"}}}},
				},
			},
		},
	}})
	tt.Frame()
	if !tt.HasText("思考 3 次 · 调用 2 个工具") {
		t.Fatalf("混合组未展示组级摘要：%q", tt.Texts())
	}
	if tt.HasText("第二段最新思考：已确认问题根因，准备修改 config.go。") || tt.HasText("config.go") || len(ch.changes) != 0 {
		t.Fatalf("混合组折叠态不应外露思考预览或文件改动：changes=%d texts=%q", len(ch.changes), tt.Texts())
	}
	uitest.Click(t, tt, "思考 3 次 · 调用 2 个工具")
	if !tt.HasText("编辑 config.go") {
		t.Fatalf("展开工作组后应显示时间轴内的文件编辑步骤：%q", tt.Texts())
	}
}

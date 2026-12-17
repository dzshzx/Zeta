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

	// 思考结束后标题恢复「思考已完成 · 用时 N 秒」，下方露出纯思考多行摘录；点摘录可直接展开全文。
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
	wantExcerpt := "Checking bridge.go 先核对协议定义。接下来检查双端队列渲染与撤回逻辑。"
	if !tt.HasText(locales.ChatThinkingDoneIn(4)) || !tt.HasText(wantExcerpt) {
		t.Fatalf("带秒数完成后应恢复完成标题并展示思考摘录：%q", tt.Texts())
	}
	uitest.Click(t, tt, wantExcerpt)
	if tt.HasText(wantExcerpt) || !tt.HasText("先核对协议定义。") {
		t.Fatalf("点击纯思考摘录应直接展开正文：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(4))
	if !tt.HasText(wantExcerpt) {
		t.Fatalf("收起后应重新展示纯思考摘录：%q", tt.Texts())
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
	if !tt.HasText(locales.ChatThinkingDone()) || !tt.HasText("Checking bridge.go 先核对协议定义。") {
		t.Fatalf("无秒数完成后应恢复「思考已完成」并展示摘录：%q", tt.Texts())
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

	// 切换为工具步骤执行：标题恢复为「正在处理第 N 步 · ...」，下方仍保留一行思考预览摘录。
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
	if !tt.HasText(locales.ChatWorkRunningStep(2, "跑单测")) || !tt.HasText("Evaluating the immediate interruption path.") {
		t.Fatalf("切到工具步骤后应显示工具标题并在下方保留思考预览：%q", tt.Texts())
	}

	// 全部步骤完成后恢复为「已完成 N 个步骤」，仍保留一行思考预览；点击预览直接展开工作组并打开该思考步。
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
	if !tt.HasText(locales.ChatStepsDone(2)) || !tt.HasText("接下来补充折叠预览与双端回归测试。") {
		t.Fatalf("全部完成后应显示「已完成 2 个步骤」并保留思考预览：%q", tt.Texts())
	}
	uitest.Click(t, tt, "接下来补充折叠预览与双端回归测试。")
	if !tt.HasText("读取 work.go") || !tt.HasText("第一段分析：已确认布局边界。") {
		t.Fatalf("点击混合工作组思考预览应展开组并展示思考全文：%q", tt.Texts())
	}
}

func TestCollapsedThinkingPureMultiStepAndMixedEdges(t *testing.T) {
	// 1. 多步纯思考（无工具）：折叠态展示合并摘录，点击摘录展开工作组与思考全文。
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-pure-multi",
		Steps: []items.Step{
			{Kind: items.Thinking, ID: "th-a", Thinking: false, Text: "先分析 Claude Code 公开思考在步骤结束后的折叠行为。"},
			{Kind: items.Thinking, ID: "th-b", Thinking: false, Text: "再核对 Windows 与 Android 两端配色和行高约束。"},
		},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.Frame()
	wantMerged := "先分析 Claude Code 公开思考在步骤结束后的折叠行为。 再核对 Windows 与 Android 两端配色和行高约束。"
	if !tt.HasText(locales.ChatThinkingDone()) || !tt.HasText(wantMerged) {
		t.Fatalf("多步纯思考折叠态应展示合并摘录：%q", tt.Texts())
	}
	uitest.Click(t, tt, wantMerged)
	if !tt.HasText("先分析 Claude Code 公开思考在步骤结束后的折叠行为。") {
		t.Fatalf("点击多步纯思考摘录应展开正文：%q", tt.Texts())
	}

	// 2. 混合组仅含空思考时，不渲染思考预览。
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-mixed-empty",
		Steps: []items.Step{
			{Kind: items.Thinking, ID: "th-blank", Thinking: false, Text: "  \n---\n  "},
			{Kind: items.Tool, ID: "t1", Name: "Read", Icon: "file", Title: "读取 main.go", Status: items.ToolSuccess},
		},
	}})
	tt.Frame()
	if !tt.HasText(locales.ChatStepsDone(1)) {
		t.Fatalf("混合组应显示完成步骤数：%q", tt.Texts())
	}
	if len(tt.Texts()) != 2 {
		t.Fatalf("空思考混合组不应渲染额外预览：%q", tt.Texts())
	}

	// 3. 混合组带多条思考 + 文件改动：优先取最新有实质正文的思考，且位于文件改动卡上方。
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
	previewRect, ok := tt.Find("第二段最新思考：已确认问题根因，准备修改 config.go。")
	if !ok {
		t.Fatalf("混合组未展示最新非空思考预览：%q", tt.Texts())
	}
	fileRect, ok := tt.Find("config.go")
	if !ok {
		t.Fatalf("混合组折叠态未展示文件改动：%q", tt.Texts())
	}
	if !(previewRect.Y < fileRect.Y) {
		t.Fatalf("思考预览应位于文件改动卡上方：preview=%v file=%v", previewRect, fileRect)
	}

	// 4. 超长中文纯思考在窄宽下应受 3 行限制，不会撑爆卡片高度。
	longCN := "这是一段非常长的中文公开思考内容，用来验证纯思考卡片在折叠状态下会被柔和地限制在最多三行以内并带省略号截断，而不会像未折叠正文一样把整个聊天时间线撑满。" +
		"这是一段非常长的中文公开思考内容，用来验证纯思考卡片在折叠状态下会被柔和地限制在最多三行以内并带省略号截断，而不会像未折叠正文一样把整个聊天时间线撑满。"
	chLong := New()
	chLong.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-long-cn",
		Steps: []items.Step{
			{Kind: items.Thinking, ID: "th-long", Thinking: false, Text: longCN},
		},
	}})
	ttNarrow := newTester(t, chLong, 360, 600, false)
	ttNarrow.Frame()
	excerptRect, ok := ttNarrow.Find(longCN)
	if !ok {
		t.Fatalf("长中文纯思考应展示摘录：%q", ttNarrow.Texts())
	}
	// 3 行 * 13 DIP * 1.45 ≈ 56.55 DIP，允许字形与行距余量，绝不应超过 80 DIP。
	if excerptRect.H <= 20 || excerptRect.H > 80 {
		t.Fatalf("长中文纯思考折叠摘录高度异常（期望折行且受 3 行限制）：h=%v", excerptRect.H)
	}
}

package chatview

import (
	"image/color"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
)

func TestCodeBlockAlignmentAndHeaderButtons(t *testing.T) {
	const codeLine = `fmt.Println("alignment-check")`
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a-code",
		Text: "示例：\n\n```go\n" + codeLine + "\n```\n",
	}})
	tt := newTester(t, ch, 700, 700, false)
	tt.Frame()
	tt.Frame()

	check := func(mode string) {
		t.Helper()
		box, ok := tt.AccessNamed("代码")
		if !ok {
			t.Fatalf("%s：找不到代码块容器", mode)
		}
		lang, ok := tt.Find("go")
		if !ok {
			t.Fatalf("%s：找不到语言标签", mode)
		}
		body, ok := tt.Find(codeLine)
		if !ok {
			t.Fatalf("%s：找不到代码正文", mode)
		}
		if got := lang.X - box.Bounds.X; abs(got-14) > 0.5 {
			t.Errorf("%s：语言标签左缘距代码块 %v，期望 14", mode, got)
		}
		if abs(body.X-lang.X) > 0.5 {
			t.Errorf("%s：代码正文左缘 %v 未对齐语言标签左缘 %v", mode, body.X, lang.X)
		}
		copyBtn, ok := tt.AccessNamed("复制代码")
		if !ok {
			t.Fatalf("%s：找不到复制代码按钮", mode)
		}
		topInset := copyBtn.Bounds.Y - box.Bounds.Y
		rightInset := (box.Bounds.X + box.Bounds.W) - (copyBtn.Bounds.X + copyBtn.Bounds.W)
		if topInset < 5.5 || rightInset < 5.5 {
			t.Errorf("%s：顶栏按钮留白不足以容纳焦点环（top=%v, right=%v）", mode, topInset, rightInset)
		}
		// 代码正文底部留白应接近 14 DIP，不应再出现 11+14=25 DIP 的双重叠加。
		bottomPad := (box.Bounds.Y + box.Bounds.H) - (body.Y + body.H)
		if bottomPad < 10 || bottomPad > 18 {
			t.Errorf("%s：代码正文底距 %v 失衡（期望约 14 DIP）", mode, bottomPad)
		}
	}

	check("折行")
	uitest.Click(t, tt, "取消折行")
	tt.Frame()
	check("不折行")
}

func TestThinkingCodeBlockAlignment(t *testing.T) {
	const codeLine = `return 42`
	ch := New()
	ch.ExpandWork = true
	ch.SetItems(decodeItems(t, `[{"kind":"work","id":"w","steps":[
		{"kind":"thinking","id":"th","text":"`+"```go\\n"+codeLine+"\\n```"+`","running":false,"seconds":2}
	]}]`))
	tt := newTester(t, ch, 700, 700, false)
	uitest.Click(t, tt, "思考已完成 · 用时 2 秒")
	tt.Frame()

	lang, ok := tt.Find("go")
	if !ok {
		t.Fatalf("找不到思考代码块语言标签：%q", tt.Texts())
	}
	body, ok := tt.Find(codeLine)
	if !ok {
		t.Fatalf("找不到思考代码块正文：%q", tt.Texts())
	}
	if abs(body.X-lang.X) > 0.5 {
		t.Errorf("思考代码块正文左缘 %v 未对齐语言标签左缘 %v", body.X, lang.X)
	}
}

func TestBlockMathScrollBottomClearance(t *testing.T) {
	formula := `\sum_{i=1}^{n} \frac{a_i + b_i}{c_i + d_i}`
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a-math",
		Text: "开头\n\n$$\n" + formula + "\n$$\n\n结尾",
	}})
	tt := newTester(t, ch, 600, 600, false)
	tt.Frame()

	fRect, ok := tt.Find(formula)
	if !ok {
		t.Fatalf("找不到块公式：%q", tt.Texts())
	}
	tail, ok := tt.Find("结尾")
	if !ok {
		t.Fatalf("找不到后续段落：%q", tt.Texts())
	}
	// 块公式容器底部至少预留 ScrollbarTrack（12 DIP）加上 Markdown 段落间距。
	if gap := tail.Y - (fRect.Y + fRect.H); gap < widget.ScrollbarTrack+6 {
		t.Errorf("块公式底边到后续段落间距 %v 过小，未给滚动条留足空间（ScrollbarTrack=%v）", gap, widget.ScrollbarTrack)
	}
}

func TestFramedCardSegmentNoDoubleBorder(t *testing.T) {
	colors := widget.For(true)
	sameRGB := func(p color.RGBA, want s.Color) bool {
		return p.R == want.R && p.G == want.G && p.B == want.B
	}

	// 单段卡片
	single := New()
	single.Framed = true
	single.SetItems([]items.Item{{Kind: items.Answer, ID: "only", Text: "单段内容"}})
	ts := newTester(t, single, 800, 400, true)
	ts.Frame()
	if r, ok := ts.Find("单段内容"); !ok {
		t.Fatal("单段 Framed 卡片未渲染内容")
	} else if p := ts.Image().RGBAAt(int(r.X-8), int(r.Y+r.H/2)); !sameRGB(p, colors.Card) {
		t.Errorf("单段卡片内底色 = %v，期望 Card %v", p, colors.Card)
	}

	// 多段卡片：从第一段到最后一段沿卡片内侧左留白（无文字处）纵向扫描，段间不能出现横向分隔边框。
	multi := New()
	multi.Framed = true
	multi.SetItems(longConversation("seg", 2))
	tm := newTester(t, multi, 900, 1200, true)
	tm.Frame()
	img := tm.Image()
	first, ok := tm.Find("第 seg0 个回答。")
	if !ok {
		t.Fatalf("找不到首段回答：%q", tm.Texts())
	}
	last, ok := tm.Find("第 seg1 个回答。")
	if !ok {
		t.Fatalf("找不到末段回答：%q", tm.Texts())
	}
	sampleX := int(first.X - 8)
	for y := int(first.Y); y <= int(last.Y); y++ {
		if p := img.RGBAAt(sampleX, y); !sameRGB(p, colors.Card) {
			t.Fatalf("多段卡片段间 (%d,%d) 出现非卡片底色像素 %v（期望连续 Card %v），疑似残留段间横边", sampleX, y, p, colors.Card)
		}
	}
}

func TestStepDetailFilePathAlignment(t *testing.T) {
	ch := New()
	ch.ExpandWork = true
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-path",
		Steps: []items.Step{{
			Kind:   items.Tool,
			ID:     "s-read",
			Name:   "Read",
			Input:  map[string]any{"file_path": "/workspace/src/app.go"},
			Status: items.ToolSuccess,
			Result: "package main",
			Icon:   "file",
			Title:  "读取 app.go",
			Path:   "/workspace/src/app.go",
		}},
	}})
	tt := newTester(t, ch, 700, 600, false)
	uitest.Click(t, tt, "读取 app.go")
	tt.Frame()

	title, ok := tt.Find("读取 app.go")
	if !ok {
		t.Fatal("找不到步骤标题")
	}
	pathRect, ok := tt.Find("/workspace/src/app.go")
	if !ok {
		t.Fatal("找不到路径条文字")
	}
	if abs(pathRect.X-title.X) > 0.5 {
		t.Errorf("步骤详情路径条左缘 %v 未对齐步骤标题左缘 %v", pathRect.X, title.X)
	}
}

func TestDiffViewBackgroundAndTruncatedGap(t *testing.T) {
	ch := New()
	ch.ExpandWork = true
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-diff",
		Steps: []items.Step{{
			Kind:   items.Tool,
			ID:     "s-edit",
			Name:   "Edit",
			Status: items.ToolSuccess,
			Icon:   "edit",
			Title:  "编辑 main.go",
			Path:   "/workspace/src/main.go",
			Diff: &items.Diff{
				Path:      "/workspace/src/main.go",
				Numbered:  true,
				Truncated: true,
				Hunks: []items.Hunk{{Lines: []items.Line{
					{Kind: items.Context, Text: "package main", Old: 1, New: 1},
					{Kind: items.Removed, Text: "old()", Old: 2},
					{Kind: items.Added, Text: "new()", New: 2},
					{Kind: items.Context, Text: "// tail", Old: 3, New: 3},
				}}},
			},
		}},
	}})
	tt := newTester(t, ch, 800, 600, true)
	uitest.Click(t, tt, "编辑 main.go")
	tt.Frame()

	tailLine, ok := tt.AccessNamed("// tail")
	if !ok {
		t.Fatalf("找不到 diff 末行")
	}
	// 末行右侧的空白处也要铺满 NestedBlock 底色。
	img := tt.Image()
	colors := widget.For(true)
	sx := int(tailLine.Bounds.X + tailLine.Bounds.W - 8)
	sy := int(tailLine.Bounds.Y + tailLine.Bounds.H/2)
	got := img.RGBAAt(sx, sy)
	if got.R != colors.NestedBlock.R || got.G != colors.NestedBlock.G || got.B != colors.NestedBlock.B {
		t.Errorf("深色 DiffView 背景 (%d,%d) = %v，期望 NestedBlock %v（而非 Window %v）", sx, sy, got, colors.NestedBlock, colors.Window)
	}

	clipped, ok := tt.Find(locales.ChatDiffClipped())
	if !ok {
		t.Fatalf("找不到截断提示 %q", locales.ChatDiffClipped())
	}
	// 无展开按钮时截断提示顶部补 6 DIP 内边距：框顶前 5 像素不应画出文字，保持纯 NestedBlock 底色。
	for dy := 0; dy < 5; dy++ {
		y := int(clipped.Y) + dy
		for x := int(clipped.X) + 10; x < int(clipped.X+clipped.W)-10; x++ {
			p := img.RGBAAt(x, y)
			if p.R != colors.NestedBlock.R || p.G != colors.NestedBlock.G || p.B != colors.NestedBlock.B {
				t.Fatalf("无展开按钮时截断提示顶部第 %d 像素 (%d,%d) 出现文字像素 %v，期望至少 6 DIP 留白", dy, x, y, p)
			}
		}
	}
}

func TestActionRowTopGapUniform(t *testing.T) {
	ch := New()
	ch.Actions = func(user items.Item, _ int) {
		ActionButton(widget.IconRefresh, "重试-"+user.ID, true)
	}
	ch.SetItems([]items.Item{
		{Kind: items.User, ID: "u1", Text: "一", RoundLast: "a1"},
		{Kind: items.Answer, ID: "a1", Text: "回答正文"},
		{Kind: items.User, ID: "u2", Text: "二", RoundLast: "th2"},
		{Kind: items.Thought, ID: "th2", Text: "思考正文"},
		{Kind: items.User, ID: "u3", Text: "三", RoundLast: "w3"},
		{Kind: items.Work, ID: "w3", Steps: []items.Step{{Kind: items.Tool, ID: "s3", Name: "Bash", Status: items.ToolSuccess}}},
		{Kind: items.User, ID: "u4", Text: "四", RoundLast: "n4"},
		{Kind: items.Notice, ID: "n4", Text: "出错提示", Error: true},
	})
	tt := newTester(t, ch, 800, 1400, false)
	tt.Frame()
	tt.Frame()

	gapOf := func(contentText, btnName string) float32 {
		t.Helper()
		content, ok := tt.Find(contentText)
		if !ok {
			t.Fatalf("找不到内容 %q", contentText)
		}
		btn, ok := tt.AccessNamed(btnName)
		if !ok {
			t.Fatalf("找不到操作按钮 %q", btnName)
		}
		return btn.Bounds.Y - (content.Y + content.H)
	}

	answerGap := gapOf("回答正文", "重试-u1")
	thoughtGap := gapOf("思考正文", "重试-u2")
	if abs(answerGap-thoughtGap) > 1.5 {
		t.Errorf("answerBlock 操作排顶距 %v 与 thoughtBlock %v 不一致", answerGap, thoughtGap)
	}
	if thoughtGap < 5 || thoughtGap > 9 {
		t.Errorf("thoughtBlock 操作排顶距 %v 超出 6~8 DIP 范围", thoughtGap)
	}
	// 单步 workGroup 扁平化为单层卡片，高度 42 DIP，按钮紧贴卡片下缘（MarginY 4 + actionRow top 2 = 6 DIP）。
	workTitle, ok := tt.Find("Bash")
	if !ok {
		t.Fatalf("找不到单步工作组标题：%q", tt.Texts())
	}
	workBtn, ok := tt.AccessNamed("重试-u3")
	if !ok {
		t.Fatal("找不到工作组操作按钮")
	}
	// 单步卡片高 42、标题竖直居中，按钮在卡片下方 6 DIP：按钮距标题底 = (42 - 标题行高) / 2 + 6，行高 6~24 时落在 15~24。
	if workGap := workBtn.Bounds.Y - (workTitle.Y + workTitle.H); workGap < 15 || workGap > 24 {
		t.Errorf("workGroup 操作排距标题底 %v 超出预期范围（15~24 DIP）", workGap)
	}
}

func TestEarlierRowTwoLineRetryNoOverflow(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{Kind: items.Answer, ID: "a1", Text: "第一条回答"}})
	ch.Earlier = Earlier{
		Skipped: 10,
		Failed:  strings.Repeat("连接断开导致加载更早记录失败，", 3),
		Retry:   true,
	}
	ch.LoadEarlier = func() {}
	tt := newTester(t, ch, 340, 600, false)
	tt.Frame()

	retry, ok := tt.AccessNamed(locales.ChatTapToRetry(ch.Earlier.Failed))
	if !ok {
		t.Fatal("找不到重试按钮")
	}
	first, ok := tt.Find("第一条回答")
	if !ok {
		t.Fatal("找不到下方首条回答")
	}
	if retry.Bounds.Y+retry.Bounds.H > first.Y {
		t.Errorf("两行重试提示溢出覆盖下方内容：retry=%+v, first=%+v", retry.Bounds, first)
	}
}

func TestLastCodeBlockUsesVisibleCompletedAnswers(t *testing.T) {
	ch := New()
	const previous = "\tvalue := 123\n"
	first := items.Item{Kind: items.Answer, ID: "a", Text: "```go\nfirst\n```\n\n~~~go\n" + previous + "~~~\n"}
	var lines = []items.Item{
		first,
		{Kind: items.User, ID: "u", Text: "~~~\n用户代码\n~~~"},
		{Kind: items.Thought, ID: "t", Text: "~~~\n思考代码\n~~~"},
		{Kind: items.Answer, ID: "a2", Text: "只有 `行内代码`\n\n```\n  \n```\n\n~~~go\n未完成", Streaming: true},
	}
	ch.SetItems(lines)
	if got := ch.LastCodeBlock(); got != previous {
		t.Fatalf("复制到了未完成或非回答中的代码 %q", got)
	}
	ch.SetItems(append(lines, items.Item{Kind: items.Answer, ID: "a3", Text: "~~~\n原始数据\n~~~", RenderedText: "> ```go\n> 显示内容\n> ```\n\n后面还有内容", Streaming: true}))
	if got := ch.LastCodeBlock(); got != "显示内容\n" {
		t.Fatalf("未按渲染后的代码块复制 %q", got)
	}
	ch.SetItems(lines[1:])
	if got := ch.LastCodeBlock(); got != "" {
		t.Fatalf("没有完整代码时仍复制了 %q", got)
	}
}

package chatview

import (
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func step(t *testing.T, js string) items.Step {
	t.Helper()
	list := decodeItems(t, `[{"kind":"work","id":"w","steps":[`+js+`]}]`)
	return list[0].Steps[0]
}

func lineKinds(hunks []items.Hunk) string {
	var b strings.Builder
	for k, h := range hunks {
		if k > 0 {
			b.WriteByte('|')
		}
		for _, l := range h.Lines {
			b.WriteByte(map[items.LineKind]byte{items.Added: '+', items.Removed: '-', items.Context: ' '}[l.Kind])
		}
	}
	return b.String()
}

func TestDiffDrawn(t *testing.T) {
	p := step(t, `{"kind":"tool","id":"e","name":"tool","status":"success",
		"diff":{"path":"/w/a.go","numbered":true,"hunks":[{"lines":[{"kind":"context","text":"a","old":10,"new":10},{"kind":"removed","text":"x","old":11},{"kind":"added","text":"y","new":11}]}]}}`).Diff
	if p == nil || diffLabel(p) != "" || lineKinds(p.Hunks) != " -+" {
		t.Fatalf("带真实行号的改动：%+v", p)
	}
	added, removed, total := p.Counts()
	if added != 1 || removed != 1 || total != 3 {
		t.Errorf("增删 %d %d 共 %d", added, removed, total)
	}
	h := toPatch(p.Hunks).Hunks[0]
	if h.OldStart != 10 || h.OldLines != 2 || h.NewStart != 10 || h.NewLines != 2 || !slices.Equal(h.Lines, []string{" a", "-x", "+y"}) {
		t.Errorf("补丁：%+v", h)
	}
	if startsAtTop(p.Hunks[0]) {
		t.Error("从第 10 行起的一段当成了从头起")
	}

	edit := step(t, `{"kind":"tool","id":"e","name":"tool","status":"success",
		"diff":{"path":"/w/b.go","truncated":true,"replace_all":true,"hunks":[{"lines":[{"kind":"removed","text":"x","old":1},{"kind":"added","text":"y","new":1}]}]}}`).Diff
	if edit == nil || diffLabel(edit) != "全部替换" {
		t.Errorf("按新旧字符串对比的改动：%+v", edit)
	}
	over := step(t, `{"kind":"tool","id":"w","name":"tool","status":"success",
		"diff":{"path":"/w/a.go","overwrite":true,"numbered":true,"hunks":[{"lines":[{"kind":"removed","text":"x","old":1},{"kind":"added","text":"y","new":1}]}]}}`).Diff
	if over == nil || diffLabel(over) != "整份重写" {
		t.Errorf("整份重写：%+v", over)
	}
}

func TestDiffNewFile(t *testing.T) {
	p := step(t, `{"kind":"tool","id":"w","name":"tool","status":"running",
		"diff":{"path":"/w/new.txt","created":true,"numbered":true,"hunks":[{"lines":[{"kind":"added","text":"一","new":1},{"kind":"added","text":"二","new":2}]}]}}`).Diff
	if p == nil || diffLabel(p) != "新文件" || lineKinds(p.Hunks) != "++" {
		t.Fatalf("新建：%+v", p)
	}
	if !startsAtTop(p.Hunks[0]) || sideText(p.Hunks[0], items.Removed) != "一\n二\n" || sideText(p.Hunks[0], items.Added) != "" {
		t.Error("新建文件的两边文字不对")
	}
	empty := step(t, `{"kind":"tool","id":"w","name":"tool","status":"success","diff":{"path":"/w/e.txt","created":true,"hunks":[]}}`).Diff
	if _, _, total := empty.Counts(); total != 0 || diffLabel(empty) != "新文件" {
		t.Errorf("空文件：%+v", empty)
	}
}

func TestNoDiffNotDrawn(t *testing.T) {
	s := step(t, `{"kind":"tool","id":"e","name":"Edit","status":"failed","input":{"file_path":"/a","old_string":"x","new_string":"y"},"result":"找不到"}`)
	if v := New().changeView(s); v != nil {
		t.Errorf("没有 diff 也画成了对比：%+v", v)
	}
	onlyPatch := step(t, `{"kind":"tool","id":"p","name":"Edit","status":"success","input":{"file_path":"/a"},
		"patch":{"hunks":[{"lines":[{"kind":"removed","text":"x","old":3},{"kind":"added","text":"y","new":3}]}]}}`)
	if v := New().changeView(onlyPatch); v != nil {
		t.Errorf("只有 patch 也画成了对比：%+v", v)
	}
}

func TestTakeLines(t *testing.T) {
	hunks := []items.Hunk{{Lines: make([]items.Line, 5)}, {Lines: make([]items.Line, 5)}}
	got := takeLines(hunks, 7)
	if len(got) != 2 || len(got[0].Lines) != 5 || len(got[1].Lines) != 2 {
		t.Errorf("取 7 行：%+v", got)
	}
	if len(takeLines(hunks, 5)) != 1 || len(takeLines(hunks, 100)) != 2 {
		t.Error("取整段时多取或少取了")
	}
}

func TestDisplayLineAndHunkStart(t *testing.T) {
	long := strings.Repeat("字", maxLineRunes+10)
	if got := displayLine(long); !strings.HasSuffix(got, " …") || len([]rune(got)) != maxLineRunes+2 {
		t.Errorf("长行没截断：%d 字", len([]rune(got)))
	}
	if displayLine("a\r") != "a" {
		t.Error("回车没去掉")
	}
	at, ok := hunkRange("@@ -12,7 +14,8 @@")
	if _, bad := hunkRange("不是标题"); !ok || bad || at != [4]int{12, 7, 14, 8} {
		t.Error("读不出分隔条的起始行")
	}
}

func TestDiffCountsUsesDeferredPrecomputedTotals(t *testing.T) {
	d := step(t, `{"kind":"tool","id":"d1","name":"Edit","status":"success","has_detail":true,"diff":{"path":"/w/big.go","numbered":true,"added":17,"removed":9,"line_count":26,"deferred":true,"hunks":null}}`).Diff
	added, removed, total := d.Counts()
	if added != 17 || removed != 9 || total != 26 {
		t.Fatalf("deferred diffCounts = (%d,%d,%d), want (17,9,26)", added, removed, total)
	}
}

func TestDiffCopyTextFormat(t *testing.T) {
	d := &items.Diff{
		Path:     "/w/a.go",
		Numbered: true,
		Hunks: []items.Hunk{
			{Lines: []items.Line{
				{Kind: items.Context, Text: "a", Old: 1, New: 1},
				{Kind: items.Removed, Text: "old", Old: 2},
				{Kind: items.Added, Text: "new", New: 2},
			}},
			{Lines: []items.Line{
				{Kind: items.Added, Text: "tail", New: 20},
			}},
		},
	}
	want := " a\n-old\n+new\n\n+tail"
	if got := diffCopyText(d); got != want {
		t.Fatalf("diffCopyText = %q, want %q", got, want)
	}
	if got := diffCopyText(&items.Diff{Path: "/w/empty.go", Deferred: true}); got != "" {
		t.Fatalf("deferred diffCopyText = %q, want empty", got)
	}
}

func TestFileChangeDualIconButtonsSideBySide(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w1",
		Steps: []items.Step{{
			Kind:   items.Tool,
			ID:     "e1",
			Name:   "Edit",
			Status: items.ToolSuccess,
			Icon:   "edit",
			Title:  "编辑 main.go",
			Path:   "/workspace/src/main.go",
			Diff: &items.Diff{
				Path:     "/workspace/src/main.go",
				Numbered: true,
				Hunks: []items.Hunk{{Lines: []items.Line{
					{Kind: items.Context, Text: "package main", Old: 1, New: 1},
					{Kind: items.Removed, Text: "old()", Old: 2},
					{Kind: items.Added, Text: "new()", New: 2},
				}}},
			},
		}},
	}})
	tt := newTester(t, ch, 760, 560, false)
	tt.Frame()
	// 展开单步时间线里的文件改动卡片。
	uitest.Click(t, tt, "编辑 main.go")
	tt.Frame()

	pathBtn, okPath := tt.AccessByRole(ui.RoleButton, locales.ChatCopyFilePath())
	contentBtn, okContent := tt.AccessByRole(ui.RoleButton, locales.ChatCopyDiffContent())
	if !okPath || !okContent {
		t.Fatalf("文件改动顶栏应并列显示两个纯图标按钮（复制路径=%v，复制内容=%v）：%v", okPath, okContent, tt.AccessAll())
	}
	// 两个按钮均为 24×24 纯图标圆钮，水平并列且图形互不相同（IconLink vs IconCopy）。
	if pathBtn.Bounds.X >= contentBtn.Bounds.X {
		t.Fatalf("复制路径钮 (%+v) 应在复制内容钮 (%+v) 左侧并列", pathBtn.Bounds, contentBtn.Bounds)
	}
	if pathBtn.Bounds.Y != contentBtn.Bounds.Y {
		t.Fatalf("两个顶栏图标按钮应水平对齐：path=%+v content=%+v", pathBtn.Bounds, contentBtn.Bounds)
	}
	if pathBtn.Bounds.W != widget.FlatSM.Box || pathBtn.Bounds.H != widget.FlatSM.Box ||
		contentBtn.Bounds.W != widget.FlatSM.Box || contentBtn.Bounds.H != widget.FlatSM.Box {
		t.Fatalf("两个顶栏按钮应为 %v×%v 纯图标圆钮：path=%+v content=%+v", widget.FlatSM.Box, widget.FlatSM.Box, pathBtn.Bounds, contentBtn.Bounds)
	}
	img := tt.Image()
	crop := func(r ui.Rect) []byte {
		x0, y0 := int(r.X), int(r.Y)
		w, h := int(r.W), int(r.H)
		buf := make([]byte, 0, w*h*4)
		for y := y0; y < y0+h; y++ {
			off := img.PixOffset(x0, y)
			buf = append(buf, img.Pix[off:off+w*4]...)
		}
		return buf
	}
	if slices.Equal(crop(pathBtn.Bounds), crop(contentBtn.Bounds)) {
		t.Fatalf("两个顶栏纯图标按钮的图标必须不同（复制路径 vs 复制内容）")
	}

	tt.SetClipboard("")
	uitest.Click(t, tt, locales.ChatCopyFilePath())
	if got := tt.Clipboard(); got != "/workspace/src/main.go" {
		t.Fatalf("点击复制路径后剪贴板 = %q, want %q", got, "/workspace/src/main.go")
	}

	tt.SetClipboard("")
	uitest.Click(t, tt, locales.ChatCopyDiffContent())
	wantContent := " package main\n-old()\n+new()"
	if got := tt.Clipboard(); got != wantContent {
		t.Fatalf("点击复制内容后剪贴板 = %q, want %q", got, wantContent)
	}
}

func TestHunkGapLinesIntegration(t *testing.T) {
	// 1. 带真实行号的两个相邻 hunk，中间跳过 12 行 -> 使用 items.HunkGapLines 输出「未改动 12 行」。
	normalHunks := []items.Hunk{
		{Lines: []items.Line{
			{Kind: items.Context, Text: "a", Old: 10, New: 10},
			{Kind: items.Removed, Text: "x", Old: 11},
			{Kind: items.Added, Text: "y", New: 11},
			{Kind: items.Context, Text: "b", Old: 12, New: 12},
		}},
		{Lines: []items.Line{
			{Kind: items.Context, Text: "c", Old: 25, New: 25},
			{Kind: items.Added, Text: "z", New: 26},
		}},
	}
	if got := hunkSeparatorText(normalHunks, 0, true, 0); got != locales.ChatHunkLine(10) {
		t.Fatalf("hunk[0] numbered = %q, want %q", got, locales.ChatHunkLine(10))
	}
	if got := hunkSeparatorText(normalHunks, 1, true, 0); got != locales.ChatUnchangedLines(12) {
		t.Fatalf("hunk[1] gap = %q, want %q", got, locales.ChatUnchangedLines(12))
	}
	// Numbered=false 守卫：绝不算出假行号或假省略行。
	if got := hunkSeparatorText(normalHunks, 1, false, 0); got != "⋯" {
		t.Fatalf("unnumbered hunk[1] = %q, want ⋯", got)
	}

	// 2. 纯删除 hunk（New=0）：相邻间距回退 Old 行号，首段起始行回退 Old 行号。
	pureDeleteHunks := []items.Hunk{
		{Lines: []items.Line{
			{Kind: items.Removed, Text: "del1", Old: 10},
			{Kind: items.Removed, Text: "del2", Old: 11},
		}},
		{Lines: []items.Line{
			{Kind: items.Removed, Text: "del3", Old: 20},
		}},
	}
	if got := hunkSeparatorText(pureDeleteHunks, 0, true, 0); got != locales.ChatHunkLine(10) {
		t.Fatalf("pure-delete hunk[0] = %q, want %q", got, locales.ChatHunkLine(10))
	}
	if got := hunkSeparatorText(pureDeleteHunks, 1, true, 0); got != locales.ChatUnchangedLines(8) {
		t.Fatalf("pure-delete hunk[1] gap = %q, want %q", got, locales.ChatUnchangedLines(8))
	}
	if got := hunkGapText("@@ -20,1 +0,0 @@", true); got != locales.ChatHunkLine(20) {
		t.Fatalf("hunkGapText pure-delete = %q, want %q", got, locales.ChatHunkLine(20))
	}
	if got := hunkGapText("@@ -20,1 +0,0 @@", false); got != "⋯" {
		t.Fatalf("hunkGapText unnumbered = %q, want ⋯", got)
	}

	// 3. 端到端渲染：验证纯删除 hunk 与常规 hunk 之间在界面上实际画出「未改动 12 行」。
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-gap",
		Steps: []items.Step{{
			Kind:   items.Tool,
			ID:     "e-gap",
			Name:   "Edit",
			Status: items.ToolSuccess,
			Icon:   "edit",
			Title:  "编辑 gap.go",
			Path:   "/w/gap.go",
			Diff: &items.Diff{
				Path:     "/w/gap.go",
				Numbered: true,
				Hunks: []items.Hunk{
					{Lines: []items.Line{
						{Kind: items.Context, Text: "top", Old: 10, New: 10},
						{Kind: items.Removed, Text: "old1", Old: 11},
						{Kind: items.Added, Text: "new1", New: 11},
						{Kind: items.Context, Text: "mid", Old: 12, New: 12},
					}},
					{Lines: []items.Line{
						{Kind: items.Removed, Text: "onlyRemoved", Old: 25},
					}},
				},
			},
		}},
	}})
	tt := newTester(t, ch, 760, 620, false)
	tt.Frame()
	uitest.Click(t, tt, "编辑 gap.go")
	tt.Frame()
	if !tt.HasText(locales.ChatUnchangedLines(12)) {
		t.Fatalf("界面应显示纯删除 hunk 间距 %q，实际文本：%q", locales.ChatUnchangedLines(12), tt.Texts())
	}
}

func TestFileChangeCollapsedCardDualIconButtons(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-multi",
		Steps: []items.Step{
			{
				Kind:   items.Tool,
				ID:     "t-read",
				Name:   "Read",
				Status: items.ToolSuccess,
				Icon:   "file",
				Title:  "读取 helper.go",
				Path:   "/workspace/helper.go",
			},
			{
				Kind:   items.Tool,
				ID:     "t-edit",
				Name:   "Edit",
				Status: items.ToolSuccess,
				Icon:   "edit",
				Title:  "编辑 app.go",
				Path:   "/workspace/app.go",
				Diff: &items.Diff{
					Path:     "/workspace/app.go",
					Numbered: true,
					Hunks: []items.Hunk{{Lines: []items.Line{
						{Kind: items.Removed, Text: "v := 1", Old: 5},
						{Kind: items.Added, Text: "v := 2", New: 5},
					}}},
				},
			},
		},
	}})
	tt := newTester(t, ch, 760, 600, false)
	tt.Frame()
	if tt.HasText("app.go") {
		t.Fatalf("多步工作组折叠态不应外露文件改动卡片：%q", tt.Texts())
	}
	uitest.Click(t, tt, "调用 2 个工具")
	uitest.Click(t, tt, "编辑 app.go")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ChatCopyFilePath()); !ok {
		t.Fatalf("步骤卡片展开后缺少复制路径按钮：%v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ChatCopyDiffContent()); !ok {
		t.Fatalf("步骤卡片展开后缺少复制内容按钮：%v", tt.AccessAll())
	}
	tt.SetClipboard("")
	uitest.Click(t, tt, locales.ChatCopyDiffContent())
	if got := tt.Clipboard(); got != "-v := 1\n+v := 2" {
		t.Fatalf("步骤卡片复制内容 = %q", got)
	}
}

func TestExtraChangeViewsSingleDifferentPath(t *testing.T) {
	ch := New()
	s := items.Step{
		Kind: items.Tool,
		ID:   "t-multi-diff",
		Diff: &items.Diff{
			Path:  "/workspace/a.go",
			Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "a", New: 1}}}},
		},
		Diffs: []items.Diff{{
			Path:  "/workspace/b.go",
			Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "b", New: 1}}}},
		}},
	}
	extras := ch.extraChangeViews(s)
	if len(extras) != 1 || extras[0].change.Path != "/workspace/b.go" {
		t.Fatalf("extraChangeViews = %+v, want single /workspace/b.go", extras)
	}
}

func TestCollapsedChangesDiffsOnly(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-diffs-only",
		Steps: []items.Step{
			{
				Kind:   items.Tool,
				ID:     "t-read",
				Name:   "Read",
				Status: items.ToolSuccess,
				Icon:   "file",
				Title:  "读取 helper.go",
				Path:   "/workspace/helper.go",
			},
			{
				Kind:   items.Tool,
				ID:     "t-edit-diffs",
				Name:   "Edit",
				Status: items.ToolSuccess,
				Icon:   "edit",
				Title:  "编辑 only_diffs.go",
				Path:   "/workspace/only_diffs.go",
				Diffs: []items.Diff{{
					Path:     "/workspace/only_diffs.go",
					Numbered: true,
					Hunks: []items.Hunk{{Lines: []items.Line{
						{Kind: items.Added, Text: "ok := true", New: 1},
					}}},
				}},
			},
		},
	}})
	tt := newTester(t, ch, 760, 600, false)
	tt.Frame()
	if tt.HasText("only_diffs.go") {
		t.Fatalf("仅含 Diffs 的步骤在工作组折叠态不应外露：%q", tt.Texts())
	}
	uitest.Click(t, tt, "调用 2 个工具")
	uitest.Click(t, tt, "编辑 only_diffs.go")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ChatCopyDiffContent()); !ok {
		t.Fatalf("仅含 Diffs 的编辑步骤未渲染或无法展开：%v", tt.AccessAll())
	}
}

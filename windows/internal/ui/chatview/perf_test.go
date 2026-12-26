package chatview

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func TestPreparedDisplayCacheHitAndInvalidation(t *testing.T) {
	cwd, home := "/work", "/home/u"
	ch := New()
	ch.ResolveBase = func() (string, string) { return cwd, home }

	src := "公式 $a+b$ 与 [file](notes.md)"
	out1 := ch.preparedMarkdownFor("a1", src, false)
	if ch.prepared.misses != 1 {
		t.Fatalf("首次预处理应未命中 1 次，实际 %d", ch.prepared.misses)
	}
	out2 := ch.preparedMarkdownFor("a1", src, false)
	if out2 != out1 || ch.prepared.misses != 1 {
		t.Fatalf("同输入应命中缓存且结果一致：misses=%d", ch.prepared.misses)
	}

	// cwd 变化必须未命中重算
	cwd = "/other"
	_ = ch.preparedMarkdownFor("a1", src, false)
	if ch.prepared.misses != 2 {
		t.Fatalf("cwd 变化后应重新计算，实际 misses=%d", ch.prepared.misses)
	}

	// 失效该条目后应重新计算
	ch.prepared.invalidateOwner("a1")
	_ = ch.preparedMarkdownFor("a1", src, false)
	if ch.prepared.misses != 3 {
		t.Fatalf("失效条目后应重新计算，实际 misses=%d", ch.prepared.misses)
	}

	// LRU 上界淘汰验证
	small := newPreparedDisplayCache(2, 1024)
	_ = small.getOrCompute("", "k1", "", "", false, func() string { return "v1" })
	_ = small.getOrCompute("", "k2", "", "", false, func() string { return "v2" })
	_ = small.getOrCompute("", "k3", "", "", false, func() string { return "v3" })
	if len(small.entries) != 2 {
		t.Fatalf("LRU 应限制为 2 条，实际 %d", len(small.entries))
	}
	_ = small.getOrCompute("", "k1", "", "", false, func() string { return "v1" })
	if small.misses != 4 {
		t.Fatalf("最早的 k1 应已被淘汰，实际 misses=%d", small.misses)
	}
}

func TestStreamPreparedSourceDeduplicatesSameInput(t *testing.T) {
	ch := New()
	cwd, home := "/work", "/home/u"
	ch.ResolveBase = func() (string, string) { return cwd, home }
	sig := ui.NewSignal("公式 $x^2$")
	fn := ch.streamPreparedSource(sig, true)

	got1 := fn()
	got2 := fn()
	if got1 != got2 {
		t.Fatalf("相同流式输入应返回一致输出：%q vs %q", got1, got2)
	}
	sig.Set("公式 $x^2 + 1$")
	got3 := fn()
	if got3 == got1 {
		t.Fatalf("流式输入变更后应重新计算输出：%q", got3)
	}
	cwd = "/other"
	sig.Set("公式 $x^2 + 1$ [a](b.md)")
	got4 := fn()
	if got4 == got3 {
		t.Fatalf("cwd 变化后流式输出应更新")
	}
}

func TestImageOnlyLinesShortCircuitsWithoutMediaExt(t *testing.T) {
	if own := imageOnlyLines("![diagram](arch.png)\n![shot](/tmp/a.webp)"); own != nil {
		t.Fatalf("不含音视频扩展名时应快速返回 nil，实际 %v", own)
	}
	if own := imageOnlyLines("![clip](/tmp/demo.mp4)"); len(own) != 1 {
		t.Fatalf("含 .mp4 时应识别整行图片，实际 %v", own)
	}
}

func TestRefindRunsAtMostOncePerRevision(t *testing.T) {
	ch := New()
	list := make([]items.Item, 0, 10)
	for i := range 10 {
		list = append(list, items.Item{
			ID:   fmt.Sprintf("a%d", i),
			Kind: items.Answer,
			Text: fmt.Sprintf("第 %d 条包含目标关键词", i),
		})
	}
	ch.SetItems(list)
	ch.SetFind("目标关键词")

	var ctx *ui.Context
	tt := tester.New(t, func() {
		ctx = ui.Current()
		viewstate.Mount(func() {
			ch.View()
		})
	}, 900, 1200)
	tt.Frame()
	if ch.find.refindCalls != 1 {
		t.Fatalf("10 行首次渲染时 refind 应至多运行 1 次，实际 %d", ch.find.refindCalls)
	}

	// 无关的窗口级刷新不应再次执行 refind
	ctx.Post(viewstate.Refresh)
	tt.Frame()
	if ch.find.refindCalls != 1 {
		t.Fatalf("无关窗口刷新不应触发 refind，实际 %d", ch.find.refindCalls)
	}

	// 内容修订一次时 refind 只增加 1 次
	next := make([]items.Item, len(list))
	copy(next, list)
	next = append(next, items.Item{ID: "a10", Kind: items.Answer, Text: "新增目标关键词"})
	ch.SetItems(next)
	tt.Frame()
	if ch.find.refindCalls != 2 {
		t.Fatalf("单次修订后 refind 应只增加 1 次（总计 2），实际 %d", ch.find.refindCalls)
	}
}

func TestRowViewNarrowsWaitingAndRecords(t *testing.T) {
	ch := New()
	ch.WaitingPrompt = true
	ch.RecordVersion = func(id string) uint64 {
		if id == "w-rec" {
			return 7
		}
		return 0
	}
	ch.SetItems([]items.Item{
		{ID: "u1", Kind: items.User, Text: "hi"},
		{ID: "a1", Kind: items.Answer, Text: "ok"},
		{ID: "w-done", Kind: items.Work, Steps: []items.Step{{ID: "s1", Kind: items.Tool, Name: "Read", Status: items.ToolSuccess}}},
		{ID: "w-run", Kind: items.Work, Steps: []items.Step{{ID: "s2", Kind: items.Tool, Name: "Bash", Status: items.ToolRunning}}},
		{ID: "w-rec", Kind: items.Work, Steps: []items.Step{{ID: "s3", Kind: items.Tool, Name: "Read", Status: items.ToolSuccess}}},
	})
	shown := len(ch.items)

	if v := ch.rowView("u1", 0, shown); v.waiting || v.records != 0 {
		t.Fatalf("用户行不应携带 waiting/records：%+v", v)
	}
	if v := ch.rowView("a1", 1, shown); v.waiting || v.records != 0 {
		t.Fatalf("回答行不应携带 waiting/records：%+v", v)
	}
	if v := ch.rowView("w-done", 2, shown); v.waiting || v.records != 0 {
		t.Fatalf("已完成且无记录的工作组不应携带 waiting/records：%+v", v)
	}
	if v := ch.rowView("w-run", 3, shown); !v.waiting {
		t.Fatalf("含运行中步骤的工作组应携带 waiting=true：%+v", v)
	}
	if v := ch.rowView("w-rec", 4, shown); v.records != 7 {
		t.Fatalf("关联记录的工作组应读取 RecordVersion=7，实际 %d", v.records)
	}
}

func TestSetItemsRetainsUnchangedCaches(t *testing.T) {
	ch := New()
	d := &items.Diff{Path: "a.go", Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "x", New: 1}}}}}
	s1 := items.Step{ID: "s1", Kind: items.Tool, Name: "Edit", Status: items.ToolSuccess, Diff: d}
	s2 := items.Step{ID: "s2", Kind: items.Tool, Name: "Read", Status: items.ToolSuccess, Input: json.RawMessage(`{"file":"a.go"}`)}
	initial := []items.Item{
		{ID: "u1", Kind: items.User, Text: "未变提问"},
		{ID: "u2", Kind: items.User, Text: "将被修改"},
		{ID: "a1", Kind: items.Answer, Text: "未变回答"},
		{ID: "w1", Kind: items.Work, Steps: []items.Step{s1, s2}},
	}
	ch.SetItems(initial)

	// 预热各缓存
	m1 := &widget.MarkdownCache{}
	ch.marks["u1"] = m1
	ch.marks["u2"] = &widget.MarkdownCache{}
	ch.turns.titles = map[string]string{
		"u1": "未变提问",
		"u2": "将被修改",
	}
	ch.promptCache["u1"] = promptCacheEntry{text: "未变提问", formatted: "**fmt**"}
	ch.promptCache["u2"] = promptCacheEntry{text: "将被修改", formatted: "**old**"}
	ch.preparedMarkdownFor("a1", "未变回答", false)
	cv1 := ch.changeView(s1)
	ch.details["s2"] = detailText{locale: "zh-Hans", text: "cached"}
	ch.workTimeline("w1", initial[3].Steps)
	ch.workSummary("w1", initial[3].Steps, "zh-Hans")

	next := []items.Item{
		{ID: "u1", Kind: items.User, Text: "未变提问"},
		{ID: "u2", Kind: items.User, Text: "已修改"},
		{ID: "a1", Kind: items.Answer, Text: "未变回答"},
		{ID: "w1", Kind: items.Work, Steps: []items.Step{s1, s2}},
	}
	ch.SetItems(next)

	if ch.marks["u1"] != m1 || ch.turns.titles["u1"] != "未变提问" || ch.promptCache["u1"].formatted != "**fmt**" {
		t.Fatal("未变用户条目缓存不应被清空")
	}
	if _, ok := ch.marks["u2"]; ok {
		t.Fatal("已修改用户条目的 marks 缓存应被清理")
	}
	if _, ok := ch.turns.titles["u2"]; ok {
		t.Fatal("已修改用户条目的标题缓存应被清理")
	}
	if _, ok := ch.promptCache["u2"]; ok {
		t.Fatal("已修改用户条目的 promptCache 应被清理")
	}
	if ch.changes["s1"] != cv1 {
		t.Fatal("未变步骤的 changeView 缓存应被保留")
	}
	if ch.details["s2"].text != "cached" {
		t.Fatal("未变步骤的 details 缓存应被保留")
	}
	if _, ok := ch.workTimelines["w1"]; !ok {
		t.Fatal("未变工作组的时间线缓存应被保留")
	}
	if _, ok := ch.workSummaries["w1"]; !ok {
		t.Fatal("未变工作组的摘要缓存应被保留")
	}
	if _, ok := ch.prepared.byOwner["a1"]; !ok {
		t.Fatal("未变回答的 prepared 缓存应被保留")
	}
}

func TestWorkTimelineAndSummaryCacheInvalidation(t *testing.T) {
	ch := New()
	w := items.Item{
		ID:   "w1",
		Kind: items.Work,
		Steps: []items.Step{
			{ID: "s1", Kind: items.Tool, Name: "Read", Title: "a.go", Status: items.ToolSuccess},
			{ID: "s2", Kind: items.Tool, Name: "Read", Title: "b.go", Status: items.ToolSuccess},
		},
	}
	ch.SetItems([]items.Item{w})

	rows1 := ch.workTimeline("w1", w.Steps)
	sum1 := ch.workSummary("w1", w.Steps, "zh-Hans")
	if len(rows1) == 0 || sum1 == "" {
		t.Fatalf("工作组时间线或摘要不应为空：rows=%d sum=%q", len(rows1), sum1)
	}
	if rows2 := ch.workTimeline("w1", w.Steps); &rows1[0] != &rows2[0] {
		t.Fatal("未变更的工作组应复用缓存的时间线切片")
	}
	if sum2 := ch.workSummary("w1", w.Steps, "zh-Hans"); sum2 != sum1 {
		t.Fatal("未变更的工作组应复用缓存摘要")
	}

	// PatchSteps 必须失效该工作组缓存
	if err := ch.PatchSteps(0, items.StepPatch{
		ID: "w1",
		Append: []items.Step{
			{ID: "s3", Kind: items.Tool, Name: "Bash", Title: "test", Status: items.ToolSuccess},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := ch.workTimelines["w1"]; ok {
		t.Fatal("PatchSteps 后应失效 workTimelines")
	}
	if _, ok := ch.workSummaries["w1"]; ok {
		t.Fatal("PatchSteps 后应失效 workSummaries")
	}

	// promptCache 复用测试
	calls := 0
	ch.FormatPrompt = func(s string) richtext.Text {
		calls++
		return richtext.ParseMarkdown(s)
	}
	u := items.Item{ID: "u1", Kind: items.User, Text: "**粗体**"}
	p1 := ch.formattedPrompt(u, false)
	p2 := ch.formattedPrompt(u, false)
	if p1 == "" || p2 != p1 || calls != 1 {
		t.Fatalf("formattedPrompt 应按 id+text 命中缓存：calls=%d p1=%q p2=%q", calls, p1, p2)
	}
}

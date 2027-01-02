package chatview

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func TestRendersHelperFixtures(t *testing.T) {
	for name, list := range helperFixtures(t) {
		t.Run(name, func(t *testing.T) {
			ch := New()
			ch.SetItems(list)
			tt := newTester(t, ch, 900, 3000, false)
			settleImages(ch, tt)
			for _, it := range list {
				if (it.Kind == items.User || it.Kind == items.Answer || it.Kind == items.Notice) && it.Text != "" &&
					!tt.HasText(firstLine(it.Text, 1000)) {
					t.Errorf("%s 的 %q 不在屏上：%q", it.Kind, it.Text, tt.Texts())
				}
			}
		})
	}
}

func TestCollapseScrolledWorkGroup(t *testing.T) {
	ch := New()
	ch.Top = 52
	ch.SetItems(append(unmerged(manyEdits(t, 30)), longConversation("after", 8)...))
	ch.ScrollToRow(1)
	tt := newTester(t, ch, 800, 400, false)
	tt.Frame()
	const summary = "调用 30 个工具"
	uitest.Click(t, tt, summary)
	tt.Scroll(ui.Point{X: 350, Y: 240}, 0, 550)
	tt.Frame()
	// 展开态整行摘要吸顶停留在 ch.Top 处，不再叠加右上角独立「收起」按钮。
	if _, ok := tt.Find("收起"); ok {
		t.Fatal("展开态不应再显示独立浮动「收起」按钮")
	}
	r, ok := tt.Find(summary)
	if !ok || r.Y < ch.Top || r.Y > ch.Top+24 {
		t.Fatalf("展开态摘要行未吸顶停留在 ch.Top 附近：%v %v", r, ok)
	}
	tt.ClickAt(r.Center())
	tt.Frame()
	if ch.open["work:w"].Peek() {
		t.Fatal("点击吸顶摘要行后未收起工作组")
	}
	if r, ok := tt.Find(summary); !ok || r.Y < ch.Top || r.Y+r.H > 400 {
		t.Fatalf("没在视野内收成一行摘要：%v %v", r, ok)
	}
}

func TestWorkGroupExpands(t *testing.T) {
	ch := New()
	ch.SetItems(demoItems(t))
	tt := newTester(t, ch, 900, 3000, false)
	settleImages(ch, tt)
	if !tt.HasText("思考 1 次 · 调用 5 个工具 · 1 个失败") {
		t.Fatalf("没有工作组的摘要：%q", tt.Texts())
	}
	if tt.HasText("跑配置包的测试") {
		t.Error("折叠着就显示了各步")
	}
	if len(ch.changes) != 0 || tt.HasText("新文件") || tt.HasText("现在怎么读配置") {
		t.Errorf("折叠态不应外露文件改动卡片或已结束思考预览：changes=%d texts=%q", len(ch.changes), tt.Texts())
	}
	uitest.Click(t, tt, "思考 1 次 · 调用 5 个工具 · 1 个失败")
	for _, title := range []string{"思考已完成 · 用时 4 秒", "读取 config.go", "跑配置包的测试", "修改 2 个文件", "读取 screenshot.png"} {
		if !tt.HasText(title) {
			t.Errorf("展开后没有 %q：%q", title, tt.Texts())
		}
	}
	if !tt.HasText("失败") {
		t.Error("失败的工具调用没有结果状态")
	}
	if slices.Contains(tt.Texts(), "已完成") {
		t.Errorf("已完成的工具调用不应再显示「已完成」标签：%q", tt.Texts())
	}
	head, _ := tt.Find("思考 1 次 · 调用 5 个工具 · 1 个失败")
	first, _ := tt.Find("思考已完成 · 用时 4 秒")
	last, _ := tt.Find("读取 screenshot.png")
	if !(head.Y < first.Y && first.Y < last.Y) {
		t.Errorf("时间线的顺序不对：摘要 %v，第一步 %v，最后一步 %v", head, first, last)
	}
	if tt.HasText("config_test.go:12: port = 0, want 8080") {
		t.Error("没点开就显示了结果")
	}
	uitest.Click(t, tt, "跑配置包的测试")
	if !tt.HasText("go test ./config/...") || !tt.HasText("config_test.go:12: port = 0, want 8080") {
		t.Errorf("点开一步没看到命令和结果：%q", tt.Texts())
	}
	// 思考点开是 Markdown
	uitest.Click(t, tt, "思考已完成 · 用时 4 秒")
	if !tt.HasText("config.go") || !tt.HasText("现在怎么读配置") {
		t.Errorf("点开思考没看到内容：%q", tt.Texts())
	}
	// 再点摘要收起
	uitest.Click(t, tt, "思考 1 次 · 调用 5 个工具 · 1 个失败")
	if tt.HasText("跑配置包的测试") {
		t.Error("收起后各步还在")
	}
	if !ch.open["step:t2"].Peek() {
		t.Error("收起整组后，里面那一步的展开状态丢了")
	}
}

func TestRunningGroupAndSubagent(t *testing.T) {
	ch := New()
	var opened []string
	ch.OpenSubagent = func(id string) { opened = append(opened, id) }
	ch.SetItems(demoItems(t))
	tt := newTester(t, ch, 900, 3000, false)
	settleImages(ch, tt)
	title := "正在处理第 2 步 · 子代理：检查其他读取配置的地方"
	if !tt.HasText(title) {
		t.Fatalf("在跑的一组没有说明在做什么：%q", tt.Texts())
	}
	uitest.Click(t, tt, title)
	uitest.Click(t, tt, "子代理：检查其他读取配置的地方")
	if !slices.Equal(opened, []string{"t7"}) {
		t.Errorf("点子代理那一步：%q", opened)
	}
	if tt.HasText("找出所有直接读 config 文件的地方") {
		t.Error("子代理那一步在原地展开了")
	}
}

func TestEditStepShowsDiff(t *testing.T) {
	ch := New()
	ch.SetItems(unmerged(demoItems(t)))
	tt := newTester(t, ch, 900, 3000, false)
	settleImages(ch, tt)
	uitest.Click(t, tt, "思考 1 次 · 调用 5 个工具 · 1 个失败")
	if !tt.HasText("编辑 config.go") || !tt.HasText("+5") || !tt.HasText("−1") {
		t.Fatalf("改文件那一步没有增删行数：%q", tt.Texts())
	}
	const line = "\treturn c.overrideFromEnv(), nil"
	if _, ok := tt.AccessNamed(line); ok {
		t.Error("对比默认该收着")
	}
	uitest.Click(t, tt, "编辑 config.go")
	added, ok := tt.AccessNamed(line)
	if !ok || added.Role != ui.RoleInsertion {
		t.Errorf("展开后对比里没有加上的行：%+v %v", added, ok)
	}
	uitest.Click(t, tt, "编辑 config.go")
	if ch.open["edit:t3"].Peek() {
		t.Error("再点标题没收起")
	}
}

func TestCollapsedChangeCardFolds(t *testing.T) {
	ch := New()
	ch.SetItems(manyEdits(t, 1))
	tt := newTester(t, ch, 900, 3000, false)
	tt.Frame()
	if !tt.HasText("编辑 file0.go") {
		t.Fatalf("单步编辑卡片缺少标题行：%q", tt.Texts())
	}
	if tt.HasText("调用 1 个工具") {
		t.Fatalf("单步工作组不应再套父摘要层：%q", tt.Texts())
	}
	diffShown := func() bool {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleInsertion {
				return true
			}
		}
		return false
	}
	if diffShown() {
		t.Error("卡片默认该收成一行")
	}
	uitest.Click(t, tt, "编辑 file0.go")
	if !diffShown() {
		t.Errorf("点了标题没展开：%q", tt.Texts())
	}
	uitest.Click(t, tt, "编辑 file0.go")
	if diffShown() {
		t.Error("再点没收起")
	}
}

func TestCollapsedChangesLimit(t *testing.T) {
	ch := New()
	ch.SetItems(manyEdits(t, 5))
	tt := newTester(t, ch, 900, 3000, false)
	tt.Frame()
	for k := range 5 {
		name := "file" + string(rune('0'+k)) + ".go"
		if tt.HasText(name) {
			t.Errorf("折叠态不应外露 %s", name)
		}
	}
	uitest.Click(t, tt, "调用 5 个工具")
	if !ch.open["work:w"].Peek() || !tt.HasText("修改 5 个文件") {
		t.Fatalf("点摘要行没展开整组：%q", tt.Texts())
	}
	uitest.Click(t, tt, "修改 5 个文件")
	for k, want := range []bool{true, true, true, false, false} {
		name := "file" + string(rune('0'+k)) + ".go"
		if tt.HasText(name) != want {
			t.Errorf("合并行默认预览 %s 可见=%v，应为 %v", name, !want, want)
		}
	}
	uitest.Click(t, tt, "另外 2 项")
	if !tt.HasText("file4.go") {
		t.Errorf("点「另外 2 项」后未显示剩余文件：%q", tt.Texts())
	}
}

func TestLongChangeExpands(t *testing.T) {
	var content strings.Builder
	for k := range 30 {
		content.WriteString("line " + string(rune('A'+k%26)) + "\n")
	}
	var lines []string
	for k := range 30 {
		lines = append(lines, `{"kind":"added","text":"line `+string(rune('A'+k%26))+`","new":`+strconv.Itoa(k+1)+`}`)
	}
	list := decodeItems(t, `[{"kind":"work","id":"w","steps":[{"kind":"tool","id":"t","name":"write_file","status":"success",
		"input":{"file_path":"/work/big.txt","content":`+jsonString(content.String())+`},
		"diff":{"path":"/work/big.txt","created":true,"numbered":true,"hunks":[{"lines":[`+strings.Join(lines, ",")+`]}]}}]}]`)
	ch := New()
	ch.SetItems(list)
	tt := newTester(t, ch, 900, 3000, false)
	tt.Frame()
	v := ch.changes["t"]
	if v == nil || v.total != 30 {
		t.Fatalf("对比：%+v", v)
	}
	// 收着时露头 7 行（到 line G）和尾 4 行，中间写省掉了多少
	shows := func(line string) bool {
		a, ok := tt.AccessNamed(line)
		return ok && a.Role == ui.RoleInsertion
	}
	if shows("line A") {
		t.Error("卡片默认该收成一行")
	}
	uitest.Click(t, tt, "写入 big.txt")
	if !shows("line G") || shows("line H") || !tt.HasText("省略中间 19 行") {
		t.Errorf("预览该只露头尾几行：%q", tt.Texts())
	}
	uitest.Click(t, tt, "展开全部改动 · 共 30 行")
	if !tt.HasText("收起") || !shows("line M") || tt.HasText("省略中间 19 行") {
		t.Errorf("展开后：%q", tt.Texts())
	}
	uitest.Click(t, tt, "收起")
	if shows("line M") {
		t.Error("收起后还是全部")
	}
}

func TestCopyAnswer(t *testing.T) {
	ch := New()
	ch.SetItems(demoItems(t))
	tt := newTester(t, ch, 900, 3000, false)
	settleImages(ch, tt)
	uitest.Click(t, tt, "复制")
	if tt.Clipboard() != demoAnswer {
		t.Errorf("复制到的是 %q", tt.Clipboard())
	}
	if _, ok := tt.AccessNamed("已复制"); !ok {
		t.Errorf("复制后应显示「已复制」反馈")
	}
}

func TestStreamingSplice(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{Kind: items.User, ID: "u", Text: "你好"}, {Kind: items.Answer, ID: "a", Streaming: true}})
	tt := newTester(t, ch, 700, 600, false)
	if _, ok := tt.AccessNamed("正在回答"); !ok {
		t.Error("还没有字的回答没有显示在打字")
	}
	if err := ch.Splice(1, 1, []items.Item{{Kind: items.Answer, ID: "a", Text: "你好，有什么", Streaming: true}}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second) // 逐字显现完
	if !tt.HasText("你好，有什么") || tt.HasText("复制") {
		t.Errorf("流式中：%q", tt.Texts())
	}
	stream := ch.streams["a"]
	if err := ch.Append(1, items.Append{ID: "a", Text: "可以帮你"}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if stream == nil || ch.streams["a"] != stream || !tt.HasText("你好，有什么可以帮你") {
		t.Fatalf("追加文字后原来的 Markdown 应继续显示新内容：%q", tt.Texts())
	}
	if err := ch.Splice(1, 1, []items.Item{{Kind: items.Answer, ID: "a", Text: "你好，有什么可以帮你？"}}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("你好，有什么可以帮你？") {
		t.Errorf("送完后：%q", tt.Texts())
	}
	if _, ok := tt.AccessNamed("复制"); !ok {
		t.Error("送完的回答没有复制键")
	}
	if err := ch.Splice(1, 5, nil); err == nil || len(ch.Items()) != 2 {
		t.Errorf("越界的替换：%v，列表 %d 项", err, len(ch.Items()))
	}
}

func TestCollapsedChangesOnlyBuildVisiblePreviews(t *testing.T) {
	ch := New()
	ch.SetItems(manyEdits(t, mergedPreview+4))
	tt := newTester(t, ch, 900, 1200, false)
	tt.Frame()
	if len(ch.changes) != 0 {
		t.Fatalf("工作组折叠时不应创建任何差异视图，实际创建了 %d 个", len(ch.changes))
	}
	uitest.Click(t, tt, fmt.Sprintf("调用 %d 个工具", mergedPreview+4))
	if len(ch.changes) != 0 {
		t.Fatalf("合并编辑行未展开时不应创建差异视图，实际创建了 %d 个", len(ch.changes))
	}
	uitest.Click(t, tt, fmt.Sprintf("修改 %d 个文件", mergedPreview+4))
	if len(ch.changes) != mergedPreview {
		t.Fatalf("合并行默认预览创建了 %d 个差异视图，期望 %d", len(ch.changes), mergedPreview)
	}
}

func TestSpliceRecomputesChanges(t *testing.T) {
	ch := New()
	ch.SetItems(unmerged(manyEdits(t, 2)))
	tt := newTester(t, ch, 900, 1200, false)
	tt.Frame()
	uitest.Click(t, tt, "调用 2 个工具")
	kept := ch.changes["e0"]
	if kept == nil || ch.changes["e1"] == nil {
		t.Fatal("没算对比")
	}
	next := unmerged(manyEdits(t, 2))[1]
	next.Steps[1].Diff.Hunks[0].Lines = append(next.Steps[1].Diff.Hunks[0].Lines, items.Line{Kind: items.Added, Text: "b := 3", New: 2})
	if err := ch.Splice(1, 1, []items.Item{next}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.changes["e1"] == nil || ch.changes["e1"].added != 2 {
		t.Errorf("换掉后没重算：%+v", ch.changes["e1"])
	}
	if ch.changes["e0"] == kept {
		t.Error("同一组里换掉的步骤也该重算")
	}
}

func TestExtraChangeViewsClearedByForgetStep(t *testing.T) {
	ch := New()
	d1 := items.Diff{Path: "a.go", Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "a", New: 1}}}}}
	d2 := items.Diff{Path: "b.go", Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "b", New: 1}}}}}
	s := items.Step{ID: "multi", Diff: &d1, Diffs: []items.Diff{d1, d2}}
	views := ch.extraChangeViews(s)
	if len(views) != 1 || views[0].change.Path != "b.go" {
		t.Fatalf("期望 1 个附加差异视图指向 b.go，得到 %d", len(views))
	}
	if len(ch.changes) != 0 || len(ch.extraChanges["multi"]) != 1 {
		t.Fatalf("附加差异视图不应写入 ch.changes：changes=%d extra=%d", len(ch.changes), len(ch.extraChanges["multi"]))
	}
	if again := ch.extraChangeViews(s); again[0] != views[0] {
		t.Fatal("同一版本应复用已缓存的附加差异视图")
	}
	ch.forgetStep(s)
	if _, ok := ch.extraChanges["multi"]; ok {
		t.Fatal("forgetStep 后应清理 extraChanges")
	}
}

func TestExpandedStepFollowsSplice(t *testing.T) {
	ch := New()
	ch.SetItems(demoItems(t))
	tt := newTester(t, ch, 900, 3000, false)
	uitest.Click(t, tt, "思考 1 次 · 调用 5 个工具 · 1 个失败")
	uitest.Click(t, tt, "跑配置包的测试")
	tt.Frame()
	shows := func(part string) bool {
		return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, part) })
	}
	if !shows("go test ./config/...") || shows("ok  config") {
		t.Fatalf("展开后：%q", tt.Texts())
	}
	at := slices.IndexFunc(ch.Items(), func(it items.Item) bool { return it.ID == "w1" })
	next := demoItems(t)[at]
	k := slices.IndexFunc(next.Steps, func(s items.Step) bool { return s.ID == "t2" })
	next.Steps[k].Result = "ok  config"
	if err := ch.Splice(at, 1, []items.Item{next}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !shows("ok  config") {
		t.Errorf("换掉条目后没显示新的结果：%q", tt.Texts())
	}
}

func TestFollowsEnd(t *testing.T) {
	ch := New()
	ch.SetItems(longConversation("a", 10))
	tt := newTester(t, ch, 700, 600, false)
	tt.Frame()
	if !ch.AtEnd() || !tt.HasText("第 a9 个回答。") {
		t.Fatalf("打开时不在底部：%q", tt.Texts())
	}
	add := longConversation("b", 1)
	if err := ch.Splice(len(ch.Items()), 0, add); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ch.AtEnd() || !tt.HasText("第 b0 个回答。") {
		t.Errorf("新内容来了没跟上：%q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: 350, Y: 300}, 0, -400)
	if ch.AtEnd() {
		t.Fatal("往上翻了还在底部")
	}
	if err := ch.Splice(len(ch.Items()), 0, longConversation("c", 1)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.AtEnd() || tt.HasText("第 c0 个回答。") {
		t.Error("往上翻着时被拽回了底部")
	}
	ch.ScrollToEnd()
	tt.Frame()
	if !ch.AtEnd() || !tt.HasText("第 c0 个回答。") {
		t.Errorf("ScrollToEnd 没回到底部：%q", tt.Texts())
	}
}

func TestLoadsEarlierOnScrollUp(t *testing.T) {
	ch := New()
	ch.SetItems(longConversation("n", 12))
	ch.Earlier = Earlier{Skipped: 40}
	loads := 0
	ch.LoadEarlier = func() {
		loads++
		ch.Earlier.Loading = true
	}
	tt := newTester(t, ch, 700, 600, false)
	tt.Frame()
	if loads != 0 {
		t.Fatal("没往上翻就载入了")
	}
	for range 40 {
		if loads > 0 {
			break
		}
		tt.Scroll(ui.Point{X: 350, Y: 300}, 0, -300)
	}
	if loads != 1 {
		t.Fatalf("往上翻到顶载入了 %d 次", loads)
	}
	// 载入中接着往上翻到最顶上，不再载入
	for range 5 {
		tt.Scroll(ui.Point{X: 350, Y: 300}, 0, -300)
	}
	if loads != 1 {
		t.Fatalf("载入中又载入了：%d 次", loads)
	}
	if !tt.HasText("正在载入更早的记录") {
		t.Errorf("载入中没有转圈：%q", tt.Texts())
	}
	anchor := "第 n0 个问题"
	before, ok := tt.Find(anchor)
	if !ok {
		t.Fatalf("顶上看不到第一条：%q", tt.Texts())
	}
	bar, _ := tt.Find("正在载入更早的记录")
	// 接上更早的一页：插在前面，正看着的那条留在原处，只让出「更早的记录」那一条的位置（它跟着最早的一条走了）
	if err := ch.Splice(0, 0, longConversation("m", 5)); err != nil {
		t.Fatal(err)
	}
	ch.Earlier = Earlier{Skipped: 30}
	tester.Refresh(tt)
	tt.Frame()
	after, ok := tt.Find(anchor)
	if shift := before.Y - after.Y; !ok || shift < 0 || shift > before.Y-bar.Y {
		t.Errorf("接上一页后正看着的那条从 %v 跑到了 %v（找到 %v，那一条在 %v）", before, after, ok, bar)
	}
	if tt.HasText("第 m4 个回答。") && !tt.HasText(anchor) {
		t.Error("接上的一页把正看着的推走了")
	}
	tt.Frame()
	if loads != 1 {
		t.Errorf("接上一页后没再翻就又载入了：%d 次", loads)
	}
}

func TestEarlierRowClick(t *testing.T) {
	ch := New()
	ch.SetItems(longConversation("x", 1))
	ch.Earlier = Earlier{Skipped: 7}
	loads := 0
	ch.LoadEarlier = func() { loads++ }
	tt := newTester(t, ch, 700, 900, false)
	uitest.Click(t, tt, "载入更早的 7 条记录")
	if loads != 1 {
		t.Fatalf("点了载入 %d 次", loads)
	}
	ch.Earlier = Earlier{Skipped: 7, Failed: "连接断开了", Retry: true}
	tester.Refresh(tt)
	tt.Frame()
	uitest.Click(t, tt, "连接断开了，点击重试")
	if loads != 2 {
		t.Errorf("点重试后载入 %d 次", loads)
	}
	ch.Earlier = Earlier{Skipped: 7, Failed: "会话记录不见了"}
	tester.Refresh(tt)
	tt.Frame()
	if err := tt.Click("会话记录不见了"); err != nil {
		t.Fatal(err)
	}
	if loads != 2 {
		t.Error("不能重试的也重试了")
	}
	ch.Earlier = Earlier{}
	tester.Refresh(tt)
	tt.Frame()
	if tt.HasText("更早") {
		t.Error("没有更早的记录了还显示那一行")
	}
}

func TestImages(t *testing.T) {
	shot := testPNG(t, 64, 48)
	var mu sync.Mutex
	var asked []string
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) {
		mu.Lock()
		asked = append(asked, file+"#"+ref)
		mu.Unlock()
		if ref == "bad" {
			return nil, errors.New("记录里没有这张图")
		}
		return shot, nil
	}
	ch.SetItems(decodeItems(t, `[
		{"kind":"user","id":"u","text":"看图","images":[{"kind":"session","file":"/s.jsonl","ref":"1.0"},{"kind":"session","file":"/s.jsonl","ref":"bad"}]},
		{"kind":"user","id":"u2","text":"再看","images":[{"kind":"session","file":"/s.jsonl","ref":"1.0"}]}
	]`))
	tt := newTester(t, ch, 700, 900, false)
	settleImages(ch, tt)
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"/s.jsonl#1.0", "/s.jsonl#bad"}) {
		t.Errorf("取图：%q", asked)
	}
	if images := len(uitest.ImageBounds(tt)); images != 2 {
		t.Errorf("画出 %d 张图，应为 2", images)
	}
	if _, ok := tt.AccessNamed("图片无法显示"); !ok {
		t.Error("取不到的图没有说明")
	}
}

func TestImageWithoutLoader(t *testing.T) {
	ch := New()
	ch.SetItems(decodeItems(t, `[{"kind":"work","id":"w","steps":[{"kind":"tool","id":"r","name":"read_file","status":"success",
		"input":{"file_path":"/a.png"},"result":"","images":[{"kind":"session","file":"/s.jsonl","ref":"2.0"},{"kind":"inline","key":"k","data":"不是base64"}]}]}]`))
	tt := newTester(t, ch, 700, 900, false)
	uitest.Click(t, tt, "读取 a.png")
	settleImages(ch, tt)
	n := 0
	for _, s := range tt.Texts() {
		if s == "图片无法显示" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("取不到的图说明了 %d 张：%q", n, tt.Texts())
	}
}

func TestNoticesAndFiles(t *testing.T) {
	ch := New()
	ch.SetItems(demoItems(t))
	tt := newTester(t, ch, 900, 3000, false)
	settleImages(ch, tt)
	for _, s := range []string{"已停止", "API Error: 529 服务过载，请稍后再试", "config.go", "docs"} {
		if !tt.HasText(s) {
			t.Errorf("没有 %q", s)
		}
	}
	bubble, _ := tt.Find("帮我把配置读取改成支持环境变量覆盖，顺便看看这张截图里的报错。")
	answer, _ := tt.Find("截图里的报错是端口没读到，改完以后测试通过。")
	if bubble.X+bubble.W < answer.X+answer.W-40 {
		t.Errorf("用户消息没靠右：气泡 %v，回答 %v", bubble, answer)
	}
}

func TestPictureFileShownOnlyAsItsThumbnail(t *testing.T) {
	data := base64.StdEncoding.EncodeToString(testPNG(t, 120, 80))
	ch := New()
	ch.SetItems([]items.Item{{Kind: items.User, ID: "u", Text: "看看",
		Images: []items.Image{{Kind: items.Inline, Key: "k", Data: data, Original: "/f/1/海边.png"}},
		Files:  []string{"/f/1/海边.png", "/f/2/需求.pdf"}}})
	tt := newTester(t, ch, 700, 600, false)
	settleImages(ch, tt)
	if tt.HasText("海边.png") || !tt.HasText("需求.pdf") || !tt.HasText("看看") {
		t.Errorf("小标签：海边.png %v，需求.pdf %v", tt.HasText("海边.png"), tt.HasText("需求.pdf"))
	}
}

func TestAnswerLinksAndImages(t *testing.T) {
	shot := testPNG(t, 120, 80)
	var opened []string
	asked := make(chan string, 4)
	ch := New()
	ch.OpenLink = func(url string) { opened = append(opened, url) }
	ch.LoadMarkdownImage = func(url string) ([]byte, error) {
		asked <- url
		return shot, nil
	}
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a",
		Text: "看 [文档](https://example.com/doc)。\n\n![架构图](diagram.png)",
		AnswerImages: &items.AnswerImages{
			Text:   "看 [文档](https://example.com/doc)。",
			Groups: [][]items.Image{{{Kind: items.File, Path: "/w/diagram.png"}}},
		},
	}})
	tt := newTester(t, ch, 700, 600, false)
	tt.ClickAt(linkCenter(t, tt, "文档"))
	if !slices.Equal(opened, []string{"https://example.com/doc"}) {
		t.Errorf("点链接：%q", opened)
	}
	select {
	case url := <-asked:
		if url != "/w/diagram.png" {
			t.Errorf("取图：%q", url)
		}
	case <-time.After(10 * time.Second):
		t.Error("没有取 Markdown 里的图")
	}
}

func TestBubbleFollowsWidth(t *testing.T) {
	text := strings.Repeat("把这几张图里的数据整理成一张表格，", 8)
	for _, width := range []int{1400, 700, 300} {
		ch := New()
		ch.SetItems(decodeItems(t, `[
			{"kind":"user","id":"u","text":`+jsonString(text)+`,"images":[{"kind":"inline","key":"1","data":""},{"kind":"inline","key":"2","data":""},{"kind":"inline","key":"3","data":""},{"kind":"inline","key":"4","data":""}]},
			{"kind":"answer","id":"a","text":"好的。"}
		]`))
		tt := newTester(t, ch, width, 1200, false)
		settleImages(ch, tt)
		bubble, ok := tt.Find(text)
		if !ok {
			t.Fatalf("%d 宽：没有气泡", width)
		}
		column := min(float32(width)-2*12, ContentWidth) // 列表左右各留 12（View）
		if bubble.W > column*bubbleWidthPercent/100+0.5 || bubble.X+bubble.W > float32(width) {
			t.Errorf("%d 宽：气泡 %v 超出内容宽度 %v 的 %d%%", width, bubble, column, bubbleWidthPercent)
		}
		if width >= 700 && bubble.W < column*bubbleWidthPercent/100-40 {
			t.Errorf("%d 宽：气泡 %v 没跟着窗口变宽（内容宽度 %v）", width, bubble, column)
		}
		for _, a := range tt.AccessAll() {
			if a.Name == "图片无法显示" && a.Bounds.X < 0 {
				t.Errorf("%d 宽：缩略图伸出窗口 %v", width, a.Bounds)
			}
		}
	}
}

func TestThoughtShowsInline(t *testing.T) {
	list := decodeItems(t, `[
		{"kind":"user","id":"u1","text":"看看构建"},
		{"kind":"thought","id":"m1:0","text":"先看一下构建脚本在哪"},
		{"kind":"work","id":"w:t1","steps":[{"kind":"tool","id":"t1","name":"run_command","status":"success","input":{"command":"ls"},"result":"build.sh"}]},
		{"kind":"thought","id":"m2:0","text":"找到了，接下来跑一遍"},
		{"kind":"answer","id":"m3:0","text":"构建通过了"}]`)
	ch := New()
	ch.SetItems(list)
	tt := newTester(t, ch, 900, 2000, false)
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"先看一下构建脚本在哪", "找到了，接下来跑一遍", "构建通过了"} {
		if !tt.HasText(s) {
			t.Errorf("没有直接显示 %q：%q", s, tt.Texts())
		}
	}
	n := 0
	for _, a := range tt.AccessAll() {
		if a.Name == "复制" && a.Role == ui.RoleButton {
			n++
		}
	}
	if n != 1 {
		t.Errorf("复制键 %d 个，只该在回答下面有一个", n)
	}
}

func TestCodeBlockWrapToggle(t *testing.T) {
	longLine := "const message = \"" + strings.Repeat("alpha-beta-gamma-", 12) + "end\""
	answer := "看这段代码：\n\n```go\n" + longLine + "\n```\n"
	globalWrap := true
	ch := New()
	ch.WrapLines = func() bool { return globalWrap }
	ch.SetWrapLines = func(on bool) { globalWrap = on }
	ch.SetItems([]items.Item{{Kind: items.Answer, ID: "a1", Text: answer}})
	tt := newTester(t, ch, 500, 800, false)
	tt.Frame()
	tt.Frame()

	codeBox, ok := tt.AccessNamed("代码")
	if !ok {
		t.Fatal("找不到代码块")
	}
	wrappedH := codeBox.Bounds.H

	uitest.Click(t, tt, "取消折行")
	tt.Frame()
	if globalWrap {
		t.Fatal("点取消折行后应同步写回全局开关为 false")
	}
	unwrappedBox, ok := tt.AccessNamed("代码")
	if !ok {
		t.Fatal("取消折行后找不到代码块")
	}
	if unwrappedBox.Bounds.H >= wrappedH {
		t.Errorf("取消代码折行后高度应变小：折行时 %v，不折行时 %v", wrappedH, unwrappedBox.Bounds.H)
	}

	uitest.Click(t, tt, "自动折行")
	tt.Frame()
	if !globalWrap {
		t.Fatal("点自动折行后应同步写回全局开关为 true")
	}
	restoredBox, ok := tt.AccessNamed("代码")
	if !ok {
		t.Fatal("重新折行后找不到代码块")
	}
	if restoredBox.Bounds.H != wrappedH {
		t.Errorf("重新开启折行后高度应恢复：期望 %v，实际 %v", wrappedH, restoredBox.Bounds.H)
	}

	uitest.Click(t, tt, "复制代码")
	if strings.TrimSpace(tt.Clipboard()) != longLine {
		t.Errorf("复制的代码 = %q，期望 %q", tt.Clipboard(), longLine)
	}
}

func TestGlobalWrapControlsToolDetailAndDiff(t *testing.T) {
	longText := strings.Repeat("segment-0123456789-", 14) + "end"
	globalWrap := true
	ch := New()
	ch.WrapLines = func() bool { return globalWrap }
	ch.SetWrapLines = func(on bool) { globalWrap = on }
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w1",
		Steps: []items.Step{
			{
				Kind:   items.Tool,
				ID:     "t1",
				Name:   "Bash",
				Title:  "运行命令",
				Status: items.ToolSuccess,
				Result: longText,
			},
			{
				Kind:   items.Tool,
				ID:     "t2",
				Name:   "Edit",
				Title:  "编辑 main.go",
				Status: items.ToolSuccess,
				Diff: &items.Diff{
					Path:     "main.go",
					Numbered: true,
					Hunks: []items.Hunk{{
						Lines: []items.Line{{Kind: items.Added, New: 1, Text: longText}},
					}},
				},
			},
		},
	}})
	tt := newTester(t, ch, 420, 900, false)
	tt.Frame()
	uitest.Click(t, tt, "调用 2 个工具")
	uitest.Click(t, tt, "运行命令")
	tt.Frame()
	uitest.Click(t, tt, "编辑 main.go")
	tt.Frame()

	wrappedDetail, ok := tt.Find(longText)
	if !ok {
		t.Fatalf("展开工具详情后找不到长文本：%q", tt.Texts())
	}
	wrappedDiff := ch.changes["t2"].diff
	if wrappedDiff == nil || !wrappedDiff.Wrap {
		t.Fatalf("默认开启折行时 DiffState.Wrap 应为 true：%v", wrappedDiff)
	}

	globalWrap = false
	tester.Refresh(tt)
	tt.Frame()
	unwrappedDetail, ok := tt.Find(longText)
	if !ok {
		t.Fatalf("关闭折行后找不到长文本：%q", tt.Texts())
	}
	if unwrappedDetail.H >= wrappedDetail.H {
		t.Errorf("关闭全局折行后工具详情高度应变小：折行 %v，不折行 %v", wrappedDetail.H, unwrappedDetail.H)
	}
	if ch.changes["t2"].diff.Wrap {
		t.Error("关闭全局折行后 DiffState.Wrap 应切为 false")
	}
}

func TestUserMessageDeduplicatesFilesBeyondFourImages(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.User,
		ID:   "u-5img",
		Text: "五张图加一个文档",
		Images: []items.Image{
			{Kind: items.Inline, Key: "i1", Original: "/tmp/p1.png"},
			{Kind: items.Inline, Key: "i2", Original: "/tmp/p2.png"},
			{Kind: items.Inline, Key: "i3", Original: "/tmp/p3.png"},
			{Kind: items.Inline, Key: "i4", Original: "/tmp/p4.png"},
			{Kind: items.Inline, Key: "i5", Original: "/tmp/p5.png"},
		},
		Files: []string{"/tmp/p1.png", "/tmp/p5.png", "/tmp/report.pdf"},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.Frame()
	if tt.HasText("p1.png") || tt.HasText("p5.png") {
		t.Fatalf("已作为图片附带的文件不应再显示为文件标签：%q", tt.Texts())
	}
	if !tt.HasText("report.pdf") {
		t.Fatalf("非图片附件未显示：%q", tt.Texts())
	}
}

func TestDeferredDiffCountsCollapsedAndLoadsFullOnExpand(t *testing.T) {
	ch := New()
	var mu sync.Mutex
	var calls int
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return ToolDetailValue{
			Text: "/w/big.go\n\nnew code",
			Diff: &items.Diff{
				Path:     "/w/big.go",
				Numbered: true,
				Hunks: []items.Hunk{{Lines: []items.Line{
					{Kind: items.Removed, Text: "old line", Old: 1},
					{Kind: items.Added, Text: "new line 1", New: 1},
					{Kind: items.Added, Text: "new line 2", New: 2},
				}}},
			},
		}, nil
	}
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-defer",
		Steps: []items.Step{{
			Kind:      items.Tool,
			ID:        "edit-defer",
			Name:      "Edit",
			Status:    items.ToolSuccess,
			Title:     "修改 big.go",
			Path:      "/w/big.go",
			HasDetail: true,
			Diff: &items.Diff{
				Path:      "/w/big.go",
				Numbered:  true,
				Added:     2,
				Removed:   1,
				LineCount: 3,
				Deferred:  true,
			},
		}},
	}})

	tt := newTester(t, ch, 800, 600, false)
	tt.Frame()
	if !tt.HasText("+2") || !tt.HasText("−1") {
		t.Fatalf("折叠态未展示延迟 Diff 的增删统计：%q", tt.Texts())
	}
	mu.Lock()
	if calls != 0 {
		mu.Unlock()
		t.Fatalf("折叠态不应触发 LoadToolDetailFull，calls=%d", calls)
	}
	mu.Unlock()

	ch.editOpen("edit-defer").Set(true)
	tt.Frame()
	ch.detailPending.Wait()
	tt.Frame()
	mu.Lock()
	if calls != 1 {
		mu.Unlock()
		t.Fatalf("展开后应只调用一次 LoadToolDetailFull，calls=%d", calls)
	}
	mu.Unlock()
	if added, ok := tt.AccessNamed("new line 1"); !ok || added.Role != ui.RoleInsertion {
		t.Fatalf("展开后未加载并渲染完整新增行：%+v %v (texts=%q)", added, ok, tt.Texts())
	}
	if removed, ok := tt.AccessNamed("old line"); !ok || removed.Role != ui.RoleDeletion {
		t.Fatalf("展开后未加载并渲染完整删除行：%+v %v", removed, ok)
	}
}

func TestPatchStepsAndAsyncToolDetailCache(t *testing.T) {
	ch := New()
	var mu sync.Mutex
	var calls int
	var nextText = "echo first"
	var nextErr error
	now := time.Unix(100, 0)
	ch.Now = func() time.Time { return now }
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if nextErr != nil {
			err := nextErr
			nextErr = nil
			return ToolDetailValue{}, err
		}
		if nextText == "" {
			return ToolDetailValue{}, nil
		}
		return ToolDetailValue{Text: nextText + " (" + stepID + "," + locale + ")"}, nil
	}
	getCalls := func() int {
		mu.Lock()
		defer mu.Unlock()
		return calls
	}
	setReply := func(text string, err error) {
		mu.Lock()
		defer mu.Unlock()
		nextText, nextErr = text, err
	}
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w1",
		Steps: []items.Step{
			{Kind: items.Tool, ID: "s1", Name: "Bash", Status: items.ToolRunning, Title: "运行一", HasDetail: true},
			{Kind: items.Tool, ID: "s2", Name: "Read", Status: items.ToolSuccess, Title: "读取文件"},
		},
	}})

	tt := newTester(t, ch, 900, 800, false)
	uitest.Click(t, tt, "正在处理第 2 步 · 运行一")
	tt.Frame()
	if !tt.HasText("运行一") || !tt.HasText("读取文件") {
		t.Fatalf("步骤标题未显示：%q", tt.Texts())
	}
	// 运行中拿回空串时，变为完成后应允许重新拉取详情；先测报错重试与正常缓存。
	setReply("", nil)
	uitest.Click(t, tt, "运行一")
	ch.detailPending.Wait()
	tt.Frame()
	if getCalls() != 1 {
		t.Fatalf("首次展开 calls = %d，want 1", getCalls())
	}

	// PatchSteps 更新 s1 为成功并追加 s3（HasDetail: true）
	setReply("/tmp/final.txt", nil)
	err := ch.PatchSteps(0, items.StepPatch{
		ID: "w1",
		Updates: []items.StepPatchUpdate{{
			Index: 0,
			Step:  items.Step{Kind: items.Tool, ID: "s1", Name: "Bash", Status: items.ToolSuccess, Title: "运行一", Result: "ok", HasDetail: true},
		}},
		Append: []items.Step{
			{Kind: items.Tool, ID: "s3", Name: "Write", Status: items.ToolSuccess, Title: "写入新文件", HasDetail: true},
		},
	})
	if err != nil {
		t.Fatalf("PatchSteps failed: %v", err)
	}
	tt.Frame()
	ch.detailPending.Wait()
	tt.Frame()
	if getCalls() != 2 || !tt.HasText("/tmp/final.txt (s1,") || !tt.HasText("ok") {
		t.Fatalf("完成后应重取并显示详情与结果：calls=%d texts=%q", getCalls(), tt.Texts())
	}

	// 再次渲染 s1 不再重复发请求（会话内缓存生效）
	tt.Frame()
	if getCalls() != 2 {
		t.Fatalf("已缓存详情不应重复请求：calls=%d", getCalls())
	}

	// 失败后 2 秒内不重发，超过 2 秒后重试成功
	setReply("", contextErr("timeout"))
	uitest.Click(t, tt, "写入新文件")
	ch.detailPending.Wait()
	tt.Frame()
	if getCalls() != 3 {
		t.Fatalf("s3 首次拉取 calls = %d，want 3", getCalls())
	}
	tt.Frame()
	if getCalls() != 3 {
		t.Fatalf("退避期内不应立即重试：calls=%d", getCalls())
	}
	now = now.Add(3 * time.Second)
	setReply("written body", nil)
	tt.Advance(3 * time.Second)
	ch.detailPending.Wait()
	tt.Frame()
	if getCalls() != 4 || !tt.HasText("written body (s3,") {
		t.Fatalf("超过退避期应重试成功：calls=%d texts=%q", getCalls(), tt.Texts())
	}
}

type contextErr string

func (e contextErr) Error() string { return string(e) }

func TestDragSelectScrollsLongUserBubbleAndMarkdownUp(t *testing.T) {
	makeLines := func(prefix string, n int) string {
		var b strings.Builder
		for i := range n {
			if i > 0 {
				b.WriteString("\n\n")
			}
			fmt.Fprintf(&b, "%s line %02d with enough text to scroll", prefix, i)
		}
		return b.String()
	}

	// 用户气泡（容器级 Selectable）向下拖选触发自动滚动
	userText := makeLines("User", 36)
	ch := New()
	ch.SetItems([]items.Item{{ID: "u1", Kind: items.User, Text: userText}})
	ch.ScrollToRow(0)
	tt := newTester(t, ch, 800, 360, false)
	tt.Frame()
	r, ok := tt.Find(userText)
	if !ok {
		t.Fatal("未找到用户气泡")
	}
	yBefore := r.Y
	tt.Press(ui.Point{X: r.X + 20, Y: yBefore + 15}, 0)
	tt.MoveTo(ui.Point{X: r.X + 20, Y: 350})
	// beta 的 Tester.Frame 推进一步。保持指针在底边，直到第 20 行进入选区可达的范围。
	for range 180 {
		tt.Frame()
		now, _ := tt.Find(userText)
		if now.Y+now.H*0.6 <= 350 {
			break
		}
	}
	rAfter, _ := tt.Find(userText)
	tt.Release(ui.Point{X: r.X + 20, Y: 350})
	if settled, _ := tt.Find(userText); abs(settled.Y-rAfter.Y) > 1 {
		t.Fatalf("松开鼠标后列表位置跳动：拖选结束处 %.1f，松开后 %.1f", rAfter.Y, settled.Y)
	}
	tt.Key(ui.Cmd, ui.KeyC)
	if rAfter.Y >= yBefore || !strings.Contains(tt.Clipboard(), "User line 20") {
		t.Fatalf("长用户气泡向下拖选未自动滚动：yBefore=%.1f yAfter=%.1f clipLen=%d", yBefore, rAfter.Y, len(tt.Clipboard()))
	}

	// 无浮层遮挡（Top == 0）时长 Markdown 回答从底部向上拖到列表顶边 32 DIP 内即触发向上滚动
	mdText := makeLines("Reply", 36)
	ch2 := New()
	ch2.SetItems([]items.Item{{ID: "a1", Kind: items.Answer, Text: mdText}})
	tt2 := newTester(t, ch2, 800, 360, false)
	tt2.Frame()
	lastLine := "Reply line 35 with enough text to scroll"
	rLast, ok := tt2.Find(lastLine)
	if !ok {
		t.Fatal("未找到回答末行")
	}
	yStart := rLast.Y
	tt2.Press(ui.Point{X: rLast.X + 5, Y: rLast.Y + 5}, 0)
	tt2.MoveTo(ui.Point{X: rLast.X + 5, Y: 16})
	for range 10 {
		tt2.Frame()
	}
	rUp, _ := tt2.Find(lastLine)
	// 每行文字都很短，右侧留白中只有会话列表的滑块。松手后临时滚动区就消失了。
	img := tt2.Image()
	hasThumb := func(box ui.Rect) bool {
		x := int(box.X+box.W) - widget.ScrollbarTrack/2
		for y := range img.Bounds().Dy() {
			if img.RGBAAt(x, y) != img.RGBAAt(x-widget.ScrollbarTrack, y) {
				return true
			}
		}
		return false
	}
	if hasThumb(ch2.reading.rows["a1"].Bounds()) || !hasThumb(ch2.list.Bounds()) {
		t.Error("拖选长回答时应只在会话列表右侧显示滚动条")
	}
	tt2.Release(ui.Point{X: rLast.X + 5, Y: 16})
	if rUp.Y <= yStart {
		t.Fatalf("长 Markdown 回答向上拖到顶边未自动滚动：yStart=%.1f yUp=%.1f", yStart, rUp.Y)
	}
}

func TestSingleStepFlattenAndGrowMigration(t *testing.T) {
	ch := New()
	step1 := items.Step{
		Kind:   items.Tool,
		ID:     "st-1",
		Name:   "Bash",
		Icon:   "terminal",
		Title:  "跑第一步测试",
		Status: items.ToolSuccess,
		Input:  json.RawMessage(`{"command":"go test ./..."}`),
		Result: "PASS",
	}
	ch.SetItems([]items.Item{{Kind: items.Work, ID: "w-grow", Steps: []items.Step{step1}}})
	tt := newTester(t, ch, 800, 600, false)
	tt.Frame()
	if tt.HasText("调用 1 个工具") {
		t.Fatalf("单步工作组不应展示父级摘要：%q", tt.Texts())
	}
	uitest.Click(t, tt, "跑第一步测试")
	if !tt.HasText("go test ./...") {
		t.Fatalf("展开单步后未看到命令详情：%q", tt.Texts())
	}

	// 流式增长为 2 步（第 2 步是失败的文件编辑）：已展开的单步自动迁移为整组展开，且编辑步骤显示失败状态。
	step2 := items.Step{
		Kind:   items.Tool,
		ID:     "st-2",
		Name:   "Edit",
		Icon:   "edit",
		Title:  "编辑 app.go",
		Status: items.ToolFailed,
		Diff: &items.Diff{
			Path:  "/w/app.go",
			Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "x := 1"}}}},
		},
	}
	ch.SetItems([]items.Item{{Kind: items.Work, ID: "w-grow", Steps: []items.Step{step1, step2}}})
	tt.Frame()
	if !ch.open["work:w-grow"].Peek() {
		t.Fatal("1→2 步增长后未把已展开的单步状态迁移到 work:w-grow")
	}
	if !tt.HasText("go test ./...") || !tt.HasText("编辑 app.go") || !tt.HasText("失败") {
		t.Fatalf("2 步增长后未保持展开或缺少编辑失败态：%q", tt.Texts())
	}
}

func firstLine(text string, limit int) string {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if utf8.RuneCountInString(line) > limit {
			return string([]rune(line)[:limit]) + "…"
		}
		return line
	}
	return ""
}

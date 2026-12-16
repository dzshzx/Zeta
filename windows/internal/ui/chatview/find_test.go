package chatview

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func occurrences(text, query string) [][2]int {
	var out [][2]int
	for _, m := range appendOccurrences(nil, "", segment{text: text, lower: lowerSameWidth(text)}, lowerSameWidth(query)) {
		out = append(out, [2]int{m.Start, m.End})
	}
	return out
}

func TestOccurrencesIgnoreCase(t *testing.T) {
	got := occurrences("Gradle gradlew GRADLE 构建 gradle", "gradle")
	if len(got) != 4 || got[1] != [2]int{7, 13} || got[3][0] != len("Gradle gradlew GRADLE 构建 ") {
		t.Fatalf("%v", got)
	}
	if got := occurrences("aaaa", "aa"); len(got) != 2 {
		t.Fatalf("互不重叠：%v", got)
	}
	// 小写后字节数会变的字（İ）保持原样，位置还对得上
	if got := occurrences("İx ix", "ix"); len(got) != 1 || got[0] != [2]int{len("İx "), len("İx ix")} {
		t.Fatalf("İ：%v", got)
	}
	if got := occurrences("Xİx ix", "ix"); len(got) != 1 || got[0] != [2]int{len("Xİx "), len("Xİx ix")} {
		t.Fatalf("İ 前面有要小写的字：%v", got)
	}
	if got := occurrences("ÄRGER über Ärger", "äRGer"); len(got) != 2 || got[1] != [2]int{len("ÄRGER über "), len("ÄRGER über Ärger")} {
		t.Fatalf("非 ASCII 的大小写：%v", got)
	}
	if n := testing.AllocsPerRun(10, func() { lowerSameWidth("全是小写的中文 abc") }); n != 0 {
		t.Errorf("没有要变的字时分配了 %v 次", n)
	}
}

func TestMarkdownSegmentsAreTheShownText(t *testing.T) {
	src := "# 标题\n\n改成 **粗体** 和 [链接](https://example.com) 再加 `tools/gradle`\n\n```bash\ngradle build\n```\n\n| 列 |\n|---|\n| 格子 |\n"
	var texts []string
	for _, s := range markdownSegments(src) {
		texts = append(texts, s.text)
	}
	want := []string{"标题", "改成 粗体 和 链接 再加 tools/gradle", "列", "格子"}
	if len(texts) != len(want) {
		t.Fatalf("段：%q", texts)
	}
	for i := range want {
		if texts[i] != want[i] {
			t.Errorf("第 %d 段 %q，要 %q", i, texts[i], want[i])
		}
	}
}

func TestAnswerSourceMarksHits(t *testing.T) {
	ch := New()
	answer := items.Item{Kind: items.Answer, ID: "a1", Text: "改成 **粗体** 和 `tools/gradle`，粗体就好"}
	ch.SetItems([]items.Item{{Kind: items.User, ID: "u1", Text: "粗体还是斜体"}, answer})
	ch.SetFind(" 粗体 ")
	index, count := ch.FindCount()
	if count != 3 || index != 2 {
		t.Fatalf("第 %d 个，共 %d 个", index, count)
	}
	tt := tester.New(t, func() {
		got := ch.answerSource(answer)
		want := "改成 **<mark>粗体</mark>** 和 `tools/gradle`，<mark><u>粗体</u></mark>就好"
		if got != want {
			t.Errorf("标出的原文：\n%s\n要\n%s", got, want)
		}
	}, 400, 300)
	tt.Frame()
	// 行内代码整个包起来；查找词变长时停在原来那处后面最近的一处
	ch.SetFind("gradle")
	if index, count := ch.FindCount(); count != 1 || index != 0 {
		t.Fatalf("gradle：%d/%d", index, count)
	}
	tt = tester.New(t, func() {
		if got := ch.answerSource(answer); got != "改成 **粗体** 和 <mark><u>`tools/gradle`</u></mark>，粗体就好" {
			t.Errorf("代码：%s", got)
		}
	}, 400, 300)
	tt.Frame()
	ch.SetFind("")
	if index, count := ch.FindCount(); count != 0 || index != -1 {
		t.Fatalf("停止后：%d/%d", index, count)
	}
}

func TestMarkSourceInlineCodeMultipleHits(t *testing.T) {
	ch := New()
	answer := items.Item{Kind: items.Answer, ID: "a1", Text: "检查 `foo bar foo` 和 baz"}
	ch.SetItems([]items.Item{answer})
	ch.SetFind("foo")
	index, count := ch.FindCount()
	if count != 2 || index != 1 {
		t.Fatalf("命中：%d/%d，期望 1/2", index, count)
	}
	var got string
	tt := tester.New(t, func() { ui.Watch(ch.revision.Get, func(_, _ uint64) { got = ch.answerSource(answer) }) }, 400, 300)
	tt.Frame()
	want := "检查 <mark><u>`foo bar foo`</u></mark> 和 baz"
	if got != want {
		t.Fatalf("第 2 次命中为当前项：\n得到 %q\n期望 %q", got, want)
	}
	if ch.find.at < 0 {
		t.Fatalf("第 2 次命中定位偏移为 %d，期望 >= 0", ch.find.at)
	}
	// 切回第 1 次命中同样带当前项高亮与定位
	ch.FindStep(1)
	ch.FindCount()
	tt.Frame()
	if got != want || ch.find.at < 0 {
		t.Fatalf("切回第 1 次命中：%q (at=%d)", got, ch.find.at)
	}
}

func TestReselectKeepsPlace(t *testing.T) {
	order := map[string]int{"u1": 0, "a1": 1, "u2": 2}
	before := Match{Item: "a1", Block: 1, Start: 6, End: 9}
	matches := []Match{{Item: "u1", Start: 0, End: 4}, {Item: "a1", Block: 1, Start: 2, End: 6}, {Item: "a1", Block: 3, Start: 0, End: 4}, {Item: "u2", End: 4}}
	if got := reselect(&before, matches, order); got != 2 {
		t.Errorf("停在后面最近的一处：%d", got)
	}
	if got := reselect(nil, matches, order); got != 3 {
		t.Errorf("没停过的从最后一处开始：%d", got)
	}
	if got := reselect(&matches[1], matches, order); got != 1 {
		t.Errorf("还在的不动：%d", got)
	}
}

func TestFindMarksFollowTheCurrentMatch(t *testing.T) {
	ch := New()
	answer := items.Item{Kind: items.Answer, ID: "a1", Text: "先 **粗体**，再粗体"}
	ch.SetItems([]items.Item{{Kind: items.User, ID: "u1", Text: "粗体"}, answer})
	ch.SetFind("粗体")
	if _, count := ch.FindCount(); count != 3 {
		t.Fatalf("共 %d 处", count)
	}
	got := ch.answerSource(answer)
	if got != "先 **<mark>粗体</mark>**，再<mark><u>粗体</u></mark>" {
		t.Fatalf("当前那一处在回答里：%q", got)
	}
	ch.FindStep(1) // 当前那一处换到提问里
	ch.FindCount()
	got = ch.answerSource(answer)
	if got != "先 **<mark>粗体</mark>**，再<mark>粗体</mark>" {
		t.Fatalf("换到提问里以后：%q", got)
	}
}

func TestFindExtractsOnlyWhileSearching(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{Kind: items.User, ID: "u1", Text: "粗体"}, {Kind: items.Answer, ID: "a1", Text: "先 **粗体**"}})
	tt := newTester(t, ch, 600, 800, false)
	push := func(it items.Item) {
		t.Helper()
		if err := ch.Splice(len(ch.Items()), 0, []items.Item{it}); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	tt.Frame()
	push(items.Item{Kind: items.Answer, ID: "a2", Text: "再 *粗体*"})
	if ch.find.extracted != 0 {
		t.Fatalf("没打开查找就切了 %d 次", ch.find.extracted)
	}

	ch.SetFind("粗体")
	tt.Frame()
	tt.Frame()
	if _, count := ch.FindCount(); count != 3 || ch.find.extracted != 3 {
		t.Fatalf("打开查找后共 %d 处，切了 %d 次（要 3 处、3 次）", count, ch.find.extracted)
	}
	push(items.Item{Kind: items.User, ID: "u2", Text: "还有粗体吗"})
	if _, count := ch.FindCount(); count != 4 || ch.find.extracted != 4 {
		t.Fatalf("推来一条后共 %d 处，切了 %d 次（要 4 处、4 次）", count, ch.find.extracted)
	}

	ch.SetFind("")
	tt.Frame()
	push(items.Item{Kind: items.Answer, ID: "a3", Text: "最后的粗体"})
	if ch.find.extracted != 4 {
		t.Errorf("关掉查找后又切了：一共 %d 次", ch.find.extracted)
	}
}

func TestFindHighlightsRewrittenThoughtLinks(t *testing.T) {
	ch := New()
	thought := items.Item{
		Kind:         items.Thought,
		ID:           "t1",
		Text:         "先看 <conversation://deadbeef-1111-2222-3333-444455556666>",
		RenderedText: "先看 deadbeef",
	}
	ch.SetItems([]items.Item{thought})
	ch.SetFind("deadbeef")
	if _, count := ch.FindCount(); count != 1 {
		t.Fatalf("思考条目改写后的短 ID 查找命中 = %d，want 1", count)
	}
	shown := thought
	shown.Text = thought.DisplayText()
	var got string
	tt := tester.New(t, func() { got = ch.answerSource(shown) }, 400, 300)
	tt.Frame()
	if got != "先看 <mark><u>deadbeef</u></mark>" {
		t.Fatalf("思考条目改写文本高亮 = %q", got)
	}
}

func TestFindPreservesAutolinkDestinations(t *testing.T) {
	ch := New()
	ans := items.Item{
		Kind: items.Answer,
		ID:   "a1",
		Text: "看 https://example.com/foo 和 <https://example.com/bar>",
	}
	ch.SetItems([]items.Item{ans})
	ch.SetFind("example")
	if _, count := ch.FindCount(); count != 2 {
		t.Fatalf("自动链接查找命中 = %d，want 2", count)
	}
	var got string
	tt := tester.New(t, func() { got = ch.answerSource(ans) }, 400, 300)
	tt.Frame()
	if !strings.Contains(got, "<mark><u>example</u></mark>") || !strings.Contains(got, "<mark>example</mark>") {
		t.Fatalf("自动链接高亮缺失：%q", got)
	}
	doc := parser.Parse(got)
	var dests []string
	for i := 1; i < doc.Len(); i++ {
		for _, in := range doc.Inlines(i) {
			if in.Kind == parser.Link {
				dests = append(dests, in.Dest)
			}
		}
	}
	want := []string{"https://example.com/foo", "https://example.com/bar"}
	if len(dests) != len(want) || dests[0] != want[0] || dests[1] != want[1] {
		t.Fatalf("高亮后重新解析的链接目标 = %v，want %v（marked=%q）", dests, want, got)
	}
}

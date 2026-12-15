package chatview

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func questionTester(t *testing.T, n int) (*Chat, *ui.Tester) {
	ch := New()
	var history []items.Item
	for i := 1; i <= n; i++ {
		history = append(history, items.Item{ID: fmt.Sprintf("q%d", i), Text: fmt.Sprintf("问题 %d", i), Kind: items.User}, items.Item{ID: fmt.Sprintf("a%d", i), Text: strings.Repeat("先看这段，再继续往下读。\n\n", 4), Kind: items.Answer})
	}
	ch.SetItems(history)
	tt := tester.New(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ch.View().Style(s.Grow(1), s.Width(s.Fill))
			ch.QuestionRail()
			ch.QuestionDialog()
		})
	}, 1040, 412)
	tt.Frame()
	tt.Frame()
	return ch, tt
}

func TestQuestionRailJumpsAndYieldsSpace(t *testing.T) {
	ch, tt := questionTester(t, 8)
	last, ok := uitest.Option(tt, locales.ChatTurnJump(8))
	if !ok || !last.Selected || last.Bounds.X <= (1040+ContentWidth)/2 || last.Bounds.H < 20 {
		t.Fatalf("导航没有对齐最后一问或侵入了正文 %+v", last)
	}
	uitest.Click(t, tt, locales.ChatTurnJump(2))
	tt.Frame()
	tt.Frame()
	if i := ch.currentQuestion(ch.questions()); i != 1 || ch.AtEnd() {
		t.Fatalf("未跳回第二问，位置 %d", i)
	}
	second, ok := uitest.Option(tt, locales.ChatTurnJump(2))
	if !ok || !second.Selected {
		t.Fatal("跳转后未更新高亮")
	}
	tt.Resize(800, 412)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ChatTurnJump(2)); ok {
		t.Fatal("窗口变窄，问题导航遮挡正文")
	}
	ch.OpenOutline()
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if i := ch.currentQuestion(ch.questions()); i != 2 || ch.turns.dialog.Peek() != nil {
		t.Fatalf("窄窗口提纲没有跳转到第三问，位置 %d", i)
	}
}

func TestQuestionRailTracksEditsAndReplacement(t *testing.T) {
	ch, tt := questionTester(t, 3)
	tester.Update(tt, func() { ch.Editing = "q2" })
	if _, ok := uitest.Option(tt, locales.ChatTurnJump(3)); ok {
		t.Fatal("编辑第二问时导航仍展示第三问")
	}
	tester.Update(tt, func() { ch.Editing = "" })
	if _, ok := uitest.Option(tt, locales.ChatTurnJump(3)); !ok {
		t.Fatal("取消编辑后导航未恢复")
	}
	if err := ch.Splice(4, 1, []items.Item{{ID: "q3", Kind: items.User, Text: "新的第三问"}}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if last, ok := uitest.Option(tt, locales.ChatTurnJump(3)); !ok || last.Description != "新的第三问" {
		t.Fatalf("导航应只读一次更新后的标题 %+v", last)
	}
	ch.OpenOutline()
	tt.Frame()
	if err := ch.Splice(4, 1, []items.Item{{ID: "q3", Kind: items.User, Text: "再次更新第三问"}}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	uitest.See(t, tt, "再次更新第三问")
	uitest.NotSee(t, tt, "新的第三问")
}

func TestQuestionRailKeepsEveryQuestion(t *testing.T) {
	ch, tt := questionTester(t, 100)
	if _, ok := uitest.Option(tt, locales.ChatTurnJump(100)); !ok {
		t.Fatal("最新问题未显示")
	}
	ch.ScrollToRow(82)
	tt.Frame()
	tt.Frame()
	current, ok := uitest.Option(tt, locales.ChatTurnJump(42))
	if !ok || !current.Selected {
		t.Fatalf("长对话中间的提问被跳过 %+v", current)
	}
	ch.OpenOutline()
	tt.Frame()
	if err := ch.Splice(0, 0, []items.Item{{ID: "past", Kind: items.User, Text: "更早的消息"}}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if id := ch.items[ch.questions()[ch.currentQuestion(ch.questions())]].ID; id != "q42" {
		t.Fatalf("上翻后跳到了别的问题 %q", id)
	}
}

func TestQuestionRailExcludesPeerAndHiddenRows(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{
		{Kind: items.User, ID: "q1", Text: strings.Repeat("问题", 5000)},
		{Kind: items.User, ID: "relay", Peer: "另一个会话", Text: "接力消息"},
		{Kind: items.User, ID: "q2", Files: []string{"notes.txt"}},
		{Kind: items.User, ID: "q3"},
	})
	if len(ch.questionTitle(0)) > 516 || !strings.HasSuffix(ch.questionTitle(0), "…") || ch.questionTitle(2) != "notes.txt" || ch.questionTitle(3) != locales.ChatImageQuestion() {
		t.Fatal("提纲标题没有正确处理长文本或附件")
	}
	ch.Editing = "q2"
	if !slices.Equal(ch.questions(), []int{0, 2}) {
		t.Fatalf("转发消息或编辑中藏起的轮次进入提纲 %v", ch.questions())
	}
}

func TestQuestionTitleUpdatesWithHistory(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{Kind: items.User, ID: "q", Text: "第一段\n  后半段"}})
	if got := ch.questionTitle(0); got != "第一段 后半段" {
		t.Fatal(got)
	}
	if err := ch.Splice(0, 1, []items.Item{{Kind: items.User, ID: "q", Text: "替换后的提问"}}); err != nil {
		t.Fatal(err)
	}
	if got := ch.questionTitle(0); got != "替换后的提问" {
		t.Fatal(got)
	}
	ch.SetItems([]items.Item{{Kind: items.User, ID: "q", Files: []string{"图.png"}}})
	if got := ch.questionTitle(0); got != "图.png" {
		t.Fatal(got)
	}
}

func TestSelectedAnswerUnicodeOffsets(t *testing.T) {
	parts := []ui.SelectedText{
		{Text: "ab中文🙂cd", Start: 2, End: 5},
		{Text: "省略", Start: 1, End: 1},
		{Text: "戊👩‍💻", Start: 1, End: 4},
	}
	if got := selectedAnswer(parts[:1]); got != "中文🙂" {
		t.Fatalf("单段选区偏移有误 %q", got)
	}
	if got := selectedAnswer(parts); got != "中文🙂\n👩‍💻" {
		t.Fatalf("选区字符偏移有误 %q", got)
	}
}

func TestSelectedAnswerEmptyParagraph(t *testing.T) {
	parts := []ui.SelectedText{{Text: ""}, {Text: "起点", End: 2}, {Text: ""}, {Text: "终点", End: 2}, {Text: ""}}
	if got := selectedAnswer(parts); got != "\n起点\n\n终点\n" {
		t.Fatalf("选中段落的空行丢失 %q", got)
	}
}

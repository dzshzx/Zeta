package chatview

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// rows 只含自己提出的问题。在列表换页或插入历史时，跟着 indexRounds 更新。
// 两个列表各自虚拟化，不因消息很多而压缩点击目标或丢掉中间的轮次。
type turnNavigation struct {
	rows   []int
	titles map[string]string // 仅缓存已展示过的文字标题，附件名和缺省提示取当前值。
	active string
	rail   ui.ListState
	dialog *outline
}

type outline struct {
	focus  bool
	cursor string
	index  int
	list   ui.ListState
}

func (ch *Chat) questions() []int {
	n, _ := slices.BinarySearch(ch.turns.rows, ch.shownRows())
	return ch.turns.rows[:n]
}

// HasOutline 报告当前可见的历史里有没有多个问题。
func (ch *Chat) HasOutline() bool { return len(ch.questions()) > 1 }

func (ch *Chat) currentQuestion(rows []int) int {
	if ch.AtEnd() {
		return len(rows) - 1
	}
	first := ch.readingRow()
	i, found := slices.BinarySearch(rows, first)
	if !found {
		i--
	}
	return max(0, i)
}

// 很长的粘贴内容只取开头，避免滚动时反复排版整份日志。
func (ch *Chat) questionTitle(row int) string {
	it := ch.items[row]
	if title, ok := ch.turns.titles[it.ID]; ok {
		return title
	}
	text := strings.TrimSpace(it.Text)
	if text == "" {
		if len(it.Files) > 0 {
			return it.Files[0]
		}
		return locales.ChatImageQuestion()
	}
	if len(text) > 512 {
		end := 512
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end] + "…"
	}
	title := strings.Join(strings.Fields(text), " ")
	if ch.turns.titles == nil {
		ch.turns.titles = make(map[string]string)
	}
	ch.turns.titles[it.ID] = title
	return title
}

// QuestionRail 在正文右边的留白里显示问题位置。以列表的实际尺寸判断，
// 这样拖动侧栏、打开详情、放大界面都不会把导航盖在内容上。
func (ch *Chat) QuestionRail(c *ui.Context) {
	const step = 20
	v := ch.viewport
	rows := ch.questions()
	if len(rows) < 2 || v.W < ContentWidth+2*48 || v.H < 144 {
		return
	}
	t := &ch.turns
	active := ch.currentQuestion(rows)
	if id := ch.items[rows[active]].ID; id != t.active {
		t.active = id
		t.rail.ScrollIntoView(active)
	}
	height := min(float32(len(rows))*step, v.H-96)
	t.rail.Key = func(i int) any { return ch.items[rows[i]].ID }
	ui.List(c.Key("questions"), &t.rail, len(rows), func(i int) {
		row := rows[i]
		title := ch.questionTitle(row)
		b := ui.ButtonBase(c.Key(ch.items[row].ID)).Label(locales.ChatTurnJump(i+1)).Description(title).
			KeepFocus().Role(ui.RoleOption).AccessSelected(active == i).FillWidth().Height(step).AlignItems(ui.Center).
			Justify(ui.End).Padding(0, 6).OnClick(func() { ch.ScrollToRow(row) })
		k := widget.Of(c)
		width, ink := float32(11), k.Tertiary.Alpha(.6)
		if active == i {
			width, ink = 21, k.Text
		}
		if b.Hovered() || b.FocusVisible() {
			width, ink = 25, k.Text
		}
		b.Children(func() { widget.Surface{Shape: widget.ShapeMicro, Fill: ink}.Paint(ui.Box(c)).Size(width, 2) })
		ui.TooltipBase(c, b, func(tip ui.Element) {
			tip.AttachTo(b, ui.AnchorStart, ui.AnchorEnd).MarginEnd(6)
			widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.PopupGlass, Edge: k.PopupEdge}.Paint(tip), k)
			tip.Padding(10, 14).MaxWidth(300).Children(func() {
				ui.Text(c, title).FontSize(widget.SizeBodyS).TextColor(k.Text).MaxLines(3).Ellipsis("…")
			})
		})
	}).Absolute().Right(12).Top((v.H - height) / 2).Width(36).Height(height).Role(ui.RoleListBox).Label(locales.ChatQuestions())
}

// OpenOutline 也供窄窗口从对话菜单打开，默认选中正在读的问题。
func (ch *Chat) OpenOutline() {
	rows := ch.questions()
	if len(rows) == 0 {
		return
	}
	i := ch.currentQuestion(rows)
	d := &outline{focus: true, cursor: ch.items[rows[i]].ID, index: i}
	d.list.ScrollTo(i, ui.Center)
	ch.turns.dialog = d
}

// QuestionDialog 用会话里的真实消息标识追踪选项，补入更早的记录后仍跳到所选问题。
func (ch *Chat) QuestionDialog(c *ui.Context) {
	d := ch.turns.dialog
	if d == nil {
		return
	}
	rows := ch.questions()
	if len(rows) == 0 {
		ch.turns.dialog = nil
		return
	}
	at := d.index
	if at >= len(rows) || ch.items[rows[at]].ID != d.cursor {
		at = slices.IndexFunc(rows, func(row int) bool { return ch.items[row].ID == d.cursor })
		if at >= 0 {
			d.index = at
		}
	}
	if at < 0 {
		at = ch.currentQuestion(rows)
	}
	jump := func(i int) { ch.turns.dialog = nil; ch.ScrollToRow(rows[i]) }
	step := func(delta int) {
		i := (at + delta + len(rows)) % len(rows)
		d.cursor, d.index = ch.items[rows[i]].ID, i
		d.list.ScrollIntoView(i)
	}
	open := true
	widget.WideDialog(c.Key("outline"), &open, 520, func() {
		k := widget.Of(c)
		ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(10, 14, 8, 20).Shrink(0).Children(func() {
			ui.Text(c, locales.ChatQuestions()).FontSize(widget.SizeHeadlineXS).FontWeight(widget.WeightDialogTitle).TextColor(k.Text)
			ui.Spacer(c)
			widget.IconButton(c, widget.IconClose, locales.CommonClose()).OnClick(func() { ch.turns.dialog = nil })
		})
		_, h := c.Size()
		d.list.Key = func(i int) any { return ch.items[rows[i]].ID }
		list := ui.List(c.Key("outline-list"), &d.list, len(rows), func(i int) {
			title := ch.questionTitle(rows[i])
			b := ui.ButtonBase(c).KeepFocus().Role(ui.RoleOption).AccessSelected(i == at).Label(title).
				Height(46).FillWidth().Gap(10).Padding(0, 12).AlignItems(ui.Center).OnClick(func() { jump(i) })
			if i == at {
				widget.Surface{Shape: widget.ShapeRow, Fill: k.Chip}.Paint(b)
			} else {
				widget.Surface{Shape: widget.ShapeRow}.PaintInteractive(c, b)
			}
			b.Children(func() {
				ui.Text(c, strconv.Itoa(i+1)).FontSize(widget.SizeBodyS).TextColor(k.Tertiary).MinWidth(24)
				ui.Text(c, title).FontSize(widget.SizeBodyM).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			})
		}).FillWidth().Height(min(h*.9-58, 450, float32(len(rows)*46+12))).Padding(0, 8, 12, 8).
			Role(ui.RoleListBox).Label(locales.ChatQuestions()).Focusable().FocusRing(false).
			OnShortcut(0, ui.KeyDown, func() { step(1) }).OnShortcut(0, ui.KeyUp, func() { step(-1) }).
			OnShortcut(0, ui.KeyEnter, func() { jump(at) })
		if d.focus {
			d.focus = false
			list.Focus()
		}
	})
	if !open {
		ch.turns.dialog = nil
	}
}

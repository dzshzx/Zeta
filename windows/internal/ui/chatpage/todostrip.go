package chatpage

import (
	"slices"
	"strconv"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// todoStrip 是输入栏上方的任务清单条的界面状态（同手机版 TodoStrip.kt）：一行显示做到第几项、正在做哪一项，
// 点开是整份清单；全部做完、这一轮也结束了就不再显示；× 把这一份收掉，清单再有变化时重新出来。
// 清单是核心归并好的（conv.state 的 todos）。
type todoStrip struct {
	expanded bool
	// dismissed 是收掉的那一份清单。
	dismissed []sessionproto.Todo
}

// list 是现在要显示的清单；不显示时为 nil。
func (s *todoStrip) list(state chat.State) []sessionproto.Todo {
	l := state.Todos
	if len(l) == 0 || todosDone(l) == len(l) && !state.Busy || slices.Equal(l, s.dismissed) {
		return nil
	}
	return l
}

// todoSummary 是清单条一行里的说法：正在做的那一项，没在做的时候是下一项。
func todoSummary(l []sessionproto.Todo) string {
	if cur := todoAt(l, sessionproto.TodoInProgress); cur >= 0 && todosDone(l) < len(l) {
		return l[cur].ActiveFormIn(i18n.Locale())
	}
	if next := todoAt(l, sessionproto.TodoPending); next >= 0 {
		return locales.TodoNext(l[next].ContentIn(i18n.Locale()))
	}
	return locales.TodoAllDone()
}

// todoPositionCount 是当前做到第几项：做完的加上正在做的那一项。
func todoPositionCount(l []sessionproto.Todo) int {
	n := todosDone(l)
	if todoAt(l, sessionproto.TodoInProgress) >= 0 {
		n++
	}
	return min(n, len(l))
}

// todoPosition 是「第几项/共几项」：做完的加上正在做的那一项。
func todoPosition(l []sessionproto.Todo) string {
	return strconv.Itoa(todoPositionCount(l)) + "/" + strconv.Itoa(len(l))
}

// todoRingFraction 是进度环比例，与 todoPosition 的当前项口径一致。
func todoRingFraction(l []sessionproto.Todo) float32 {
	if len(l) == 0 {
		return 0
	}
	return float32(todoPositionCount(l)) / float32(len(l))
}

// todoStrip 是附着托盘内的任务清单段：首行 34 DIP 紧凑单行（使用 ExpandChevron ∨/∧ 区分原地展开），展开清单直接内嵌在托盘内。
func (a *Page) todoStrip(c *ui.Context, p *chatPane, l []sessionproto.Todo) {
	s := &p.todo
	k := widget.Of(c)
	summary := todoSummary(l)
	ui.Column(c).FillWidth().Children(func() {
		ui.Row(c).FillWidth().MinHeight(widget.DockRowHeight).Padding(0, stripEdgeX, 0, 0).Gap(2).AlignItems(ui.Center).Children(func() {
			label := locales.TodoExpand()
			if s.expanded {
				label = locales.TodoCollapse()
			}
			head := ui.ButtonBase(c).Label(label).Grow(1).MinWidth(0).MinHeight(widget.DockRowHeight).
				Padding(0, 8, 0, stripContentX).Gap(8).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).FocusRingOffset(-2).Expanded(s.expanded)
			paintDockRowInteractive(c, head)
			head.Children(func() {
				todoRing(c, l)
				tone := widget.StatusTextColor(k, widget.StatusRunning)
				if todosDone(l) == len(l) {
					tone = widget.StatusTextColor(k, widget.StatusNeutral)
				}
				ui.Text(c, todoPosition(l)).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).FontFeatures("tnum").TextColor(tone)
				ui.Text(c, summary).FontSize(widget.SizeBodyS).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				widget.ExpandChevron(c, s.expanded, 16)
			})
			head.OnClick(func() { s.expanded = !s.expanded })
			widget.Tooltip(c, head, locales.TodoProgress(todosDone(l), len(l)), 4)
			widget.FlatButtonTip(c, widget.IconClose, locales.TodoDismiss(), widget.FlatSM, widget.FlatIconSM, 4).OnClick(func() { s.dismissed = l })
		})
		if !s.expanded {
			return
		}
		ui.Box(c).FillWidth().Height(1).Background(k.Divider)
		ui.Scroll(c.Key("todo/list")).FillWidth().MaxHeight(220).Children(func() {
			ui.Column(c).FillWidth().Padding(4, 0, 6, 0).Children(func() {
				for _, t := range l {
					todoRow(c.Key("todo/"+t.Key), t)
				}
			})
		})
	})
}

// todoRow 是展开后清单里的一项：状态记号和这一项（进行中的用进行中的说法、加粗，做完的划掉、淡色）。
func todoRow(c *ui.Context, t sessionproto.Todo) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().Padding(6, stripContentX, 2, stripContentX).Gap(9).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Size(16, 16).Margin(2, 0, 0, 0).Center().Shrink(0).Children(func() { todoMark(c, t.Status) })
		shown := t.ContentIn(c.Locale())
		if t.Status == sessionproto.TodoInProgress {
			shown = t.ActiveFormIn(c.Locale())
		}
		text := ui.Text(c, shown).FontSize(widget.SizeBodyS).LineHeight(1.4).Grow(1).MinWidth(0)
		switch t.Status {
		case sessionproto.TodoCompleted:
			text.TextColor(k.Tertiary).Strikethrough()
		case sessionproto.TodoInProgress:
			text.TextColor(k.Text).FontWeight(widget.Medium)
		default:
			text.TextColor(k.Secondary)
		}
	})
}

// todoMark 是一项的状态：做完是中性淡底对勾（完成不上色），进行中是主题蓝圆圈里一个实心点，待做是空心圆圈。
func todoMark(c *ui.Context, s string) {
	k := widget.Of(c)
	switch s {
	case sessionproto.TodoCompleted:
		ui.Box(c).Size(15, 15).Radius(7.5).Background(k.Chip).Center().Label(locales.TodoDone()).Children(func() {
			ui.Icon(c, widget.IconOK).Size(11, 11).TextColor(k.Secondary)
		})
	case sessionproto.TodoInProgress:
		running := widget.StatusColor(k, widget.StatusRunning)
		ui.Box(c).Size(15, 15).Radius(7.5).Border(1.5, running).Center().Label(locales.TodoInProgress()).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(running)
		})
	default:
		ui.Box(c).Size(15, 15).Radius(7.5).Border(1.2, k.Tertiary).Label(locales.TodoPending())
	}
}

// todoRing 是当前进度比例的小圆环（16，与 todoPosition 对齐）；全部做完时是完成对勾。
func todoRing(c *ui.Context, l []sessionproto.Todo) {
	if todosDone(l) == len(l) {
		todoMark(c, sessionproto.TodoCompleted)
		return
	}
	widget.RingArc(c, 16, todoRingFraction(l), widget.StatusColor(widget.Of(c), widget.StatusRunning)).Shrink(0)
}

// todosDone 是清单里做完了几项。
func todosDone(l []sessionproto.Todo) int {
	n := 0
	for _, t := range l {
		if t.Status == sessionproto.TodoCompleted {
			n++
		}
	}
	return n
}

// todoAt 是清单里第一项状态是 status 的下标，没有时为 -1。
func todoAt(l []sessionproto.Todo, status string) int {
	return slices.IndexFunc(l, func(t sessionproto.Todo) bool { return t.Status == status })
}

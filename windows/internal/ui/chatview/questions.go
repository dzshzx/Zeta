package chatview

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rows 只含自己提出的问题。在列表换页或插入历史时，跟着 indexRounds 更新。
// 两个列表各自虚拟化，不因消息很多而压缩点击目标或丢掉中间的轮次。
type turnNavigation struct {
	rows   []int
	titles map[string]string // 仅缓存已展示过的文字标题，附件名和缺省提示取当前值。
	dialog *ui.Signal[*outline]
}
type outline struct {
	cursor string
	index  *ui.Signal[int]
}

func (ch *Chat) questions() []int {
	n, _ := slices.BinarySearch(ch.turns.rows, ch.shownRows())
	return ch.turns.rows[:n]
}

// 滚动时复用可见提问数。即使数量不变，替换历史后列表也要重新读取行号。
func (ch *Chat) questionRows() func() []int {
	editing := ui.NewMemo(viewstate.Bind(func() string { return ch.Editing }))
	count := ui.NewMemo(func() int {
		ch.revision.Get()
		editing.Get()
		return len(ch.questions())
	})
	return func() []int {
		ch.revision.Get()
		return ch.turns.rows[:count.Get()]
	}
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

// 消息 ID 和行号不变时虚拟列表会复用原行，标题仍须跟随正文替换。
func (ch *Chat) boundQuestionTitle(row int) func() string {
	id := ch.items[row].ID
	return ui.NewMemo(func() string {
		ch.revision.Get()
		if row >= len(ch.items) || ch.items[row].ID != id {
			return ""
		}
		return ch.questionTitle(row)
	}).Get
}

// QuestionRail 放在列表右边的留白里，不压缩正文。每个问题保留独立的点击范围。
func (ch *Chat) QuestionRail() {
	const (
		step = 20
		// 最窄时右侧留白 48 DIP，外侧留给会话滚动条，导航区内再为自己的滑块让位。
		side = 48
	)
	list := ch.list
	if list == nil {
		return
	}
	size := list.Size()
	rows := ch.questionRows()
	ui.Show(func() bool {
		v := size.Get()
		return len(rows()) >= 2 && v.Width >= ContentWidth+2*side && v.Height >= 144
	}, func() {
		k := widget.Of()
		h := func() float32 { return min(float32(len(rows()))*step, size.Get().Height-96) }
		active := ui.NewMemo(func() int {
			ch.scroll.Y()
			ch.scroll.MaxY()
			size.Get()
			rr := rows()
			if len(rr) == 0 {
				return -1
			}
			return ch.currentQuestion(rr)
		})
		rail := ui.List(rows, func(row int) string { return ch.items[row].ID }, func(row int, place ui.ListRow) {
			title := ch.boundQuestionTitle(row)
			on := func() bool { return active.Get() == place.Index() }
			b := ui.ButtonBase().Label(func() string { return locales.ChatTurnJump(place.Index() + 1) }).KeepFocus().Role(ui.RoleOption).AccessSelected(on).
				Style(s.Width(s.Fill), s.Height(step), s.Align(s.Center), s.Justify(s.End), s.Padding(0, widget.ScrollbarGutter, 0, 4)).OnClick(func() { ch.ScrollToRow(row) })
			hover := ui.NewSignal(false)
			b.OnHover(hover.Set).Children(func() {
				ui.Box().Style(s.Height(2), s.Radius(1), s.Dynamic(func() s.Attr {
					switch {
					case hover.Get() || b.Focused():
						return s.Of(s.Width(s.Fill), s.Background(k.Text))
					case on():
						return s.Of(s.Width(21), s.Background(k.Text))
					}
					return s.Of(s.Width(11), s.Background(k.Tertiary.Alpha(.6)))
				}))
			})
			b.TooltipPlacement(ui.Placement{Side: ui.SideLeft, Align: s.Center, Offset: 6})
			ui.TooltipBase(b, title, func(tip ui.Element) {
				widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.PopupGlass, Edge: k.PopupEdge}.Paint(tip), k).Style(s.Padding(10, 14), s.MaxWidth(300)).Children(func() {
					ui.Text(title).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Text), s.MaxLines(3), s.Ellipsis("…"))
				})
			})
		}).RowHeight(step)
		rail.Style(s.Position(s.Absolute), s.Right(widget.ScrollbarTrack), s.Top(func() s.Length { return s.Px((size.Get().Height - h()) / 2) }), s.Width(side-widget.ScrollbarTrack), s.Height(func() s.Length { return s.Px(h()) })).Role(ui.RoleListBox).Label(locales.ChatQuestions())
		ui.Watch(active.Get, func(i, _ int) {
			if i >= 0 {
				rail.Reveal(i, 0, step)
			}
		})
	})
}

// OpenOutline 供窄窗从对话菜单打开，默认选中正在读的问题。
func (ch *Chat) OpenOutline() {
	rows := ch.questions()
	if len(rows) == 0 {
		return
	}
	i := ch.currentQuestion(rows)
	ch.turns.dialog.Set(&outline{cursor: ch.items[rows[i]].ID, index: ui.NewSignal(i)})
}

// QuestionDialog 补入更早记录后仍按标识跳到原来选中的问题。
func (ch *Chat) QuestionDialog() {
	ui.DynamicOn(ch.turns.dialog.Get, func(d *outline) {
		if d == nil {
			return
		}
		open := true
		closeDialog := func() { ch.turns.dialog.Set(nil) }
		widget.WideDialog(&open, 520, func() {
			k := widget.Of()
			ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Padding(10, 14, 8, 20), s.NoShrink(true)).Children(func() {
				ui.Text(locales.ChatQuestions()).Style(s.FontSize(widget.SizeHeadlineXS), s.FontWeight(s.Weight(widget.WeightDialogTitle)), s.TextColor(k.Text))
				ui.Spacer()
				widget.IconButton(widget.IconClose, locales.CommonClose()).OnClick(closeDialog)
			})
			rows := ch.questionRows()
			jump := func(row int) { closeDialog(); ch.ScrollToRow(row) }
			list := ui.List(rows, func(row int) string { return ch.items[row].ID }, func(row int, r ui.ListRow) {
				title := ch.boundQuestionTitle(row)
				on := func() bool { return r.Index() == d.index.Get() }
				b := ui.ButtonBase().KeepFocus().Label(title).Style(s.Height(46), s.Width(s.Fill), s.Gap(10), s.Padding(0, 12), s.Align(s.Center)).OnClick(func() { jump(row) })
				widget.OptionRow(b, on).Children(func() {
					ui.Text(func() string { return strconv.Itoa(r.Index() + 1) }).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Tertiary), s.MinWidth(24))
					widget.RowLabel(title, widget.SizeBodyM, k.Text)
				})
			}).RowHeight(46)
			list.Style(widget.ScrollBounds(), s.Height(func() s.Length { return s.Px(min(450, float32(len(rows())*46+12))) }), s.Padding(0, 8, 12, 8)).Role(ui.RoleListBox).Label(locales.ChatQuestions()).Focusable().FocusRing(false)
			choose := func(i int, rr []int) {
				d.cursor = ch.items[rr[i]].ID
				d.index.Set(i)
			}
			step := func(delta int) {
				rr := ch.questions()
				if len(rr) == 0 {
					return
				}
				i := (d.index.Peek() + delta + len(rr)) % len(rr)
				choose(i, rr)
				list.Reveal(i, 0, 46)
			}
			list.OnShortcut(0, ui.KeyDown, func() { step(1) }).OnShortcut(0, ui.KeyUp, func() { step(-1) }).OnShortcut(0, ui.KeyEnter, func() {
				if rr, i := ch.questions(), d.index.Peek(); i < len(rr) {
					jump(rr[i])
				}
			})
			ui.Watch(func() int {
				rr := rows()
				if len(rr) == 0 {
					return -1
				}
				if i := d.index.Peek(); i < len(rr) && ch.items[rr[i]].ID == d.cursor {
					return i
				}
				if i := slices.IndexFunc(rr, func(row int) bool { return ch.items[row].ID == d.cursor }); i >= 0 {
					return i
				}
				return ch.currentQuestion(rr)
			}, func(i, _ int) {
				if i < 0 {
					closeDialog()
					return
				}
				choose(i, ch.questions())
				list.ScrollTo(i, s.Center)
			})
			list.Focus()
		}, closeDialog)
	})
}

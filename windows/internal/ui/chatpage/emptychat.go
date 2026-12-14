package chatpage

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func emptyChat(p *chatPane) bool {
	return newChat(p) && len(p.list.Items()) == 0 && p.state.Earlier == 0 && !p.state.Busy
}

const emptyTitleSize = 28

// 空白对话的标题、输入框和常用操作一起居中。窄窗口仍把目录放在顶栏。
func (a *Page) centerComposer(p *chatPane) bool {
	return !p.editorExpanded && !p.find.open && p.src.Conv != nil && !a.hub.Off(p.src.Backend) && p.src.CwdProblem == nil && !p.state.Blocked && len(p.state.Prompts) == 0 && emptyChat(p) && !loadingHistory(p) && p.failed == nil && ui.Current().Size().Get().Height >= 560 && a.chatStreamWidth(p) >= 480
}

func (a *Page) emptyState(p *chatPane) {
	k := widget.Of()
	centered := viewstate.Bind(func() bool { return a.centerComposer(p) })
	title := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip),
		s.When(centered, s.Justify(s.End), s.Padding(0, 0, 26, 0)))
	title.Children(func() {
		ui.DynamicOn(viewstate.Bind(func() string {
			if centered() {
				return a.chatCwd(p)
			}
			return ""
		}), func(cwd string) {
			if cwd != "" && cwd != "/" {
				a.projectTitle(p, cwd, hostlink.Session{Cwd: cwd}.Place())
				return
			}
			ui.Text(locales.EmptyChatTitle()).Style(s.FontSize(emptyTitleSize), s.FontWeight(s.Weight(widget.WeightPageTitle)), s.TextColor(k.Text), s.TextAlign(s.Center))
		})
	})
}

func (a *Page) projectTitle(p *chatPane, cwd, name string) {
	k := widget.Of()
	lead, end := locales.ChatProjectLead(), locales.ChatProjectEnd()
	weight := s.FontWeight(s.Weight(widget.WeightPageTitle))
	w := ui.Current().ShapeText(lead+end, s.Of(s.FontSize(emptyTitleSize), weight), 0).Width
	font := s.FontSize(viewstate.Bind(func() float32 {
		room := min(a.chatStreamWidth(p)*.94, chatWidth) - 156
		if w > room && w > 0 {
			return max(21, emptyTitleSize*room/w)
		}
		return emptyTitleSize
	}))
	ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.MaxWidth(func() s.Length { return s.Px(min(a.chatStreamWidth(p)*.94, chatWidth)) }), s.Gap(4)).Label(locales.EmptyChatTitle()).Children(func() {
		word := func(v string) {
			ui.Text(v).Style(font, weight, s.TextColor(k.Text), s.NoShrink(true), s.SingleLine(true))
		}
		word(lead)
		b := ui.ButtonBase().Label(name).Description(locales.ChatChangeCwd()).Tooltip(cwd).Style(s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(5), s.Padding(2, 4))
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b).Children(func() {
			ui.Text(name).Style(font, weight, s.TextColor(k.Secondary), s.MinWidth(0), s.Shrink(1), s.MaxLines(1), s.Ellipsis("…")).TruncateMiddle()
			ui.Icon(widget.IconChevronDown).Style(s.Width(17), s.Height(17), s.TextColor(k.Secondary), s.NoShrink(true))
		})
		b.OnClick(viewstate.Action(func() { a.openCwdPicker(p, cwd) }))
		word(end)
	})
}

func (a *Page) startActions(p *chatPane) {
	k := widget.Of()
	ui.Row().Style(s.Width(s.Fill), s.MaxWidth(chatWidth), s.AlignSelf(s.Center), s.Padding(0, 18), s.Gap(12)).Children(func() {
		a.workingDirectory(p, true)
		ui.Spacer()
		label := locales.ComposerSavedPrompts()
		b := ui.ButtonBase().Label(label).Style(s.Height(widget.ControlMD), s.Padding(0, 10), s.Gap(7), s.Align(s.Center), s.NoShrink(true))
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b).Children(func() {
			ui.Icon(widget.IconFavorites).Style(s.Width(16), s.Height(16), s.TextColor(k.Secondary))
			ui.Text(label).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary), s.SingleLine(true))
		})
		b.OnClick(viewstate.Action(a.prompts.open))
	})
}

// 右键始终复制完整路径。新对话还没发消息时可单击换目录。
func (a *Page) workingDirectory(p *chatPane, below bool) {
	k := widget.Of()
	sub := viewstate.Bind(func() string {
		return a.hub.Name(p.src.Backend) + " · " + a.harness(p).Names.Title + " · " + a.chatCwd(p)
	})
	copyPath := func() { chatview.CopyFilePath(a.chatCwd(p)) }
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyC, func() {
		if a.chatCwd(p) != "" {
			copyPath()
		}
	})
	menu := func(m *ui.Menu) {
		if a.chatCwd(p) != "" {
			m.Item(locales.ChatCopyFilePath()).Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(copyPath)
		}
	}
	ui.Show(viewstate.Bind(func() bool { return newChat(p) }), func() {
		b := ui.ButtonBase().Label(locales.ChatChangeCwd()).Tooltip(viewstate.Bind(func() string { return locales.ChatChangeCwd() + "\n" + a.chatCwd(p) })).ContextMenu(menu)
		b.Style(s.Align(s.Center), s.MaxWidth(s.Percent(100)), s.MinWidth(0), s.Gap(6))
		size := float32(widget.SizeBodyXS)
		if below {
			b.Style(s.Height(widget.ControlMD), s.Padding(0, 10), s.Shrink(1))
			size = widget.SizeBodyS
		} else {
			b.Style(s.Padding(0, 3), s.Margin(0, 0, 0, -3), s.AlignSelf(s.Start))
		}
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b).Children(func() {
			if below {
				ui.Icon(widget.IconFolder).Style(s.Width(16), s.Height(16), s.TextColor(k.Secondary), s.NoShrink(true))
			}
			ui.Text(sub).Style(s.FontSize(size), s.TextColor(k.Secondary), s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0)).TruncateMiddle()
			ui.Icon(widget.IconChevronDown).Style(s.Width(14), s.Height(14), s.TextColor(k.Secondary), s.NoShrink(true))
		})
		b.OnClick(viewstate.Action(func() { a.openCwdPicker(p, a.chatCwd(p)) }))
	}, func() {
		ui.Text(sub).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.MaxLines(1), s.Ellipsis("…"), s.MaxWidth(s.Percent(100))).TruncateMiddle().Tooltip(sub).ContextMenu(menu)
	})
}

// newChatHost 是新对话开在哪台设备的切换按钮（用于这台已断开、打不开时的说明下面）：只在侧栏列着全部设备、
// 有不止一台、窗格里是还没发消息的新对话时有。选另一台就在那台的默认工作目录重开新对话，侧栏照旧列全部（hub.NewChatOn）。
func (a *Page) newChatHost(p *chatPane) {
	a.newChatHostMenu(p, false)
}

func (a *Page) newChatHostButton(p *chatPane) {
	a.newChatHostMenu(p, true)
}

func (a *Page) newChatHostMenu(p *chatPane, toolbar bool) {
	h := a.hub
	ui.Show(viewstate.Bind(func() bool { return h.AllHosts() && h.HostCount() >= 2 && newChat(p) }), func() {
		chatBranch(func() uint64 { return h.StateRevs().Devices }, func() {
			at := p.src.Backend
			mb := widget.MenuButton(func(t ui.Element) {
				if toolbar {
					widget.BarIcon(t, widget.IconServer, locales.EmptyChatHostLabel(h.Name(at)))
					return
				}
				widget.Pill(t, widget.IconServer, h.Name(at))
				t.Tooltip(locales.EmptyChatHostTip()).Label(locales.EmptyChatHostLabel(h.Name(at)))
			}, func(m *widget.Menu) {
				for _, x := range h.Hosts() {
					name := x.Name()
					if off := OffLabel(x); off != "" {
						name += " · " + off
					}
					m.Choice(name, x.ID == at).OnClick(viewstate.Action(func() {
						if x.ID != at {
							h.NewChatOn(x.ID)
						}
					}))
				}
			}).Key("newhost")
			if !toolbar {
				mb.Style(s.Margin(12, 0, 0, 0))
			}
		})
	})
}

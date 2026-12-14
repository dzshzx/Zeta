package chatpage

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func emptyChat(p *chatPane) bool {
	return newChat(p) && len(p.list.Items()) == 0 && p.state.Earlier == 0 && !p.state.Busy
}

const emptyTitleSize = 28

// 空白对话的标题、输入框和常用操作一起居中。窄窗和错误状态仍把目录放在顶栏，给输入和提示留足空间。
func (a *Page) centerComposer(c *ui.Context, p *chatPane) bool {
	if !emptyChat(p) || p.src.Conv == nil || p.src.CwdProblem != nil || a.hub.Off(p.src.Backend) || loadingHistory(p) {
		return false
	}
	if len(p.state.Prompts) > 0 || p.state.Blocked || p.failed != nil {
		return false
	}
	_, height := c.Size()
	return height >= 560 && a.chatStreamWidth(c, p) >= 480
}

func (a *Page) emptyState(c *ui.Context, p *chatPane, centered bool) {
	title := ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Clip()
	if centered {
		title.Justify(ui.End).Padding(0, 0, 26, 0)
	}
	title.Children(func() {
		cwd := a.chatCwd(p)
		if centered && cwd != "" && cwd != "/" {
			name := hostlink.Session{Cwd: cwd}.Place()
			a.projectTitle(c, p, cwd, name)
			return
		}
		ui.Text(c, locales.EmptyChatTitle()).FontSize(emptyTitleSize).FontWeight(widget.WeightPageTitle).TextColor(widget.Of(c).Text).TextAlign(ui.Center)
	})
}

// 项目名直接打开目录选择器。目录名太长时保留两端，完整路径也在下方与悬停提示中。
func (a *Page) projectTitle(c *ui.Context, p *chatPane, cwd, name string) {
	k := widget.Of(c)
	lead, end := locales.ChatProjectLead(), locales.ChatProjectEnd()
	// 为长语言的提示和目录名同时留位置。先适当缩小标题，再截短目录。
	size := float32(emptyTitleSize)
	w, _ := c.MeasureText(0, ui.Span{Text: lead + end, Size: size, Weight: widget.WeightPageTitle})
	if room := min(a.chatStreamWidth(c, p)*.94, chatWidth) - 156; w > room {
		size = max(21, size*room/w)
	}
	ui.Row(c).AlignItems(ui.Center).Justify(ui.Center).MaxWidthPercent(94).MaxWidth(chatWidth).Gap(4).Label(locales.EmptyChatTitle()).Children(func() {
		word := func(s string) {
			ui.Text(c, s).FontSize(size).FontWeight(widget.WeightPageTitle).TextColor(k.Text).Shrink(0).SingleLine()
		}
		word(lead)
		b := ui.ButtonBase(c).Label(name).Description(locales.ChatChangeCwd()).Tooltip(cwd).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(5).Padding(2, 4)
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(c, b).Children(func() {
			ui.Text(c, name).FontSize(size).FontWeight(widget.WeightPageTitle).TextColor(k.Secondary).MinWidth(0).Shrink(1).SingleLine().TruncateMiddle()
			ui.Icon(c, widget.IconChevronDown).Size(17, 17).TextColor(k.Secondary).Shrink(0)
		})
		b.OnClick(func() { a.openCwdPicker(p, cwd) })
		word(end)
	})
}

func (a *Page) startActions(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().MaxWidth(chatWidth).AlignSelf(ui.Center).Padding(0, 18).Gap(12).Children(func() {
		a.workingDirectory(c, p, true)
		ui.Spacer(c)
		label := locales.ComposerSavedPrompts()
		b := ui.ButtonBase(c).Label(label).Height(widget.ControlMD).Padding(0, 10).Gap(7).AlignItems(ui.Center).Shrink(0)
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(c, b).Children(func() {
			ui.Icon(c, widget.IconFavorites).Size(16, 16).TextColor(k.Secondary)
			ui.Text(c, label).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine()
		})
		b.OnClick(a.prompts.open)
	})
}

// 右键始终能复制完整路径。新对话还没发消息时，单击能在另一个目录重开。
func (a *Page) workingDirectory(c *ui.Context, p *chatPane, below bool) {
	k := widget.Of(c)
	cwd := a.chatCwd(p)
	sub := a.hub.Name(p.src.Backend) + " · " + a.harness(p).Names.Title + " · " + cwd
	copyPath := func() { chatview.CopyFilePath(c, cwd) }
	if cwd != "" {
		c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyC, copyPath)
	}
	menu := func(m *ui.Menu) {
		if cwd != "" && m.Item(locales.ChatCopyFilePath()).Shortcut(ui.Cmd|ui.Shift, ui.KeyC).Chosen() {
			copyPath()
		}
	}
	if !newChat(p) {
		ui.Text(c, sub).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().TruncateMiddle().MaxWidthPercent(100).Tooltip(sub).ContextMenu(menu)
		return
	}
	b := ui.ButtonBase(c).Label(locales.ChatChangeCwd()).Tooltip(locales.ChatChangeCwd() + "\n" + cwd).ContextMenu(menu).
		AlignItems(ui.Center).MaxWidthPercent(100).MinWidth(0).Gap(6)
	size := float32(widget.SizeBodyXS)
	if below {
		b.Height(widget.ControlMD).Padding(0, 10).Shrink(1)
		size = widget.SizeBodyS
	} else {
		b.Padding(0, 3).Margin(0, 0, 0, -3).AlignSelf(ui.Start)
	}
	widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(c, b).Children(func() {
		if below {
			ui.Icon(c, widget.IconFolder).Size(16, 16).TextColor(k.Secondary).Shrink(0)
		}
		ui.Text(c, sub).FontSize(size).TextColor(k.Secondary).SingleLine().TruncateMiddle().MinWidth(0).Shrink(1)
		ui.Icon(c, widget.IconChevronDown).Size(14, 14).TextColor(k.Secondary).Shrink(0)
	})
	b.OnClick(func() { a.openCwdPicker(p, cwd) })
}

// newChatHost 是新对话开在哪台设备的切换按钮（用于这台已断开、打不开时的说明下面）：只在侧栏列着全部设备、
// 有不止一台、窗格里是还没发消息的新对话时有。选另一台就在那台的默认工作目录重开新对话，侧栏照旧列全部（hub.NewChatOn）。
func (a *Page) newChatHost(c *ui.Context, p *chatPane) {
	a.newChatHostMenu(c, p, false)
}

func (a *Page) newChatHostButton(c *ui.Context, p *chatPane) {
	a.newChatHostMenu(c, p, true)
}

func (a *Page) newChatHostMenu(c *ui.Context, p *chatPane, toolbar bool) {
	h := a.hub
	if !h.AllHosts() || h.HostCount() < 2 || !newChat(p) {
		return
	}
	at := p.src.Backend
	mb := widget.MenuButton(c.Key("newhost"), func(t ui.Element) {
		if toolbar {
			widget.BarIcon(c, t, widget.IconServer, locales.EmptyChatHostLabel(h.Name(at)))
			return
		}
		widget.Pill(c, t, widget.IconServer, h.Name(at))
		t.Tooltip(locales.EmptyChatHostTip()).Label(locales.EmptyChatHostLabel(h.Name(at)))
	}, func(m *widget.Menu) {
		for _, x := range h.Hosts() {
			name := x.Name()
			if off := OffLabel(x); off != "" {
				name += " · " + off
			}
			if m.Choice(name, x.ID == at) && x.ID != at {
				h.NewChatOn(x.ID)
			}
		}
	})
	if !toolbar {
		mb.Margin(12, 0, 0, 0)
	}
}

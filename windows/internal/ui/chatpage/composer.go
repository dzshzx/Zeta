package chatpage

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// composer 是输入栏（照 ChatGPT、Codex 客户端）：一圈细边的大圆角面板，上面一排待发的附件，再是多行输入框（Enter 发送，
// Shift+Enter 换行；回答中发的进排队条；粘贴图片、文件收成附件），下面一排按钮（composerToolbar）。
func (a *Page) composer(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	ready := p.src.Conv != nil && p.src.CwdProblem == nil
	hint := composerHint(a.harness(p).Names.Short, p.state.Busy)
	// 固定的 Key：上面的附着托盘随对话忙闲来去，输入栏不跟着换身份，不然正在组字的输入法会被打断
	widget.DockShadow(widget.DockSurface(k).Paint(ui.Column(c.Key("composer"))).FillWidth().Clip().Padding(8, 10).Gap(2), k).Children(func() {
		a.slashList(c, p)
		a.composerAttachments(c, p)
		_, winH := c.Size()
		_, natural := c.MeasureText(0, ui.Span{Text: "M", Size: composerFontSize})
		in := ui.TextAreaBase(c.Key("draft"), &p.draft).Placeholder(hint).PlaceholderColor(k.Tertiary).Label(locales.ComposerMessage()).FillWidth().
			Lines(composerMinLines, composerMaxLines(winH, natural)).Padding(5, 6).FontSize(composerFontSize).LineHeight(composerLeading).Disabled(!ready).
			TextRanges(p.marks.Of(k, p.draft, nil)...).
			OnPaste(func(string) bool { return a.paste(c, p) }).
			OnTextKey(func(tk ui.TextKey) bool {
				if a.slashKey(p, tk) {
					return true
				}
				if tk.Key != ui.KeyEnter || tk.Mods != 0 {
					return false // Shift+Enter 换行
				}
				a.sendWith(tk.Text(), func() { tk.SetText("") })
				return true
			})
		insertPending(in, p)
		slashInsert(c, in, p)
		a.composerToolbar(c, p, ready)
	})
}

// composerToolbar 是输入栏底下那排按钮（照手机版 ChatBottomBar 的次序与图标）：左边一排只画图标的圆钮，依次是添加附件、权限模式、
// 新对话的设备与命令行工具（桌面版才有）、模型、思考强度、上下文用量和主机负载，当前值写在悬停提示与读屏名字里；右边是停止和发送。
func (a *Page) composerToolbar(c *ui.Context, p *chatPane, ready bool) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			if ready {
				a.attachMenu(c)
			}
			if p.src.Conv == nil {
				return
			}
			a.modeMenu(c, p)
			a.newChatHostButton(c, p)
			if p.canSwitchHarness() {
				a.harnessMenu(c, p)
			}
			spec := a.modelMenu(c, p)
			a.effortMenu(c, p, spec)
			a.usageButton(c, p, spec)
			a.hostLoadChip(c, p)
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			if p.state.Busy {
				widget.StopButton(c, locales.CommonStop()).OnClick(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Interrupt(ctx) })
				})
			}
			widget.SendButton(c, locales.ComposerSend(), ready && sendable(p, p.draft)).OnClick(func() {
				a.sendWith(p.draft, func() { p.draft = "" })
			})
		})
	})
}

// insertPending 把选的常用指令放进输入框：空着就整个换上，有字就插在光标处（替换选中的字）。
func insertPending(in ui.Element, p *chatPane) {
	if p.insert == "" {
		return
	}
	if strings.TrimSpace(p.draft) == "" {
		p.draft = p.insert
	} else {
		start, end := in.TextSelection()
		in.ReplaceText(start, end, p.insert)
	}
	p.insert = ""
}

// sendable：复用 hub/composer.CanSend。
func sendable(p *chatPane, text string) bool {
	at := &p.att
	return comp.CanSend(true, at.Uploading(), text, len(at.Images), len(at.Entries()))
}

// attachMenu 是左下角的「+」（同 Composer.kt 的 attachMenu，图标是 ZetaIcons.Plus）：图片、文件、文件夹、输入路径一组，常用指令单独一组。
func (a *Page) attachMenu(c *ui.Context) {
	widget.MenuButton(c.Key("attach"), func(t ui.Element) { widget.BarIcon(c, t, widget.IconPlus, locales.ComposerAddAttachment()) }, func(m *widget.Menu) {
		if m.Add(widget.Entry{Icon: widget.IconImage, Label: locales.ComposerAttachImages()}) {
			a.pickAttachments(true, false)
		}
		if m.Add(widget.Entry{Icon: widget.IconPaperclip, Label: locales.ComposerAttachFiles()}) {
			a.pickAttachments(false, false)
		}
		if m.Add(widget.Entry{Icon: widget.IconFolder, Label: locales.ComposerAttachFolder()}) {
			a.pickAttachments(false, true)
		}
		if m.Add(widget.Entry{Icon: widget.IconEdit, Label: locales.ComposerAttachPath()}) {
			a.openPathDialog()
		}
		m.Separator()
		if m.Add(widget.Entry{Icon: widget.IconFavorites, Label: locales.ComposerSavedPrompts()}) {
			a.prompts.open()
		}
	})
}

// sendWith 处理裸设置命令，或发出输入框里的 text 和待发的附件：没东西可发、对话没打开或起不了进程时不发，返回 false（输入框不清）。
// 校验通过、发起异步发送之前先调用 clear 清空输入框，避免发送同步失败回填后又被外层清空；
// 发出去的附件从输入栏拿掉，没发出去时原因显示在输入栏上方，字和附件放回输入栏。
func (a *Page) sendWith(text string, clear func()) bool {
	p := a.pane
	if p == nil || p.src.Conv == nil || p.src.CwdProblem != nil || !sendable(p, text) {
		return false
	}
	if p.acts.editing != nil {
		return a.submitEdit(p, text, clear)
	}
	if cmd := settingsCommand(p, text); cmd != "" {
		ok := a.shell.OpenDeviceSettings(p.src.Backend, p.tool(), cmd == chat.PermissionsCommand, a.chatCwd(p))
		if ok && clear != nil {
			clear()
		}
		return ok
	}
	if handled, cf := a.hub.TryExitChat(p.src.ConvID, text, len(p.att.Images)+len(p.att.Files), i18n.Locale(), func(err error) {
		if err != nil {
			p.fail(err)
		}
	}); handled {
		if clear != nil {
			clear()
		}
		if cf != nil {
			p.prepareModal()
			p.dialog.openEndChat(cf)
		}
		return true
	}
	m := coreapi.Message{Text: text, Images: p.att.Pictures(), Files: p.att.Entries()}
	if clear != nil {
		clear()
	}
	p.att.Clear()
	p.list.ScrollToEnd()
	p.failed = nil
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return a.hub.SendUser(ctx, conv, coreapi.Outgoing{Text: m.Text, Images: m.Images, Files: m.Files})
	}, func(err error) {
		p.failed = clientlocales.Wrap(err, locales.CommonSendFailed)
		p.putBack(m)
	})
	return true
}

// modeMenu 是权限模式（同 Composer.kt 的 PermissionModeChip）：用户在这个对话里选的，没选过时是进程此刻用的。按钮上只画盾牌，
// 模式名写在悬停提示和读屏名字里（「权限模式：逐项确认」）。模式清单、风险等级与模式名均从工具描述读取；
// 工具描述里有「本对话全部放行」（caps.allow_all）的分两组，「模式」下面隔一条线是「工具放行」的「本对话全部放行」。
func (a *Page) modeMenu(c *ui.Context, p *chatPane) {
	info := a.harness(p)
	current := comp.EffectiveMode(p.state.Mode)
	label := comp.ModeLabelForInfo(info, current)
	allowAll := p.state.AllowAll
	icon := modeIcon(info.PermissionModeRisk(current), allowAll)
	allowAllGroup := info.Caps.AllowAll
	widget.MenuButton(c.Key("mode"), func(t ui.Element) { widget.BarIcon(c, t, icon, locales.ComposerPermissionMode(label)) }, func(m *widget.Menu) {
		if allowAllGroup {
			m.Heading(locales.ComposerModeGroup())
		}
		for _, mode := range chat.PermissionModesForInfo(info) {
			if m.Choice(mode.Label(), mode.Value == current) {
				value := mode.Value
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetMode(ctx, &value) })
			}
		}
		if allowAllGroup {
			m.Separator()
			m.Heading(locales.ComposerToolGroup())
			if m.Check(allowAllEntry(allowAll)) {
				on := allowAll == nil || !allowAll.On
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetAllowAll(ctx, on) })
			}
		}
	})
}

// allowAllEntry 是「本对话全部放行」那一项：开着打勾；设置里已是全部放行时打勾、灰着，副文字说明为什么关不掉。
// 状态还没到（nil）时按关着画。
func allowAllEntry(s *chat.AllowAll) widget.CheckEntry {
	e := widget.CheckEntry{Label: locales.ComposerAllowAll(), Hint: locales.ComposerAllowAllHint()}
	if s == nil {
		return e
	}
	e.On = s.On
	if s.Locked {
		e.Disabled, e.Hint = true, locales.ComposerAllowAllLocked()
	}
	return e
}

// modeIcon 是权限模式按钮上的盾牌（同 Composer.kt 的 permissionIcon，按工具描述里的风险等级，盾里是模式的头一个字母）：
// safe/未指定是 M，plan 是 P，edits 是 E，auto 是 A，danger 是感叹号；开着本对话全部放行时一律是感叹号。
// 和底栏别的图标一样单色，不按风险上色（同手机版去色后的底栏）。
func modeIcon(risk string, allowAll *chat.AllowAll) *ui.SVG {
	if allowAll != nil && allowAll.On {
		return widget.IconShieldBypass
	}
	switch risk {
	case sessionproto.RiskAuto:
		return widget.IconShieldAuto
	case sessionproto.RiskPlan:
		return widget.IconShieldPlan
	case sessionproto.RiskEdits:
		return widget.IconShieldEdits
	case sessionproto.RiskDanger:
		return widget.IconShieldBypass
	}
	return widget.IconShieldDefault
}

func composerHint(name string, busy bool) string {
	if busy {
		return locales.ComposerHintBusy(name)
	}
	return locales.ComposerHint(name)
}

// harnessMenu 在尚未开始的新对话输入栏中切换工具，列的是这台设备的工具描述里本版认得的几种。桌面版才有（手机版在模型菜单里换工具），
// 按钮上画当前工具的标识（同手机版会话列表、设置里的 ZetaIcons.harness），工具名写在悬停提示和读屏名字里。
func (a *Page) harnessMenu(c *ui.Context, p *chatPane) {
	cur := p.tool()
	widget.MenuButton(c.Key("harness"), func(t ui.Element) {
		widget.BarIcon(c, t, HarnessIcon(cur), locales.ComposerHarness(a.harness(p).Names.Title))
	}, func(m *widget.Menu) {
		for _, h := range a.hub.Harnesses(p.src.Backend) {
			if m.Choice(h.Names.Title, h.Name == cur) && h.Name != cur {
				a.setChatHarness(p, h.Name)
			}
		}
	})
}

func (a *Page) setChatHarness(p *chatPane, h string) {
	h = sessionproto.NormalizeHarness(h)
	p.harness = nil
	p.src.Session.Harness = h
	a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetHarness(ctx, h) })
}

// 输入框的行数：空着时就有 composerMinLines 行高（桌面上地方够，一行高的框看着像单行输入、长消息也不好写），
// 随内容长高，到 composerMaxLines 后在框里滚动。
const (
	composerMinLines = 3
	composerFontSize = widget.SizeBodyXL
	composerLeading  = 1.2
)

// composerMaxLines 是窗口高 winH（DIP）时输入框最多长到几行：窗口高度的三分之一放得下的行数，留三分之二给对话；
// 不少于手机版的 6 行（小窗口里也照手机的上限）。mygo 的 Lines 按空文本一行的高度算框高：字号乘 composerLeading，
// 但不低于正文字体本身的行高，所以两者取大的。natural 要量正文字体（Windows 上是 Segoe UI），所以量拉丁字母：
// 中文字会落到后备字体（微软雅黑等）上，比正文字体高，拿它算会比三分之一少出一两行。
func composerMaxLines(winH, natural float32) int {
	return max(6, int(winH/3/max(natural, composerFontSize*composerLeading)))
}

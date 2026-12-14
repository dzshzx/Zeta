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
	"github.com/egoist/mygo/ui/richtext"
)

// composer 是输入栏（照 ChatGPT、Codex 客户端）：一圈细边的大圆角面板，上面一排待发的附件，再是多行输入框（Enter 发送，
// Shift+Enter 换行；回答中发的进排队条；粘贴图片、文件收成附件），下面一排按钮（composerToolbar）。
func (a *Page) composer(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	ready := p.src.Conv != nil && p.src.CwdProblem == nil
	hint := composerHint(a.harness(p).Names.Short, p.state.Busy)
	// 按对话固定输入栏的身份，托盘显隐和窗口缩放都不能打断输入法组字。
	panel := widget.DockShadow(widget.DockSurface(k).Paint(ui.Column(c.Key(p.convID))).FillWidth().Clip().Padding(10, composerPadding).Gap(4), k)
	if p.editorExpanded {
		panel.Grow(1).MinHeight(0)
	}
	panel.Children(func() {
		before := p.input.visible
		p.syncDraft()
		a.slashList(c, p)
		a.composerAttachments(c, p)
		row := ui.Row(c.Key("editor")).FillWidth().AlignItems(ui.Start)
		if p.editorExpanded {
			row.Grow(1).MinHeight(0)
		}
		row.Children(func() {
			in := a.draftField(c, p, hint, before, ready)
			if ready {
				in.KeyShortcuts(ui.Alt, ui.KeyL)
				c.OnWindowShortcut(ui.Alt, ui.KeyL, func() {
					if p.find.open {
						p.closeFind()
					}
					in.Focus()
				})
				c.OnWindowShortcut(ui.Cmd, ui.KeyU, func() { a.pickAttachments(false, false) })
			}
			if p.focusDraft && ready && !p.src.Opening {
				p.focusDraft = false
				if emptyChat(p) && !p.find.open {
					in.Focus()
				}
			}
			if p.insert != "" {
				if strings.TrimSpace(p.draft) == "" {
					p.input.doc.SetText(richtext.NewText(p.insert))
				} else {
					p.input.doc.InsertText(p.insert)
				}
				p.insert = ""
				p.syncDraft()
				in.Focus()
			}
			if p.caret.resume {
				in.Focus()
				p.caret.resume = false
			}
			p.caret.focused = in.Focused()
			_, natural := c.MeasureText(0, ui.Span{Text: "M", Size: composerFontSize})
			// 手动换过行或自然折到了五行再提供展开。展开后即使删空也不改变回车的作用。
			line := max(natural, composerFontSize*composerLeading)
			wrapped := p.draft != "" && in.LayoutBounds().H >= 5*line-1
			if ready && (p.editorExpanded || strings.Contains(p.draft, "\n") || wrapped) {
				label, icon := locales.ComposerExpand(), widget.IconExpand
				if p.editorExpanded {
					label, icon = locales.ComposerCollapse(), widget.IconCollapse
				}
				widget.FlatButtonTip(c, icon, label, widget.FlatMD, widget.BarIconSize, 6).KeepFocus().Expanded(p.editorExpanded).OnClick(func() {
					if p.find.open {
						p.closeFind()
					}
					p.editorExpanded = !p.editorExpanded
					in.Focus()
				})
			}
		})

		a.composerToolbar(c, p, ready)
	})
}

// 按聊天区实际可用宽度分配文字空间。先收起权限名称，再收起模型名称，给附件、用量和发送留位。
const (
	modelLabelWidth = 540
	modeLabelWidth  = 680
)

func (a *Page) composerToolbar(c *ui.Context, p *chatPane, ready bool) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			if ready {
				a.attachMenu(c)
			}
			if p.src.Conv == nil {
				return
			}
			width := a.chatStreamWidth(c, p)
			a.modeMenu(c, p, width >= modeLabelWidth)
			a.newChatHostButton(c, p)
			if p.canSwitchHarness() {
				a.harnessMenu(c, p)
			}
			if width >= modelLabelWidth {
				ui.Spacer(c)
			}
			spec := a.modelMenu(c, p, width >= modelLabelWidth)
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
				a.sendDraft(p)
			})
		})
	})
}

func sendable(p *chatPane, text string) bool {
	at := &p.att
	return comp.CanSend(true, at.Uploading(), text, len(at.Images), len(at.Entries()))
}

func (a *Page) attachMenu(c *ui.Context) {
	widget.MenuButton(c.Key("attach"), func(t ui.Element) { widget.BarIcon(c, t, widget.IconPlus, locales.ComposerAddAttachment()) }, func(m *widget.Menu) {
		if m.Add(widget.Entry{Icon: widget.IconImage, Label: locales.ComposerAttachImages()}) {
			a.pickAttachments(true, false)
		}
		if m.Add(widget.Entry{Icon: widget.IconPaperclip, Label: locales.ComposerAttachFiles(), Shortcut: "Ctrl+U"}) {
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
func (a *Page) sendWith(text string, clear func()) (sent bool) {
	p := a.pane
	if p == nil || p.src.Conv == nil || p.src.CwdProblem != nil || !sendable(p, text) {
		return false
	}
	defer func() {
		if sent {
			p.editorExpanded = false
		}
	}()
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

// modeMenu 是权限模式（同 Composer.kt 的 PermissionModeChip）：用户在这个对话里选的，没选过时是进程此刻用的。窄窗只画盾牌，
// 悬停提示和读屏名字始终带模式名。模式清单、风险等级与模式名均从工具描述读取；
// 工具描述里有「本对话全部放行」（caps.allow_all）的分两组，「模式」下面隔一条线是「工具放行」的「本对话全部放行」。
func (a *Page) modeMenu(c *ui.Context, p *chatPane, showName bool) {
	info := a.harness(p)
	current := comp.EffectiveMode(p.state.Mode)
	label := comp.ModeLabelForInfo(info, current)
	allowAll := p.state.AllowAll
	icon := modeIcon(info.PermissionModeRisk(current), allowAll)
	allowAllGroup := info.Caps.AllowAll
	description := locales.ComposerPermissionMode(label)
	// 全部放行会覆盖当前模式，工具栏和读屏都要说清实际生效的权限。
	if allowAll != nil && allowAll.On {
		label = locales.ComposerAllowAll()
		if allowAll.Locked {
			label = locales.ComposerAllowAllLocked()
		}
		description += " · " + label
	}
	if !showName {
		label = ""
	}
	widget.MenuButton(c.Key("mode"), func(t ui.Element) {
		widget.BarChoice(c, t, description, label, func(ink ui.Color) {
			ui.Icon(c, icon).Size(widget.BarIconSize, widget.BarIconSize).TextColor(ink)
		})
	}, func(m *widget.Menu) {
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
	return locales.ComposerDescribe(name)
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

// 常规窗口输入框起始为两行，随内容长高，到上限后在框内滚动。
const (
	composerPadding  = 12
	draftPadding     = 6
	composerMinLines = 2
	composerFontSize = widget.SizeBodyXL
	composerLeading  = 1.35
)

// 常规窗口按高度的三分之一算行数，上限至少为六行。大幅放大后，先给顶栏、
// 输入框的内外边距和工具栏、最后一行回答及其操作留足位置，其余文字在输入框内滚动。
func composerMaxLines(winH, natural float32) int {
	line := max(natural, composerFontSize*composerLeading)
	const reserved = headerHeight + 160
	return min(max(6, int(winH/3/line)), max(1, int((winH-reserved)/line)))
}

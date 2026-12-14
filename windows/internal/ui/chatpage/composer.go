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
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// composer 是输入栏（照 ChatGPT、Codex 客户端）：一圈细边的大圆角面板，上面一排待发的附件，再是多行输入框（Enter 发送，
// Shift+Enter 换行；回答中发的进排队条；粘贴图片、文件收成附件），下面一排按钮（composerToolbar）。
func (a *Page) composer(p *chatPane) {
	c := ui.Current()
	k := widget.Of()
	ready := func() bool { return p.src.Conv != nil && p.src.CwdProblem == nil }
	// 输入框常驻，附件、补全列表和工具栏各自响应变化，输入法合成和撤销栈留在这个编辑器中。
	widget.DockShadow(widget.DockSurface(k).Paint(ui.Column().Key("composer")).Style(style.Width(style.Fill), style.Overflow(style.Clip), style.Padding(8, 10), style.Gap(2)), k).Children(func() {
		var in *ui.TextAreaElement
		chatBranch(func() slashKeyState {
			return slashKeyState{p.draft, p.slash.dismissed, p.slash.chosen, p.slash.caretIn(p.draft), p.revs.Commands, p.acts.editing != nil, p.tool()}
		}, func() { a.slashList(p) })
		a.composerAttachments(p)

		draft := ui.NewSignal(p.draft)
		in = ui.TextAreaBase(draft).Placeholder(viewstate.Bind(func() string {
			return composerHint(a.harness(p).Names.Short, p.state.Busy)
		})).TextRanges(func() []ui.TextRange { return p.marks.Of(widget.Of(), draft.Get(), nil) })
		lineHeight := max(c.ShapeText("M", style.FontSize(composerFontSize), 0).Height, composerFontSize*composerLeading)
		maxLines := func() int { return composerMaxLines(c.Size().Get().Height, lineHeight) }
		in.Lines(composerMinLines, ui.Untrack(maxLines))
		ui.Watch(maxLines, func(n, _ int) { in.Lines(composerMinLines, n) })
		syncCaret := func() {
			c.Post(func() {
				if !in.Valid() {
					return
				}
				old := p.slash.caretIn(p.draft)
				saveCaret(in, p)
				if old != p.slash.caret {
					viewstate.Refresh()
				}
			})
		}
		in.OnPointer(func(event ui.PointerEvent) {
			if event.Kind == ui.PointerRelease {
				syncCaret()
			}
		})
		in.OnChange(func() {
			p.draft = draft.Peek()
			saveCaret(in, p)
			viewstate.Refresh()
		}).OnPaste(func(string) bool {
			if !a.paste(p) {
				return false
			}
			viewstate.Refresh()
			return true
		}).OnTextKey(func(tk ui.TextKey) bool {
			saveCaret(in, p)
			if a.slashKey(p, tk) {
				slashInsert(in, p, draft)
				viewstate.Refresh()
				return true
			}
			if tk.Key != ui.KeyEnter || tk.Mods != 0 {
				// 方向键改变光标后重新定位补全词，编辑器先处理该按键。
				if tk.Key == ui.KeyLeft || tk.Key == ui.KeyRight || tk.Key == ui.KeyHome || tk.Key == ui.KeyEnd {
					syncCaret()
				}
				return false
			}
			a.sendWith(tk.Text(), func() { p.draft = ""; tk.SetText("") })
			viewstate.Refresh()
			return true
		})
		in.Key("draft").Style(style.PlaceholderColor(k.Tertiary), style.Width(style.Fill), style.Padding(5, 6), style.FontSize(composerFontSize), style.FixedLineHeight(lineHeight)).Label(locales.ComposerMessage()).
			Disabled(viewstate.Bind(func() bool { return !ready() }))
		syncInput := func() {
			draft.Set(p.draft)
			if p.insert != "" || p.slash.pick != "" {
				insertPending(in, p, draft)
				slashInsert(in, p, draft)
				c.Post(viewstate.Refresh)
			}
			saveCaret(in, p)
		}
		syncInput()
		ui.Watch(viewstate.Changes(), func(_, _ uint64) { syncInput() })
		a.composerToolbar(p, ready)
	})
}

type slashKeyState struct {
	text, dismissed string
	selected, caret int
	commands        uint64
	editing         bool
	tool            string
}

// composerToolbar 是输入栏底下那排按钮（照手机版 ChatBottomBar 的次序与图标）：左边一排只画图标的圆钮，依次是添加附件、权限模式、
// 新对话的设备与命令行工具（桌面版才有）、模型、思考强度、上下文用量和主机负载，当前值写在悬停提示与读屏名字里；右边是停止和发送。
func (a *Page) composerToolbar(p *chatPane, ready func() bool) {
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
			ui.Show(viewstate.Bind(ready), a.attachMenu)
			ui.Show(viewstate.Bind(func() bool { return p.src.Conv != nil }), func() {
				type modeKey struct {
					mode    chat.Mode
					tool    string
					allow   *chat.AllowAll
					devices uint64
				}
				chatBranch(func() modeKey { return modeKey{p.state.Mode, p.tool(), p.state.AllowAll, a.hub.StateRevs().Devices} }, func() { a.modeMenu(p) })
				a.newChatHostButton(p)
				ui.Show(viewstate.Bind(p.canSwitchHarness), func() {
					chatBranch(p.tool, func() { a.harnessMenu(p) })
				})
				menu := ui.NewMemo(viewstate.Bind(func() *modelMenuCache { return a.modelChoices(p) }))
				ui.DynamicOn(menu.Get, func(m *modelMenuCache) { a.modelMenu(m.spec) })
				type effortKey struct {
					model         *modelMenuCache
					applied       string
					effort, speed *string
					ultracode     *chat.Ultracode
				}
				chatBranch(func() effortKey {
					return effortKey{menu.Get(), p.state.Usage.AppliedEffort, p.state.Effort, p.state.Speed, p.state.Ultracode}
				}, func() { a.effortMenu(p, menu.Peek().spec) })
				a.usageButton(p, func() chat.ModelMenuSpec { return menu.Peek().spec })
				a.hostLoadChip(p)
			})
		})

		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Show(viewstate.Bind(func() bool { return p.state.Busy }), func() {
				widget.StopButton(locales.CommonStop()).OnClick(viewstate.Action(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Interrupt(ctx) })
				}))
			})
			chatBranch(func() bool { return ready() && sendable(p, p.draft) }, func() {
				widget.SendButton(locales.ComposerSend(), ready() && sendable(p, p.draft)).OnClick(viewstate.Action(func() {
					a.sendWith(p.draft, func() { p.draft = "" })
				}))
			})
		})
	})
}

func insertPending(in *ui.TextAreaElement, p *chatPane, draft *ui.Signal[string]) {
	if p.insert == "" {
		return
	}
	if strings.TrimSpace(p.draft) == "" {
		p.draft = p.insert
		draft.Set(p.draft)
	} else {
		start, end := in.TextSelection()
		in.ReplaceText(start, end, p.insert)
		p.draft = draft.Peek()
	}
	p.insert = ""
}

func sendable(p *chatPane, text string) bool {
	at := &p.att
	return comp.CanSend(true, at.Uploading(), text, len(at.Images), len(at.Entries()))
}

func (a *Page) attachMenu() {
	widget.MenuButton(func(t ui.Element) { widget.BarIcon(t, widget.IconPlus, locales.ComposerAddAttachment()) }, func(m *widget.Menu) {
		m.Add(widget.Entry{Icon: widget.IconImage, Label: locales.ComposerAttachImages()}).OnClick(viewstate.Action(func() {
			a.pickAttachments(true, false)
		}))
		m.Add(widget.Entry{Icon: widget.IconPaperclip, Label: locales.ComposerAttachFiles()}).OnClick(viewstate.Action(func() {
			a.pickAttachments(false, false)
		}))
		m.Add(widget.Entry{Icon: widget.IconFolder, Label: locales.ComposerAttachFolder()}).OnClick(viewstate.Action(func() {
			a.pickAttachments(false, true)
		}))
		m.Add(widget.Entry{Icon: widget.IconEdit, Label: locales.ComposerAttachPath()}).OnClick(viewstate.Action(func() {
			a.openPathDialog()
		}))
		m.Separator()
		m.Add(widget.Entry{Icon: widget.IconFavorites, Label: locales.ComposerSavedPrompts()}).OnClick(viewstate.Action(func() {
			a.prompts.open()
		}))
	}).Key("attach")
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
func (a *Page) modeMenu(p *chatPane) {
	info := a.harness(p)
	current := comp.EffectiveMode(p.state.Mode)
	label := comp.ModeLabelForInfo(info, current)
	allowAll := p.state.AllowAll
	icon := modeIcon(info.PermissionModeRisk(current), allowAll)
	allowAllGroup := info.Caps.AllowAll
	widget.MenuButton(func(t ui.Element) { widget.BarIcon(t, icon, locales.ComposerPermissionMode(label)) }, func(m *widget.Menu) {
		if allowAllGroup {
			m.Heading(locales.ComposerModeGroup())
		}
		for _, mode := range chat.PermissionModesForInfo(info) {
			m.Choice(mode.Label(), mode.Value == current).OnClick(viewstate.Action(func() {
				value := mode.Value
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetMode(ctx, &value) })
			}))
		}
		if allowAllGroup {
			m.Separator()
			m.Heading(locales.ComposerToolGroup())
			m.Check(allowAllEntry(allowAll)).OnClick(viewstate.Action(func() {
				on := allowAll == nil || !allowAll.On
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetAllowAll(ctx, on) })
			}))
		}
	}).Key("mode")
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
	return locales.ComposerHint(name)
}

// harnessMenu 在尚未开始的新对话输入栏中切换工具，列的是这台设备的工具描述里本版认得的几种。桌面版才有（手机版在模型菜单里换工具），
// 按钮上画当前工具的标识（同手机版会话列表、设置里的 ZetaIcons.harness），工具名写在悬停提示和读屏名字里。
func (a *Page) harnessMenu(p *chatPane) {
	cur := p.tool()
	widget.MenuButton(func(t ui.Element) {
		widget.BarIcon(t, HarnessIcon(cur), locales.ComposerHarness(a.harness(p).Names.Title))
	}, func(m *widget.Menu) {
		for _, h := range a.hub.Harnesses(p.src.Backend) {
			m.Choice(h.Names.Title, h.Name == cur).OnClick(viewstate.Action(func() {
				if h.Name != cur {
					a.setChatHarness(p, h.Name)
				}
			}))
		}
	}).Key("harness")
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
	composerLeading  = 1.35
)

// composerMaxLines 是窗口高 winH（DIP）时输入框最多长到几行：窗口高度的三分之一放得下的行数，留三分之二给对话；
// 不少于手机版的 6 行（小窗口里也照手机的上限）。mygo 的 Lines 按空文本一行的高度算框高：字号乘 composerLeading，
// 但不低于正文字体本身的行高，所以两者取大的。natural 量正文字体的单行高度。
func composerMaxLines(winH, natural float32) int {
	return max(6, int(winH/3/max(natural, composerFontSize*composerLeading)))
}

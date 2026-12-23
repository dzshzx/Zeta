package chatpage

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// composer 是输入栏（照 ChatGPT、Codex 客户端）：一圈细边的大圆角面板，上面一排待发的附件，再是多行输入框（Enter 发送，
// Shift+Enter 换行；回答中发的进排队条；粘贴图片、文件收成附件），下面一排按钮（composerToolbar）。
func (a *Page) composer(p *chatPane) {
	c := ui.Current()
	k := widget.Of()
	ready := func() bool { return p.src.Conv != nil && p.src.CwdProblem == nil }
	expanded := viewstate.Bind(func() bool { return p.editorExpanded })
	p.syncDraft()
	line := max(c.ShapeText("M", style.FontSize(composerFontSize), 0).Height, composerFontSize*composerLeading)
	// 输入框常驻，收放侧栏、展开和托盘显隐都不更换正在组字的编辑器。
	panel := widget.DockShadow(widget.DockSurface(k).Paint(ui.Column().Key("composer")).Style(style.Width(style.Fill), style.Overflow(style.Clip), style.Padding(10, composerPadding, 8, composerPadding), style.Gap(2)), k)
	panel.Style(style.When(expanded, style.Grow(1), style.MinHeight(0))).Children(func() {
		a.agentMentions(p)
		chatBranch(func() slashKeyState {
			text, caret := p.slashInput()
			return slashKeyState{text, p.slash.dismissed, p.slash.chosen, caret, p.revs.Commands, p.tool()}
		}, func() { a.slashList(p) })
		a.composerAttachments(p)
		ui.Row().Key("editor").Style(style.Width(style.Fill), style.Align(style.Start), style.When(expanded, style.Grow(1), style.MinHeight(0))).Children(func() {
			in, height := a.draftField(p, ready, line)
			in.KeyShortcuts(ui.Alt, ui.KeyL)
			ui.Shortcut(ui.Alt, ui.KeyL, viewstate.Action(func() {
				if ready() {
					if p.find.open {
						p.closeFind()
					}
					in.Focus()
				}
			}))
			ui.Shortcut(ui.Cmd, ui.KeyU, viewstate.Action(func() {
				if ready() {
					a.pickAttachments(false, false)
				}
			}))
			ui.Watch(viewstate.Changes(), func(_, _ uint64) {
				p.syncDraft()
				if p.focusDraft && ready() && !p.src.Opening {
					p.focusDraft = false
					if !p.find.open {
						in.Focus()
					}
				}
				if p.insert != "" {
					if strings.TrimSpace(p.draft) == "" {
						p.input.doc.SetText(richtext.NewText(p.insert))
					} else {
						insertLiteral(&p.input.doc, p.insert)
					}
					p.insert = ""
					p.syncDraft()
					in.Focus()
					c.Post(viewstate.Refresh)
				}
			})
			ui.Show(viewstate.Bind(func() bool {
				return ready() && (p.editorExpanded || strings.Contains(p.draft, "\n") || p.draft != "" && height() >= 5*line-1)
			}), func() {
				ui.DynamicOn(expanded, func(open bool) {
					label, icon := locales.ComposerExpand(), widget.IconExpand
					if open {
						label, icon = locales.ComposerCollapse(), widget.IconCollapse
					}
					widget.FlatButtonTip(icon, label, widget.FlatMD.WithIcon(widget.BarIconSize), 6).KeepFocus().Expanded(open).OnClick(viewstate.Action(func() {
						if p.find.open {
							p.closeFind()
						}
						p.editorExpanded = !open
						in.Focus()
					}))
				})
			})
		})
		a.composerToolbar(p, ready, panel)
	})
}

const (
	modelLabelWidth = 540
	modeLabelWidth  = 680
)

type slashKeyState struct {
	text, dismissed string
	selected, caret int
	commands        uint64
	tool            string
}

// composerToolbar 是输入栏底下那排按钮（照手机版 ChatBottomBar 的次序与图标）：左边一排按钮，依次是添加附件、权限模式、
// 新对话的设备与命令行工具（桌面版才有）、模型、思考强度、上下文用量和主机负载，当前值写在悬停提示与读屏名字里；右边是停止和发送。
func (a *Page) composerToolbar(p *chatPane, ready func() bool, anchor ui.Element) {
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
			ui.Show(viewstate.Bind(ready), a.attachMenu)
			ui.Show(viewstate.Bind(func() bool { return p.src.Conv != nil }), func() {
				type modeKey struct {
					mode          chat.Mode
					tool          string
					allow         *chat.AllowAll
					devices       uint64
					showName      bool
					configOptions configOptionsRef
				}
				chatBranch(func() modeKey {
					return modeKey{p.state.Mode, p.tool(), p.state.AllowAll, a.hub.StateRevs().Devices, a.chatStreamWidth(p) >= modeLabelWidth, makeConfigOptionsRef(p.state.ConfigOptions)}
				}, func() { a.modeMenu(p, a.chatStreamWidth(p) >= modeLabelWidth) })
				a.newChatHostButton(p)
				ui.Show(viewstate.Bind(p.canSwitchHarness), func() {
					chatBranch(p.tool, func() { a.harnessMenu(p) })
				})
				menu := ui.NewMemo(viewstate.Bind(func() *modelMenuCache { return a.modelChoices(p) }))
				showModel := viewstate.Bind(func() bool { return a.chatStreamWidth(p) >= modelLabelWidth })
				ui.Show(showModel, func() { ui.Spacer() })
				type modelKey struct {
					menu *modelMenuCache
					show bool
				}
				ui.DynamicOn(func() modelKey { return modelKey{menu.Get(), showModel()} }, func(m modelKey) { a.modelMenu(m.menu.spec, m.show) })
				type effortKey struct {
					model         *modelMenuCache
					applied       string
					effort, speed *string
					configOptions configOptionsRef
				}
				chatBranch(func() effortKey {
					return effortKey{menu.Get(), p.state.Usage.AppliedEffort, p.state.Effort, p.state.Speed, makeConfigOptionsRef(p.state.ConfigOptions)}
				}, func() { a.effortMenu(p, menu.Peek().spec) })
				a.usageButton(p, anchor, menu.Get, func() chat.ModelMenuSpec { return menu.Peek().spec })
				a.hostLoadChip(p)
			})
		})

		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Show(viewstate.Bind(func() bool { return p.state.Busy }), func() {
				widget.StopButton(locales.CommonStop()).OnClick(viewstate.Action(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Interrupt(ctx) })
				}))
			})
			widget.SendButton(locales.ComposerSend()).
				Disabled(viewstate.Bind(func() bool { return !(ready() && sendable(p, p.draft)) })).
				OnClick(viewstate.Action(func() {
					a.sendDraft(p)
				}))
		})
	})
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
		m.Add(widget.Entry{Icon: widget.IconPaperclip, Label: locales.ComposerAttachFiles(), Shortcut: "Ctrl+U"}).OnClick(viewstate.Action(func() {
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
	a.hub.RunOnConv(context.Background(), p.convID, func(ctx context.Context, conv *chat.Conversation) error {
		return a.hub.SendUser(ctx, conv, coreapi.Outgoing{Text: m.Text, Images: m.Images, Files: m.Files})
	}, func(err error) {
		if err != nil {
			a.failedSend(p, m, err)
		}
	})
	return true
}

// modeMenu 是权限模式（同 Composer.kt 的 PermissionModeChip）：用户在这个对话里选的，没选过时是进程此刻用的。按钮上窄窗只画盾牌，
// 模式名写在悬停提示和读屏名字里（「权限模式：逐项确认」）。模式清单、风险等级与模式名优先从工具描述读取，
// 同时无损映射 ACP 原生模式（Mode.Native）与动态下发的 configOptions[category="mode"]。
// 工具描述里有「本对话全部放行」（caps.allow_all）的分两组，「模式」下面隔一条线是「工具放行」的「本对话全部放行」。
// 有逐项权限（permission_fields）的每项一组，选了只管这个对话，再点一次取消，没选的照设置。
func (a *Page) modeMenu(p *chatPane, showName bool) {
	info := a.harness(p)
	modeOpt := findConfigOption(p.state.ConfigOptions, "mode", "mode")
	current := p.state.Mode.Effective()
	if current == "" && modeOpt != nil {
		current = modeOpt.CurrentValue
	}
	native := strings.TrimSpace(p.state.Mode.Native)
	label := comp.ModeLabelForInfo(info, current)
	if _, known := info.PermissionModeOption(current); !known && current != "" {
		if modeOpt != nil {
			for _, ch := range modeOpt.Options {
				if ch.Value == current || (native != "" && ch.Value == native) {
					label = cmp.Or(ch.Name, ch.Value)
					break
				}
			}
		} else if native != "" {
			label = native
		}
	}
	allowAll := p.state.AllowAll
	icon := modeIcon(info.PermissionModeRisk(current), allowAll)
	allowAllGroup := info.Caps.AllowAll
	description := locales.ComposerPermissionMode(label)
	if native != "" && native != current && native != label {
		description += " (" + native + ")"
	}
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
	widget.MenuButton(func(t ui.Element) {
		widget.BarChoice(t, description, label, func(ink style.Color) {
			ui.Icon(icon).Style(style.Width(widget.BarIconSize), style.Height(widget.BarIconSize), style.TextColor(ink))
		})
	}, func(m *widget.Menu) {
		staticModes := info.In(i18n.Locale()).PermissionModeOptions
		if allowAllGroup {
			m.Heading(locales.ComposerModeGroup())
		}
		for _, mode := range staticModes {
			modeVal := mode.Value
			m.Choice(mode.Label, modeVal == current).OnClick(viewstate.Action(func() {
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetMode(ctx, &modeVal) })
			}))
		}
		if modeOpt != nil && len(modeOpt.Options) > 0 {
			var extra []chat.ConfigOptionChoice
			for _, ch := range modeOpt.Options {
				if !slices.ContainsFunc(staticModes, func(o sessionproto.HarnessOption) bool { return o.Value == ch.Value }) {
					extra = append(extra, ch)
				}
			}
			if len(extra) > 0 {
				if len(staticModes) > 0 {
					m.Separator()
				}
				lastGroup := ""
				for _, ch := range extra {
					if ch.Group != "" && ch.Group != lastGroup {
						m.Heading(ch.Group)
						lastGroup = ch.Group
					}
					val := ch.Value
					on := val == current || (native != "" && val == native)
					it := m.Choice(cmp.Or(ch.Name, val), on).OnClick(viewstate.Action(func() {
						a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetMode(ctx, &val) })
					}))
					if ch.Description != "" {
						it.Tooltip(ch.Description)
					}
				}
			}
		}
		for _, f := range comp.PermissionMenus(info, current) {
			m.Separator()
			m.Heading(f.Name)
			for _, o := range f.Choices {
				m.Choice(o.Name, o.Value == f.Value).OnClick(viewstate.Action(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error {
						return conv.TogglePermission(ctx, f.Key, o.Value)
					})
				}))
			}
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
	return locales.ComposerDescribe(name)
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
	parsed, err := sessionproto.ParseHarness(h)
	if err != nil {
		return
	}
	p.harness = nil
	p.src.Session.Harness = parsed
	a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetHarness(ctx, parsed) })
}

// 输入框的行数：空着时就有 composerMinLines 行高（桌面上地方够，一行高的框看着像单行输入、长消息也不好写），
// 随内容长高，到 composerMaxLines 后在框里滚动。
const (
	composerPadding  = 8
	draftPadding     = 4
	composerMinLines = 2
	composerFontSize = widget.SizeBodyM
	composerLeading  = 1.45
)

// 常规窗口按高度的三分之一算行数，上限至少为六行。大幅放大后，先给顶栏、
// 输入框的内外边距和工具栏、最后一行回答及其操作留足位置，其余文字在输入框内滚动。
func composerMaxLines(winH, line float32) int {
	const reserved = headerHeight + 160
	return min(max(6, int(winH/3/line)), max(1, int((winH-reserved)/line)))
}

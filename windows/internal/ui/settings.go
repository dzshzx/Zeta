package ui

import (
	"cmp"
	"context"
	"strconv"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	acct "github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/about"
	uiacct "github.com/dzshzx/Zeta/windows/internal/ui/accounts"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/harnesscfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/dzshzx/Zeta/windows/internal/update"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var themeLabels = []func() string{locales.SettingsThemeSystem, locales.SettingsThemeLight, locales.SettingsThemeDark}

func (a *App) startSettings() {
	for _, x := range a.hub.Hosts() {
		r := a.hub.Remote(x.ID)
		if r == nil {
			continue
		}
		if tool, err := sessionproto.ParseHarness(a.hub.DefaultHarness(x.ID)); err == nil {
			refreshAccounts(r, tool)
		}
	}
}

// settings 是设置（布局照 ChatGPT 的 Windows 客户端）：侧栏换成设置的分类（settingsNav），右边是选中的那一类，
// 没有返回键；侧栏顶上的「返回应用」或 Esc 回到对话。分类：常规（外观、快捷键）、各台设备、添加设备、诊断、关于；账号与额度是设备页里的一页。

func (a *App) inSettings() bool { return a.page != pageHome && a.page != pageTasks }

func (a *App) leaveSettings() { a.page = pageHome }

func (a *App) escapeSettings() {
	if back := a.escBack(); back != nil {
		back()
		return
	}
	a.leaveSettings()
}

func (a *App) escBack() func() {
	switch {
	case a.page == pageDevice && a.acct != nil:
		return a.accountsBack
	case a.page == pageDevice && a.cfg != nil && a.cfg.Open():
		return func() { a.cfg.Back() }
	case a.page == pageDevice && a.edit.tool != "":
		return a.closeDeviceTool
	case a.page == pageDiag && a.diag != nil && a.diag.Nested():
		return a.diag.Back
	}
	return nil
}

func (a *App) settingsNav() {
	k := widget.Of()
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(a.escapeSettings))
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(k.Sidebar)).Children(func() {
		ui.Row().Style(style.Height(widget.TitleBarHeight), style.Padding(0, 10), style.Align(style.Center), style.NoShrink(true)).DragWindow().Children(func() {
			ui.DynamicOn(viewstate.Bind(func() bool { return a.escBack() == nil }), func(root bool) {
				hint := ""
				if root {
					hint = "Esc"
				}
				widget.NavItem(widget.IconBack, locales.SettingsBackToApp(), hint, false).Style(style.Width(0), style.Grow(1)).OnClick(viewstate.Action(a.leaveSettings))
			})
		})
		widget.ScrollPage().Key("settings-nav").Children(func() {
			ui.Column().Style(style.Padding(4, 10, 12, 10), style.Gap(2)).Children(a.settingsCategories)
		})
	})
}

func (a *App) settingsCategories() {
	nav := func(page string, icon *ui.SVG, title string, hint func() string) {
		type item struct {
			current bool
			hint    string
		}
		ui.DynamicOn(viewstate.Bind(func() item {
			v := item{current: a.page == page}
			if hint != nil {
				v.hint = hint()
			}
			return v
		}), func(v item) {
			widget.NavItem(icon, title, v.hint, v.current).OnClick(viewstate.Action(func() { a.open(page) }))
		})
	}
	nav(pageSettings, widget.IconSettings, locales.SettingsGeneral(), nil)
	navTitle(locales.SettingsDevices())
	ui.For(viewstate.Bind(a.hub.Hosts), func(x sshlink.Host) string { return x.ID }, func(x sshlink.Host) {
		type item struct {
			current bool
			hint    string
		}
		ui.DynamicOn(viewstate.Bind(func() item { return item{a.page == pageDevice && a.device == x.ID, a.accountsHint(x)} }), func(v item) {
			widget.NavItem(widget.IconServer, x.Name(), v.hint, v.current).Key("device/" + x.ID).
				OnClick(viewstate.Action(func() { a.device = x.ID; a.open(pageDevice) }))
		})
	})
	nav(pageDevices, widget.IconPlus, locales.SettingsAddDevice(), nil)
	navTitle("")
	nav(pageDiag, widget.IconWrench, locales.SettingsDiagnostics(), nil)
	nav(pageAbout, widget.IconInfo, locales.SettingsAbout(), func() string {
		if st := a.About.Updates.Status(); st.Phase == update.Available {
			return locales.SettingsUpdateHint(st.Manifest.VersionName)
		}
		return ""
	})
}

func (a *App) accountsHint(x sshlink.Host) string {
	if a.hub.Remote(x.ID) == nil {
		return chatpage.OffLabel(x)
	}
	tool, err := sessionproto.ParseHarness(a.hub.DefaultHarness(x.ID))
	if err != nil {
		return ""
	}
	return a.accountsHintFor(x, tool)
}

func (a *App) accountsHintFor(x sshlink.Host, tool string) string {
	c := ui.Current()
	r := a.hub.Remote(x.ID)
	if r == nil {
		return chatpage.OffLabel(x)
	}
	q := r.QuotaFor(tool)
	if relay := q.Relay(); relay != "" {
		return locales.SettingsAccountsRelay(relay)
	}
	if h, ok := headline(q, c.Now()); ok {
		if h.Ratio() == nil {
			return acct.WindowLabel(h)
		}
		return locales.SettingsQuotaUsed(acct.WindowLabel(h))
	}
	return ""
}

func navTitle(title string) {
	if title == "" {
		ui.Box().Style(style.Height(10))
		return
	}
	widget.SectionHeading(title).Style(style.Padding(14, 10, 4, 10))
}

func (a *App) settingsPage() {
	a.subPage(locales.SettingsGeneral(), "settings", nil, func() {
		prefs := a.hub.Settings()
		type appearance struct {
			theme, zoom int
			language    string
			translucent bool
		}
		ui.DynamicOn(viewstate.Bind(func() appearance {
			return appearance{themeOf(prefs.Dark()), a.zoom, a.Language.Chosen(), prefs.Translucent()}
		}), func(appearance) { a.appearanceSection() })
		type chatSettings struct {
			autoLoad, wrap bool
			busy           settings.BusySendMode
		}
		ui.DynamicOn(viewstate.Bind(func() chatSettings {
			return chatSettings{prefs.AutoLoadRemoteImages(), prefs.WrapLines(), prefs.BusySendMode()}
		}), func(chatSettings) { a.chatSection() })
		shortcutsSection()
	})
}

func headline(q *acct.Quota, now time.Time) (coreapi.QuotaWindow, bool) {
	s, ok := q.Snapshot()
	if !ok || !q.Shown() {
		return coreapi.QuotaWindow{}, false
	}
	s = s.At(now)
	if s.Unavailable {
		return coreapi.QuotaWindow{}, false
	}
	return s.Headline()
}

func percentText(n int) string { return strconv.Itoa(n) + "%" }

// appearanceSection 是外观：主题（跟随系统、浅色、深色，存在设置里，键同手机版）、半透明、界面语言和界面缩放（zoom.go）。
func (a *App) appearanceSection() {
	s := a.hub.Settings()
	widget.Group(locales.SettingsAppearance(), "", func(l *widget.List) {
		labels := make([]string, len(themeLabels))
		for i, fn := range themeLabels {
			labels[i] = fn()
		}
		l.SelectRow("theme", widget.Row{Icon: widget.IconTheme, Title: locales.SettingsTheme()}, labels, themeOf(s.Dark()), false, a.setTheme)
		// 半透明：毛玻璃（看大图的遮罩、聊天顶栏）透不透出底下的界面
		a.switchRow(l, "translucent", widget.Row{Icon: widget.IconSparkle, Title: locales.SettingsTranslucent(),
			Summary: locales.SettingsTranslucentSummary()}, s.Translucent, s.SetTranslucent)
		a.languageRow(l)
		a.zoomRow(l)
	})
}

func (a *App) switchRow(l *widget.List, key string, row widget.Row, read func() bool, set func(bool) error) {
	row.End = func() {
		widget.SettingSwitch(read, func(on bool) {
			if err := set(on); err != nil {
				a.say(locales.CommonSaveFailed(), err.Error())
			}
		}).Key(key).Label(row.Title)
	}
	l.Row(row)
}

// languageRow 是界面语言：跟随系统，或文字表里有的几种（各用自己的写法，「简体中文」「English」）。选了马上换，下次启动还是它
// （mygo 记在用户数据目录里）；手机上的语言各管各的。换了以后开着的连接把新语言报给核心（入口的 OnLocaleChanged）。
func (a *App) languageRow(l *widget.List) {
	chosen := a.Language.Chosen()
	tags := append([]string{""}, i18n.Languages()...)
	labels := make([]string, len(tags))
	selected := 0
	for i, tag := range tags {
		if tag == "" {
			labels[i] = locales.SettingsLanguageSystem()
		} else {
			labels[i] = i18n.Autonym(tag)
		}
		if tag == chosen {
			selected = i
		}
	}
	l.SelectRow("language", widget.Row{Icon: widget.IconGlobe, Title: locales.SettingsLanguage()}, labels, selected, false, func(i int) {
		a.Language.Choose(tags[i])
	})
}

func themeOf(dark, set bool) int {
	switch {
	case !set:
		return 0
	case dark:
		return 2
	}
	return 1
}

func (a *App) setTheme(i int) {
	var dark *bool
	if i > 0 {
		v := i == 2
		dark = &v
	}
	if err := a.hub.Settings().SetDark(dark); err != nil {
		a.say(locales.CommonSaveFailed(), err.Error())
		return
	}
	a.Window.SetTheme(dark)
}

func (a *App) subPage(title, key string, back, fn func()) {
	widget.Header(title, back)
	widget.Body(key, fn)
}

func (a *App) openAccounts() {
	if r := a.hub.Remote(a.device); r != nil {
		tool := a.edit.tool
		accts := r.AccountsFor(tool)
		quota := r.QuotaFor(tool)
		core := r.CoreFor(tool)
		a.acct = &uiacct.Page{
			Accounts: accts,
			Quota:    quota,
			Harness:  chatpage.Harness(a.hub, a.device, tool),
			Logout: func(done func(error)) {
				a.run(func() {
					ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
					defer cancel()
					err := core.Logout(ctx)
					a.post(func() {
						accts.Refresh()
						quota.Refresh(true)
						done(err)
					})
				})
			},
		}
	}
}

func (a *App) accountsPage(x sshlink.Host) {
	page := a.acct
	toolTitle := chatpage.Harness(a.hub, x.ID, a.edit.tool).Names.Title
	ui.DynamicOn(viewstate.Bind(func() string { return page.Title() }), func(relayTitle string) {
		var parents []string
		if a.hub.HostCount() > 1 {
			parents = append(parents, x.Name())
		}
		if relayTitle != "" {
			parents = append(parents, locales.SettingsAccounts())
			widget.HeaderCrumbs(parents, relayTitle, viewstate.Action(a.accountsBack), nil)
			return
		}
		if len(parents) == 0 && toolTitle != "" {
			parents = append(parents, toolTitle)
		}
		if len(parents) > 0 {
			widget.HeaderCrumbs(parents, locales.SettingsAccounts(), viewstate.Action(a.accountsBack), nil)
		} else {
			widget.Header(locales.SettingsAccounts(), viewstate.Action(a.accountsBack))
		}
	})
	widget.Body("accounts", page.View)
}

func (a *App) accountsBack() {
	if !a.acct.Back() {
		a.acct = nil
	}
}

func (a *App) aboutPage() {
	a.subPage(locales.SettingsAbout(), "about", nil, func() {
		a.About.View()
		widget.Footnote(locales.SettingsUnofficial()).Style(style.Padding(0, 32))
	})
}

// openChatDeviceSettings 从对话打开它所在设备 id 上工具 tool 的工具页，不用侧栏所选的设备；command 为 chat.McpCommand 或
// chat.PermissionsCommand 时直接进对应子页，工作目录是对话的 cwd（空时用设备的默认目录）。
func (a *App) openChatDeviceSettings(id, tool, command, cwd string) bool {
	needsSubpage := command == chat.McpCommand || command == chat.PermissionsCommand
	x, ok := a.hub.Host(id)
	if !ok || (needsSubpage && x.Off) {
		return false
	}
	a.device = x.ID
	a.open(pageDevice)
	a.openDeviceTool(tool)
	if a.cfg != nil {
		switch command {
		case chat.McpCommand:
			a.cfg.OpenMcp(cmp.Or(cwd, x.DefaultCwd))
		case chat.PermissionsCommand:
			a.cfg.OpenPermissions(cmp.Or(cwd, x.DefaultCwd))
		}
	}
	return true
}

// startDeviceConfig 打开设备页时给那台的工具描述里本版认得的每种工具建配置部分、给整台主机建设备级设置（离线时保留只读展示态），
// 数据等显示对应页面时再读。开着工具页时换成新建的那份，那台不再有这种工具（或没连着）就回首页。
func (a *App) startDeviceConfig(x sshlink.Host) {
	a.edit.loaded = false
	a.edit.tools = nil
	a.edit.host = nil
	r := a.hub.Remote(x.ID)
	a.edit.remote = r
	if r == nil {
		a.hub.ForgetModels(x.ID)
		a.edit.host = harnesscfg.NewHost(nil, a.run, a.post).BindSettings(a.hub.BindCoreSettings(x.ID))
		a.closeDeviceTool()
		return
	}
	host := harnesscfg.NewHost(r.Core, a.run, a.post).BindSettings(r.Settings)
	if testCaller, err := a.hub.ThinkingTranslateTestCaller(x.ID); err == nil {
		host.BindThinkingTranslateTest(testCaller)
	}
	if fastGUITestCaller, err := a.hub.FastGUITestCaller(x.ID); err == nil {
		host.BindFastGUITest(fastGUITestCaller)
	}
	a.edit.host = host
	makeCfg := func(tool string) *harnesscfg.Page {
		return harnesscfg.New(harnesscfg.Options{
			Core:         r.CoreFor(tool),
			Harness:      tool,
			Describe:     func(name string) sessionproto.HarnessInfo { return chatpage.Harness(a.hub, x.ID, name) },
			Cwd:          x.DefaultCwd,
			Run:          a.run,
			Post:         a.post,
			Settings:     r.Settings,
			WrapLines:    a.hub.Settings().WrapLines,
			SetWrapLines: a.setWrapLines,
			OnDefaults: func(d coreapi.Defaults, modelCleared bool) {
				a.hub.SyncDefaults(x.ID, tool, r, d, modelCleared)
			},
			OnCLIChanged: func() {
				a.hub.ForgetModels(x.ID)
				if ts := a.edit.toolState(tool); ts != nil {
					ts.models = chatpage.DeviceModels{}
				}
			},
		})
	}
	for _, h := range a.hub.Harnesses(x.ID) {
		if ts := a.edit.toolState(h.Name); ts != nil {
			ts.cfg = makeCfg(h.Name)
		}
	}
	tool := a.edit.tool
	a.closeDeviceTool()
	if tool != "" {
		a.openDeviceTool(tool)
	}
}

func defaultAbout(h *hub.Hub) *about.Page {
	v := appversion.Current()
	return &about.Page{Version: v, Updates: &update.Updater{Version: v, Prefs: h.Settings()}, Prefs: h.Settings()}
}

// ShowUpdate 在窗口底部提示一句：自动检查查到了新版本 version（版本名），点「查看」进关于页。主线程上调用。
func (a *App) ShowUpdate(version string) { a.updateVersion = version }

func (a *App) updateBar() {
	ui.DynamicOn(viewstate.Bind(func() string {
		// 设置页侧栏「关于」已展示「有新版本」提示，隐藏底部全局更新浮条避免与设置内容重叠。
		if a.inSettings() {
			return ""
		}
		return a.updateVersion
	}), func(version string) { a.drawUpdateBar(version) })
}

func (a *App) drawUpdateBar(version string) {
	if version == "" {
		return
	}
	k := widget.Of()
	bar := ui.Row().Key("update-bar").Style(style.Margin(0, 16, 12, 16), style.Padding(8, 8, 8, 20), style.Gap(10), style.Align(style.Center), style.NoShrink(true), style.AlignSelf(style.Center), style.MaxWidth(widget.PageWidth-32), style.Overflow(style.Clip))
	widget.Shadow(widget.CardSurface(k).Paint(bar), k)
	bar.Children(func() {
		ui.Icon(widget.IconInfo).Style(style.Width(16), style.Height(16), style.TextColor(widget.StatusColor(k, widget.StatusRunning)), style.NoShrink(true))
		ui.Text(locales.UpdateAvailableNotice(version)).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
		widget.SmallPrimaryButton(locales.SettingsUpdateView(), widget.ButtonHeight(widget.ControlMD)).OnClick(viewstate.Action(func() {
			a.updateVersion = ""
			a.open(pageAbout)
		}))
		widget.FlatButtonTip(widget.IconClose, locales.SettingsUpdateDismiss(), widget.FlatMD, 8).OnClick(viewstate.Action(func() { a.updateVersion = "" }))
	})
}

var busySendOptions = []struct {
	mode  settings.BusySendMode
	label func() string
}{
	{settings.BusySendAfterStep, locales.SettingsBusySendAfterStep},
	{settings.BusySendInterrupt, locales.SettingsBusySendInterrupt},
	{settings.BusySendAfterTurn, locales.SettingsBusySendAfterTurn},
}

func (a *App) setWrapLines(on bool) {
	if err := a.hub.Settings().SetWrapLines(on); err != nil {
		a.say(locales.CommonSaveFailed(), err.Error())
	}
}

func (a *App) chatSection() {
	s := a.hub.Settings()
	widget.Group(locales.SettingsChat(), "", func(l *widget.List) {
		a.switchRow(l, "auto-load-images", widget.Row{Icon: widget.IconImage, Title: locales.SettingsAutoLoadImages(),
			Summary: locales.SettingsAutoLoadImagesSummary()}, s.AutoLoadRemoteImages, s.SetAutoLoadRemoteImages)
		a.switchRow(l, "wrap-lines", widget.Row{Icon: widget.IconWrapText, Title: locales.SettingsWrapLines(),
			Summary: locales.SettingsWrapLinesSummary()}, s.WrapLines, s.SetWrapLines)
		cur := s.BusySendMode()
		labels := make([]string, len(busySendOptions))
		selected := 0
		for i, opt := range busySendOptions {
			labels[i] = opt.label()
			if opt.mode == cur {
				selected = i
			}
		}
		l.SelectRow("busy-send-mode", widget.Row{Icon: widget.IconBolt, Title: locales.SettingsBusySendMode()}, labels, selected, false, func(i int) {
			if err := s.SetBusySendMode(busySendOptions[i].mode); err != nil {
				a.say(locales.CommonSaveFailed(), err.Error())
			}
		})
	})
}

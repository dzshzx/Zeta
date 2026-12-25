package ui

import (
	"context"
	"errors"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	acct "github.com/dzshzx/Zeta/hub/accounts"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	cfg "github.com/dzshzx/Zeta/hub/harnesscfg"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	uiacct "github.com/dzshzx/Zeta/windows/internal/ui/accounts"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/ui/harnesscfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type toolEditState struct {
	cfg    *harnesscfg.Page
	loaded bool                  // 工具页已读过新对话默认和账号额度
	models chatpage.DeviceModels // 配置页用着的模型来源（chatpage 的 models.go）
}

type editing struct {
	generation  uint64                    // 每次进入设备页都换一代，拒绝上次检查连接的回包。
	probeSeq    uint64                    // 每次发起探测递增，避免被取消的旧探测清掉新探测的 cancel。
	cancel      context.CancelFunc        // 在途探测（换私钥 / 检查连接）的取消函数。
	loaded      bool                      // 已加载设备首页；直达工具页或它的子页时不读首页数据
	tool        string                    // 点进的工具页（工具名），空时在设备首页；非空当且仅当 App.cfg 非空
	tools       map[string]*toolEditState // 各工具的配置页状态，按工具名；那台的工具描述里本版认得的每种一份
	host        *harnesscfg.Host          // 整台主机一份的设置（跨对话互通、自动生成对话标题、闲置超时）；「连接」关着时 core 为 nil
	remote      *hub.Remote               // 配置页绑定的设备连接
	name        string                    // 名称输入框
	checking    bool                      // 正在检查连接
	check       func() string             // 上次检查的结果（显示时出字），没有时为 nil
	checkFailed bool                      // 上次检查是否失败
	changing    bool                      // 正在试着改用另一把私钥
	changedKey  string                    // 检查时发现对方现在的主机公钥（和记下的不一样），等用户决定认不认
	trusting    bool                      // 正问着认不认新的指纹
	removing    bool                      // 正问着删不删
	cutting     bool                      // 正问着断不断开（那台上有对话在进行）
	naming      bool                      // 正在改名（对话框开着）
	// cwdPicker 是改默认工作目录的远程目录选择器；核对不了（连不上、「连接」关着）时 unchecked 问用户仍然保存 pendingCwd 吗。
	cwdPicker    dirpicker.Dialog
	unchecked    bool
	pendingCwd   string
	uncheckedWhy string
}

func (e *editing) toolState(tool string) *toolEditState {
	name, err := sessionproto.ParseHarness(tool)
	if err != nil {
		return nil
	}
	if e.tools[name] == nil {
		if e.tools == nil {
			e.tools = map[string]*toolEditState{}
		}
		e.tools[name] = &toolEditState{}
	}
	return e.tools[name]
}

func (a *App) cancelDeviceProbe() {
	a.edit.probeSeq++
	a.edit.changing = false
	a.edit.checking = false
	if a.edit.cancel != nil {
		cancel := a.edit.cancel
		a.edit.cancel = nil
		cancel()
	}
}

func (a *App) startEditing() {
	a.cancelDeviceProbe()
	x, _ := a.hub.Host(a.device)
	a.edit = editing{generation: a.edit.generation + 1, name: x.CustomName}
	a.acct = nil
	a.startDeviceConfig(x)
}

func refreshAccounts(r *hub.Remote, tool string) {
	tool, err := sessionproto.ParseHarness(tool)
	if err != nil {
		return
	}
	acct, q := r.AccountsFor(tool), r.QuotaFor(tool)
	if _, ok := acct.State(); !ok && acct.Working() == "" {
		acct.Refresh()
	}
	if _, ok := q.Snapshot(); !ok && !q.Refreshing() {
		q.Refresh(false)
	}
}

func (a *App) openDeviceTool(tool string) {
	h, err := sessionproto.ParseHarness(tool)
	if err != nil {
		return
	}
	ts := a.edit.toolState(h)
	if ts == nil || ts.cfg == nil {
		return
	}
	if cfg := ts.cfg.ForCwd(a.hub.DefaultCwd(a.device)); cfg != ts.cfg {
		*ts = toolEditState{cfg: cfg}
	}
	a.edit.tool = h
	a.cfg = ts.cfg
}

func (a *App) closeDeviceTool() {
	a.edit.tool = ""
	a.cfg = nil
}

func (a *App) loadDeviceTool(ts *toolEditState) {
	if ts == nil || ts.loaded {
		return
	}
	ts.loaded = true
	ts.cfg.Load()
	if r := a.edit.remote; r != nil {
		refreshAccounts(r, a.edit.tool)
	}
}

func (a *App) loadDeviceHome(x sshlink.Host) {
	if a.edit.loaded {
		return
	}
	a.edit.loaded = true
	a.async(func() func() {
		keys := a.hub.Keys()
		return func() { a.add.keys = keys }
	})
	if a.edit.host != nil {
		a.edit.host.Load()
	}
	r := a.edit.remote
	if r == nil {
		return
	}
	for _, h := range a.hub.Harnesses(x.ID) {
		if ts := a.edit.tools[h.Name]; ts != nil && ts.cfg != nil {
			ts.cfg.LoadCLI()
		}
		refreshAccounts(r, h.Name)
	}
}

// devicePage 是一台设备。首页：命令行工具（默认命令行工具 + 每种工具一行，点进工具页）、这台设备（跨对话互通、自动生成对话标题、
// 闲置超时）、连接（名称、地址、SSH 密钥、指纹、家目录、默认工作目录、检查连接）、删除。点进去的一层按账号与额度、工具配置子页、工具页的顺序先画在上面的那层。
func (a *App) devicePage() {
	type route struct {
		id, tool                  string
		account                   *uiacct.Page
		config                    *harnesscfg.Page
		host                      *harnesscfg.Host
		exists, nested, connected bool
	}
	ui.DynamicOn(viewstate.Bind(func() route {
		_, ok := a.hub.Host(a.device)
		return route{a.device, a.edit.tool, a.acct, a.cfg, a.edit.host, ok, a.cfg != nil && a.cfg.Open(), a.edit.remote != nil}
	}), func(r route) {
		if !r.exists {
			ui.Current().Post(viewstate.Action(func() {
				if _, ok := a.hub.Host(a.device); a.page == pageDevice && !ok {
					a.open(pageSettings)
				}
			}))
			return
		}
		x, _ := a.hub.Host(r.id)
		switch {
		case r.account != nil:
			a.accountsPage(x)
		case r.nested:
			a.syncSettingsModels()
			r.config.SubPage()
		case r.config != nil:
			a.deviceToolPage(x)
		default:
			a.deviceHome(x)
		}
	})
}

func (a *App) deviceHome(x sshlink.Host) {
	a.loadDeviceHome(x)
	host := func() sshlink.Host { current, _ := a.hub.Host(x.ID); return current }
	ui.DynamicOn(viewstate.Bind(func() string { return host().Name() }), func(name string) { widget.Header(name, nil) })
	widget.Body("device", func() {
		modelRows(func() []string {
			info := []string{a.hub.DefaultHarness(x.ID)}
			if a.edit.remote == nil {
				info = append(info, "off")
			}
			for _, h := range a.hub.Harnesses(x.ID) {
				info = append(info, h.Name, h.Names.Title)
				if a.edit.remote != nil {
					info = append(info, a.toolSummary(a.edit.remote, h.Name))
				}
			}
			return info
		}, func([]string) { a.toolsSection(x) })
		a.thisDeviceSection()
		type connection struct {
			x                  sshlink.Host
			checking, changing bool
			failed             bool
			result             string
		}
		ui.DynamicOn(viewstate.Bind(func() connection {
			return connection{host(), a.edit.checking, a.edit.changing, a.edit.checkFailed, clientlocales.Now(a.edit.check)}
		}), func(c connection) { a.connectionSection(c.x) })
		widget.Group("", "", func(l *widget.List) {
			l.Row(widget.Row{Title: locales.DeviceRemove(), Danger: true, OnClick: func() { a.edit.removing = true }})
		})
	})
	a.deviceDialogs(x)
	if a.edit.host != nil {
		a.edit.host.Dialogs()
	}
}

func (a *App) deviceToolPage(x sshlink.Host) {
	a.loadDeviceTool(a.edit.toolState(a.edit.tool))
	a.syncSettingsModels()
	title := chatpage.Harness(a.hub, x.ID, a.edit.tool).Names.Title
	widget.HeaderCrumb(x.Name(), title, a.closeDeviceTool)
	widget.Body("device-tool", func() {
		a.cfg.Sections(func() harnesscfg.AccountEntry {
			connected := a.hub.Remote(x.ID) != nil
			summary := ""
			if !connected {
				summary = locales.DeviceOffSummary()
			}
			return harnesscfg.AccountEntry{
				Quota:    a.accountsHintFor(x, a.edit.tool),
				Summary:  summary,
				Disabled: !connected,
			}
		}, a.openAccounts)
	})
}

func (a *App) checkConnectionRow(l *widget.List, x sshlink.Host) {
	k := widget.Of()
	row := widget.Row{
		Key:     "check-connection",
		Title:   locales.DeviceCheck(),
		Summary: clientlocales.Now(a.edit.check),
	}
	if a.edit.checkFailed && row.Summary != "" {
		row.SummaryColor = k.Error
	}
	if a.edit.checking {
		row.End = func() {
			widget.Spinner().Style(s.Width(widget.SpinnerXS), s.Height(widget.SpinnerXS)).Label(locales.CommonConnecting())
		}
	}
	if !a.edit.checking && !a.edit.changing {
		row.OnClick = func() { a.checkHost(x) }
	} else if !a.edit.checking {
		row.Disabled = true
	}
	l.Row(row)
}

func (a *App) connectionSection(x sshlink.Host) {
	widget.Group(locales.DeviceConnection(), "", func(l *widget.List) {
		summary := locales.DeviceConnectSummary()
		if x.Off {
			summary = locales.DeviceOffSummary()
		}
		l.Row(widget.Row{Key: "connect", Title: locales.DeviceConnect(), Summary: summary, End: func() {
			widget.SettingSwitch(func() bool { return !a.hub.Off(x.ID) }, func(on bool) { a.connect(x, on) }).Label(locales.DeviceConnect())
		}})
		l.Row(widget.Row{Title: locales.DeviceCustomName(), Value: x.Name(), Arrow: true, OnClick: func() {
			a.edit.name, a.edit.naming = x.CustomName, true
		}})
		l.Row(widget.Row{Title: locales.DevicesAddress(), Value: sshlink.DisplayTarget(x.Target)})
		l.Row(widget.Row{Title: locales.DevicesSshKey(), End: func() {
			if a.edit.changing {
				widget.Spinner().Style(s.Width(widget.SpinnerXS), s.Height(widget.SpinnerXS)).Label(locales.CommonConnecting())
			}
			modelRows(func() []string { return a.add.keys }, func(keys []string) {
				keyChoice(keys, x.Key, a.edit.changing || a.edit.checking, func(key string) { a.changeKey(x, key) })
			})
		}})
		if fp := x.Fingerprint(); fp != "" {
			l.Row(widget.Row{Title: locales.DeviceFingerprint(), Summary: fp})
		}
		l.Row(widget.Row{Title: locales.DeviceHome(), Value: x.Home})
		l.Row(widget.Row{
			Title:    locales.DeviceDefaultCwd(),
			Summary:  x.DefaultCwd,
			Arrow:    true,
			Disabled: a.edit.remote == nil,
			OnClick:  func() { a.openCwdPicker(x) },
		})
		a.checkConnectionRow(l, x)
	})
}

func (a *App) thisDeviceSection() {
	if a.edit.host == nil {
		return
	}
	footer := locales.DeviceThisDeviceFooter()
	if a.edit.remote == nil {
		footer = locales.DeviceThisDeviceOffFooter()
	}
	a.edit.host.Group(locales.DeviceThisDevice(), footer)
}

func (a *App) defaultHarnessRow(l *widget.List, x sshlink.Host) {
	cur := a.hub.DefaultHarness(x.ID)
	harnesses := a.hub.Harnesses(x.ID)
	labels := make([]string, len(harnesses))
	selected := -1
	for i, h := range harnesses {
		labels[i] = h.Names.Title
		if h.Name == cur {
			selected = i
		}
	}
	value := ""
	if cur != "" {
		value = chatpage.Harness(a.hub, x.ID, cur).Names.Title
	}
	l.SelectRowWithValue("default-harness", widget.Row{
		Title:    locales.DeviceDefaultHarness(),
		Summary:  locales.DeviceDefaultHarnessSummary(),
		Disabled: a.edit.remote == nil || len(harnesses) == 0,
	}, value, labels, selected, false, func(i int) {
		next := harnesses[i].Name
		a.saveCoreSettings(x.ID, sessionproto.CoreSettingsPatch{DefaultHarness: &next})
	})
}

// toolsSection 是「命令行工具」：首行是「默认命令行工具」，紧接着那台的工具描述里每种工具一行（按中枢给的顺序），
// 图标、名字、版本与额度，新对话默认的那种带「默认」，点进工具页；没装的也能点进去（工具页里能安装）。「连接」关着时整组灰着、点不了，组下说明换成先开「连接」。
func (a *App) toolsSection(x sshlink.Host) {
	r := a.edit.remote
	footer := locales.DeviceToolsFooter()
	if r == nil {
		footer = locales.DeviceToolsOffFooter()
	}
	widget.Group(locales.DeviceTools(), footer, func(l *widget.List) {
		a.defaultHarnessRow(l, x)
		for _, h := range a.hub.Harnesses(x.ID) {
			row := widget.Row{
				Key:      h.Name,
				Icon:     chatpage.HarnessIcon(h.Name),
				Title:    h.Names.Title,
				Arrow:    true,
				Disabled: r == nil,
			}
			if r != nil {
				row.Summary = a.toolSummary(r, h.Name)
				row.OnClick = func() { a.openDeviceTool(h.Name) }
			}
			l.Row(row)
		}
	})
}

func (a *App) toolSummary(r *hub.Remote, tool string) string {
	c := ui.Current()
	ts := a.edit.tools[tool]
	if ts == nil || ts.cfg == nil {
		return ""
	}
	version, installed := ts.cfg.CLIVersionText()
	if !installed {
		return version
	}
	if h, ok := headline(r.QuotaFor(tool), c.Now()); ok {
		if h.Ratio() == nil {
			return version + " · " + acct.WindowLabel(h)
		}
		return locales.DeviceToolSummary(version, acct.WindowLabel(h))
	}
	return version
}

func (a *App) connect(x sshlink.Host, on bool) {
	if !on && a.hub.Working(x.ID) {
		a.edit.cutting = true
		return
	}
	a.setConnected(x.ID, on)
}

// setConnected 照做，设备页上工具配置那几组跟着换（断开时没有，连上时重新读）。
func (a *App) setConnected(id string, on bool) {
	if err := a.hub.SetConnected(id, on); err != nil {
		a.say(locales.CommonSaveFailed(), err.Error())
	}
	if x, ok := a.hub.Host(id); ok && a.page == pageDevice && a.device == id {
		a.startDeviceConfig(x)
	}
}

func original(x sshlink.Host) string {
	x.CustomName = ""
	return x.Name()
}

func (a *App) save(x sshlink.Host) {
	if err := a.hub.UpdateHost(x); err != nil {
		a.say(locales.CommonSaveFailed(), err.Error())
	}
	if a.page == pageDevice && a.device == x.ID && a.hub.Remote(x.ID) != a.edit.remote {
		if cur, ok := a.hub.Host(x.ID); ok {
			a.startDeviceConfig(cur)
		}
	}
}

func (a *App) changeKey(x sshlink.Host, key string) {
	a.cancelDeviceProbe()
	generation := a.edit.generation
	probeSeq := a.edit.probeSeq
	ctx, cancel := context.WithCancel(context.Background())
	a.edit.cancel = cancel
	a.edit.changing = true
	name := keyLabel(key)
	a.async(func() func() {
		defer cancel()
		f, err := a.hub.ProbeVerified(ctx, x.Target, x.HostKey, key)
		canceled := ctx.Err() != nil
		return func() {
			if a.edit.generation != generation || a.edit.probeSeq != probeSeq || a.device != x.ID || a.page != pageDevice || canceled {
				return
			}
			a.edit.cancel = nil
			a.edit.changing = false
			if err != nil {
				a.say(locales.DeviceKeyChangeFailed(name), sshlink.Describe(err))
				return
			}
			current, ok := a.hub.Host(x.ID)
			if !ok {
				return
			}
			current.Key = key
			a.save(refreshed(current, f))
			a.say(locales.DeviceKeyChanged(name), f.Summary())
		}
	})
}

func (a *App) checkHost(x sshlink.Host) {
	a.cancelDeviceProbe()
	generation := a.edit.generation
	probeSeq := a.edit.probeSeq
	ctx, cancel := context.WithCancel(context.Background())
	a.edit.cancel = cancel
	a.edit.checking = true
	a.edit.check = nil
	a.edit.checkFailed = false
	a.async(func() func() {
		defer cancel()
		f, err := a.hub.ProbeVerified(ctx, x.Target, x.HostKey, x.Key)
		canceled := ctx.Err() != nil
		return func() {
			if a.edit.generation != generation || a.edit.probeSeq != probeSeq || a.device != x.ID || a.page != pageDevice || canceled {
				return
			}
			a.edit.cancel = nil
			a.edit.checking = false
			var changed *sshlink.HostKeyChangedError
			switch {
			case errors.As(err, &changed):
				a.edit.check = locales.DeviceCheckMismatch
				a.edit.checkFailed = true
				a.edit.changedKey = changed.Seen
				a.edit.trusting = true
			case err != nil:
				a.edit.check = func() string { return locales.DeviceCheckFailed(sshlink.Describe(err)) }
				a.edit.checkFailed = true
			default:
				a.edit.check = func() string { return locales.DeviceCheckOk(f.Summary()) }
				a.edit.checkFailed = false
				if current, ok := a.hub.Host(x.ID); ok && (f.Home != current.Home || f.Hostname != current.Hostname) {
					a.save(refreshed(current, f))
				}
			}
		}
	})
}

func refreshed(x sshlink.Host, f host.Found) sshlink.Host {
	if f.Home != "" {
		x.Home = f.Home
	}
	if f.Hostname != "" {
		x.Hostname = f.Hostname
	}
	return x
}

func (a *App) deviceDialogs(x sshlink.Host) {
	e := &a.edit
	ui.Show(viewstate.Bind(func() bool { return e.naming }), func() {
		problem := func() string { return sshlink.NameProblem(e.name, a.hub.OtherNames(x.ID)) }
		summary := viewstate.Bind(func() string {
			if msg := problem(); msg != "" {
				return msg
			}
			return locales.DeviceNameHint(original(x))
		})
		widget.InputDialog(&e.naming, locales.DeviceCustomName(), summary, &e.name, original(x), locales.CommonOk(),
			func() bool { return problem() == "" }, func() {
				if err := a.hub.RenameHost(x.ID, e.name); err != nil {
					a.say(locales.CommonSaveFailed(), err.Error())
				}
			})
	})
	a.cwdDialogs(x)
	ui.Show(viewstate.Bind(func() bool { return e.trusting }), func() {
		current, _ := a.hub.Host(x.ID)
		message := locales.DeviceFingerprintMessage(current.Fingerprint(), sshlink.Fingerprint(e.changedKey))
		widget.Confirm(&e.trusting, locales.DeviceFingerprintTitle(), message,
			widget.Action{Label: locales.DeviceTrustNew(), Style: widget.Recommend, Run: func() {
				key := e.changedKey
				a.updateHost(x.ID, func(h *sshlink.Host) { h.HostKey = key })
				e.check = locales.DeviceTrusted
				e.checkFailed = false
			}})
		ui.OnCleanup(func() { e.changedKey = "" })
	})
	ui.Show(viewstate.Bind(func() bool { return e.cutting }), func() {
		current, _ := a.hub.Host(x.ID)
		widget.Confirm(&e.cutting, locales.DeviceDisconnectTitle(current.Name()), locales.DeviceDisconnectMessage(),
			widget.Action{Label: locales.DeviceDisconnect(), Style: widget.Recommend, Run: func() { a.setConnected(x.ID, false) }})
	})
	ui.Show(viewstate.Bind(func() bool { return e.removing }), func() {
		current, _ := a.hub.Host(x.ID)
		widget.Confirm(&e.removing, locales.DeviceRemoveTitle(current.Name()), locales.DeviceRemoveMessage(),
			widget.Action{Label: locales.DeviceRemoveConfirm(), Style: widget.Destructive, Run: func() {
				if err := a.hub.RemoveHost(x.ID); err != nil {
					a.say(locales.CommonSaveFailed(), err.Error())
				}
				a.open(pageSettings)
			}})
	})
}

func (a *App) openCwdPicker(x sshlink.Host) {
	id, name := x.ID, x.Name()
	a.edit.cwdPicker.Open(dirpicker.Options{
		Hub:           a.hub,
		HostID:        id,
		Title:         locales.DeviceDefaultCwd,
		Summary:       func() string { return locales.DirPickerDefaultCwdSummary(name) },
		Mode:          hubpicker.ModeDefaultCwd,
		Current:       x.DefaultCwd,
		SkipCheckPath: x.DefaultCwd,
		Async:         a.async,
		OnAccept:      func(cwd string) { a.setCwd(id, cwd) },
		OnAskSave: func(cwd, reason string) {
			a.edit.pendingCwd, a.edit.uncheckedWhy, a.edit.unchecked = cwd, reason, true
		},
	})
}

func (a *App) cwdDialogs(x sshlink.Host) {
	e := &a.edit
	e.cwdPicker.View()
	ui.Show(viewstate.Bind(func() bool { return e.unchecked }), func() {
		message := locales.DeviceCwdUncheckedMessage(x.Name(), e.pendingCwd, e.uncheckedWhy)
		widget.Confirm(&e.unchecked, locales.DeviceCwdUncheckedTitle(), message,
			widget.Action{Label: locales.CommonSaveAnyway(), Style: widget.Recommend, Run: func() { a.setCwd(x.ID, e.pendingCwd) }})
	})
}

// updateHost 按此刻的最新主机信息改一项并保存，避免拿帧初旧副本覆盖并发改动。
func (a *App) updateHost(id string, mutate func(*sshlink.Host)) {
	if cur, ok := a.hub.Host(id); ok {
		mutate(&cur)
		a.save(cur)
	}
}

// setCwd 存设备 id 的默认工作目录到目标主机核心。
func (a *App) setCwd(id, cwd string) {
	a.saveCoreSettings(id, sessionproto.CoreSettingsPatch{DefaultCwd: &cwd})
}

func (a *App) saveCoreSettings(id string, patch sessionproto.CoreSettingsPatch) {
	r := a.hub.Remote(id)
	if r == nil {
		return
	}
	finishWrite := r.Settings.BeginWrite()
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.SlowCallTimeout)
		defer cancel()
		snap, err := r.Core.SetSettings(ctx, patch)
		return func() {
			if err != nil {
				a.say(locales.CommonSaveFailed(), err.Error())
				return
			}
			finishWrite(snap)
		}
	})
}

// syncSettingsModels 在窗口通知订阅者前同步当前工具的模型选项。
func (a *App) syncSettingsModels() {
	if a.page != pageDevice || a.cfg == nil || a.acct != nil {
		return
	}
	ts := a.edit.toolState(a.edit.tool)
	if ts == nil || !ts.loaded {
		return
	}
	if x, ok := a.hub.Host(a.device); ok {
		a.chat.SyncDeviceModels(a.cfg, x, a.edit.tool, a.edit.remote, &ts.models)
	}
}

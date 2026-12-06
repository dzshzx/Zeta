package ui

import (
	"errors"
	"slices"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// toolEditState 是设备页上单个工具的配置页和模型来源状态。
type toolEditState struct {
	cfg    *claudecfg.Page
	loaded bool
	models chatpage.DeviceModels // 配置页用着的模型来源（chatpage 的 models.go）
}

// editing 是一台设备的页面上的状态。
type editing struct {
	loaded     bool                      // 已加载设备首页；直达子页时不读首页数据
	tool       string                    // 当前正在查看、编辑的工具名
	tools      map[string]*toolEditState // 各工具的配置页状态，按工具名；那台的工具描述里本版认得的每种一份
	remote     *hub.Remote               // 配置页绑定的设备连接
	name       string                    // 名称输入框
	checking   bool                      // 正在检查连接
	check      func() string             // 上次检查的结果（显示时出字），没有时为 nil
	changing   bool                      // 正在试着改用另一把私钥
	changedKey string                    // 检查时发现对方现在的主机公钥（和记下的不一样），等用户决定认不认
	trusting   bool                      // 正问着认不认新的指纹
	removing   bool                      // 正问着删不删
	cutting    bool                      // 正问着断不断开（那台上有对话在进行）
	naming     bool                      // 正在改名（对话框开着）
	// cwdPicker 是改默认工作目录的远程目录选择器；核对不了（连不上、「连接」关着）时 unchecked 问用户仍然保存 pendingCwd 吗。
	cwdPicker    dirpicker.Dialog
	unchecked    bool
	pendingCwd   string
	uncheckedWhy string
}

// toolState 是工具 tool 的配置页状态；还没有时建一份空的（没有配置页）。
func (e *editing) toolState(tool string) *toolEditState {
	name := sessionproto.NormalizeHarness(tool)
	if e.tools[name] == nil {
		if e.tools == nil {
			e.tools = map[string]*toolEditState{}
		}
		e.tools[name] = &toolEditState{}
	}
	return e.tools[name]
}

func (a *App) editTool(id string) string {
	if a.edit.tool != "" {
		return sessionproto.NormalizeHarness(a.edit.tool)
	}
	return a.hub.DefaultHarness(id)
}

// startEditing 打开一台设备的页面：输入框里放上现在的值。
func (a *App) startEditing() {
	x, _ := a.hub.Host(a.device)
	a.edit = editing{name: x.CustomName, tool: a.hub.DefaultHarness(x.ID)}
	a.acct = nil
	a.startDeviceConfig(x)
}

func (a *App) ensureActiveCfgLoaded() {
	ts := a.edit.toolState(a.edit.tool)
	if ts.cfg == nil || ts.loaded {
		return
	}
	ts.loaded = true
	ts.cfg.Load()
}

func (a *App) selectDeviceTool(x sshlink.Host, tool string) {
	h := sessionproto.NormalizeHarness(tool)
	a.edit.tool = h
	a.cfg = a.edit.toolState(h).cfg
	if a.edit.loaded {
		a.ensureActiveCfgLoaded()
		if r := a.hub.Remote(x.ID); r != nil {
			acct, q := r.AccountsFor(h), r.QuotaFor(h)
			if _, ok := acct.State(); !ok && acct.Working() == "" {
				acct.Refresh()
			}
			if _, ok := q.Snapshot(); !ok && !q.Refreshing() {
				q.Refresh(false)
			}
		}
	}
}

func (a *App) loadDeviceHome() {
	if !a.edit.loaded {
		a.edit.loaded = true
		a.async(func() func() {
			keys := a.hub.Keys()
			return func() { a.add.keys = keys }
		})
	}
	a.ensureActiveCfgLoaded()
}

// devicePage 是一台设备：连接（名称、地址、SSH 密钥、指纹、家目录、默认工作目录、新对话默认工具）、检查连接、
// Claude Code / Antigravity 工具切换与各自的账号额度及配置、删除。
func (a *App) devicePage(c *ui.Context) {
	x, ok := a.hub.Host(a.device)
	if !ok {
		a.open(pageSettings)
		return
	}
	if a.acct != nil {
		a.accountsPage(c, x)
		return
	}
	if a.cfg != nil && a.cfg.Open() {
		if a.edit.loaded {
			a.syncDeviceModels(x)
		}
		a.cfg.SubPage(c)
		return
	}
	a.loadDeviceHome()
	a.syncDeviceModels(x)
	widget.Header(c, x.Name(), nil)
	widget.Body(c, "device", func() {
		a.connectionSection(c, x)
		a.deviceToolSwitchRow(c, x)
		a.accountsEntry(c, x)
		if a.cfg != nil {
			a.cfg.Sections(c)
		}
		widget.Group(c, "", "", func(l *widget.List) {
			l.Row(widget.Row{Title: locales.DeviceRemove(), Danger: true, OnClick: func() { a.edit.removing = true }})
		})
	})
	a.deviceDialogs(c, x)
}

func (a *App) checkConnectionRow(c *ui.Context, l *widget.List, x sshlink.Host) {
	k := widget.Of(c)
	title := locales.DeviceCheck()
	if a.edit.checking {
		title = locales.CommonConnecting()
	}
	l.Custom(func() {
		widget.SmallButton(c, title).Disabled(a.edit.checking || a.edit.changing).OnClick(func() { a.checkHost(x) })
		if note := clientlocales.Now(a.edit.check); note != "" {
			ui.Text(c, note).FontSize(widget.SizeBodyS).TextColor(k.Secondary).Grow(1).MinWidth(0)
		}
	})
}

func (a *App) deviceToolSwitchRow(c *ui.Context, x sshlink.Host) {
	if a.edit.remote == nil {
		return
	}
	tools := a.hub.Harnesses(x.ID)
	cur := a.editTool(x.ID)
	idx := slices.IndexFunc(tools, func(h sessionproto.HarnessInfo) bool { return h.Name == cur })
	labels := make([]string, len(tools))
	for i, h := range tools {
		labels[i] = h.Names.Title
	}
	ui.Row(c).FillWidth().Justify(ui.Start).Padding(0, 16, 12, 16).Children(func() {
		if widget.Segmented(c, "device-tool", locales.DeviceToolSwitch(), &idx, labels...) {
			a.selectDeviceTool(x, tools[idx].Name)
		}
	})
}

// connectionSection 是「连接」开关、名称、地址、私钥、指纹、家目录、默认工作目录。
func (a *App) connectionSection(c *ui.Context, x sshlink.Host) {
	k := widget.Of(c)
	widget.Group(c, locales.DeviceConnection(), "", func(l *widget.List) {
		on := !x.Off
		summary := locales.DeviceConnectSummary()
		if x.Off {
			summary = locales.DeviceOffSummary()
		}
		if l.SwitchRow("connect", locales.DeviceConnect(), summary, &on, false) {
			a.connect(x, on)
		}
		l.Row(widget.Row{Title: locales.DeviceCustomName(), Value: x.Name(), Arrow: true, OnClick: func() {
			a.edit.name, a.edit.naming = x.CustomName, true
		}})
		l.Row(widget.Row{Title: locales.DevicesAddress(), Value: sshlink.DisplayTarget(x.Target)})
		l.Row(widget.Row{Title: locales.DevicesSshKey(), End: func() {
			if a.edit.changing {
				ui.Text(c, locales.CommonConnecting()).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
			}
			keyChoice(c, a.add.keys, x.Key, a.edit.changing || a.edit.checking, func(key string) { a.changeKey(x, key) })
		}})
		if fp := x.Fingerprint(); fp != "" {
			l.Row(widget.Row{Title: locales.DeviceFingerprint(), Summary: fp})
		}
		l.Row(widget.Row{Title: locales.DeviceHome(), Value: x.Home})
		l.Row(widget.Row{Title: locales.DeviceDefaultCwd(), Summary: x.DefaultCwd, Arrow: true, OnClick: func() {
			a.openCwdPicker(x)
		}})
		a.defaultHarnessRow(c, l, x)
		a.checkConnectionRow(c, l, x)
	})
}

func (a *App) defaultHarnessRow(c *ui.Context, l *widget.List, x sshlink.Host) {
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
	l.Row(widget.Row{Title: locales.DeviceDefaultHarness(), Summary: locales.DeviceDefaultHarnessSummary(), End: func() {
		widget.SelectMenuWithValue(c, "default-harness", locales.DeviceDefaultHarness(), chatpage.Harness(a.hub, x.ID, cur).Names.Title, labels, selected, false, func(i int) {
			if err := a.hub.SetDefaultHarness(x.ID, harnesses[i].Name); err != nil {
				a.say(locales.CommonSaveFailed(), err.Error())
			}
		})
	}})
}

// accountsEntry 是进这台账号与额度页的一行，右边显示当前所选工具的额度或中转提示；「连接」关着时置灰并保留说明。
func (a *App) accountsEntry(c *ui.Context, x sshlink.Host) {
	tool := a.editTool(x.ID)
	connected := a.hub.Remote(x.ID) != nil
	widget.Group(c, "", "", func(l *widget.List) {
		row := widget.Row{Title: locales.SettingsAccounts(), Value: a.accountsHintFor(c, x, tool), Arrow: true}
		if connected {
			row.OnClick = a.openAccounts
		} else {
			row.Summary = locales.DeviceOffSummary()
		}
		el := l.Row(row)
		if !connected {
			el.Opacity(0.55)
		}
	})
}

// connect 拨了「连接」开关：那台上有对话在进行时先问再断开。
func (a *App) connect(x sshlink.Host, on bool) {
	if !on && a.hub.Working(x.ID) {
		a.edit.cutting = true
		return
	}
	a.setConnected(x.ID, on)
}

// setConnected 照做，设备页上 Claude Code 那几组跟着换（断开时没有，连上时重新读）。
func (a *App) setConnected(id string, on bool) {
	if err := a.hub.SetConnected(id, on); err != nil {
		a.say(locales.CommonSaveFailed(), err.Error())
	}
	if x, ok := a.hub.Host(id); ok && a.page == pageDevice && a.device == id {
		a.startDeviceConfig(x)
	}
}

// original 是设备自己的名字（没起名字时显示的）。
func original(x sshlink.Host) string {
	x.CustomName = ""
	return x.Name()
}

// save 存改过的设备，存不上时说一声。
func (a *App) save(x sshlink.Host) {
	if err := a.hub.UpdateHost(x); err != nil {
		a.say(locales.CommonSaveFailed(), err.Error())
	}
}

// changeKey 改用私钥 key：先用它连一次，连上了才存。
func (a *App) changeKey(x sshlink.Host, key string) {
	a.edit.changing = true
	name := keyLabel(key)
	a.async(func() func() {
		f, err := a.hub.Probe(x.Target, x.HostKey, key)
		return func() {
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

// checkHost 照记下的指纹和私钥连一次，结果写在按钮下面。指纹变了的问用户认不认；家目录、主机名变了的跟着改。
func (a *App) checkHost(x sshlink.Host) {
	a.edit.checking = true
	a.edit.check = nil
	a.async(func() func() {
		f, err := a.hub.Probe(x.Target, x.HostKey, x.Key)
		return func() {
			a.edit.checking = false
			var changed *sshlink.HostKeyChangedError
			switch {
			case errors.As(err, &changed):
				a.edit.check = locales.DeviceCheckMismatch
				a.edit.changedKey = changed.Seen
				a.edit.trusting = true
			case err != nil:
				a.edit.check = func() string { return locales.DeviceCheckFailed(sshlink.Describe(err)) }
			default:
				a.edit.check = func() string { return locales.DeviceCheckOk(f.Summary()) }
				if current, ok := a.hub.Host(x.ID); ok && (f.Home != current.Home || f.Hostname != current.Hostname) {
					a.save(refreshed(current, f))
				}
			}
		}
	})
}

// refreshed：连上时家目录或主机名变了就跟着改，默认工作目录原来是家目录的一起换。
func refreshed(x sshlink.Host, f host.Found) sshlink.Host {
	if x.DefaultCwd == x.Home {
		x.DefaultCwd = f.Home
	}
	x.Home = f.Home
	if f.Hostname != "" {
		x.Hostname = f.Hostname
	}
	return x
}

// deviceDialogs 是改名、改默认工作目录两个输入框，和认不认新指纹、删不删两个确认框。
func (a *App) deviceDialogs(c *ui.Context, x sshlink.Host) {
	summary := sshlink.NameProblem(a.edit.name, a.hub.OtherNames(x.ID))
	nameOK := summary == ""
	if nameOK {
		summary = locales.DeviceNameHint(original(x))
	}
	if widget.InputDialog(c, &a.edit.naming, locales.DeviceCustomName(), summary, &a.edit.name, original(x), locales.CommonOk(), nameOK) {
		if err := a.hub.RenameHost(x.ID, a.edit.name); err != nil {
			a.say(locales.CommonSaveFailed(), err.Error())
		}
	}
	a.cwdDialogs(c, x)
	message := locales.DeviceFingerprintMessage(x.Fingerprint(), sshlink.Fingerprint(a.edit.changedKey))
	if widget.Alert(c, &a.edit.trusting, locales.DeviceFingerprintTitle(), message, widget.Action{Label: locales.CommonCancel()},
		widget.Action{Label: locales.DeviceTrustNew(), Style: widget.Recommend}) == 1 {
		key := a.edit.changedKey
		a.updateHost(x.ID, func(h *sshlink.Host) { h.HostKey = key })
		a.edit.check = locales.DeviceTrusted
	}
	if !a.edit.trusting {
		a.edit.changedKey = ""
	}
	if widget.Alert(c, &a.edit.cutting, locales.DeviceDisconnectTitle(x.Name()),
		locales.DeviceDisconnectMessage(),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.DeviceDisconnect(), Style: widget.Recommend}) == 1 {
		a.setConnected(x.ID, false)
	}
	if widget.Alert(c, &a.edit.removing, locales.DeviceRemoveTitle(x.Name()), locales.DeviceRemoveMessage(),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.DeviceRemoveConfirm(), Style: widget.Destructive}) == 1 {
		if err := a.hub.RemoveHost(x.ID); err != nil {
			a.say(locales.CommonSaveFailed(), err.Error())
		}
		a.open(pageSettings)
	}
}

// openCwdPicker 打开改默认工作目录的远程目录选择器：选定前经 DirChecker 核对，进不去时留在选择器里红字写原因，
// 连不上或「连接」关着时弹窗问仍然保存还是取消，未改动时直接关上。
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

// cwdDialogs 是改默认工作目录的远程目录选择器，和核对不了时问仍然保存吗。
func (a *App) cwdDialogs(c *ui.Context, x sshlink.Host) {
	e := &a.edit
	e.cwdPicker.View(c)
	message := locales.DeviceCwdUncheckedMessage(x.Name(), e.pendingCwd, e.uncheckedWhy)
	if widget.Alert(c, &e.unchecked, locales.DeviceCwdUncheckedTitle(), message, widget.Action{Label: locales.CommonCancel()},
		widget.Action{Label: locales.CommonSaveAnyway(), Style: widget.Recommend}) == 1 {
		a.setCwd(x.ID, e.pendingCwd)
	}
}

// updateHost 按此刻的最新主机信息改一项并保存，避免拿帧初旧副本覆盖并发改动。
func (a *App) updateHost(id string, mutate func(*sshlink.Host)) {
	if cur, ok := a.hub.Host(id); ok {
		mutate(&cur)
		a.save(cur)
	}
}

// setCwd 存设备 id 的默认工作目录（按设备独立写入口保存，不覆盖并发修改的其他字段）。
func (a *App) setCwd(id, cwd string) {
	if err := a.hub.SetHostCwd(id, cwd); err != nil {
		a.say(locales.CommonSaveFailed(), err.Error())
	}
}

// syncDeviceModels 把设备页上那台、在看的工具的模型来源交给配置页（chatpage 的 SyncDeviceModels）。
func (a *App) syncDeviceModels(x sshlink.Host) {
	if a.cfg == nil {
		return
	}
	tool := a.editTool(x.ID)
	a.chat.SyncDeviceModels(a.cfg, x, tool, a.edit.remote, &a.edit.toolState(tool).models)
}

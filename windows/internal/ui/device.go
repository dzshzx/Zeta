package ui

import (
	"errors"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	acct "github.com/dzshzx/Zeta/hub/accounts"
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
	loaded bool                  // 工具页已读过新对话默认和账号额度
	models chatpage.DeviceModels // 配置页用着的模型来源（chatpage 的 models.go）
}

// editing 是一台设备的页面上的状态。
type editing struct {
	loaded     bool                      // 已加载设备首页；直达工具页或它的子页时不读首页数据
	tool       string                    // 点进的工具页（工具名），空时在设备首页；非空当且仅当 App.cfg 非空
	tools      map[string]*toolEditState // 各工具的配置页状态，按工具名；那台的工具描述里本版认得的每种一份
	host       *claudecfg.Host           // 整台主机一份的设置（闲置超时）；「连接」关着时是 nil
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

// startEditing 打开一台设备的页面（首页）：输入框里放上现在的值。
func (a *App) startEditing() {
	x, _ := a.hub.Host(a.device)
	a.edit = editing{name: x.CustomName}
	a.acct = nil
	a.startDeviceConfig(x)
}

// refreshAccounts 读那台上工具 tool 的账号和额度，已有或正在读时不再读。
func refreshAccounts(r *hub.Remote, tool string) {
	acct, q := r.AccountsFor(tool), r.QuotaFor(tool)
	if _, ok := acct.State(); !ok && acct.Working() == "" {
		acct.Refresh()
	}
	if _, ok := q.Snapshot(); !ok && !q.Refreshing() {
		q.Refresh(false)
	}
}

// openDeviceTool 点进这台设备上工具 tool 的工具页；那台「连接」关着（没有配置页）时不开。数据等工具页画出来时再读。
func (a *App) openDeviceTool(tool string) {
	h := sessionproto.NormalizeHarness(tool)
	ts := a.edit.toolState(h)
	if ts.cfg == nil {
		return
	}
	a.edit.tool = h
	a.cfg = ts.cfg
}

// closeDeviceTool 从工具页回到设备首页（工具页的状态留着，再点进去不重新读）。
func (a *App) closeDeviceTool() {
	a.edit.tool = ""
	a.cfg = nil
}

// loadDeviceTool 第一次画工具页时读它的新对话默认、CLI 版本和账号额度。
func (a *App) loadDeviceTool(ts *toolEditState) {
	if ts.loaded {
		return
	}
	ts.loaded = true
	ts.cfg.Load()
	if r := a.edit.remote; r != nil {
		refreshAccounts(r, a.edit.tool)
	}
}

// loadDeviceHome 第一次画设备首页时读私钥清单、闲置超时，和工具列表上每种工具的 CLI 版本、账号额度。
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

// devicePage 是一台设备。首页：连接（名称、地址、SSH 密钥、指纹、家目录、默认工作目录、检查连接）、这台设备（默认对话工具、
// 闲置超时）、编程工具（每种工具一行，点进工具页）、删除。点进去的一层按账号与额度、工具配置子页、工具页的顺序先画在上面的那层。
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
		if a.edit.toolState(a.edit.tool).loaded {
			a.syncDeviceModels(x)
		}
		a.cfg.SubPage(c)
		return
	}
	if a.cfg != nil {
		a.deviceToolPage(c, x)
		return
	}
	a.loadDeviceHome(x)
	widget.Header(c, x.Name(), nil)
	widget.Body(c, "device", func() {
		a.connectionSection(c, x)
		widget.Group(c, "", "", func(l *widget.List) { a.defaultHarnessRow(c, l, x) })
		a.toolsSection(c, x)
		a.thisDeviceSection(c)
		widget.Group(c, "", "", func(l *widget.List) {
			l.Row(widget.Row{Title: locales.DeviceRemove(), Danger: true, OnClick: func() { a.edit.removing = true }})
		})
	})
	a.deviceDialogs(c, x)
	if a.edit.host != nil {
		a.edit.host.Dialogs(c)
	}
}

// deviceToolPage 是设备上一种工具的页：标题是「设备名 › 工具名」带返回，下面是新对话默认、账号与额度、运行与版本、配置入口。
func (a *App) deviceToolPage(c *ui.Context, x sshlink.Host) {
	a.loadDeviceTool(a.edit.toolState(a.edit.tool))
	a.syncDeviceModels(x)
	title := chatpage.Harness(a.hub, x.ID, a.edit.tool).Names.Title
	widget.HeaderCrumb(c, x.Name(), title, a.closeDeviceTool)
	widget.Body(c, "device-tool", func() {
		a.cfg.Sections(c, func() { a.accountsEntry(c, x) })
	})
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

// connectionSection 是「连接」开关、名称、地址、私钥、指纹、家目录、默认工作目录、检查连接。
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
		a.checkConnectionRow(c, l, x)
	})
}

// thisDeviceSection 是整台设备一份、不分工具、存在那台主机上的设置（现在是闲置超时）；没连着时整组不画。
func (a *App) thisDeviceSection(c *ui.Context) {
	if a.edit.host == nil {
		return
	}
	widget.Group(c, locales.DeviceThisDevice(), locales.DeviceThisDeviceFooter(), func(l *widget.List) {
		a.edit.host.PeerMcpRow(l)
		a.edit.host.IdleRow(l)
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

// toolsSection 是「编程工具」：那台的工具描述里每种工具一行（按中枢给的顺序），图标、名字、版本与额度，新对话默认的那种带「默认」，
// 点进工具页；没装的也能点进去（工具页里能安装）。「连接」关着时灰着、点不了，组下说明换成先开「连接」。
func (a *App) toolsSection(c *ui.Context, x sshlink.Host) {
	r := a.edit.remote
	def := a.hub.DefaultHarness(x.ID)
	footer := locales.DeviceToolsFooter()
	if r == nil {
		footer = locales.DeviceToolsOffFooter()
	}
	widget.Group(c, locales.DeviceTools(), footer, func(l *widget.List) {
		for _, h := range a.hub.Harnesses(x.ID) {
			row := widget.Row{Key: h.Name, Icon: chatpage.HarnessIcon(h.Name), Title: h.Names.Title, Arrow: true}
			if h.Name == def {
				row.Tag = locales.ComposerDefault()
			}
			if r == nil {
				l.Row(row).Opacity(0.55)
				continue
			}
			row.Summary = a.toolSummary(c, r, h.Name)
			row.OnClick = func() { a.openDeviceTool(h.Name) }
			l.Row(row)
		}
	})
}

// toolSummary 是工具列表里一行的小字：CLI 版本（读取中、未安装、没读成的原因），登录的账号有订阅额度时接上最要紧的窗口用了多少。
func (a *App) toolSummary(c *ui.Context, r *hub.Remote, tool string) string {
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

// accountsEntry 是工具页里进这台这种工具账号与额度页的一行，右边显示额度或中转提示；「连接」关着时置灰并保留说明。
func (a *App) accountsEntry(c *ui.Context, x sshlink.Host) {
	connected := a.hub.Remote(x.ID) != nil
	widget.Group(c, "", "", func(l *widget.List) {
		row := widget.Row{Title: locales.SettingsAccounts(), Value: a.accountsHintFor(c, x, a.edit.tool), Arrow: true}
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

// syncDeviceModels 把设备页上那台、点进的工具的模型来源交给配置页（chatpage 的 SyncDeviceModels）。
func (a *App) syncDeviceModels(x sshlink.Host) {
	if a.cfg == nil {
		return
	}
	tool := a.edit.tool
	a.chat.SyncDeviceModels(a.cfg, x, tool, a.edit.remote, &a.edit.toolState(tool).models)
}

package claudecfg

import (
	"context"
	"slices"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// Host 是一台主机上不分工具、整台一份的设置（跨对话互通 MCP config.peer_mcp.*、自动生成对话标题与闲置超时 system.settings，
// 存在那台主机上，各工具的进程共用），画在设备页「这台设备」一组里；各工具自己的设置在 Page。
type Host struct {
	core             *coreapi.Client
	run, post        func(func()) // 同 Options 的 Run、Post
	settings         hub.CoreSettingsBinding
	scope            *async.Scope
	idle             *int                   // 闲置超时（分钟），还没读到时是 nil
	idleWorking      bool                   // 正在改闲置超时
	autoTitle        *bool                  // 自动生成对话标题，还没读到时是 nil
	autoTitleWorking bool                   // 正在改自动生成对话标题
	syncGen          uint64                 // 每次写回结束后递增，确保同步报错时开关能恢复原状态
	peerMcp          *coreapi.PeerMcpStatus // 主机级 zeta-peers 安装状态，还没读到时是 nil
	peerMcpWorking   bool                   // 正在安装或卸载 zeta-peers
	notice           *notice
}

// NewHost 建一台主机的整台设置；core 是那台的核心（system.settings 与 config.peer_mcp.* 不分工具；离线时可传 nil），run、post 同 Options。
func NewHost(core *coreapi.Client, run, post func(func())) *Host {
	h := &Host{core: core, run: run, post: post}
	h.scope = async.NewScope(async.FromRunPost(
		func(fn func()) { h.run(fn) },
		func(fn func()) { h.post(fn) },
	))
	return h
}

// BindSettings 绑定中枢侧实时核心设置缓存与回写回调，使多端推送变更时设备页立即刷新。
func (h *Host) BindSettings(settings hub.CoreSettingsBinding) *Host {
	h.settings = settings
	return h
}

// Load 读那台的核心设置与 zeta-peers 状态（可能在别的客户端上改过）。离线或读不到时对应项保持不可编辑。
func (h *Host) Load() {
	if cs, ok := h.settings.Current(); ok {
		m := cs.IdleMinutes
		h.idle = &m
		at := cs.AutoTitle
		h.autoTitle = &at
	}
	if h.core == nil {
		return
	}
	h.loadSettings()
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		st, err := h.core.PeerMcpStatus(ctx)
		return func() {
			if err == nil {
				h.peerMcp = &st
			}
		}
	})
}

func (h *Host) loadSettings() {
	if h.core == nil {
		return
	}
	finishRead := h.settings.BeginRead()
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		cs, err := h.core.Settings(ctx)
		return func() {
			if err == nil {
				if current, ok := finishRead(cs); ok {
					h.idle = &current.IdleMinutes
					h.autoTitle = &current.AutoTitle
				}
			}
		}
	})
}

// Group 显示主机上的跨对话互通、自动生成对话标题和闲置超时。读到新设置、离线态变化或开始写入时更新控件。
func (h *Host) Group(title, footer string) {
	type state struct {
		offline                       bool
		peer                          *coreapi.PeerMcpStatus
		autoTitle, autoTitleReady     bool
		idle                          int
		idleReady                     bool
		autoTitleWorking, idleWorking bool
		peerWorking                   bool
		syncGen                       uint64
	}
	ui.DynamicOn(viewstate.Bind(func() state {
		autoTitle, autoTitleReady := h.currentAutoTitle()
		idle, idleReady := h.currentIdle()
		return state{
			offline:          h.core == nil,
			peer:             h.peerMcp,
			autoTitle:        autoTitle,
			autoTitleReady:   autoTitleReady,
			idle:             idle,
			idleReady:        idleReady,
			autoTitleWorking: h.autoTitleWorking,
			idleWorking:      h.idleWorking,
			peerWorking:      h.peerMcpWorking,
			syncGen:          h.syncGen,
		}
	}), func(state) {
		widget.Group(title, footer, func(l *widget.List) {
			h.peerMcpRow(l)
			h.autoTitleRow(l)
			h.idleRow(l)
		})
	})
}

// peerMcpRow 是「跨对话互通（zeta-peers）」：展示本机各工具的安装数量，并提供一键启停与更新。
func (h *Host) peerMcpRow(l *widget.List) {
	offline := h.core == nil
	summary, installed, needsUpdate := peerMcpSummary(h.peerMcp)
	l.Row(widget.Row{
		Title:    locales.ClaudecfgPeerMcp(),
		Summary:  summary,
		Disabled: offline,
		End: func() {
			if !offline && needsUpdate && installed {
				widget.SmallButton(locales.ClaudecfgClaudeUpdate()).Disabled(h.peerMcpWorking).OnClick(viewstate.Action(func() {
					h.applyPeerMcp(true)
				}))
			}
			itemSwitch(locales.ClaudecfgPeerMcp(), installed, offline || h.peerMcp == nil || h.peerMcpWorking, h.applyPeerMcp).DimDisabled(!offline).Key("peer-mcp")
		},
	})
}

func (h *Host) applyPeerMcp(enable bool) {
	if h.core == nil || h.peerMcpWorking {
		return
	}
	h.peerMcpWorking = true
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		var (
			st  coreapi.PeerMcpStatus
			err error
		)
		if enable {
			st, err = h.core.InstallPeerMcp(ctx, nil)
		} else {
			st, err = h.core.UninstallPeerMcp(ctx, nil)
		}
		return func() {
			h.peerMcpWorking = false
			if err != nil {
				h.notice = &notice{title: locales.ClaudecfgChangeFailed(), message: err.Error(), open: true}
				return
			}
			h.peerMcp = &st
		}
	})
}

func peerMcpSummary(st *coreapi.PeerMcpStatus) (summary string, installed, needsUpdate bool) {
	if st == nil {
		return "", false, false
	}
	configured, total := 0, 0
	for _, it := range st.Harnesses {
		if it.CLIInstalled || it.Configured {
			total++
		}
		if it.Configured {
			configured++
			if !it.UpToDate && it.CLIInstalled {
				needsUpdate = true
			}
		}
	}
	if !st.BinaryReady && configured > 0 {
		needsUpdate = true
	}
	if configured == 0 {
		return locales.ClaudecfgPeerMcpNotInstalled(), false, false
	}
	if needsUpdate {
		return locales.ClaudecfgPeerMcpInstalledNeedsUpdate(configured, total), true, true
	}
	return locales.ClaudecfgPeerMcpInstalled(configured, total), true, false
}

func (h *Host) currentCoreSettings() (sessionproto.CoreSettings, bool) {
	if cs, ok := h.settings.Current(); ok {
		return cs, true
	}
	if h.idle == nil && h.autoTitle == nil {
		return sessionproto.CoreSettings{}, false
	}
	var cs sessionproto.CoreSettings
	if h.idle != nil {
		cs.IdleMinutes = *h.idle
	}
	if h.autoTitle != nil {
		cs.AutoTitle = *h.autoTitle
	}
	return cs, true
}

func (h *Host) currentAutoTitle() (bool, bool) {
	if cs, ok := h.settings.Current(); ok {
		return cs.AutoTitle, true
	}
	if h.autoTitle != nil {
		return *h.autoTitle, true
	}
	return false, false
}

// autoTitleRow 是「自动生成对话标题」：整台设备共用的设备级开关。
func (h *Host) autoTitleRow(l *widget.List) {
	offline := h.core == nil
	autoTitle, csReady := h.currentAutoTitle()
	l.Row(widget.Row{
		Key:      "auto-title",
		Title:    locales.ClaudecfgAutoTitle(),
		Summary:  locales.ClaudecfgAutoTitleSummary(),
		Disabled: offline,
		End: func() {
			on := autoTitle
			widget.Switch(&on).Label(locales.ClaudecfgAutoTitle()).Disabled(offline || !csReady || h.autoTitleWorking).DimDisabled(!offline).OnChange(viewstate.Action(func() {
				h.applyAutoTitle(on)
			}))
		},
	})
}

func (h *Host) applyAutoTitle(next bool) {
	if h.core == nil || h.autoTitleWorking {
		return
	}
	h.autoTitleWorking = true
	finishWrite := h.settings.BeginWrite()
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		cs, err := h.core.SetSettings(ctx, sessionproto.CoreSettingsPatch{AutoTitle: &next})
		return func() {
			h.autoTitleWorking = false
			h.syncGen++
			if err != nil {
				h.notice = &notice{title: locales.ClaudecfgChangeFailed(), message: err.Error(), open: true}
				return
			}
			if current, ok := finishWrite(cs); ok {
				h.idle = &current.IdleMinutes
				h.autoTitle = &current.AutoTitle
			}
		}
	})
}

func (h *Host) currentIdle() (int, bool) {
	if cs, ok := h.settings.Current(); ok {
		return cs.IdleMinutes, true
	}
	if h.idle != nil {
		return *h.idle, true
	}
	return 0, false
}

// idleRow 是「闲置超时」：存着的值不在几档里时（在别的客户端上设的）也列出来；还没读到时灰着。
func (h *Host) idleRow(l *widget.List) {
	offline := h.core == nil
	points := slices.Clone(cfg.IdleChoices)
	selected := -1
	curIdle, idleReady := h.currentIdle()
	if idleReady {
		if !slices.Contains(points, curIdle) {
			points = append(points, curIdle)
		}
		selected = slices.Index(points, curIdle)
	}
	var labels []string
	for _, m := range points {
		labels = append(labels, idleLabel(m))
	}
	value := "—"
	if selected >= 0 && selected < len(labels) {
		value = labels[selected]
	}
	l.SelectRowWithValue("idle-timeout", widget.Row{Title: locales.ClaudecfgIdleTimeout(), Disabled: offline}, value, labels, selected, offline || !idleReady || h.idleWorking, func(i int) {
		if h.core == nil || h.idleWorking {
			return
		}
		minutes := points[i]
		h.idleWorking = true
		finishWrite := h.settings.BeginWrite()
		h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
			cs, err := h.core.SetSettings(ctx, sessionproto.CoreSettingsPatch{IdleMinutes: &minutes})
			return func() {
				h.idleWorking = false
				h.syncGen++
				if err != nil {
					h.notice = &notice{title: locales.ClaudecfgChangeFailed(), message: err.Error(), open: true}
					return
				}
				if current, ok := finishWrite(cs); ok {
					h.idle = &current.IdleMinutes
					h.autoTitle = &current.AutoTitle
				}
			}
		})
	})
}

// Dialogs 是改没成时的提示框；和主机设置画在同一页上。
func (h *Host) Dialogs() { drawNotice(&h.notice) }

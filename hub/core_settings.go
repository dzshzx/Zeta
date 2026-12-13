package hub

import (
	"cmp"
	"context"
	"log"
	"slices"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/settings"
)

type coreSettingsState struct {
	snap          sessionproto.CoreSettings
	ready         bool
	migrated      bool
	legacyCleared bool
	legacy        *settings.LegacyHostSettings
	autoCompact   *bool
}

func (h *Hub) coreState(id string) *coreSettingsState {
	st := h.coreSettings[id]
	if st == nil {
		st = &coreSettingsState{}
		h.coreSettings[id] = st
	}
	return st
}

func (h *Hub) coreSettingsReceived(id string, snap sessionproto.CoreSettings) {
	h.ApplyCoreSettings(id, snap)
	h.migrateLegacyCoreSettings(id)
}

// ApplyCoreSettings 将从目标主机核心读回或写入返回的主机级设置更新到中枢缓存；内容变化时推进 Devices 版本号。主线程调用。
func (h *Hub) ApplyCoreSettings(id string, snap sessionproto.CoreSettings) {
	snap.DefaultHarness = sessionproto.NormalizeHarness(snap.DefaultHarness)
	st := h.coreState(id)
	changed := !st.ready || st.snap != snap
	st.snap = snap
	st.ready = true
	if changed {
		h.revs.Devices++
	}
}

// CommitCoreSettings 在向目标主机核心写入或确认最新核心设置后，清理本地旧版残留键并更新中枢缓存。主线程调用。
func (h *Hub) CommitCoreSettings(id string, snap sessionproto.CoreSettings) {
	h.ClearLegacyHostSettings(id)
	h.ApplyCoreSettings(id, snap)
}

// RecordAutoCompact 记录最近从目标主机 CLI 配置文件读写到的 autoCompactEnabled 状态。主线程调用。
func (h *Hub) RecordAutoCompact(id string, enabled bool) {
	st := h.coreState(id)
	v := enabled
	st.autoCompact = &v
}

// AutoCompact 返回最近从目标主机读到的 autoCompactEnabled；尚未读取过时返回 nil。主线程调用。
func (h *Hub) AutoCompact(id string) *bool {
	st := h.coreSettings[id]
	if st == nil || st.autoCompact == nil {
		return nil
	}
	v := *st.autoCompact
	return &v
}

// CoreSettings 返回设备 id 的主机核心设置快照以及是否已从目标主机同步过。
// 尚未连上核心时，用默认值叠加本地尚未上迁的旧设置兜底，避免冷启动展示跳变。主线程调用。
func (h *Hub) CoreSettings(id string) (sessionproto.CoreSettings, bool) {
	var remoteCwd, remoteHome string
	if id != settings.Local {
		if i := h.hostIndex(id); i >= 0 {
			remoteCwd = h.hosts[i].DefaultCwd
			remoteHome = h.hosts[i].Home
		}
	}
	return h.coreSettingsFor(id, remoteCwd, remoteHome)
}

func (h *Hub) coreSettingsFor(id, remoteCwd, remoteHome string) (sessionproto.CoreSettings, bool) {
	st := h.coreSettings[id]
	if st != nil && st.ready {
		return st.snap, true
	}
	defaultHarness := ""
	if st != nil {
		defaultHarness = st.snap.DefaultHarness
	}
	fallback := sessionproto.DefaultCoreSettings(defaultHarness)
	legacy := h.legacyHostSettingsFor(id, remoteCwd, remoteHome)
	if legacy.DefaultHarness != nil {
		fallback.DefaultHarness = *legacy.DefaultHarness
		fallback.DefaultHarnessSet = true
	}
	if legacy.AutoTitle != nil {
		fallback.AutoTitle = *legacy.AutoTitle
		fallback.AutoTitleSet = true
	}
	if legacy.AutoCompactPercent != nil {
		fallback.AutoCompactPercent = *legacy.AutoCompactPercent
		fallback.AutoCompactPercentSet = true
	}
	if legacy.DefaultCwd != nil {
		fallback.DefaultCwd = *legacy.DefaultCwd
	}
	return fallback, false
}

// DefaultHarness 返回设备 id 上新对话默认使用的 CLI 工具（真值来自目标主机核心）。
func (h *Hub) DefaultHarness(id string) string {
	cs, _ := h.CoreSettings(id)
	return sessionproto.NormalizeHarness(cs.DefaultHarness)
}

// DefaultCwd 返回设备 id 生效的默认工作目录：优先核心显式设置，空值时回退设备默认目录或家目录。
func (h *Hub) DefaultCwd(id string) string {
	if id == settings.Local {
		cs, _ := h.coreSettingsFor(id, "", "")
		if cs.DefaultCwd != "" {
			return cs.DefaultCwd
		}
		if h.local != nil {
			return h.local.fallbackCwd()
		}
		return "/workspace"
	}
	i := h.hostIndex(id)
	if i < 0 {
		cs, _ := h.coreSettingsFor(id, "", "")
		return cs.DefaultCwd
	}
	x := h.hosts[i]
	cs, _ := h.coreSettingsFor(id, x.DefaultCwd, x.Home)
	return cmp.Or(cs.DefaultCwd, x.Home)
}

// LocalCwd 返回手机本机核心显式设定的默认工作目录；未显式设置时为空串（表示跟随 Linux 环境默认值）。
func (h *Hub) LocalCwd() string {
	cs, _ := h.coreSettingsFor(settings.Local, "", "")
	return cs.DefaultCwd
}

func (h *Hub) decorateHost(x sshlink.Host) sshlink.Host {
	if x.ID == settings.Local {
		cs, _ := h.coreSettingsFor(settings.Local, "", "")
		if cs.DefaultCwd != "" {
			x.DefaultCwd = cs.DefaultCwd
		}
		return x
	}
	cs, _ := h.coreSettingsFor(x.ID, x.DefaultCwd, x.Home)
	x.DefaultCwd = cmp.Or(cs.DefaultCwd, x.Home)
	return x
}

func (h *Hub) legacyHostSettingsFor(id, remoteCwd, remoteHome string) settings.LegacyHostSettings {
	st := h.coreState(id)
	if st.legacyCleared {
		return settings.LegacyHostSettings{}
	}
	if st.legacy != nil {
		return *st.legacy
	}
	l := h.settings.LegacyHostSettings(id, remoteCwd, remoteHome)
	st.legacy = &l
	if !l.HasRawEntries {
		st.legacyCleared = true
	}
	return l
}

// ClearLegacyHostSettings 清理本地 zeta.json 残留的旧版单设备配置（remoteClaude、localCwd 与 remoteHosts[].cwd）。主线程调用。
func (h *Hub) ClearLegacyHostSettings(id string) {
	st := h.coreState(id)
	if st.legacyCleared {
		return
	}
	logSave(h.settings.ClearLegacyHostSettings(id))
	if id != settings.Local {
		if i := h.hostIndex(id); i >= 0 && h.hosts[i].DefaultCwd != "" {
			hosts := slices.Clone(h.hosts)
			hosts[i].DefaultCwd = ""
			logSave(h.setHosts(hosts))
		}
	}
	st.legacyCleared = true
	st.legacy = nil
}

func (h *Hub) migrateLegacyCoreSettings(id string) {
	st := h.coreState(id)
	if st.migrated {
		return
	}
	var remoteCwd, remoteHome string
	if id != settings.Local {
		if i := h.hostIndex(id); i >= 0 {
			remoteCwd = h.hosts[i].DefaultCwd
			remoteHome = h.hosts[i].Home
		}
	}
	legacy := h.legacyHostSettingsFor(id, remoteCwd, remoteHome)
	if !legacy.HasRawEntries {
		return
	}
	st.migrated = true
	if legacy.Empty() {
		h.ClearLegacyHostSettings(id)
		return
	}
	core := h.sessionsCall(id)
	patch := legacy.Patch()
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		snap, err := core.SetSettings(ctx, patch)
		return func() {
			if err != nil {
				if cur := h.coreSettings[id]; cur != nil {
					cur.migrated = false
				}
				log.Printf("zeta: 主机设置没迁到「%s」：%v", h.Name(id), err)
				return
			}
			h.CommitCoreSettings(id, snap)
		}
	})
}

func (l *localDevice) fallbackCwd() string {
	return cmp.Or(l.cfg.DefaultCwd, l.cfg.Home, "/workspace")
}

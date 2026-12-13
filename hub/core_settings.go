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

func (h *Hub) coreSettingsReceived(id string, snap sessionproto.CoreSettings) {
	h.ApplyCoreSettings(id, snap)
	h.migrateLegacyCoreSettings(id)
}

// ApplyCoreSettings 将从目标主机核心读回或写入返回的主机级设置更新到中枢缓存；内容变化时推进 Devices 版本号。主线程调用。
func (h *Hub) ApplyCoreSettings(id string, snap sessionproto.CoreSettings) {
	snap.DefaultHarness = sessionproto.NormalizeHarness(snap.DefaultHarness)
	prev, had := h.coreSettings[id]
	h.coreSettings[id] = snap
	h.coreSettingsReady[id] = true
	delete(h.probeDefaultHarness, id)
	if !had || prev != snap {
		h.revs.Devices++
	}
}

// CoreSettings 返回设备 id 的主机核心设置快照以及是否已从目标主机同步过。
// 尚未连上核心时，用默认值叠加本地尚未上迁的旧设置兜底，避免冷启动展示跳变。主线程调用。
func (h *Hub) CoreSettings(id string) (sessionproto.CoreSettings, bool) {
	if h.coreSettingsReady[id] {
		return h.coreSettings[id], true
	}
	fallback := sessionproto.CoreSettings{
		DefaultHarness: sessionproto.NormalizeHarness(h.probeDefaultHarness[id]),
		AutoTitle:      true,
		IdleMinutes:    sessionproto.DefaultIdleMinutes,
	}
	legacy := h.legacyHostSettings(id)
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
	cs, _ := h.CoreSettings(id)
	if cs.DefaultCwd != "" {
		return cs.DefaultCwd
	}
	if id == settings.Local {
		if h.local != nil {
			return h.local.fallbackCwd()
		}
		return "/workspace"
	}
	if i := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id }); i >= 0 {
		return h.hosts[i].Home
	}
	return ""
}

// LocalCwd 返回手机本机核心显式设定的默认工作目录；未显式设置时为空串（表示跟随 Linux 环境默认值）。
func (h *Hub) LocalCwd() string {
	cs, _ := h.CoreSettings(settings.Local)
	return cs.DefaultCwd
}

func (h *Hub) decorateHost(x sshlink.Host) sshlink.Host {
	x.DefaultCwd = h.DefaultCwd(x.ID)
	return x
}

func (h *Hub) legacyHostSettings(id string) settings.LegacyHostSettings {
	var remoteCwd, remoteHome string
	if id != settings.Local {
		if i := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id }); i >= 0 {
			remoteCwd = h.hosts[i].DefaultCwd
			remoteHome = h.hosts[i].Home
		}
	}
	return h.settings.LegacyHostSettings(id, remoteCwd, remoteHome)
}

// ClearLegacyHostSettings 清理本地 zeta.json 残留的旧版单设备配置（remoteClaude、localCwd 与 remoteHosts[].cwd）。主线程调用。
func (h *Hub) ClearLegacyHostSettings(id string) {
	logSave(h.settings.ClearLegacyHostSettings(id))
	if id != settings.Local {
		if i := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id }); i >= 0 && h.hosts[i].DefaultCwd != "" {
			hosts := slices.Clone(h.hosts)
			hosts[i].DefaultCwd = ""
			logSave(h.setHosts(hosts))
		}
	}
}

func (h *Hub) migrateLegacyCoreSettings(id string) {
	if h.coreSettingsMigrated[id] {
		return
	}
	legacy := h.legacyHostSettings(id)
	if !legacy.HasRawEntries {
		return
	}
	h.coreSettingsMigrated[id] = true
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
				h.coreSettingsMigrated[id] = false
				log.Printf("zeta: 主机设置没迁到「%s」：%v", h.Name(id), err)
				return
			}
			h.ClearLegacyHostSettings(id)
			h.ApplyCoreSettings(id, snap)
		}
	})
}

func (l *localDevice) fallbackCwd() string {
	return cmp.Or(l.cfg.DefaultCwd, l.cfg.Home, "/workspace")
}

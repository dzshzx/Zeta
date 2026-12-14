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
	snap               sessionproto.CoreSettings
	nextVersion        uint64
	version            uint64
	lastWrite          uint64
	ready              bool
	migrated           bool
	legacyCleared      bool
	legacy             *settings.LegacyHostSettings
	autoCompact        *bool
	autoCompactVersion uint64
}

func (h *Hub) coreState(id string) *coreSettingsState {
	st := h.coreSettings[id]
	if st == nil {
		st = &coreSettingsState{}
		h.coreSettings[id] = st
	}
	return st
}

// CoreSettingsBinding 将异步请求绑定到当前连接目标，避免主机改址后旧回包写入新目标。
type CoreSettingsBinding struct {
	h     *Hub
	id    string
	state *coreSettingsState
}

func (s *coreSettingsState) reserveVersion() uint64 {
	s.nextVersion++
	return s.nextVersion
}

func (h *Hub) BindCoreSettings(id string) CoreSettingsBinding {
	return CoreSettingsBinding{h: h, id: id, state: h.coreState(id)}
}

func (b CoreSettingsBinding) Valid() bool {
	return b.h != nil && b.h.coreSettings[b.id] == b.state
}

func (b CoreSettingsBinding) Current() (sessionproto.CoreSettings, bool) {
	if !b.Valid() {
		return sessionproto.CoreSettings{}, false
	}
	return b.h.CoreSettings(b.id)
}

// FinishCoreSettings 在主线程合并读取结果。连接目标已换时返回 false。
type FinishCoreSettings func(sessionproto.CoreSettings) (sessionproto.CoreSettings, bool)

// BeginRead 按发起顺序给读取编号。期间收到的设置推送、写入回执或后发读取优先。
func (b CoreSettingsBinding) BeginRead() FinishCoreSettings {
	if b.h == nil {
		return func(s sessionproto.CoreSettings) (sessionproto.CoreSettings, bool) { return s, true }
	}
	version := b.state.reserveVersion()
	return func(s sessionproto.CoreSettings) (sessionproto.CoreSettings, bool) {
		if b.h.coreSettings[b.id] == b.state && b.state.version < version {
			b.h.applyCoreSettings(b.state, s, version)
			b.h.migrateLegacyCoreSettings(b.id)
		}
		return b.Current()
	}
}

// BeginWrite 与观测到的推送或其他写入冲突时，再向核心核实一次。
// 期间到达的普通读取不能撤销已经成功的写入。
func (b CoreSettingsBinding) BeginWrite() FinishCoreSettings {
	if b.h == nil {
		return b.BeginRead()
	}
	last := b.state.lastWrite
	return func(s sessionproto.CoreSettings) (sessionproto.CoreSettings, bool) {
		if b.h.coreSettings[b.id] != b.state {
			return sessionproto.CoreSettings{}, false
		}
		if b.state.lastWrite == last {
			b.h.ReceiveCoreSettings(b.id, s)
		} else if b.state.snap != s {
			finish := b.BeginRead()
			core := b.h.sessionsCall(b.id)
			b.h.background(sessionsTimeout, func(ctx context.Context) func() {
				snap, err := core.Settings(ctx)
				if err != nil {
					return nil
				}
				return func() { finish(snap) }
			})
		}
		return b.Current()
	}
}

// ReceiveCoreSettings 应用从目标主机核心读回、写入返回或实时推送的最新核心设置，并在本地仍有未迁移旧键时以 if_unset 异步补迁。主线程调用。
func (h *Hub) ReceiveCoreSettings(id string, snap sessionproto.CoreSettings) {
	h.ApplyCoreSettings(id, snap)
	h.migrateLegacyCoreSettings(id)
}

// ApplyCoreSettings 将从目标主机核心读回或写入返回的主机级设置更新到中枢缓存；内容变化时推进 Devices 版本号。主线程调用。
func (h *Hub) ApplyCoreSettings(id string, snap sessionproto.CoreSettings) {
	st := h.coreState(id)
	st.lastWrite = st.reserveVersion()
	h.applyCoreSettings(st, snap, st.lastWrite)
}

func (h *Hub) applyCoreSettings(st *coreSettingsState, snap sessionproto.CoreSettings, version uint64) {
	snap.DefaultHarness = sessionproto.NormalizeHarness(snap.DefaultHarness)
	changed := !st.ready || st.snap != snap
	st.snap = snap
	st.version = version
	st.ready = true
	if changed {
		h.revs.Devices++
	}
}

// BeginAutoCompactRead 给 CLI 开关的读取单独编号。核心设置和 CLI 配置可以先后收到。
func (b CoreSettingsBinding) BeginAutoCompactRead() func(*bool) *bool {
	version := b.state.reserveVersion()
	return func(enabled *bool) *bool {
		if !b.Valid() {
			return nil
		}
		if b.state.autoCompactVersion >= version {
			return b.h.AutoCompact(b.id)
		}
		b.state.autoCompactVersion = version
		b.state.autoCompact = new(enabled == nil || *enabled)
		return enabled
	}
}

// RecordAutoCompact 记录最近从目标主机 CLI 配置文件读写到的 autoCompactEnabled 状态。主线程调用。
func (h *Hub) RecordAutoCompact(id string, enabled bool) {
	st := h.coreState(id)
	st.autoCompactVersion = st.reserveVersion()
	st.autoCompact = &enabled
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
	return h.coreSettingsFor(id, nil)
}

func (h *Hub) coreSettingsFor(id string, host *sshlink.Host) (sessionproto.CoreSettings, bool) {
	st := h.coreSettings[id]
	if st != nil && st.ready {
		return st.snap, true
	}
	defaultHarness := ""
	if st != nil {
		defaultHarness = st.snap.DefaultHarness
	}
	fallback := sessionproto.DefaultCoreSettings(defaultHarness)
	legacy := h.legacyHostSettingsFor(id, host)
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
		cs, _ := h.CoreSettings(id)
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
		cs, _ := h.CoreSettings(id)
		return cs.DefaultCwd
	}
	x := h.hosts[i]
	cs, _ := h.coreSettingsFor(id, &x)
	return cmp.Or(cs.DefaultCwd, x.Home)
}

// LocalCwd 返回手机本机核心显式设定的默认工作目录；未显式设置时为空串（表示跟随 Linux 环境默认值）。
func (h *Hub) LocalCwd() string {
	cs, _ := h.CoreSettings(settings.Local)
	return cs.DefaultCwd
}

func (h *Hub) decorateHost(x sshlink.Host) sshlink.Host {
	if x.ID == settings.Local {
		cs, _ := h.CoreSettings(settings.Local)
		if cs.DefaultCwd != "" {
			x.DefaultCwd = cs.DefaultCwd
		}
		return x
	}
	cs, _ := h.coreSettingsFor(x.ID, &x)
	x.DefaultCwd = cmp.Or(cs.DefaultCwd, x.Home)
	return x
}

func (h *Hub) legacyHostSettingsFor(id string, host *sshlink.Host) settings.LegacyHostSettings {
	st := h.coreState(id)
	if st.legacyCleared {
		return settings.LegacyHostSettings{}
	}
	if st.legacy != nil {
		return *st.legacy
	}
	if host == nil && id != settings.Local {
		if i := h.hostIndex(id); i >= 0 {
			host = &h.hosts[i]
		}
	}
	var remoteCwd, remoteHome string
	if host != nil {
		remoteCwd, remoteHome = host.DefaultCwd, host.Home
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
	legacy := h.legacyHostSettingsFor(id, nil)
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
	finishWrite := h.BindCoreSettings(id).BeginWrite()
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		snap, err := core.SetSettings(ctx, patch)
		return func() {
			if h.coreSettings[id] != st {
				return
			}
			if err != nil {
				st.migrated = false
				log.Printf("zeta: 主机设置没迁到「%s」：%v", h.Name(id), err)
				return
			}
			h.ClearLegacyHostSettings(id)
			finishWrite(snap)
		}
	})
}

func (l *localDevice) fallbackCwd() string {
	return cmp.Or(l.cfg.DefaultCwd, l.cfg.Home, "/workspace")
}

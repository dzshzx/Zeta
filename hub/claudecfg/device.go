// Package claudecfg 是客户端本地存的每台设备上 Claude Code 的设置：Zeta 在那台起的对话的自动压缩、压缩时机和自动标题。
// 存在那台主机上的 Claude Code 配置（config.*）和闲置超时（system.idle）经 helper/coreapi 读写，不在这里。
package claudecfg

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 客户端调用远端配置与 CLI 慢操作时的共享超时，供移动端转发（hub/mobile）与桌面端配置页（windows/internal/ui/claudecfg）共用。
const (
	// SlowCallTimeout 是连 MCP 服务器、装卸插件等配置类慢请求的超时。
	SlowCallTimeout = 3 * time.Minute
	// CLIActionTimeout 是安装或更新 CLI（claude/agy install、update）的超时（核心端自身上限 5 分钟）。
	CLIActionTimeout = 6 * time.Minute
)

// 用到的键：各台设备设过的项存在 remoteClaude（「设备编号/项=值」的集合）；未设过时使用默认值：
// autoCompact（默认 true）、autoCompactPercent（0，表示使用工具默认点）、autoTitle（默认 true）。
const (
	prefRemoteClaude   = "remoteClaude"
	prefAutoCompact    = "autoCompact"
	prefCompactPercent = "autoCompactPercent"
	prefAutoTitle      = "autoTitle"
	prefDefaultHarness = "defaultHarness"
	// 压缩时机明确设成 Claude Code 自己的默认点时存的值
	compactDefaultPoint = "default"
)

// CompactPercents 是压缩时机可选的几档（有效窗口的百分比）。
var CompactPercents = []int{50, 60, 70, 80, 90}

// CompactWindows 是有效上下文窗口可选的几档（token 数）。
var CompactWindows = []int64{200_000, 300_000, 400_000, 500_000, 600_000, 800_000, 1_000_000}

// AutoCompactLimits 是自动压缩 token 上限可选的几档（token 数）。
var AutoCompactLimits = []int64{100_000, 150_000, 200_000, 300_000, 400_000, 500_000}

// IdleChoices 是闲置自动结束时长可选的几档（分钟，0 为不自动结束）。
var IdleChoices = []int{5, 10, 30, 60, 120, 0}

// Device 是一台远程设备上 Zeta 起的对话的自动压缩、压缩时机和自动标题，各台各设各的。只影响 Zeta 在那台上起的 Claude Code
// 进程（起进程时带上），不改 Claude Code 自己的配置；已经在跑的对话下次起进程时生效。
type Device struct {
	prefs   *settings.Store
	backend string
}

// DeviceSettings 是设备 backend（远程设备的编号）的这几项。
func DeviceSettings(p *settings.Store, backend string) Device { return Device{p, backend} }

func (d Device) remote() map[string]string {
	return parseRemote(d.prefs.StringsOr(prefRemoteClaude, nil))
}

func parseRemote(entries []string) map[string]string {
	m := map[string]string{}
	for _, entry := range entries {
		if k, v, ok := strings.Cut(entry, "="); ok {
			m[k] = v
		}
	}
	return m
}

func (d Device) get(item string) (string, bool) {
	v, ok := d.remote()[d.backend+"/"+item]
	return v, ok
}

// store 改这台设备的一项：所有设备的各项都存在同一个集合里，读改写在设置文件的锁里一次做完，
// 不同线程同时改不同项时不会互相盖掉。
func (d Device) store(item, value string) error {
	return d.prefs.UpdateStrings(prefRemoteClaude, func(entries []string) []string {
		m := parseRemote(entries)
		m[d.backend+"/"+item] = value
		set := make([]string, 0, len(m))
		for _, k := range slices.Sorted(maps.Keys(m)) {
			set = append(set, k+"="+m[k])
		}
		return set
	})
}

func (d Device) boolean(item string, def bool) bool {
	switch v, _ := d.get(item); v {
	case "true":
		return true
	case "false":
		return false
	}
	return def
}

// AutoCompact：让 Claude Code 自动压缩上下文。
func (d Device) AutoCompact() bool { return d.boolean(prefAutoCompact, true) }

// HasAutoCompact 返回这台设备是否显式保存过自动压缩开关。
func (d Device) HasAutoCompact() bool {
	v, ok := d.get(prefAutoCompact)
	return ok && (v == "true" || v == "false")
}

// SetAutoCompact 打开或关掉自动压缩。
func (d Device) SetAutoCompact(on bool) error {
	return d.store(prefAutoCompact, strconv.FormatBool(on))
}

// EffectiveAutoCompact 结合远端 settings.json 的 autoCompactEnabled 计算生效值：
// 远端显式设置了 autoCompactEnabled 时优先以其为准（避免与终端 claude 脱节），否则沿用设备本地偏好。
func (d Device) EffectiveAutoCompact(settingsAutoCompact *bool) bool {
	if settingsAutoCompact != nil {
		return *settingsAutoCompact
	}
	return d.AutoCompact()
}

// SyncAutoCompactFromDefaults 将远端 settings.json 中的 autoCompactEnabled 同步到本地设备配置。
// 远端未显式设置（nil）时不动本地配置。
func (d Device) SyncAutoCompactFromDefaults(settingsAutoCompact *bool) error {
	if settingsAutoCompact == nil {
		return nil
	}
	if d.HasAutoCompact() && d.AutoCompact() == *settingsAutoCompact {
		return nil
	}
	return d.SetAutoCompact(*settingsAutoCompact)
}

// SetAutoCompactWithSync 修改自动压缩开关，并通过 syncFn 同步写回远端 settings.json 的 autoCompactEnabled。
// syncFn 失败时不改写本地配置，保持两边一致。
func (d Device) SetAutoCompactWithSync(on bool, syncFn func(bool) error) error {
	if syncFn != nil {
		if err := syncFn(on); err != nil {
			return err
		}
	}
	return d.SetAutoCompact(on)
}

// CompactPercent 是自动压缩的触发点（有效窗口的百分比）；0 是 Claude Code 自己的（快满时）。
func (d Device) CompactPercent() int {
	if v, ok := d.get(prefCompactPercent); ok {
		if p, err := strconv.Atoi(v); err == nil && p >= 1 && p <= 100 {
			return p
		}
	}
	return 0
}

// SetCompactPercent 设压缩时机；0 是 Claude Code 自己的。
func (d Device) SetCompactPercent(p int) error {
	if p == 0 {
		return d.store(prefCompactPercent, compactDefaultPoint)
	}
	return d.store(prefCompactPercent, strconv.Itoa(p))
}

// AutoTitle：新对话第一轮回答后由 Claude Code 用它的快速模型起个简短标题；改过名的不动。
func (d Device) AutoTitle() bool { return d.boolean(prefAutoTitle, true) }

// SetAutoTitle 打开或关掉自动标题。
func (d Device) SetAutoTitle(on bool) error { return d.store(prefAutoTitle, strconv.FormatBool(on)) }

// DefaultHarness 是这台设备上新对话默认用的 CLI 工具（"claude" 或 "agy"，没设过时是 "claude"）。
func (d Device) DefaultHarness() string {
	v, _ := d.get(prefDefaultHarness)
	return sessionproto.NormalizeHarness(v)
}

// HasDefaultHarness 返回这台设备是否已显式保存过默认 CLI 工具。
func (d Device) HasDefaultHarness() bool {
	v, ok := d.get(prefDefaultHarness)
	return ok && strings.TrimSpace(v) != ""
}

// SetDefaultHarness 设这台设备上新对话默认用的 CLI 工具（"claude" 或 "agy"）。
func (d Device) SetDefaultHarness(h string) error {
	return d.store(prefDefaultHarness, sessionproto.NormalizeHarness(h))
}

// CompactEnv 返回起进程时要下发的自动压缩环境变量和百分比；工具没有自动压缩（supported 为假，见工具描述的 auto_compact）时是 nil, 0。
func (d Device) CompactEnv(supported bool) (map[string]string, int) {
	if !supported {
		return nil, 0
	}
	switch p := d.CompactPercent(); {
	case !d.AutoCompact():
		return map[string]string{"DISABLE_AUTO_COMPACT": "1"}, 0
	case p > 0:
		return map[string]string{"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE": strconv.Itoa(p)}, p
	}
	return nil, 0
}

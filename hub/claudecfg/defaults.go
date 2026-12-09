package claudecfg

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
)

var (
	defaultsRetryDelays = []time.Duration{300 * time.Millisecond, 800 * time.Millisecond}
	defaultsRetryWait   = waitRetry
)

func waitRetry(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func shouldRetryDefaults(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil || errors.Is(err, coreapi.ErrNoResult) {
		return false
	}
	var replyErr *hostlink.ReplyError
	if errors.As(err, &replyErr) {
		return false
	}
	var changed *sshlink.HostKeyChangedError
	if errors.As(err, &changed) {
		return false
	}
	return !errors.Is(err, sshlink.ErrPassphraseMissing)
}

// LocalSettings 是客户端本地存的每台设备的自动压缩、压缩时机、自动标题、默认工作目录与跨端共用的预设选项档位。
type LocalSettings struct {
	AutoCompact       bool    `json:"autoCompact"`
	CompactPercent    int     `json:"compactPercent"` // 0 是工具自带默认点（接近上限时）
	CompactPercents   []int   `json:"compactPercents"`
	CompactWindows    []int64 `json:"compactWindows,omitempty"`
	AutoCompactLimits []int64 `json:"autoCompactLimits,omitempty"`
	IdleChoices       []int   `json:"idleChoices,omitempty"`
	AutoTitle         bool    `json:"autoTitle"`
	Cwd               string  `json:"cwd"`
}

// LocalPatch 是修改设备本地偏好的局部参数；nil 字段不改。
type LocalPatch struct {
	AutoCompact    *bool `json:"autoCompact,omitempty"`
	CompactPercent *int  `json:"compactPercent,omitempty"`
	AutoTitle      *bool `json:"autoTitle,omitempty"`
}

// DeviceDefaults 是合并后的设备默认配置视图：包含远端 defaults、同步后的本地偏好与统一投影的默认思考强度配置。
type DeviceDefaults struct {
	Defaults coreapi.Defaults `json:"defaults"`
	Local    LocalSettings    `json:"local"`
	Effort   EffortConfig     `json:"effort"`
}

// ReadLocal 读取设备 dev 的本地偏好快照。
func ReadLocal(dev Device, cwd string) LocalSettings {
	return LocalSettings{
		AutoCompact:       dev.AutoCompact(),
		CompactPercent:    dev.CompactPercent(),
		CompactPercents:   slices.Clone(CompactPercents),
		CompactWindows:    slices.Clone(CompactWindows),
		AutoCompactLimits: slices.Clone(AutoCompactLimits),
		IdleChoices:       slices.Clone(IdleChoices),
		AutoTitle:         dev.AutoTitle(),
		Cwd:               cwd,
	}
}

// ReadDefaults 读取远端 defaults，遇瞬态错误按退避重试（不重试服务端明确拒绝、主机公钥变更、密钥缺口令及上下文取消），
// 将远端显式设置的 autoCompactEnabled 同步到本地设备配置，并返回合并后的远端与本地配置视图。
func ReadDefaults(ctx context.Context, core *coreapi.Client, dev Device, cwd string) (DeviceDefaults, error) {
	var (
		d   coreapi.Defaults
		err error
	)
	for attempt := 0; ; attempt++ {
		d, err = core.Defaults(ctx)
		if err == nil {
			break
		}
		if attempt >= len(defaultsRetryDelays) || !shouldRetryDefaults(ctx, err) {
			return DeviceDefaults{}, err
		}
		if !defaultsRetryWait(ctx, defaultsRetryDelays[attempt]) {
			if ctx.Err() != nil {
				return DeviceDefaults{}, ctx.Err()
			}
			return DeviceDefaults{}, err
		}
	}
	if d.AutoCompactEnabled != nil {
		_ = dev.SyncAutoCompactFromDefaults(d.AutoCompactEnabled)
	}
	local := ReadLocal(dev, cwd)
	local.AutoCompact = dev.EffectiveAutoCompact(d.AutoCompactEnabled)
	return DeviceDefaults{Defaults: d, Local: local}, nil
}

// SetLocal 修改设备本地偏好；当改动 autoCompact 且工具支持自动压缩且远端可用时，
// 先同步写远端 settings.json 的 autoCompactEnabled，成功后再保存到本地，失败时两边都不改。
func SetLocal(
	ctx context.Context,
	core *coreapi.Client,
	dev Device,
	cwd string,
	supportsAutoCompact bool,
	patch LocalPatch,
) (LocalSettings, error) {
	if patch.AutoCompact != nil {
		var syncFn func(bool) error
		if supportsAutoCompact && core != nil {
			syncFn = func(on bool) error {
				_, err := core.SetAutoCompactEnabled(ctx, on)
				return err
			}
		}
		if err := dev.SetAutoCompactWithSync(*patch.AutoCompact, syncFn); err != nil {
			return LocalSettings{}, err
		}
	}
	if patch.CompactPercent != nil {
		if err := dev.SetCompactPercent(*patch.CompactPercent); err != nil {
			return LocalSettings{}, err
		}
	}
	if patch.AutoTitle != nil {
		if err := dev.SetAutoTitle(*patch.AutoTitle); err != nil {
			return LocalSettings{}, err
		}
	}
	return ReadLocal(dev, cwd), nil
}

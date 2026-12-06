package claudecfg

import (
	"context"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// LocalSettings 是客户端本地存的每台设备的自动压缩、压缩时机、自动标题与默认工作目录。
type LocalSettings struct {
	AutoCompact     bool   `json:"autoCompact"`
	CompactPercent  int    `json:"compactPercent"` // 0 是工具自带默认点（接近上限时）
	CompactPercents []int  `json:"compactPercents"`
	AutoTitle       bool   `json:"autoTitle"`
	Cwd             string `json:"cwd"`
}

// LocalPatch 是修改设备本地偏好的局部参数；nil 字段不改。
type LocalPatch struct {
	AutoCompact    *bool `json:"autoCompact,omitempty"`
	CompactPercent *int  `json:"compactPercent,omitempty"`
	AutoTitle      *bool `json:"autoTitle,omitempty"`
}

// DeviceDefaults 是合并后的设备默认配置视图：包含远端 defaults 与同步后的本地偏好。
type DeviceDefaults struct {
	Defaults coreapi.Defaults `json:"defaults"`
	Local    LocalSettings    `json:"local"`
}

// ReadLocal 读取设备 dev 的本地偏好快照。
func ReadLocal(dev Device, cwd string) LocalSettings {
	return LocalSettings{
		AutoCompact:     dev.AutoCompact(),
		CompactPercent:  dev.CompactPercent(),
		CompactPercents: CompactPercents,
		AutoTitle:       dev.AutoTitle(),
		Cwd:             cwd,
	}
}

// ReadDefaults 读取远端 defaults，将远端显式设置的 autoCompactEnabled 同步到本地设备配置，
// 并返回合并后的远端与本地配置视图。
func ReadDefaults(ctx context.Context, core *coreapi.Client, dev Device, cwd string) (DeviceDefaults, error) {
	d, err := core.Defaults(ctx)
	if err != nil {
		return DeviceDefaults{}, err
	}
	if d.AutoCompactEnabled != nil {
		_ = dev.SyncAutoCompactFromDefaults(d.AutoCompactEnabled)
	}
	local := ReadLocal(dev, cwd)
	local.AutoCompact = dev.EffectiveAutoCompact(d.AutoCompactEnabled)
	return DeviceDefaults{Defaults: d, Local: local}, nil
}

// SetLocal 修改设备本地偏好；当改动 autoCompact 且工具支持自动压缩且远端可用时，
// 先同步写远端 settings.json 的 autoCompactEnabled，成功后再落盘本地，失败时两边都不改。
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

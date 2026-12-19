package claudecfg

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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

// LocalSettings 是单台主机上与工具配置页共同展示的核心设置视图及跨端预设档位（真值来自目标主机核心与 CLI 原生配置）。
type LocalSettings struct {
	AutoCompact     bool    `json:"autoCompact"`
	CompactPercent  int     `json:"compactPercent"` // 0 是工具自带默认点（接近上限时）
	CompactPercents []int   `json:"compactPercents"`
	CompactWindows  []int64 `json:"compactWindows,omitempty"`
	IdleChoices     []int   `json:"idleChoices,omitempty"`
	AutoTitle       bool    `json:"autoTitle"`
	Cwd             string  `json:"cwd"`
}

// LocalPatch 是修改主机核心设置与自动压缩开关的局部参数；nil 字段不改。
type LocalPatch struct {
	AutoCompact    *bool `json:"autoCompact,omitempty"`
	CompactPercent *int  `json:"compactPercent,omitempty"`
	AutoTitle      *bool `json:"autoTitle,omitempty"`
}

// EffortPatch 是改一档默认思考强度：Model 是完整模型 ID，空是「其他模型」共用的那一档；Level 空是清回工具默认。
type EffortPatch struct {
	Model string `json:"model"`
	Level string `json:"level"`
}

// FieldPatch 是改 HarnessInfo.PermissionFields 里的一项。
type FieldPatch struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// DefaultsPatch 是改一项新对话默认配置，一次只许带一个字段：每个字段在目标主机上各是一次写盘，合并提交时说不清哪项没写成。
type DefaultsPatch struct {
	Model            *string      `json:"model,omitempty"`
	Effort           *EffortPatch `json:"effort,omitempty"`
	Speed            *string      `json:"speed,omitempty"`
	PermissionMode   *string      `json:"permissionMode,omitempty"`
	PermissionField  *FieldPatch  `json:"permissionField,omitempty"`
	ToolPermission   *string      `json:"toolPermission,omitempty"`
	CompactWindow    *int64       `json:"compactWindow,omitempty"`
	AutoCompactLimit *int         `json:"autoCompactLimit,omitempty"`
	AutoCompactScope *string      `json:"autoCompactScope,omitempty"`
}

var errDefaultsPatch = errors.New("defaults patch must change exactly one field")

// ApplyDefaults 把 patch 写到目标主机，返回写后的整份默认配置。
func ApplyDefaults(ctx context.Context, core *coreapi.Client, patch DefaultsPatch) (coreapi.Defaults, error) {
	var writes []func() (coreapi.Defaults, error)
	add := func(set bool, write func() (coreapi.Defaults, error)) {
		if set {
			writes = append(writes, write)
		}
	}
	add(patch.Model != nil, func() (coreapi.Defaults, error) { return core.SetDefaultModel(ctx, *patch.Model) })
	add(patch.Effort != nil, func() (coreapi.Defaults, error) {
		return core.SetDefaultEffort(ctx, patch.Effort.Model, patch.Effort.Level)
	})
	add(patch.Speed != nil, func() (coreapi.Defaults, error) { return core.SetDefaultSpeed(ctx, *patch.Speed) })
	add(patch.PermissionMode != nil, func() (coreapi.Defaults, error) {
		return core.SetDefaultPermissionMode(ctx, *patch.PermissionMode)
	})
	add(patch.PermissionField != nil, func() (coreapi.Defaults, error) {
		return core.SetPermissionField(ctx, patch.PermissionField.Key, patch.PermissionField.Value)
	})
	add(patch.ToolPermission != nil, func() (coreapi.Defaults, error) {
		return core.SetDefaultToolPermission(ctx, *patch.ToolPermission)
	})
	add(patch.CompactWindow != nil, func() (coreapi.Defaults, error) { return core.SetCompactWindow(ctx, *patch.CompactWindow) })
	add(patch.AutoCompactLimit != nil, func() (coreapi.Defaults, error) {
		return core.SetAutoCompactLimit(ctx, *patch.AutoCompactLimit)
	})
	add(patch.AutoCompactScope != nil, func() (coreapi.Defaults, error) {
		return core.SetAutoCompactScope(ctx, *patch.AutoCompactScope)
	})
	if len(writes) != 1 {
		return coreapi.Defaults{}, errDefaultsPatch
	}
	return writes[0]()
}

// DeviceDefaults 是合并后的设备默认配置视图：包含远端 defaults、核心设置投影与默认思考强度配置。
type DeviceDefaults struct {
	Defaults     coreapi.Defaults          `json:"defaults"`
	Local        LocalSettings             `json:"local"`
	CoreSettings sessionproto.CoreSettings `json:"-"`
	Effort       EffortConfig              `json:"effort"`
}

// ProjectLocal 将核心设置快照、自动压缩开关与生效工作目录投影为 LocalSettings 视图。
func ProjectLocal(cs sessionproto.CoreSettings, autoCompactEnabled *bool, fallbackCwd string) LocalSettings {
	autoCompact := true
	if autoCompactEnabled != nil {
		autoCompact = *autoCompactEnabled
	}
	return LocalSettings{
		AutoCompact:     autoCompact,
		CompactPercent:  cs.AutoCompactPercent,
		CompactPercents: slices.Clone(CompactPercents),
		CompactWindows:  slices.Clone(CompactWindows),
		IdleChoices:     slices.Clone(IdleChoices),
		AutoTitle:       cs.AutoTitle,
		Cwd:             cmp.Or(cs.DefaultCwd, fallbackCwd),
	}
}

// ReadDefaults 并发读取远端 CLI defaults 与核心 settings，遇瞬态错误按退避仅重试未成功一侧。
func ReadDefaults(ctx context.Context, core *coreapi.Client, fallbackCwd string) (DeviceDefaults, error) {
	var (
		d     coreapi.Defaults
		cs    sessionproto.CoreSettings
		gotD  bool
		gotCS bool
	)
	for attempt := 0; ; attempt++ {
		var (
			dErr, csErr error
			wg          sync.WaitGroup
		)
		if !gotD {
			wg.Go(func() {
				res, err := core.Defaults(ctx)
				if err == nil {
					d = res
					gotD = true
				} else {
					dErr = err
				}
			})
		}
		if !gotCS {
			wg.Go(func() {
				res, err := core.Settings(ctx)
				if err == nil {
					cs = res
					gotCS = true
				} else {
					csErr = err
				}
			})
		}
		wg.Wait()
		err := cmp.Or(dErr, csErr)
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
	return DeviceDefaults{
		Defaults:     d,
		Local:        ProjectLocal(cs, d.AutoCompactEnabled, fallbackCwd),
		CoreSettings: cs,
	}, nil
}

// ApplyPatch 只写请求指定的配置。两个文件独立生效，部分失败时也返回写成功的部分。
func ApplyPatch(ctx context.Context, core *coreapi.Client, patch LocalPatch) (*bool, *sessionproto.CoreSettings, error) {
	var (
		enabled              *bool
		settings             *sessionproto.CoreSettings
		autoErr, settingsErr error
		wg                   sync.WaitGroup
	)
	if patch.AutoCompact != nil {
		wg.Go(func() {
			d, err := core.SetAutoCompactEnabled(ctx, *patch.AutoCompact)
			if err != nil {
				autoErr = err
				return
			}
			enabled = cmp.Or(d.AutoCompactEnabled, patch.AutoCompact)
		})
	}
	if patch.CompactPercent != nil || patch.AutoTitle != nil {
		wg.Go(func() {
			cs, err := core.SetSettings(ctx, sessionproto.CoreSettingsPatch{
				AutoCompactPercent: patch.CompactPercent,
				AutoTitle:          patch.AutoTitle,
			})
			if err != nil {
				settingsErr = err
				return
			}
			settings = &cs
		})
	}
	wg.Wait()
	return enabled, settings, cmp.Or(autoErr, settingsErr)
}

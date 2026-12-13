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
	AutoCompact       bool    `json:"autoCompact"`
	CompactPercent    int     `json:"compactPercent"` // 0 是工具自带默认点（接近上限时）
	CompactPercents   []int   `json:"compactPercents"`
	CompactWindows    []int64 `json:"compactWindows,omitempty"`
	AutoCompactLimits []int64 `json:"autoCompactLimits,omitempty"`
	IdleChoices       []int   `json:"idleChoices,omitempty"`
	AutoTitle         bool    `json:"autoTitle"`
	Cwd               string  `json:"cwd"`
}

// LocalPatch 是修改主机核心设置与自动压缩开关的局部参数；nil 字段不改。
type LocalPatch struct {
	AutoCompact    *bool `json:"autoCompact,omitempty"`
	CompactPercent *int  `json:"compactPercent,omitempty"`
	AutoTitle      *bool `json:"autoTitle,omitempty"`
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
		AutoCompact:       autoCompact,
		CompactPercent:    cs.AutoCompactPercent,
		CompactPercents:   slices.Clone(CompactPercents),
		CompactWindows:    slices.Clone(CompactWindows),
		AutoCompactLimits: slices.Clone(AutoCompactLimits),
		IdleChoices:       slices.Clone(IdleChoices),
		AutoTitle:         cs.AutoTitle,
		Cwd:               cmp.Or(cs.DefaultCwd, fallbackCwd),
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

// ApplyPatch 将局部修改并发写入目标主机：autoCompact 写远端 CLI settings.json，compactPercent 与 autoTitle 写核心 settings.json。
// fallbackAutoCompact 为已知的自动压缩开关状态，供不支持 AutoCompact 的工具或仅读 defaults 失败时兜底，避免将已关闭的开关误重置为 true。
func ApplyPatch(
	ctx context.Context,
	core *coreapi.Client,
	fallbackCwd string,
	supportsAutoCompact bool,
	fallbackAutoCompact *bool,
	patch LocalPatch,
) (LocalSettings, sessionproto.CoreSettings, error) {
	autoCompactEnabled := fallbackAutoCompact
	var (
		autoErr error
		cs      sessionproto.CoreSettings
		csErr   error
		wg      sync.WaitGroup
	)
	if supportsAutoCompact {
		wg.Go(func() {
			if patch.AutoCompact != nil {
				d, err := core.SetAutoCompactEnabled(ctx, *patch.AutoCompact)
				if err != nil {
					autoErr = err
					return
				}
				if d.AutoCompactEnabled != nil {
					autoCompactEnabled = d.AutoCompactEnabled
				} else {
					v := *patch.AutoCompact
					autoCompactEnabled = &v
				}
				return
			}
			if d, err := core.Defaults(ctx); err == nil {
				if d.AutoCompactEnabled != nil {
					autoCompactEnabled = d.AutoCompactEnabled
				} else {
					t := true
					autoCompactEnabled = &t
				}
			}
		})
	}
	wg.Go(func() {
		if patch.CompactPercent != nil || patch.AutoTitle != nil {
			cs, csErr = core.SetSettings(ctx, sessionproto.CoreSettingsPatch{
				AutoCompactPercent: patch.CompactPercent,
				AutoTitle:          patch.AutoTitle,
			})
		} else {
			cs, csErr = core.Settings(ctx)
		}
	})
	wg.Wait()
	if autoErr != nil {
		return LocalSettings{}, sessionproto.CoreSettings{}, autoErr
	}
	if csErr != nil {
		return LocalSettings{}, sessionproto.CoreSettings{}, csErr
	}
	return ProjectLocal(cs, autoCompactEnabled, fallbackCwd), cs, nil
}

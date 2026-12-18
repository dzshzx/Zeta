package claudecfg

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

// 新对话的默认值：settings.json 里 Claude Code 的 /model、/effort 存为默认时写的那几项（2.1.329，用户级，所有项目生效）。
// 对话里“只用于这个会话”的不写文件。

// Defaults 是一台设备上新对话的默认值。
type Defaults struct {
	Model              string        `json:"model"`                        // model；空是没设，用 Claude Code 内置的默认模型
	PermissionMode     string        `json:"permissionMode"`               // permissions.defaultMode；空是没设（逐项确认）。agy 是 agentMode 对应的四种之一
	Efforts            []ModelEffort `json:"efforts"`                      // modelSettings.<模型>.effortLevel，按文件里的顺序
	Effort             string        `json:"effort"`                       // 顶层的 effortLevel：模型没有单独设时用它
	CompactWindow      int64         `json:"compactWindow"`                // 上下文窗口（token 数；Claude Code 为 autoCompactWindow，Codex 为 model_context_window）；0 是没设，按模型本身的窗口
	AutoCompactEnabled *bool         `json:"autoCompactEnabled,omitempty"` // settings.json 的 autoCompactEnabled；nil 表示未显式设置（默认开启）

	// ToolPermission 只有 agy 有：settings.json 的 toolPermission，没写时是 request-review；是 always-proceed 时各对话的
	// 「本对话全部放行」开着且关不掉
	ToolPermission string `json:"toolPermission,omitempty"`

	// AutoCompactTokenLimit 与 AutoCompactTokenLimitScope 只有 Codex CLI 有：
	// ~/.codex/config.toml 顶层的 model_auto_compact_token_limit 与 model_auto_compact_token_limit_scope。
	AutoCompactTokenLimit      int64  `json:"autoCompactTokenLimit,omitempty"`
	AutoCompactTokenLimitScope string `json:"autoCompactTokenLimitScope,omitempty"`

	// 仅 Codex 使用。比例为 0 时使用默认阈值或外部指定的固定值。
	CompactWindowMin   int64                            `json:"compactWindowMin,omitempty"`
	AutoCompactPercent int                              `json:"autoCompactPercent,omitempty"`
	AutoCompactChoices []sessionproto.AutoCompactChoice `json:"autoCompactChoices,omitempty"`

	// PermissionFields 是 HarnessInfo.PermissionFields 各项现在的值，没设的是 Zeta 用的默认值
	PermissionFields map[string]string `json:"permissionFields,omitempty"`
	// Speed 只有 Codex CLI 有：~/.codex/config.toml 的 service_tier（取值见 sessionproto.SpeedStandard 等），没设时为空
	Speed string `json:"speed,omitempty"`
}

// ModelEffort 是按模型存的一档思考强度。
type ModelEffort struct {
	Model string `json:"model"`
	Level string `json:"level"`
}

// MinCompactWindow 是 Claude Code 肯认的最小上下文窗口（2.1.330 的设置校验），更小的值它当没设。
const MinCompactWindow = 100_000

func readCompactWindow(s *object, key string) int64 {
	if key == "" {
		return 0
	}
	if n, ok := s.vals[key].(json.Number); ok {
		if v, err := strconv.ParseInt(n.String(), 10, 64); err == nil && v >= MinCompactWindow {
			return v
		}
	}
	return 0
}

func defaultsOf(s *object) Defaults {
	d := Defaults{Model: nonBlank(s, "model"), Effort: nonBlank(s, "effortLevel"), Efforts: []ModelEffort{}}
	d.PermissionMode = nonBlank(s.obj("permissions"), "defaultMode")
	if ms := s.obj("modelSettings"); ms != nil {
		for _, m := range ms.keys {
			if level := nonBlank(ms.obj(m), "effortLevel"); level != "" {
				d.Efforts = append(d.Efforts, ModelEffort{m, level})
			}
		}
	}
	d.CompactWindow = readCompactWindow(s, "autoCompactWindow")
	if b, ok := s.vals["autoCompactEnabled"].(bool); ok {
		v := b
		d.AutoCompactEnabled = &v
	}
	return d
}

func (st *Store) localDefaults(ctx context.Context) (Defaults, error) {
	s, err := st.readSettings()
	if err != nil {
		return Defaults{}, err
	}
	return st.spec.defaults.read(ctx, st, s), nil
}

func (st *Store) withEffectiveModel(ctx context.Context, fn func(*Store) (Defaults, error)) (Defaults, error) {
	ops := st.relayOps()
	if ops.WithModelLock != nil {
		if prepare := st.spec.defaults.prepare; prepare != nil {
			st = prepare(ctx, st)
		}
		var result Defaults
		err := ops.WithModelLock(func() error {
			var err error
			result, err = st.withRelaySnapshot(ctx, ops, fn)
			return err
		})
		return result, err
	}
	return st.withRelaySnapshot(ctx, ops, fn)
}

func (st *Store) withRelaySnapshot(ctx context.Context, ops RelayOps, fn func(*Store) (Defaults, error)) (Defaults, error) {
	var model string
	if ops.DefaultModel != nil {
		var err error
		model, err = ops.DefaultModel(ctx)
		if err != nil {
			return Defaults{}, err
		}
	}
	scoped := *st
	scoped.relayModel = model
	d, err := fn(&scoped)
	if err != nil {
		return Defaults{}, err
	}
	if model != "" {
		d.Model = model
	}
	return d, nil
}

// Defaults 读真实生效的新对话默认值（在用中转且中转设了默认模型时覆盖 Model）。
func (st *Store) Defaults(ctx context.Context) (Defaults, error) {
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) { return st.localDefaults(ctx) })
}

func (st *Store) editDefaults(ctx context.Context, edit func(*object) error) (Defaults, error) {
	s, err := st.updateSettings(edit)
	if err != nil {
		return Defaults{}, err
	}
	return st.spec.defaults.read(ctx, st, s), nil
}

func setOrDelete(o *object, key string, v any) {
	if v == nil {
		o.del(key)
	} else {
		o.set(key, v)
	}
}

// SetDefaultModel 设默认模型；在用中转时改写中转默认模型，否则改写用户级设置（空是删掉，回到内置默认）。
func (st *Store) SetDefaultModel(ctx context.Context, model string) (Defaults, error) {
	ops := st.relayOps()
	if ops.SetDefaultModel == nil {
		return st.spec.defaults.setModel(ctx, st, model)
	}
	s, err := st.readSettings()
	if err != nil {
		return Defaults{}, err
	}
	changed, err := ops.SetDefaultModel(ctx, model)
	if err != nil {
		return Defaults{}, err
	}
	if !changed {
		if ops.WithModelLock == nil {
			return st.spec.defaults.setModel(ctx, st, model)
		}
		if prepare := st.spec.defaults.prepareModel; prepare != nil && strings.TrimSpace(model) != "" {
			st = prepare(ctx, st)
		}
		return st.withEffectiveModel(ctx, func(scoped *Store) (Defaults, error) {
			if ops.Active != nil && ops.Active() {
				return Defaults{}, ErrConflict
			}
			return scoped.spec.defaults.setModel(ctx, scoped, model)
		})
	}
	model = strings.TrimSpace(model)
	if ops.WithModelLock != nil {
		return st.Defaults(ctx)
	}
	d := st.spec.defaults.read(ctx, st, s)
	if model != "" {
		d.Model = model
	}
	return d, nil
}

func (st *Store) claudeSetDefaultModel(ctx context.Context, model string) (Defaults, error) {
	return st.editDefaults(ctx, func(s *object) error {
		setOrDelete(s, "model", optional(model))
		return nil
	})
}

func setTokenCount(s *object, key string, tokens int64) {
	if tokens == 0 {
		s.del(key)
		return
	}
	s.set(key, json.Number(strconv.FormatInt(tokens, 10)))
}

// SetCompactWindow 设上下文窗口（token 数）；0 是删掉，按模型本身的窗口。
func (st *Store) SetCompactWindow(ctx context.Context, tokens int64) (Defaults, error) {
	setWindow := st.spec.defaults.setWindow
	if !st.spec.Caps().ContextWindow || setWindow == nil {
		return Defaults{}, st.unsupportedConfigErr()
	}
	if tokens != 0 && tokens < MinCompactWindow {
		return Defaults{}, locales.Err("cfgCompactWindowMin", "min", usage.FormatTokens(MinCompactWindow))
	}
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) {
		return setWindow(ctx, st, tokens)
	})
}

// SetAutoCompactEnabled 写入 settings.json 的 autoCompactEnabled，与终端 claude 保持同步。
func (st *Store) SetAutoCompactEnabled(ctx context.Context, enabled bool) (Defaults, error) {
	if !st.spec.Caps().AutoCompact {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			s.set("autoCompactEnabled", enabled)
			return nil
		})
	})
}

// SetAutoCompactLimit 只修改传入的字段，避免旧页面回写另一端刚改的值。比例为零时恢复默认。
func (st *Store) SetAutoCompactLimit(ctx context.Context, percent *int, scope *string) (Defaults, error) {
	if !st.spec.Caps().AutoCompactLimit || (percent == nil) == (scope == nil) {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) {
		return st.editCodexCompact(func(s *object, entries []codexCachedModel) error {
			if scope != nil {
				v := strings.TrimSpace(*scope)
				if v != "" && !hasOptionValue(st.spec.Info().AutoCompactLimitScopes, v) {
					return st.unsupportedConfigErr()
				}
				setOrDelete(s, "model_auto_compact_token_limit_scope", optional(v))
				return nil
			}
			if !setCodexLimit(s, codexWindow(s, entries, st.relayModel).effective, *percent) {
				return st.unsupportedConfigErr()
			}
			return nil
		})
	})
}

// SetDefaultPermissionMode 设默认权限模式（permissions.defaultMode；agy 只写 agentMode，取值见 applyAgyDefaultMode），其余键原样留着。
func (st *Store) SetDefaultPermissionMode(ctx context.Context, mode string) (Defaults, error) {
	applyMode := st.spec.defaults.applyMode
	if applyMode == nil {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error { return applyMode(s, mode) })
	})
}

// applyDefaultMode 把 Claude Code 设置 s 的默认权限模式设成 mode。
func applyDefaultMode(s *object, mode string) error {
	p, err := childObject(s, "permissions", errInvalidPermissions)
	if err != nil {
		return err
	}
	p.set("defaultMode", mode)
	return nil
}

// SetPermissionField 设 HarnessInfo.PermissionFields 里 key 那一项，其余键原样留着。
func (st *Store) SetPermissionField(ctx context.Context, key, value string) (Defaults, error) {
	applyPermission := st.spec.defaults.applyPermission
	if applyPermission == nil || !st.spec.Info().HasPermission(key, value) {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			applyPermission(s, key, value)
			return nil
		})
	})
}

// SetDefaultToolPermission 设默认工具放行（settings.json 的 toolPermission，st.spec.Info().ToolPermissionOptions 之一），其余键原样留着。
// 工具没有这一项（harnessdef.Caps.ToolPermission）时出错。
func (st *Store) SetDefaultToolPermission(ctx context.Context, value string) (Defaults, error) {
	if !st.spec.Caps().ToolPermission {
		return Defaults{}, locales.Err("cfgToolPermissionAgyOnly")
	}
	if !hasOptionValue(st.spec.Info().ToolPermissionOptions, value) {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			s.set("toolPermission", value)
			return nil
		})
	})
}

// SetDefaultSpeed 设 Codex 的默认速度档（config.toml 的 service_tier），终端里的 codex 也照它；空是删掉，按标准。
func (st *Store) SetDefaultSpeed(ctx context.Context, value string) (Defaults, error) {
	speed, ok := sessionproto.NormalizeSpeed(value)
	if !st.spec.Caps().Speed || !ok {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			setOrDelete(s, "service_tier", optional(speed))
			return nil
		})
	})
}

func hasOptionValue(opts []sessionproto.HarnessOption, value string) bool {
	for _, o := range opts {
		if o.Value == value {
			return true
		}
	}
	return false
}

// SetDefaultEffort 设默认思考强度（level 为空是删掉）。model 是完整模型 ID 时改 modelSettings.<model>.effortLevel，和 /effort
// 存为默认一样，这个模型下别的键原样留着，删空了连这个模型一起删，modelSettings 空了也删；model 为空时改顶层的 effortLevel。
func (st *Store) SetDefaultEffort(ctx context.Context, model, level string) (Defaults, error) {
	return st.withEffectiveModel(ctx, func(st *Store) (Defaults, error) {
		return st.spec.defaults.setEffort(ctx, st, model, level)
	})
}

func (st *Store) claudeSetDefaultEffort(ctx context.Context, model, level string) (Defaults, error) {
	return st.editDefaults(ctx, func(s *object) error {
		if model == "" {
			setOrDelete(s, "effortLevel", optional(level))
			return nil
		}
		bad := locales.Err("cfgModelSettingsInvalid")
		all, err := childObject(s, "modelSettings", bad)
		if err != nil {
			return err
		}
		entry, err := childObject(all, model, bad)
		if err != nil {
			return err
		}
		setOrDelete(entry, "effortLevel", optional(level))
		if entry.len() == 0 {
			all.del(model)
		}
		if all.len() == 0 {
			s.del("modelSettings")
		}
		return nil
	})
}

func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

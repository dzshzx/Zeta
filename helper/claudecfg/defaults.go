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

	// ApprovalPolicy、ApprovalsReviewer 与 SandboxMode 只有 Codex CLI 有：~/.codex/config.toml 顶层的 approval_policy、
	// approvals_reviewer 与 sandbox_mode。PermissionMode 是前两项合起来的审批方式（harnessdef.CodexPolicyToMode）
	ApprovalPolicy    string `json:"approvalPolicy,omitempty"`
	ApprovalsReviewer string `json:"approvalsReviewer,omitempty"`
	SandboxMode       string `json:"sandboxMode,omitempty"`
	// AutoCompactTokenLimit 与 AutoCompactTokenLimitScope 只有 Codex CLI 有：
	// ~/.codex/config.toml 顶层的 model_auto_compact_token_limit 与 model_auto_compact_token_limit_scope。
	AutoCompactTokenLimit      int64  `json:"autoCompactTokenLimit,omitempty"`
	AutoCompactTokenLimitScope string `json:"autoCompactTokenLimitScope,omitempty"`
}

// ModelEffort 是按模型存的一档思考强度。
type ModelEffort struct {
	Model string `json:"model"`
	Level string `json:"level"`
}

// MinCompactWindow 是 Claude Code 肯认的最小上下文窗口（2.1.330 的设置校验），更小的值它当没设。
const MinCompactWindow = 100_000

// readCompactWindow 从设置对象里读取上下文窗口（token 数），小于 MinCompactWindow 时视为未设（0）。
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

// localDefaults 读本地 settings.json 中的新对话默认值（不含中转默认模型覆盖）。
func (st *Store) localDefaults(ctx context.Context) (Defaults, error) {
	s, err := st.readSettings()
	if err != nil {
		return Defaults{}, err
	}
	return st.spec.defaults.read(ctx, st, s), nil
}

func (st *Store) withEffectiveModel(ctx context.Context, fn func() (Defaults, error)) (Defaults, error) {
	var model string
	if ops := st.relayOps(); ops.DefaultModel != nil {
		var err error
		model, err = ops.DefaultModel(ctx)
		if err != nil {
			return Defaults{}, err
		}
	}
	d, err := fn()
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
	return st.withEffectiveModel(ctx, func() (Defaults, error) { return st.localDefaults(ctx) })
}

func (st *Store) editDefaults(ctx context.Context, edit func(*object) error) (Defaults, error) {
	s, err := st.updateSettings(edit)
	if err != nil {
		return Defaults{}, err
	}
	return st.spec.defaults.read(ctx, st, s), nil
}

// setOrDelete 把 key 设成 v，v 为 nil 时删掉。
func setOrDelete(o *object, key string, v any) {
	if v == nil {
		o.del(key)
	} else {
		o.set(key, v)
	}
}

// SetDefaultModel 设默认模型；在用中转时改写中转默认模型，否则改写用户级设置（空是删掉，回到内置默认）。
func (st *Store) SetDefaultModel(ctx context.Context, model string) (Defaults, error) {
	if ops := st.relayOps(); ops.SetDefaultModel != nil {
		// 先读用户设置：读不了就什么都不写，不留下只改了中转的一半。
		d, err := st.localDefaults(ctx)
		if err != nil {
			return Defaults{}, err
		}
		changed, err := ops.SetDefaultModel(ctx, model)
		if err != nil {
			return Defaults{}, err
		}
		if changed {
			if trimmed := strings.TrimSpace(model); trimmed != "" {
				d.Model = trimmed
			}
			return d, nil
		}
	}
	return st.spec.defaults.setModel(ctx, st, model)
}

func (st *Store) claudeSetDefaultModel(ctx context.Context, model string) (Defaults, error) {
	return st.editDefaults(ctx, func(s *object) error {
		setOrDelete(s, "model", optional(model))
		return nil
	})
}

// SetCompactWindow 设上下文窗口（token 数）；0 是删掉，按模型本身的窗口。
func (st *Store) SetCompactWindow(ctx context.Context, tokens int64) (Defaults, error) {
	key := st.spec.defaults.compactWindowKey
	if !st.spec.Caps().ContextWindow || key == "" {
		return Defaults{}, st.unsupportedConfigErr()
	}
	if tokens != 0 && tokens < MinCompactWindow {
		return Defaults{}, locales.Err("cfgCompactWindowMin", "min", usage.FormatTokens(MinCompactWindow))
	}
	return st.withEffectiveModel(ctx, func() (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			var v any
			if tokens != 0 {
				v = json.Number(strconv.FormatInt(tokens, 10))
			}
			setOrDelete(s, key, v)
			return nil
		})
	})
}

// SetAutoCompactEnabled 写入 settings.json 的 autoCompactEnabled，与终端 claude 保持同步。
func (st *Store) SetAutoCompactEnabled(ctx context.Context, enabled bool) (Defaults, error) {
	if !st.spec.Caps().AutoCompact {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func() (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			s.set("autoCompactEnabled", enabled)
			return nil
		})
	})
}

// SetAutoCompactLimit 写入或清除 Codex 的自动压缩阈值（model_auto_compact_token_limit）与计数范围（model_auto_compact_token_limit_scope）。
// tokens 为 0 表示清除恢复默认；scope 允许为空、"total" 或 "body_after_prefix"。
func (st *Store) SetAutoCompactLimit(ctx context.Context, tokens int64, scope string) (Defaults, error) {
	if !st.spec.Caps().AutoCompactLimit {
		return Defaults{}, st.unsupportedConfigErr()
	}
	if tokens < 0 {
		return Defaults{}, st.unsupportedConfigErr()
	}
	scope = strings.TrimSpace(scope)
	if scope != "" && !hasOptionValue(st.spec.Info().AutoCompactLimitScopes, scope) {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func() (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			var v any
			if tokens > 0 {
				v = json.Number(strconv.FormatInt(tokens, 10))
			}
			setOrDelete(s, "model_auto_compact_token_limit", v)
			if tokens == 0 && scope == "" {
				s.del("model_auto_compact_token_limit_scope")
			} else {
				setOrDelete(s, "model_auto_compact_token_limit_scope", optional(scope))
			}
			return nil
		})
	})
}

// SetDefaultPermissionMode 设默认权限模式（permissions.defaultMode；agy 只写 agentMode，取值见 applyAgyDefaultMode），其余键原样留着。
// Codex 没有这一项，审批与沙箱分开设。
func (st *Store) SetDefaultPermissionMode(ctx context.Context, mode string) (Defaults, error) {
	if st.spec.defaults.applyMode == nil {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func() (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error { return st.spec.defaults.applyMode(s, mode) })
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

// SetDefaultToolPermission 设默认工具放行（settings.json 的 toolPermission，st.spec.Info().ToolPermissionOptions 之一），其余键原样留着。
// 工具没有这一项（harnessdef.Caps.ToolPermission）时出错。
func (st *Store) SetDefaultToolPermission(ctx context.Context, value string) (Defaults, error) {
	if !st.spec.Caps().ToolPermission {
		return Defaults{}, locales.Err("cfgToolPermissionAgyOnly")
	}
	if !hasOptionValue(st.spec.Info().ToolPermissionOptions, value) {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func() (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			s.set("toolPermission", value)
			return nil
		})
	})
}

// SetDefaultApprovalPolicy 设默认审批策略（~/.codex/config.toml 的 approval_policy；空串表示清除恢复内置默认）。
func (st *Store) SetDefaultApprovalPolicy(ctx context.Context, value string) (Defaults, error) {
	return st.setOrthogonalDefault(ctx, "approval_policy", st.spec.Info().ApprovalPolicies, value)
}

// SetDefaultApprovalsReviewer 设默认审批人（~/.codex/config.toml 的 approvals_reviewer；空串表示清除，Zeta 按用户本人审批）。
func (st *Store) SetDefaultApprovalsReviewer(ctx context.Context, value string) (Defaults, error) {
	return st.setOrthogonalDefault(ctx, "approvals_reviewer", st.spec.Info().ApprovalsReviewers, value)
}

// SetDefaultSandboxMode 设默认沙箱模式（~/.codex/config.toml 的 sandbox_mode；空串表示清除恢复内置默认）。
func (st *Store) SetDefaultSandboxMode(ctx context.Context, value string) (Defaults, error) {
	return st.setOrthogonalDefault(ctx, "sandbox_mode", st.spec.Info().SandboxModes, value)
}

func (st *Store) setOrthogonalDefault(ctx context.Context, key string, opts []sessionproto.HarnessOption, value string) (Defaults, error) {
	value = strings.TrimSpace(value)
	if len(opts) == 0 {
		return Defaults{}, st.unsupportedConfigErr()
	}
	if value != "" && !hasOptionValue(opts, value) {
		return Defaults{}, st.unsupportedConfigErr()
	}
	return st.withEffectiveModel(ctx, func() (Defaults, error) {
		return st.editDefaults(ctx, func(s *object) error {
			setOrDelete(s, key, optional(value))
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
	return st.withEffectiveModel(ctx, func() (Defaults, error) {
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

// optional 把空串当没有。
func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

package harnessdef

import (
	"cmp"
	"maps"
	"strings"
)

// Codex 的权限照 ~/.codex/config.toml 的审批策略、审批方和沙箱三项（设置页逐项选），单个对话里可以另选其中几项。
const (
	CodexModeConfig = "config"

	CodexKeyApproval = "approval_policy"
	CodexKeyReviewer = "approvals_reviewer"
	CodexKeySandbox  = "sandbox_mode"

	CodexApprovalNever     = "never"
	CodexApprovalOnRequest = "on-request"
	CodexApprovalUntrusted = "untrusted" // Codex 已不支持，写在 config.toml 里会起不来；早先的设置页写过
	CodexReviewerUser      = "user"
	CodexReviewerAuto      = "auto_review"
	CodexSandboxReadOnly   = "read-only"
	CodexSandboxWorkspace  = "workspace-write"
	CodexSandboxOff        = "danger-full-access"

	// CodexKeyProfile 选一个命名的权限档，写了它 Codex 就不看 sandbox_mode
	CodexKeyProfile = "default_permissions"
	// CodexApprovalCustom 是审批策略写成按类别细分的表时报给界面的值，只显示、不能选
	CodexApprovalCustom = "custom"
)

// CodexPermissionDefaults 是三项没设时 Zeta 用的值：从不询问、完全访问。
var CodexPermissionDefaults = map[string]string{
	CodexKeyApproval: CodexApprovalNever,
	CodexKeyReviewer: CodexReviewerUser,
	CodexKeySandbox:  CodexSandboxOff,
}

// CodexSandboxProfiles 是沙箱各档对应的内置权限档（CodexKeyProfile 的取值）。
var CodexSandboxProfiles = map[string]string{
	CodexSandboxReadOnly:  ":read-only",
	CodexSandboxWorkspace: ":workspace",
	CodexSandboxOff:       ":danger-full-access",
}

// NormalizeCodexReviewer 归一化审批方写法（把 Codex 仍认的旧名 guardian_subagent 转为 auto_review）。
func NormalizeCodexReviewer(reviewer string) string {
	reviewer = strings.TrimSpace(reviewer)
	if reviewer == "guardian_subagent" {
		return CodexReviewerAuto
	}
	return reviewer
}

// CodexDefaultReviewer 依据 Codex 0.180.0 规则判断未显式指定 approvals_reviewer 时的默认审批方：
// 合规 workspace-write 会话（非 never 审批策略 + workspace-write 沙箱 + 满足自动审批资格）默认走 auto_review，其余回落 user。
func CodexDefaultReviewer(approval, sandbox string, autoReviewEligible bool) string {
	if autoReviewEligible && approval != CodexApprovalNever && sandbox == CodexSandboxWorkspace {
		return CodexReviewerAuto
	}
	return CodexReviewerUser
}

// CodexPermissions 是 config.toml 里这几项合起来生效的三项权限，没设的照 CodexPermissionDefaults。权限档优先于 sandbox：
// 内置的换成对应的沙箱，用户自己定义的给出档名。
func CodexPermissions(approval any, reviewer, sandbox, profile string) map[string]string {
	return CodexPermissionsWithDefault(approval, reviewer, sandbox, profile, false)
}

// CodexPermissionsWithDefault 同 CodexPermissions，在未显式写 approvals_reviewer 时按 autoReviewEligible
// 套用 Codex 0.180.0 的合规 workspace-write 默认 auto_review 规则。
func CodexPermissionsWithDefault(approval any, reviewer, sandbox, profile string, autoReviewEligible bool) map[string]string {
	fields := maps.Clone(CodexPermissionDefaults)
	set := func(key, value string) { fields[key] = cmp.Or(strings.TrimSpace(value), fields[key]) }
	switch v := approval.(type) {
	case nil:
	case string:
		set(CodexKeyApproval, v)
	default:
		fields[CodexKeyApproval] = CodexApprovalCustom
	}
	set(CodexKeySandbox, sandbox)
	set(CodexKeySandbox, profile)
	for name, builtin := range CodexSandboxProfiles {
		if fields[CodexKeySandbox] == builtin {
			fields[CodexKeySandbox] = name
		}
	}
	if r := NormalizeCodexReviewer(reviewer); r != "" {
		fields[CodexKeyReviewer] = r
	} else {
		fields[CodexKeyReviewer] = CodexDefaultReviewer(fields[CodexKeyApproval], fields[CodexKeySandbox], autoReviewEligible)
	}
	return fields
}

// CodexAutoApproves 说照这三项生效的权限，命令会不会没人过目就不受限制地执行：不开沙箱，或出沙箱时交给自动审核。
// 只在沙箱里放手跑的（从不询问又开着沙箱）不算。
func CodexAutoApproves(fields map[string]string) bool {
	return fields[CodexKeySandbox] == CodexSandboxOff ||
		fields[CodexKeyApproval] != CodexApprovalNever && fields[CodexKeyReviewer] == CodexReviewerAuto
}

// 旧版本的两种模式现在的写法：自动审批不放宽成照设置（没设时是完全访问），原来全部放行的照旧。
const (
	codexAutoReview = CodexKeyApproval + "=" + CodexApprovalOnRequest + "," + CodexKeyReviewer + "=" + CodexReviewerAuto
	codexFullAccess = CodexKeyApproval + "=" + CodexApprovalNever + "," + CodexKeySandbox + "=" + CodexSandboxOff
	// CodexModeAsk 是遇到不认识的模式时用的：要审批的都问用户
	CodexModeAsk = CodexKeyApproval + "=" + CodexApprovalOnRequest + "," + CodexKeyReviewer + "=" + CodexReviewerUser
)

// codexModeAliases 是旧版本的名字（存着的定时任务、正在跑的旧进程、旧版客户端还会报来）和别的工具的模式名现在的写法。
// 随工具描述下发（HarnessInfo.ModeAliases），客户端换算存着的旧名字也照它。
var codexModeAliases = map[string]string{
	"full-auto":            codexAutoReview,
	"danger-full-access":   codexFullAccess,
	"on-request":           codexAutoReview,
	"read-only":            codexAutoReview,
	CodexApprovalUntrusted: codexAutoReview,
	"auto":                 codexAutoReview,
	"default":              codexAutoReview,
	"acceptEdits":          codexAutoReview,
	"plan":                 codexAutoReview,
}

// NormalizeCodexMode 把旧名字换成现在的写法，空串是「照设置」，对话里逐项选的（HarnessInfo.PermissionPicks）原样留着；不认识的 ok 为假。
func NormalizeCodexMode(mode string) (string, bool) {
	mode = strings.TrimSpace(mode)
	if mode == "" || mode == CodexModeConfig {
		return CodexModeConfig, true
	}
	if norm, ok := codexModeAliases[mode]; ok {
		return norm, true
	}
	_, ok := codexInfo().PermissionPicks(mode)
	return mode, ok
}

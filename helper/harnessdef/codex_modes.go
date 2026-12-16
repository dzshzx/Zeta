package harnessdef

import "strings"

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
)

// CodexPermissionDefaults 是三项没设时 Zeta 用的值：从不询问、完全访问。
var CodexPermissionDefaults = map[string]string{
	CodexKeyApproval: CodexApprovalNever,
	CodexKeyReviewer: CodexReviewerUser,
	CodexKeySandbox:  CodexSandboxOff,
}

// codexModeAliases 是旧版本的名字（存着的定时任务、正在跑的旧进程、旧版客户端还会报来）和别的工具的模式名，现在都照设置。
// 随工具描述下发（HarnessInfo.ModeAliases），客户端换算存着的旧名字也照它。
var codexModeAliases = map[string]string{
	"full-auto":            CodexModeConfig,
	"danger-full-access":   CodexModeConfig,
	"bypassPermissions":    CodexModeConfig,
	"on-request":           CodexModeConfig,
	"read-only":            CodexModeConfig,
	CodexApprovalUntrusted: CodexModeConfig,
	"auto":                 CodexModeConfig,
	"default":              CodexModeConfig,
	"acceptEdits":          CodexModeConfig,
	"plan":                 CodexModeConfig,
}

// NormalizeCodexMode 把旧名字换成「照设置」，对话里逐项选的（HarnessInfo.PermissionPicks）原样留着；不认识的 ok 为假。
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

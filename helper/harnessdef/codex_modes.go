package harnessdef

import "strings"

// Codex CLI 原生正交权限模型的取值（~/.codex/config.toml 的 approval_policy 与 sandbox_mode）
// 以及对话栏提供的 4 个一一对应原生快捷档；claudecfg 与 codexbridge 共用本文件，消除读写分叉。
const (
	CodexApprovalUntrusted = "untrusted"
	CodexApprovalOnRequest = "on-request"
	CodexApprovalNever     = "never"

	CodexSandboxReadOnly         = "read-only"
	CodexSandboxWorkspaceWrite   = "workspace-write"
	CodexSandboxDangerFullAccess = "danger-full-access"

	CodexModeReadOnly   = "read-only"
	CodexModeOnRequest  = "on-request"
	CodexModeFullAuto   = "full-auto"
	CodexModeFullAccess = "danger-full-access"
)

// NormalizeCodexMode 将 Codex 快捷档名称（含旧客户端/旧任务可能残留的 Claude 别名）规范化为 4 个原生快捷档之一；
// 空串归为默认档 CodexModeOnRequest，无法识别时 ok 为假。
func NormalizeCodexMode(mode string) (string, bool) {
	switch strings.TrimSpace(mode) {
	case "", CodexModeOnRequest, "default", "acceptEdits", CodexApprovalUntrusted:
		return CodexModeOnRequest, true
	case CodexModeReadOnly, "plan":
		return CodexModeReadOnly, true
	case CodexModeFullAuto, "auto":
		return CodexModeFullAuto, true
	case CodexModeFullAccess, "bypassPermissions":
		return CodexModeFullAccess, true
	default:
		return "", false
	}
}

// CodexModeToPolicy 把 Codex 原生快捷档（含旧别名）映射为一对原生的 (approval_policy, sandbox_mode)。
func CodexModeToPolicy(mode string) (approvalPolicy, sandboxMode string, ok bool) {
	norm, valid := NormalizeCodexMode(mode)
	if !valid {
		return "", "", false
	}
	switch norm {
	case CodexModeReadOnly:
		return CodexApprovalOnRequest, CodexSandboxReadOnly, true
	case CodexModeFullAuto:
		return CodexApprovalNever, CodexSandboxWorkspaceWrite, true
	case CodexModeFullAccess:
		return CodexApprovalNever, CodexSandboxDangerFullAccess, true
	default:
		return CodexApprovalOnRequest, CodexSandboxWorkspaceWrite, true
	}
}

// CodexPolicyToMode 把 ~/.codex/config.toml 中的 (approval_policy, sandbox_mode) 归约为对应的 Codex 快捷档；
// 两者均为空时返回空串（未显式设置）。
func CodexPolicyToMode(approvalPolicy, sandboxMode string) string {
	approval := strings.TrimSpace(approvalPolicy)
	sandbox := strings.TrimSpace(sandboxMode)
	if approval == "" && sandbox == "" {
		return ""
	}
	switch {
	case sandbox == CodexSandboxReadOnly:
		return CodexModeReadOnly
	case sandbox == CodexSandboxDangerFullAccess && approval == CodexApprovalNever:
		return CodexModeFullAccess
	case approval == CodexApprovalNever:
		return CodexModeFullAuto
	case sandbox == CodexSandboxDangerFullAccess:
		return CodexModeFullAccess
	default:
		return CodexModeOnRequest
	}
}

// ValidCodexApprovalPolicy 报告 v 是否为合法的 Codex approval_policy（空串表示清除恢复默认）。
func ValidCodexApprovalPolicy(v string) bool {
	switch strings.TrimSpace(v) {
	case "", CodexApprovalUntrusted, CodexApprovalOnRequest, CodexApprovalNever:
		return true
	}
	return false
}

// ValidCodexSandboxMode 报告 v 是否为合法的 Codex sandbox_mode（空串表示清除恢复默认）。
func ValidCodexSandboxMode(v string) bool {
	switch strings.TrimSpace(v) {
	case "", CodexSandboxReadOnly, CodexSandboxWorkspaceWrite, CodexSandboxDangerFullAccess:
		return true
	}
	return false
}

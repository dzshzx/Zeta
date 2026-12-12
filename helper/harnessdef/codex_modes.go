package harnessdef

import "strings"

// Codex 的权限分三项，各写在 ~/.codex/config.toml 顶层：approval_policy（什么时候要审批）、approvals_reviewer（审批交给谁）
// 与 sandbox_mode（命令能碰到什么）。配置页三项分开设；对话栏只有一个审批方式选择器，选的是前两项的组合，不动沙箱。
const (
	CodexApprovalOnRequest = "on-request"
	CodexApprovalNever     = "never"

	CodexReviewerUser = "user"
	CodexReviewerAuto = "auto_review"

	CodexSandboxReadOnly         = "read-only"
	CodexSandboxWorkspaceWrite   = "workspace-write"
	CodexSandboxDangerFullAccess = "danger-full-access"

	CodexModeOnRequest  = "on-request"  // 要审批时问用户
	CodexModeAutoReview = "auto-review" // 要审批时交给 Codex 的自动审核
	CodexModeNever      = "never"       // 从不审批，沙箱挡下的直接失败
)

// NormalizeCodexMode 把审批方式的名字规整成上面三种之一；空串是默认的按需询问，不认识的 ok 为假。
// 另认两类名字：别的工具的模式名，和连着沙箱一起定的旧档名（正在跑的旧进程、旧版客户端还会报来）。旧档换成不比原来宽的审批方式。
func NormalizeCodexMode(mode string) (string, bool) {
	switch strings.TrimSpace(mode) {
	case "", CodexModeOnRequest, "default", "acceptEdits", "plan", "read-only":
		return CodexModeOnRequest, true
	case CodexModeAutoReview, "auto", "full-auto":
		return CodexModeAutoReview, true
	case CodexModeNever, "bypassPermissions", "danger-full-access":
		return CodexModeNever, true
	default:
		return "", false
	}
}

// CodexModeToPolicy 是审批方式 mode（NormalizeCodexMode 认得的名字，不认识的按按需询问）对应的 approval_policy 与 approvals_reviewer。
func CodexModeToPolicy(mode string) (approvalPolicy, reviewer string) {
	switch norm, _ := NormalizeCodexMode(mode); norm {
	case CodexModeAutoReview:
		return CodexApprovalOnRequest, CodexReviewerAuto
	case CodexModeNever:
		return CodexApprovalNever, CodexReviewerUser
	default:
		return CodexApprovalOnRequest, CodexReviewerUser
	}
}

// CodexPolicyToMode 是配置里的 approval_policy 与 approvals_reviewer 合起来的审批方式；两项都没设时是空串。
func CodexPolicyToMode(approvalPolicy, reviewer string) string {
	approval, reviewer := strings.TrimSpace(approvalPolicy), strings.TrimSpace(reviewer)
	switch {
	case approval == "" && reviewer == "":
		return ""
	case approval == CodexApprovalNever:
		return CodexModeNever
	case reviewer == CodexReviewerAuto || reviewer == "guardian_subagent": // 后者是 Codex 仍认的旧名
		return CodexModeAutoReview
	default:
		return CodexModeOnRequest
	}
}

package harnessdef

import "strings"

// Codex 的权限模式。两种都不开沙箱（sandbox_mode=danger-full-access）、都让 Codex 在要审批时来问（approval_policy=on-request），
// 差别在由谁答：不能用 approval_policy=never，那样 Codex 内置拦下的高危命令（rm -rf 一类）不问就直接拒绝。
const (
	CodexModeAutoReview = "auto-review" // 交给 Codex 的自动审核，可能同意也可能拒绝
	CodexModeFullAccess = "full-access" // 高危命令问用户，别的由桥接替用户同意（codexbridge 的 autoAccept）

	CodexSandboxOff        = "danger-full-access"
	CodexApprovalOnRequest = "on-request"
	CodexReviewerUser      = "user"
	CodexReviewerAuto      = "auto_review"
)

// NormalizeCodexMode 把权限模式的名字规整成上面两种之一；空串是默认的完全放行，不认识的 ok 为假。
// 另认别的工具的模式名和旧版本的名字（正在跑的旧进程、旧版客户端还会报来）：原来就是全部放行的还是完全放行，其余都是自动审批。
func NormalizeCodexMode(mode string) (string, bool) {
	switch strings.TrimSpace(mode) {
	case "", CodexModeFullAccess, "danger-full-access", "bypassPermissions":
		return CodexModeFullAccess, true
	case CodexModeAutoReview, "auto", "full-auto", "on-request", "default", "acceptEdits", "read-only", "plan":
		return CodexModeAutoReview, true
	default:
		return "", false
	}
}

// CodexReviewer 是权限模式 mode 对应的 approvals_reviewer；不认识的按用户本人。
func CodexReviewer(mode string) string {
	if norm, _ := NormalizeCodexMode(mode); norm == CodexModeAutoReview {
		return CodexReviewerAuto
	}
	return CodexReviewerUser
}

// CodexConfigMode 是 config.toml 的 approval_policy 与 approvals_reviewer 对应的权限模式。从不审批（never）时审批人不起作用，是完全放行。
func CodexConfigMode(approvalPolicy, reviewer string) string {
	reviewer = strings.TrimSpace(reviewer)
	auto := reviewer == CodexReviewerAuto || reviewer == "guardian_subagent" // 后者是 Codex 仍认的旧名
	if auto && strings.TrimSpace(approvalPolicy) != "never" {
		return CodexModeAutoReview
	}
	return CodexModeFullAccess
}

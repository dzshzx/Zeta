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

// codexModeAliases 是旧版本的名字（存着的定时任务、正在跑的旧进程、旧版客户端还会报来）和别的工具的模式名现在算哪种：
// 原来就是全部放行的还是完全放行，其余都是自动审批。随工具描述下发（HarnessInfo.ModeAliases），客户端换算存着的旧名字也照它。
var codexModeAliases = map[string]string{
	"danger-full-access": CodexModeFullAccess,
	"bypassPermissions":  CodexModeFullAccess,
	"full-auto":          CodexModeAutoReview,
	"on-request":         CodexModeAutoReview,
	"read-only":          CodexModeAutoReview,
	"auto":               CodexModeAutoReview,
	"default":            CodexModeAutoReview,
	"acceptEdits":        CodexModeAutoReview,
	"plan":               CodexModeAutoReview,
}

// NormalizeCodexMode 把权限模式的名字规整成上面两种之一；空串是默认的完全放行，不认识的 ok 为假。
func NormalizeCodexMode(mode string) (string, bool) {
	mode = strings.TrimSpace(mode)
	switch mode {
	case "":
		return CodexModeFullAccess, true
	case CodexModeAutoReview, CodexModeFullAccess:
		return mode, true
	}
	norm, ok := codexModeAliases[mode]
	return norm, ok
}

// CodexReviewer 是规整过的权限模式 mode 对应的 approvals_reviewer。
func CodexReviewer(mode string) string {
	if mode == CodexModeAutoReview {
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

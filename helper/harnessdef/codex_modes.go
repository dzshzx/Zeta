package harnessdef

import "strings"

// Codex 的权限模式。两种都不开沙箱（sandbox_mode=danger-full-access）、都让 Codex 在要审批时来问（approval_policy=on-request），
// 差别在由谁答。取值沿用早先版本的名字：还在跑的旧桥接、旧客户端、存着的定时任务都认得它们，不另起新名。
// 不能用 approval_policy=never，那样 Codex 内置拦下的高危命令（rm -rf 一类）不问就直接拒绝。
const (
	CodexModeAutoReview = "full-auto"          // 交给 Codex 的自动审核，可能同意也可能拒绝
	CodexModeFullAccess = "danger-full-access" // 高危命令问用户，别的由桥接替用户同意（codexbridge 的 autoAccept）

	CodexSandboxOff        = "danger-full-access"
	CodexApprovalOnRequest = "on-request"
	CodexApprovalUntrusted = "untrusted" // Codex 已不支持，写在 config.toml 里会起不来；早先的设置页写过
	CodexReviewerUser      = "user"
	CodexReviewerAuto      = "auto_review"
)

// codexModeAliases 是旧版本的名字（存着的定时任务、正在跑的旧进程、旧版客户端还会报来）和别的工具的模式名现在算哪种：
// 原来就是全部放行的还是完全放行，其余都是自动审批。随工具描述下发（HarnessInfo.ModeAliases），客户端换算存着的旧名字也照它。
var codexModeAliases = map[string]string{
	"bypassPermissions":    CodexModeFullAccess,
	"on-request":           CodexModeAutoReview,
	"read-only":            CodexModeAutoReview,
	CodexApprovalUntrusted: CodexModeAutoReview,
	"auto":                 CodexModeAutoReview,
	"default":              CodexModeAutoReview,
	"acceptEdits":          CodexModeAutoReview,
	"plan":                 CodexModeAutoReview,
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

// CodexConfigMode 是 config.toml 的 approval_policy、approvals_reviewer、sandbox_mode 对应的权限模式：
//   - 开着沙箱的（早先设置页的只读、按需询问、自动执行）是自动审批：Zeta 不开沙箱，不能因此变成完全放行；
//   - 从不审批（never）时审批人不起作用，是完全放行；
//   - 其余照审批人，都没设是完全放行。
func CodexConfigMode(approvalPolicy, reviewer, sandbox string) string {
	switch strings.TrimSpace(sandbox) {
	case "read-only", "workspace-write":
		return CodexModeAutoReview
	}
	switch strings.TrimSpace(approvalPolicy) {
	case "never":
		return CodexModeFullAccess
	case CodexApprovalUntrusted:
		return CodexModeAutoReview
	}
	switch strings.TrimSpace(reviewer) {
	case CodexReviewerAuto, "guardian_subagent": // 后者是 Codex 仍认的旧名
		return CodexModeAutoReview
	}
	return CodexModeFullAccess
}

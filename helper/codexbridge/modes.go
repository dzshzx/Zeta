package codexbridge

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// validPermissionMode 判断是否为 Codex 支持的权限快捷档（含旧别名；空串等同 on-request）。
func validPermissionMode(mode string) bool {
	_, ok := harnessdef.NormalizeCodexMode(mode)
	return ok
}

func normalizePermissionMode(mode string) string {
	norm, ok := harnessdef.NormalizeCodexMode(mode)
	if !ok {
		return harnessdef.CodexModeOnRequest
	}
	return norm
}

// threadSandboxMode 返回 thread/start 与 thread/resume 使用的 sandbox 字符串；
// sandbox=true 时收紧策略，禁止 danger-full-access。
func threadSandboxMode(mode string, sandbox bool) string {
	_, sb, _ := harnessdef.CodexModeToPolicy(normalizePermissionMode(mode))
	if sandbox && sb == harnessdef.CodexSandboxDangerFullAccess {
		return harnessdef.CodexSandboxWorkspaceWrite
	}
	return sb
}

// threadApprovalPolicy 返回 thread/start 与 thread/resume 使用的 approvalPolicy 字符串。
func threadApprovalPolicy(mode string) string {
	ap, _, _ := harnessdef.CodexModeToPolicy(normalizePermissionMode(mode))
	return ap
}

// codexReviewerUser 是 approvalsReviewer 里「审批请求交给用户本人」的取值。
const codexReviewerUser = "user"

// loadApprovalsReviewer 经 config/read 读 Codex 在 cwd 下生效的 approvals_reviewer（含项目层），留给之后的
// thread/start、thread/resume、thread/fork 与 turn/start 显式带上。读不到或没设时留空，按用户本人审批发：
// Codex 0.175 起没设这个键时，符合条件的 OpenAI 会话默认交给自动审核（auto_review），而 Zeta 的按需询问档
// 要的是用户本人确认；用户在 config.toml 里写了就照写的来。
func (b *bridge) loadApprovalsReviewer() {
	params := map[string]any{}
	if b.opts.Cwd != "" {
		params["cwd"] = b.opts.Cwd
	}
	raw, err := b.rpc.Call("config/read", params)
	if err != nil {
		return
	}
	var res struct {
		Config struct {
			ApprovalsReviewer string `json:"approvals_reviewer"`
		} `json:"config"`
	}
	if json.Unmarshal(raw, &res) == nil {
		b.approvalsReviewer = strings.TrimSpace(res.Config.ApprovalsReviewer)
	}
}

// threadApprovalsReviewer 返回打开会话与每轮开始时带的 approvalsReviewer。
func (b *bridge) threadApprovalsReviewer() string {
	return cmp.Or(b.approvalsReviewer, codexReviewerUser)
}

type turnPolicy struct {
	approvalPolicy    string
	sandboxPolicy     map[string]any
	collaborationMode map[string]any
}

// buildTurnPolicy 把 Codex 原生权限快捷档（与 harnessdef.CodexModeToPolicy 同源）映射为 codex app-server turn/start 参数：
//   - read-only:          approvalPolicy="on-request", sandboxPolicy=readOnly（带 model 时附带 collaborationMode=plan）
//   - on-request:         approvalPolicy="on-request", sandboxPolicy=workspaceWrite
//   - full-auto:          approvalPolicy="never", sandboxPolicy=workspaceWrite
//   - danger-full-access: approvalPolicy="never", sandboxPolicy=dangerFullAccess（若 sandbox=true 则收紧为 workspaceWrite）
func buildTurnPolicy(mode, cwd string, extraDirs []string, model, effort, devInstr string, sandbox bool) turnPolicy {
	ap, sb, _ := harnessdef.CodexModeToPolicy(normalizePermissionMode(mode))
	if sandbox && sb == harnessdef.CodexSandboxDangerFullAccess {
		sb = harnessdef.CodexSandboxWorkspaceWrite
	}
	p := turnPolicy{approvalPolicy: ap}
	switch sb {
	case harnessdef.CodexSandboxReadOnly:
		p.sandboxPolicy = map[string]any{"type": "readOnly", "networkAccess": false}
		if model != "" {
			settings := map[string]any{"model": model}
			if effort != "" {
				settings["reasoning_effort"] = effort
			}
			if strings.TrimSpace(devInstr) != "" {
				settings["developer_instructions"] = devInstr
			}
			p.collaborationMode = map[string]any{
				"mode":     "plan",
				"settings": settings,
			}
		}
	case harnessdef.CodexSandboxDangerFullAccess:
		p.sandboxPolicy = map[string]any{"type": "dangerFullAccess"}
	default:
		p.sandboxPolicy = workspaceWritePolicy(cwd, extraDirs)
	}
	return p
}

func workspaceWritePolicy(cwd string, extraDirs []string) map[string]any {
	roots := make([]string, 0, len(extraDirs)+1)
	if cwd != "" {
		roots = append(roots, cwd)
	}
	for _, d := range extraDirs {
		if d = strings.TrimSpace(d); d != "" {
			roots = append(roots, d)
		}
	}
	p := map[string]any{
		"type":          "workspaceWrite",
		"networkAccess": true,
	}
	if len(roots) > 0 {
		p["writableRoots"] = roots
	}
	return p
}

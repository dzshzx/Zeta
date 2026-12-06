package codexbridge

import (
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

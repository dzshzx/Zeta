package codexbridge

import "strings"

// validPermissionMode 判断是否为 Zeta 支持的 5 档权限模式（空串等同 default）。
func validPermissionMode(mode string) bool {
	switch mode {
	case "", "default", "acceptEdits", "plan", "auto", "bypassPermissions":
		return true
	default:
		return false
	}
}

func normalizePermissionMode(mode string) string {
	if mode == "" {
		return "default"
	}
	return mode
}

// threadSandboxMode 返回 thread/start 与 thread/resume 使用的 sandbox 字符串；
// sandbox=true 时收紧策略，禁止 danger-full-access。
func threadSandboxMode(mode string, sandbox bool) string {
	switch normalizePermissionMode(mode) {
	case "plan":
		return "read-only"
	case "bypassPermissions":
		if sandbox {
			return "workspace-write"
		}
		return "danger-full-access"
	default:
		return "workspace-write"
	}
}

// threadApprovalPolicy 返回 thread/start 与 thread/resume 使用的 approvalPolicy 字符串。
func threadApprovalPolicy(mode string) string {
	switch normalizePermissionMode(mode) {
	case "auto", "bypassPermissions":
		return "never"
	default:
		return "on-request"
	}
}

type turnPolicy struct {
	approvalPolicy    string
	sandboxPolicy     map[string]any
	collaborationMode map[string]any
}

// buildTurnPolicy 把 Zeta 5 档权限模式映射为 codex app-server turn/start 参数：
//   - default:           approvalPolicy="on-request", sandboxPolicy=workspaceWrite
//   - acceptEdits:       approvalPolicy="on-request", sandboxPolicy=workspaceWrite（fileChange 审批自动 accept）
//   - plan:              collaborationMode={mode:"plan", settings:{model,...}}, sandboxPolicy=readOnly
//   - auto:              approvalPolicy="never", sandboxPolicy=workspaceWrite
//   - bypassPermissions: approvalPolicy="never", sandboxPolicy=dangerFullAccess（若 sandbox=true 则收紧为 workspaceWrite）
func buildTurnPolicy(mode, cwd string, extraDirs []string, model, effort, devInstr string, sandbox bool) turnPolicy {
	m := normalizePermissionMode(mode)
	switch m {
	case "plan":
		p := turnPolicy{
			approvalPolicy: "on-request",
			sandboxPolicy:  map[string]any{"type": "readOnly", "networkAccess": false},
		}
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
		return p
	case "auto":
		return turnPolicy{
			approvalPolicy: "never",
			sandboxPolicy:  workspaceWritePolicy(cwd, extraDirs),
		}
	case "bypassPermissions":
		sp := map[string]any{"type": "dangerFullAccess"}
		if sandbox {
			sp = workspaceWritePolicy(cwd, extraDirs)
		}
		return turnPolicy{
			approvalPolicy: "never",
			sandboxPolicy:  sp,
		}
	default:
		// default 与 acceptEdits 的 turn/start 策略一致；差异在 fileChange 审批时自动 accept。
		return turnPolicy{
			approvalPolicy: "on-request",
			sandboxPolicy:  workspaceWritePolicy(cwd, extraDirs),
		}
	}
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

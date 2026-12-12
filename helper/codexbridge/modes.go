package codexbridge

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// validPermissionMode 判断是不是 Codex 认得的审批方式（空串等同按需询问）。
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

// codexConfig 是启动时从 Codex 生效配置读到的权限设置，没设的为零值。
type codexConfig struct {
	// ApprovalPolicy 通常是字符串，也可能是按类别细分的对象（granular）
	ApprovalPolicy    any             `json:"approval_policy"`
	ApprovalsReviewer string          `json:"approvals_reviewer"`
	SandboxMode       string          `json:"sandbox_mode"`
	WorkspaceWrite    *workspaceWrite `json:"sandbox_workspace_write"`
}

// workspaceWrite 是配置里的 [sandbox_workspace_write]；config/read 已把表里没写的键补成 Codex 的默认。
type workspaceWrite struct {
	WritableRoots       []string `json:"writable_roots"`
	NetworkAccess       bool     `json:"network_access"`
	ExcludeTmpdirEnvVar bool     `json:"exclude_tmpdir_env_var"`
	ExcludeSlashTmp     bool     `json:"exclude_slash_tmp"`
}

// mode 是配置对应的审批方式；没设时是按需询问，审批策略按类别细分时只看审批人。
func (c codexConfig) mode() string {
	approval, _ := c.ApprovalPolicy.(string)
	return normalizePermissionMode(harnessdef.CodexPolicyToMode(approval, c.ApprovalsReviewer))
}

// loadConfig 经 config/read 读 Codex 在 cwd 下生效的配置（含项目层）：权限设置留作沙箱与审批的基线；
// 没带 --permission-mode 时审批方式照它定；默认模型没设时留空，由 loadModels 补上 Codex 的内置默认。读不到时都按没设处理。
func (b *bridge) loadConfig() {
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
			codexConfig
			Model string `json:"model"`
		} `json:"config"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return
	}
	b.RunOnLoop(func() {
		b.config = res.Config.codexConfig
		b.defaultModel = strings.TrimSpace(res.Config.Model)
		if b.opts.PermissionMode == "" {
			b.userMode = b.config.mode()
		}
	})
}

// permissions 是打开会话与每轮开始时显式带给 Codex 的权限：审批按对话的审批方式，沙箱按配置。
type permissions struct {
	approvalPolicy    any
	approvalsReviewer string
	sandbox           string
}

// permissionsFor 是审批方式 mode 下的权限。mode 就是配置对应的那种时审批策略照配置原值，按类别细分的不丢。
// 审批人没设时按用户本人：Codex 0.175 起没设这个键时，符合条件的 OpenAI 会话默认交给自动审核，而 Zeta 的按需询问要的是用户确认。
// 沙箱没设时是工作区可写；起进程带 --sandbox 时不放开到完全访问。
func (b *bridge) permissionsFor(mode string) permissions {
	approval, reviewer := harnessdef.CodexModeToPolicy(mode)
	p := permissions{approvalPolicy: approval, approvalsReviewer: reviewer,
		sandbox: cmp.Or(strings.TrimSpace(b.config.SandboxMode), harnessdef.CodexSandboxWorkspaceWrite)}
	if b.config.ApprovalPolicy != nil && normalizePermissionMode(mode) == b.config.mode() {
		p.approvalPolicy = b.config.ApprovalPolicy
	}
	if b.opts.Sandbox && p.sandbox == harnessdef.CodexSandboxDangerFullAccess {
		p.sandbox = harnessdef.CodexSandboxWorkspaceWrite
	}
	return p
}

// sandboxPolicy 是 turn/start 要的沙箱写法。工作区可写时加上 --add-dir 的目录；配置没写 [sandbox_workspace_write] 时放开网络。
func (b *bridge) sandboxPolicy(sandbox string) map[string]any {
	switch sandbox {
	case harnessdef.CodexSandboxReadOnly:
		return map[string]any{"type": "readOnly", "networkAccess": false}
	case harnessdef.CodexSandboxDangerFullAccess:
		return map[string]any{"type": "dangerFullAccess"}
	}
	ws := workspaceWrite{NetworkAccess: true}
	if b.config.WorkspaceWrite != nil {
		ws = *b.config.WorkspaceWrite
	}
	roots := []string{}
	for _, d := range slices.Concat([]string{b.opts.Cwd}, ws.WritableRoots, b.opts.ExtraDirs) {
		if d = strings.TrimSpace(d); d != "" && !slices.Contains(roots, d) {
			roots = append(roots, d)
		}
	}
	return map[string]any{
		"type": "workspaceWrite", "writableRoots": roots, "networkAccess": ws.NetworkAccess,
		"excludeTmpdirEnvVar": ws.ExcludeTmpdirEnvVar, "excludeSlashTmp": ws.ExcludeSlashTmp,
	}
}

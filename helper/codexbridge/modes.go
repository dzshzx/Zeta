package codexbridge

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

// permissions 是 config.toml 里的审批策略、审批方和沙箱，没设的照 harnessdef.CodexPermissionDefaults。
type permissions struct {
	approval  any // 通常是字符串，也可能是按类别细分的对象，原样传
	reviewer  string
	sandbox   string
	workspace workspaceWrite
}

type workspaceWrite struct {
	WritableRoots       []string `json:"writable_roots"`
	NetworkAccess       bool     `json:"network_access"`
	ExcludeTmpdirEnvVar bool     `json:"exclude_tmpdir_env_var"`
	ExcludeSlashTmp     bool     `json:"exclude_slash_tmp"`
}

// readPermissions 是对话的模式 mode 生效的权限：先照配置，再换上对话里另选的几项。
func (b *bridge) readPermissions(mode string) permissions {
	p := b.configPermissions()
	picks, _ := harnessdef.Codex.Info().PermissionPicks(mode)
	if v := picks[harnessdef.CodexKeyApproval]; v != "" {
		p.approval = v
	}
	p.reviewer = cmp.Or(picks[harnessdef.CodexKeyReviewer], p.reviewer)
	p.sandbox = cmp.Or(picks[harnessdef.CodexKeySandbox], p.sandbox)
	b.autoAccept.Store(p.approval == harnessdef.CodexApprovalNever)
	return p
}

// configPermissions 在打开会话和每次开轮前读一次，设置里改了下一轮就生效。读不到时沿用上次读到的；
// 从没读到过就按需询问、问用户，不悄悄放宽。
func (b *bridge) configPermissions() permissions {
	params := map[string]any{}
	if b.opts.Cwd != "" {
		params["cwd"] = b.opts.Cwd
	}
	var res struct {
		Config struct {
			Approval  any            `json:"approval_policy"`
			Reviewer  string         `json:"approvals_reviewer"`
			Sandbox   string         `json:"sandbox_mode"`
			Workspace workspaceWrite `json:"sandbox_workspace_write"`
		} `json:"config"`
	}
	raw, err := b.rpc.Call("config/read", params)
	if err == nil {
		err = json.Unmarshal(raw, &res)
	}
	if err != nil {
		_, _ = io.WriteString(b.stderr, "codexbridge: config/read: "+err.Error()+"\n")
		if last := b.perms.Load(); last != nil {
			return *last
		}
		return permissions{approval: harnessdef.CodexApprovalOnRequest, reviewer: harnessdef.CodexReviewerUser, sandbox: harnessdef.CodexSandboxWorkspace}
	}
	c, def := res.Config, harnessdef.CodexPermissionDefaults
	p := permissions{
		approval:  c.Approval,
		reviewer:  cmp.Or(c.Reviewer, def[harnessdef.CodexKeyReviewer]),
		sandbox:   cmp.Or(c.Sandbox, def[harnessdef.CodexKeySandbox]),
		workspace: c.Workspace,
	}
	if p.approval == nil || p.approval == "" {
		p.approval = def[harnessdef.CodexKeyApproval]
	}
	b.perms.Store(&p)
	return p
}

// sandboxPolicy 是 turn/start 要的写法；roots 是会话的工作区根目录。
func (p permissions) sandboxPolicy(roots []string) map[string]any {
	switch p.sandbox {
	case harnessdef.CodexSandboxReadOnly:
		return map[string]any{"type": "readOnly"}
	case harnessdef.CodexSandboxWorkspace:
		w := p.workspace
		return map[string]any{
			"type":                "workspaceWrite",
			"writableRoots":       slices.Concat([]string{}, w.WritableRoots, roots),
			"networkAccess":       w.NetworkAccess,
			"excludeTmpdirEnvVar": w.ExcludeTmpdirEnvVar,
			"excludeSlashTmp":     w.ExcludeSlashTmp,
		}
	default:
		return map[string]any{"type": "dangerFullAccess"}
	}
}

// loadConfig 经 config/read 读 Codex 在 cwd 下生效的配置（含项目层）：默认模型和速度档。
// 默认模型没设时留空，由 loadModels 补上 Codex 的内置默认。读不到时打开会话前再读一次（ensureThread）。
func (b *bridge) loadConfig() {
	params := map[string]any{}
	if b.opts.Cwd != "" {
		params["cwd"] = b.opts.Cwd
	}
	var res struct {
		Config struct {
			Model         string `json:"model"`
			ModelProvider string `json:"model_provider"`
			OpenAIBaseURL string `json:"openai_base_url"`
			ServiceTier   string `json:"service_tier"`
		} `json:"config"`
	}
	raw, err := b.rpc.Call("config/read", params)
	if err == nil {
		err = json.Unmarshal(raw, &res)
	}
	if err != nil {
		_, _ = io.WriteString(b.stderr, "codexbridge: config/read: "+err.Error()+"\n")
	}
	billing := b.resolveBilling(res.Config.ModelProvider, res.Config.OpenAIBaseURL)
	b.RunOnLoop(func() {
		b.configRead = err == nil
		b.defaultModel = cmp.Or(strings.TrimSpace(res.Config.Model), b.defaultModel)
		b.speed.setConfig(res.Config.ServiceTier)
		b.billing = billing
	})
}

func (b *bridge) resolveBilling(modelProvider, cfgBaseURL string) string {
	envBase := strings.TrimSpace(os.Getenv("OPENAI_BASE_URL"))
	baseURL := cmp.Or(envBase, strings.TrimSpace(cfgBaseURL))
	if !sessionproto.IsOfficialOpenAIBaseURL(baseURL) || !usage.IsOfficialOpenAIProvider(modelProvider) {
		return usage.CodexBillingRelay
	}
	envKey := strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	b.localAttrOnce.Do(func() {
		if b.home != "" {
			_, b.localAttrAcctID, b.localAttrTarget = codex.CurrentAttribution(b.home)
			b.localRelay = codex.CurrentRelay(b.home)
		}
	})
	if b.localRelay != "" && envBase != "" && envKey != "" {
		return usage.CodexBillingAPI
	}
	if b.localAttrTarget {
		return usage.CodexTargetBilling(b.localAttrAcctID)
	}
	if b.localAttrAcctID == "" && envKey != "" {
		return usage.CodexBillingAPI
	}
	return usage.CodexBillingSubscription
}

// workspaceRoots 是会话目录加上 --add-dir 的目录，都是绝对路径；没有附加目录时为空，由 Codex 照会话目录定。
func (b *bridge) workspaceRoots() []string {
	if len(b.opts.ExtraDirs) == 0 {
		return nil
	}
	roots := []string{b.opts.Cwd}
	for _, d := range b.opts.ExtraDirs {
		if rest, ok := strings.CutPrefix(d, "~/"); ok {
			d = filepath.Join(b.home, rest)
		} else if !filepath.IsAbs(d) {
			d = filepath.Join(b.opts.Cwd, d)
		} else {
			d = filepath.Clean(d)
		}
		if !slices.Contains(roots, d) {
			roots = append(roots, d)
		}
	}
	return roots
}

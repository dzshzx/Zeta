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
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

// permissions 是 config.toml 里生效的审批策略、审批方和沙箱（harnessdef.CodexPermissionsWithDefault）。
type permissions struct {
	approval           any // 通常是字符串，也可能是按类别细分的对象，原样传
	reviewer           string
	reviewerExplicit   bool // 配置或对话模式显式指定了 approvals_reviewer
	autoReviewEligible bool // 满足 Codex 0.180.0 合规 workspace-write 默认 auto_review 条件
	sandbox            string
	profile            string // 用户自己定义的权限档，有它时不看 sandbox
	workspace          workspaceWrite
	worktreeRoot       string // 非空时 workspaceWrite 的 writableRoots 严格收敛为该目录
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
	if v := picks[harnessdef.CodexKeySandbox]; v != "" {
		p.sandbox, p.profile = v, ""
	}
	if v := harnessdef.NormalizeCodexReviewer(picks[harnessdef.CodexKeyReviewer]); v != "" {
		p.reviewer = v
		p.reviewerExplicit = true
	} else if !p.reviewerExplicit {
		p.reviewer = harnessdef.CodexDefaultReviewer(p.approvalField(), p.sandboxField(), p.autoReviewEligible)
	}
	b.readOnly.Store(p.sandbox == harnessdef.CodexSandboxReadOnly)
	b.autoAccept.Store(!b.readOnly.Load() && (p.approval == harnessdef.CodexApprovalNever || p.sandbox == harnessdef.CodexSandboxOff))
	p.worktreeRoot = b.opts.WorktreeRoot
	return p
}

func (p permissions) approvalField() string {
	if s, ok := p.approval.(string); ok && s != "" {
		return s
	}
	return harnessdef.CodexApprovalCustom
}

func (p permissions) sandboxField() string { return cmp.Or(p.profile, p.sandbox) }

func (p permissions) sameFields(other permissions) bool {
	return p.approvalField() == other.approvalField() &&
		p.reviewer == other.reviewer &&
		p.sandboxField() == other.sandboxField()
}

// fields 返回对外部上报（initialize 应答和 system/status）的三项权限字段。
func (p permissions) fields() map[string]string {
	return map[string]string{
		harnessdef.CodexKeyApproval: p.approvalField(),
		harnessdef.CodexKeyReviewer: p.reviewer,
		harnessdef.CodexKeySandbox:  p.sandboxField(),
	}
}

func (p permissions) meta() *bridgeproto.ConfigPermissionsMeta {
	return &bridgeproto.ConfigPermissionsMeta{
		ReviewerExplicit:   p.reviewerExplicit,
		AutoReviewEligible: p.autoReviewEligible,
	}
}

// readConfig 经 config/read 把 Codex 在会话目录下生效的配置（含项目层）解进 res，读不到时另记一行日志。
func (b *bridge) readConfig(res any) error {
	params := map[string]any{"excludeOrigins": true}
	if b.opts.Cwd != "" {
		params["cwd"] = b.opts.Cwd
	}
	raw, err := b.rpc.Call("config/read", params)
	if err == nil {
		err = json.Unmarshal(raw, res)
	}
	if err != nil {
		_, _ = io.WriteString(b.stderr, "codexbridge: config/read: "+err.Error()+"\n")
	}
	return err
}

func (b *bridge) autoReviewEligible(modelProvider, cfgBaseURL, providerBaseURL string, guardianApproval *bool) bool {
	if b.implicitAutoReviewBlocked.Load() {
		return false
	}
	if guardianApproval != nil && !*guardianApproval {
		return false
	}
	if !usage.IsOfficialOpenAIProvider(modelProvider) {
		return false
	}
	baseURL := cmp.Or(strings.TrimSpace(os.Getenv("OPENAI_BASE_URL")), strings.TrimSpace(cfgBaseURL), strings.TrimSpace(providerBaseURL))
	return sessionproto.IsOfficialOpenAIBaseURL(baseURL)
}

// configPermissions 在打开会话和每次开轮前读一次，设置里改了下一轮就生效。读不到时沿用上次读到的；
// 从没读到过就按需询问、问用户，不悄悄放宽。
func (b *bridge) configPermissions() permissions {
	var res struct {
		Config struct {
			Approval       any            `json:"approval_policy"`
			Reviewer       string         `json:"approvals_reviewer"`
			Sandbox        string         `json:"sandbox_mode"`
			Profile        string         `json:"default_permissions"`
			Workspace      workspaceWrite `json:"sandbox_workspace_write"`
			ModelProvider  string         `json:"model_provider"`
			OpenAIBaseURL  string         `json:"openai_base_url"`
			ModelProviders map[string]struct {
				BaseURL string `json:"base_url"`
			} `json:"model_providers"`
			Features struct {
				GuardianApproval *bool `json:"guardian_approval"`
			} `json:"features"`
		} `json:"config"`
	}
	if err := b.readConfig(&res); err != nil {
		if last := b.perms.Load(); last != nil {
			return *last
		}
		return permissions{
			approval:         harnessdef.CodexApprovalOnRequest,
			reviewer:         harnessdef.CodexReviewerUser,
			reviewerExplicit: true,
			sandbox:          harnessdef.CodexSandboxWorkspace,
			worktreeRoot:     b.opts.WorktreeRoot,
		}
	}
	c := res.Config
	eligible := b.autoReviewEligible(c.ModelProvider, c.OpenAIBaseURL, c.ModelProviders["openai"].BaseURL, c.Features.GuardianApproval)
	fields := harnessdef.CodexPermissionsWithDefault(c.Approval, c.Reviewer, c.Sandbox, c.Profile, eligible)
	p := permissions{
		approval:           fields[harnessdef.CodexKeyApproval],
		reviewer:           fields[harnessdef.CodexKeyReviewer],
		reviewerExplicit:   strings.TrimSpace(c.Reviewer) != "",
		autoReviewEligible: eligible,
		sandbox:            fields[harnessdef.CodexKeySandbox],
		workspace:          c.Workspace,
		worktreeRoot:       b.opts.WorktreeRoot,
	}
	if p.approval == harnessdef.CodexApprovalCustom {
		p.approval = c.Approval
	}
	if profile := strings.TrimSpace(c.Profile); profile != "" {
		// 选了权限档时 Codex 不看 sandbox_workspace_write，内置的也一样
		p.workspace = workspaceWrite{}
		if p.sandbox == profile {
			p.profile = profile
		}
	}
	prev := b.perms.Swap(&p)
	if prev == nil || !p.sameFields(*prev) || p.reviewerExplicit != prev.reviewerExplicit || p.autoReviewEligible != prev.autoReviewEligible {
		nextFields, nextMeta := p.fields(), p.meta()
		b.RunOnLoop(func() {
			if !b.Closing.Load() && b.SessionID() != "" {
				b.emitConfigPermissionsStatus(nextFields, nextMeta)
			}
		})
	}
	return p
}

// fill 把三项权限填进请求 params。沙箱在各请求里的字段和写法不同，由 key、sandbox 给；用户自己定义的权限档改传档名，两样不能一起传。
// omitImplicitAutoReview 为真且未显式指定审批方、默认落到 auto_review 时省略 approvalsReviewer，
// 交由 Codex 结合受管策略（requirements.toml）与服务端版本自行解析。
func (p permissions) fill(params map[string]any, key string, sandbox any, omitImplicitAutoReview bool) {
	params["approvalPolicy"] = p.approval
	if !(omitImplicitAutoReview && !p.reviewerExplicit && p.reviewer == harnessdef.CodexReviewerAuto) {
		params["approvalsReviewer"] = p.reviewer
	}
	if p.profile != "" {
		params["permissions"] = p.profile
		return
	}
	params[key] = sandbox
}

// sandboxPolicy 是 turn/start 和 thread/settings/update 要的写法；roots 是会话的工作区根目录。
func (p permissions) sandboxPolicy(roots []string) map[string]any {
	switch p.sandbox {
	case harnessdef.CodexSandboxReadOnly:
		return map[string]any{"type": "readOnly", "networkAccess": false}
	case harnessdef.CodexSandboxWorkspace:
		w := p.workspace
		// codex app-server 要求 writableRoots 为数组（slices.Concat 空结果返回 nil 会序列化成 null 报错；
		// 显式传空数组 [] 可同时满足 turn/start 与 thread/settings/update 清零旧目录）
		var writableRoots []string
		if p.worktreeRoot != "" {
			writableRoots = []string{p.worktreeRoot}
		} else {
			writableRoots = slices.Concat(w.WritableRoots, roots)
			if writableRoots == nil {
				writableRoots = []string{}
			}
		}
		return map[string]any{
			"type":                "workspaceWrite",
			"writableRoots":       writableRoots,
			"networkAccess":       w.NetworkAccess,
			"excludeTmpdirEnvVar": w.ExcludeTmpdirEnvVar,
			"excludeSlashTmp":     w.ExcludeSlashTmp,
		}
	default:
		return map[string]any{"type": "dangerFullAccess"}
	}
}

// readConfigEffort 读当前 config/read 里的默认思考强度（model_reasoning_effort）。
func (b *bridge) readConfigEffort() (string, bool) {
	var res struct {
		Config struct {
			ModelReasoningEffort string `json:"model_reasoning_effort"`
		} `json:"config"`
	}
	if err := b.readConfig(&res); err != nil {
		return "", false
	}
	return strings.TrimSpace(res.Config.ModelReasoningEffort), true
}

// loadConfig 读默认模型、思考强度、速度档和计费方式。
// 默认模型没设时留空，由 loadModels 补上 Codex 的内置默认。读不到时打开会话前再读一次（ensureThread）。
func (b *bridge) loadConfig() {
	var res struct {
		Config struct {
			Model                string `json:"model"`
			ModelProvider        string `json:"model_provider"`
			OpenAIBaseURL        string `json:"openai_base_url"`
			ServiceTier          string `json:"service_tier"`
			ModelReasoningEffort string `json:"model_reasoning_effort"`
		} `json:"config"`
	}
	err := b.readConfig(&res)
	billing := b.resolveBilling(res.Config.ModelProvider, res.Config.OpenAIBaseURL)
	b.RunOnLoop(func() {
		b.configRead = err == nil
		if err == nil {
			b.defaultModel = cmp.Or(strings.TrimSpace(res.Config.Model), b.listDefaultModel, b.defaultModel)
			b.configEffort = strings.TrimSpace(res.Config.ModelReasoningEffort)
			b.speed.setConfig(res.Config.ServiceTier)
			b.billing = billing
		} else if b.billing == "" {
			b.billing = billing
		}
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

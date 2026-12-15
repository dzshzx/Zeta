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

// loadConfig 经 config/read 读 Codex 在 cwd 下生效的配置（含项目层）：没指定过权限模式时照它定，默认速度档也在这里；
// 默认模型没设时留空，由 loadModels 补上 Codex 的内置默认。读不到时不知道用户设的是哪一档，没指定过就先按自动审批，
// 不悄悄放宽；打开会话前再读一次（ensureThread）。
func (b *bridge) loadConfig() {
	params := map[string]any{}
	if b.opts.Cwd != "" {
		params["cwd"] = b.opts.Cwd
	}
	var res struct {
		Config struct {
			Model             string `json:"model"`
			ModelProvider     string `json:"model_provider"`
			OpenAIBaseURL     string `json:"openai_base_url"`
			ApprovalsReviewer string `json:"approvals_reviewer"`
			SandboxMode       string `json:"sandbox_mode"`
			ServiceTier       string `json:"service_tier"`
			// ApprovalPolicy 通常是字符串，也可能是按类别细分的对象，那时不看它
			ApprovalPolicy any `json:"approval_policy"`
		} `json:"config"`
	}
	raw, err := b.rpc.Call("config/read", params)
	if err == nil {
		err = json.Unmarshal(raw, &res)
	}
	mode := harnessdef.CodexModeAutoReview
	if err == nil {
		approval, _ := res.Config.ApprovalPolicy.(string)
		mode = harnessdef.CodexConfigMode(approval, res.Config.ApprovalsReviewer, res.Config.SandboxMode)
	} else {
		_, _ = io.WriteString(b.stderr, "codexbridge: config/read: "+err.Error()+"\n")
	}
	billing := b.resolveBilling(res.Config.ModelProvider, res.Config.OpenAIBaseURL)
	b.RunOnLoop(func() {
		b.configRead = err == nil
		b.defaultModel = cmp.Or(strings.TrimSpace(res.Config.Model), b.defaultModel)
		b.speed.setConfig(res.Config.ServiceTier)
		b.billing = billing
		if !b.modeChosen {
			b.userMode = mode
		}
	})
}

func (b *bridge) resolveBilling(modelProvider, cfgBaseURL string) string {
	var attrAcctID string
	var attrTarget, hasLocalCred bool
	if b.home != "" {
		var name string
		name, attrAcctID, attrTarget = codex.CurrentAttribution(b.home)
		hasLocalCred = name != "" || attrAcctID != "" || attrTarget
	}
	return resolveBridgeBilling(
		modelProvider,
		cfgBaseURL,
		os.Getenv("OPENAI_BASE_URL"),
		os.Getenv("OPENAI_API_KEY"),
		attrAcctID,
		attrTarget,
		hasLocalCred,
	)
}

func resolveBridgeBilling(modelProvider, cfgBaseURL, envBaseURL, envAPIKey, attrAcctID string, attrTarget, hasLocalCred bool) string {
	baseURL := cmp.Or(strings.TrimSpace(envBaseURL), strings.TrimSpace(cfgBaseURL))
	provider := strings.TrimSpace(modelProvider)
	if !sessionproto.IsOfficialOpenAIBaseURL(baseURL) || (provider != "" && !strings.EqualFold(provider, "openai")) {
		return usage.CodexBillingRelay
	}
	if attrTarget {
		if strings.HasPrefix(attrAcctID, "apikey:") {
			return usage.CodexBillingAPI
		}
		return usage.CodexBillingRelay
	}
	if !hasLocalCred && strings.TrimSpace(envAPIKey) != "" {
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

// autoAccept：完全放行时替用户用 reply 答复 Codex 的确认请求，返回答了没有。执行命令的确认不在内：
// 不开沙箱时 Codex 只为内置拦下的高危命令和用户规则里写了要问的命令来问，这些留给用户。
func (b *bridge) autoAccept(rpcID json.RawMessage, reply map[string]any) bool {
	if b.userMode != harnessdef.CodexModeFullAccess {
		return false
	}
	_ = b.rpc.Reply(rpcID, reply)
	return true
}

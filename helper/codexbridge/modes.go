package codexbridge

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// validPermissionMode 判断是不是 Codex 认得的权限模式（空串等同完全放行）。
func validPermissionMode(mode string) bool {
	_, ok := harnessdef.NormalizeCodexMode(mode)
	return ok
}

// normalizePermissionMode 把 mode 规整成 Codex 的权限模式；不认识的按自动审批。
func normalizePermissionMode(mode string) string {
	if norm, ok := harnessdef.NormalizeCodexMode(mode); ok {
		return norm
	}
	return harnessdef.CodexModeAutoReview
}

// loadConfig 经 config/read 读 Codex 在 cwd 下生效的配置（含项目层）：没带 --permission-mode 时权限模式照它定；
// 默认模型没设时留空，由 loadModels 补上 Codex 的内置默认。读不到时都按没设处理。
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
			Model             string `json:"model"`
			ApprovalsReviewer string `json:"approvals_reviewer"`
			// ApprovalPolicy 通常是字符串，也可能是按类别细分的对象，那时只看审批人
			ApprovalPolicy any `json:"approval_policy"`
		} `json:"config"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return
	}
	approval, _ := res.Config.ApprovalPolicy.(string)
	b.RunOnLoop(func() {
		b.defaultModel = strings.TrimSpace(res.Config.Model)
		if b.opts.PermissionMode == "" {
			b.userMode = harnessdef.CodexConfigMode(approval, res.Config.ApprovalsReviewer)
		}
	})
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

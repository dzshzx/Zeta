package conv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// SessionStart hook 的附加上下文（hook 输出的 JSON 里的 hookSpecificOutput.additionalContext）
//
// 终端里 Claude Code 把它显示在下一条用户消息之后；会话记录里它是写在那条消息前面的 hook_additional_context 附件，
// 读历史时照它显示（helper/history.go 的 hookContext）。进程在跑时记录还没写，要从输出里的 hook_response 得出同样的结果。
// 下面几条是 Claude Code 2.1.333 实测的行为，这里照着做：
//   - 进程刚起来（新会话、接着会话、分支）和 /clear 之后各跑一次 SessionStart hook，每个 hook 一行 hook_response，
//     都排在下一轮的 init 之前；
//   - 附件等下一条用户消息才写，几个 hook 的合成一条，按 hook 跑完的先后排；
//   - 纯文本输出和 systemMessage 不进这个附件；
//   - 会话的记录里已经有过的一段不再写（接着会话、分支时 hook 多半还是给同样的内容）；
//   - /clear 换了新会话，原会话里还没写下的不带过去。

// HookContextKey 是一段附加上下文的指纹：读历史的一方（history 的 hook_seen）和对话靠它认同一段，不把原文传来传去。
func HookContextKey(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

// collectHookContext 记下一行 hook_response 里的附加上下文，等下一轮开头再显示（showHookContext）。
func (p *process) collectHookContext(e event) {
	if e.HookEvent != "SessionStart" {
		return
	}
	var out struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if json.Unmarshal([]byte(e.Stdout), &out) != nil || out.HookSpecificOutput.AdditionalContext == "" {
		return
	}
	p.hookContext = append(p.hookContext, out.HookSpecificOutput.AdditionalContext)
}

// showHookContext 在一轮开头（init）把攒着的附加上下文合成一条提示，加了时返回 true：这一轮的用户消息已在列表里，提示排在它后面。
func (c *Conversation) showHookContext(p *process) bool {
	var fresh []string
	for _, text := range p.hookContext {
		if key := HookContextKey(text); !c.hookSeen[key] {
			c.seenHookContext([]string{key})
			fresh = append(fresh, text)
		}
	}
	p.hookContext = nil
	text := strings.TrimSpace(strings.Join(fresh, "\n"))
	if text == "" {
		return false
	}
	addHookContext(c.r, "SessionStart", text)
	return true
}

// seenHookContext 记下会话的记录里已有的几段附加上下文（HookContextKey）。
func (c *Conversation) seenHookContext(keys []string) {
	if c.hookSeen == nil && len(keys) > 0 {
		c.hookSeen = map[string]bool{}
	}
	for _, key := range keys {
		c.hookSeen[key] = true
	}
}

// addHookContext 加一条 hook 附加上下文的提示。原文只在参数里放一份，不另写进 text。
func addHookContext(r *transcript.Reducer, event, text string) {
	r.AddNoticeMsg(locales.M("noticeHookContext", "event", event, "text", text), false).Text = ""
}

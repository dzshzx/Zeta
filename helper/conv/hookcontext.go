package conv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// SessionStart hook 的附加上下文（hook 输出的 JSON 里的 hookSpecificOutput.additionalContext）：读历史时照会话记录里的
// hook_additional_context 附件显示（helper/history.go 的 hookContext）；进程在跑时记录还没写，这里从输出里的 hook_response
// 得出同样的结果。Claude Code 什么时候跑 hook、什么时候写附件、哪些不再写，见 docs/claude-protocol.md
// 「SessionStart hook 的附加上下文」。

// HookContextKey 是一段附加上下文的指纹：读历史的一方（history 的 hook_seen）和对话靠它认同一段，不把原文传来传去。
func HookContextKey(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

// collectHookContext 记下一行 hook_response 里的附加上下文，等下一轮开头再显示（showHookContext）。
// 压缩时跑的那次排在压缩那一轮的 init 和压缩标记之前，记录里它却写在压缩标记之后、读历史时接在压缩后的下一条用户消息后面，
// 所以先扣着，压缩标记到了再放行（hookContextCompacted），到下一轮开头显示。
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
	p.hookHeld = p.hookHeld || e.HookName == "SessionStart:compact"
}

// showHookContext 在一轮开头（init）把攒着的附加上下文合成一条提示，加了时返回 true：这一轮的用户消息已在列表里，提示排在它后面。
// 会话里已经有过的一段不再显示；这一次里几个 hook 给了同样的一段，Claude Code 各写一遍，这里也各显示一遍。
// 历史还没载完时（定时任务不等历史载完就发消息）还不知道记录里有过哪些，等载完再显示（loadHistory）。
func (c *Conversation) showHookContext(p *process) bool {
	if p.hookHeld {
		return false
	}
	p.hookDue = c.loadingHistory
	if p.hookDue {
		return false
	}
	var fresh, keys []string
	for _, text := range p.hookContext {
		if key := HookContextKey(text); !c.hookSeen[key] {
			keys = append(keys, key)
			fresh = append(fresh, text)
		}
	}
	c.seenHookContext(keys...)
	p.hookContext = nil
	text := strings.TrimSpace(strings.Join(fresh, "\n"))
	if text == "" {
		return false
	}
	addHookContext(c.r, "SessionStart", text)
	return true
}

// seenHookContext 记下会话里已有的几段附加上下文（HookContextKey）。
func (c *Conversation) seenHookContext(keys ...string) {
	if c.hookSeen == nil {
		c.hookSeen = map[string]bool{}
	}
	for _, key := range keys {
		c.hookSeen[key] = true
	}
}

// hookContextCompacted：压缩之前的内容 Claude Code 已经看不到，hook 再给同样的一段它会重新写。
func (c *Conversation) hookContextCompacted(p *process) {
	c.hookSeen, p.hookHeld = nil, false
}

// hookContextCleared：/clear 换了新会话，它的记录是空的；原会话里 hook 给了、还没轮到显示的 Claude Code 也不带过来。
func (c *Conversation) hookContextCleared(p *process) {
	c.hookSeen, p.hookContext, p.hookHeld, p.hookDue = nil, nil, false, false
}

// addHookContext 加一条 hook 附加上下文的提示。原文只在参数里放一份，不另写进 text。
func addHookContext(r *transcript.Reducer, event, text string) {
	r.AddNoticeMsg(locales.M("noticeHookContext", "event", event, "text", text), false).Text = ""
}

package conv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// SessionStart hook 的附加上下文（hook 输出的 JSON 里的 hookSpecificOutput.additionalContext）：
// 读历史时照会话记录里的 hook_additional_context 附件显示；进程在跑时按会话去重并挂在对应轮次之后。

// HookContextKey 是一段附加上下文的指纹：读历史的一方（history 的 hook_seen）和对话靠它认同一段，不把原文传来传去。
func HookContextKey(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

// collectHookContext 记下 hook 产生的附加上下文，等下一轮开头再显示（showHookContext）。
func (p *process) collectHookContext(hookEvent, hookName, stdout string) {
	if hookEvent != "SessionStart" {
		return
	}
	var out struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if json.Unmarshal([]byte(stdout), &out) != nil || out.HookSpecificOutput.AdditionalContext == "" {
		return
	}
	p.hookContext = append(p.hookContext, out.HookSpecificOutput.AdditionalContext)
	p.hookHeld = p.hookHeld || hookName == "SessionStart:compact"
}

// showHookContext 在一轮开头（init）把攒着的附加上下文合成一个步骤，排在这一轮的用户消息后面。
// 会话里已经有过的一段不再显示；同一批次里重复的段也只保留一次。
// 历史还没载完时还不知道记录里有过哪些，等载完再显示（loadHistory）。
func (c *Conversation) showHookContext(p *process) bool {
	if p.hookHeld {
		return false
	}
	p.hookDue = c.loadingHistory
	if p.hookDue {
		return false
	}
	var fresh []string
	for _, text := range p.hookContext {
		if key := HookContextKey(text); !c.hookSeen[key] {
			c.seenHookContext(key)
			fresh = append(fresh, text)
		}
	}
	p.hookContext = nil
	text := strings.TrimSpace(strings.Join(fresh, "\n"))
	if text == "" {
		return false
	}
	c.r.AddHookContext("SessionStart", text)
	return true
}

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

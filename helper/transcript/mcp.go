package transcript

import (
	"regexp"
	"strings"
)

var mcpStarted = regexp.MustCompile(`^MCP tool "[^"\n]+" .*?moved to the background as task ([a-zA-Z0-9_-]+)\b`)
var mcpNotice = regexp.MustCompile(`(?s)^<task-notification>\s*<task-id>([a-zA-Z0-9_-]+)</task-id>\s*<status>(completed|failed)</status>\s*<summary>MCP task [^\n]*</summary>\s*<result>\n?(.*?)\n?</result>\s*</task-notification>$`)

func (r *Reducer) trackMCP(s *Step) {
	if !strings.HasPrefix(s.Name, "mcp__") {
		return
	}
	if m := mcpStarted.FindStringSubmatch(s.Result); m != nil {
		if r.mcpTasks == nil {
			r.mcpTasks = map[string]string{}
		}
		r.mcpTasks[m[1]] = s.ID
	}
}

// PendingMCP 表示还有后台 MCP 工具等着从会话记录补回结果。
func (r *Reducer) PendingMCP() bool { return len(r.mcpTasks) > 0 }

// ApplyMCPNotice 只接受 CLI 标明来源的通知。结果留在原工具步骤，不另起用户消息。
func (r *Reducer) ApplyMCPNotice(text string) bool {
	if !r.PendingMCP() {
		return false
	}
	m := mcpNotice.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return false
	}
	id, ok := r.mcpTasks[m[1]]
	if !ok {
		return false
	}
	delete(r.mcpTasks, m[1])
	ref := r.tools[id]
	s := ref.step
	s.Result = m[3]
	if m[2] == "failed" {
		s.Status = ToolFailed
	}
	s.Outcome = s.outcome()
	s.Look.HasDetail = true
	s.Look.ResultInDetail = true
	touchStep(ref.item, s)
	return true
}

package transcript

import (
	"path/filepath"
	"regexp"
	"strings"
)

var mcpStarted = regexp.MustCompile(`^MCP tool "[^"\n]+" .*?moved to the background as task ([a-zA-Z0-9_-]+)\b`)
var mcpNotice = regexp.MustCompile(`(?s)^<task-notification>\s*<task-id>([a-zA-Z0-9_-]+)</task-id>\s*<status>(completed|failed)</status>\s*<summary>MCP task [^\n]*</summary>\s*<result>\n?(.*?)\n?</result>\s*</task-notification>$`)
var mcpSavedImage = regexp.MustCompile(`([^\s\]"'` + "`" + `<>]+[/\\]tool-results[/\\]([a-zA-Z0-9._-]+\.(?:png|jpe?g|webp|gif|bmp|svg)))`)

const claudeToolResultImagePrefix = "claude-tool-result:"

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
	return r.ApplyMCPNoticeFor(text, "")
}

// ApplyMCPNoticeFor 同 ApplyMCPNotice；当 sessionFile 非空且结果提及当前会话 tool-results/ 下的图片文件时，
// 同步挂载为会话图片供界面直接展示。
func (r *Reducer) ApplyMCPNoticeFor(text, sessionFile string) bool {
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
	attachMCPResultImages(s, m[3], sessionFile)
	s.Outcome = s.outcome()
	s.Look.HasDetail = true
	s.Look.ResultInDetail = true
	touchStep(ref.item, s)
	return true
}

func attachMCPResultImages(s *Step, result, sessionFile string) {
	if sessionFile == "" || !strings.HasSuffix(sessionFile, ".jsonl") {
		return
	}
	toolResultsDir := filepath.Clean(filepath.Join(strings.TrimSuffix(sessionFile, ".jsonl"), "tool-results"))
	seen := map[string]bool{}
	for _, img := range s.Images {
		if img.Ref != "" {
			seen[img.Ref] = true
		}
	}
	for _, match := range mcpSavedImage.FindAllStringSubmatch(result, -1) {
		rawPath, name := match[1], match[2]
		if filepath.Clean(rawPath) != filepath.Join(toolResultsDir, name) {
			continue
		}
		ref := claudeToolResultImagePrefix + name
		if seen[ref] {
			continue
		}
		seen[ref] = true
		s.Images = append(s.Images, Image{Kind: "session", File: sessionFile, Ref: ref})
	}
}

package codexitem

import "strings"

var xmlEntityUnescaper = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")

// DeliveredPromptPreview 返回委派或定时任务开篇提示的摘要正文；中途插话（isSteer）或普通 toolResult 返回空串。
func (it Item) DeliveredPromptPreview() string {
	if it.IsSteer {
		return ""
	}
	return it.DeliveredPromptText()
}

// DeliveredPromptText 从 Codex 0.180.0 的 functionCallOutput 委派或定时任务条目中提取可展示的提示正文，
// 普通 toolResult 或无法识别的定时任务原文一律返回空串，避免泄露自动化内存路径与运行元数据。
func (it Item) DeliveredPromptText() string {
	if it.Type != "functionCallOutput" || strings.TrimSpace(it.Output) == "" {
		return ""
	}
	if it.Kind == "toolResult" {
		return ""
	}
	if isAutomationPrompt(it.Kind, it.Namespace, it.Tool) {
		if instr := extractAutomationInstructions(it.Output); strings.TrimSpace(instr) != "" {
			return instr
		}
		return ""
	}
	if isDelegationPrompt(it.Kind, it.Namespace, it.Tool) {
		if body, ok := unwrapDelegationEnvelope(it.Output); ok {
			if strings.TrimSpace(body) != "" {
				return body
			}
			return ""
		}
		return it.Output
	}
	return ""
}

func isAutomationPrompt(kind, namespace, name string) bool {
	if kind == "automation" {
		return true
	}
	if kind != "" {
		return false
	}
	return (namespace == "agent" && name == "automation_run") ||
		(namespace == "codex_app" && name == "automation_update")
}

func isDelegationPrompt(kind, namespace, name string) bool {
	if kind == "delegation" {
		return true
	}
	if kind != "" {
		return false
	}
	return (namespace == "codex_app" || namespace == "codex_tui") &&
		(name == "create_thread" || name == "send_message_to_thread")
}

func extractAutomationInstructions(text string) string {
	if instr := extractCronInstructions(text); instr != "" {
		return instr
	}
	return extractHeartbeatInstructions(text)
}

func extractCronInstructions(text string) string {
	parts := strings.SplitN(text, "\n", 6)
	if len(parts) < 6 {
		return ""
	}
	if !strings.HasPrefix(parts[0], "Automation: ") ||
		!strings.HasPrefix(parts[1], "Automation ID: ") ||
		!strings.HasPrefix(parts[2], "Automation memory: ") ||
		!strings.HasPrefix(parts[3], "Last run: ") ||
		strings.TrimSpace(parts[4]) != "" {
		return ""
	}
	instr := parts[5]
	// 防止多行任务名伪造头字段而暴露真实内存路径。
	if strings.Contains(instr, "\nAutomation memory: ") && strings.Contains(instr, "\nLast run: ") {
		return ""
	}
	return instr
}

func extractHeartbeatInstructions(text string) string {
	body, ok := strings.CutPrefix(strings.TrimSpace(text), "<heartbeat>")
	if !ok {
		return ""
	}
	body, ok = strings.CutSuffix(body, "</heartbeat>")
	if !ok {
		return ""
	}
	fields := strings.TrimSpace(body)
	if rest, hasID := strings.CutPrefix(fields, "<automation_id>"); hasID {
		_, after, found := strings.Cut(rest, "</automation_id>")
		if !found {
			return ""
		}
		fields = strings.TrimLeft(after, " \t\r\n")
	}
	rest, ok := strings.CutPrefix(fields, "<current_time_iso>")
	if !ok {
		return ""
	}
	_, afterTime, ok := strings.Cut(rest, "</current_time_iso>")
	if !ok {
		return ""
	}
	instr, ok := strings.CutPrefix(strings.TrimLeft(afterTime, " \t\r\n"), "<instructions>")
	if !ok {
		return ""
	}
	instr, ok = strings.CutSuffix(instr, "</instructions>")
	if !ok {
		return ""
	}
	if opening, tail, hasNL := strings.Cut(instr, "\n"); hasNL && strings.TrimSpace(opening) == "" {
		if idx := strings.LastIndexByte(tail, '\n'); idx >= 0 && strings.TrimSpace(tail[idx+1:]) == "" {
			return strings.TrimSuffix(tail[:idx], "\r")
		}
	}
	return instr
}

func unwrapDelegationEnvelope(text string) (string, bool) {
	body, ok := strings.CutPrefix(strings.TrimSpace(text), "<codex_delegation>")
	if !ok {
		return "", false
	}
	body, ok = strings.CutSuffix(body, "</codex_delegation>")
	if !ok {
		return "", false
	}
	body = strings.TrimSpace(body)
	rest, ok := strings.CutPrefix(body, "<source_thread_id>")
	if !ok {
		return "", false
	}
	_, afterSrc, ok := strings.Cut(rest, "</source_thread_id>")
	if !ok {
		return "", false
	}
	_, afterInput, ok := strings.Cut(afterSrc, "<input>")
	if !ok {
		return "", false
	}
	inner, ok := strings.CutSuffix(afterInput, "</input>")
	if !ok {
		return "", false
	}
	return xmlEntityUnescaper.Replace(inner), true
}

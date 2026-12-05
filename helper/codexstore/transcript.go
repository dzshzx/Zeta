package codexstore

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// Summary 是 Codex 会话的概要信息，对应 Zeta 会话列表的一项。
type Summary struct {
	ID      string
	File    string
	Cwd     string
	Title   string
	Preview string
	Updated int64
	Created int64
	Replied int64
	Model   string
}

// Timeline 是解析 rollout 文件后得到的统一事件流（格式与 helper/history.go 一致）。
type Timeline struct {
	Events []map[string]any
	Owners []any
	Model  string
	Effort string
}

type rolloutLine struct {
	Ordinal   int             `json:"ordinal"`
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type sessionMetaPayload struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	Timestamp string `json:"timestamp"`
}

type turnContextPayload struct {
	TurnID string `json:"turn_id"`
	Cwd    string `json:"cwd"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

type responseItemPayload struct {
	Type          string          `json:"type"`
	Role          string          `json:"role"`
	Content       json.RawMessage `json:"content"`
	Summary       json.RawMessage `json:"summary"`
	CallID        string          `json:"call_id"`
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Arguments     string          `json:"arguments"`
	Input         json.RawMessage `json:"input"`
	Output        json.RawMessage `json:"output"`
	Action        json.RawMessage `json:"action"`
	Query         string          `json:"query"`
	RevisedPrompt string          `json:"revised_prompt"`
	Result        string          `json:"result"`
}

type eventMsgPayload struct {
	Type             string `json:"type"`
	Message          string `json:"message"`
	LastAgentMessage string `json:"last_agent_message"`
	Info             *struct {
		LastTokenUsage  *tokenUsageFields `json:"last_token_usage"`
		TotalTokenUsage *tokenUsageFields `json:"total_token_usage"`
	} `json:"info"`
}

type tokenUsageFields struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
	TotalTokens           int64 `json:"total_tokens"`
}

// Summarize 扫描 rollout 文件（.jsonl 或 .jsonl.zst）并结合 session_index.jsonl 生成会话概要。
func Summarize(codexDir, path string) (Summary, bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return Summary{}, false, err
	}
	parsedDir, id, ok := ParseTranscriptPath(path)
	if !ok {
		return Summary{}, false, nil
	}
	if codexDir == "" {
		codexDir = parsedDir
	}
	rr, err := openRollout(path)
	if err != nil {
		return Summary{}, false, err
	}
	defer rr.Close()

	var (
		cwd     string
		model   string
		preview string
		created int64
		replied int64
	)

	for {
		raw, rerr := rr.nextLine()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return Summary{}, false, rerr
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) != nil {
			continue
		}
		ts := parseTimestampMillis(rl.Timestamp)
		if created == 0 && ts > 0 {
			created = ts
		}
		switch rl.Type {
		case "session_meta":
			var m sessionMetaPayload
			if json.Unmarshal(rl.Payload, &m) == nil {
				if m.Cwd != "" {
					cwd = m.Cwd
				}
				if mts := parseTimestampMillis(m.Timestamp); mts > 0 && (created == 0 || mts < created) {
					created = mts
				}
			}
		case "turn_context":
			var tc turnContextPayload
			if json.Unmarshal(rl.Payload, &tc) == nil {
				if tc.Cwd != "" && cwd == "" {
					cwd = tc.Cwd
				}
				if tc.Model != "" {
					model = tc.Model
				}
			}
		case "response_item":
			var ri responseItemPayload
			if json.Unmarshal(rl.Payload, &ri) != nil {
				continue
			}
			if ri.Type == "message" {
				text := extractContentText(ri.Content)
				switch ri.Role {
				case "user":
					if preview == "" && text != "" && !isInternalUserContext(text) {
						preview = truncateRunes(squashSpaces(text), 200)
					}
				case "assistant":
					if text != "" && ts > replied {
						replied = ts
					}
				}
			}
		case "event_msg":
			var ev eventMsgPayload
			if json.Unmarshal(rl.Payload, &ev) != nil {
				continue
			}
			switch ev.Type {
			case "user_message":
				if preview == "" && ev.Message != "" && !isInternalUserContext(ev.Message) {
					preview = truncateRunes(squashSpaces(ev.Message), 200)
				}
			case "agent_message", "task_complete":
				if (ev.Message != "" || ev.LastAgentMessage != "") && ts > replied {
					replied = ts
				}
			}
		}
	}

	updated := fi.ModTime().UnixMilli()
	if created == 0 {
		created = updated
	}
	if replied == 0 {
		replied = created
	}
	title := ReadTitle(codexDir, id)
	return Summary{
		ID:      id,
		File:    path,
		Cwd:     cwd,
		Title:   title,
		Preview: preview,
		Updated: updated,
		Created: created,
		Replied: replied,
		Model:   model,
	}, true, nil
}

// ReadTimeline 将 Codex rollout 文件解析为 Zeta 统一的事件流。
func ReadTimeline(path string) (*Timeline, error) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, err
	}
	defer rr.Close()

	tl := &Timeline{}
	var (
		seq          int
		currentModel string
		lastUsage    map[string]any
	)
	nextUUID := func() string {
		seq++
		return fmt.Sprintf("codex-%d", seq)
	}
	addEvent := func(ev map[string]any) {
		uid := nextUUID()
		ev["uuid"] = uid
		tl.Events = append(tl.Events, ev)
		tl.Owners = append(tl.Owners, uid)
	}

	for {
		raw, rerr := rr.nextLine()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, rerr
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) != nil {
			continue
		}
		switch rl.Type {
		case "turn_context":
			var tc turnContextPayload
			if json.Unmarshal(rl.Payload, &tc) == nil {
				if tc.Model != "" {
					currentModel = tc.Model
					tl.Model = tc.Model
				}
				if tc.Effort != "" {
					tl.Effort = tc.Effort
				}
			}
		case "compacted":
			addEvent(map[string]any{
				"type":      "system",
				"subtype":   "compact_boundary",
				"timestamp": rl.Timestamp,
			})
		case "event_msg":
			var ev eventMsgPayload
			if json.Unmarshal(rl.Payload, &ev) != nil {
				continue
			}
			if ev.Type == "token_count" && ev.Info != nil {
				tu := ev.Info.LastTokenUsage
				if tu == nil {
					tu = ev.Info.TotalTokenUsage
				}
				if tu != nil {
					lastUsage = map[string]any{
						"input_tokens":            tu.InputTokens,
						"cache_read_input_tokens": tu.CachedInputTokens,
						"output_tokens":           tu.OutputTokens + tu.ReasoningOutputTokens,
					}
				}
			}
		case "response_item":
			var ri responseItemPayload
			if json.Unmarshal(rl.Payload, &ri) != nil {
				continue
			}
			switch ri.Type {
			case "message":
				if ri.Role == "user" {
					text := extractContentText(ri.Content)
					if text == "" || isInternalUserContext(text) {
						continue
					}
					addEvent(map[string]any{
						"type":      "user",
						"timestamp": rl.Timestamp,
						"message": map[string]any{
							"role":    "user",
							"content": text,
						},
					})
				} else if ri.Role == "assistant" {
					text := extractContentText(ri.Content)
					if text == "" {
						continue
					}
					msg := map[string]any{
						"role":        "assistant",
						"model":       currentModel,
						"stop_reason": "end_turn",
						"content": []any{
							map[string]any{"type": "text", "text": text},
						},
					}
					if lastUsage != nil {
						msg["usage"] = lastUsage
						lastUsage = nil
					}
					addEvent(map[string]any{
						"type":      "assistant",
						"timestamp": rl.Timestamp,
						"message":   msg,
					})
				}
			case "reasoning":
				text := cmp.Or(extractContentText(ri.Summary), extractContentText(ri.Content))
				if text == "" {
					continue
				}
				addEvent(map[string]any{
					"type":      "assistant",
					"timestamp": rl.Timestamp,
					"message": map[string]any{
						"role":  "assistant",
						"model": currentModel,
						"content": []any{
							map[string]any{"type": "thinking", "thinking": text},
						},
					},
				})
			case "function_call", "custom_tool_call":
				callID := cmp.Or(ri.CallID, fmt.Sprintf("codex-call-%d", seq+1))
				input := decodeToolInputFor(ri.Name, ri.Arguments, ri.Input)
				addEvent(map[string]any{
					"type":      "assistant",
					"timestamp": rl.Timestamp,
					"message": map[string]any{
						"role":        "assistant",
						"model":       currentModel,
						"stop_reason": "tool_use",
						"content": []any{
							map[string]any{
								"type":  "tool_use",
								"id":    callID,
								"name":  ri.Name,
								"input": input,
							},
						},
					},
				})
			case "function_call_output", "custom_tool_call_output":
				callID := cmp.Or(ri.CallID, fmt.Sprintf("codex-call-%d", seq))
				outText := decodeToolOutput(ri.Output)
				addEvent(map[string]any{
					"type":      "user",
					"timestamp": rl.Timestamp,
					"message": map[string]any{
						"role": "user",
						"content": []any{
							map[string]any{
								"type":        "tool_result",
								"tool_use_id": callID,
								"content":     outText,
							},
						},
					},
				})
			case "web_search_call":
				callID := cmp.Or(ri.CallID, ri.ID, fmt.Sprintf("codex-ws-%d", seq+1))
				var act struct {
					Type  string `json:"type"`
					Query string `json:"query"`
					URL   string `json:"url"`
				}
				if len(ri.Action) > 0 {
					_ = json.Unmarshal(ri.Action, &act)
				}
				toolName := "web_search"
				in := map[string]any{"query": cmp.Or(act.Query, ri.Query)}
				if act.Type == "open_page" || act.Type == "openPage" {
					toolName = "_fetch"
					in = map[string]any{"url": cmp.Or(act.URL, ri.Query)}
				}
				addEvent(map[string]any{
					"type":      "assistant",
					"timestamp": rl.Timestamp,
					"message": map[string]any{
						"role":        "assistant",
						"model":       currentModel,
						"stop_reason": "tool_use",
						"content": []any{
							map[string]any{"type": "tool_use", "id": callID, "name": toolName, "input": in},
						},
					},
				})
			case "local_shell_call":
				callID := cmp.Or(ri.CallID, ri.ID, fmt.Sprintf("codex-sh-%d", seq+1))
				var act struct {
					Command []string `json:"command"`
					Workdir string   `json:"working_directory"`
				}
				if len(ri.Action) > 0 {
					_ = json.Unmarshal(ri.Action, &act)
				}
				in := map[string]any{"command": strings.Join(act.Command, " ")}
				if act.Workdir != "" {
					in["workdir"] = act.Workdir
				}
				addEvent(map[string]any{
					"type":      "assistant",
					"timestamp": rl.Timestamp,
					"message": map[string]any{
						"role":        "assistant",
						"model":       currentModel,
						"stop_reason": "tool_use",
						"content": []any{
							map[string]any{"type": "tool_use", "id": callID, "name": "shell_command", "input": in},
						},
					},
				})
			case "image_generation_call":
				callID := cmp.Or(ri.CallID, ri.ID, fmt.Sprintf("codex-img-%d", seq+1))
				in := map[string]any{}
				if ri.RevisedPrompt != "" {
					in["revisedPrompt"] = ri.RevisedPrompt
				}
				addEvent(map[string]any{
					"type":      "assistant",
					"timestamp": rl.Timestamp,
					"message": map[string]any{
						"role":        "assistant",
						"model":       currentModel,
						"stop_reason": "tool_use",
						"content": []any{
							map[string]any{"type": "tool_use", "id": callID, "name": "image_generation", "input": in},
						},
					},
				})
				if ri.Result != "" {
					addEvent(map[string]any{
						"type":      "user",
						"timestamp": rl.Timestamp,
						"message": map[string]any{
							"role": "user",
							"content": []any{
								map[string]any{"type": "tool_result", "tool_use_id": callID, "content": ri.Result},
							},
						},
					})
				}
			}
		}
	}
	return tl, nil
}

// SearchTranscript 在 Codex rollout 记录中搜索关键词 needle（调用方传入小写），返回第一处命中的角色与正文。
func SearchTranscript(ctx context.Context, path, needle string) (role, text string, ok bool) {
	if needle == "" {
		return "", "", false
	}
	rr, err := openRollout(path)
	if err != nil {
		return "", "", false
	}
	defer rr.Close()

	for i := 0; ; i++ {
		if i&255 == 0 && ctx != nil && ctx.Err() != nil {
			return "", "", false
		}
		raw, rerr := rr.nextLine()
		if rerr == io.EOF {
			return "", "", false
		}
		if rerr != nil {
			return "", "", false
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) != nil || rl.Type != "response_item" {
			continue
		}
		var ri responseItemPayload
		if json.Unmarshal(rl.Payload, &ri) != nil || ri.Type != "message" {
			continue
		}
		if ri.Role != "user" && ri.Role != "assistant" {
			continue
		}
		t := extractContentText(ri.Content)
		if t == "" || (ri.Role == "user" && isInternalUserContext(t)) {
			continue
		}
		if strings.Contains(strings.ToLower(t), needle) {
			return ri.Role, t, true
		}
	}
}

func extractContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var texts []string
	for _, p := range parts {
		if t := strings.TrimSpace(p.Text); t != "" {
			texts = append(texts, t)
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

func decodeToolInputFor(name, arguments string, rawInput json.RawMessage) map[string]any {
	out := map[string]any{}
	var rawStr string
	if len(rawInput) > 0 {
		if json.Unmarshal(rawInput, &out) == nil {
			return out
		}
		if json.Unmarshal(rawInput, &rawStr) == nil && rawStr != "" {
			if json.Unmarshal([]byte(rawStr), &out) == nil {
				return out
			}
		}
	}
	if rawStr == "" && arguments != "" {
		if json.Unmarshal([]byte(arguments), &out) == nil {
			return out
		}
		rawStr = arguments
	}
	if rawStr == "" {
		return out
	}
	switch name {
	case "exec":
		return map[string]any{"command": rawStr}
	case "apply_patch":
		m := map[string]any{"patch": rawStr}
		if p := extractApplyPatchPath(rawStr); p != "" {
			m["path"] = p
		}
		return m
	default:
		return map[string]any{"input": rawStr}
	}
}

func extractApplyPatchPath(patch string) string {
	for _, line := range strings.Split(patch, "\n") {
		line = strings.TrimSpace(line)
		for _, prefix := range []string{"*** Update File: ", "*** Add File: ", "*** Delete File: "} {
			if p, ok := strings.CutPrefix(line, prefix); ok {
				return strings.TrimSpace(p)
			}
		}
	}
	return ""
}

func decodeToolOutput(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

func isInternalUserContext(text string) bool {
	trimmed := strings.TrimSpace(text)
	return strings.HasPrefix(trimmed, "<environment_context>") ||
		strings.HasPrefix(trimmed, "<INSTRUCTIONS>") ||
		strings.HasPrefix(trimmed, "<user_instructions>")
}

func parseTimestampMillis(s string) int64 {
	if s == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixMilli()
	}
	return 0
}

func squashSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes])
}

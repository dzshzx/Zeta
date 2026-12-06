package codexstore

import (
	"bytes"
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

type summaryAcc struct {
	cwd     string
	model   string
	preview string
	created int64
	replied int64
}

func mayAffectSummary(raw []byte) bool {
	if bytes.Contains(raw, []byte(`"session_meta"`)) || bytes.Contains(raw, []byte(`"turn_context"`)) {
		return true
	}
	if bytes.Contains(raw, []byte(`"response_item"`)) {
		return bytes.Contains(raw, []byte(`"message"`))
	}
	if bytes.Contains(raw, []byte(`"event_msg"`)) {
		return bytes.Contains(raw, []byte(`"user_message"`)) ||
			bytes.Contains(raw, []byte(`"agent_message"`)) ||
			bytes.Contains(raw, []byte(`"task_complete"`))
	}
	return false
}

func (a *summaryAcc) consumeLine(rl rolloutLine) {
	ts := parseTimestampMillis(rl.Timestamp)
	if a.created == 0 && ts > 0 {
		a.created = ts
	}
	switch rl.Type {
	case "session_meta":
		a.consumeSessionMeta(rl.Payload)
	case "turn_context":
		a.consumeTurnContext(rl.Payload)
	case "response_item":
		a.consumeResponseItem(rl.Payload, ts)
	case "event_msg":
		a.consumeEventMsg(rl.Payload, ts)
	}
}

func (a *summaryAcc) consumeSessionMeta(raw json.RawMessage) {
	var m sessionMetaPayload
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	if m.Cwd != "" {
		a.cwd = m.Cwd
	}
	if mts := parseTimestampMillis(m.Timestamp); mts > 0 && (a.created == 0 || mts < a.created) {
		a.created = mts
	}
}

func (a *summaryAcc) consumeTurnContext(raw json.RawMessage) {
	var tc turnContextPayload
	if json.Unmarshal(raw, &tc) != nil {
		return
	}
	if tc.Cwd != "" && a.cwd == "" {
		a.cwd = tc.Cwd
	}
	if tc.Model != "" {
		a.model = tc.Model
	}
}

func (a *summaryAcc) consumeResponseItem(raw json.RawMessage, ts int64) {
	var ri responseItemPayload
	if json.Unmarshal(raw, &ri) != nil || ri.Type != "message" {
		return
	}
	text := extractContentText(ri.Content)
	if ri.Role == "user" && a.preview == "" && text != "" && !isInternalUserContext(text) {
		a.preview = truncateRunes(squashSpaces(text), 200)
	} else if ri.Role == "assistant" && text != "" && ts > a.replied {
		a.replied = ts
	}
}

func (a *summaryAcc) consumeEventMsg(raw json.RawMessage, ts int64) {
	var ev eventMsgPayload
	if json.Unmarshal(raw, &ev) != nil {
		return
	}
	switch ev.Type {
	case "user_message":
		if a.preview == "" && ev.Message != "" && !isInternalUserContext(ev.Message) {
			a.preview = truncateRunes(squashSpaces(ev.Message), 200)
		}
	case "agent_message", "task_complete":
		if (ev.Message != "" || ev.LastAgentMessage != "") && ts > a.replied {
			a.replied = ts
		}
	}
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

	var acc summaryAcc
	for {
		raw, rerr := rr.nextLine()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return Summary{}, false, rerr
		}
		if acc.created > 0 && !mayAffectSummary(raw) {
			continue
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) == nil {
			acc.consumeLine(rl)
		}
	}

	updated := fi.ModTime().UnixMilli()
	created := cmp.Or(acc.created, updated)
	replied := cmp.Or(acc.replied, created)
	return Summary{
		ID:      id,
		File:    path,
		Cwd:     acc.cwd,
		Title:   ReadTitle(codexDir, id),
		Preview: acc.preview,
		Updated: updated,
		Created: created,
		Replied: replied,
		Model:   acc.model,
	}, true, nil
}

type timelineBuilder struct {
	tl           *Timeline
	seq          int
	currentModel string
	lastUsage    map[string]any
}

func (b *timelineBuilder) addEvent(ev map[string]any) {
	b.seq++
	uid := fmt.Sprintf("codex-%d", b.seq)
	ev["uuid"] = uid
	b.tl.Events = append(b.tl.Events, ev)
	b.tl.Owners = append(b.tl.Owners, uid)
}

func (b *timelineBuilder) addToolUse(ts, callID, name string, input map[string]any) {
	b.addEvent(map[string]any{
		"type":      "assistant",
		"timestamp": ts,
		"message": map[string]any{
			"role":        "assistant",
			"model":       b.currentModel,
			"stop_reason": "tool_use",
			"content": []any{
				map[string]any{"type": "tool_use", "id": callID, "name": name, "input": input},
			},
		},
	})
}

func (b *timelineBuilder) addToolResult(ts, callID, outText string) {
	b.addEvent(map[string]any{
		"type":      "user",
		"timestamp": ts,
		"message": map[string]any{
			"role": "user",
			"content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": callID, "content": outText},
			},
		},
	})
}

func (b *timelineBuilder) consumeLine(rl rolloutLine) {
	switch rl.Type {
	case "turn_context":
		var tc turnContextPayload
		if json.Unmarshal(rl.Payload, &tc) == nil {
			if tc.Model != "" {
				b.currentModel = tc.Model
				b.tl.Model = tc.Model
			}
			if tc.Effort != "" {
				b.tl.Effort = tc.Effort
			}
		}
	case "compacted":
		b.addEvent(map[string]any{
			"type":      "system",
			"subtype":   "compact_boundary",
			"timestamp": rl.Timestamp,
		})
	case "event_msg":
		b.consumeTokenCount(rl.Payload)
	case "response_item":
		b.consumeResponseItem(rl.Timestamp, rl.Payload)
	}
}

func (b *timelineBuilder) consumeTokenCount(raw json.RawMessage) {
	var ev eventMsgPayload
	if json.Unmarshal(raw, &ev) != nil || ev.Type != "token_count" || ev.Info == nil {
		return
	}
	tu := ev.Info.LastTokenUsage
	if tu == nil {
		tu = ev.Info.TotalTokenUsage
	}
	if tu == nil {
		return
	}
	b.lastUsage = map[string]any{
		"input_tokens":            max(tu.InputTokens-tu.CachedInputTokens, 0),
		"cache_read_input_tokens": tu.CachedInputTokens,
		"output_tokens":           tu.OutputTokens,
	}
}

func (b *timelineBuilder) consumeMessage(ts string, ri responseItemPayload) {
	text := extractContentText(ri.Content)
	if text == "" {
		return
	}
	switch ri.Role {
	case "user":
		if isInternalUserContext(text) {
			return
		}
		b.addEvent(map[string]any{
			"type":      "user",
			"timestamp": ts,
			"message":   map[string]any{"role": "user", "content": text},
		})
	case "assistant":
		msg := map[string]any{
			"role":        "assistant",
			"model":       b.currentModel,
			"stop_reason": "end_turn",
			"content":     []any{map[string]any{"type": "text", "text": text}},
		}
		if b.lastUsage != nil {
			msg["usage"] = b.lastUsage
			b.lastUsage = nil
		}
		b.addEvent(map[string]any{"type": "assistant", "timestamp": ts, "message": msg})
	}
}

func (b *timelineBuilder) consumeResponseItem(ts string, raw json.RawMessage) {
	var ri responseItemPayload
	if json.Unmarshal(raw, &ri) != nil {
		return
	}
	switch ri.Type {
	case "message":
		b.consumeMessage(ts, ri)
	case "reasoning":
		if text := cmp.Or(extractContentText(ri.Summary), extractContentText(ri.Content)); text != "" {
			b.addEvent(map[string]any{
				"type":      "assistant",
				"timestamp": ts,
				"message": map[string]any{
					"role":    "assistant",
					"model":   b.currentModel,
					"content": []any{map[string]any{"type": "thinking", "thinking": text}},
				},
			})
		}
	case "function_call", "custom_tool_call":
		callID := cmp.Or(ri.CallID, fmt.Sprintf("codex-call-%d", b.seq+1))
		b.addToolUse(ts, callID, ri.Name, decodeToolInputFor(ri.Name, ri.Arguments, ri.Input))
	case "function_call_output", "custom_tool_call_output":
		callID := cmp.Or(ri.CallID, fmt.Sprintf("codex-call-%d", b.seq))
		b.addToolResult(ts, callID, decodeToolOutput(ri.Output))
	case "web_search_call":
		b.consumeWebSearchCall(ts, ri)
	case "local_shell_call":
		b.consumeLocalShellCall(ts, ri)
	case "image_generation_call":
		b.consumeImageGenCall(ts, ri)
	}
}

func (b *timelineBuilder) consumeWebSearchCall(ts string, ri responseItemPayload) {
	callID := cmp.Or(ri.CallID, ri.ID, fmt.Sprintf("codex-ws-%d", b.seq+1))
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
	b.addToolUse(ts, callID, toolName, in)
}

func (b *timelineBuilder) consumeLocalShellCall(ts string, ri responseItemPayload) {
	callID := cmp.Or(ri.CallID, ri.ID, fmt.Sprintf("codex-sh-%d", b.seq+1))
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
	b.addToolUse(ts, callID, "shell_command", in)
}

func (b *timelineBuilder) consumeImageGenCall(ts string, ri responseItemPayload) {
	callID := cmp.Or(ri.CallID, ri.ID, fmt.Sprintf("codex-img-%d", b.seq+1))
	in := map[string]any{}
	if ri.RevisedPrompt != "" {
		in["revisedPrompt"] = ri.RevisedPrompt
	}
	b.addToolUse(ts, callID, "image_generation", in)
	if ri.Result != "" {
		b.addToolResult(ts, callID, ri.Result)
	}
}

// ReadTimeline 将 Codex rollout 文件解析为 Zeta 统一的事件流。
func ReadTimeline(path string) (*Timeline, error) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, err
	}
	defer rr.Close()

	b := &timelineBuilder{tl: &Timeline{}}
	for {
		raw, rerr := rr.nextLine()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, rerr
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) == nil {
			b.consumeLine(rl)
		}
	}
	return b.tl, nil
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
		if !bytes.Contains(raw, []byte(`"response_item"`)) || !bytes.Contains(raw, []byte(`"message"`)) {
			continue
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

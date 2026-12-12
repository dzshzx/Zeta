package codexstore

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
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

// Timeline 是解析 rollout 文件后得到的强类型事件流（直接输出 conv.HistoryEvent）。
type Timeline struct {
	Events        []conv.HistoryEvent
	Owners        []string
	Model         string
	Effort        string
	codexDir      string
	sessionID     string
	mainTokens    usage.Tokens
	usageEvents   []usageEvent
	openTurnID    string
	subagentCalls []subagentCallRecord
}

type rolloutLine struct {
	Ordinal   int             `json:"ordinal"`
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type sessionMetaPayload struct {
	ID            string          `json:"id"`
	SessionID     string          `json:"session_id"`
	Cwd           string          `json:"cwd"`
	Timestamp     string          `json:"timestamp"`
	AgentNickname string          `json:"agent_nickname"`
	AgentRole     string          `json:"agent_role"`
	Source        json.RawMessage `json:"source"`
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
	Server        string          `json:"server"`
	ServerLabel   string          `json:"server_label"`
	Tool          string          `json:"tool"`
	Arguments     json.RawMessage `json:"arguments"`
	Input         json.RawMessage `json:"input"`
	Output        json.RawMessage `json:"output"`
	Action        json.RawMessage `json:"action"`
	Query         string          `json:"query"`
	RevisedPrompt string          `json:"revised_prompt"`
	Result        json.RawMessage `json:"result"`
}

type eventMsgPayload struct {
	TurnID           string `json:"turn_id"`
	Type             string `json:"type"`
	Message          string `json:"message"`
	LastAgentMessage string `json:"last_agent_message"`
	Info             *struct {
		ModelContextWindow int64             `json:"model_context_window"`
		LastTokenUsage     *tokenUsageFields `json:"last_token_usage"`
		TotalTokenUsage    *tokenUsageFields `json:"total_token_usage"`
	} `json:"info"`
}

type tokenUsageFields struct {
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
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
		if _, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
			text = body
		}
		if text != "" {
			a.preview = fsutil.RunePrefix(fsutil.Squash(transcript.FormatShellPreview(text)), 200)
		}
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
			msg := ev.Message
			if _, body, ok := sessionproto.ParseZetaPeerEnvelope(msg); ok {
				msg = body
			}
			if msg != "" {
				a.preview = fsutil.RunePrefix(fsutil.Squash(transcript.FormatShellPreview(msg)), 200)
			}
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
	collectUsage    bool
	tl              *Timeline
	codexDir        string
	threads         subAgentThreads
	seq             int
	currentModel    string
	currentEffort   string
	turnID          string
	pendingSubagent map[string]subagentCallSpec
}

// 用量与可见消息分开记录。请求可能只调用工具，也可能在最后一条文字回复之后才上报用量。
type usageEvent struct {
	sample    usage.CodexUsage
	childCall string
	compact   bool
}

const compactBoundary = `{"type":"system","subtype":"compact_boundary"}`

// FullUsage 汇总所有轮次，不受消息列表分页影响。
func (tl *Timeline) FullUsage(children map[string]map[string][3]int64) *usage.Tracker {
	t := usage.New()
	for _, ev := range tl.usageEvents {
		switch {
		case ev.compact:
			t.ObserveHistory([]byte(compactBoundary))
		case ev.childCall != "":
			models := children[ev.childCall]
			for _, model := range slices.Sorted(maps.Keys(models)) {
				v := models[model]
				t.AddCodexChild(ev.sample.TurnID, model, usage.Tokens{Input: v[0], Output: v[1], CacheRead: v[2]})
			}
		default:
			t.ObserveCodex(ev.sample)
		}
	}
	t.ResumeCodexTurn(tl.openTurnID)
	return t
}

func (b *timelineBuilder) addEvent(ev conv.HistoryEvent) {
	b.seq++
	uid := fmt.Sprintf("codex-%d", b.seq)
	ev.UUID = uid
	b.tl.Events = append(b.tl.Events, ev)
	b.tl.Owners = append(b.tl.Owners, uid)
}

func (b *timelineBuilder) addToolUse(ts int64, callID, name string, input map[string]any) {
	msgID := fmt.Sprintf("codex-msg-%d", b.seq+1)
	b.addEvent(conv.HistoryEvent{
		Type:      "assistant",
		Timestamp: ts,
		Effort:    b.currentEffort,
		Message: &transcript.Message{
			ID:    msgID,
			Model: b.currentModel,
			Content: transcript.Content{
				Blocks: []transcript.Block{{
					Type:  "tool_use",
					ID:    callID,
					Name:  name,
					Input: fsutil.MarshalRaw(input),
				}},
			},
		},
	})
}

func (b *timelineBuilder) addToolResult(ts int64, callID, outText string, res *transcript.ToolUseResult) {
	b.addEvent(conv.HistoryEvent{
		Type:          "user",
		Timestamp:     ts,
		ToolUseResult: res,
		Message: &transcript.Message{
			Content: transcript.Content{
				Blocks: []transcript.Block{{
					Type:      "tool_result",
					ToolUseID: callID,
					Content:   transcript.Content{Text: outText},
				}},
			},
		},
	})
}

func (b *timelineBuilder) consumeLine(rl rolloutLine) {
	ts := parseTimestampMillis(rl.Timestamp)
	switch rl.Type {
	case "turn_context":
		var tc turnContextPayload
		if json.Unmarshal(rl.Payload, &tc) == nil {
			if tc.TurnID != "" {
				b.turnID = tc.TurnID
				b.tl.openTurnID = tc.TurnID
			}
			if tc.Model != "" {
				b.currentModel = tc.Model
				b.tl.Model = tc.Model
			}
			if tc.Effort != "" {
				b.currentEffort = tc.Effort
				b.tl.Effort = tc.Effort
			}
		}
	case "compacted":
		if b.collectUsage {
			b.tl.usageEvents = append(b.tl.usageEvents, usageEvent{compact: true})
		}
		b.addEvent(conv.HistoryEvent{
			Type:      "system",
			Subtype:   "compact_boundary",
			Timestamp: ts,
			Raw:       json.RawMessage(compactBoundary),
		})
	case "event_msg":
		b.threads.observe(rl.Payload)
		if b.collectUsage {
			b.consumeTokenCount(rl.Payload)
		}
	case "response_item":
		b.consumeResponseItem(ts, rl.Payload)
	}
}

func (tu *tokenUsageFields) tokens() *usage.Tokens {
	if tu == nil {
		return nil
	}
	v := normalizeCodexTokens(tu)
	return &usage.Tokens{Input: v[0], Output: v[1], CacheRead: v[2], CacheWrite: tu.CacheWriteInputTokens}
}

func (b *timelineBuilder) consumeTokenCount(raw json.RawMessage) {
	var ev eventMsgPayload
	if json.Unmarshal(raw, &ev) != nil {
		return
	}
	switch ev.Type {
	case "task_started":
		b.turnID = ev.TurnID
		b.tl.openTurnID = ev.TurnID
	case "turn_aborted", "task_complete":
		if ev.TurnID == "" || ev.TurnID == b.tl.openTurnID {
			b.tl.openTurnID = ""
		}
	}
	if ev.Type != "token_count" || ev.Info == nil {
		return
	}
	sample := usage.CodexUsage{
		TurnID: cmp.Or(ev.TurnID, b.turnID), Model: b.currentModel, Window: ev.Info.ModelContextWindow,
		Last: ev.Info.LastTokenUsage.tokens(), Total: ev.Info.TotalTokenUsage.tokens(),
	}
	if sample.Total != nil {
		b.tl.mainTokens = *sample.Total
	} else if sample.Last != nil {
		b.tl.mainTokens = b.tl.mainTokens.Add(*sample.Last)
	}
	b.tl.usageEvents = append(b.tl.usageEvents, usageEvent{sample: sample})
}

func (b *timelineBuilder) consumeMessage(ts int64, ri responseItemPayload) {
	text := extractContentText(ri.Content)
	if text == "" {
		return
	}
	switch ri.Role {
	case "user":
		if isInternalUserContext(text) {
			return
		}
		// 旧记录没有轮次标识时才按用户消息分轮，避免把同轮追加的消息算成新一轮。
		if b.turnID == "" || strings.HasPrefix(b.turnID, "legacy-") {
			b.turnID = fmt.Sprintf("legacy-%d", b.seq+1)
		}
		var peerMeta sessionproto.PeerMeta
		var rawEnvelope string
		if meta, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
			peerMeta = meta
			rawEnvelope = text
			text = body
		}
		b.addEvent(conv.HistoryEvent{
			Type:            "user",
			Timestamp:       ts,
			Peer:            peerMeta.Name,
			PeerSession:     peerMeta.Session,
			PeerHarness:     peerMeta.Harness,
			PeerMsgID:       peerMeta.MsgID,
			PeerIsZeta:      peerMeta.IsZeta,
			RawPeerEnvelope: rawEnvelope,
			Message: &transcript.Message{
				Content: transcript.Content{
					Blocks: []transcript.Block{{Type: "text", Text: text}},
				},
			},
		})
	case "assistant":
		msgID := fmt.Sprintf("codex-msg-%d", b.seq+1)
		ev := conv.HistoryEvent{
			Type:      "assistant",
			Timestamp: ts,
			Effort:    b.currentEffort,
			Message: &transcript.Message{
				ID:    msgID,
				Model: b.currentModel,
				Content: transcript.Content{
					Blocks: []transcript.Block{{Type: "text", Text: text}},
				},
			},
		}
		b.addEvent(ev)
	}
}

func (b *timelineBuilder) consumeResponseItem(ts int64, raw json.RawMessage) {
	var ri responseItemPayload
	if json.Unmarshal(raw, &ri) != nil {
		return
	}
	switch ri.Type {
	case "message":
		b.consumeMessage(ts, ri)
	case "reasoning":
		if text := cmp.Or(extractContentText(ri.Summary), extractContentText(ri.Content)); text != "" {
			msgID := fmt.Sprintf("codex-msg-%d", b.seq+1)
			b.addEvent(conv.HistoryEvent{
				Type:      "assistant",
				Timestamp: ts,
				Effort:    b.currentEffort,
				Message: &transcript.Message{
					ID:    msgID,
					Model: b.currentModel,
					Content: transcript.Content{
						Blocks: []transcript.Block{{Type: "thinking", Thinking: text}},
					},
				},
			})
		}
	case "function_call", "custom_tool_call":
		callID := cmp.Or(ri.CallID, fmt.Sprintf("codex-call-%d", b.seq+1))
		in := decodeToolInputFor(ri.Name, ri.Arguments, ri.Input)
		if isSubagentToolName(ri.Name) {
			if b.collectUsage {
				b.tl.usageEvents = append(b.tl.usageEvents, usageEvent{sample: usage.CodexUsage{TurnID: b.turnID}, childCall: callID})
			}
			if b.pendingSubagent == nil {
				b.pendingSubagent = map[string]subagentCallSpec{}
			}
			b.pendingSubagent[callID] = extractSpawnSpec(ri.Name, in)
		}
		b.addToolUse(ts, callID, ri.Name, in)
	case "function_call_output", "custom_tool_call_output":
		callID := cmp.Or(ri.CallID, fmt.Sprintf("codex-call-%d", b.seq))
		outText := decodeToolOutput(ri.Output)
		var res *transcript.ToolUseResult
		if spec, ok := b.pendingSubagent[callID]; ok {
			delete(b.pendingSubagent, callID)
			if childID := b.threads.childOf(b.codexDir, callID, outText); childID != "" {
				res = &transcript.ToolUseResult{AgentID: childID}
				b.tl.subagentCalls = append(b.tl.subagentCalls, subagentCallRecord{
					callID:  callID,
					childID: childID,
					spec:    spec,
				})
			}
		}
		b.addToolResult(ts, callID, outText, res)
	case "web_search_call":
		b.consumeWebSearchCall(ts, ri)
	case "local_shell_call":
		b.consumeLocalShellCall(ts, ri)
	case "image_generation_call":
		b.consumeImageGenCall(ts, ri)
	case "mcp_call", "mcp_tool_call":
		b.consumeMCPCall(ts, ri)
	}
}

func (b *timelineBuilder) consumeMCPCall(ts int64, ri responseItemPayload) {
	callID := cmp.Or(ri.CallID, ri.ID, fmt.Sprintf("codex-mcp-%d", b.seq+1))
	server := cmp.Or(ri.Server, ri.ServerLabel)
	tool := cmp.Or(ri.Tool, ri.Name)
	name := tool
	if server != "" && tool != "" {
		name = "mcp__" + server + "__" + tool
	}
	if name == "" {
		name = "mcp_tool"
	}
	in := decodeToolInputFor(name, ri.Arguments, ri.Input)
	b.addToolUse(ts, callID, name, in)
	if outText := cmp.Or(decodeToolOutput(ri.Output), decodeToolOutput(ri.Result)); outText != "" {
		b.addToolResult(ts, callID, outText, nil)
	}
}

func (b *timelineBuilder) consumeWebSearchCall(ts int64, ri responseItemPayload) {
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

func (b *timelineBuilder) consumeLocalShellCall(ts int64, ri responseItemPayload) {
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

func (b *timelineBuilder) consumeImageGenCall(ts int64, ri responseItemPayload) {
	callID := cmp.Or(ri.CallID, ri.ID, fmt.Sprintf("codex-img-%d", b.seq+1))
	in := map[string]any{}
	if ri.RevisedPrompt != "" {
		in["revisedPrompt"] = ri.RevisedPrompt
	}
	b.addToolUse(ts, callID, "image_generation", in)
	if outText := decodeToolOutput(ri.Result); outText != "" {
		b.addToolResult(ts, callID, outText, nil)
	}
}

// ReadTimeline 将 Codex rollout 文件解析为 Zeta 强类型历史事件流。
func ReadTimeline(path string) (*Timeline, error) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, err
	}
	defer rr.Close()

	codexDir, sid, _ := ParseTranscriptPath(path)
	b := &timelineBuilder{
		collectUsage: true,
		tl:           &Timeline{codexDir: codexDir, sessionID: sid},
		codexDir:     codexDir,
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
		if r, txt, hit := matchRolloutSearchLine(raw, needle); hit {
			return r, txt, true
		}
	}
}

func matchRolloutSearchLine(raw []byte, needle string) (role, text string, ok bool) {
	if !bytes.Contains(raw, []byte(`"response_item"`)) || !bytes.Contains(raw, []byte(`"message"`)) {
		return "", "", false
	}
	var rl rolloutLine
	if json.Unmarshal(raw, &rl) != nil || rl.Type != "response_item" {
		return "", "", false
	}
	var ri responseItemPayload
	if json.Unmarshal(rl.Payload, &ri) != nil || ri.Type != "message" {
		return "", "", false
	}
	if ri.Role != "user" && ri.Role != "assistant" {
		return "", "", false
	}
	t := extractContentText(ri.Content)
	if t == "" {
		return "", "", false
	}
	if ri.Role == "user" {
		if isInternalUserContext(t) || strings.HasPrefix(t, "<bash-stdout>") || strings.HasPrefix(t, "<bash-stderr>") {
			return "", "", false
		}
		if _, body, ok := sessionproto.ParseZetaPeerEnvelope(t); ok {
			t = body
		}
		t = transcript.FormatShellPreview(t)
	}
	if strings.Contains(strings.ToLower(t), needle) {
		return ri.Role, t, true
	}
	return "", "", false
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

func decodeToolInputFor(name string, rawArgs, rawInput json.RawMessage) map[string]any {
	var rawStr string
	for _, raw := range []json.RawMessage{rawInput, rawArgs} {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			continue
		}
		out := map[string]any{}
		if json.Unmarshal(trimmed, &out) == nil {
			return out
		}
		var s string
		if json.Unmarshal(trimmed, &s) == nil && s != "" {
			if json.Unmarshal([]byte(s), &out) == nil {
				return out
			}
			if rawStr == "" {
				rawStr = s
			}
		}
	}
	if rawStr == "" {
		return map[string]any{}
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
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return s
	}
	return string(trimmed)
}

func isInternalUserContext(text string) bool {
	trimmed := strings.TrimSpace(text)
	return strings.HasPrefix(trimmed, "<environment_context>") ||
		strings.HasPrefix(trimmed, "<INSTRUCTIONS>") ||
		strings.HasPrefix(trimmed, "<user_instructions>") ||
		isCodexSkillInjection(trimmed)
}

func isCodexSkillInjection(trimmed string) bool {
	return strings.HasPrefix(trimmed, "<skill>") &&
		strings.HasSuffix(trimmed, "</skill>") &&
		strings.Contains(trimmed, "<name>") &&
		strings.Contains(trimmed, "<path>")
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

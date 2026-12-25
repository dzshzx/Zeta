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

	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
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
	Speed         string // 最后一次会话设置里的 service_tier，没记过会话设置时为空
	codexDir      string
	sessionID     string
	mainTokens    usage.Tokens
	usageEvents   []usageEvent
	openTurnID    string
	subagentCalls []subagentCallRecord
	auth          rolloutAuthMeta
}

type rolloutAuthMeta struct {
	sessionID        string
	rootID           string
	accountScoped    bool
	creatorAccountID string
	modelProvider    string
}

type rolloutLine struct {
	Ordinal   int             `json:"ordinal"`
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type sessionMetaPayload struct {
	ID               string          `json:"id"`
	SessionID        string          `json:"session_id"`
	Cwd              string          `json:"cwd"`
	Timestamp        string          `json:"timestamp"`
	AccountScoped    bool            `json:"account_scoped"`
	CreatorAccountID string          `json:"creator_account_id"`
	ModelProvider    string          `json:"model_provider"`
	AgentNickname    string          `json:"agent_nickname"`
	AgentRole        string          `json:"agent_role"`
	ThreadSource     string          `json:"thread_source"`
	ParentThreadID   string          `json:"parent_thread_id"`
	Source           json.RawMessage `json:"source"`
	CLIVersion       string          `json:"cli_version"`
	HistoryMode      string          `json:"history_mode"`
	HistoryBase      *historyBase    `json:"history_base"`
	// SubagentHistoryStart 是子代理自己的第一行的编号，前面的行是从父会话带来的上下文
	SubagentHistoryStart int `json:"subagent_history_start_ordinal"`
}

type turnContextPayload struct {
	TurnID      string `json:"turn_id"`
	Cwd         string `json:"cwd"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	ServiceTier string `json:"service_tier"`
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
	items    bool
	review   reviewState
	subagent bool
	cwd      string
	model    string
	preview  string
	created  int64
	replied  int64
}

func mayAffectSummary(raw []byte) bool {
	if bytes.Contains(raw, []byte(`"session_meta"`)) || bytes.Contains(raw, []byte(`"turn_context"`)) {
		return true
	}
	if bytes.Contains(raw, []byte(`"response_item"`)) {
		return bytes.Contains(raw, []byte(`"message"`))
	}
	if bytes.Contains(raw, []byte(`"event_msg"`)) {
		return fsutil.HasAny(raw, `"user_message"`, `"task_started"`, `"UserMessage"`, `"FunctionCallOutput"`, `"functionCallOutput"`, `ReviewMode"`, `"agent_message"`, `"task_complete"`)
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
	a.subagent = a.subagent || m.isSubagent()
	a.items = m.byItems()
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
	switch ri.Role {
	case "user":
		if !a.items && a.preview == "" {
			text := extractContentText(ri.Content)
			if text == "" && codexitem.CountImages(ri.Content) > 0 {
				text = locales.M("previewImage").String()
			}
			a.setPreview(text)
		}
	case "assistant":
		if ts > a.replied && extractContentText(ri.Content) != "" {
			a.replied = ts
		}
	}
}

func (a *summaryAcc) setPreview(text string) {
	if a.preview != "" || text == "" || (!a.items && isInternalUserContext(text)) || len(codexitem.ParseQuestionReply(text)) > 0 {
		return
	}
	if _, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
		text = body
	}
	if text != "" {
		a.preview = sessionproto.CleanTitle(sessionproto.PromptPreview(transcript.FormatShellPreview(text)))
	}
}

func (a *summaryAcc) consumeEventMsg(raw json.RawMessage, ts int64) {
	var ev eventMsgPayload
	if json.Unmarshal(raw, &ev) != nil {
		return
	}
	switch ev.Type {
	case "user_message":
		a.setPreview(ev.Message)
	case "item_completed":
		if a.preview != "" {
			return
		}
		if item, _, ok := parseItemEvent(raw); ok {
			if role, text := a.review.message(item); role == "user" && len(item.Replies) == 0 && !item.IsSteer {
				if text == "" && item.HasUserImage {
					text = locales.M("previewImage").String()
				}
				a.setPreview(text)
			}
		}
	case "task_started":
		a.review.turnStarted()
	case "agent_message", "task_complete":
		if (ev.Message != "" || ev.LastAgentMessage != "") && ts > a.replied {
			a.replied = ts
		}
	}
}

// Summarize 扫描 rollout 文件（.jsonl 或 .jsonl.zst）并结合 session_index.jsonl 生成会话概要；
// 子代理一类的会话不单独列出，ok 为 false，它们从派出它们的对话里看。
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
	var hasRecord bool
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
		if json.Unmarshal(raw, &rl) == nil && rl.Type != "" && len(rl.Payload) != 0 {
			hasRecord = true
			acc.consumeLine(rl)
		}
		if acc.subagent {
			return Summary{}, false, nil
		}
	}

	if !hasRecord {
		return Summary{}, false, nil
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
	collectUsage      bool
	tl                *Timeline
	codexDir          string
	threads           subAgentThreads
	seq               int
	turnID            string
	pendingSubagent   map[string]subagentCallSpec
	pendingPlan       map[string]string
	own               ownLines
	items             itemState
	line              int
	refPrefix         string
	forkDepth         int
	autoReview        bool
	auth              rolloutAuthMeta
	lastContextTokens int64
	turnsSinceCompact int
}

// 用量与可见消息分开记录。请求可能只调用工具，也可能在最后一条文字回复之后才上报用量。
type usageEvent struct {
	sample    usage.CodexUsage
	auth      rolloutAuthMeta
	childCall string
	compact   bool
}

const compactBoundary = `{"type":"system","subtype":"compact_boundary"}`

// fullUsage 汇总所有轮次，不受消息列表分页影响。
func (tl *Timeline) fullUsage(codexDir string, children map[string]childUsage, resolver *rolloutBillingResolver) *usage.Tracker {
	if codexDir == "" {
		codexDir = tl.codexDir
	}
	if resolver == nil {
		resolver = &rolloutBillingResolver{}
	}
	t := usage.New()
	for _, ev := range tl.usageEvents {
		switch {
		case ev.compact:
			t.ObserveHistory([]byte(compactBoundary))
		case ev.childCall != "":
			samples := children[ev.childCall]
			keys := slices.SortedFunc(maps.Keys(samples), func(a, b childUsageKey) int {
				return cmp.Or(cmp.Compare(a.model, b.model), cmp.Compare(a.tier, b.tier), cmp.Compare(a.billing, b.billing), cmp.Compare(a.dayMs, b.dayMs), boolCmp(a.autoReview, b.autoReview))
			})
			for _, k := range keys {
				v := samples[k]
				sample := usage.CodexUsage{TurnID: ev.sample.TurnID, Model: k.model, Tier: k.tier, Billing: k.billing, AtMs: k.dayMs, AutoApproved: k.autoReview}
				t.AddCodexChild(sample, usage.Tokens{Input: v[0], Output: v[1], CacheRead: v[2]})
			}
		default:
			sample := ev.sample
			auth := ev.auth
			if auth.sessionID == "" {
				auth = tl.auth
			}
			sample.Billing = resolver.resolve(codexDir, auth, sample.AtMs)
			t.ObserveCodex(sample)
		}
	}
	t.ResumeCodexTurn(tl.openTurnID)
	return t
}

func (b *timelineBuilder) addEvent(ev conv.HistoryEvent) {
	b.insertEvent(ev, len(b.tl.Events))
}

func (b *timelineBuilder) insertEvent(ev conv.HistoryEvent, at int) {
	b.seq++
	uid := fmt.Sprintf("codex-%d", b.seq)
	ev.UUID = uid
	b.tl.Events = slices.Insert(b.tl.Events, at, ev)
	b.tl.Owners = slices.Insert(b.tl.Owners, at, uid)
}

// startedAt 是 ts 时开始的步骤该放的位置：记录按做完的先后写，跑得久的命令要放回它开始的地方。
func (b *timelineBuilder) startedAt(ts int64) int {
	at := len(b.tl.Events)
	for ts > 0 && at > 0 && b.tl.Events[at-1].Timestamp > ts {
		at--
	}
	return at
}

func (b *timelineBuilder) addAssistantBlock(ts int64, at int, blk transcript.Block) {
	b.insertEvent(conv.HistoryEvent{
		Type:      "assistant",
		Timestamp: ts,
		Effort:    b.tl.Effort,
		Message: &transcript.Message{
			ID:      fmt.Sprintf("codex-msg-%d", b.seq+1),
			Model:   b.tl.Model,
			Content: transcript.Content{Blocks: []transcript.Block{blk}},
		},
	}, at)
}

func (b *timelineBuilder) addToolUse(ts int64, callID, name string, input map[string]any) {
	b.addAssistantBlock(ts, b.startedAt(ts), transcript.Block{Type: "tool_use", ID: callID, Name: name, Input: fsutil.MarshalRaw(input)})
}

func (b *timelineBuilder) addToolResult(ts int64, callID, outText string) {
	b.addToolResultContent(ts, callID, false, transcript.Content{Text: outText}, nil)
}

func (b *timelineBuilder) addToolResultContent(ts int64, callID string, isErr bool, content transcript.Content, res *transcript.ToolUseResult) *transcript.Block {
	blocks := []transcript.Block{{Type: "tool_result", ToolUseID: callID, IsError: isErr, Content: content}}
	b.addEvent(conv.HistoryEvent{
		Type:          "user",
		Timestamp:     ts,
		ToolUseResult: res,
		Message:       &transcript.Message{Content: transcript.Content{Blocks: blocks}},
	})
	return &blocks[0]
}

func (b *timelineBuilder) consumeRaw(raw []byte, end int) bool {
	b.line++
	var rl rolloutLine
	if json.Unmarshal(raw, &rl) != nil {
		return true
	}
	if end > 0 && rl.Ordinal >= end {
		return false
	}
	b.consumeLine(rl)
	return true
}

func (b *timelineBuilder) consumeLine(rl rolloutLine) {
	if b.own.skips(rl) {
		return
	}
	ts := parseTimestampMillis(rl.Timestamp)
	switch rl.Type {
	case "session_meta":
		var m sessionMetaPayload
		if json.Unmarshal(rl.Payload, &m) != nil {
			return
		}
		b.autoReview = b.autoReview || m.isAutoReview()
		b.auth.applySessionMeta(m, b.tl.sessionID)
		if b.forkDepth == 0 {
			b.tl.auth = b.auth
		}
		if m.HistoryBase != nil {
			b.consumeBase(*m.HistoryBase)
		}
		b.items.on, b.items.nested = m.byItems(), m.nestedItems()
	case "turn_context":
		var tc turnContextPayload
		if json.Unmarshal(rl.Payload, &tc) == nil {
			if tc.TurnID != "" {
				b.turnID = tc.TurnID
				b.tl.openTurnID = tc.TurnID
			}
			b.tl.Model = cmp.Or(tc.Model, b.tl.Model)
			b.tl.Speed = cmp.Or(tc.ServiceTier, b.tl.Speed)
			b.tl.Effort = tc.Effort
		}
	case "compacted":
		if b.collectUsage {
			b.tl.usageEvents = append(b.tl.usageEvents, usageEvent{compact: true})
		}
		var cp struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(rl.Payload, &cp)
		var preTokens *int64
		if b.lastContextTokens > 0 {
			n := b.lastContextTokens
			preTokens = &n
		}
		hasSummary := isPlaintextCompactionSummary(cp.Message)
		comp := &transcript.Compaction{
			PreTokens:    preTokens,
			CoveredTurns: b.turnsSinceCompact,
			HasSummary:   hasSummary,
			Anchor:       fmt.Sprintf("codex-line:%d", b.line),
		}
		b.addEvent(conv.HistoryEvent{
			Type:       "system",
			Subtype:    "compact_boundary",
			Timestamp:  ts,
			Raw:        json.RawMessage(compactBoundary),
			Compaction: comp,
		})
		b.turnsSinceCompact = 0
		b.lastContextTokens = 0
	case "event_msg":
		b.threads.observe(rl.Payload)
		if bytes.Contains(rl.Payload, []byte(`"item_completed"`)) {
			if b.items.on {
				b.consumeItemCompleted(ts, rl.Payload)
			}
		} else {
			if bytes.Contains(rl.Payload, []byte(`"task_started"`)) {
				b.items.review.read(rl.Payload)
			}
			b.consumeTokenCount(ts, rl.Payload)
			b.consumeThreadSettings(rl.Payload)
		}
	case "response_item":
		if b.items.on {
			b.consumeModelItem(ts, rl.Payload)
		} else {
			b.consumeResponseItem(ts, rl.Payload)
		}
	}
}

func (tu *tokenUsageFields) tokens() *usage.Tokens {
	if tu == nil {
		return nil
	}
	v := normalizeCodexTokens(tu)
	return &usage.Tokens{Input: v[0], Output: v[1], CacheRead: v[2], CacheWrite: tu.CacheWriteInputTokens}
}

// consumeThreadSettings 记下会话的模型、强度和速度档：开会话、改设置时 Codex 都会写一条 thread_settings_applied，
// 里面是完整的设置，没有 service_tier 就是标准。
type threadUsageSettings struct {
	Model           string `json:"model"`
	ModelProviderID string `json:"model_provider_id"`
	ReasoningEffort string `json:"reasoning_effort"`
	ServiceTier     string `json:"service_tier"`
}

func readThreadUsageSettings(raw json.RawMessage) *threadUsageSettings {
	if !bytes.Contains(raw, []byte(`"thread_settings_applied"`)) {
		return nil
	}
	var ev struct {
		Type           string               `json:"type"`
		ThreadSettings *threadUsageSettings `json:"thread_settings"`
	}
	if json.Unmarshal(raw, &ev) != nil || ev.Type != "thread_settings_applied" {
		return nil
	}
	return ev.ThreadSettings
}

func (b *timelineBuilder) consumeThreadSettings(raw json.RawMessage) {
	settings := readThreadUsageSettings(raw)
	if settings == nil {
		return
	}
	b.tl.Model = cmp.Or(settings.Model, b.tl.Model)
	b.tl.Effort = settings.ReasoningEffort
	b.tl.Speed = cmp.Or(settings.ServiceTier, sessionproto.SpeedStandard)
	b.auth.applyModelProvider(settings.ModelProviderID)
	if b.forkDepth == 0 {
		b.tl.auth.applyModelProvider(settings.ModelProviderID)
	}
}

func (b *timelineBuilder) consumeTokenCount(ts int64, raw json.RawMessage) {
	if !fsutil.HasAny(raw, `"task_started"`, `"turn_aborted"`, `"task_complete"`) && !(b.collectUsage && bytes.Contains(raw, []byte(`"token_count"`))) {
		return
	}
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
	if !b.collectUsage || ev.Type != "token_count" || ev.Info == nil {
		return
	}
	sample := usage.CodexUsage{
		TurnID: cmp.Or(ev.TurnID, b.turnID), Model: b.tl.Model, Effort: b.tl.Effort, Window: ev.Info.ModelContextWindow,
		Tier: b.tl.Speed, AtMs: ts, AutoApproved: b.autoReview,
		Last: ev.Info.LastTokenUsage.tokens(), Total: ev.Info.TotalTokenUsage.tokens(),
	}
	if ev.Info.LastTokenUsage != nil && ev.Info.LastTokenUsage.ReasoningOutputTokens > 0 {
		sample.ThoughtTokens = ev.Info.LastTokenUsage.ReasoningOutputTokens
	}
	if ev.Info.TotalTokenUsage != nil && ev.Info.TotalTokenUsage.ReasoningOutputTokens > 0 {
		v := ev.Info.TotalTokenUsage.ReasoningOutputTokens
		sample.TotalThoughtTokens = &v
	}
	if sample.Last != nil && sample.Last.Total() > 0 {
		b.lastContextTokens = sample.Last.Total()
	} else if sample.Total != nil && sample.Total.Total() > 0 && b.lastContextTokens == 0 {
		b.lastContextTokens = sample.Total.Total()
	}
	if sample.Total != nil {
		b.tl.mainTokens = *sample.Total
	} else if sample.Last != nil {
		b.tl.mainTokens = b.tl.mainTokens.Add(*sample.Last)
	}
	b.tl.usageEvents = append(b.tl.usageEvents, usageEvent{sample: sample, auth: b.auth})
}

func (b *timelineBuilder) consumeMessage(ts int64, ri responseItemPayload) {
	switch ri.Role {
	case "user":
		text := extractContentText(ri.Content)
		if !isInternalUserContext(text) {
			b.addUserMessage(ts, text, b.messageImages(ri.Content))
		}
	case "assistant":
		b.addAssistantMessage(ts, decodeContentText(ri.Content, true))
	}
}

func (b *timelineBuilder) addUserMessage(ts int64, text string, images []transcript.Block) {
	var peerMeta sessionproto.PeerMeta
	var rawEnvelope string
	if meta, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
		peerMeta = meta
		rawEnvelope = text
		text = body
	}
	blocks := images
	if text != "" {
		blocks = append([]transcript.Block{{Type: "text", Text: text}}, images...)
	}
	if len(blocks) == 0 {
		return
	}
	// 旧记录没有轮次标识时才按用户消息分轮，避免把同轮追加的消息算成新一轮。
	if b.turnID == "" || strings.HasPrefix(b.turnID, "legacy-") {
		b.turnID = fmt.Sprintf("legacy-%d", b.seq+1)
	}
	b.turnsSinceCompact++
	b.addEvent(conv.HistoryEvent{
		Type:            "user",
		TurnID:          b.turnID,
		Timestamp:       ts,
		Peer:            peerMeta.Name,
		PeerSession:     peerMeta.Session,
		PeerHarness:     peerMeta.Harness,
		PeerMsgID:       peerMeta.MsgID,
		PeerIsZeta:      peerMeta.IsZeta,
		RawPeerEnvelope: rawEnvelope,
		Message:         &transcript.Message{Content: transcript.Content{Blocks: blocks}},
	})
}

func (b *timelineBuilder) addAssistantMessage(ts int64, text string) {
	if text != "" {
		b.addAssistantBlock(ts, len(b.tl.Events), transcript.Block{Type: "text", Text: text})
	}
}

func (b *timelineBuilder) addThinking(ts int64, text string) {
	if text != "" {
		b.addAssistantBlock(ts, len(b.tl.Events), transcript.Block{Type: "thinking", Thinking: text})
	}
}

func (b *timelineBuilder) addCall(c pendingCall) {
	if isSubagentToolName(c.name) {
		if b.collectUsage {
			b.tl.usageEvents = append(b.tl.usageEvents, usageEvent{sample: usage.CodexUsage{TurnID: b.turnID}, childCall: c.id})
		}
		if b.pendingSubagent == nil {
			b.pendingSubagent = map[string]subagentCallSpec{}
		}
		b.pendingSubagent[c.id] = extractSpawnSpec(c.name, c.input)
	}
	if c.name == "update_plan" {
		exp, _ := c.input["explanation"].(string)
		if b.pendingPlan == nil {
			b.pendingPlan = map[string]string{}
		}
		b.pendingPlan[c.id] = strings.TrimSpace(exp)
	}
	b.addToolUse(c.ts, c.id, c.name, c.input)
}

func (b *timelineBuilder) addCallOutput(ts int64, callID string, content transcript.Content) {
	if exp, ok := b.pendingPlan[callID]; ok {
		delete(b.pendingPlan, callID)
		content = applyPlanOutput(content, exp)
	}
	var res *transcript.ToolUseResult
	if spec, ok := b.pendingSubagent[callID]; ok {
		delete(b.pendingSubagent, callID)
		if childID := b.threads.childOf(b.codexDir, callID, content.Flatten()); childID != "" {
			res = &transcript.ToolUseResult{AgentID: childID}
			b.tl.subagentCalls = append(b.tl.subagentCalls, subagentCallRecord{
				callID:  callID,
				childID: childID,
				spec:    spec,
			})
		}
	}
	b.addToolResultContent(ts, callID, false, content, res)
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
		b.addThinking(ts, cmp.Or(extractContentText(ri.Summary), extractContentText(ri.Content)))
	case "function_call", "custom_tool_call":
		b.addCall(pendingCall{
			id: cmp.Or(ri.CallID, fmt.Sprintf("codex-call-%d", b.seq+1)), name: ri.Name, ts: ts,
			input: decodeToolInputFor(ri.Name, ri.Arguments, ri.Input),
		})
	case "function_call_output", "custom_tool_call_output":
		text, images := codexitem.ParseOutput(ri.Output)
		b.addCallOutput(ts, cmp.Or(ri.CallID, fmt.Sprintf("codex-call-%d", b.seq)), b.resultContent(text, images, 0))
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
	name := codexitem.QualifiedTool(cmp.Or(ri.Server, ri.ServerLabel), cmp.Or(ri.Tool, ri.Name), "mcp_tool")
	in := decodeToolInputFor(name, ri.Arguments, ri.Input)
	b.addToolUse(ts, callID, name, in)
	if outText := cmp.Or(outputText(ri.Output), outputText(ri.Result)); outText != "" {
		b.addToolResult(ts, callID, outText)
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
	in := map[string]any{"command": codexitem.CommandOf(act.Command)}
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
	if outText := outputText(ri.Result); outText != "" {
		b.addToolResult(ts, callID, outText)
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
	initAuth := rolloutAuthMeta{sessionID: sid}
	b := &timelineBuilder{
		collectUsage: true,
		tl:           &Timeline{codexDir: codexDir, sessionID: sid, auth: initAuth},
		codexDir:     codexDir,
		auth:         initAuth,
	}
	for {
		raw, rerr := rr.nextLine()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, rerr
		}
		b.consumeRaw(raw, 0)
	}
	b.flushCalls()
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

	var items bool
	var review reviewState
	for i := 0; ; i++ {
		if i&255 == 0 && ctx != nil && ctx.Err() != nil {
			return "", "", false
		}
		raw, rerr := rr.nextLine()
		if rerr != nil {
			return "", "", false
		}
		if i == 0 {
			var rl rolloutLine
			var m sessionMetaPayload
			items = json.Unmarshal(raw, &rl) == nil && json.Unmarshal(rl.Payload, &m) == nil && m.byItems()
		}
		if items {
			role, text = searchableItem(raw, &review)
		} else {
			role, text = searchableMessage(raw)
		}
		if role == "user" {
			if _, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
				text = body
			}
			text = transcript.FormatShellPreview(text)
		} else if role == "assistant" {
			if strings.Contains(text, nextsuggest.MarkerPrefix) {
				text, _ = nextsuggest.Strip(text)
			}
			text = strings.TrimSpace(text)
		}
		if text != "" && strings.Contains(strings.ToLower(text), needle) {
			return role, text, true
		}
	}
}

func searchableItem(raw []byte, review *reviewState) (role, text string) {
	if !fsutil.HasAny(raw, messageMarkers...) {
		return "", ""
	}
	var rl rolloutLine
	if json.Unmarshal(raw, &rl) != nil || rl.Type != "event_msg" {
		return "", ""
	}
	return review.read(rl.Payload)
}

// searchableMessage 同 searchableItem，读老版本记录里的消息。
func searchableMessage(raw []byte) (role, text string) {
	if !bytes.Contains(raw, []byte(`"response_item"`)) || !bytes.Contains(raw, []byte(`"message"`)) {
		return "", ""
	}
	var rl rolloutLine
	var ri responseItemPayload
	if json.Unmarshal(raw, &rl) != nil || rl.Type != "response_item" || json.Unmarshal(rl.Payload, &ri) != nil || ri.Type != "message" {
		return "", ""
	}
	switch ri.Role {
	case "user":
		t := extractContentText(ri.Content)
		if isInternalUserContext(t) || strings.HasPrefix(t, "<bash-stdout>") || strings.HasPrefix(t, "<bash-stderr>") {
			return "", ""
		}
		return "user", t
	case "assistant":
		return "assistant", decodeContentText(ri.Content, true)
	}
	return "", ""
}

func extractContentText(raw json.RawMessage) string {
	return decodeContentText(raw, false)
}

// 回放回答时保留 Markdown 缩进和换行，避免把代码示例里的图片和链接当作正文。
func decodeContentText(raw json.RawMessage, preserveMarkdown bool) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if preserveMarkdown {
			return s
		}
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
		text := p.Text
		if !preserveMarkdown {
			text = strings.TrimSpace(text)
		}
		if text != "" {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, "\n")
}

// applyPlanOutput 统一 update_plan 工具结果口径：
// 磁盘记录的默认回执（空串或 "Plan updated"）与实时流一致，优先呈现 explanation，无说明时回落为 "plan updated"。
func applyPlanOutput(content transcript.Content, explanation string) transcript.Content {
	if len(content.Blocks) != 0 {
		return content
	}
	content.Text = codexitem.PlanResultText(content.Text, explanation)
	return content
}

func decodeToolInputFor(name string, rawArgs, rawInput json.RawMessage) map[string]any {
	in := dropEncrypted(decodeRawToolInput(name, rawArgs, rawInput))
	if name == "update_plan" && in["plan"] != nil {
		var plan []codexitem.PlanStep
		if json.Unmarshal(fsutil.MarshalRaw(in["plan"]), &plan) == nil {
			exp, _ := in["explanation"].(string)
			return codexitem.NormalizePlanInput(plan, exp)
		}
	}
	return in
}

func decodeRawToolInput(name string, rawArgs, rawInput json.RawMessage) map[string]any {
	var rawStr string
	for _, raw := range []json.RawMessage{rawInput, rawArgs} {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			continue
		}
		if v, ok := fsutil.ParseJSON(trimmed); ok {
			switch x := v.(type) {
			case fsutil.Obj:
				if x != nil {
					return x
				}
			case string:
				if x != "" {
					if out, ok := fsutil.ParseObject([]byte(x)); ok && out != nil {
						return out
					}
					if rawStr == "" {
						rawStr = x
					}
				}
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

func outputText(raw json.RawMessage) string {
	text, _ := codexitem.ParseOutput(raw)
	return text
}

// internalContextPrefixes 是 Codex 以用户身份发给模型的内部内容的开头，见 codex-rs/core/src/context。
var internalContextPrefixes = []string{
	"<environment_context>", "<INSTRUCTIONS>", "<user_instructions>", "# AGENTS.md instructions",
	"<user_action>", "<turn_aborted>", "<subagent_notification>", "<recommended_plugins>",
}

func isInternalUserContext(text string) bool {
	trimmed := strings.TrimSpace(text)
	for _, prefix := range internalContextPrefixes {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return isCodexSkillInjection(trimmed)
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

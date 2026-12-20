package claudestore

import (
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/sessionstore"
	"github.com/dzshzx/Zeta/helper/transcript"
)

const maxPatchLines = 2000

var usageKeys = []string{"input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens", "cache_creation", "speed"}

// ModelSwitch 是一次会话内切换模型的记录（类型别名，主定义见 helper/sessionstore）。
type ModelSwitch = sessionstore.ModelSwitch

// Timeline 是 Claude Code 会话记录按主线（剪切后）读出的强类型事件及元数据。
type Timeline struct {
	Events   []conv.HistoryEvent
	Owners   []string
	Switches []ModelSwitch
	HookSeen []string
}

func (t *Timeline) add(e conv.HistoryEvent, owner string) {
	t.Events = append(t.Events, e)
	t.Owners = append(t.Owners, owner)
}

func (t *Timeline) cut(cut, leaf string, hasLeaf bool) {
	keep := CutAt(t.Owners, cut, leaf, hasLeaf)
	t.Events, t.Owners = t.Events[:keep], t.Owners[:keep]
	for len(t.Switches) > 0 && t.Switches[len(t.Switches)-1].At > keep {
		t.Switches = t.Switches[:len(t.Switches)-1]
	}
}

type pendingHook struct {
	row   string
	event conv.HistoryEvent
}

type historyReader struct {
	Timeline
	compacted         bool
	turnsSinceCompact int
	pendingCompactIdx int
	hooks             []pendingHook
	path              string
	prompt            string
	command           string
	forked            map[string]string
	seenAgents        map[string]bool
}

// ReadTimeline 把 Claude Code 的会话记录 path 读成要显示的强类型时间线事件。
func ReadTimeline(path string) (*Timeline, error) {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := &historyReader{path: path, pendingCompactIdx: -1}
	lr := fsutil.NewLineReader(f)
	for number := 0; ; number++ {
		line, ok := lr.Next()
		if !ok {
			break
		}
		if !fsutil.HasAny(line, `"type":"user"`, `"type":"assistant"`, `"local_command"`, `"queued_command"`, `"rewound":true`, `"compact_boundary"`, `"hook_additional_context"`, `"turn_duration"`) {
			continue
		}
		if cut, leaf, hasLeaf, ok := RewindCut(line); ok {
			r.cut(cut, leaf, hasLeaf)
			r.recountSinceCompact()
			continue
		}
		if o, ok := fsutil.ParseObject(line); ok {
			r.record(o, number)
		}
	}
	if lr.Err != nil {
		return nil, lr.Err
	}
	r.flushHooks()
	r.appendOrphanSubagents()
	return &r.Timeline, nil
}

func (r *historyReader) recountSinceCompact() {
	r.pendingCompactIdx = -1
	r.turnsSinceCompact = 0
	for i := len(r.Events) - 1; i >= 0; i-- {
		ev := r.Events[i]
		if ev.Type == "system" && ev.Subtype == "compact_boundary" {
			break
		}
		if ev.Type == "user" && ev.Message != nil && !isToolResultOnlyMessage(ev.Message) {
			r.turnsSinceCompact++
		}
	}
}

func isToolResultOnlyMessage(m *transcript.Message) bool {
	if len(m.Content.Blocks) == 0 {
		return false
	}
	for _, b := range m.Content.Blocks {
		if b.Type != "tool_result" {
			return false
		}
	}
	return true
}

func (r *historyReader) record(o fsutil.Obj, number int) {
	kind := o["type"]
	row := fsutil.AsString(o["uuid"])
	if kind == "system" {
		r.system(o, row, number)
		return
	}
	if kind == "attachment" {
		attachment := fsutil.AsObj(o["attachment"])
		if attachment["type"] == "hook_additional_context" && !fsutil.Truthy(o["isSidechain"]) {
			r.hookContext(attachment, row)
			return
		}
		if attachment["type"] != "queued_command" || agentHandback(attachment) || fsutil.Truthy(o["isSidechain"]) {
			return
		}
		if name, body, ok := PeerMessage(attachment); ok {
			origin := fsutil.AsObj(attachment["origin"])
			meta, _, _ := sessionproto.ParsePeerEnvelope(fsutil.AsString(attachment["prompt"]))
			r.pendingCompactIdx = -1
			r.turnsSinceCompact++
			r.add(conv.HistoryEvent{
				Type:        "user",
				Peer:        name,
				PeerSession: meta.Session,
				PeerHarness: sessionproto.HarnessClaude,
				PeerMsgID:   cmp.Or(fsutil.AsString(origin["msg_id"]), fsutil.AsString(o["uuid"])),
				Message: &transcript.Message{
					Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: body}}},
				},
			}, row)
			return
		}
		r.user(o, attachment["prompt"], number, row)
		return
	}
	if kind == "user" && o["turnOrigin"] == "task_notification" && !fsutil.Truthy(o["isSidechain"]) {
		if text := fsutil.AsString(fsutil.AsObj(o["message"])["content"]); strings.Contains(text, "<summary>MCP task ") {
			r.add(conv.HistoryEvent{Type: "system", Subtype: "mcp_result", Text: text}, row)
			return
		}
	}
	if (kind != "user" && kind != "assistant") || fsutil.Truthy(o["isSidechain"]) || fsutil.Truthy(o["isMeta"]) {
		return
	}
	message := fsutil.AsObj(o["message"])
	content := message["content"]
	if kind == "user" {
		r.user(o, content, number, row)
		return
	}
	blocks := assistantBlocks(content)
	usage := pickUsage(message["usage"])
	if len(blocks) == 0 && usage == nil {
		return
	}
	msgID := fsutil.AsString(message["id"])
	model := fsutil.AsString(message["model"])
	ev := conv.HistoryEvent{
		Type:   "assistant",
		Effort: fsutil.AsString(o["effort"]),
		Message: &transcript.Message{
			ID:      msgID,
			Model:   model,
			Content: transcript.Content{Blocks: blocks},
		},
	}
	if hasToolUseBlock(blocks) {
		ev.Timestamp = timestampMillis(o)
	}
	if model != "" || usage != nil {
		ev.Raw = fsutil.MarshalRaw(fsutil.Obj{
			"type": "assistant",
			"message": fsutil.Obj{
				"id":    message["id"],
				"model": message["model"],
				"usage": usage,
			},
		})
	}
	r.add(ev, row)
}

func (r *historyReader) hookContext(attachment fsutil.Obj, row string) {
	if attachment["hookEvent"] != "SessionStart" {
		return
	}
	var parts []string
	for _, p := range fsutil.AsList(attachment["content"]) {
		s, ok := p.(string)
		if !ok || strings.TrimSpace(s) == "" {
			continue
		}
		key := conv.HookContextKey(s)
		if !slices.Contains(r.HookSeen, key) {
			parts = append(parts, s)
			r.HookSeen = append(r.HookSeen, key)
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		return
	}
	r.hooks = append(r.hooks, pendingHook{
		row: row,
		event: conv.HistoryEvent{
			Type:      "system",
			Subtype:   "hook_context",
			HookEvent: "SessionStart",
			Text:      fsutil.ClipText(text),
		},
	})
}

func (r *historyReader) flushHooks() {
	for _, h := range r.hooks {
		r.add(h.event, h.row)
	}
	r.hooks = nil
}

func (r *historyReader) system(o fsutil.Obj, row string, number int) {
	switch o["subtype"] {
	case "compact_boundary":
		meta := fsutil.AsObj(o["compactMetadata"])
		anchor := cmp.Or(row, fmt.Sprintf("line:%d", number))
		preTokens := optionalInt64(meta["preTokens"])
		postTokens := optionalInt64(meta["postTokens"])
		comp := &transcript.Compaction{
			Trigger:                  fsutil.AsString(meta["trigger"]),
			PreTokens:                preTokens,
			PostTokens:               postTokens,
			PostTokensExcludesSystem: postTokens != nil,
			CoveredTurns:             r.turnsSinceCompact,
			Anchor:                   anchor,
		}
		r.add(conv.HistoryEvent{
			Type:       "system",
			Subtype:    "compact_boundary",
			Compaction: comp,
			Raw: fsutil.MarshalRaw(fsutil.Obj{
				"type":    "system",
				"subtype": "compact_boundary",
				"compact_metadata": fsutil.Obj{
					"trigger":     meta["trigger"],
					"pre_tokens":  meta["preTokens"],
					"post_tokens": meta["postTokens"],
				},
			}),
		}, row)
		r.pendingCompactIdx = len(r.Events) - 1
		r.turnsSinceCompact = 0
		r.compacted = true
		r.HookSeen = nil
	case "local_command":
		r.forkedCommand(row)
		if text := CommandOutput(fsutil.AsString(o["content"])); text != "" {
			r.add(conv.HistoryEvent{
				Type: "assistant",
				Message: &transcript.Message{
					ID:      fsutil.AsString(o["uuid"]),
					Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: fsutil.ClipText(text)}}},
				},
			}, row)
		}
	case "turn_duration":
		if ms := fsutil.ToInt64(o["durationMs"]); ms > 0 {
			r.add(conv.HistoryEvent{
				Type:    "system",
				Subtype: "turn_duration",
				Raw: fsutil.MarshalRaw(fsutil.Obj{
					"type":        "system",
					"subtype":     "turn_duration",
					"duration_ms": ms,
				}),
			}, row)
		}
	}
}

func (r *historyReader) forkedCommand(row string) {
	if r.command == "" || r.prompt == "" {
		return
	}
	agent := r.forkedAgents()[r.prompt]
	if agent == "" {
		return
	}
	delete(r.forked, r.prompt)
	r.markSeenAgent(agent)
	callMsg := transcript.ForkedCommandCall(agent, r.command)
	resMsg, resOpts := transcript.ForkedCommandResult(agent, false)
	r.add(conv.HistoryEvent{Type: "assistant", Message: &callMsg}, row)
	r.add(conv.HistoryEvent{Type: "user", Message: &resMsg, ToolUseResult: resOpts.Result}, row)
}

func (r *historyReader) markSeenAgent(agent string) {
	if agent == "" {
		return
	}
	if r.seenAgents == nil {
		r.seenAgents = map[string]bool{}
	}
	r.seenAgents[agent] = true
}

func (r *historyReader) appendOrphanSubagents() {
	if r.path == "" {
		return
	}
	session := fsutil.RealPath(strings.TrimSuffix(r.path, ".jsonl"))
	dir := fsutil.JoinPath(session, "subagents")
	if !fsutil.IsDirFollow(dir) || !strings.HasPrefix(fsutil.RealPath(dir), session+"/") {
		return
	}
	_ = EachSubagent(dir, func(agent, _ string, meta fsutil.Obj) bool {
		if meta["toolUseId"] != nil || r.seenAgents[agent] {
			return true
		}
		agentType := fsutil.AsString(meta["agentType"])
		if agentType != "workflow-subagent" && !fsutil.Truthy(meta["parentAgentId"]) {
			return true
		}
		id := "zeta-subagent-" + agent
		input := fsutil.Obj{}
		if desc := fsutil.AsString(meta["description"]); desc != "" {
			input["description"] = desc
		}
		if agentType != "" {
			input["subagent_type"] = agentType
		}
		r.add(conv.HistoryEvent{
			Type: "assistant",
			Message: &transcript.Message{
				ID: id,
				Content: transcript.Content{
					Blocks: []transcript.Block{{
						Type:  "tool_use",
						ID:    id,
						Name:  "Agent",
						Input: fsutil.MarshalRaw(input),
					}},
				},
			},
		}, "")
		r.add(conv.HistoryEvent{
			Type: "user",
			Message: &transcript.Message{
				Content: transcript.Content{
					Blocks: []transcript.Block{{
						Type:      "tool_result",
						ToolUseID: id,
					}},
				},
			},
			ToolUseResult: &transcript.ToolUseResult{AgentID: agent},
		}, "")
		return true
	})
}

func (r *historyReader) forkedAgents() map[string]string {
	if r.forked != nil {
		return r.forked
	}
	r.forked = map[string]string{}
	session := fsutil.RealPath(strings.TrimSuffix(r.path, ".jsonl"))
	dir := fsutil.JoinPath(session, "subagents")
	if !fsutil.IsDirFollow(dir) || !strings.HasPrefix(fsutil.RealPath(dir), session+"/") {
		return r.forked
	}
	_ = EachSubagent(dir, func(agent, path string, meta fsutil.Obj) bool {
		if meta["toolUseId"] == nil {
			if prompt := firstPromptID(path); prompt != "" {
				r.forked[prompt] = agent
			}
		}
		return true
	})
	return r.forked
}

func firstPromptID(path string) string {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	lr := fsutil.NewLineReader(f)
	for range 8 {
		line, ok := lr.Next()
		if !ok {
			break
		}
		if o, ok := fsutil.ParseObject(line); ok {
			if p := fsutil.AsString(o["promptId"]); p != "" {
				return p
			}
		}
	}
	return ""
}

func (r *historyReader) user(o fsutil.Obj, content any, number int, row string) {
	if HasToolResult(content) {
		ev := toolResultEvent(o, fsutil.AsList(content), number)
		if ev.ToolUseResult != nil && ev.ToolUseResult.AgentID != "" {
			r.markSeenAgent(ev.ToolUseResult.AgentID)
		}
		r.add(ev, row)
		return
	}
	if fsutil.Truthy(o["isCompactSummary"]) {
		if r.pendingCompactIdx >= 0 && r.pendingCompactIdx < len(r.Events) {
			if comp := r.Events[r.pendingCompactIdx].Compaction; comp != nil {
				if strings.TrimSpace(RawUserText(content)) != "" {
					comp.HasSummary = true
					comp.SummaryAnchor = cmp.Or(row, fmt.Sprintf("line:%d", number))
				}
			}
			r.pendingCompactIdx = -1
		}
		return
	}
	if m := ModelSet.FindStringSubmatch(CommandOutput(RawUserText(content))); m != nil {
		r.Switches = append(r.Switches, ModelSwitch{At: len(r.Events), Name: m[1]})
		return
	}
	if shell := ShellText(content); shell != "" {
		r.add(conv.HistoryEvent{
			Type:      "user",
			Timestamp: timestampMillis(o),
			Message: &transcript.Message{
				Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: fsutil.ClipText(shell)}}},
			},
		}, row)
		return
	}
	text := UserText(content)
	if r.compacted && text != "" && strings.SplitN(text, " ", 2)[0] == "/compact" {
		r.compacted = false
		return
	}
	var peerMeta sessionproto.PeerMeta
	var rawEnvelope string
	if text != "" {
		if meta, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
			peerMeta = meta
			rawEnvelope = text
			text = body
		}
		r.compacted = false
		if o["type"] == "user" {
			r.prompt = fsutil.AsString(o["promptId"])
			r.command, _ = transcript.ForkedCommandName(text)
		}
	}
	blocks := imageRefs(content, number)
	blocks = append(blocks, documentRefs(content)...)
	if text != "" || rawEnvelope != "" {
		blocks = append(blocks, transcript.Block{Type: "text", Text: text})
	}
	if len(blocks) == 0 {
		return
	}
	ev := conv.HistoryEvent{
		Type:            "user",
		Peer:            peerMeta.Name,
		PeerSession:     peerMeta.Session,
		PeerHarness:     peerMeta.Harness,
		PeerMsgID:       peerMeta.MsgID,
		PeerIsZeta:      peerMeta.IsZeta,
		RawPeerEnvelope: rawEnvelope,
		Message: &transcript.Message{
			Content: transcript.Content{Blocks: blocks},
		},
	}
	if o["type"] == "user" && row != "" {
		ev.UUID = row
	}
	r.pendingCompactIdx = -1
	r.turnsSinceCompact++
	r.add(ev, row)
	r.flushHooks()
}

func assistantBlocks(content any) []transcript.Block {
	var blocks []transcript.Block
	for _, raw := range fsutil.AsList(content) {
		m, ok := raw.(fsutil.Obj)
		if !ok {
			continue
		}
		if b, ok := parseAssistantBlock(m); ok {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

func parseAssistantBlock(m fsutil.Obj) (transcript.Block, bool) {
	kind := fsutil.AsString(m["type"])
	switch {
	case kind == "redacted_thinking":
		return transcript.Block{Type: "redacted_thinking"}, true
	case kind == "text":
		return transcript.Block{Type: "text", Text: fsutil.ClipText(fsutil.AsString(m["text"]))}, true
	case kind == "thinking":
		return transcript.Block{Type: "thinking", Thinking: fsutil.ClipText(fsutil.AsString(m["thinking"])), Fold: fsutil.Truthy(m["fold"])}, true
	case kind == "tool_use" || kind == "server_tool_use":
		clippedIn := fsutil.Clip(m["input"])
		return transcript.Block{
			Type:    kind,
			ID:      fsutil.AsString(m["id"]),
			Name:    fsutil.AsString(m["name"]),
			Input:   fsutil.MarshalRaw(clippedIn),
			Clipped: !reflect.DeepEqual(clippedIn, m["input"]),
		}, true
	case fsutil.Truthy(m["tool_use_id"]) && strings.HasSuffix(kind, "_tool_result"):
		return looseBlock(fsutil.Clip(m).(fsutil.Obj)), true
	default:
		return transcript.Block{}, false
	}
}

// looseBlock 逐字段取值：某个字段类型不对只空掉它，不丢整块（服务端工具结果的字段随版本变）。
func looseBlock(m fsutil.Obj) transcript.Block {
	b := transcript.Block{
		Type:      fsutil.AsString(m["type"]),
		Text:      fsutil.AsString(m["text"]),
		Thinking:  fsutil.AsString(m["thinking"]),
		ID:        fsutil.AsString(m["id"]),
		Name:      fsutil.AsString(m["name"]),
		ToolUseID: fsutil.AsString(m["tool_use_id"]),
		ToolName:  fsutil.AsString(m["tool_name"]),
		Title:     fsutil.AsString(m["title"]),
		URL:       fsutil.AsString(m["url"]),
		ErrorCode: fsutil.AsString(m["error_code"]),
		IsError:   fsutil.Truthy(m["is_error"]),
	}
	if in, ok := m["input"]; ok && in != nil {
		b.Input = fsutil.MarshalRaw(in)
	}
	switch c := m["content"].(type) {
	case string:
		b.Content.Text = c
	case []any:
		for _, item := range c {
			if im, ok := item.(fsutil.Obj); ok {
				if ib := looseBlock(im); ib.Type != "" {
					b.Content.Blocks = append(b.Content.Blocks, ib)
				}
			}
		}
	case fsutil.Obj:
		if ib := looseBlock(c); ib.Type != "" {
			b.Content.Blocks = []transcript.Block{ib}
		}
	}
	return b
}

func pickUsage(v any) fsutil.Obj {
	usage, ok := v.(fsutil.Obj)
	if !ok {
		return nil
	}
	out := fsutil.Obj{}
	for _, k := range usageKeys {
		if x, ok := usage[k]; ok {
			out[k] = x
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func imageRefs(content any, number int) []transcript.Block {
	var blocks []transcript.Block
	for index, b := range fsutil.AsList(content) {
		if m, ok := b.(fsutil.Obj); ok && m["type"] == "image" {
			blocks = append(blocks, transcript.Block{Type: "image", Ref: fmt.Sprintf("%d.%d", number, index)})
		}
	}
	return blocks
}

func toolResultEvent(o fsutil.Obj, content []any, number int) conv.HistoryEvent {
	var blocks []transcript.Block
	for index, b := range content {
		m, ok := b.(fsutil.Obj)
		if !ok || m["type"] != "tool_result" {
			continue
		}
		blocks = append(blocks, transcript.Block{
			Type:      "tool_result",
			ToolUseID: fsutil.AsString(m["tool_use_id"]),
			IsError:   fsutil.Truthy(m["is_error"]),
			Content:   resultContent(m["content"], fmt.Sprintf("%d.%d", number, index)),
		})
	}
	return conv.HistoryEvent{
		Type:          "user",
		Timestamp:     timestampMillis(o),
		Message:       &transcript.Message{Content: transcript.Content{Blocks: blocks}},
		ToolUseResult: extractToolUseResult(o["toolUseResult"]),
	}
}

func documentRefs(content any) []transcript.Block {
	var blocks []transcript.Block
	for _, b := range fsutil.AsList(content) {
		if m, ok := b.(fsutil.Obj); ok && m["type"] == "document" {
			blocks = append(blocks, transcript.Block{Type: "text", Text: documentLabel(m)})
		}
	}
	return blocks
}

func documentLabel(m fsutil.Obj) string {
	if title := strings.TrimSpace(fsutil.AsString(m["title"])); title != "" {
		return "[Document: " + title + "]"
	}
	if src, ok := m["source"].(fsutil.Obj); ok {
		if mt := strings.TrimSpace(fsutil.AsString(src["media_type"])); mt != "" {
			return "[Document: " + mt + "]"
		}
	}
	return "[Document]"
}

func hasToolUseBlock(blocks []transcript.Block) bool {
	for _, b := range blocks {
		if b.Type == "tool_use" || b.Type == "server_tool_use" {
			return true
		}
	}
	return false
}

func timestampMillis(src fsutil.Obj) int64 {
	if ts, ok := fsutil.EpochMillis(src["timestamp"]); ok && ts > 0 {
		return ts
	}
	return 0
}

func resultContent(content any, position string) transcript.Content {
	var list []any
	switch c := content.(type) {
	case string:
		return transcript.Content{Text: fsutil.ClipText(c)}
	case []any:
		list = c
	case fsutil.Obj:
		list = []any{c} // 单个块当作只有一项的列表，图片位置的序号是 0（见 nth）
	default:
		return transcript.Content{}
	}
	var blocks []transcript.Block
	for index, b := range list {
		m, ok := b.(fsutil.Obj)
		if !ok {
			continue
		}
		switch m["type"] {
		case "image":
			blocks = append(blocks, transcript.Block{Type: "image", Ref: fmt.Sprintf("%s.%d", position, index)})
		case "text":
			blocks = append(blocks, transcript.Block{Type: "text", Text: fsutil.ClipText(fsutil.AsString(m["text"]))})
		case "tool_reference":
			if name := fsutil.AsString(m["tool_name"]); name != "" {
				blocks = append(blocks, transcript.Block{Type: "tool_reference", ToolName: name})
			}
		case "document":
			blocks = append(blocks, transcript.Block{Type: "text", Text: documentLabel(m)})
		}
	}
	return transcript.Content{Blocks: blocks}
}

func extractToolUseResult(result any) *transcript.ToolUseResult {
	m, ok := result.(fsutil.Obj)
	if !ok {
		return nil
	}
	out := transcript.ToolUseResult{
		Type:         fsutil.AsString(m["type"]),
		AgentID:      fsutil.AsString(m["agentId"]),
		Mode:         fsutil.AsString(m["mode"]),
		NumFiles:     int(fsutil.ToInt64(m["numFiles"])),
		NumLines:     int(fsutil.ToInt64(m["numLines"])),
		NumMatches:   int(fsutil.ToInt64(m["numMatches"])),
		Truncated:    fsutil.Truthy(m["truncated"]),
		AppliedLimit: int(fsutil.ToInt64(m["appliedLimit"])),
	}
	has := out.AgentID != "" || out.Mode != "" || out.NumFiles > 0 || out.NumLines > 0 || out.NumMatches > 0 || out.Truncated || out.AppliedLimit > 0
	if code := optionalInt64(m["exitCode"]); code != nil {
		c := int(*code)
		out.ExitCode = &c
		has = true
	}
	if fileObj, ok := m["file"].(fsutil.Obj); ok {
		f := transcript.ToolUseResultFile{
			FilePath:   fsutil.AsString(fileObj["filePath"]),
			NumLines:   int(fsutil.ToInt64(fileObj["numLines"])),
			StartLine:  int(fsutil.ToInt64(fileObj["startLine"])),
			TotalLines: int(fsutil.ToInt64(fileObj["totalLines"])),
		}
		if f.FilePath != "" || f.NumLines > 0 || f.StartLine > 0 || f.TotalLines > 0 {
			out.File = &f
			has = true
		}
	}
	if names, ok := m["filenames"].([]any); ok && len(names) > 0 {
		if out.NumFiles < len(names) {
			out.NumFiles = len(names)
		}
		has = true
	}
	if patch, ok := m["structuredPatch"].([]any); ok {
		lines := 0
		for _, h := range patch {
			if hunk, ok := h.(fsutil.Obj); ok {
				lines += fsutil.SizeOf(hunk["lines"])
			}
		}
		if lines <= maxPatchLines {
			for _, h := range fsutil.AsList(fsutil.Clip(patch)) {
				if raw := fsutil.MarshalRaw(h); len(raw) > 0 {
					out.StructuredPatch = append(out.StructuredPatch, raw)
				}
			}
			has = true
		}
	}
	if !has {
		return nil
	}
	return &out
}

func optionalInt64(v any) *int64 {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case int:
		n := int64(x)
		return &n
	case int64:
		n := x
		return &n
	case float64:
		n := int64(x)
		return &n
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return &n
		}
		if f, err := x.Float64(); err == nil {
			n := int64(f)
			return &n
		}
		return nil
	default:
		if n := fsutil.ToInt64(v); n != 0 {
			return &n
		}
		// 显式数字 0（如字符串 "0"）
		if fmt.Sprint(v) == "0" {
			var zero int64
			return &zero
		}
		return nil
	}
}

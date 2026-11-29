package agystore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"regexp"
)

var anyUUIDRe = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// FindUUID 返回文本中匹配的第一个 UUID；找不到时返回空串。
func FindUUID(text string) string { return anyUUIDRe.FindString(text) }

// SubagentFound 是找到的一个 agy 子代理会话。
type SubagentFound struct {
	AgentID string
	Path    string
	Meta    map[string]any
}

// FindSubagent 按发起它的 invoke_subagent 调用 toolUse（或已知的会话号 hint）在父会话 sessions 下找子代理记录。
func FindSubagent(agyDir, toolUse, hint string, sessions []string) (SubagentFound, bool) {
	if IsSessionID(hint) {
		if f, ok := subagentFromID(agyDir, hint, nil); ok {
			return f, true
		}
	}
	for _, parent := range sessions {
		calls := scanSubagentCalls(agyDir, TranscriptPath(agyDir, parent))
		if len(calls) == 0 {
			continue
		}
		picked := calls[len(calls)-1]
		for _, c := range calls {
			if c.callID == toolUse {
				picked = c
				break
			}
		}
		if f, ok := subagentFromID(agyDir, picked.childID, DecodeToolArgs(picked.rawArgs)); ok {
			return f, true
		}
	}
	return SubagentFound{}, false
}

// FindSubagentByCall 按 invoke_subagent 的参数（role/typeName/prompt）在父会话 transcript.jsonl 中反查最近一次匹配的子代理会话号；
// 供 ACP 实时流未返回子代理 UUID 且 transcript.jsonl 未记录 tool_call id 时使用。
func FindSubagentByCall(agyDir, parentSession, role, typeName, prompt string) string {
	if !IsSessionID(parentSession) {
		return ""
	}
	calls := scanSubagentCalls(agyDir, TranscriptPath(agyDir, parentSession))
	if len(calls) == 0 {
		return ""
	}
	wantFilter := role != "" || typeName != "" || prompt != ""
	matched := ""
	for _, c := range calls {
		if wantFilter && callArgsMatch(DecodeToolArgs(c.rawArgs), role, typeName, prompt) {
			matched = c.childID
		}
	}
	return cmp.Or(matched, calls[len(calls)-1].childID)
}

func callArgsMatch(args map[string]any, role, typeName, prompt string) bool {
	if role != "" && args["Role"] != role {
		return false
	}
	if typeName != "" && args["TypeName"] != typeName {
		return false
	}
	if prompt != "" && args["Prompt"] != prompt {
		return false
	}
	return role != "" || typeName != "" || prompt != ""
}

func subagentFromID(agyDir, id string, callArgs map[string]any) (SubagentFound, bool) {
	p := TranscriptPath(agyDir, id)
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return SubagentFound{}, false
	}
	meta := map[string]any{}
	if t, ok := callArgs["TypeName"].(string); ok && t != "" {
		meta["agentType"] = t
	}
	if r, ok := callArgs["Role"].(string); ok && r != "" {
		meta["description"] = r
	}
	if m, ok := callArgs["Model"].(string); ok && m != "" && m != "inherit" {
		meta["model"] = m
	}
	rows := readDBRows(agyDir)
	if row, ok := rows[id]; ok && row.Title != "" && meta["description"] == nil {
		meta["description"] = row.Title
	}
	if subagentFinished(p) && len(ActiveHolders(agyDir, id)) == 0 {
		meta["finished"] = true
	}
	return SubagentFound{AgentID: id, Path: p, Meta: meta}, true
}

func subagentFinished(path string) bool {
	head, tail, err := readHeadAndTail(path, 32*1024)
	if err != nil {
		return false
	}
	if len(tail) == 0 {
		tail = head
	}
	return scanTailReply(tail) > 0
}

type subagentCall struct {
	callID  string
	rawArgs map[string]any
	childID string
}

// scanSubagentCalls 单次遍历父会话 transcript.jsonl，配对出全部已落盘的 invoke_subagent 调用与子会话号。
func scanSubagentCalls(agyDir, parentTranscript string) []subagentCall {
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return nil
	}
	type pendingCall struct {
		id      string
		name    string
		rawArgs map[string]any
	}
	var (
		pending []pendingCall
		out     []subagentCall
	)
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			for i, tc := range st.ToolCalls {
				pending = append(pending, pendingCall{
					id:      toolCallID(st.StepIndex, i, tc),
					name:    tc.Name,
					rawArgs: tc.Args,
				})
			}
		case "GENERIC":
			if st.Source != "MODEL" || len(pending) == 0 {
				continue
			}
			cur := pending[0]
			pending = pending[1:]
			if cur.name != "invoke_subagent" {
				continue
			}
			if cid := stepChildSessionID(agyDir, st); cid != "" {
				out = append(out, subagentCall{callID: cur.id, rawArgs: cur.rawArgs, childID: cid})
			}
		}
	}
	return out
}

func stepChildSessionID(agyDir string, st rawStep) string {
	return cmp.Or(extractChildSessionID(agyDir, st.Output), extractChildSessionID(agyDir, st.Content))
}

func extractChildSessionID(agyDir, text string) string {
	for _, cand := range anyUUIDRe.FindAllString(text, -1) {
		if _, err := os.Stat(TranscriptPath(agyDir, cand)); err == nil {
			return cand
		}
	}
	return ""
}

// SubagentChunkEvents 将读取到的 transcript.jsonl 整行块转为子代理查看页的事件流，第一条 USER_INPUT 标上 prompt:true。
func SubagentChunkEvents(data []byte, startLine int64) ([]map[string]any, int64) {
	return subagentChunkEvents(data, startLine, nil)
}

// SubagentChunkEventsWithSeed 同 SubagentChunkEvents；当 startLine > 0 时先从 path 前序行恢复未配对的 tool_calls，避免跨块丢失工具结果。
func SubagentChunkEventsWithSeed(path string, data []byte, startLine int64) ([]map[string]any, int64) {
	var seed []string
	if startLine > 0 && path != "" {
		seed = pendingCallsBeforeLine(path, startLine)
	}
	return subagentChunkEvents(data, startLine, seed)
}

func pendingCallsBeforeLine(path string, stopLine int64) []string {
	steps, err := readSteps(path)
	if err != nil {
		return nil
	}
	var pending []string
	for i, st := range steps {
		if int64(i) >= stopLine {
			break
		}
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			for idx, tc := range st.ToolCalls {
				pending = append(pending, toolCallID(st.StepIndex, idx, tc))
			}
		case "GENERIC":
			if st.Source == "MODEL" && len(pending) > 0 {
				pending = pending[1:]
			}
		}
	}
	return pending
}

func subagentChunkEvents(data []byte, startLine int64, pendingCalls []string) ([]map[string]any, int64) {
	var events []map[string]any
	line := startLine
	for len(data) > 0 {
		nl := bytes.IndexByte(data, '\n')
		var raw []byte
		if nl >= 0 {
			raw, data = data[:nl], data[nl+1:]
		} else {
			raw, data = data, nil
		}
		curLine := line
		line++
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		var st rawStep
		if json.Unmarshal(raw, &st) != nil {
			continue
		}
		events, pendingCalls = appendSubagentStep(events, pendingCalls, st, curLine == 0)
	}
	return events, line
}

func appendSubagentStep(events []map[string]any, pending []string, st rawStep, firstLine bool) ([]map[string]any, []string) {
	switch st.Type {
	case "USER_INPUT":
		pending = nil
		txt := ExtractUserRequest(st.Content)
		if txt == "" {
			return events, pending
		}
		ev := map[string]any{
			"type":    "user",
			"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": clipString(txt)}}},
		}
		if firstLine || len(events) == 0 {
			ev["prompt"] = true
		}
		return append(events, ev), pending
	case "PLANNER_RESPONSE":
		ev, ids := plannerEvent(st)
		pending = append(pending, ids...)
		if ev != nil {
			msg, _ := ev["message"].(map[string]any)
			delete(msg, "usage")
			events = append(events, ev)
		}
		return events, pending
	case "GENERIC":
		if st.Source != "MODEL" || len(pending) == 0 {
			return events, pending
		}
		callID := pending[0]
		pending = pending[1:]
		return append(events, genericToolResultEvent(callID, st.Status, st.Output)), pending
	}
	return events, pending
}

type namedCall struct {
	id   string
	name string
}

// ChildTokenModels 统计父会话 parentID 底下由工具调用发起的子代理按模型汇总的 token（供 history 补 subagent_usage）。
func ChildTokenModels(agyDir, parentTranscript string) map[string]map[string][3]int64 {
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return nil
	}
	out := map[string]map[string][3]int64{}
	var pending []namedCall
	for _, st := range steps {
		pending = stepChildTokens(agyDir, out, pending, st)
	}
	return out
}

func stepChildTokens(agyDir string, out map[string]map[string][3]int64, pending []namedCall, st rawStep) []namedCall {
	switch st.Type {
	case "USER_INPUT":
		return nil
	case "PLANNER_RESPONSE":
		return append(pending, plannerNamedCalls(st)...)
	case "GENERIC":
		if st.Source != "MODEL" || len(pending) == 0 {
			return pending
		}
		call := pending[0]
		pending = pending[1:]
		recordInvokeSubagentTokens(agyDir, out, call, st.Output)
		return pending
	}
	return pending
}

func plannerNamedCalls(st rawStep) []namedCall {
	calls := make([]namedCall, len(st.ToolCalls))
	for i, tc := range st.ToolCalls {
		calls[i] = namedCall{id: toolCallID(st.StepIndex, i, tc), name: tc.Name}
	}
	return calls
}

func recordInvokeSubagentTokens(agyDir string, out map[string]map[string][3]int64, call namedCall, output string) {
	if call.name != "invoke_subagent" {
		return
	}
	childID := extractChildSessionID(agyDir, output)
	if childID == "" {
		return
	}
	if totals := sumChildTranscript(agyDir, childID, map[string]bool{childID: true}); len(totals) > 0 {
		out[call.id] = totals
	}
}

func sumChildTranscript(agyDir, id string, seen map[string]bool) map[string][3]int64 {
	steps, err := readSteps(TranscriptPath(agyDir, id))
	if err != nil {
		return nil
	}
	totals := map[string][3]int64{}
	var pending []string
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			if realModelName(st.Model) {
				addModelTokens(totals, st.Model, [3]int64{st.InputTokens, st.OutputTokens, st.CacheReadTokens})
			}
			for _, tc := range st.ToolCalls {
				pending = append(pending, tc.Name)
			}
		case "GENERIC":
			if st.Source == "MODEL" && len(pending) > 0 {
				name := pending[0]
				pending = pending[1:]
				if name == "invoke_subagent" {
					mergeNestedSubagentTokens(agyDir, totals, seen, st.Output)
				}
			}
		}
	}
	return totals
}

func mergeNestedSubagentTokens(agyDir string, totals map[string][3]int64, seen map[string]bool, output string) {
	sub := extractChildSessionID(agyDir, output)
	if sub == "" || seen[sub] {
		return
	}
	seen[sub] = true
	for m, v := range sumChildTranscript(agyDir, sub, seen) {
		addModelTokens(totals, m, v)
	}
}

func addModelTokens(totals map[string][3]int64, model string, add [3]int64) {
	cur := totals[model]
	cur[0] += add[0]
	cur[1] += add[1]
	cur[2] += add[2]
	totals[model] = cur
}

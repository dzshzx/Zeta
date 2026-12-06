package main

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/conv"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

// 子代理的用量
//
// 子代理的消息不在主对话的记录里，记在 <会话目录>/subagents/agent-<id>.jsonl，所以只读主记录算出的每轮用量不含子代理。
// history 输出一页时，对这一页里每个发起子代理的调用（meta.json 的 toolUseId 对得上的），在那条回答后面跟一行
// {"type":"subagent_usage","tool_use_id","models":[{"model","usage"}]}：它（连同它自己又派的子代理）各模型的 token 数之和，
// 核心把它算进那一轮（helper/usage 的 ObserveHistory）。只读这一页用到的子代理记录，里面也只解 assistant 行。
// 每个调用只出现在一条回答里，所以一次 history 里同一份记录只读一遍，不另外缓存。

// subagentUsages 是一个会话的子代理用量，按会话所属的工具算（record.subagentUsages）。
type subagentUsages struct{ subagentTally }

// usageBucket 按模型与速率档（"" 或 "fast"）分桶累计子代理用量，避免同一模型的普通与快速请求混算。
type usageBucket struct {
	model string
	speed string
}

// subagentTally 是一种工具记子代理用量的办法。
type subagentTally interface {
	// has：id 是登记过的、发起了子代理的工具调用。
	has(id string) bool
	// add 把调用 id 发起的子代理（连同它又派的子代理）各模型的 token 数加进 into。
	add(id string, into map[usageBucket]ctxusage.APITokens)
	// unmatchedEvent 返回未能归到单个 tool_use_id 的后代会话用量事件（例如 /swarm 成员、workflow-subagent）；没有或不支持时为 nil。
	unmatchedEvent() *conv.HistoryEvent
	// baseline 返回历史载入时刻落盘主会话与子会话的全量基线，供实时轮询去重；不支持时为 nil。
	baseline() *conv.HistoryUsageBaseline
}

// newSubagentUsages 是会话记录 path 里各子代理的用量，照记录所属的工具读（record.subagentUsages）。
func newSubagentUsages(e *env, path string) subagentUsages {
	return openRecord(path).subagentUsages(e)
}

// claudeSubagents 是 Claude Code 会话的子代理：发起它的调用 id → 子代理的记录文件，以及没有 toolUseId 的子代理记录文件；用量读记录时现算。
type claudeSubagents struct {
	byCall    map[string]string
	unmatched []string
	counted   map[string]bool
}

// claudeSubagentUsages 读 Claude Code 记录 path 的会话目录（sessionDir）里 subagents 下各子代理的 meta（只认真实路径在会话目录里的）。
func claudeSubagentUsages(e *env, path string) subagentUsages {
	session, ok := e.sessionDir(path)
	if !ok {
		return subagentUsages{(*claudeSubagents)(nil)}
	}
	dir := joinPath(session, "subagents")
	if !isDirFollow(dir) || !strings.HasPrefix(realPath(dir), session+"/") {
		return subagentUsages{(*claudeSubagents)(nil)}
	}
	s := &claudeSubagents{byCall: map[string]string{}, counted: map[string]bool{}}
	_ = eachSubagent(dir, func(_, file string, meta obj) bool {
		if toolUse := asString(meta["toolUseId"]); toolUse != "" {
			s.byCall[toolUse] = file
		} else {
			s.unmatched = append(s.unmatched, file)
		}
		return true
	})
	return subagentUsages{s}
}

// modelSubagents 按模型映射统计子会话用量（Antigravity 与 Codex 共用）。
type modelSubagents struct {
	unmatchedID string
	byCall      map[string]map[string][3]int64
	unmatched   map[string][3]int64
	mainTotal   [3]int64
	childModels map[string][3]int64
}

func newAgySubagents(u agystore.SessionHistoryUsage) modelSubagents {
	return modelSubagents{
		unmatchedID: "agy-children",
		byCall:      u.ByCall,
		unmatched:   u.Unmatched,
		mainTotal:   u.MainTotal,
		childModels: u.ChildModels,
	}
}

func newCodexSubagents(u codexstore.SessionHistoryUsage) modelSubagents {
	return modelSubagents{
		unmatchedID: "codex-children",
		byCall:      u.ByCall,
		unmatched:   u.Unmatched,
		mainTotal:   u.MainTotal,
		childModels: u.ChildModels,
	}
}

func (s modelSubagents) has(id string) bool {
	_, ok := s.byCall[id]
	return ok
}

func agyTokens(v [3]int64) ctxusage.Tokens {
	return ctxusage.Tokens{Input: v[0], Output: v[1], CacheRead: v[2]}
}

func agyAPITokens(v [3]int64) ctxusage.APITokens {
	return ctxusage.APITokens{Input: v[0], Output: v[1], CacheRead: v[2]}
}

func agyModelTokens(src map[string][3]int64) map[string]ctxusage.Tokens {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]ctxusage.Tokens, len(src))
	for m, v := range src {
		out[m] = agyTokens(v)
	}
	return out
}

func agyModelBuckets(src map[string][3]int64) map[usageBucket]ctxusage.APITokens {
	if len(src) == 0 {
		return nil
	}
	out := make(map[usageBucket]ctxusage.APITokens, len(src))
	for m, v := range src {
		out[usageBucket{model: m}] = agyAPITokens(v)
	}
	return out
}

func (s modelSubagents) add(id string, into map[usageBucket]ctxusage.APITokens) {
	for m, v := range s.byCall[id] {
		k := usageBucket{model: m}
		into[k] = into[k].Add(agyAPITokens(v))
	}
}

func (s modelSubagents) unmatchedEvent() *conv.HistoryEvent {
	if len(s.unmatched) == 0 {
		return nil
	}
	return subagentUsageEvent(s.unmatchedID, agyModelBuckets(s.unmatched))
}

func (s modelSubagents) baseline() *conv.HistoryUsageBaseline {
	mainTok := agyTokens(s.mainTotal)
	if mainTok.Total() <= 0 && len(s.childModels) == 0 {
		return nil
	}
	return &conv.HistoryUsageBaseline{
		Main:     mainTok,
		Children: agyModelTokens(s.childModels),
	}
}

// event 是发起子代理的调用 toolUse 后面跟的用量事件；子代理没有用量时是 nil。
func (s subagentUsages) event(toolUse string) *conv.HistoryEvent {
	models := map[usageBucket]ctxusage.APITokens{}
	s.add(toolUse, models)
	return subagentUsageEvent(toolUse, models)
}

func subagentUsageEvent(toolUse string, models map[usageBucket]ctxusage.APITokens) *conv.HistoryEvent {
	if len(models) == 0 {
		return nil
	}
	keys := slices.Collect(maps.Keys(models))
	slices.SortFunc(keys, func(a, b usageBucket) int {
		if a.model != b.model {
			return strings.Compare(a.model, b.model)
		}
		return strings.Compare(a.speed, b.speed)
	})
	list := make([]conv.SubagentUsageModel, 0, len(keys))
	for _, k := range keys {
		list = append(list, conv.SubagentUsageModel{Model: k.model, Usage: models[k]})
	}
	raw, _ := json.Marshal(struct {
		Type      string                    `json:"type"`
		ToolUseID string                    `json:"tool_use_id"`
		Models    []conv.SubagentUsageModel `json:"models"`
	}{"subagent_usage", toolUse, list})
	return &conv.HistoryEvent{
		Type:      "subagent_usage",
		ToolUseID: toolUse,
		Models:    list,
		Raw:       raw,
	}
}

func (s *claudeSubagents) has(id string) bool {
	if s == nil {
		return false
	}
	_, ok := s.byCall[id]
	return ok
}

func (s *claudeSubagents) add(id string, into map[usageBucket]ctxusage.APITokens) {
	if s == nil {
		return
	}
	s.total(id, into, map[string]bool{})
}

func (s *claudeSubagents) unmatchedEvent() *conv.HistoryEvent {
	if s == nil || len(s.unmatched) == 0 {
		return nil
	}
	models := map[usageBucket]ctxusage.APITokens{}
	seen := map[string]bool{}
	for _, file := range s.unmatched {
		if s.counted[file] {
			continue
		}
		s.counted[file] = true
		for _, child := range s.readAgent(file, models) {
			s.total(child, models, seen)
		}
	}
	return subagentUsageEvent("claude-subagents", models)
}

func (s *claudeSubagents) baseline() *conv.HistoryUsageBaseline { return nil }

// total 把调用 toolUse 发起的子代理连同它的子代理各模型的 token 数加进 into。seen 防着记录里绕回来。
func (s *claudeSubagents) total(toolUse string, into map[usageBucket]ctxusage.APITokens, seen map[string]bool) {
	file, ok := s.byCall[toolUse]
	if !ok || seen[toolUse] {
		return
	}
	seen[toolUse] = true
	if s.counted != nil {
		s.counted[file] = true
	}
	for _, child := range s.readAgent(file, into) {
		s.total(child, into, seen)
	}
}

// agentLine 是子代理记录里一条 assistant 行用得着的部分。
type agentLine struct {
	Message struct {
		ID      string              `json:"id"`
		Model   string              `json:"model"`
		Usage   *ctxusage.APITokens `json:"usage"`
		Content jsontext.Value      `json:"content"`
	} `json:"message"`
}

func normalizeAPITokens(u ctxusage.APITokens) ctxusage.APITokens {
	if u.Speed != "fast" {
		u.Speed = ""
	}
	if u.CacheCreation != nil && u.CacheCreation.Ephemeral5m <= 0 && u.CacheCreation.Ephemeral1h <= 0 {
		u.CacheCreation = nil
	}
	return u
}

// readAgent 把一个子代理记录的用量按模型与速率档加进 into，返回它又发起的子代理（调用的 id）。一条消息按内容块拆成几行，
// 每行都带同一份 usage，按消息 id 只算一次（取最后一行的）；Claude Code 合成的回答没有请求模型，不算。读不了时什么也不加。
func (s *claudeSubagents) readAgent(file string, into map[usageBucket]ctxusage.APITokens) (children []string) {
	f, err := openFile(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	type counted struct {
		model  string
		tokens ctxusage.APITokens
	}
	byID := map[string]counted{}
	lr := newLineReader(f)
	for n := 0; ; n++ {
		line, ok := lr.next()
		if !ok {
			break
		}
		var l agentLine
		if !has(line, `"type":"assistant"`) || jsonv2.Unmarshal(line, &l) != nil {
			continue
		}
		children = append(children, s.calls(l.Message.Content)...)
		m := l.Message
		if m.Usage == nil || !realModel(m.Model) {
			continue
		}
		id := m.ID
		if id == "" {
			id = "#" + strconv.Itoa(n)
		}
		byID[id] = counted{m.Model, normalizeAPITokens(*m.Usage)}
	}
	for _, c := range byID {
		k := usageBucket{model: c.model, speed: c.tokens.Speed}
		into[k] = into[k].Add(c.tokens)
	}
	return children
}

// calls 是回答内容里发起了子代理的工具调用（内容还没解开）。只解每块的类型和 id：工具参数可能很大（写入的整个文件），不解开它。
func (s *claudeSubagents) calls(content jsontext.Value) []string {
	if !bytes.Contains(content, []byte(`"tool_use"`)) {
		return nil
	}
	var blocks []struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if jsonv2.Unmarshal(content, &blocks) != nil {
		return nil
	}
	var out []string
	for _, b := range blocks {
		if b.Type == "tool_use" && s.has(b.ID) {
			out = append(out, b.ID)
		}
	}
	return out
}

// subagentCalls 是一条 history 事件（assistant）里发起了子代理的工具调用。
func (s subagentUsages) subagentCalls(e conv.HistoryEvent) []string {
	if e.Type != "assistant" || e.Message == nil {
		return nil
	}
	var out []string
	for _, b := range e.Message.Content.Blocks {
		if b.Type == "tool_use" && b.ID != "" && s.has(b.ID) {
			out = append(out, b.ID)
		}
	}
	return out
}

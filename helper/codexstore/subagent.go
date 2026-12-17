package codexstore

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

var anyUUIDRe = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// SubagentFound 是找到的一个 Codex 子代理线程 rollout。
type SubagentFound struct {
	Path string
	Meta conv.SubagentMeta
}

type subagentCallSpec struct {
	agentType   string
	description string
	model       string
}

// subAgentThreads 记下新格式 rollout 里 SubAgentActivity 条目给出的「调用 call_id → 子会话 ID」。
// 新版 Codex 的 spawn_agent 输出只有 task_name、nickname，send_message 的 target 也只是任务名，都不带子会话 ID；
// 子会话 ID 只在紧随调用写下的 event_msg item_completed 里（item.type 为 SubAgentActivity，item.id 是调用的 call_id，
// agent_thread_id 是子会话 ID）。真实记录里每条 started 都写在对应 spawn_agent 输出之前，所以读到输出时查这张表即可。
type subAgentThreads map[string]string

// subAgentActivity 是一条 SubAgentActivity 条目：callID 是对应调用，threadID 是子会话，kind 是
// started（派出）、interacted（发消息或等待）、completed、interrupted 等。
type subAgentActivity struct {
	callID, threadID, kind string
}

func parseSubAgentActivity(payload json.RawMessage) (subAgentActivity, bool) {
	if !bytes.Contains(payload, []byte(`"SubAgentActivity"`)) {
		return subAgentActivity{}, false
	}
	it, _, ok := parseItemEvent(payload)
	if !ok || it.Type != "subAgentActivity" || !IsSessionID(it.AgentThreadID) {
		return subAgentActivity{}, false
	}
	return subAgentActivity{callID: it.ID, threadID: it.AgentThreadID, kind: it.Kind}, true
}

func (m *subAgentThreads) observe(payload json.RawMessage) {
	if act, ok := parseSubAgentActivity(payload); ok {
		m.record(act)
	}
}

func (m *subAgentThreads) record(act subAgentActivity) {
	if act.callID == "" {
		return
	}
	if *m == nil {
		*m = subAgentThreads{}
	}
	(*m)[act.callID] = act.threadID
}

// childOf 给出调用 callID 指向的子会话：新格式查 SubAgentActivity 记下的对应，旧格式从工具输出里读。
func (m subAgentThreads) childOf(codexDir, callID, output string) string {
	if cid := m[callID]; cid != "" {
		return cid
	}
	return extractChildThreadID(codexDir, output)
}

type subagentCallRecord struct {
	callID  string
	childID string
	spec    subagentCallSpec
}

func isSubagentToolName(name string) bool {
	return harnessdef.NormalizeCodexCollabToolName(name) == "spawn_agent"
}

func extractSpawnSpec(name string, in map[string]any) subagentCallSpec {
	str := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := in[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	return subagentCallSpec{
		agentType:   str("agent_type", "agentType", "role"),
		description: str("description", "nickname", "agent_nickname", "task_name", "prompt", "message"),
		model:       str("model"),
	}
}

func extractChildThreadID(codexDir, output string) string {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj struct {
			AgentID           string   `json:"agent_id"`
			AgentIDCamel      string   `json:"agentId"`
			ThreadID          string   `json:"thread_id"`
			ThreadIDCamel     string   `json:"threadId"`
			ReceiverThreadIDs []string `json:"receiver_thread_ids"`
			ReceiverCamel     []string `json:"receiverThreadIds"`
		}
		if json.Unmarshal([]byte(trimmed), &obj) == nil {
			for _, cand := range []string{obj.AgentID, obj.AgentIDCamel, obj.ThreadID, obj.ThreadIDCamel} {
				if IsSessionID(cand) {
					return cand
				}
			}
			for _, list := range [][]string{obj.ReceiverThreadIDs, obj.ReceiverCamel} {
				for _, cand := range list {
					if IsSessionID(cand) {
						return cand
					}
				}
			}
		}
	}
	if codexDir != "" {
		for _, cand := range anyUUIDRe.FindAllString(trimmed, -1) {
			if HasRecordNamed(codexDir, cand) {
				return cand
			}
		}
	}
	return ""
}

func buildSubagentFound(codexDir, id, path string, spec subagentCallSpec) SubagentFound {
	meta := inspectChildRollout(codexDir, id, path)
	if meta.AgentType == "" {
		meta.AgentType = spec.agentType
	}
	if meta.Description == "" {
		meta.Description = spec.description
	}
	if meta.Model == "" {
		meta.Model = spec.model
	}
	if meta.Description == "" {
		meta.Description = ReadTitle(codexDir, id)
	}
	return SubagentFound{Path: path, Meta: meta}
}

func inspectChildRollout(codexDir, id, path string) conv.SubagentMeta {
	meta := conv.SubagentMeta{AgentID: id}
	rr, err := openRollout(path)
	if err != nil {
		return meta
	}
	defer rr.Close()

	state := codexMetaScan{pendingTools: map[string]bool{}}
	for {
		raw, rerr := rr.nextLine()
		if rerr != nil {
			break
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) != nil {
			continue
		}
		state.apply(&meta, rl)
	}
	if isActiveCodexHolder(id) {
		meta.Finished = false
	}
	return meta
}

func isActiveCodexHolder(id string) bool {
	for _, h := range ActiveHolders() {
		if strings.EqualFold(h.Session, id) {
			return true
		}
	}
	return false
}

type codexMetaScan struct {
	own          ownLines
	inTurn       bool
	pendingTools map[string]bool
}

func (s *codexMetaScan) apply(meta *conv.SubagentMeta, rl rolloutLine) {
	if s.own.skips(rl) {
		return
	}
	switch rl.Type {
	case "session_meta":
		var sm sessionMetaPayload
		if json.Unmarshal(rl.Payload, &sm) == nil {
			role, nick := parseSubagentSource(sm.Source)
			meta.AgentType = cmp.Or(meta.AgentType, role, sm.AgentRole)
			meta.Description = cmp.Or(meta.Description, nick, sm.AgentNickname)
		}
	case "turn_context":
		var tc turnContextPayload
		if json.Unmarshal(rl.Payload, &tc) == nil {
			if tc.Model != "" {
				meta.Model = tc.Model
			}
			if tc.Effort != "" {
				meta.Effort = tc.Effort
			}
		}
	case "event_msg":
		s.applyEventMsg(meta, rl.Payload)
	case "response_item":
		s.applyResponseItem(meta, rl.Payload)
	}
}

func (s *codexMetaScan) applyEventMsg(meta *conv.SubagentMeta, payload json.RawMessage) {
	var ev codexTreeEventPayload
	if json.Unmarshal(payload, &ev) != nil {
		return
	}
	switch ev.Type {
	case "task_started":
		s.inTurn = true
		clearCodexMetaOutcome(meta)
	case "user_message":
		clearCodexMetaOutcome(meta)
	case "task_complete":
		s.inTurn = false
		failed := ev.Error.text() != ""
		meta.Finished, meta.Stopped, meta.Failed = !failed, false, failed
	case "turn_aborted":
		s.inTurn = false
		meta.Finished, meta.Stopped, meta.Failed = false, true, false
	case "error":
		if ev.WillRetry {
			return
		}
		s.inTurn = false
		meta.Finished, meta.Stopped, meta.Failed = false, false, true
	case "turn_failed", "task_failed":
		s.inTurn = false
		meta.Finished, meta.Stopped, meta.Failed = false, false, true
	}
}

func (s *codexMetaScan) applyResponseItem(meta *conv.SubagentMeta, payload json.RawMessage) {
	var ri responseItemPayload
	if json.Unmarshal(payload, &ri) != nil {
		return
	}
	switch ri.Type {
	case "function_call", "custom_tool_call":
		if ri.CallID != "" {
			s.pendingTools[ri.CallID] = true
		}
		clearCodexMetaOutcome(meta)
	case "function_call_output", "custom_tool_call_output":
		delete(s.pendingTools, ri.CallID)
	case "web_search_call", "local_shell_call", "image_generation_call", "mcp_call", "mcp_tool_call":
		clearCodexMetaOutcome(meta)
	case "message":
		if ri.Role == "user" && !isInternalUserContext(extractContentText(ri.Content)) {
			clearCodexMetaOutcome(meta)
		} else if ri.Role == "assistant" && extractContentText(ri.Content) != "" {
			meta.Failed = false
			if !s.inTurn && len(s.pendingTools) == 0 {
				meta.Finished = true
			}
		}
	}
}

func clearCodexMetaOutcome(meta *conv.SubagentMeta) {
	meta.Finished = false
	meta.Stopped = false
	meta.Failed = false
}

func parseSubagentSource(raw json.RawMessage) (role, nickname string) {
	if len(raw) == 0 || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return "", ""
	}
	var src struct {
		Subagent struct {
			ThreadSpawn struct {
				AgentNickname string `json:"agent_nickname"`
				AgentRole     string `json:"agent_role"`
			} `json:"thread_spawn"`
		} `json:"subagent"`
	}
	if json.Unmarshal(raw, &src) != nil {
		return "", ""
	}
	return src.Subagent.ThreadSpawn.AgentRole, src.Subagent.ThreadSpawn.AgentNickname
}

// ReadSubagentZst 解压读取 .jsonl.zst 格式的 Codex 子线程 rollout 全文（带按文件元数据与锚点校验的有界 LRU 缓存）。
func ReadSubagentZst(path string) ([]byte, error) {
	data, _, err := ReadSubagentZstStat(path)
	return data, err
}

// ReadSubagentZstStat 解压读取 .jsonl.zst 全文并返回对应的文件元数据快照，避免调用方二次 stat 产生竞态。
func ReadSubagentZstStat(path string) ([]byte, fsutil.FileStat, error) {
	raw, st, _, _, err := readSubagentZstCached(path)
	if err != nil {
		return nil, fsutil.FileStat{}, err
	}
	return bytes.Clone(raw), st, nil
}

// SubagentChunkEvents 将读取到的 Codex 子线程 rollout 整行块解析为强类型 SubagentEvent 流；
// 当 startLine > 0 时优先命中增量状态缓存续读，缓存未命中或文件发生截断/替换时安全回退从第 0 行重读。
func SubagentChunkEvents(path string, data []byte, startLine int64) ([]conv.SubagentEvent, int64) {
	if len(data) == 0 {
		return nil, startLine
	}
	cleanPath := ""
	isZst := false
	if path != "" {
		cleanPath = filepath.Clean(path)
		isZst = strings.HasSuffix(cleanPath, ".zst")
	}
	if startLine == 0 && isZst {
		if events, nextLine, ok := defaultSubagentZstCache.lookupParsed(cleanPath, data); ok {
			return events, nextLine
		}
	}

	codexDir, sid, _ := ParseTranscriptPath(path)
	var (
		b      *timelineBuilder
		seeded subagentSeedOutcome
	)
	hasPrompt := false
	if startLine > 0 && cleanPath != "" {
		seeded = seedSubagentState(cleanPath, codexDir, sid, startLine)
		b = seeded.builder
		hasPrompt = seeded.hasPrompt
	} else {
		b = newSubagentTimelineBuilder(codexDir, sid)
	}
	b.tl.Events = nil
	b.tl.Owners = nil
	b.line = int(startLine)

	chunkData := data
	for len(data) > 0 {
		nl := bytes.IndexByte(data, '\n')
		var raw []byte
		if nl >= 0 {
			raw, data = data[:nl], data[nl+1:]
		} else {
			raw, data = data, nil
		}
		b.consumeRaw(raw, 0)
	}
	endLine := int64(b.line)
	hasPromptAfter := hasPrompt || slices.ContainsFunc(b.tl.Events, isUserPromptEvent)

	// 在 showPending() 之前抓取跨块状态快照：showPending 会推进 seq 并向 Events 追加临时调用，不能污染续读状态。
	var snap *timelineBuilder
	endsWithNL := len(chunkData) > 0 && chunkData[len(chunkData)-1] == '\n'
	if cleanPath != "" && endsWithNL {
		if !isZst {
			if startLine == 0 {
				if st := fsutil.StatFile(cleanPath); st.Exists && st.Regular && st.Size >= int64(len(chunkData)) {
					snap = b.cloneSubagentState()
					defaultSubagentStateCache.put(cleanPath, &subagentStateCheckpoint{
						stat:       st,
						line:       endLine,
						offset:     int64(len(chunkData)),
						headAnchor: extendHeadAnchor(nil, chunkData),
						tailAnchor: extendTailAnchor(nil, chunkData),
						hasPrompt:  hasPromptAfter,
						builder:    snap,
					}, 0, false)
				}
			} else if seeded.offset >= 0 {
				snap = b.cloneSubagentState()
				defaultSubagentStateCache.put(cleanPath, &subagentStateCheckpoint{
					stat:       seeded.stat,
					line:       endLine,
					offset:     seeded.offset + int64(len(chunkData)),
					headAnchor: extendHeadAnchor(seeded.headAnchor, chunkData),
					tailAnchor: extendTailAnchor(seeded.tailAnchor, chunkData),
					hasPrompt:  hasPromptAfter,
					builder:    snap,
				}, seeded.matchedLine, seeded.invalidated)
			}
		} else if startLine > 0 && seeded.stat.Exists {
			snap = b.cloneSubagentState()
			defaultSubagentStateCache.put(cleanPath, &subagentStateCheckpoint{
				stat:       seeded.stat,
				line:       endLine,
				offset:     -1,
				headAnchor: seeded.headAnchor,
				tailAnchor: seeded.tailAnchor,
				isZst:      true,
				hasPrompt:  hasPromptAfter,
				builder:    snap,
			}, seeded.matchedLine, seeded.invalidated)
		} else if startLine == 0 && defaultSubagentZstCache.isStrictPrefix(cleanPath, chunkData) {
			snap = b.cloneSubagentState()
		}
	}

	b.showPending()
	events := make([]conv.SubagentEvent, 0, len(b.tl.Events))
	for _, he := range b.tl.Events {
		ev := conv.SubagentEvent{
			Type:          he.Type,
			Effort:        he.Effort,
			Timestamp:     he.Timestamp,
			ToolUseResult: he.ToolUseResult,
		}
		if he.Message != nil {
			ev.Message = *he.Message
		}
		if !hasPrompt && isUserPromptEvent(he) {
			ev.Prompt = true
			hasPrompt = true
		}
		events = append(events, ev)
	}

	if startLine == 0 && isZst && cleanPath != "" {
		if st, head, tail, isPrefix := defaultSubagentZstCache.storeParsed(cleanPath, chunkData, events, endLine); isPrefix && endsWithNL && snap != nil {
			defaultSubagentStateCache.put(cleanPath, &subagentStateCheckpoint{
				stat:       st,
				line:       endLine,
				offset:     -1,
				headAnchor: head,
				tailAnchor: tail,
				isZst:      true,
				hasPrompt:  hasPromptAfter,
				builder:    snap,
			}, 0, false)
		}
	}
	return events, endLine
}

func isUserPromptEvent(he conv.HistoryEvent) bool {
	if he.Type != "user" || he.Message == nil {
		return false
	}
	for _, blk := range he.Message.Content.Blocks {
		if blk.Type == "tool_result" {
			return false
		}
		if blk.Type == "text" && strings.TrimSpace(blk.Text) != "" {
			return true
		}
	}
	return false
}

// HistoryUsage 统计父会话历史回放所需的 Codex 子线程用量。
func HistoryUsage(codexDir, parentPath string) conv.SessionHistoryUsage {
	tl, err := ReadTimeline(parentPath)
	if err != nil {
		return emptyHistoryUsage()
	}
	stats, _ := tl.historyUsage(codexDir, nil)
	return stats
}

// ConversationUsage 汇总会话的各轮费用，并提供按模型归集的子代理 token 统计。
func (tl *Timeline) ConversationUsage(codexDir string) (*usage.Tracker, conv.SessionHistoryUsage) {
	resolver := &rolloutBillingResolver{}
	stats, children := tl.historyUsage(codexDir, resolver)
	return tl.fullUsage(codexDir, children, resolver), stats
}

type childUsageKey struct {
	model, tier, billing string
	dayMs                int64
	autoReview           bool
}

func boolCmp(a, b bool) int {
	if a == b {
		return 0
	}
	if !a {
		return -1
	}
	return 1
}

type childUsage map[childUsageKey][3]int64

func (tl *Timeline) historyUsage(codexDir string, resolver *rolloutBillingResolver) (conv.SessionHistoryUsage, map[string]childUsage) {
	if codexDir == "" {
		codexDir = tl.codexDir
	}
	out := emptyHistoryUsage()
	out.MainTotal = [3]int64{tl.mainTokens.Input, tl.mainTokens.Output, tl.mainTokens.CacheRead}
	if codexDir == "" || len(tl.subagentCalls) == 0 {
		return out, nil
	}
	files := make(map[string][]string, len(tl.subagentCalls))
	for _, call := range tl.subagentCalls {
		if call.childID != "" && call.childID != tl.sessionID {
			files[call.childID] = nil
		}
	}
	if len(files) > 0 {
		AppendRecordsNamed(context.Background(), codexDir, files)
	}
	children := make(map[string]childUsage, len(tl.subagentCalls))
	claimed := map[string]bool{tl.sessionID: true}
	for _, call := range tl.subagentCalls {
		if claimed[call.childID] {
			continue
		}
		totals := sumSubagentTreeUsage(codexDir, call.childID, tl.sessionID, claimed, files, resolver)
		if len(totals) > 0 {
			children[call.callID] = totals
			byModel := make(map[string][3]int64)
			for k, tokens := range totals {
				byModel[k.model] = addTriplet(byModel[k.model], tokens)
				out.ChildModels[k.model] = addTriplet(out.ChildModels[k.model], tokens)
			}
			out.ByCall[call.callID] = byModel
		}
	}
	return out, children
}

func emptyHistoryUsage() conv.SessionHistoryUsage {
	return conv.SessionHistoryUsage{
		ByCall:      map[string]map[string][3]int64{},
		Unmatched:   map[string][3]int64{},
		ChildModels: map[string][3]int64{},
	}
}

func sumSubagentTreeUsage(codexDir, rootID, mainSessionID string, seen map[string]bool, files map[string][]string, resolver *rolloutBillingResolver) childUsage {
	totals := childUsage{}
	queue := []string{rootID}
	seen[rootID] = true
	for len(queue) > 0 {
		var missing map[string][]string
		for _, id := range queue {
			if _, ok := files[id]; !ok {
				if missing == nil {
					missing = map[string][]string{}
				}
				missing[id] = nil
			}
		}
		if len(missing) > 0 {
			AppendRecordsNamed(context.Background(), codexDir, missing)
			for id, paths := range missing {
				files[id] = paths
			}
		}
		cid := queue[0]
		queue = queue[1:]
		paths := files[cid]
		if len(paths) == 0 {
			continue
		}
		samples, children := summarizeRolloutUsage(codexDir, paths[0], mainSessionID, resolver)
		for k, tokens := range samples {
			totals[k] = addTriplet(totals[k], tokens)
		}
		for _, ch := range children {
			if IsSessionID(ch) && !seen[ch] {
				seen[ch] = true
				queue = append(queue, ch)
			}
		}
	}
	return totals
}

type rolloutUsageAcc struct {
	own        ownLines
	codexDir   string
	resolver   *rolloutBillingResolver
	auth       rolloutAuthMeta
	samples    childUsage
	pending    map[string]bool
	children   []string
	threads    subAgentThreads
	model      string
	tier       string
	autoReview bool
	prevTotal  [3]int64
	hasPrev    bool
}

func (a *rolloutUsageAcc) consume(rl rolloutLine) {
	if a.own.skips(rl) {
		return
	}
	switch rl.Type {
	case "session_meta":
		var m sessionMetaPayload
		if json.Unmarshal(rl.Payload, &m) == nil {
			a.autoReview = a.autoReview || m.isAutoReview()
			a.auth.applySessionMeta(m, a.auth.sessionID)
		}
	case "turn_context":
		var tc turnContextPayload
		if json.Unmarshal(rl.Payload, &tc) == nil {
			a.model, a.tier = cmp.Or(tc.Model, a.model), cmp.Or(tc.ServiceTier, a.tier)
		}
	case "event_msg":
		a.threads.observe(rl.Payload)
		if bytes.Contains(rl.Payload, []byte(`"token_count"`)) {
			a.consumeTokenCount(rl)
		} else if settings := readThreadUsageSettings(rl.Payload); settings != nil {
			a.model, a.tier = cmp.Or(settings.Model, a.model), settings.ServiceTier
			a.auth.applyModelProvider(settings.ModelProviderID)
		}
	case "response_item":
		a.consumeResponseItem(rl.Payload)
	}
}

func (a *rolloutUsageAcc) consumeTokenCount(rl rolloutLine) {
	var ev eventMsgPayload
	if json.Unmarshal(rl.Payload, &ev) != nil || ev.Type != "token_count" || ev.Info == nil {
		return
	}
	var delta [3]int64
	if ev.Info.TotalTokenUsage != nil {
		cur := normalizeCodexTokens(ev.Info.TotalTokenUsage)
		delta = tokenDelta(cur, a.prevTotal, a.hasPrev)
		a.prevTotal, a.hasPrev = cur, true
	} else if ev.Info.LastTokenUsage != nil {
		delta = normalizeCodexTokens(ev.Info.LastTokenUsage)
	}
	if delta != [3]int64{} && a.model != "" {
		var k childUsageKey
		if a.resolver == nil {
			k = childUsageKey{model: a.model}
		} else {
			ts := parseTimestampMillis(rl.Timestamp)
			day := usage.PricingBucketMs(ts)
			billing := a.resolver.resolve(a.codexDir, a.auth, ts)
			k = childUsageKey{a.model, usage.NormalizeTier(a.tier), billing, day, a.autoReview}
		}
		a.samples[k] = addTriplet(a.samples[k], delta)
	}
}

func (a *rolloutUsageAcc) consumeResponseItem(payload json.RawMessage) {
	var ri responseItemPayload
	if json.Unmarshal(payload, &ri) != nil {
		return
	}
	switch ri.Type {
	case "function_call", "custom_tool_call":
		if isSubagentToolName(ri.Name) && ri.CallID != "" {
			a.pending[ri.CallID] = true
		}
	case "function_call_output", "custom_tool_call_output":
		if a.pending[ri.CallID] {
			delete(a.pending, ri.CallID)
			if cid := a.threads.childOf(a.codexDir, ri.CallID, outputText(ri.Output)); cid != "" {
				a.children = append(a.children, cid)
			}
		}
	}
}

func summarizeRolloutUsage(codexDir, path, rootSessionID string, resolver *rolloutBillingResolver) (childUsage, []string) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, nil
	}
	defer rr.Close()

	_, sid, _ := ParseTranscriptPath(path)
	acc := &rolloutUsageAcc{
		codexDir: codexDir,
		resolver: resolver,
		auth:     rolloutAuthMeta{sessionID: sid, rootID: rootSessionID},
		samples:  childUsage{},
		pending:  map[string]bool{},
	}
	for {
		raw, rerr := rr.nextLine()
		if rerr != nil {
			break
		}
		if !fsutil.HasAny(raw, `"session_meta"`, `"turn_context"`, `"SubAgentActivity"`, `"token_count"`, `"thread_settings_applied"`, `"function_call"`, `"function_call_output"`, `"custom_tool_call"`, `"custom_tool_call_output"`) {
			continue
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) == nil {
			acc.consume(rl)
		}
	}
	return acc.samples, acc.children
}

func (a *rolloutAuthMeta) applySessionMeta(m sessionMetaPayload, fallbackID string) {
	if a.sessionID != "" && m.ID != "" && !strings.EqualFold(m.ID, a.sessionID) {
		return
	}
	a.sessionID = cmp.Or(a.sessionID, m.ID, fallbackID)
	a.rootID = cmp.Or(m.SessionID, a.rootID)
	if m.AccountScoped {
		a.accountScoped = true
	}
	if m.CreatorAccountID != "" {
		a.creatorAccountID = strings.TrimSpace(m.CreatorAccountID)
	}
	if m.ModelProvider != "" {
		a.modelProvider = strings.TrimSpace(m.ModelProvider)
	}
}

func (a *rolloutAuthMeta) applyModelProvider(provider string) {
	if a.modelProvider == "" {
		a.modelProvider = strings.TrimSpace(provider)
	}
}

type rolloutBillingResolver struct {
	sessionsLoaded bool
	switchesLoaded bool
	sessions       map[string][]acctlog.SessionEntry
	sorted         map[string]bool
	switches       []acctlog.SwitchEntry
}

func (r *rolloutBillingResolver) dataDir(codexDir string) string {
	return acctlog.DataDir(filepath.Dir(filepath.Clean(codexDir)))
}

func (r *rolloutBillingResolver) ensureSessions(codexDir string) {
	if r.sessionsLoaded || codexDir == "" {
		return
	}
	r.sessionsLoaded = true
	sessions, _, err := acctlog.ReadSessions(r.dataDir(codexDir), acctlog.ToolCodex)
	if err == nil && len(sessions) > 0 {
		r.sessions = make(map[string][]acctlog.SessionEntry, len(sessions))
		for _, e := range sessions {
			r.sessions[e.SessionID] = append(r.sessions[e.SessionID], e)
		}
	}
}

func (r *rolloutBillingResolver) ensureSwitches(codexDir string) {
	if r.switchesLoaded || codexDir == "" {
		return
	}
	r.switchesLoaded = true
	switches, _, err := acctlog.ReadSwitches(r.dataDir(codexDir), acctlog.ToolCodex)
	if err == nil && len(switches) > 0 {
		sort.SliceStable(switches, func(i, j int) bool {
			if switches[i].TS != switches[j].TS {
				return switches[i].TS < switches[j].TS
			}
			return switches[i].Account < switches[j].Account
		})
		r.switches = switches
	}
}

func (r *rolloutBillingResolver) lookupSession(sid string, tsSec float64) (acctlog.SessionEntry, bool) {
	rows := r.sessions[sid]
	if sid == "" || len(rows) == 0 {
		return acctlog.SessionEntry{}, false
	}
	if len(rows) > 1 && !r.sorted[sid] {
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].TS != rows[j].TS {
				return rows[i].TS < rows[j].TS
			}
			return rows[i].Account < rows[j].Account
		})
		if r.sorted == nil {
			r.sorted = map[string]bool{}
		}
		r.sorted[sid] = true
	}
	if tsSec <= 0 {
		return rows[len(rows)-1], true
	}
	return acctlog.LookupAt(rows, tsSec, func(e acctlog.SessionEntry) float64 { return e.TS })
}

func (r *rolloutBillingResolver) resolve(codexDir string, auth rolloutAuthMeta, tsMs int64) string {
	if !usage.IsOfficialOpenAIProvider(auth.modelProvider) {
		return usage.CodexBillingRelay
	}
	fallback := usage.CodexBillingSubscription
	if auth.accountScoped && auth.creatorAccountID == "" {
		fallback = usage.CodexBillingAPI
	}
	r.ensureSessions(codexDir)
	tsSec := float64(tsMs) / 1000
	if row, ok := r.lookupSession(auth.sessionID, tsSec); ok {
		if row.Target {
			return usage.CodexTargetBilling(row.AccountID)
		}
		if auth.creatorAccountID == "" && sessionproto.IsAPIKeyAccountID(row.AccountID) {
			return usage.CodexBillingAPI
		}
		return fallback
	}
	if auth.rootID != "" && auth.rootID != auth.sessionID {
		if row, ok := r.lookupSession(auth.rootID, tsSec); ok {
			if row.Target {
				return usage.CodexTargetBilling(row.AccountID)
			}
			if auth.creatorAccountID == "" && sessionproto.IsAPIKeyAccountID(row.AccountID) {
				return usage.CodexBillingAPI
			}
			return fallback
		}
	}
	if tsSec > 0 && auth.creatorAccountID == "" {
		r.ensureSwitches(codexDir)
		if sw, ok := acctlog.LookupAt(r.switches, tsSec, func(e acctlog.SwitchEntry) float64 { return e.TS }); ok {
			if sw.Target {
				return usage.CodexTargetBilling(sw.AccountID)
			}
			if sessionproto.IsAPIKeyAccountID(sw.AccountID) {
				return usage.CodexBillingAPI
			}
		}
	}
	return fallback
}

func normalizeCodexTokens(tu *tokenUsageFields) [3]int64 {
	return [3]int64{
		max(tu.InputTokens-tu.CachedInputTokens, 0),
		max(tu.OutputTokens, 0),
		max(tu.CachedInputTokens, 0),
	}
}

func tokenDelta(cur, prev [3]int64, hasPrev bool) [3]int64 {
	if !hasPrev {
		return cur
	}
	return [3]int64{
		max(cur[0]-prev[0], 0),
		max(cur[1]-prev[1], 0),
		max(cur[2]-prev[2], 0),
	}
}

func addTriplet(a, b [3]int64) [3]int64 {
	return [3]int64{a[0] + b[0], a[1] + b[1], a[2] + b[2]}
}

package agystore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/transcript"
)

var anyUUIDRe = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// FindUUID 返回文本中匹配的第一个 UUID；找不到时返回空串。
func FindUUID(text string) string { return anyUUIDRe.FindString(text) }

// SubagentFound 是找到的一个 agy 子代理会话。
type SubagentFound struct {
	Path string
	Meta conv.SubagentMeta
}

// SubagentProgress 是异步子代理及其后代树（例如 /boost 流水线）的实时进度快照。
type SubagentProgress struct {
	Known    bool
	Running  bool
	Progress string
	ToolUses int
	Summary  string
	// Stopped 是根子代理没在跑的原因：SubagentFailed（报错停了）、SubagentKilled（被终止）、SubagentStopped（收到全停通知中断）；正常收尾或还在跑时为空。
	Stopped string
	// Error 是 Stopped 为 SubagentFailed 时父会话收到的报错原因。
	Error string
	// ErrorAt 是父会话最近一次报错通知的时间戳。
	ErrorAt time.Time
}

// FindSubagent 按发起它的 invoke_subagent 调用 toolUse（或已知的会话号 hint）在父会话 sessions 及其后代子代理树下找子代理记录。
func FindSubagent(agyDir, toolUse, hint string, sessions []string) (SubagentFound, bool) {
	return defaultAgentTreeReader.FindSubagent(agyDir, toolUse, hint, sessions)
}

// SubagentCallArgs 是一次 invoke_subagent 的参数，按它到父会话记录里认派出去的子代理。
type SubagentCallArgs struct {
	Role, TypeName, Prompt string
}

// SubagentMatch 是认出的子代理会话号和这次调用写入记录的结果文字；没认出时都为空。
type SubagentMatch struct {
	ChildID, Output string
}

// FindSubagentsByCalls 按每次 invoke_subagent 的参数在父会话 transcript.jsonl 中反查最近一次匹配、
// 且不在 claimed 里（已认给别的调用）的子代理会话号，连同这次调用写入记录的结果文字（后台子代理是「Created the following subagent: …」回执）。
// 前面的调用认走的子代理，后面的不再认；claimed 本身不改。结果和 calls 一一对应。
// 供 ACP 实时流未返回子代理 UUID 时使用：agy 1.5.20 的 ACP 在 invoke_subagent 完成时既不带 UUID 也不带结果文字。
// ACP 报完成时 agy 不一定已把这次的结果写进记录，配不上时返回空，由调用方稍后再找，不拿别的派发顶替。
// 只读一次尾部窗口（toolOutputTailBytes），不整份读协调者几十 MB 的记录。
func FindSubagentsByCalls(agyDir, parentSession string, calls []SubagentCallArgs, claimed map[string]bool) []SubagentMatch {
	out := make([]SubagentMatch, len(calls))
	if len(calls) == 0 || !IsSessionID(parentSession) {
		return out
	}
	steps, head, err := readStepsTail(TranscriptPath(agyDir, parentSession), toolOutputTailBytes)
	if err != nil {
		return out
	}
	recorded := collectSubagentCalls(agyDir, parentSession, steps, head)
	args := make([]map[string]any, len(recorded))
	for i, c := range recorded {
		args[i] = DecodeToolArgs(c.rawArgs)
	}
	taken := maps.Clone(claimed)
	if taken == nil {
		taken = map[string]bool{}
	}
	for i, want := range calls {
		for j, c := range slices.Backward(recorded) {
			if !taken[c.childID] && callArgsMatch(args[j], want.Role, want.TypeName, want.Prompt) {
				taken[c.childID] = true
				out[i] = SubagentMatch{ChildID: c.childID, Output: c.output}
				break
			}
		}
	}
	return out
}

type pairedToolResult struct {
	call        queuedCall
	plannerStep *rawStep
	res         rawStep
}

// toolOutputTailBytes、toolOutputFullTailBytes 是 FindToolOutput 在 transcript.jsonl、transcript_full.jsonl 里看的文件尾部窗口：
// 它在桥的事件队列上、工具刚完成时调用，要找的这一步就在文件末尾附近；协调者的记录在长时间的 swarm 里能到几十 MB，
// 不能每完成一个工具就整份读一遍。这一步的那一行比窗口还大时找不到，工具输出照 ACP 报的（空）。
const (
	toolOutputTailBytes     = 4 << 20
	toolOutputFullTailBytes = 8 << 20
)

// MaxTranscriptStepIndex 返回会话记录尾部窗口里最大的 step_index，读不到或为空时返回 -1。
func MaxTranscriptStepIndex(agyDir, sessionID string) int {
	if agyDir == "" || !IsSessionID(sessionID) {
		return -1
	}
	steps, _, err := readStepsTail(TranscriptPath(agyDir, sessionID), toolOutputTailBytes)
	if err != nil || len(steps) == 0 {
		return -1
	}
	maxIdx := -1
	for _, st := range steps {
		if st.StepIndex > maxIdx {
			maxIdx = st.StepIndex
		}
	}
	return maxIdx
}

// FindToolOutput 扫描会话 transcript.jsonl 的尾部窗口（toolOutputTailBytes），按调用 ID 或工具名与入参匹配对应的 GENERIC 工具输出。
// 仅在命中的那一条结果存在截断字段时才按需读取 transcript_full.jsonl 的尾部窗口，跳过完整时间线构建与元信息读取。
func FindToolOutput(agyDir, sessionID, toolName, callID string, rawInput json.RawMessage) string {
	out, _, _ := FindToolOutputAfter(agyDir, sessionID, toolName, callID, rawInput, 0, nil)
	return out
}

type sessionContextLoader struct {
	agyDir    string
	sessionID string
	steps     []rawStep
	loaded    bool
	resolver  mcpNameResolver
}

func (l *sessionContextLoader) get() *mcpNameResolver {
	if !l.loaded {
		l.loaded = true
		home, cwd := resolveSessionContext(l.agyDir, l.sessionID, l.steps)
		l.resolver = mcpNameResolver{home: home, cwd: cwd}
	}
	return &l.resolver
}

// ToolOutputTail 缓存同一次会话 transcript.jsonl 尾部窗口配对后的工具调用与结果，供单次或批量补读复用。
type ToolOutputTail struct {
	path  string
	pairs []pairedToolResult
	ctx   sessionContextLoader
}

// ReadToolOutputTail 读会话 transcript.jsonl 的尾部窗口（toolOutputTailBytes）并完成调用与结果配对。
func ReadToolOutputTail(agyDir, sessionID string) *ToolOutputTail {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	path := TranscriptPath(agyDir, sessionID)
	steps, head, err := readStepsTail(path, toolOutputTailBytes)
	if err != nil || len(steps) == 0 {
		return nil
	}
	var pairs []pairedToolResult
	eachPairedToolResult(sessionID, steps, head, func(call queuedCall, plannerStep, st *rawStep) {
		pairs = append(pairs, pairedToolResult{call: call, plannerStep: plannerStep, res: *st})
	})
	return &ToolOutputTail{
		path:  path,
		pairs: pairs,
		ctx:   sessionContextLoader{agyDir: agyDir, sessionID: sessionID, steps: steps},
	}
}

// FindAfter 在已配对的尾部窗口结果中查找调用 ID 或工具名与入参匹配、且未在 claimed 中认领过的输出。
func (t *ToolOutputTail) FindAfter(toolName, callID string, rawInput json.RawMessage, minStep int, claimed map[int]bool) (output string, stepIndex int, found bool) {
	if t == nil || len(t.pairs) == 0 || (toolName == "" && callID == "") {
		return "", -1, false
	}
	var (
		matchedID  *rawStep
		candidates []pairedToolResult
	)
	for i := range t.pairs {
		p := &t.pairs[i]
		if callID != "" && p.call.id == callID && (p.res.genericOutput() != "" || len(p.res.TruncatedFields) > 0) {
			matchedID = &p.res
		}
		if toolName != "" && rawToolMatchesNameWith(p.call.tool, toolName, t.ctx.get) {
			candidates = append(candidates, *p)
		}
	}
	if matchedID != nil && matchedID.StepIndex >= minStep && !claimed[matchedID.StepIndex] {
		if out := resolveRawStepOutput(t.path, *matchedID); out != "" {
			return out, matchedID.StepIndex, true
		}
	}
	return pickCandidateToolOutputAfter(t.path, candidates, marshalJSONFieldValues(rawInput), minStep, claimed)
}

// FindToolOutputAfter 同 FindToolOutput，但过滤掉 step_index 小于 minStep 以及已在 claimed 中认领过的结果步骤，
// 防止新调用记录写入滞后时错把历史同名调用的输出顶替返回。
func FindToolOutputAfter(agyDir, sessionID, toolName, callID string, rawInput json.RawMessage, minStep int, claimed map[int]bool) (output string, stepIndex int, found bool) {
	return ReadToolOutputTail(agyDir, sessionID).FindAfter(toolName, callID, rawInput, minStep, claimed)
}

// eachPairedToolResult 把 steps 里的 GENERIC 结果和发起它的调用配对，每配上一对调一次 fn（plannerStep 是发起调用的那一步）。
// head 为真时 steps 只是文件尾部，窗口前发起的调用不在队列里：结果带的 tool_call_id 在队列里找不到时跳过，不按先后配给窗口里别的调用。
func eachPairedToolResult(sessionID string, steps []rawStep, head bool, fn func(call queuedCall, plannerStep, res *rawStep)) {
	var pending callQueue
	plannerByIdx := map[int]*rawStep{}
	for i := range steps {
		st := &steps[i]
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			plannerByIdx[st.StepIndex] = st
			pending.push(sessionID, *st)
		case "GENERIC":
			if head && st.ToolCallID != "" && !slices.ContainsFunc(pending, func(c queuedCall) bool { return c.id == st.ToolCallID }) {
				continue
			}
			if call, ok := pending.pop(*st); ok {
				fn(call, plannerByIdx[call.stepIndex], st)
			}
		}
	}
}

func pickCandidateToolOutputAfter(path string, candidates []pairedToolResult, wantInput map[string]string, minStep int, claimed map[int]bool) (string, int, bool) {
	// 首次遇到截断候选时按需一次性扫描 transcript_full.jsonl，确保整次匹配至多读一遍全量文件。
	var fullSteps map[int]rawStep
	fullLoaded := false
	loadFull := func(upTo int) {
		if fullLoaded || path == "" {
			return
		}
		fullLoaded = true
		need := map[int]bool{}
		for j := 0; j <= upTo; j++ {
			c := candidates[j]
			if len(c.res.TruncatedFields) > 0 {
				need[c.res.StepIndex] = true
			}
			if toolCallsTruncated(c.plannerStep) {
				need[c.plannerStep.StepIndex] = true
			}
		}
		fullSteps = readFullStepsFor(path, need, toolOutputFullTailBytes)
	}
	hydrate := func(upTo int, st rawStep) rawStep {
		if len(st.TruncatedFields) == 0 {
			return st
		}
		loadFull(upTo)
		if full, ok := fullSteps[st.StepIndex]; ok {
			return mergeFullStep(st, full)
		}
		return st
	}

	fallbackIdx := -1
	var fallbackOut string
	var fallbackStep int
	for i := len(candidates) - 1; i >= 0; i-- {
		c := candidates[i]
		if c.res.StepIndex < minStep || claimed[c.res.StepIndex] {
			continue
		}
		ok, out := candidateHasOutput(c.res, func(st rawStep) rawStep { return hydrate(i, st) })
		if !ok {
			continue
		}
		if len(wantInput) == 0 {
			return out, c.res.StepIndex, true
		}
		args, complete := resolvePairedToolArgs(c, func(st rawStep) rawStep { return hydrate(i, st) })
		if toolInputMatchesMarshaled(wantInput, args) {
			return out, c.res.StepIndex, true
		}
		if (!complete || len(args) == 0) && fallbackIdx < 0 {
			fallbackIdx = i
			fallbackOut = out
			fallbackStep = c.res.StepIndex
		}
	}
	if fallbackIdx >= 0 {
		return fallbackOut, fallbackStep, true
	}
	return "", -1, false
}

func candidateHasOutput(res rawStep, hydrate func(rawStep) rawStep) (bool, string) {
	if len(res.TruncatedFields) > 0 {
		res = hydrate(res)
	}
	out := clipString(res.genericOutput())
	return out != "", out
}

// toolCallsTruncated：发起调用的那一步 plannerStep（可以是 nil）在记录里的 tool_calls 被截断了，入参不全。
func toolCallsTruncated(plannerStep *rawStep) bool {
	return plannerStep != nil && slices.Contains(plannerStep.TruncatedFields, "tool_calls")
}

func resolvePairedToolArgs(c pairedToolResult, hydrate func(rawStep) rawStep) (map[string]any, bool) {
	args := c.call.tool.Args
	complete := !toolCallsTruncated(c.plannerStep)
	if !complete {
		full := hydrate(*c.plannerStep)
		if !toolCallsTruncated(&full) && c.call.idx < len(full.ToolCalls) {
			args = full.ToolCalls[c.call.idx].Args
			complete = true
		}
	}
	return DecodeToolArgs(args), complete
}

func rawToolMatchesNameWith(tc rawTool, wantName string, get func() *mcpNameResolver) bool {
	if tc.Name == wantName {
		return true
	}
	if strings.HasPrefix(tc.Name, "mcp_") || strings.HasPrefix(tc.Name, "phone:") || strings.HasPrefix(tc.Name, "zeta-phone-use:") {
		return get().normalizeMCP(tc.Name) == wantName
	}
	if tc.Name == "call_mcp_tool" {
		return get().normalize(tc.Name, DecodeToolArgs(tc.Args)) == wantName
	}
	return false
}

func rawToolMatchesName(tc rawTool, wantName, home, cwd string) bool {
	r := mcpNameResolver{home: home, cwd: cwd}
	return rawToolMatchesNameWith(tc, wantName, func() *mcpNameResolver { return &r })
}

func resolveRawStepOutput(transcriptPath string, st rawStep) string {
	if len(st.TruncatedFields) > 0 {
		if full, ok := readFullStepsFor(transcriptPath, map[int]bool{st.StepIndex: true}, toolOutputFullTailBytes)[st.StepIndex]; ok {
			st = mergeFullStep(st, full)
		}
	}
	return clipString(st.genericOutput())
}

func marshalJSONFieldValues(raw json.RawMessage) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		b, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		out[k] = string(b)
	}
	return out
}

func toolInputMatchesMarshaled(want map[string]string, got map[string]any) bool {
	if len(want) == 0 || len(got) == 0 {
		return false
	}
	for k, wantJSON := range want {
		gv, ok := got[k]
		if !ok {
			return false
		}
		gb, err := json.Marshal(gv)
		if err != nil || string(gb) != wantJSON {
			return false
		}
	}
	return true
}

func callArgsMatch(args map[string]any, role, typeName, prompt string) bool {
	if role != "" && args["Role"] != role {
		return false
	}
	if typeName != "" && args["TypeName"] != typeName {
		return false
	}
	if prompt != "" && !promptMatches(args["Prompt"], prompt) {
		return false
	}
	return role != "" || typeName != "" || prompt != ""
}

// promptMatches：记录里的 Prompt 与调用时的 prompt 相同，或是它被 agy 截断后的样子（按截断前那一段比前缀）。
func promptMatches(recorded any, prompt string) bool {
	s, _ := recorded.(string)
	if s == prompt {
		return true
	}
	head, ok := truncatedArgHead(s)
	return ok && head != "" && strings.HasPrefix(prompt, head)
}

// truncatedArgHead 把 agy 截断过的参数值解回截断前那一段原文。
// agy 1.5.21 实测：参数值在记录里是 JSON 编码后的串，超过 2048 字节时只留编码串的前 2048 字节（退到字符边界），
// 后接「\n<truncated N bytes>」；这样的值解不出 JSON，DecodeToolArgs 原样留着。
// 截断处可能落在转义序列中间（如 `\u00`），解不开时从尾部逐字节退，最多退一个转义序列的长度。
func truncatedArgHead(s string) (string, bool) {
	i := strings.LastIndex(s, "\n<truncated ")
	if i < 0 || !strings.HasSuffix(s, " bytes>") {
		return "", false
	}
	enc := s[:i]
	for cut := 0; cut < len(`\uXXXX`) && cut < len(enc); cut++ {
		var head string
		if json.Unmarshal([]byte(enc[:len(enc)-cut]+`"`), &head) == nil {
			return head, true
		}
	}
	return "", false
}

type subagentCall struct {
	callID    string
	altCallID string
	rawArgs   map[string]any
	childID   string
	output    string
	createdAt string
}

func (c subagentCall) matchesToolUse(toolUse string) bool {
	return toolUse != "" && (c.callID == toolUse || c.altCallID == toolUse)
}

// collectSubagentCalls 把 steps 里 invoke_subagent 的调用和结果配对，返回派发出去的子代理。
// head 为真时 steps 只是文件尾部，窗口前发起的调用不在队列里：结果带的 tool_call_id 在队列里找不到时跳过，不按先后配给窗口里别的调用。
func collectSubagentCalls(agyDir, sessionID string, steps []rawStep, head bool) []subagentCall {
	var (
		pending callQueue
		calls   []subagentCall
	)
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			pending.push(sessionID, st)
		case "GENERIC":
			if head && st.ToolCallID != "" && !slices.ContainsFunc(pending, func(c queuedCall) bool { return c.id == st.ToolCallID }) {
				continue
			}
			cur, ok := pending.pop(st)
			if !ok {
				continue
			}
			if cid := invokedChildID(agyDir, cur, st); cid != "" {
				calls = append(calls, subagentCall{
					callID:    cur.id,
					altCallID: cur.altID(),
					rawArgs:   cur.tool.Args,
					childID:   cid,
					output:    st.genericOutput(),
				})
			}
		}
	}
	return calls
}

func isRowRunning(row dbSummaryRow) bool {
	return row.Status == "CASCADE_RUN_STATUS_RUNNING" || bool(row.NotFullyIdle)
}

func childrenMapFromRows(rows map[string]dbSummaryRow) map[string][]string {
	children := make(map[string][]string)
	for cid, row := range rows {
		if row.ParentID != "" && cid != row.ParentID {
			children[row.ParentID] = append(children[row.ParentID], cid)
		}
	}
	for pid, list := range children {
		slices.SortFunc(list, func(a, b string) int {
			if c := cmp.Compare(rows[a].LastModifiedTime, rows[b].LastModifiedTime); c != 0 {
				return c
			}
			return cmp.Compare(a, b)
		})
		children[pid] = list
	}
	return children
}

// FindSubagentLabel 查找任意子代理（含 /boost 的多层子代理）的可读名称（Role / TypeName / 标题），供权限确认框展示。
// roots 为可选的根会话或活跃父任务会话，在缺少 SQLite 数据库或记录写入滞后时沿后代树反查调用参数。
func FindSubagentLabel(agyDir, id string, roots ...string) string {
	return defaultAgentTreeReader.FindLabel(agyDir, id, roots...)
}

// FindAncestorTask 判断子代理 subagentID 归属 taskIDs 中的哪一个顶层后台任务。
func FindAncestorTask(agyDir, subagentID string, taskIDs []string) string {
	return defaultAgentTreeReader.FindAncestorTask(agyDir, subagentID, taskIDs)
}

func ancestorTaskInDB(id string, taskIDs []string, rows map[string]dbSummaryRow) string {
	visited := map[string]bool{id: true}
	cur := id
	for {
		row, ok := rows[cur]
		if !ok || row.ParentID == "" || visited[row.ParentID] {
			return ""
		}
		cur = row.ParentID
		visited[cur] = true
		if slices.Contains(taskIDs, cur) {
			return cur
		}
	}
}

func labelFromCallArgs(args map[string]any) string {
	role, _ := args["Role"].(string)
	typeName, _ := args["TypeName"].(string)
	return cmp.Or(strings.TrimSpace(role), strings.TrimSpace(typeName))
}

// InspectSubagentProgress 扫描异步子代理 rootID 及其后代树，返回运行状态、当前阶段/工具进展、累计工具调用数与最终摘要。
// parentID 是派发它的父会话，用来读父会话收到的报错通知与终止记录；摘要库记着父会话时以库为准，都没有时传空。
func InspectSubagentProgress(agyDir, parentID, rootID string) SubagentProgress {
	return defaultAgentTreeReader.InspectProgress(agyDir, parentID, rootID)
}

// FindChildSubagentMeta 验证 childID 是否属于父会话 parentID 及其后代树，并返回可读描述与类型供重新唤醒跟踪使用。
func FindChildSubagentMeta(agyDir, parentID, childID string) (description, agentType string, ok bool) {
	return defaultAgentTreeReader.FindChildMeta(agyDir, parentID, childID)
}

func sessionIDFromToolUseID(toolUse string) string {
	rest, ok := strings.CutPrefix(toolUse, "agy-")
	if !ok {
		return ""
	}
	// 标准 UUID 长度 36，后接 "-<step>-<idx>"
	if len(rest) > 37 && rest[36] == '-' && IsSessionID(rest[:36]) {
		return rest[:36]
	}
	return ""
}

// invokedChildID 在 call 是 invoke_subagent 时从其结果步骤 st 解析子代理会话 ID，否则返回空。
func invokedChildID(agyDir string, call queuedCall, st rawStep) string {
	if call.tool.Name != "invoke_subagent" {
		return ""
	}
	return extractSubagentSessionID(agyDir, st.genericOutput())
}

// extractSubagentSessionID 从 invoke_subagent 结果提取子代理会话 ID：
// 优先识别显式创建回执（conversationId / Created the following subagent:），即使子代理 transcript 尚未写入文件也能识别。
func extractSubagentSessionID(agyDir, text string) string {
	if strings.Contains(text, `"conversationId"`) || strings.Contains(text, "Created the following subagent:") {
		if id := FindUUID(text); id != "" {
			return id
		}
	}
	for _, cand := range anyUUIDRe.FindAllString(text, -1) {
		if _, err := os.Stat(TranscriptPath(agyDir, cand)); err == nil {
			return cand
		}
	}
	return ""
}

// ExtractSystemMessageBody 从 agy 子代理的 SYSTEM_MESSAGE（source=="SYSTEM" 的 [Message] 投递）提取正文；
// 周期性系统提醒（SYSTEM_SDK）或非 [Message] 负载返回 false。
func ExtractSystemMessageBody(content string) (string, bool) {
	const msgMarker = "[Message]"
	idx := strings.Index(content, msgMarker)
	if idx < 0 {
		return "", false
	}
	rest := content[idx+len(msgMarker):]
	const contentKey = " content="
	cIdx := strings.Index(rest, contentKey)
	if cIdx < 0 {
		return "", false
	}
	body := rest[cIdx+len(contentKey):]
	if end := strings.LastIndex(body, "</SYSTEM_MESSAGE>"); end >= 0 {
		body = body[:end]
	}
	body = strings.TrimSpace(body)
	if trimmed, ok := strings.CutPrefix(body, "<original_task>"); ok {
		if inner, ok := strings.CutSuffix(trimmed, "</original_task>"); ok {
			body = strings.TrimSpace(inner)
		}
	}
	return body, body != ""
}

// SubagentChunkEventsWithSeed 将读取到的 transcript.jsonl 整行块转为子代理查看页的强类型事件流；当 startLine > 0 时先从 path 前序行恢复未配对的 tool_calls 与 prompt 状态，避免跨块丢失工具结果。
func SubagentChunkEventsWithSeed(path string, data []byte, startLine int64) ([]conv.SubagentEvent, int64) {
	agyDir, sid, _ := ParseTranscriptPath(path)
	var seed callQueue
	hasPrompt := false
	seedCwd := ""
	if startLine > 0 && path != "" {
		seed, hasPrompt, seedCwd = pendingStateBeforeLine(path, sid, startLine)
	}
	return subagentChunkEvents(path, agyDir, sid, seedCwd, data, startLine, seed, hasPrompt)
}

func pendingStateBeforeLine(path, sessionID string, stopLine int64) (callQueue, bool, string) {
	steps, err := readSteps(path)
	if err != nil {
		return nil, false, ""
	}
	var pending callQueue
	hasPrompt := false
	cwd := ""
	for i, st := range steps {
		if int64(i) >= stopLine {
			break
		}
		switch st.Type {
		case "USER_INPUT":
			pending = nil
			if cwd == "" {
				cwd = ExtractWorkspaceFromContent(st.Content)
			}
			if ExtractUserRequest(st.Content) != "" {
				hasPrompt = true
			}
		case "SYSTEM_MESSAGE":
			if st.Source == "SYSTEM" {
				if _, ok := ExtractSystemMessageBody(st.Content); ok {
					hasPrompt = true
				}
			}
		case "PLANNER_RESPONSE":
			pending.push(sessionID, st)
		case "GENERIC":
			pending.pop(st)
		}
	}
	return pending, hasPrompt, cwd
}

func parseChunkSteps(data []byte, startLine int64) ([]rawStep, int64) {
	var steps []rawStep
	line := startLine
	for len(data) > 0 {
		nl := bytes.IndexByte(data, '\n')
		var raw []byte
		if nl >= 0 {
			raw, data = data[:nl], data[nl+1:]
		} else {
			raw, data = data, nil
		}
		line++
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		var st rawStep
		if json.Unmarshal(raw, &st) == nil {
			steps = append(steps, st)
		}
	}
	return steps, line
}

func subagentChunkEvents(path, agyDir, sessionID, seedCwd string, data []byte, startLine int64, pendingCalls callQueue, hasPrompt bool) ([]conv.SubagentEvent, int64) {
	steps, line := parseChunkSteps(data, startLine)
	hydrateFullSteps(path, steps)
	home, cwd := resolveSessionContext(agyDir, sessionID, steps)
	cwd = cmp.Or(cwd, seedCwd)
	mcp := &mcpNameResolver{home: home, cwd: cwd}
	var events []conv.SubagentEvent
	for _, st := range steps {
		events, pendingCalls, hasPrompt = appendSubagentStep(sessionID, mcp, events, pendingCalls, st, hasPrompt)
	}
	return events, line
}

func appendSubagentUserText(events []conv.SubagentEvent, txt string, hasPrompt bool) ([]conv.SubagentEvent, bool) {
	ev := conv.SubagentEvent{
		Type:   "user",
		Prompt: !hasPrompt,
		Message: transcript.Message{
			Content: transcript.Content{
				Blocks: []transcript.Block{{Type: "text", Text: clipString(txt)}},
			},
		},
	}
	if !hasPrompt {
		hasPrompt = true
	}
	return append(events, ev), hasPrompt
}

func appendSubagentStep(sessionID string, mcp *mcpNameResolver, events []conv.SubagentEvent, pending callQueue, st rawStep, hasPrompt bool) ([]conv.SubagentEvent, callQueue, bool) {
	switch st.Type {
	case "USER_INPUT":
		pending = nil
		if txt := ExtractUserRequest(st.Content); txt != "" {
			events, hasPrompt = appendSubagentUserText(events, txt, hasPrompt)
		}
		return events, pending, hasPrompt
	case "SYSTEM_MESSAGE":
		if st.Source == "SYSTEM" {
			if body, ok := ExtractSystemMessageBody(st.Content); ok {
				events, hasPrompt = appendSubagentUserText(events, body, hasPrompt)
			}
		}
		return events, pending, hasPrompt
	case "PLANNER_RESPONSE":
		pending.push(sessionID, st)
		msg, ts := plannerMessageFor(st, sessionID, mcp)
		if len(msg.Content.Blocks) > 0 {
			events = append(events, conv.SubagentEvent{
				Type:      "assistant",
				Timestamp: ts,
				Message:   msg,
			})
		}
		return events, pending, hasPrompt
	case "GENERIC":
		if call, ok := pending.pop(st); ok {
			events = append(events, conv.SubagentEvent{
				Type:      "user",
				Timestamp: parseISOMillis(st.CreatedAt),
				Message:   genericToolResultMessage(call.id, st.Status, st.genericOutput(), mediaImageRefs(st.Media)),
			})
		}
		return events, pending, hasPrompt
	}
	return events, pending, hasPrompt
}

package agystore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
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

// SubagentProgress 是异步子代理及其后代树（例如 /boost 流水线）的实时进度快照。
type SubagentProgress struct {
	Known    bool
	Running  bool
	Progress string
	ToolUses int
	Summary  string
	// Stopped 是根子代理没在跑的原因：SubagentFailed（报错停了）、SubagentKilled（被终止）；正常收尾或还在跑时为空。
	Stopped string
	// Error 是 Stopped 为 SubagentFailed 时父会话收到的报错原因。
	Error string
}

// FindSubagent 按发起它的 invoke_subagent 调用 toolUse（或已知的会话号 hint）在父会话 sessions 及其后代子代理树下找子代理记录。
func FindSubagent(agyDir, toolUse, hint string, sessions []string) (SubagentFound, bool) {
	roots := make([]string, 0, len(sessions)+1)
	if sid := sessionIDFromToolUseID(toolUse); sid != "" {
		roots = append(roots, sid)
	}
	roots = append(roots, sessions...)
	rows := readDBRows(agyDir)
	tree := collectSubagentTree(agyDir, rows, roots...)

	if IsSessionID(hint) {
		callArgs := findCallArgsInTree(tree, toolUse, hint)
		if f, ok := subagentFromID(agyDir, hint, callArgs, rows, tree); ok {
			return f, true
		}
		// 按成员会话号直查时（toolUse == hint）找不到就报缺失，不退回父会话最近一次 invoke_subagent。
		if toolUse == hint {
			return SubagentFound{}, false
		}
	}
	for _, parent := range tree.order {
		for _, c := range tree.calls[parent] {
			if c.matchesToolUse(toolUse) {
				if f, ok := subagentFromID(agyDir, c.childID, DecodeToolArgs(c.rawArgs), rows, tree); ok {
					return f, true
				}
			}
		}
	}
	// transcript.jsonl 没记下这次调用的 id 时，退回父会话里最近一次派发的子代理。
	for _, parent := range sessions {
		if calls := tree.calls[parent]; len(calls) > 0 {
			c := calls[len(calls)-1]
			if f, ok := subagentFromID(agyDir, c.childID, DecodeToolArgs(c.rawArgs), rows, tree); ok {
				return f, true
			}
		}
	}
	return SubagentFound{}, false
}

// FindSubagentByCall 按 invoke_subagent 的参数（role/typeName/prompt）在父会话 transcript.jsonl 中反查最近一次匹配、
// 且不在 claimed 里（已认给别的调用）的子代理会话号，连同这次调用落盘的结果文字（后台子代理是「Created the following subagent: …」回执）。
// 供 ACP 实时流未返回子代理 UUID 时使用：agy 1.5.20 的 ACP 在 invoke_subagent 完成时既不带 UUID 也不带结果文字。
// ACP 报完成时 agy 不一定已把这次的结果写进记录，配不上时返回空，由调用方稍后再找，不拿别的派发顶替。
// 只读尾部窗口（toolOutputTailBytes），不整份读协调者几十 MB 的记录。
func FindSubagentByCall(agyDir, parentSession, role, typeName, prompt string, claimed map[string]bool) (childID, output string) {
	if !IsSessionID(parentSession) {
		return "", ""
	}
	steps, head, err := readStepsTail(TranscriptPath(agyDir, parentSession), toolOutputTailBytes)
	if err != nil {
		return "", ""
	}
	for _, c := range slices.Backward(collectSubagentCalls(agyDir, parentSession, steps, head)) {
		if !claimed[c.childID] && callArgsMatch(DecodeToolArgs(c.rawArgs), role, typeName, prompt) {
			return c.childID, c.output
		}
	}
	return "", ""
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

// FindToolOutput 扫描会话 transcript.jsonl 的尾部窗口（toolOutputTailBytes），按调用 ID 或工具名与入参匹配对应的 GENERIC 工具输出。
// 仅在命中的那一条结果存在截断字段时才按需读取 transcript_full.jsonl 的尾部窗口，跳过完整时间线构建与元信息读取。
func FindToolOutput(agyDir, sessionID, toolName, callID string, rawInput json.RawMessage) string {
	path, matchedID, candidates := pairToolResultsInTail(agyDir, sessionID, toolName, callID)
	if matchedID != nil {
		if out := resolveRawStepOutput(path, *matchedID); out != "" {
			return out
		}
	}
	return pickCandidateToolOutput(path, candidates, marshalJSONFieldValues(rawInput))
}

// pairToolResultsInTail 读会话 transcript.jsonl 的尾部窗口（toolOutputTailBytes）并把里面的工具结果和调用配对
// （见 collectPairedToolResults），path 是那份记录。参数不全、读不出时后两项为空。
func pairToolResultsInTail(agyDir, sessionID, toolName, callID string) (path string, matchedID *rawStep, candidates []pairedToolResult) {
	if agyDir == "" || !IsSessionID(sessionID) || (toolName == "" && callID == "") {
		return "", nil, nil
	}
	path = TranscriptPath(agyDir, sessionID)
	steps, head, err := readStepsTail(path, toolOutputTailBytes)
	if err != nil || len(steps) == 0 {
		return path, nil, nil
	}
	matchedID, candidates = collectPairedToolResults(sessionID, toolName, callID, steps, head)
	return path, matchedID, candidates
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

// collectPairedToolResults 在配好对的工具结果里（见 eachPairedToolResult）找调用号是 callID 的那一步，和工具名是 toolName 的各次结果。
func collectPairedToolResults(sessionID, toolName, callID string, steps []rawStep, head bool) (*rawStep, []pairedToolResult) {
	var (
		matchedID  *rawStep
		candidates []pairedToolResult
	)
	eachPairedToolResult(sessionID, steps, head, func(call queuedCall, plannerStep, st *rawStep) {
		if callID != "" && call.id == callID && (st.genericOutput() != "" || len(st.TruncatedFields) > 0) {
			matchedID = st
		}
		if toolName != "" && rawToolMatchesName(call.tool, toolName) {
			candidates = append(candidates, pairedToolResult{call: call, plannerStep: plannerStep, res: *st})
		}
	})
	return matchedID, candidates
}

func pickCandidateToolOutput(path string, candidates []pairedToolResult, wantInput map[string]string) string {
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
	for i := len(candidates) - 1; i >= 0; i-- {
		c := candidates[i]
		ok, out := candidateHasOutput(c.res, func(st rawStep) rawStep { return hydrate(i, st) })
		if !ok {
			continue
		}
		if len(wantInput) == 0 {
			return out
		}
		if fallbackIdx < 0 {
			fallbackIdx = i
			fallbackOut = out
		}
		args := resolvePairedToolArgs(c, func(st rawStep) rawStep { return hydrate(i, st) })
		if toolInputMatchesMarshaled(wantInput, args) {
			return out
		}
	}
	if fallbackIdx >= 0 {
		return fallbackOut
	}
	return ""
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

func resolvePairedToolArgs(c pairedToolResult, hydrate func(rawStep) rawStep) map[string]any {
	args := c.call.tool.Args
	if toolCallsTruncated(c.plannerStep) {
		full := hydrate(*c.plannerStep)
		if c.call.idx < len(full.ToolCalls) {
			args = full.ToolCalls[c.call.idx].Args
		}
	}
	return DecodeToolArgs(args)
}

func rawToolMatchesName(tc rawTool, wantName string) bool {
	if tc.Name == wantName || NormalizeMCPToolName(tc.Name) == wantName {
		return true
	}
	if tc.Name == "call_mcp_tool" {
		return NormalizeToolName(tc.Name, DecodeToolArgs(tc.Args)) == wantName
	}
	return false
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

// promptMatches：记录里的 Prompt 与调用时的 prompt 相同，或是它被 agy 截断后的样子。
// agy 把超过 2048 字节的参数截成「前 2048 字节 + \n<truncated N bytes>」，截断处切坏的字符解码后成了 U+FFFD，比前缀时去掉。
func promptMatches(recorded any, prompt string) bool {
	s, _ := recorded.(string)
	if s == prompt {
		return true
	}
	i := strings.LastIndex(s, "\n<truncated ")
	if i < 0 || !strings.HasSuffix(s, " bytes>") {
		return false
	}
	head := strings.TrimRight(s[:i], "�")
	return head != "" && strings.HasPrefix(prompt, head)
}

type subagentCall struct {
	callID    string
	altCallID string
	rawArgs   map[string]any
	childID   string
	output    string
}

func (c subagentCall) matchesToolUse(toolUse string) bool {
	return toolUse != "" && (c.callID == toolUse || c.altCallID == toolUse)
}

// scanTranscriptNode 单次读取并遍历 transcript.jsonl，同时产出进度快照与已落盘的 invoke_subagent 调用列表。
func scanTranscriptNode(agyDir, path, sessionID string) (transcriptProgressSnap, []subagentCall) {
	steps, err := readSteps(path)
	if err != nil {
		return transcriptProgressSnap{}, nil
	}
	snap := transcriptProgressSnap{exists: true}
	var (
		lastTool    rawTool
		hasLastTool bool
	)
	for _, st := range steps {
		if lt, ok := applyProgressStep(&snap, st); ok {
			lastTool, hasLastTool = lt, true
		}
	}
	if hasLastTool {
		snap.lastTool = formatBriefToolCall(lastTool)
	}
	return snap, collectSubagentCalls(agyDir, sessionID, steps, false)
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
// roots 为可选的根会话或活跃父任务会话，在缺少 SQLite 数据库或落盘滞后时沿后代树反查调用参数。
func FindSubagentLabel(agyDir, id string, roots ...string) string {
	if !IsSessionID(id) {
		return ""
	}
	rows := readDBRows(agyDir)
	if lbl := labelFromDirectParent(agyDir, id, rows); lbl != "" {
		return lbl
	}
	if lbl := labelFromRoots(agyDir, id, roots, rows); lbl != "" {
		return lbl
	}
	if row, ok := rows[id]; ok && strings.TrimSpace(row.Title) != "" {
		return strings.TrimSpace(row.Title)
	}
	return strings.TrimSpace(ReadZetaMeta(agyDir, id).Title)
}

func labelFromDirectParent(agyDir, id string, rows map[string]dbSummaryRow) string {
	parentID := ""
	if row, ok := rows[id]; ok {
		parentID = row.ParentID
	}
	if parentID == "" {
		parentID = ReadZetaMeta(agyDir, id).Parent
	}
	if parentID == "" {
		return ""
	}
	if args := findCallArgsForChild(agyDir, TranscriptPath(agyDir, parentID), id); args != nil {
		return labelFromCallArgs(args)
	}
	return ""
}

func labelFromRoots(agyDir, id string, roots []string, rows map[string]dbSummaryRow) string {
	tree := collectSubagentTree(agyDir, rows, roots...)
	return strings.TrimSpace(tree.labels[id])
}

// FindAncestorTask 判断子代理 subagentID 归属 taskIDs 中的哪一个顶层后台任务。
func FindAncestorTask(agyDir, subagentID string, taskIDs []string) string {
	if !IsSessionID(subagentID) || len(taskIDs) == 0 {
		return ""
	}
	if slices.Contains(taskIDs, subagentID) {
		return subagentID
	}
	rows := readDBRows(agyDir)
	if hit := ancestorTaskInDB(subagentID, taskIDs, rows); hit != "" {
		return hit
	}
	dbChildren := childrenMapFromRows(rows)
	for _, tid := range taskIDs {
		if !IsSessionID(tid) {
			continue
		}
		tree := collectSubagentTreeWith(agyDir, rows, dbChildren, subagentID, tid)
		if slices.Contains(tree.order, subagentID) {
			return tid
		}
	}
	return ""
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
	if !IsSessionID(rootID) {
		return SubagentProgress{}
	}
	return inspectSubagentProgressWithRows(agyDir, parentID, rootID, readDBRows(agyDir))
}

func inspectSubagentProgressWithRows(agyDir, parentID, rootID string, rows map[string]dbSummaryRow) SubagentProgress {
	rootPath := TranscriptPath(agyDir, rootID)
	_, hasRow := rows[rootID]
	rootExists := fileExists(rootPath)
	if !hasRow && !rootExists {
		return SubagentProgress{}
	}

	tree := collectSubagentTree(agyDir, rows, rootID)
	if tree.parents[rootID] == "" && IsSessionID(parentID) {
		tree.parents[rootID] = parentID
	}
	running := false

	var totalTools int
	var activeProgress string
	var rootSummary string
	var rootSnap transcriptProgressSnap
	for _, nid := range tree.order {
		snap := tree.snaps[nid]
		totalTools += snap.toolUses
		if nid == rootID {
			rootSummary = snap.lastAnswer
			rootSnap = snap
		}
		nodeRunning := tree.nodeRunning(rows, nid)
		if nodeRunning {
			running = true
		}
		if nid != rootID && nodeRunning {
			activeProgress = formatNodeProgress(tree.labels[nid], snap)
		}
	}
	if activeProgress == "" && running {
		activeProgress = formatNodeProgress("", rootSnap)
	}
	prog := SubagentProgress{
		Known:    true,
		Running:  running,
		Progress: activeProgress,
		ToolUses: totalTools,
		Summary:  truncateRunes(strings.TrimSpace(rootSummary), 200),
	}
	if !running {
		prog.Stopped, prog.Error = tree.stopOf(rows, rootID)
	}
	return prog
}

// isSubagentNodeRunning 只按子代理自己的记录与摘要库那一行判断它是否仍在运行（父会话记下的报错、终止见 subagentTree.nodeRunning）：
// agy 1.5.20 会在子代理运行期间把 SQLite 行保持为 CASCADE_RUN_STATUS_IDLE/not_fully_idle=0，
// 因此 transcript 尚未落盘终态回复或新派发子代理尚未生成 transcript 时也必须视为运行中。
func isSubagentNodeRunning(rows map[string]dbSummaryRow, nid string, snap transcriptProgressSnap) bool {
	row, hasRow := rows[nid]
	if hasRow && isRowRunning(row) {
		return true
	}
	if snap.exists {
		return !snap.finished
	}
	return !hasRow || row.StepCount == 0
}

type subagentTree struct {
	agyDir     string
	order      []string
	labels     map[string]string
	snaps      map[string]transcriptProgressSnap
	calls      map[string][]subagentCall
	dbChildren map[string][]string
	// parents 是各节点的父会话：树里的节点是派发它的那个，根是摘要库记的
	parents map[string]string
	stops   map[string][2]string
}

// stopOf 是节点 nid 停下的原因与报错原因（见 subagentStop），按节点缓存。
func (t *subagentTree) stopOf(rows map[string]dbSummaryRow, nid string) (stop, reason string) {
	if s, ok := t.stops[nid]; ok {
		return s[0], s[1]
	}
	stop, reason = subagentStop(t.agyDir, rows, t.parents[nid], nid, t.snaps[nid])
	t.stops[nid] = [2]string{stop, reason}
	return stop, reason
}

// nodeRunning 判断节点 nid 是否仍在运行：自己或上层被终止（kill 连同后代一起终止）、报错停下的不算，其余看 isSubagentNodeRunning。
func (t *subagentTree) nodeRunning(rows map[string]dbSummaryRow, nid string) bool {
	if stop, _ := t.stopOf(rows, nid); stop != "" {
		return false
	}
	seen := map[string]bool{nid: true}
	for p := t.parents[nid]; p != "" && !seen[p]; p = t.parents[p] {
		seen[p] = true
		if stop, _ := t.stopOf(rows, p); stop == SubagentKilled {
			return false
		}
	}
	return isSubagentNodeRunning(rows, nid, t.snaps[nid])
}

func collectSubagentTree(agyDir string, rows map[string]dbSummaryRow, roots ...string) *subagentTree {
	return collectSubagentTreeWith(agyDir, rows, childrenMapFromRows(rows), "", roots...)
}

func collectSubagentTreeWith(agyDir string, rows map[string]dbSummaryRow, dbChildren map[string][]string, stopAt string, roots ...string) *subagentTree {
	tree := &subagentTree{
		agyDir:     agyDir,
		labels:     map[string]string{},
		snaps:      map[string]transcriptProgressSnap{},
		calls:      map[string][]subagentCall{},
		dbChildren: dbChildren,
		parents:    map[string]string{},
		stops:      map[string][2]string{},
	}
	seen := map[string]bool{}
	add := func(ch, parent, lbl string) {
		if !IsSessionID(ch) {
			return
		}
		if parent = cmp.Or(rows[ch].ParentID, parent); parent != "" && parent != ch && tree.parents[ch] == "" {
			tree.parents[ch] = parent
		}
		if lbl != "" && tree.labels[ch] == "" {
			tree.labels[ch] = lbl
		}
		if seen[ch] {
			return
		}
		seen[ch] = true
		tree.order = append(tree.order, ch)
		if tree.labels[ch] == "" {
			if r, ok := rows[ch]; ok && strings.TrimSpace(r.Title) != "" {
				tree.labels[ch] = strings.TrimSpace(r.Title)
			}
		}
	}
	for _, r := range roots {
		add(r, "", "")
	}
	for i := 0; i < len(tree.order); i++ {
		if stopAt != "" && seen[stopAt] {
			return tree
		}
		cur := tree.order[i]
		snap, calls := scanTranscriptNode(agyDir, TranscriptPath(agyDir, cur), cur)
		tree.snaps[cur] = snap
		tree.calls[cur] = calls
		for _, c := range calls {
			add(c.childID, cur, labelFromCallArgs(DecodeToolArgs(c.rawArgs)))
		}
		for _, ch := range dbChildren[cur] {
			add(ch, cur, "")
		}
	}
	return tree
}

func (t *subagentTree) isSubtreeRunning(rootID string, rows map[string]dbSummaryRow) bool {
	seen := map[string]bool{rootID: true}
	queue := []string{rootID}
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		if t.nodeRunning(rows, cur) {
			return true
		}
		for _, c := range t.calls[cur] {
			if IsSessionID(c.childID) && !seen[c.childID] {
				seen[c.childID] = true
				queue = append(queue, c.childID)
			}
		}
		for _, ch := range t.dbChildren[cur] {
			if IsSessionID(ch) && !seen[ch] {
				seen[ch] = true
				queue = append(queue, ch)
			}
		}
	}
	return false
}

type transcriptProgressSnap struct {
	exists     bool
	toolUses   int
	lastTool   string
	lastAnswer string
	finished   bool
	// lastStepAt 是最后一步的 created_at
	lastStepAt string
}

func applyProgressStep(snap *transcriptProgressSnap, st rawStep) (rawTool, bool) {
	if st.CreatedAt != "" {
		snap.lastStepAt = st.CreatedAt
	}
	switch st.Type {
	case "USER_INPUT":
		snap.finished = false
	case "SYSTEM_MESSAGE":
		if st.Source == "SYSTEM" {
			if _, ok := ExtractSystemMessageBody(st.Content); ok {
				snap.finished = false
			}
		}
	case "PLANNER_RESPONSE":
		snap.toolUses += len(st.ToolCalls)
		if len(st.ToolCalls) > 0 {
			snap.finished = false
			return st.ToolCalls[len(st.ToolCalls)-1], true
		} else if txt := strings.TrimSpace(st.Content); txt != "" {
			snap.lastAnswer = txt
			snap.finished = true
		} else if st.Status == "DONE" {
			snap.finished = true
		}
	}
	return rawTool{}, false
}

func formatBriefToolCall(tc rawTool) string {
	args := DecodeToolArgs(tc.Args)
	name := NormalizeToolName(tc.Name, args)
	switch name {
	case "run_command":
		if s, _ := args["toolSummary"].(string); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	case "invoke_subagent":
		if lbl := labelFromCallArgs(args); lbl != "" {
			return lbl
		}
	}
	return name
}

func formatNodeProgress(label string, snap transcriptProgressSnap) string {
	label = strings.TrimSpace(label)
	detail := strings.TrimSpace(snap.lastTool)
	if detail == "" && snap.lastAnswer != "" {
		detail = firstLineText(snap.lastAnswer, 60)
	}
	switch {
	case label != "" && detail != "" && label != detail:
		return label + " · " + detail
	case label != "":
		return label
	default:
		return detail
	}
}

func firstLineText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return truncateRunes(s, maxRunes)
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

func findCallArgsInTree(tree *subagentTree, toolUse, childID string) map[string]any {
	for _, parent := range tree.order {
		for _, c := range tree.calls[parent] {
			if c.matchesToolUse(toolUse) {
				if args := DecodeToolArgs(c.rawArgs); args != nil {
					return args
				}
			}
		}
		for _, c := range tree.calls[parent] {
			if c.childID == childID {
				return DecodeToolArgs(c.rawArgs)
			}
		}
	}
	return nil
}

func findCallArgsForChild(agyDir, parentTranscript, wantChild string) map[string]any {
	_, calls := scanTranscriptNode(agyDir, parentTranscript, "")
	for _, c := range calls {
		if c.childID == wantChild {
			return DecodeToolArgs(c.rawArgs)
		}
	}
	return nil
}

func subagentFromID(agyDir, id string, callArgs map[string]any, rows map[string]dbSummaryRow, tree *subagentTree) (SubagentFound, bool) {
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
	if row, ok := rows[id]; ok && row.Title != "" && meta["description"] == nil {
		meta["description"] = row.Title
	}
	var running bool
	if _, inTree := tree.snaps[id]; inTree {
		running = tree.isSubtreeRunning(id, rows)
	} else {
		prog := inspectSubagentProgressWithRows(agyDir, "", id, rows)
		running = !prog.Known || prog.Running
	}
	if !running && len(ActiveHolders(agyDir, id)) == 0 {
		meta["finished"] = true
	}
	return SubagentFound{AgentID: id, Path: p, Meta: meta}, true
}

// invokedChildID 在 call 是 invoke_subagent 时从其结果步骤 st 解析子代理会话 ID，否则返回空。
func invokedChildID(agyDir string, call queuedCall, st rawStep) string {
	if call.tool.Name != "invoke_subagent" {
		return ""
	}
	return extractSubagentSessionID(agyDir, st.genericOutput())
}

// extractSubagentSessionID 从 invoke_subagent 结果提取子代理会话 ID：
// 优先识别显式创建回执（conversationId / Created the following subagent:），即使子代理 transcript 尚未落盘也能识别。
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

// SubagentChunkEvents 将读取到的 transcript.jsonl 整行块转为子代理查看页的事件流，第一条任务输入标上 prompt:true。
func SubagentChunkEvents(data []byte, startLine int64) ([]map[string]any, int64) {
	return subagentChunkEvents("", "", data, startLine, nil, startLine > 0)
}

// SubagentChunkEventsWithSeed 同 SubagentChunkEvents；当 startLine > 0 时先从 path 前序行恢复未配对的 tool_calls 与 prompt 状态，避免跨块丢失工具结果。
func SubagentChunkEventsWithSeed(path string, data []byte, startLine int64) ([]map[string]any, int64) {
	_, sid, _ := ParseTranscriptPath(path)
	var seed callQueue
	hasPrompt := false
	if startLine > 0 && path != "" {
		seed, hasPrompt = pendingStateBeforeLine(path, sid, startLine)
	}
	return subagentChunkEvents(path, sid, data, startLine, seed, hasPrompt)
}

func pendingStateBeforeLine(path, sessionID string, stopLine int64) (callQueue, bool) {
	steps, err := readSteps(path)
	if err != nil {
		return nil, false
	}
	var pending callQueue
	hasPrompt := false
	for i, st := range steps {
		if int64(i) >= stopLine {
			break
		}
		switch st.Type {
		case "USER_INPUT":
			pending = nil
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
	return pending, hasPrompt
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

func subagentChunkEvents(path, sessionID string, data []byte, startLine int64, pendingCalls callQueue, hasPrompt bool) ([]map[string]any, int64) {
	steps, line := parseChunkSteps(data, startLine)
	hydrateFullSteps(path, steps)
	var events []map[string]any
	for _, st := range steps {
		events, pendingCalls, hasPrompt = appendSubagentStep(sessionID, events, pendingCalls, st, hasPrompt)
	}
	return events, line
}

func appendSubagentUserText(events []map[string]any, txt string, hasPrompt bool) ([]map[string]any, bool) {
	ev := map[string]any{
		"type":    "user",
		"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": clipString(txt)}}},
	}
	if !hasPrompt {
		ev["prompt"] = true
		hasPrompt = true
	}
	return append(events, ev), hasPrompt
}

func appendSubagentStep(sessionID string, events []map[string]any, pending callQueue, st rawStep, hasPrompt bool) ([]map[string]any, callQueue, bool) {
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
		if ev := plannerEventFor(st, sessionID); ev != nil {
			msg, _ := ev["message"].(map[string]any)
			delete(msg, "usage")
			events = append(events, ev)
		}
		return events, pending, hasPrompt
	case "GENERIC":
		if call, ok := pending.pop(st); ok {
			events = append(events, genericToolResultEvent(call.id, st.Status, st.genericOutput(), mediaImageRefs(st.Media)))
		}
		return events, pending, hasPrompt
	}
	return events, pending, hasPrompt
}

// ChildTokenModels 统计父会话 parentID 底下由工具调用发起的子代理按模型汇总的 token（供 history 补 subagent_usage）。
func ChildTokenModels(agyDir, parentTranscript string) map[string]map[string][3]int64 {
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return nil
	}
	_, sid, _ := ParseTranscriptPath(parentTranscript)
	out := map[string]map[string][3]int64{}
	var pending callQueue
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			pending.push(sid, st)
		case "GENERIC":
			call, ok := pending.pop(st)
			if !ok {
				continue
			}
			childID := invokedChildID(agyDir, call, st)
			if childID == "" {
				continue
			}
			if totals := sumChildTranscript(agyDir, childID, map[string]bool{childID: true}); len(totals) > 0 {
				out[call.id] = totals
			}
		}
	}
	return out
}

func sumChildTranscript(agyDir, id string, seen map[string]bool) map[string][3]int64 {
	steps, err := readSteps(TranscriptPath(agyDir, id))
	if err != nil {
		return nil
	}
	totals := map[string][3]int64{}
	var pending callQueue
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			if realModelName(st.Model) {
				inTok, outTok, cacheRead, _ := NormalizeUsage(st.InputTokens, st.OutputTokens, st.CacheReadTokens, 0, st.ThoughtTokens)
				addModelTokens(totals, st.Model, [3]int64{inTok, outTok, cacheRead})
			}
			pending.push(id, st)
		case "GENERIC":
			if call, ok := pending.pop(st); ok {
				mergeNestedSubagentTokens(agyDir, totals, seen, invokedChildID(agyDir, call, st))
			}
		}
	}
	return totals
}

func mergeNestedSubagentTokens(agyDir string, totals map[string][3]int64, seen map[string]bool, sub string) {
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

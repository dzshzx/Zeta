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
}

// FindSubagent 按发起它的 invoke_subagent 调用 toolUse（或已知的会话号 hint）在父会话 sessions 及其后代子代理树下找子代理记录。
func FindSubagent(agyDir, toolUse, hint string, sessions []string) (SubagentFound, bool) {
	candidates := expandCandidateSessions(agyDir, toolUse, sessions)
	if IsSessionID(hint) {
		callArgs := findCallArgsByChildOrTool(agyDir, candidates, toolUse, hint)
		if f, ok := subagentFromID(agyDir, hint, callArgs); ok {
			return f, true
		}
	}
	for _, parent := range candidates {
		p := TranscriptPath(agyDir, parent)
		if id, callArgs := findChildInTranscript(agyDir, p, parent, toolUse); id != "" {
			if f, ok := subagentFromID(agyDir, id, callArgs); ok {
				return f, true
			}
		}
	}
	// transcript.jsonl 没记下这次调用的 id 时，退回父会话里最近一次派发的子代理。
	for _, parent := range sessions {
		if c, ok := lastSubagentCall(scanSubagentCalls(agyDir, TranscriptPath(agyDir, parent)), "", "", ""); ok {
			if f, ok := subagentFromID(agyDir, c.childID, DecodeToolArgs(c.rawArgs)); ok {
				return f, true
			}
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
	c, _ := lastSubagentCall(scanSubagentCalls(agyDir, TranscriptPath(agyDir, parentSession)), role, typeName, prompt)
	return c.childID
}

// lastSubagentCall 是 calls 里最近一次参数匹配 role/typeName/prompt 的调用；都没给或都不匹配时是最近一次调用。
func lastSubagentCall(calls []subagentCall, role, typeName, prompt string) (subagentCall, bool) {
	if len(calls) == 0 {
		return subagentCall{}, false
	}
	for _, c := range slices.Backward(calls) {
		if callArgsMatch(DecodeToolArgs(c.rawArgs), role, typeName, prompt) {
			return c, true
		}
	}
	return calls[len(calls)-1], true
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

type subagentCall struct {
	rawArgs map[string]any
	childID string
}

// scanSubagentCalls 单次遍历父会话 transcript.jsonl，按派发顺序配对出全部已落盘的 invoke_subagent 调用与子会话号。
func scanSubagentCalls(agyDir, parentTranscript string) []subagentCall {
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return nil
	}
	type pendingCall struct {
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
			for _, tc := range st.ToolCalls {
				pending = append(pending, pendingCall{name: tc.Name, rawArgs: tc.Args})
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
			if cid := cmp.Or(extractSubagentSessionID(agyDir, st.Output), extractSubagentSessionID(agyDir, st.Content)); cid != "" {
				out = append(out, subagentCall{rawArgs: cur.rawArgs, childID: cid})
			}
		}
	}
	return out
}

func subtreeRunningInRows(rows map[string]dbSummaryRow, rootID string) bool {
	children := childrenMapFromRows(rows)
	queue := []string{rootID}
	visited := map[string]bool{rootID: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if row, ok := rows[cur]; ok && isRowRunning(row) {
			return true
		}
		for _, ch := range children[cur] {
			if !visited[ch] {
				visited[ch] = true
				queue = append(queue, ch)
			}
		}
	}
	return false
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
	for _, root := range roots {
		if !IsSessionID(root) {
			continue
		}
		_, labels := collectSubagentTree(agyDir, root, rows)
		if lbl := strings.TrimSpace(labels[id]); lbl != "" {
			return lbl
		}
	}
	return ""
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
	for _, tid := range taskIDs {
		if !IsSessionID(tid) {
			continue
		}
		nodes, _ := collectSubagentTree(agyDir, tid, rows)
		if slices.Contains(nodes, subagentID) {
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
func InspectSubagentProgress(agyDir, rootID string) SubagentProgress {
	if !IsSessionID(rootID) {
		return SubagentProgress{}
	}
	return inspectSubagentProgressWithRows(agyDir, rootID, readDBRows(agyDir))
}

func inspectSubagentProgressWithRows(agyDir, rootID string, rows map[string]dbSummaryRow) SubagentProgress {
	rootPath := TranscriptPath(agyDir, rootID)
	_, hasRow := rows[rootID]
	rootExists := fileExists(rootPath)
	if !hasRow && !rootExists {
		return SubagentProgress{}
	}

	nodes, labels := collectSubagentTree(agyDir, rootID, rows)
	running := subtreeRunningInRows(rows, rootID)

	var totalTools int
	var activeProgress string
	var rootSummary string
	var rootSnap transcriptProgressSnap
	for _, nid := range nodes {
		snap := scanTranscriptProgress(TranscriptPath(agyDir, nid))
		totalTools += snap.toolUses
		if nid == rootID {
			rootSummary = snap.lastAnswer
			rootSnap = snap
		}
		nodeRunning := isSubagentNodeRunning(rows, nid, snap)
		if nodeRunning {
			running = true
		}
		if nid != rootID && nodeRunning {
			activeProgress = formatNodeProgress(labels[nid], snap)
		}
	}
	if activeProgress == "" && running {
		activeProgress = formatNodeProgress("", rootSnap)
	}
	return SubagentProgress{
		Known:    true,
		Running:  running,
		Progress: activeProgress,
		ToolUses: totalTools,
		Summary:  truncateRunes(strings.TrimSpace(rootSummary), 200),
	}
}

// isSubagentNodeRunning 判断单个子代理节点是否仍在运行：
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

type childRef struct {
	id    string
	label string
}

func collectSubagentTree(agyDir, rootID string, rows map[string]dbSummaryRow) ([]string, map[string]string) {
	dbChildren := childrenMapFromRows(rows)
	labels := map[string]string{}
	order := []string{rootID}
	seen := map[string]bool{rootID: true}
	add := func(ch, lbl string) {
		if !IsSessionID(ch) {
			return
		}
		if lbl != "" && labels[ch] == "" {
			labels[ch] = lbl
		}
		if seen[ch] {
			return
		}
		seen[ch] = true
		order = append(order, ch)
		if labels[ch] == "" {
			if r, ok := rows[ch]; ok && strings.TrimSpace(r.Title) != "" {
				labels[ch] = strings.TrimSpace(r.Title)
			}
		}
	}
	for i := 0; i < len(order); i++ {
		cur := order[i]
		for _, ch := range discoverChildrenFromTranscript(agyDir, TranscriptPath(agyDir, cur)) {
			add(ch.id, ch.label)
		}
		for _, ch := range dbChildren[cur] {
			add(ch, "")
		}
	}
	return order, labels
}

type transcriptProgressSnap struct {
	exists     bool
	toolUses   int
	lastTool   string
	lastAnswer string
	finished   bool
}

func scanTranscriptProgress(path string) transcriptProgressSnap {
	steps, err := readSteps(path)
	if err != nil {
		return transcriptProgressSnap{}
	}
	snap := transcriptProgressSnap{exists: true}
	for _, st := range steps {
		applyProgressStep(&snap, st)
	}
	return snap
}

func applyProgressStep(snap *transcriptProgressSnap, st rawStep) {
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
			last := st.ToolCalls[len(st.ToolCalls)-1]
			snap.lastTool = formatBriefToolCall(last)
			snap.finished = false
		} else if txt := strings.TrimSpace(st.Content); txt != "" {
			snap.lastAnswer = txt
			snap.finished = true
		} else if st.Status == "DONE" {
			snap.finished = true
		}
	}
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

func discoverChildrenFromTranscript(agyDir, path string) []childRef {
	steps, err := readSteps(path)
	if err != nil {
		return nil
	}
	type pendingCall struct {
		name string
		args map[string]any
	}
	var pending []pendingCall
	var out []childRef
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			for _, tc := range st.ToolCalls {
				pending = append(pending, pendingCall{name: tc.Name, args: DecodeToolArgs(tc.Args)})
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
			if cid := extractSubagentSessionID(agyDir, st.genericOutput()); cid != "" {
				out = append(out, childRef{id: cid, label: labelFromCallArgs(cur.args)})
			}
		}
	}
	return out
}

func expandCandidateSessions(agyDir, toolUse string, sessions []string) []string {
	seen := map[string]bool{}
	var order []string
	add := func(id string) {
		if IsSessionID(id) && !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	// 若 toolUse 是按会话命名空间生成的 agy-<uuid>-<step>-<idx>，优先查该会话。
	if sid := sessionIDFromToolUseID(toolUse); sid != "" {
		add(sid)
	}
	for _, s := range sessions {
		add(s)
	}
	rows := readDBRows(agyDir)
	dbChildren := childrenMapFromRows(rows)
	for i := 0; i < len(order); i++ {
		cur := order[i]
		for _, ch := range discoverChildrenFromTranscript(agyDir, TranscriptPath(agyDir, cur)) {
			add(ch.id)
		}
		for _, ch := range dbChildren[cur] {
			add(ch)
		}
	}
	return order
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

func findCallArgsByChildOrTool(agyDir string, candidates []string, toolUse, childID string) map[string]any {
	for _, parent := range candidates {
		p := TranscriptPath(agyDir, parent)
		if id, args := findChildInTranscript(agyDir, p, parent, toolUse); id != "" && args != nil {
			return args
		}
		if args := findCallArgsForChild(agyDir, p, childID); args != nil {
			return args
		}
	}
	return nil
}

func findCallArgsForChild(agyDir, parentTranscript, wantChild string) map[string]any {
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return nil
	}
	var pending []map[string]any
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			for _, tc := range st.ToolCalls {
				pending = append(pending, DecodeToolArgs(tc.Args))
			}
		case "GENERIC":
			if st.Source != "MODEL" || len(pending) == 0 {
				continue
			}
			args := pending[0]
			pending = pending[1:]
			if extractSubagentSessionID(agyDir, st.genericOutput()) == wantChild {
				return args
			}
		}
	}
	return nil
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
	prog := inspectSubagentProgressWithRows(agyDir, id, rows)
	if prog.Known && !prog.Running && len(ActiveHolders(agyDir, id)) == 0 {
		meta["finished"] = true
	}
	return SubagentFound{AgentID: id, Path: p, Meta: meta}, true
}

type subagentSearch struct {
	agyDir     string
	sessionID  string
	toolUse    string
	pending    []string
	pendingAlt []string
	targetArgs map[string]any
}

func findChildInTranscript(agyDir, parentTranscript, sessionID, toolUse string) (string, map[string]any) {
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return "", nil
	}
	s := &subagentSearch{agyDir: agyDir, sessionID: sessionID, toolUse: toolUse}
	for _, st := range steps {
		if child := s.step(st); child != "" {
			return child, s.targetArgs
		}
	}
	return "", s.targetArgs
}

func (s *subagentSearch) step(st rawStep) string {
	switch st.Type {
	case "USER_INPUT":
		s.pending = nil
		s.pendingAlt = nil
	case "PLANNER_RESPONSE":
		for i, tc := range st.ToolCalls {
			id := toolCallIDFor(s.sessionID, st.StepIndex, i, tc)
			alt := toolCallID(st.StepIndex, i, tc)
			if id == s.toolUse || alt == s.toolUse {
				s.targetArgs = DecodeToolArgs(tc.Args)
			}
			s.pending = append(s.pending, id)
			s.pendingAlt = append(s.pendingAlt, alt)
		}
	case "GENERIC":
		if st.Source != "MODEL" || len(s.pending) == 0 {
			return ""
		}
		cur := s.pending[0]
		alt := s.pendingAlt[0]
		s.pending = s.pending[1:]
		s.pendingAlt = s.pendingAlt[1:]
		if cur == s.toolUse || alt == s.toolUse {
			return extractSubagentSessionID(s.agyDir, st.genericOutput())
		}
	}
	return ""
}

// extractSubagentSessionID 从 invoke_subagent 结果提取子代理会话 ID：
// 优先识别显式创建回执（conversationId / Created the following subagent:），即使子代理 transcript 尚未落盘也能识别。
func extractSubagentSessionID(agyDir, text string) string {
	if strings.Contains(text, `"conversationId"`) || strings.Contains(text, "Created the following subagent:") {
		if id := FindUUID(text); id != "" {
			return id
		}
	}
	return extractChildSessionID(agyDir, text)
}

func extractChildSessionID(agyDir, text string) string {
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
	var seed []string
	hasPrompt := false
	if startLine > 0 && path != "" {
		seed, hasPrompt = pendingStateBeforeLine(path, sid, startLine)
	}
	return subagentChunkEvents(path, sid, data, startLine, seed, hasPrompt)
}

func pendingStateBeforeLine(path, sessionID string, stopLine int64) ([]string, bool) {
	steps, err := readSteps(path)
	if err != nil {
		return nil, false
	}
	var pending []string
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
			for idx, tc := range st.ToolCalls {
				pending = append(pending, toolCallIDFor(sessionID, st.StepIndex, idx, tc))
			}
		case "GENERIC":
			if st.Source == "MODEL" && len(pending) > 0 {
				popPendingCall(&pending, st.ToolCallID)
			}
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

func subagentChunkEvents(path, sessionID string, data []byte, startLine int64, pendingCalls []string, hasPrompt bool) ([]map[string]any, int64) {
	steps, line := parseChunkSteps(data, startLine)
	fullSteps := loadFullSteps(path, steps)
	var events []map[string]any
	for _, st := range steps {
		if len(st.TruncatedFields) > 0 {
			if full, ok := fullSteps[st.StepIndex]; ok {
				st = mergeFullStep(st, full)
			}
		}
		events, pendingCalls, hasPrompt = appendSubagentStep(sessionID, events, pendingCalls, st, hasPrompt)
	}
	return events, line
}

func appendSubagentStep(sessionID string, events []map[string]any, pending []string, st rawStep, hasPrompt bool) ([]map[string]any, []string, bool) {
	switch st.Type {
	case "USER_INPUT":
		pending = nil
		txt := ExtractUserRequest(st.Content)
		if txt == "" {
			return events, pending, hasPrompt
		}
		ev := map[string]any{
			"type":    "user",
			"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": clipString(txt)}}},
		}
		if !hasPrompt {
			ev["prompt"] = true
			hasPrompt = true
		}
		return append(events, ev), pending, hasPrompt
	case "SYSTEM_MESSAGE":
		if st.Source != "SYSTEM" {
			return events, pending, hasPrompt
		}
		body, ok := ExtractSystemMessageBody(st.Content)
		if !ok {
			return events, pending, hasPrompt
		}
		ev := map[string]any{
			"type":    "user",
			"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": clipString(body)}}},
		}
		if !hasPrompt {
			ev["prompt"] = true
			hasPrompt = true
		}
		return append(events, ev), pending, hasPrompt
	case "PLANNER_RESPONSE":
		ev, ids := plannerEventFor(st, sessionID)
		pending = append(pending, ids...)
		if ev != nil {
			msg, _ := ev["message"].(map[string]any)
			delete(msg, "usage")
			events = append(events, ev)
		}
		return events, pending, hasPrompt
	case "GENERIC":
		if st.Source != "MODEL" || len(pending) == 0 {
			return events, pending, hasPrompt
		}
		callID := popPendingCall(&pending, st.ToolCallID)
		return append(events, genericToolResultEvent(callID, st.Status, st.genericOutput())), pending, hasPrompt
	}
	return events, pending, hasPrompt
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
	_, sid, _ := ParseTranscriptPath(parentTranscript)
	out := map[string]map[string][3]int64{}
	var pending []namedCall
	for _, st := range steps {
		pending = stepChildTokens(agyDir, sid, out, pending, st)
	}
	return out
}

func stepChildTokens(agyDir, sessionID string, out map[string]map[string][3]int64, pending []namedCall, st rawStep) []namedCall {
	switch st.Type {
	case "USER_INPUT":
		return nil
	case "PLANNER_RESPONSE":
		return append(pending, plannerNamedCalls(sessionID, st)...)
	case "GENERIC":
		if st.Source != "MODEL" || len(pending) == 0 {
			return pending
		}
		call := pending[0]
		pending = pending[1:]
		recordInvokeSubagentTokens(agyDir, out, call, st.genericOutput())
		return pending
	}
	return pending
}

func plannerNamedCalls(sessionID string, st rawStep) []namedCall {
	calls := make([]namedCall, len(st.ToolCalls))
	for i, tc := range st.ToolCalls {
		calls[i] = namedCall{id: toolCallIDFor(sessionID, st.StepIndex, i, tc), name: tc.Name}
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
					mergeNestedSubagentTokens(agyDir, totals, seen, st.genericOutput())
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

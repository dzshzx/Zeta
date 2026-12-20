package agystore

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 子代理停下的原因（SubagentProgress.Stopped）。
const (
	SubagentFailed  = "failed"  // 父会话收到「encountered an error」通知：上游报错，首轮没起来或中途停了
	SubagentKilled  = "killed"  // 被 manage_subagents 的 kill / kill_all 终止，或摘要库记了 killed
	SubagentStopped = "stopped" // 收到全停通知中断，仍可通过 send_message 唤醒
)

// subagentErrorRe 匹配 agy 1.5.20 投递给父会话的子代理报错通知（SYSTEM_MESSAGE 里的一条 [Message]），例如
// `[Message] timestamp=2026-12-01T06:28:25Z sender=system priority=MESSAGE_PRIORITY_HIGH content=The subagent <角色> (<类型>)
// with id "<会话号>" encountered an error and has either stopped or failed to start execution: NOT_FOUND (code 404): …`。
// 子代理自己的记录里不留任何终态，摘要库那一行也照常是 IDLE、not_fully_idle=0，只有父会话这条通知说明它停了。
var subagentErrorRe = regexp.MustCompile(`timestamp=(\S+) sender=system [^\n]*?content=The subagent [^\n]*? with id "([0-9a-fA-F-]{36})" encountered an error[^\n:]*:?[ \t]*([^\n]*)`)

type subagentError struct {
	at   time.Time
	text string
}

type subagentEnds struct {
	errors  map[string]subagentError
	killed  map[string]bool
	bgEnded map[string]string
}

type bgTaskKind uint8

const (
	bgKindCommand bgTaskKind = iota
	bgKindWorkflow
	bgKindOneShotTimer
)

type endsScan struct {
	stat     fsutil.FileStat
	offset   int64
	anchors  fsutil.FileAnchors
	calls    []pendingEndCall // 最近一个 PLANNER_RESPONSE 里还没见到结果的调用队列
	children []string
	bgTasks  []string
	bgKinds  map[string]bgTaskKind
	ends     subagentEnds
}

type pendingEndCall struct {
	id      string
	kill    *killCall
	command string
	kind    bgTaskKind
}

type killCall struct {
	all bool
	ids []string
}

var endsCache struct {
	mu      sync.Mutex
	entries map[string]*endsScan
}

func (sc *endsScan) cloneForAppend() *endsScan {
	return &endsScan{
		stat:     sc.stat,
		offset:   sc.offset,
		anchors:  sc.anchors,
		calls:    slices.Clone(sc.calls),
		children: slices.Clone(sc.children),
		bgTasks:  slices.Clone(sc.bgTasks),
		bgKinds:  maps.Clone(sc.bgKinds),
		ends:     sc.ends,
	}
}

func (sc *endsScan) hasOneShotTimers() bool {
	for _, k := range sc.bgKinds {
		if k == bgKindOneShotTimer {
			return true
		}
	}
	return false
}

func evictEndsCache(path string) {
	endsCache.mu.Lock()
	delete(endsCache.entries, path)
	endsCache.mu.Unlock()
}

// parentSubagentEnds 读父会话 parentID 的记录里关于子代理停下的记录：报错通知与 manage_subagents 的终止结果。
// 协调者的记录可以有几十 MB，异步子代理的轮询每隔一两秒就要问一次，所以按文件缓存、每次只读上次之后追加的整行；
// 文件被截断、原子替换或原地重写时校验 inode 与头尾锚点并从头重读。磁盘 I/O 均在锁外执行，避免慢盘阻塞其他会话；
// 返回值各处共用、只读，已发布缓存条目不再原地修改。
func parentSubagentEnds(agyDir, parentID string) subagentEnds {
	if agyDir == "" || !IsSessionID(parentID) {
		return subagentEnds{}
	}
	path := TranscriptPath(agyDir, parentID)
	endsCache.mu.Lock()
	prev := endsCache.entries[path]
	endsCache.mu.Unlock()

	if prev != nil {
		st := fsutil.StatFile(path)
		if !st.Exists || !st.Regular {
			evictEndsCache(path)
			return subagentEnds{}
		}
		if prev.stat == st {
			return prev.ends
		}
	}

	f, realStat, err := fsutil.OpenRegularFile(path)
	if err != nil {
		evictEndsCache(path)
		return subagentEnds{}
	}
	defer f.Close()

	canAppend := prev != nil && prev.offset > 0 &&
		realStat.Ino == prev.stat.Ino &&
		realStat.Size >= prev.offset &&
		prev.anchors.Match(f, prev.offset)
	var sc *endsScan
	if canAppend {
		sc = prev.cloneForAppend()
	} else {
		sc = &endsScan{}
	}
	prevOffset := sc.offset
	nextOffset, err := readCompleteLinesFromFile(f, sc.offset, realStat.Size, sc.apply)
	if err != nil {
		evictEndsCache(path)
		return sc.ends
	}
	sc.offset = nextOffset
	anchors, ok := refreshAnchors(f, sc.anchors, prevOffset, sc.offset)
	if !ok {
		evictEndsCache(path)
		return sc.ends
	}
	sc.anchors = anchors
	sc.stat = realStat
	endsCache.mu.Lock()
	if endsCache.entries == nil {
		endsCache.entries = map[string]*endsScan{}
	}
	endsCache.entries[path] = sc
	endsCache.mu.Unlock()
	return sc.ends
}

var (
	markUserInput     = []byte(`"type":"USER_INPUT"`)
	markPlanner       = []byte(`"type":"PLANNER_RESPONSE"`)
	markGeneric       = []byte(`"type":"GENERIC"`)
	markManage        = []byte(`manage_subagents`)
	markWorkflow      = []byte(`run_workflow`)
	markErrored       = []byte(`encountered an error`)
	markAsyncReceipt  = []byte(`Created the following subagent:`)
	markBgCmdReceipt  = []byte(`Tool is running as a background task with task id:`)
	markTaskFinished  = []byte(`finished with result:`)
	markStopAllTasks  = []byte(stopAllSubagentsNotice)
	markSchedule      = []byte(`"name":"schedule"`)
	markSystemMessage = []byte(`"SYSTEM_MESSAGE"`)
	markSender        = []byte("sender=")
)

var bgTaskFinishedRe = regexp.MustCompile(`\[Message\][^\n]*?content=Task id "([^"]+)" finished with result:`)

// BgCommandExitStatus 只认回执里的退出码，命令输出中出现的同名行不算。
// manage_task 的 DONE 可能只附日志路径，须等父会话报告退出码。
func BgCommandExitStatus(out string) string {
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line == "Command output:" || line == "Output:" {
			break
		}
		rest, ok := strings.CutPrefix(line, "Command exited with code ")
		if !ok {
			continue
		}
		if code, ok := transcript.ParseBgExitCode(line); ok {
			if code < 0 {
				continue
			}
			if code != 0 {
				return "failed"
			}
			return "completed"
		}
		// 超长溢出纯数字退出码同样按非零失败处理，与原正则语义对齐。
		digits := strings.TrimSuffix(rest, ".")
		if digits != "" && !strings.ContainsFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) {
			return "failed"
		}
	}
	return ""
}

// BgCommandCancelled 只认明确的停止回执。Skipped killing 和空回执都要等退出通知。
func BgCommandCancelled(id, out string) bool {
	line := firstBgCommandBodyLine(out)
	return line == "Killed" || line == `Task "`+id+`" cancelled.`
}

func firstBgCommandBodyLine(out string) string {
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Created At:") || strings.HasPrefix(line, "Completed At:") {
			continue
		}
		return line
	}
	return ""
}

// ParseBgCommandID 从 run_command 转后台回执的首条正文行提取任务编号，
// 跳过可选的 Created At / Completed At 头行，避免把命令标准输出或文件读取内容误判为后台回执。
func ParseBgCommandID(out string) string {
	const prefix = "Tool is running as a background task with task id:"
	rest, ok := strings.CutPrefix(firstBgCommandBodyLine(out), prefix)
	if !ok {
		return ""
	}
	if fields := strings.Fields(rest); len(fields) > 0 {
		return strings.Trim(fields[0], `"',.`)
	}
	return ""
}

// BgCommandLogPath 把 Antigravity 后台命令任务号（<sessionID>/task-<n>）映射为对应日志文件绝对路径；
// 任务号格式不合法或含路径穿越段时返回 false。
func BgCommandLogPath(agyDir, taskID string) (string, bool) {
	if agyDir == "" {
		return "", false
	}
	sid, taskName, ok := strings.Cut(taskID, "/")
	if !ok || !IsSessionID(sid) || !fsutil.IsSafePathSegment(taskName) {
		return "", false
	}
	return filepath.Join(agyDir, "brain", sid, ".system_generated", "tasks", taskName+".log"), true
}

// ReadBgCommandLogTail 读取 Antigravity 后台命令日志末尾至多 maxBytes 字节，并在截断时对齐 UTF-8 字符边界。
func ReadBgCommandLogTail(agyDir, taskID string, maxBytes int) (text string, total int, truncated bool, err error) {
	path, ok := BgCommandLogPath(agyDir, taskID)
	if !ok {
		return "", 0, false, fsutil.ErrPathOutsideBase
	}
	f, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return "", 0, false, err
	}
	defer f.Close()
	total = int(st.Size)
	limit := int64(maxBytes)
	if limit > 0 && st.Size > limit {
		truncated = true
		if _, err := f.Seek(st.Size-limit, io.SeekStart); err != nil {
			return "", 0, false, err
		}
	}
	var reader io.Reader = f
	if limit > 0 {
		reader = io.LimitReader(f, limit)
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return "", 0, false, err
	}
	if truncated {
		for len(raw) > 0 && !utf8.RuneStart(raw[0]) {
			raw = raw[1:]
		}
	}
	return string(raw), total, truncated, nil
}

// ParentBgCommandEnds 经增量缓存读取父会话记录，返回给定后台命令中已结束的任务终态（completed / failed / stopped）。
func ParentBgCommandEnds(agyDir, parentID string, ids []string) map[string]string {
	if len(ids) == 0 {
		return nil
	}
	ends := parentSubagentEnds(agyDir, parentID)
	if len(ends.bgEnded) == 0 {
		return nil
	}
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if st := ends.bgEnded[id]; st != "" {
			out[id] = st
		}
	}
	return out
}

func (sc *endsScan) apply(line []byte) {
	isPlanner := bytes.Contains(line, markPlanner)
	if isPlanner || bytes.Contains(line, markUserInput) {
		// manage_subagents 的结果紧跟在发起它的 PLANNER_RESPONSE 后面，到下一轮或下一个 PLANNER_RESPONSE 还没见到就是没成功
		sc.calls = sc.calls[:0]
	}
	switch {
	case isPlanner && (bytes.Contains(line, markManage) || bytes.Contains(line, []byte("manage_task")) || bytes.Contains(line, markWorkflow) || bytes.Contains(line, markSchedule)):
		sc.applyPlanner(line)
	case bytes.Contains(line, markGeneric) && (len(sc.calls) > 0 || bytes.Contains(line, markAsyncReceipt) || bytes.Contains(line, markBgCmdReceipt)):
		sc.applyGeneric(line)
	case bytes.Contains(line, markErrored) || bytes.Contains(line, markTaskFinished) || bytes.Contains(line, markStopAllTasks) ||
		(sc.hasOneShotTimers() && bytes.Contains(line, markSystemMessage) && bytes.Contains(line, markSender)):
		var st rawStep
		if json.Unmarshal(line, &st) == nil && st.Type == "SYSTEM_MESSAGE" {
			sc.applySystemNotices(st)
		}
	}
}

func (sc *endsScan) applyPlanner(line []byte) {
	var st rawStep
	if json.Unmarshal(line, &st) != nil || st.Type != "PLANNER_RESPONSE" {
		return
	}
	for _, tc := range st.ToolCalls {
		var kp *killCall
		if kc, ok := parseKillCall(tc); ok {
			kp = &kc
		}
		kind := bgKindCommand
		switch tc.Name {
		case "run_workflow":
			kind = bgKindWorkflow
		case "schedule":
			args := DecodeToolArgs(tc.Args)
			cron, _ := args["CronExpression"].(string)
			if args["DurationSeconds"] != nil && strings.TrimSpace(cron) == "" {
				kind = bgKindOneShotTimer
			}
		}
		call := pendingEndCall{id: tc.ID, kill: kp, kind: kind}
		if tc.Name == "manage_task" {
			args := DecodeToolArgs(tc.Args)
			if args["Action"] == "kill" {
				call.command, _ = args["TaskId"].(string)
			}
		}
		sc.calls = append(sc.calls, call)
	}
}

func (sc *endsScan) applyGeneric(line []byte) {
	var st rawStep
	if json.Unmarshal(line, &st) != nil || st.Type != "GENERIC" {
		return
	}
	out := st.genericOutput()
	kind := sc.consumeGenericCall(st, out)
	if strings.Contains(out, "Created the following subagent:") {
		if id := FindUUID(out); id != "" {
			sc.children = append(sc.children, id)
		}
	}
	if id := ParseBgCommandID(out); id != "" {
		if !slices.Contains(sc.bgTasks, id) {
			sc.bgTasks = append(sc.bgTasks, id)
		}
		if kind == bgKindCommand && strings.Contains(out, "\nTask Description: Timer:") {
			kind = bgKindOneShotTimer
		}
		if kind != bgKindCommand {
			if sc.bgKinds == nil {
				sc.bgKinds = map[string]bgTaskKind{}
			}
			sc.bgKinds[id] = kind
		} else {
			delete(sc.bgKinds, id)
		}
		if sc.ends.bgEnded[id] != "" {
			ended := maps.Clone(sc.ends.bgEnded)
			delete(ended, id)
			sc.ends.bgEnded = ended
		}
	}
}

func (sc *endsScan) applySystemNotices(st rawStep) {
	if strings.Contains(st.Content, "encountered an error") {
		sc.applyErrors(st)
	}
	var ended map[string]string
	ensureEnded := func() map[string]string {
		if ended == nil {
			ended = maps.Clone(sc.ends.bgEnded)
			if ended == nil {
				ended = map[string]string{}
			}
		}
		return ended
	}
	if strings.Contains(st.Content, stopAllSubagentsNotice) && len(sc.bgTasks) > 0 {
		m := ensureEnded()
		for _, id := range sc.bgTasks {
			if m[id] == "" {
				m[id] = "stopped"
			}
		}
	}
	if locs := bgTaskFinishedRe.FindAllStringSubmatchIndex(st.Content, -1); len(locs) > 0 {
		m := ensureEnded()
		for i, loc := range locs {
			id := st.Content[loc[2]:loc[3]]
			segStart := loc[1]
			segEnd := len(st.Content)
			if i+1 < len(locs) {
				segEnd = locs[i+1][0]
			}
			seg := st.Content[segStart:segEnd]
			if next := strings.Index(seg, "\n[Message] "); next >= 0 {
				seg = seg[:next]
			}
			outcome := BgCommandExitStatus(seg)
			if outcome == "" && sc.bgKinds[id] == bgKindWorkflow {
				outcome = workflowFinishedStatus(seg)
			}
			if outcome != "" && m[id] != "stopped" {
				m[id] = outcome
			}
		}
	}
	if sc.hasOneShotTimers() && strings.Contains(st.Content, "sender=") {
		for id, kind := range sc.bgKinds {
			if kind != bgKindOneShotTimer {
				continue
			}
			cur := sc.ends.bgEnded[id]
			if ended != nil {
				cur = ended[id]
			}
			if cur != "" {
				continue
			}
			if hasSystemMessageSender(st.Content, id) {
				ensureEnded()[id] = "completed"
			}
		}
	}
	if ended != nil {
		sc.ends.bgEnded = ended
	}
}

func hasSystemMessageSender(content, id string) bool {
	needle := "sender=" + id
	for pos := 0; pos < len(content); {
		rel := strings.Index(content[pos:], needle)
		if rel < 0 {
			return false
		}
		idx := pos + rel
		after := idx + len(needle)
		validEnd := after == len(content) || content[after] == ' ' || content[after] == '\t' || content[after] == '\r' || content[after] == '\n'
		lineStart := strings.LastIndexByte(content[:idx], '\n') + 1
		if validEnd && strings.HasPrefix(strings.TrimSpace(content[lineStart:idx]), "[Message]") {
			return true
		}
		pos = after
	}
	return false
}

func workflowFinishedStatus(seg string) string {
	first := firstBgCommandBodyLine(seg)
	if strings.HasPrefix(first, "Error") ||
		strings.HasPrefix(first, "Workflow failed") ||
		strings.HasPrefix(first, "Traceback ") {
		return "failed"
	}
	return "completed"
}

func (sc *endsScan) consumeGenericCall(st rawStep, out string) bgTaskKind {
	if st.Source != "MODEL" || len(sc.calls) == 0 {
		return bgKindCommand
	}
	idx := 0
	if st.ToolCallID != "" {
		idx = -1
		for i, c := range sc.calls {
			if c.id == st.ToolCallID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return bgKindCommand
		}
	}
	call := sc.calls[idx]
	sc.calls = append(sc.calls[:idx], sc.calls[idx+1:]...)
	if call.command != "" && st.Status == "DONE" && BgCommandCancelled(call.command, out) && sc.ends.bgEnded[call.command] == "" {
		ended := maps.Clone(sc.ends.bgEnded)
		if ended == nil {
			ended = map[string]string{}
		}
		ended[call.command] = "stopped"
		sc.ends.bgEnded = ended
	}
	if call.kill != nil && st.Status != "ERROR" && KillSucceeded(out) {
		sc.applyKill(*call.kill)
	}
	return call.kind
}

func (sc *endsScan) applyKill(kc killCall) {
	ids := kc.ids
	if kc.all {
		ids = sc.children
	}
	if len(ids) == 0 {
		return
	}
	// 交出去的那份各处不加锁地读（parentSubagentEnds 的返回值），所以不原地改：复制一份改好再换上
	killed := maps.Clone(sc.ends.killed)
	if killed == nil {
		killed = map[string]bool{}
	}
	for _, id := range ids {
		killed[id] = true
	}
	sc.ends.killed = killed
}

func (sc *endsScan) applyErrors(st rawStep) {
	matches := subagentErrorRe.FindAllStringSubmatch(st.Content, -1)
	if len(matches) == 0 {
		return
	}
	// 同 applyKill：交出去的那份不原地改
	errs := maps.Clone(sc.ends.errors)
	if errs == nil {
		errs = map[string]subagentError{}
	}
	for _, m := range matches {
		at, ok := parseAgyTime(m[1])
		if !ok {
			at, _ = parseAgyTime(st.CreatedAt)
		}
		id := strings.ToLower(m[2])
		if !IsSessionID(id) {
			continue
		}
		if prev, ok := errs[id]; !ok || !at.Before(prev.at) {
			errs[id] = subagentError{at: at, text: strings.TrimSpace(m[3])}
		}
	}
	sc.ends.errors = errs
}

// killSucceededMark 是 manage_subagents 终止成功时结果里的那一句（agy 1.5.20：「Successfully killed N subagent(s) and their descendants.」）。
const killSucceededMark = "Successfully killed"

// KillSucceeded 报告 manage_subagents 终止调用的结果文字 output 是不是说终止成了。读父会话记录的这边和桥认同一句。
func KillSucceeded(output string) bool {
	return strings.Contains(output, killSucceededMark)
}

// ParseKillCall 认 manage_subagents 的终止调用：Action 为 kill 时返回 ConversationIds，为 kill_all 时 all 为真。
// args 是调用参数（记录里各值是 JSON 编码过的字符串，ACP 里是解码好的值，两种都认）。
func ParseKillCall(args map[string]any) (ids []string, all, ok bool) {
	kc, ok := parseKillCall(rawTool{Name: "manage_subagents", Args: args})
	return kc.ids, kc.all, ok
}

func parseKillCall(tc rawTool) (killCall, bool) {
	if tc.Name != "manage_subagents" {
		return killCall{}, false
	}
	args := DecodeToolArgs(tc.Args)
	switch action, _ := args["Action"].(string); action {
	case "kill_all":
		return killCall{all: true}, true
	case "kill":
		var ids []string
		switch v := args["ConversationIds"].(type) {
		case []any:
			for _, x := range v {
				if s, _ := x.(string); IsSessionID(s) {
					ids = append(ids, s)
				}
			}
		case string:
			ids = anyUUIDRe.FindAllString(v, -1)
		}
		return killCall{ids: ids}, len(ids) > 0
	}
	return killCall{}, false
}

type subagentStopState struct {
	stopped string
	reason  string
	errorAt time.Time
}

func resolveSubagentStop(rows map[string]dbSummaryRow, ends subagentEnds, nid, lastStepAt string) subagentStopState {
	row, hasRow := rows[nid]
	if hasRow && bool(row.Killed) {
		return subagentStopState{stopped: SubagentKilled}
	}
	if ends.killed[nid] {
		return subagentStopState{stopped: SubagentKilled}
	}
	e, ok := ends.errors[nid]
	if !ok || (hasRow && isRowRunning(row)) {
		return subagentStopState{}
	}
	if isAfterTime(lastStepAt, e.at) {
		return subagentStopState{}
	}
	return subagentStopState{stopped: SubagentFailed, reason: e.text, errorAt: e.at}
}

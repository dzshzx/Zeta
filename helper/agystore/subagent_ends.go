package agystore

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 子代理停下的原因（SubagentProgress.Stopped）。
const (
	SubagentFailed = "failed" // 父会话收到「encountered an error」通知：上游报错，首轮没起来或中途停了
	SubagentKilled = "killed" // 被 manage_subagents 的 kill / kill_all 终止，或摘要库记了 killed
)

// subagentErrorRe 匹配 agy 1.5.20 投递给父会话的子代理报错通知（SYSTEM_MESSAGE 里的一条 [Message]），例如
// `[Message] timestamp=2026-12-01T06:28:25Z sender=system priority=MESSAGE_PRIORITY_HIGH content=The subagent <角色> (<类型>)
// with id "<会话号>" encountered an error and has either stopped or failed to start execution: NOT_FOUND (code 404): …`。
// 子代理自己的记录里不留任何终态，摘要库那一行也照常是 IDLE、not_fully_idle=0，只有父会话这条通知说明它停了。
var subagentErrorRe = regexp.MustCompile(`timestamp=(\S+) sender=system [^\n]*?content=The subagent [^\n]*? with id "([0-9a-fA-F-]{36})" encountered an error[^\n:]*:?[ \t]*([^\n]*)`)

// subagentError 是一次报错通知：at 是通知里的时刻，text 是报错原因。
type subagentError struct {
	at   time.Time
	text string
}

// subagentEnds 是一个父会话记录里关于其子代理停下的记录。
type subagentEnds struct {
	errors map[string]subagentError // 子代理会话号 → 最近一次报错通知
	killed map[string]bool          // 被 manage_subagents 终止的子代理会话号
}

// endsScan 是 parentSubagentEnds 对一份父会话记录的增量扫描状态：offset 之前的整行已读过。
type endsScan struct {
	stat       fileStat
	offset     int64
	headAnchor []byte
	tailAnchor []byte
	calls      []pendingEndCall // 最近一个 PLANNER_RESPONSE 里还没见到结果的调用队列
	children   []string         // 至今以后台方式派发出去的子代理（kill_all 的对象）
	ends       subagentEnds
}

type pendingEndCall struct {
	id   string
	kill *killCall
}

type killCall struct {
	all bool
	ids []string
}

var endsCache struct {
	mu      sync.Mutex
	entries map[string]*endsScan
}

// parentSubagentEnds 读父会话 parentID 的记录里关于子代理停下的记录：报错通知与 manage_subagents 的终止结果。
// 协调者的记录可以有几十 MB，异步子代理的轮询每隔一两秒就要问一次，所以按文件缓存、每次只读上次之后追加的整行；
// 文件被截断、原子替换或原地重写时校验 inode 与头尾锚点并从头重读。返回值各处共用，只读；几个 goroutine 同时问
// 同一个父会话时，后面读到新内容的换上新的一份，已经交出去的那份不再变。
func parentSubagentEnds(agyDir, parentID string) subagentEnds {
	if agyDir == "" || !IsSessionID(parentID) {
		return subagentEnds{}
	}
	path := TranscriptPath(agyDir, parentID)
	endsCache.mu.Lock()
	defer endsCache.mu.Unlock()
	fi, err := os.Stat(path)
	if err != nil {
		delete(endsCache.entries, path)
		return subagentEnds{}
	}
	st := statFromInfo(fi)
	if !st.regular {
		delete(endsCache.entries, path)
		return subagentEnds{}
	}
	if endsCache.entries == nil {
		endsCache.entries = map[string]*endsScan{}
	}
	sc := endsCache.entries[path]
	if sc != nil && sc.stat == st {
		return sc.ends
	}
	f, err := os.Open(path)
	if err != nil {
		delete(endsCache.entries, path)
		return subagentEnds{}
	}
	defer f.Close()
	rfi, err := f.Stat()
	if err != nil {
		return subagentEnds{}
	}
	realStat := statFromInfo(rfi)
	if !realStat.regular {
		delete(endsCache.entries, path)
		return subagentEnds{}
	}
	canAppend := sc != nil && sc.offset > 0 &&
		realStat.ino == sc.stat.ino &&
		realStat.size >= sc.offset &&
		anchorsMatch(f, sc.offset, sc.headAnchor, sc.tailAnchor)
	if !canAppend {
		sc = &endsScan{}
		endsCache.entries[path] = sc
	}
	if realStat.size > sc.offset {
		sc.readFromFile(f)
	}
	sc.stat = realStat
	sc.headAnchor, sc.tailAnchor = readAnchors(f, sc.offset)
	return sc.ends
}

func (sc *endsScan) readFromFile(f *os.File) {
	if _, err := f.Seek(sc.offset, io.SeekStart); err != nil {
		return
	}
	br := bufio.NewReaderSize(f, 64*1024)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			// 最后一行还没写完整：下次从它开头再读
			return
		}
		sc.offset += int64(len(line))
		sc.apply(line)
	}
}

var (
	markUserInput    = []byte(`"type":"USER_INPUT"`)
	markPlanner      = []byte(`"type":"PLANNER_RESPONSE"`)
	markGeneric      = []byte(`"type":"GENERIC"`)
	markManage       = []byte(`manage_subagents`)
	markErrored      = []byte(`encountered an error`)
	markAsyncReceipt = []byte(`Created the following subagent:`)
)

// apply 处理一行记录。大多数行和子代理停下无关，先按字面筛掉，不做 JSON 解码。
func (sc *endsScan) apply(line []byte) {
	isPlanner := bytes.Contains(line, markPlanner)
	if isPlanner || bytes.Contains(line, markUserInput) {
		// manage_subagents 的结果紧跟在发起它的 PLANNER_RESPONSE 后面，到下一轮或下一个 PLANNER_RESPONSE 还没见到就是没成功
		sc.calls = sc.calls[:0]
	}
	switch {
	case isPlanner && bytes.Contains(line, markManage):
		var st rawStep
		if json.Unmarshal(line, &st) == nil && st.Type == "PLANNER_RESPONSE" {
			for _, tc := range st.ToolCalls {
				var kp *killCall
				if kc, ok := parseKillCall(tc); ok {
					kp = &kc
				}
				sc.calls = append(sc.calls, pendingEndCall{id: tc.ID, kill: kp})
			}
		}
	case bytes.Contains(line, markGeneric) && (len(sc.calls) > 0 || bytes.Contains(line, markAsyncReceipt)):
		var st rawStep
		if json.Unmarshal(line, &st) == nil && st.Type == "GENERIC" {
			out := st.genericOutput()
			sc.consumeGenericCall(st, out)
			if strings.Contains(out, "Created the following subagent:") {
				if id := FindUUID(out); id != "" {
					sc.children = append(sc.children, id)
				}
			}
		}
	case bytes.Contains(line, markErrored):
		var st rawStep
		if json.Unmarshal(line, &st) == nil && st.Type == "SYSTEM_MESSAGE" {
			sc.applyErrors(st)
		}
	}
}

func (sc *endsScan) consumeGenericCall(st rawStep, out string) {
	if st.Source != "MODEL" || len(sc.calls) == 0 {
		return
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
			return
		}
	}
	call := sc.calls[idx]
	sc.calls = append(sc.calls[:idx], sc.calls[idx+1:]...)
	if call.kill != nil && st.Status != "ERROR" && KillSucceeded(out) {
		sc.applyKill(*call.kill)
	}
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
		at, err := time.Parse(time.RFC3339, m[1])
		if err != nil {
			at, _ = time.Parse(time.RFC3339, st.CreatedAt)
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

// resolveSubagentStop 根据摘要库行 rows、父会话结束记录 ends 与目标成员最近步骤时刻 lastStepAt，
// 汇总判断子代理或协同工作板成员 nid 的停止原因；仍在跑或已恢复写入新步骤时返回空状态。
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
	if last, err := time.Parse(time.RFC3339, lastStepAt); err == nil && last.After(e.at) {
		return subagentStopState{}
	}
	return subagentStopState{stopped: SubagentFailed, reason: e.text, errorAt: e.at}
}

// subagentStop 判断子代理 nid 是否已经停下，返回停下的原因（SubagentFailed、SubagentKilled）、报错原因与报错时刻；还可能在跑时返回空。
// parentID 是派发它的父会话（不知道时为空，只看摘要库）。
// 报错通知只在子代理之后没有再写新步骤时算数：父会话可以再给它发消息让它接着跑，接着跑了的那次报错就不算。
func subagentStop(agyDir string, rows map[string]dbSummaryRow, parentID, nid string, snap transcriptProgressSnap) subagentStopState {
	var ends subagentEnds
	if parentID != "" {
		ends = parentSubagentEnds(agyDir, parentID)
	}
	return resolveSubagentStop(rows, ends, nid, snap.lastStepAt)
}

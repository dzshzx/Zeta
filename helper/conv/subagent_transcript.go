package conv

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 子代理查看页的内容：一个子代理在做什么，归约成和聊天里一样的条目。
//
// 两个来源：CLI 写在 <会话目录>/subagents/agent-<id>.jsonl 的记录（核心按偏移增量读出，Deps.Store.Subagent），
// 这是全的；输出流里 parent_tool_use_id 是它的事件，比读文件及时，但不全（前台子代理的文字不进输出流），
// 只在文件还没读到时补上，文件里有了就丢掉。

const (
	// subagentKeep：最多留这么多条记录事件，更早的丢掉、计进 skipped
	subagentKeep = 800
	// subagentSettleMs：记录这么久（毫秒）没写就算收齐了。子代理的结局（meta 的 finished、输出流的 task_notification）
	// 可能比最后几行先写下，结束后要等记录停下来再停止读
	subagentSettleMs = 2000
)

// SubagentRequest 是增量读一段子代理记录的请求（Deps.Store.Subagent）。
type SubagentRequest struct {
	Offset           int64    // 从记录的这个字节起读
	Line             int64    // 对应第几行（图片的位置要用行号）
	ToolUse          string   // 发起它的 Agent 调用（或 swarm 成员会话号、delegation:<taskID> 节点 ID）
	AgentID          string   // 已知的子代理 id，未知时为空
	DelegatedHarness string   // 跨工具委派子会话的工具名（DelegatedSession 非空时按该工具顶层会话记录定位）
	DelegatedSession string   // 跨工具委派子会话的顶层会话号
	Sessions         []string // 要查找的会话号
	Cwd              string   // 对话的工作目录（用于解析回答内相对路径图片）
}

// SubagentMeta 是记录旁 meta.json 里查看页要的几项（推送里的 meta）。
type SubagentMeta struct {
	AgentID     string `json:"agent_id"`
	AgentType   string `json:"agent_type,omitempty"`
	Description string `json:"description,omitempty"`
	// Model、Effort 是模型和思考强度：记录里最近一次回答实际用的；还没有回答时是派它时指定的（没指定时空着）
	Model      string `json:"model,omitempty"`
	Effort     string `json:"effort,omitempty"`
	Finished   bool   `json:"finished"`         // 做完了：CLI 在子代理结束时写 finished
	Stopped    bool   `json:"stopped"`          // 被停下了：stoppedByUser 或 killed
	Failed     bool   `json:"failed,omitempty"` // 报错停下了：上游错误导致未能完成
	Background *bool  `json:"background"`
}

// ApplyTreeNode 用执行树节点补齐缺失的元信息并同步终态/运行态标志；activeHolder 为真时已完成节点不置 Finished。
func (m *SubagentMeta) ApplyTreeNode(n sessionproto.AgentTreeNode, activeHolder bool) {
	if m.AgentType == "" {
		m.AgentType = n.TypeName
	}
	if m.Description == "" {
		m.Description = cmp.Or(n.Role, n.Label)
	}
	if m.Model == "" {
		m.Model = n.Model
		if m.Effort == "" {
			m.Effort = n.Effort
		}
	} else if m.Effort == "" && m.Model == n.Model {
		m.Effort = n.Effort
	}
	switch n.Status {
	case sessionproto.AgentNodeFailed:
		m.Failed = true
		m.Finished = false
		m.Stopped = false
	case sessionproto.AgentNodeStopped, sessionproto.AgentNodeKilled:
		m.Stopped = true
		m.Finished = false
		m.Failed = false
	case sessionproto.AgentNodeCompleted:
		m.Finished = !activeHolder
		m.Failed = false
		m.Stopped = false
	case sessionproto.AgentNodeRunning, sessionproto.AgentNodeWaiting:
		m.Finished = false
		m.Failed = false
		m.Stopped = false
	}
}

// SubagentEvent 是子代理的一条 assistant、user 事件：记录里读出来的，或输出流里的。
type SubagentEvent struct {
	watchStart    int64                     // 只给实时事件记录订阅时间，日志合并后仍按原来的时间配对。
	live          bool                      // 标记该事件是否来自实时流或运行中增量追读（用于保持思考块 Live 语义）。
	Type          string                    `json:"type"`
	Prompt        bool                      `json:"prompt"`    // 交给它的指令（记录的第一行）
	Effort        string                    `json:"effort"`    // assistant：这次回答实际用的思考强度（模型在 message 里）
	Timestamp     int64                     `json:"timestamp"` // 时刻（Unix 毫秒，0 表示未知）
	Message       transcript.Message        `json:"message"`
	ToolUseResult *transcript.ToolUseResult `json:"tool_use_result"`
}

// SubagentResult 是 Deps.Store.Subagent 一次增量读的结果。
type SubagentResult struct {
	Missing       bool
	File          string
	Meta          SubagentMeta
	Offset        int64
	Line          int64
	More          bool
	Skipped       int
	Reset         bool
	IdleMs        int64
	Events        []SubagentEvent
	FileVersions  map[string]string
	SessionExists map[string]bool
}

type subagentFileResult struct {
	at       int64
	hasImage bool
}

type subagentTranscript struct {
	agentID    string        // 规范子代理 ID（已知时），用于剥离 agybridge 实时流 <agentID>:<callID> 前缀去重
	file       string        // 记录文件（主机上的路径），历史图片要靠它去取；还没找到时为空
	meta       *SubagentMeta // 还没读到时为 nil
	prompt     string
	offset     int64
	line       int64 // 和它是第几行（图片的位置要用行号）
	more       bool  // 上次只读了一段，后面还有，接着读不用等
	missing    bool  // 找过了，没有这个子代理的记录（还没写出来，或者会话已经删了）
	loaded     bool  // 读到过记录（不管有没有找到）
	fileLoaded bool  // 实际读入过非空记录文件（用于区分首次历史回放与后续实时增量）
	catchUp    bool  // 首次加载历史记录时仍有后续分页待读
	idleMs     int64 // 上次读的时候，记录已经多久没写了
	skipped    int
	model      string // 记录里最近一次回答实际用的模型和思考强度，meta 里的是派它时指定的
	effort     string

	fileEvents   []SubagentEvent
	liveEvents   []SubagentEvent
	liveMessages map[string]bool // 已在实时流中见过的 assistant 消息 ID，被文件轮询吸收后仍保持 live=true

	// fileVersions / sessionExists 是读子代理记录时在 I/O 边界采集的图片版本与 conversation:// 会话存在性表；
	// *Known 为真表示最近一次读盘已采集过。
	fileVersions       map[string]string
	fileVersionsKnown  bool
	sessionExists      map[string]bool
	sessionExistsKnown bool

	// 文件里已经有的 assistant 消息、工具调用、工具结果：输出流里同样的据此丢掉
	fileMessages       map[string]bool
	fileToolUses       map[string]string
	fileResults        map[string]subagentFileResult
	fileSyntheticTools map[string][]string // 同名同参数也可能执行多次，按出现顺序一一匹配
	liveToolIDs        map[string]string   // 实时 ID → 记录里合成的 ID
}

func (t *subagentTranscript) settled() bool { return t.missing || t.idleMs >= subagentSettleMs }

func (t *subagentTranscript) applyRead(res SubagentResult) {
	if res.Missing {
		// 之前读到过的留着（比如会话刚被删），只是这次没找到；保留 catchUp 以便分页追读不被瞬时 Missing 打断。
		t.loaded = true
		t.missing = true
		t.more = false
		return
	}
	t.missing = false
	t.applyHead(res)
	isLiveRead := t.fileLoaded && !t.catchUp
	t.loaded = true
	if res.File != "" {
		t.fileLoaded = true
	}
	if !isLiveRead {
		t.catchUp = res.More
	}
	if res.FileVersions != nil {
		t.fileVersionsKnown = true
		if t.fileVersions == nil {
			t.fileVersions = maps.Clone(res.FileVersions)
		} else {
			maps.Copy(t.fileVersions, res.FileVersions)
		}
	}
	if res.SessionExists != nil {
		t.sessionExistsKnown = true
		if t.sessionExists == nil {
			t.sessionExists = maps.Clone(res.SessionExists)
		} else {
			maps.Copy(t.sessionExists, res.SessionExists)
		}
	}
	t.appendFileEvents(res.Events, isLiveRead)
	t.liveEvents = t.uncoveredAll(t.liveEvents)
	// 只让已收到的实时调用与这次读到的完整记录配对。之后的同名同参数调用属于下一次执行。
	if len(res.Events) > 0 {
		for sig, ids := range t.fileSyntheticTools {
			pending := slices.DeleteFunc(ids, func(id string) bool {
				_, done := t.fileResults[stripAgentToolPrefix(t.agentID, id)]
				return done
			})
			if len(pending) == 0 {
				delete(t.fileSyntheticTools, sig)
			} else {
				t.fileSyntheticTools[sig] = pending
			}
		}
	}
}

func (t *subagentTranscript) applyHead(res SubagentResult) {
	if res.Reset || (t.file != "" && res.File != t.file) {
		if t.file != "" && res.File != t.file {
			t.liveMessages = nil
		}
		t.reset()
	}
	t.file = res.File
	meta := res.Meta
	t.meta = &meta
	if meta.AgentID != "" {
		t.agentID = meta.AgentID
	}
	t.offset, t.line = res.Offset, res.Line
	t.idleMs = res.IdleMs
	t.more = res.More
	t.skipped += res.Skipped
}

func (t *subagentTranscript) reset() {
	t.loaded = false
	t.fileLoaded = false
	t.catchUp = false
	t.fileEvents = nil
	t.fileMessages, t.fileToolUses, t.fileResults = nil, nil, nil
	t.fileSyntheticTools, t.liveToolIDs = nil, nil
	t.fileVersions = nil
	t.fileVersionsKnown = false
	t.sessionExists = nil
	t.sessionExistsKnown = false
	t.prompt = ""
	t.skipped = 0
	t.model, t.effort = "", ""
}

func (t *subagentTranscript) appendFileEvents(events []SubagentEvent, isLiveRead bool) {
	for _, e := range events {
		if e.Prompt {
			t.prompt = promptText(e.Message)
			continue
		}
		if e.Message.Model != "" {
			t.model, t.effort = e.Message.Model, e.Effort
		}
		e.live = isLiveRead || (e.Type == "assistant" && e.Message.ID != "" && t.liveMessages[e.Message.ID])
		t.fileEvents = append(t.fileEvents, e)
		t.index(e)
	}
	if drop := len(t.fileEvents) - subagentKeep; drop > 0 {
		t.fileEvents = append(t.fileEvents[:0:0], t.fileEvents[drop:]...)
		t.skipped += drop
	}
}

func promptText(m transcript.Message) string {
	var texts []string
	for _, b := range m.Content.Blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	text := strings.Join(texts, "\n")
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

func stripAgentToolPrefix(agentID, id string) string {
	if agentID != "" && strings.HasPrefix(id, agentID+":") {
		if rest := id[len(agentID)+1:]; rest != "" {
			return rest
		}
	}
	return id
}

func syntheticToolSig(name string, input json.RawMessage) string {
	return name + "\x00" + strings.TrimSpace(string(input))
}

func (t *subagentTranscript) index(e SubagentEvent) {
	if t.fileMessages == nil {
		t.fileMessages = map[string]bool{}
		t.fileToolUses = map[string]string{}
		t.fileResults = map[string]subagentFileResult{}
	}
	switch e.Type {
	case "assistant":
		t.indexAssistant(e.Message)
	case "user":
		t.indexUser(e.Message, e.Timestamp)
	}
}

func (t *subagentTranscript) indexAssistant(msg transcript.Message) {
	if msg.ID != "" {
		t.fileMessages[msg.ID] = true
	}
	for _, b := range msg.Content.Blocks {
		if b.Type != "tool_use" || b.ID == "" {
			continue
		}
		norm := stripAgentToolPrefix(t.agentID, b.ID)
		if t.fileToolUses[norm] != "" {
			continue
		}
		t.fileToolUses[norm] = b.ID
		if strings.HasPrefix(b.ID, "agy-") {
			if t.fileSyntheticTools == nil {
				t.fileSyntheticTools = map[string][]string{}
			}
			sig := syntheticToolSig(b.Name, b.Input)
			t.fileSyntheticTools[sig] = append(t.fileSyntheticTools[sig], b.ID)
		}
	}
}

func (t *subagentTranscript) indexUser(msg transcript.Message, at int64) {
	for _, b := range msg.Content.Blocks {
		if b.Type != "tool_result" || b.ToolUseID == "" {
			continue
		}
		t.fileResults[stripAgentToolPrefix(t.agentID, b.ToolUseID)] = subagentFileResult{at: at, hasImage: resultHasImage(b)}
	}
}

func resultHasImage(b transcript.Block) bool {
	return slices.ContainsFunc(b.Content.Blocks, func(inner transcript.Block) bool { return inner.Type == "image" })
}

func (t *subagentTranscript) fileToolID(id string) string {
	return cmp.Or(t.fileToolUses[stripAgentToolPrefix(t.agentID, id)], t.liveToolIDs[id])
}

func (t *subagentTranscript) matchTool(b transcript.Block, watchStart int64) bool {
	if t.fileToolID(b.ID) != "" {
		return true
	}
	if len(t.fileSyntheticTools) == 0 || b.ID == "" {
		return false
	}
	sig := syntheticToolSig(b.Name, b.Input)
	ids := t.fileSyntheticTools[sig]
	// 首批记录返回前可能已收到下一次同参数调用。开始看之前已完成的不能认作这次调用。
	for len(ids) > 0 {
		res := t.fileResults[stripAgentToolPrefix(t.agentID, ids[0])]
		if res.at <= 0 || res.at >= watchStart {
			break
		}
		ids = ids[1:]
	}
	if len(ids) == 0 {
		return false
	}
	if t.liveToolIDs == nil {
		t.liveToolIDs = map[string]string{}
	}
	t.liveToolIDs[b.ID] = ids[0]
	t.fileSyntheticTools[sig] = ids[1:]
	return true
}

func (t *subagentTranscript) observeLive(e SubagentEvent) bool {
	kept, ok := t.uncovered(e)
	if ok {
		kept.live = true
		if kept.Type == "assistant" && kept.Message.ID != "" {
			if t.liveMessages == nil {
				t.liveMessages = map[string]bool{}
			}
			t.liveMessages[kept.Message.ID] = true
		}
		t.liveEvents = append(t.liveEvents, kept)
	}
	return ok
}

// updateLiveToolUse 原地更新 liveEvents 中已存在的同 callID tool_use 块（如 PreToolUse 改写后的工具名或入参），
// 避免追加被 Reducer 丢弃并使 toolUses() 重复计次的合成 assistant 事件。
func (t *subagentTranscript) updateLiveToolUse(callID, name string, input json.RawMessage) (found, changed bool) {
	if callID == "" {
		return false, false
	}
	wantNorm := stripAgentToolPrefix(t.agentID, callID)
	for i := len(t.liveEvents) - 1; i >= 0; i-- {
		if t.liveEvents[i].Type != "assistant" {
			continue
		}
		blocks := t.liveEvents[i].Message.Content.Blocks
		for j := range blocks {
			b := &blocks[j]
			if b.Type != "tool_use" {
				continue
			}
			if b.ID != callID && stripAgentToolPrefix(t.agentID, b.ID) != wantNorm {
				continue
			}
			found = true
			if name != "" && b.Name != name {
				b.Name = name
				changed = true
			}
			if len(input) > 0 && !bytes.Equal(b.Input, input) {
				b.Input = slices.Clone(input)
				changed = true
			}
			return found, changed
		}
	}
	return false, false
}

func (t *subagentTranscript) uncoveredAll(events []SubagentEvent) []SubagentEvent {
	var kept []SubagentEvent
	for _, e := range events {
		if u, ok := t.uncovered(e); ok {
			kept = append(kept, u)
		}
	}
	return kept
}

// uncovered 是输出流事件里文件还没有的部分：assistant 留文件里没有的工具调用，和文件里没有的消息的文字、思考；
// user 只留工具结果（文字是交给它的指令，文件里有）。什么都不剩时 ok 为 false。
func (t *subagentTranscript) uncovered(e SubagentEvent) (SubagentEvent, bool) {
	seen := e.Message.ID != "" && t.fileMessages[e.Message.ID]
	var kept []transcript.Block
	for _, b := range e.Message.Content.Blocks {
		var keep bool
		switch {
		case e.Type == "assistant" && b.Type == "tool_use":
			keep = !t.matchTool(b, e.watchStart)
		case e.Type == "assistant" && (b.Type == "text" || b.Type == "thinking"):
			keep = !seen
		case e.Type == "user" && b.Type == "tool_result":
			// 文件只写到调用时，把实时结果接到文件那一步。记录只存文字时保留实时图片。
			b.ToolUseID = cmp.Or(t.fileToolID(b.ToolUseID), b.ToolUseID)
			res, done := t.fileResults[stripAgentToolPrefix(t.agentID, b.ToolUseID)]
			keep = !done || (!res.hasImage && resultHasImage(b))
		}
		if keep {
			kept = append(kept, b)
		}
	}
	if len(kept) == 0 {
		return SubagentEvent{}, false
	}
	e.Message.Content = transcript.Content{Blocks: kept}
	return e, true
}

func (t *subagentTranscript) items(running bool) []*transcript.Item {
	r := transcript.New("sa-")
	for _, e := range t.fileEvents {
		e.apply(r, t.file)
	}
	for _, e := range t.liveEvents {
		e.apply(r, "")
	}
	r.FinishTurn(running)
	return r.Items
}

func (e SubagentEvent) apply(r *transcript.Reducer, sessionFile string) {
	switch e.Type {
	case "assistant":
		r.ApplyAssistantAt(e.Message, !e.live, e.Timestamp)
	case "user":
		r.ApplyUser(e.Message, sessionFile != "", transcript.UserOptions{SessionFile: sessionFile, Result: e.ToolUseResult, At: e.Timestamp})
	}
}

func (t *subagentTranscript) toolUses() int {
	n := len(t.fileToolUses)
	for _, e := range t.liveEvents {
		for _, b := range e.Message.Content.Blocks {
			if b.Type == "tool_use" {
				n++
			}
		}
	}
	return n
}

// findToolStep 倒序查找已读入事件中对应 toolUseID 的工具调用名与原始参数（兼容 <agentID>: 前缀）。
func (t *subagentTranscript) findToolStep(toolUseID string) (name string, input json.RawMessage, ok bool) {
	wantNorm := stripAgentToolPrefix(t.agentID, toolUseID)
	for _, list := range [2][]SubagentEvent{t.liveEvents, t.fileEvents} {
		for i := len(list) - 1; i >= 0; i-- {
			if list[i].Type != "assistant" {
				continue
			}
			for _, b := range list[i].Message.Content.Blocks {
				if (b.Type == "tool_use" || b.Type == "server_tool_use") &&
					(b.ID == toolUseID || stripAgentToolPrefix(t.agentID, b.ID) == wantNorm) {
					return b.Name, b.Input, true
				}
			}
		}
	}
	return "", nil, false
}

func (t *subagentTranscript) findToolInput(toolUseID string) json.RawMessage {
	_, input, ok := t.findToolStep(toolUseID)
	if !ok || len(input) == 0 {
		return nil
	}
	return input
}

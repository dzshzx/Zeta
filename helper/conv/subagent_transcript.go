package conv

import (
	"cmp"
	"encoding/json"
	"maps"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 子代理查看页的内容：一个子代理在做什么，归约成和聊天里一样的条目。
//
// 两个来源：Claude Code 写在 <会话目录>/subagents/agent-<id>.jsonl 的记录（核心按偏移增量读出，Deps.Store.Subagent），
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
	Offset   int64    // 从记录的这个字节起读
	Line     int64    // 对应第几行（图片的位置要用行号）
	ToolUse  string   // 发起它的 Agent 调用（或 swarm 成员会话号）
	AgentID  string   // 已知的子代理 id，未知时为空
	Sessions []string // 要查找的会话号
	Cwd      string   // 对话的工作目录（用于解析回答内相对路径图片）
}

// SubagentMeta 是记录旁 meta.json 里查看页要的几项（推送里的 meta）。
type SubagentMeta struct {
	AgentID     string `json:"agent_id"`
	AgentType   string `json:"agent_type,omitempty"`
	Description string `json:"description,omitempty"`
	// Model、Effort 是模型和思考强度：记录里最近一次回答实际用的；还没有回答时是派它时指定的（没指定时空着）
	Model      string `json:"model,omitempty"`
	Effort     string `json:"effort,omitempty"`
	Finished   bool   `json:"finished"`         // 做完了：Claude Code 在子代理结束时写 finished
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

// subagentTranscript 是一个子代理归约前的内容和读记录的进度。
type subagentTranscript struct {
	// subagentTranscript 是单个子代理归约前的内容和读记录进度。
	agentID string        // 规范子代理 ID（已知时），用于剥离 agybridge 实时流 <agentID>:<callID> 前缀去重
	file    string        // 记录文件（主机上的路径），历史图片要靠它去取；还没找到时为空
	meta    *SubagentMeta // 还没读到时为 nil
	prompt  string        // 交给它的指令
	offset  int64         // 下次从记录的这个字节接着读
	line    int64         // 和它是第几行（图片的位置要用行号）
	more    bool          // 上次只读了一段，后面还有，接着读不用等
	missing bool          // 找过了，没有这个子代理的记录（还没写出来，或者会话已经删了）
	loaded  bool          // 读到过记录（不管有没有找到）
	idleMs  int64         // 上次读的时候，记录已经多久没写了
	skipped int           // 没留下的更早的记录事件数
	model   string        // 记录里最近一次回答实际用的模型和思考强度，meta 里的是派它时指定的
	effort  string

	fileEvents []SubagentEvent
	liveEvents []SubagentEvent

	// fileVersions / sessionExists 是读子代理记录时在 I/O 边界采集的图片版本与 conversation:// 会话存在性表；
	// *Known 为真表示最近一次读盘已采集过。
	fileVersions       map[string]string
	fileVersionsKnown  bool
	sessionExists      map[string]bool
	sessionExistsKnown bool

	// 文件里已经有的 assistant 消息、工具调用、工具结果：输出流里同样的据此丢掉
	fileMessages         map[string]bool
	fileToolUses         map[string]bool
	fileToolCount        int
	fileResults          map[string]bool
	fileSyntheticTools   map[string]bool
	fileSyntheticDone    map[string]bool
	liveSyntheticCovered map[string]string
}

// settled：记录收齐了，没找到，或者已经有一会儿没写了。
func (t *subagentTranscript) settled() bool { return t.missing || t.idleMs >= subagentSettleMs }

// applyRead 收下 Deps.Store.Subagent 一次读出的结果。
func (t *subagentTranscript) applyRead(res SubagentResult) {
	t.loaded = true
	if res.Missing {
		// 之前读到过的留着（比如会话刚被删），只是这次没找到
		t.missing = true
		return
	}
	t.missing = false
	t.applyHead(res)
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
	t.appendFileEvents(res.Events)
	// 文件追上了的输出流事件不再要
	t.liveEvents = t.uncoveredAll(t.liveEvents)
}

// applyHead：换了记录文件就从头来，记下元数据和读到的位置。
func (t *subagentTranscript) applyHead(res SubagentResult) {
	if res.Reset || (t.file != "" && res.File != t.file) {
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
	t.fileEvents = nil
	t.fileMessages, t.fileToolUses, t.fileResults = nil, nil, nil
	t.fileToolCount = 0
	t.fileSyntheticTools, t.fileSyntheticDone = nil, nil
	t.liveSyntheticCovered = nil
	t.fileVersions = nil
	t.fileVersionsKnown = false
	t.sessionExists = nil
	t.sessionExistsKnown = false
	t.prompt = ""
	t.skipped = 0
	t.model, t.effort = "", ""
}

// appendFileEvents：开头的指令单独记，其余的收下，只留最后 subagentKeep 条。
func (t *subagentTranscript) appendFileEvents(events []SubagentEvent) {
	for _, e := range events {
		if e.Prompt {
			t.prompt = promptText(e.Message)
			continue
		}
		if e.Message.Model != "" {
			t.model, t.effort = e.Message.Model, e.Effort
		}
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

// index 记下文件里这条事件有的消息、工具调用、工具结果。
func (t *subagentTranscript) index(e SubagentEvent) {
	if t.fileMessages == nil {
		t.fileMessages = map[string]bool{}
		t.fileToolUses = map[string]bool{}
		t.fileResults = map[string]bool{}
	}
	switch e.Type {
	case "assistant":
		t.indexAssistant(e.Message)
	case "user":
		t.indexUser(e.Message)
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
		if !t.fileToolUses[b.ID] && !t.fileToolUses[norm] {
			t.fileToolCount++
		}
		t.fileToolUses[b.ID] = true
		if norm != b.ID {
			t.fileToolUses[norm] = true
		}
		if strings.HasPrefix(b.ID, "agy-") {
			if t.fileSyntheticTools == nil {
				t.fileSyntheticTools = map[string]bool{}
			}
			t.fileSyntheticTools[syntheticToolSig(b.Name, b.Input)] = true
		}
	}
}

func (t *subagentTranscript) indexUser(msg transcript.Message) {
	for _, b := range msg.Content.Blocks {
		if b.Type != "tool_result" || b.ToolUseID == "" {
			continue
		}
		t.fileResults[b.ToolUseID] = true
		if norm := stripAgentToolPrefix(t.agentID, b.ToolUseID); norm != b.ToolUseID {
			t.fileResults[norm] = true
		}
		if strings.HasPrefix(b.ToolUseID, "agy-") {
			t.markSyntheticResultDone(b.ToolUseID)
		}
	}
}

func (t *subagentTranscript) markSyntheticResultDone(toolUseID string) {
	for i := len(t.fileEvents) - 1; i >= 0; i-- {
		if t.fileEvents[i].Type != "assistant" {
			continue
		}
		for _, b := range t.fileEvents[i].Message.Content.Blocks {
			if b.Type == "tool_use" && b.ID == toolUseID {
				if t.fileSyntheticDone == nil {
					t.fileSyntheticDone = map[string]bool{}
				}
				t.fileSyntheticDone[syntheticToolSig(b.Name, b.Input)] = true
				return
			}
		}
	}
}

// observeLive 收下输出流里子代理的一条事件，返回有没有留下（文件里都有了就不留）。
func (t *subagentTranscript) observeLive(e SubagentEvent) bool {
	t.collectSyntheticCovered(&t.liveSyntheticCovered, e)
	kept, ok := t.uncovered(e, t.liveSyntheticCovered)
	if ok {
		t.liveEvents = append(t.liveEvents, kept)
	}
	return ok
}

func (t *subagentTranscript) collectSyntheticCovered(dst *map[string]string, e SubagentEvent) {
	if e.Type != "assistant" || len(t.fileSyntheticTools) == 0 {
		return
	}
	for _, b := range e.Message.Content.Blocks {
		if b.Type != "tool_use" || b.ID == "" {
			continue
		}
		sig := syntheticToolSig(b.Name, b.Input)
		if !t.fileSyntheticTools[sig] {
			continue
		}
		if *dst == nil {
			*dst = map[string]string{}
		}
		(*dst)[b.ID] = sig
	}
}

func (t *subagentTranscript) uncoveredAll(events []SubagentEvent) []SubagentEvent {
	// 收集已被文件合成 ID 覆盖的实时调用签名，便于同步消除对应 tool_result
	var syntheticCovered map[string]string
	if len(t.fileSyntheticTools) > 0 || len(t.liveSyntheticCovered) > 0 {
		syntheticCovered = maps.Clone(t.liveSyntheticCovered)
		for _, e := range events {
			t.collectSyntheticCovered(&syntheticCovered, e)
		}
	}
	var kept []SubagentEvent
	for _, e := range events {
		if u, ok := t.uncovered(e, syntheticCovered); ok {
			kept = append(kept, u)
		}
	}
	return kept
}

// uncovered 是输出流事件里文件还没有的部分：assistant 留文件里没有的工具调用，和文件里没有的消息的文字、思考；
// user 只留工具结果（文字是交给它的指令，文件里有）。什么都不剩时 ok 为 false。
func (t *subagentTranscript) uncovered(e SubagentEvent, syntheticCovered map[string]string) (SubagentEvent, bool) {
	seen := e.Message.ID != "" && t.fileMessages[e.Message.ID]
	var kept []transcript.Block
	for _, b := range e.Message.Content.Blocks {
		var keep bool
		switch {
		case e.Type == "assistant" && b.Type == "tool_use":
			norm := stripAgentToolPrefix(t.agentID, b.ID)
			covered := t.fileToolUses[b.ID] || t.fileToolUses[norm]
			if !covered && len(t.fileSyntheticTools) > 0 {
				covered = t.fileSyntheticTools[syntheticToolSig(b.Name, b.Input)]
			}
			keep = !covered
		case e.Type == "assistant" && (b.Type == "text" || b.Type == "thinking"):
			keep = !seen
		case e.Type == "user" && b.Type == "tool_result":
			norm := stripAgentToolPrefix(t.agentID, b.ToolUseID)
			covered := t.fileResults[b.ToolUseID] || t.fileResults[norm]
			if !covered && syntheticCovered != nil {
				if sig, ok := syntheticCovered[b.ToolUseID]; ok && t.fileSyntheticDone[sig] {
					covered = true
				}
			}
			keep = !covered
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

// items 归约出条目。running 时最后还没有结果的工具调用显示为进行中，否则标记为已中断。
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

// apply 把一条事件交给归约器；sessionFile 是它所在的记录（输出流里的为空）。
// 记录里 user 的文字是之后续派给它的消息（第一条指令已经拿出去了）。
func (e SubagentEvent) apply(r *transcript.Reducer, sessionFile string) {
	switch e.Type {
	case "assistant":
		r.ApplyAssistantAt(e.Message, false, e.Timestamp)
	case "user":
		r.ApplyUser(e.Message, sessionFile != "", transcript.UserOptions{SessionFile: sessionFile, Result: e.ToolUseResult, At: e.Timestamp})
	}
}

// toolUses 是读到的工具调用一共几次（含没留下的更早的那些）。
func (t *subagentTranscript) toolUses() int {
	n := t.fileToolCount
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

// findToolInput 倒序查找已读入事件中对应 toolUseID 的原始工具参数。
func (t *subagentTranscript) findToolInput(toolUseID string) json.RawMessage {
	_, input, ok := t.findToolStep(toolUseID)
	if !ok || len(input) == 0 {
		return nil
	}
	return input
}

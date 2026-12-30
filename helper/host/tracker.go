package host

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

const (
	maxTrackedTaskCalls = 64
	maxTrackedMCPCalls  = 256
)

// TaskToolMeta 记录发起后台任务的工具调用名称与原始入参，供接回托管进程时还原任务命令。
type TaskToolMeta struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input,omitempty"`
}

// TaskEvent 是 Snapshot 中随托管进程快照传递的单条后台任务总线帧及其附加元信息。
type TaskEvent struct {
	Raw  json.RawMessage `json:"raw"`
	Tool *TaskToolMeta   `json:"tool,omitempty"`
	At   int64           `json:"at,omitempty"`
}

// Snapshot 是 host-run 实时维护的会话状态快照。
type Snapshot struct {
	BusProtocol int               `json:"bus_protocol,omitempty"`
	Key         string            `json:"key"`
	Meta        Meta              `json:"meta"`
	Lines       int               `json:"lines"`
	Busy        bool              `json:"busy"`
	Pending     []json.RawMessage `json:"pending"`
	Mode        string            `json:"mode,omitempty"`
	Tasks       int               `json:"tasks"`
	TaskEvents  []TaskEvent       `json:"task_events"`
	Attachers   int               `json:"attachers"`
}

// Active 报告当前会话是否在忙（回答中、等待确认或存在后台任务）。
func (s Snapshot) Active() bool {
	return s.Busy || len(s.Pending) > 0 || s.Tasks > 0
}

type waitingItem struct {
	requestID string
	subtype   string
	toolUseID string
	mcpServer string
	agentID   string
	raw       json.RawMessage
}

type boundedMap[K comparable, V any] struct {
	limit int
	order []K
	byKey map[K]V
}

func newBoundedMap[K comparable, V any](limit int) boundedMap[K, V] {
	return boundedMap[K, V]{limit: limit}
}

func (m *boundedMap[K, V]) set(key K, val V) {
	if m.byKey == nil {
		m.byKey = map[K]V{}
	}
	if _, ok := m.byKey[key]; !ok {
		m.order = append(m.order, key)
	}
	m.byKey[key] = val
	for m.limit > 0 && len(m.order) > m.limit {
		delete(m.byKey, m.order[0])
		m.order = m.order[1:]
	}
}

func (m *boundedMap[K, V]) get(key K) (V, bool) {
	v, ok := m.byKey[key]
	return v, ok
}

func (m *boundedMap[K, V]) delete(key K) (V, bool) {
	v, ok := m.byKey[key]
	if !ok {
		var zero V
		return zero, false
	}
	delete(m.byKey, key)
	if idx := slices.Index(m.order, key); idx >= 0 {
		m.order = slices.Delete(m.order, idx, idx+1)
	}
	return v, true
}

func (m *boundedMap[K, V]) deleteWhere(drop func(K) bool) {
	if len(m.byKey) == 0 {
		return
	}
	kept := m.order[:0]
	for _, k := range m.order {
		if drop(k) {
			delete(m.byKey, k)
			continue
		}
		kept = append(kept, k)
	}
	clear(m.order[len(kept):])
	m.order = kept
}

func (m *boundedMap[K, V]) clear() {
	clear(m.byKey)
	clear(m.order)
	m.order = m.order[:0]
}

type mcpCallKey struct {
	agentID string
	id      string
}

type mcpCallTable struct {
	boundedMap[mcpCallKey, string]
}

func (m *mcpCallTable) hasServer(prefix, agentID string) bool {
	for k, tool := range m.byKey {
		if k.agentID == agentID && strings.HasPrefix(tool, prefix) {
			return true
		}
	}
	return false
}

func (m *mcpCallTable) hasAnyServer(prefix string) bool {
	for _, tool := range m.byKey {
		if strings.HasPrefix(tool, prefix) {
			return true
		}
	}
	return false
}

// Tracker 逐行消费 bridgeproto v2 输出帧，直接基于帧头实时维护会话的忙闲、权限模式、待确认请求与后台任务状态。
type Tracker struct {
	lines   int
	session string
	busy    bool
	mode    string
	tasks   int

	waiting  []waitingItem
	mcpCalls mcpCallTable
	listing  json.RawMessage
	taskIDs  []string
	started  map[string]TaskEvent
	progress map[string]json.RawMessage
	calls    boundedMap[string, TaskToolMeta]
	stamp    int64
}

// NewTracker 创建一个初始会话号为 initialSession 的状态追踪器。
func NewTracker(initialSession string) *Tracker {
	return &Tracker{
		session:  initialSession,
		mcpCalls: mcpCallTable{boundedMap: newBoundedMap[mcpCallKey, string](maxTrackedMCPCalls)},
		started:  map[string]TaskEvent{},
		progress: map[string]json.RawMessage{},
		calls:    newBoundedMap[string, TaskToolMeta](maxTrackedTaskCalls),
	}
}

// Observe 处理一条完整的输出行（不含末尾换行），返回会话 ID 是否发生变化。
// 非 bridgeproto v2 行会被忽略（不改变状态，仅推进物理行计数）。
func (t *Tracker) Observe(line []byte) bool {
	t.lines++
	frame, ok := ParseLifecycleFrame(line)
	if !ok {
		return false
	}
	return t.applyFrame(frame, bytes.TrimSpace(line))
}

func (t *Tracker) applyFrame(f LifecycleFrame, raw []byte) bool {
	sessionChanged := false
	if f.SessionID != "" && f.SessionID != t.session {
		t.session = f.SessionID
		sessionChanged = true
	}
	if f.PermissionMode != "" {
		t.mode = f.PermissionMode
	}
	if f.StartsTurn(f.ContextNote) {
		t.busy = true
	}
	if f.EndsTurn(f.ContextNote) {
		t.busy = false
		t.dropWaiting(func(w waitingItem) bool { return w.agentID == "" })
		t.mcpCalls.deleteWhere(func(k mcpCallKey) bool { return k.agentID == "" })
	}
	if dropID := f.DropsPromptID(); dropID != "" {
		t.dropWaiting(func(w waitingItem) bool { return w.requestID == dropID })
	}
	switch f.Kind {
	case LifecycleConversationReset:
		t.mcpCalls.clear()
	case LifecycleTasksChanged:
		t.tasks = f.TaskCount
		t.listing = cloneRaw(raw)
		t.taskIDs = f.TaskIDs
		if f.TaskCount == 0 || len(f.TaskIDs) > 0 {
			t.mcpCalls.deleteWhere(func(k mcpCallKey) bool {
				return k.agentID != "" && !slices.Contains(f.TaskIDs, k.agentID)
			})
		}
	case LifecycleTaskStarted:
		t.observeTaskStarted(f.TaskID, f.ToolUseID, raw)
	case LifecycleTaskProgress:
		if f.TaskID != "" {
			t.progress[f.TaskID] = cloneRaw(raw)
		}
	case LifecycleAssistant:
		t.observeAssistant(f)
	case LifecycleToolUpdate:
		t.observeToolUpdate(f)
	case LifecycleUser:
		if f.TimestampMillis != 0 {
			t.stamp = f.TimestampMillis
		}
		if len(f.ToolResultIDs) > 0 {
			t.observeUserResults(f.ParentToolUseID, f.ToolResultIDs)
		}
	case LifecycleControlRequest:
		if f.IsPromptRequest() {
			for i, w := range t.waiting {
				if w.requestID == f.RequestID {
					t.waiting[i].raw = cloneRaw(raw)
					return sessionChanged
				}
			}
			t.waiting = append(t.waiting, waitingItem{
				requestID: f.RequestID,
				subtype:   f.RequestSub,
				toolUseID: f.ToolUseID,
				mcpServer: f.MCPServerName,
				agentID:   f.AgentID,
				raw:       cloneRaw(raw),
			})
		}
	}
	return sessionChanged
}

func (t *Tracker) observeTaskStarted(id, toolUseID string, raw []byte) {
	if id == "" {
		return
	}
	if _, seen := t.started[id]; seen {
		return
	}
	ev := TaskEvent{Raw: cloneRaw(raw), At: t.stamp}
	if call, ok := t.calls.get(toolUseID); ok {
		tool := TaskToolMeta{Name: call.Name, Input: cloneRawOrNil(call.Input)}
		ev.Tool = &tool
	}
	t.started[id] = ev
}

func (t *Tracker) observeAssistant(f LifecycleFrame) {
	if f.TimestampMillis != 0 {
		t.stamp = f.TimestampMillis
	}
	isMain := f.ParentToolUseID == ""
	for _, u := range f.ToolUses {
		if isMain && isTrackedTaskTool(u.Name) {
			t.calls.set(u.ID, TaskToolMeta{Name: u.Name, Input: cloneRawOrNil(u.Input)})
		}
		if strings.HasPrefix(u.Name, "mcp__") {
			t.mcpCalls.set(mcpCallKey{agentID: f.ParentToolUseID, id: u.ID}, u.Name)
		}
	}
}

func (t *Tracker) observeToolUpdate(f LifecycleFrame) {
	isMain := f.ParentToolUseID == ""
	for _, u := range f.ToolUses {
		if u.ID == "" {
			continue
		}
		if isMain {
			if isTrackedTaskTool(u.Name) {
				input := cloneRawOrNil(u.Input)
				if len(input) == 0 {
					if prev, ok := t.calls.get(u.ID); ok {
						input = cloneRawOrNil(prev.Input)
					}
				}
				t.calls.set(u.ID, TaskToolMeta{Name: u.Name, Input: input})
			} else if u.Name != "" {
				t.calls.delete(u.ID)
			}
		}
		if u.Name == "" {
			continue
		}
		key := mcpCallKey{agentID: f.ParentToolUseID, id: u.ID}
		if strings.HasPrefix(u.Name, "mcp__") {
			t.mcpCalls.set(key, u.Name)
		} else {
			t.mcpCalls.delete(key)
		}
	}
}

func isTrackedTaskTool(name string) bool {
	tool, ok := harnessdef.ToolNamed(name)
	return ok && tool.TracksTask()
}

func matchPromptToolID(agentID, toolUseID, resultID string) bool {
	if toolUseID == "" || resultID == "" {
		return false
	}
	if toolUseID == resultID {
		return true
	}
	if agentID == "" {
		return false
	}
	prefix := agentID + ":"
	return strings.TrimPrefix(toolUseID, prefix) == strings.TrimPrefix(resultID, prefix)
}

func (t *Tracker) observeUserResults(agentID string, ids []string) {
	type finishedMCPCall struct {
		agentID string
		tool    string
	}
	var finishedMCP []finishedMCPCall
	for _, id := range ids {
		if tool, ok := t.mcpCalls.delete(mcpCallKey{agentID: agentID, id: id}); ok && len(t.waiting) > 0 {
			finishedMCP = append(finishedMCP, finishedMCPCall{agentID: agentID, tool: tool})
		}
	}
	if len(t.waiting) == 0 {
		return
	}
	t.dropWaiting(func(w waitingItem) bool {
		if w.subtype != "elicitation" {
			return w.agentID == agentID && slices.ContainsFunc(ids, func(id string) bool {
				return matchPromptToolID(agentID, w.toolUseID, id)
			})
		}
		if len(finishedMCP) == 0 {
			return false
		}
		prefix := "mcp__" + mcpServerPrefix(w.mcpServer) + "__"
		for _, fin := range finishedMCP {
			if !strings.HasPrefix(fin.tool, prefix) {
				continue
			}
			if w.agentID != "" {
				if fin.agentID == w.agentID && !t.mcpCalls.hasServer(prefix, w.agentID) {
					return true
				}
				continue
			}
			if fin.agentID == "" && !t.mcpCalls.hasServer(prefix, "") {
				return true
			}
			if fin.agentID != "" && !t.mcpCalls.hasAnyServer(prefix) {
				return true
			}
		}
		return false
	})
}

func (t *Tracker) dropWaiting(drop func(waitingItem) bool) {
	kept := t.waiting[:0]
	for _, w := range t.waiting {
		if !drop(w) {
			kept = append(kept, w)
		}
	}
	t.waiting = kept
}

// Active 报告当前是否在忙（回答中、等待确认或有后台任务）。
func (t *Tracker) Active() bool {
	return t.busy || len(t.waiting) > 0 || t.tasks > 0
}

// Session 返回当前最新的会话 ID。
func (t *Tracker) Session() string { return t.session }

// Lines 返回当前已观察到的总行数。
func (t *Tracker) Lines() int { return t.lines }

// Snapshot 导出当前的完整状态快照。
func (t *Tracker) Snapshot(key string, meta Meta, attachers int) Snapshot {
	pending := make([]json.RawMessage, 0, len(t.waiting))
	for _, w := range t.waiting {
		pending = append(pending, cloneRaw(w.raw))
	}
	meta.Session = t.session
	if meta.BusProtocol == 0 {
		meta.BusProtocol = bridgeproto.ProtocolVersion
	}
	return Snapshot{
		BusProtocol: bridgeproto.ProtocolVersion,
		Key:         key,
		Meta:        meta,
		Lines:       t.lines,
		Busy:        t.busy,
		Pending:     pending,
		Mode:        t.mode,
		Tasks:       t.tasks,
		TaskEvents:  t.taskEvents(),
		Attachers:   attachers,
	}
}

func (t *Tracker) taskEvents() []TaskEvent {
	events := []TaskEvent{}
	if len(t.listing) == 0 {
		return events
	}
	for _, id := range t.taskIDs {
		if s, ok := t.started[id]; ok {
			ev := TaskEvent{Raw: cloneRaw(s.Raw), At: s.At}
			if s.Tool != nil {
				tool := TaskToolMeta{Name: s.Tool.Name, Input: cloneRawOrNil(s.Tool.Input)}
				ev.Tool = &tool
			}
			events = append(events, ev)
		}
	}
	events = append(events, TaskEvent{Raw: cloneRaw(t.listing)})
	for _, id := range t.taskIDs {
		if p, ok := t.progress[id]; ok {
			events = append(events, TaskEvent{Raw: cloneRaw(p)})
		}
	}
	return events
}

func cloneRaw(b []byte) json.RawMessage {
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp
}

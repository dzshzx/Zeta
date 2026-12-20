package host

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

const maxTrackedTaskCalls = 64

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
	TaskEvents  []json.RawMessage `json:"task_events"`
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

type taskCallRecord struct {
	order []string
	byKey map[string]map[string]any
}

func (c *taskCallRecord) set(key string, call map[string]any) {
	if c.byKey == nil {
		c.byKey = map[string]map[string]any{}
	}
	if _, ok := c.byKey[key]; !ok {
		c.order = append(c.order, key)
	}
	c.byKey[key] = call
	if len(c.order) > maxTrackedTaskCalls {
		delete(c.byKey, c.order[0])
		c.order = c.order[1:]
	}
}

func (c *taskCallRecord) get(key string) (map[string]any, bool) {
	v, ok := c.byKey[key]
	return v, ok
}

// Tracker 逐行消费 bridgeproto v2 输出帧，直接基于帧头实时维护会话的忙闲、权限模式、待确认请求与后台任务状态。
type Tracker struct {
	lines   int
	session string
	busy    bool
	mode    string
	tasks   int

	waiting  []waitingItem
	mcpCalls map[string]string
	listing  json.RawMessage
	taskIDs  []string
	started  map[string]json.RawMessage
	progress map[string]json.RawMessage
	calls    taskCallRecord
	stamp    int64
}

// NewTracker 创建一个初始会话号为 initialSession 的状态追踪器。
func NewTracker(initialSession string) *Tracker {
	return &Tracker{
		session:  initialSession,
		mcpCalls: map[string]string{},
		started:  map[string]json.RawMessage{},
		progress: map[string]json.RawMessage{},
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
	}
	if dropID := f.DropsPromptID(); dropID != "" {
		t.dropWaiting(func(w waitingItem) bool { return w.requestID == dropID })
	}
	switch f.Kind {
	case LifecycleTasksChanged:
		t.tasks = f.TaskCount
		t.listing = cloneRaw(raw)
		t.taskIDs = f.TaskIDs
	case LifecycleTaskStarted:
		t.observeTaskStarted(f.TaskID, f.ToolUseID, raw)
	case LifecycleTaskProgress:
		if f.TaskID != "" {
			t.progress[f.TaskID] = cloneRaw(raw)
		}
	case LifecycleAssistant:
		t.observeAssistant(f)
	case LifecycleUser:
		if f.TimestampMillis != 0 {
			t.stamp = f.TimestampMillis
		}
		if len(t.waiting) > 0 && len(f.ToolResultIDs) > 0 {
			t.observeUserResults(f.ToolResultIDs)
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
	var o map[string]any
	if err := json.Unmarshal(raw, &o); err != nil {
		return
	}
	if call, ok := t.calls.get(toolUseID); ok {
		o["zeta_tool"] = call
	}
	if t.stamp != 0 {
		o["zeta_at"] = t.stamp
	}
	if b, err := json.Marshal(o); err == nil {
		t.started[id] = b
	}
}

func (t *Tracker) observeAssistant(f LifecycleFrame) {
	if f.TimestampMillis != 0 {
		t.stamp = f.TimestampMillis
	}
	isMain := f.ParentToolUseID == ""
	for _, u := range f.ToolUses {
		if isMain && isTrackedTaskTool(u.Name) {
			var input any
			if len(u.Input) > 0 {
				_ = json.Unmarshal(u.Input, &input)
			}
			t.calls.set(u.ID, map[string]any{"name": u.Name, "input": input})
		}
		if strings.HasPrefix(u.Name, "mcp__") {
			t.mcpCalls[u.ID] = u.Name
		}
	}
}

func isTrackedTaskTool(name string) bool {
	tool, ok := harnessdef.ToolNamed(name)
	return ok && tool.TracksTask()
}

func (t *Tracker) observeUserResults(ids []string) {
	for _, id := range ids {
		tool := t.mcpCalls[id]
		t.dropWaiting(func(w waitingItem) bool {
			if w.subtype == "elicitation" {
				return tool != "" && strings.HasPrefix(tool, "mcp__"+mcpServerPrefix(w.mcpServer)+"__")
			}
			return w.toolUseID == id
		})
	}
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

func (t *Tracker) taskEvents() []json.RawMessage {
	events := []json.RawMessage{}
	if len(t.listing) == 0 {
		return events
	}
	for _, id := range t.taskIDs {
		if s, ok := t.started[id]; ok {
			events = append(events, cloneRaw(s))
		}
	}
	events = append(events, cloneRaw(t.listing))
	for _, id := range t.taskIDs {
		if p, ok := t.progress[id]; ok {
			events = append(events, cloneRaw(p))
		}
	}
	return events
}

func cloneRaw(b []byte) json.RawMessage {
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp
}

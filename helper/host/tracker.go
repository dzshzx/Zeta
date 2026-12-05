package host

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

const maxTrackedTaskCalls = 64

var trackedTaskTools = map[string]bool{
	"Bash": true, "Monitor": true, "Agent": true, "Task": true,
	"run_command": true, "invoke_subagent": true, "run_workflow": true,
}

// Snapshot 是 host-run 实时维护的会话状态快照。
type Snapshot struct {
	Key        string            `json:"key"`
	Meta       Meta              `json:"meta"`
	Lines      int               `json:"lines"`
	Busy       bool              `json:"busy"`
	Pending    []json.RawMessage `json:"pending"`
	Mode       string            `json:"mode,omitempty"`
	Tasks      int               `json:"tasks"`
	TaskEvents []json.RawMessage `json:"task_events"`
	Attachers  int               `json:"attachers"`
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

// Tracker 逐行消费 CLI 输出的 stream-json，实时维护会话的忙闲、权限模式、待确认请求与后台任务状态。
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
func (t *Tracker) Observe(line []byte) bool {
	t.lines++
	if isStreamEventPrefix(line) {
		return false
	}
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var o map[string]any
	if err := json.Unmarshal(trimmed, &o); err != nil {
		return false
	}
	return t.applyObject(o, trimmed)
}

func (t *Tracker) applyObject(o map[string]any, raw []byte) bool {
	sessionChanged := false
	if s := strVal(o["session_id"]); s != "" && s != t.session {
		t.session = s
		sessionChanged = true
	}
	switch strVal(o["type"]) {
	case "result":
		t.busy = false
		t.dropWaiting(func(w waitingItem) bool { return w.agentID == "" })
	case "system":
		t.observeSystem(o, raw)
	case "command_lifecycle":
		if strVal(o["state"]) == "started" {
			t.busy = true
		}
	case "assistant", "user":
		t.observeMessage(o)
	case "control_request":
		t.observeControlRequest(o, raw)
	case "control_cancel_request":
		reqID := strVal(o["request_id"])
		t.dropWaiting(func(w waitingItem) bool { return w.requestID == reqID })
	}
	return sessionChanged
}

func (t *Tracker) observeSystem(o map[string]any, raw []byte) {
	if m := strVal(o["permissionMode"]); m != "" {
		t.mode = m
	}
	switch strVal(o["subtype"]) {
	case "init":
		t.busy = true
	case "background_tasks_changed":
		t.observeTasksChanged(o, raw)
	case "task_started":
		t.observeTaskStarted(o)
	case "task_progress":
		if id := strVal(o["task_id"]); id != "" {
			t.progress[id] = cloneRaw(raw)
		}
	}
}

func (t *Tracker) observeTasksChanged(o map[string]any, raw []byte) {
	list, _ := o["tasks"].([]any)
	t.tasks = len(list)
	t.listing = cloneRaw(raw)
	ids := make([]string, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			if id := strVal(m["task_id"]); id != "" {
				ids = append(ids, id)
			}
		}
	}
	t.taskIDs = ids
}

func (t *Tracker) observeTaskStarted(o map[string]any) {
	id := strVal(o["task_id"])
	if id == "" {
		return
	}
	if _, seen := t.started[id]; seen {
		return
	}
	if call, ok := t.calls.get(strVal(o["tool_use_id"])); ok {
		o["zeta_tool"] = call
	}
	if t.stamp != 0 {
		o["zeta_at"] = t.stamp
	}
	if b, err := json.Marshal(o); err == nil {
		t.started[id] = b
	}
}

func (t *Tracker) observeMessage(o map[string]any) {
	if ms, ok := parseEpochMillis(o["timestamp"]); ok && ms != 0 {
		t.stamp = ms
	}
	msg, _ := o["message"].(map[string]any)
	content, _ := msg["content"].([]any)
	if len(content) == 0 {
		return
	}
	switch strVal(o["type"]) {
	case "assistant":
		t.observeAssistantBlocks(o, content)
	case "user":
		if len(t.waiting) > 0 {
			t.observeUserResults(content)
		}
	}
}

func (t *Tracker) observeAssistantBlocks(o map[string]any, content []any) {
	isMain := strVal(o["parent_tool_use_id"]) == ""
	for _, b := range content {
		m, ok := b.(map[string]any)
		if !ok || strVal(m["type"]) != "tool_use" {
			continue
		}
		name := strVal(m["name"])
		id := strVal(m["id"])
		if isMain && trackedTaskTools[name] {
			t.calls.set(id, map[string]any{"name": name, "input": m["input"]})
		}
		if strings.HasPrefix(name, "mcp__") {
			t.mcpCalls[id] = name
		}
	}
}

func (t *Tracker) observeUserResults(content []any) {
	for _, b := range content {
		m, ok := b.(map[string]any)
		if !ok || strVal(m["type"]) != "tool_result" {
			continue
		}
		id := strVal(m["tool_use_id"])
		tool := t.mcpCalls[id]
		t.dropWaiting(func(w waitingItem) bool {
			if w.subtype == "elicitation" {
				return tool != "" && strings.HasPrefix(tool, "mcp__"+mcpServerPrefix(w.mcpServer)+"__")
			}
			return w.toolUseID == id
		})
	}
}

func (t *Tracker) observeControlRequest(o map[string]any, raw []byte) {
	req, _ := o["request"].(map[string]any)
	sub := strVal(req["subtype"])
	if sub != "can_use_tool" && sub != "elicitation" {
		return
	}
	t.waiting = append(t.waiting, waitingItem{
		requestID: strVal(o["request_id"]),
		subtype:   sub,
		toolUseID: strVal(req["tool_use_id"]),
		mcpServer: strVal(req["mcp_server_name"]),
		agentID:   strVal(req["agent_id"]),
		raw:       cloneRaw(raw),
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
	return Snapshot{
		Key:        key,
		Meta:       meta,
		Lines:      t.lines,
		Busy:       t.busy,
		Pending:    pending,
		Mode:       t.mode,
		Tasks:      t.tasks,
		TaskEvents: t.taskEvents(),
		Attachers:  attachers,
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

func isStreamEventPrefix(line []byte) bool {
	i := 0
	for k := 0; k < 40 && i < len(line); k++ {
		if line[i] < utf8.RuneSelf {
			i++
			continue
		}
		_, size := utf8.DecodeRune(line[i:])
		i += size
	}
	return bytes.Contains(line[:i], []byte(`"stream_event"`))
}

func mcpServerPrefix(server string) string {
	return strings.Map(func(c rune) rune {
		if c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return c
		}
		return '_'
	}, server)
}

func parseEpochMillis(v any) (int64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	s = strings.ReplaceAll(s, "Z", "+00:00")
	for _, layout := range []string{"2006-01-02T15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999Z07:00"} {
		if tm, err := time.Parse(layout, s); err == nil {
			return tm.UnixMilli(), true
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"} {
		if tm, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return tm.UnixMilli(), true
		}
	}
	return 0, false
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}

func cloneRaw(b []byte) json.RawMessage {
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp
}

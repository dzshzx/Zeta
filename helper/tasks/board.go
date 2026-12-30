package tasks

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// DefaultKeepFinished 是 New 建的看板留下的已结束任务数。
const DefaultKeepFinished = 20

const maxRemembered = 64

func isTaskTool(name string) bool {
	t, ok := harnessdef.ToolNamed(name)
	return ok && t.TracksTask()
}

// Board 把事件归约成后台任务清单。
//
// 列出的是进过 background_tasks_changed 清单的任务：前台跑着的（比如没放后台的子代理）只记下它的 task_started，
// 等它转到后台进了清单再列出来。结束了的留最近 keepFinished 个，好让用户看结局和输出。
type Board struct {
	keepFinished   int
	order          []string
	entries        map[string]*Task
	started        *recent[startedTask]
	calls          *recent[call]
	workflowAgents *recent[string]
}

// StartMeta 携带接回托管进程时 task_started 关联的原始工具调用与记录时间。
type StartMeta struct {
	ToolName  string
	ToolInput json.RawMessage
	At        int64
}

type startedTask struct {
	taskType     string
	toolUseID    string
	description  string
	subagentType string
	at           int64
}

type call struct {
	name  string
	input *toolInput
}

type toolInput struct {
	Command     *string `json:"command"`
	CommandLine *string `json:"CommandLine"`
	Cmd         *string `json:"cmd"`
	Prompt      *string `json:"prompt"`
	PromptUpper *string `json:"Prompt"`
	Message     *string `json:"message"`
	Role        *string `json:"Role"`
	ScriptPath  *string `json:"ScriptPath"`
	WS          *struct {
		URL *string `json:"url"`
	} `json:"ws"`
}

// New 建一个看板，已结束的留 DefaultKeepFinished 个。
func New() *Board { return NewKeeping(DefaultKeepFinished) }

// NewKeeping 建一个看板，已结束的留 keepFinished 个。
func NewKeeping(keepFinished int) *Board {
	return &Board{keepFinished: keepFinished, entries: map[string]*Task{},
		started: newRecent[startedTask](maxRemembered), calls: newRecent[call](maxRemembered),
		workflowAgents: newRecent[string](maxWorkflowAgents)}
}

// Tasks 是现在的清单：在跑的排前面，各自按开始时间新的在前（一样时按列出的先后）。返回的是副本。
func (b *Board) Tasks() []Task {
	list := make([]Task, 0, len(b.order))
	for _, id := range b.order {
		list = append(list, *b.entries[id])
	}
	slices.SortStableFunc(list, func(x, y Task) int {
		if x.Running() != y.Running() {
			if x.Running() {
				return -1
			}
			return 1
		}
		switch {
		case x.StartedAt > y.StartedAt:
			return -1
		case x.StartedAt < y.StartedAt:
			return 1
		}
		return 0
	})
	return list
}

// Running 是在跑的任务数。
func (b *Board) Running() int {
	n := 0
	for _, t := range b.entries {
		if t.Running() {
			n++
		}
	}
	return n
}

// Find 按任务 ID 零分配查找任务副本。
func (b *Board) Find(id string) (Task, bool) {
	t, ok := b.entries[id]
	if !ok {
		return Task{}, false
	}
	return *t, true
}

// ForEachRunningReadable 零分配遍历所有仍在运行且可读的后台任务，不复制也不排序。
func (b *Board) ForEachRunningReadable(fn func(id, toolUseID string)) {
	for _, id := range b.order {
		t := b.entries[id]
		if t == nil || t.State != StateRunning || !t.Readable() {
			continue
		}
		fn(t.ID, t.ToolUseID)
	}
}

// FindReadableByToolUse 按发起工具调用 ID 零分配查找可读后台任务（优先在跑的，再按开始时间最新的优先）。
func (b *Board) FindReadableByToolUse(toolUseID string) (Task, bool) {
	var best *Task
	for _, id := range b.order {
		t := b.entries[id]
		if t == nil || t.ToolUseID != toolUseID || !t.Readable() {
			continue
		}
		if best == nil || (t.Running() && !best.Running()) || (t.Running() == best.Running() && t.StartedAt > best.StartedAt) {
			best = t
		}
	}
	if best == nil {
		return Task{}, false
	}
	return *best, true
}

// ObserveBusFrame 消费已解码的 bridgeproto v2 总线帧，避免调用方重复解析 JSON。
func (b *Board) ObserveBusFrame(f bridgeproto.Frame, body bridgeproto.Body, now int64) bool {
	ts := cmp.Or(f.TimestampMs, now)
	switch tb := body.(type) {
	case bridgeproto.ToolCallBody:
		if f.ParentAgentID == "" && isTaskTool(tb.Name) && tb.ToolCallID != "" {
			b.calls.put(tb.ToolCallID, call{tb.Name, decodeToolInput(tb.RawInput)})
		}
		return false
	case bridgeproto.AssistantMessageBody:
		if f.ParentAgentID != "" {
			return false
		}
		for _, blk := range tb.Blocks {
			if blk.Type == "tool_use" && isTaskTool(blk.ToolName) && blk.ToolID != "" {
				b.calls.put(blk.ToolID, call{blk.ToolName, decodeToolInput(blk.Input)})
			}
		}
		return false
	case bridgeproto.TaskStartedBody:
		return b.ObserveTaskStarted(f, tb, now, StartMeta{})
	case bridgeproto.BackgroundTasksChangedBody:
		return b.listed(tb, ts)
	case bridgeproto.TaskProgressBody:
		return b.progressed(tb)
	case bridgeproto.TaskCompletedBody:
		return b.notified(tb, cmp.Or(tb.EndTimeMs, ts))
	}
	return false
}

// ObserveTaskStarted 处理 task_started 总线帧，并可选填入接回托管进程时保存的工具调用与记录时间。
func (b *Board) ObserveTaskStarted(f bridgeproto.Frame, tb bridgeproto.TaskStartedBody, now int64, meta StartMeta) bool {
	ts := cmp.Or(f.TimestampMs, now)
	at := cmp.Or(tb.StartedAtMs, ts)
	if meta.At != 0 {
		at = meta.At
	}
	changed := b.taskStarted(tb, at, meta)
	if tb.IsBackgrounded && tb.TaskID != "" && b.entries[tb.TaskID] == nil {
		created := &Task{
			ID:          tb.TaskID,
			Type:        string(tb.TaskType),
			Kind:        kindOf(string(tb.TaskType), ""),
			Description: tb.Description,
			AgentType:   tb.SubagentType,
			ToolUseID:   tb.ToolUseID,
			StartedAt:   at,
			State:       StateRunning,
		}
		if s, ok := b.started.remove(tb.TaskID); ok {
			created.StartedAt = s.at
			b.enrich(created, s)
		}
		b.entries[tb.TaskID] = created
		b.order = append(b.order, tb.TaskID)
		return true
	}
	return changed
}

func decodeToolInput(raw json.RawMessage) *toolInput {
	if len(raw) == 0 {
		return nil
	}
	var in toolInput
	if !decode(raw, &in) {
		return nil
	}
	return &in
}

// StopAnsweredBus 处理 bridgeproto v2 的 stop_task 响应；失败时撤回「正在停止」标记。
func (b *Board) StopAnsweredBus(id string, resp bridgeproto.ControlResponseBody) bool {
	return !resp.OK && b.markStopping(id, false)
}

// StopRequested：发出了 stop_task，先显示「正在停止」。返回清单有没有变。
func (b *Board) StopRequested(id string) bool { return b.markStopping(id, true) }

func (b *Board) markStopping(id string, stopping bool) bool {
	t := b.entries[id]
	if t == nil || !t.Running() || t.Stopping == stopping {
		return false
	}
	t.Stopping = stopping
	return true
}

// ProcessEnded：进程没了，它的后台任务也都跟着没了。返回清单有没有变。
func (b *Board) ProcessEnded(now int64) bool {
	changed := false
	for _, t := range b.entries {
		if t.Running() {
			t.State, t.EndedAt, t.Stopping = StateEnded, ptr(now), false
			changed = true
		}
	}
	b.started.clear()
	return changed
}

func (b *Board) removeWhere(drop func(*Task) bool) bool {
	kept := b.order[:0]
	for _, id := range b.order {
		if drop(b.entries[id]) {
			delete(b.entries, id)
		} else {
			kept = append(kept, id)
		}
	}
	removed := len(kept) < len(b.order)
	b.order = kept
	return removed
}

func (b *Board) taskStarted(tb bridgeproto.TaskStartedBody, at int64, meta StartMeta) bool {
	if tb.TaskID == "" {
		return false
	}
	if meta.ToolName != "" && tb.ToolUseID != "" {
		if _, known := b.calls.get(tb.ToolUseID); !known {
			b.calls.put(tb.ToolUseID, call{meta.ToolName, decodeToolInput(meta.ToolInput)})
		}
	}
	s := startedTask{
		taskType:     string(tb.TaskType),
		toolUseID:    tb.ToolUseID,
		description:  tb.Description,
		subagentType: tb.SubagentType,
		at:           at,
	}
	t := b.entries[tb.TaskID]
	if t == nil {
		// 还没进后台清单（前台的，或者清单那条还没到）：先记着；记过的不换（续派又来一次，见 enrich）
		if _, seen := b.started.get(tb.TaskID); !seen {
			b.started.put(tb.TaskID, s)
		}
		return false
	}
	if !t.Running() {
		// 已结束的任务再收到 task_started（续派唤醒）：复位为运行态并清空旧结束信息
		t.State, t.EndedAt, t.Stopping, t.Summary, t.Error = StateRunning, nil, false, "", ""
	}
	b.enrich(t, s)
	return true
}

// enrich 用 task_started 补全：发起它的调用、命令、子代理类型。发起它的调用以第一次为准：停下的子代理被 SendMessage
// 续派时，引擎可能对同一个任务再发一次 task_started，带的是那次 SendMessage 调用，
// 换成它的话子代理查看页按调用找记录就对不上了。
func (b *Board) enrich(t *Task, start startedTask) {
	use := t.ToolUseID
	if use == "" {
		use = start.toolUseID
	}
	c, _ := b.calls.get(use)
	if blank(t.Type) {
		t.Type = start.taskType
	}
	t.Kind = kindOf(t.Type, c.name)
	t.ToolUseID = use
	if t.Command == "" {
		t.Command = commandOf(c)
	}
	if t.AgentType == "" {
		t.AgentType = start.subagentType
	}
	if blank(t.Description) {
		t.Description = start.description
	}
}

func (b *Board) listed(tb bridgeproto.BackgroundTasksChangedBody, now int64) bool {
	listed := map[string]bool{}
	changed := false
	for _, item := range tb.Tasks {
		if item.TaskID == "" {
			continue
		}
		listed[item.TaskID] = true
		t := b.entries[item.TaskID]
		switch {
		case t == nil:
			created := &Task{
				ID:          item.TaskID,
				Type:        string(item.TaskType),
				Kind:        kindOf(string(item.TaskType), ""),
				Description: item.Description,
				AgentType:   item.SubagentType,
				ToolUseID:   item.ToolUseID,
				StartedAt:   now,
				State:       StateRunning,
			}
			if s, ok := b.started.remove(item.TaskID); ok {
				created.StartedAt = s.at
				b.enrich(created, s)
			}
			b.entries[item.TaskID] = created
			b.order = append(b.order, item.TaskID)
			changed = true
		case !t.Running():
			t.State, t.EndedAt, t.Stopping, t.Summary, t.Error = StateRunning, nil, false, "", ""
			if t.ToolUseID == "" && item.ToolUseID != "" {
				t.ToolUseID = item.ToolUseID
			}
			changed = true
		case !blank(item.Description) && item.Description != t.Description:
			t.Description = item.Description
			if t.ToolUseID == "" && item.ToolUseID != "" {
				t.ToolUseID = item.ToolUseID
			}
			changed = true
		case t.ToolUseID == "" && item.ToolUseID != "":
			t.ToolUseID = item.ToolUseID
			changed = true
		}
	}
	for id, t := range b.entries {
		if t.Running() && !listed[id] {
			t.State, t.Stopping = StateEnded, false
			if t.EndedAt == nil {
				t.EndedAt = ptr(now)
			}
			changed = true
		}
	}
	return b.trim() || changed
}

func (b *Board) progressed(tb bridgeproto.TaskProgressBody) bool {
	t := b.entries[tb.TaskID]
	if t == nil {
		return false
	}
	before := *t
	if desc := cmp.Or(tb.Progress, tb.Description); !blank(desc) {
		t.Progress = desc
	}
	if tb.ToolUses > 0 {
		t.ToolUses = ptr(tb.ToolUses)
	}
	return !same(before, *t)
}

func (b *Board) notified(tb bridgeproto.TaskCompletedBody, now int64) bool {
	t := b.entries[tb.TaskID]
	if t == nil {
		return false
	}
	before := *t
	status := tb.Status
	if status == "killed" {
		status = "stopped"
	}
	switch status {
	case "completed":
		t.State = StateCompleted
	case "failed":
		t.State = StateFailed
	case "stopped":
		t.State = StateStopped
	}
	t.Stopping = false
	switch {
	case t.Running():
		t.EndedAt = nil
	case t.EndedAt == nil:
		t.EndedAt = ptr(now)
	}
	if s := strings.TrimSpace(tb.Summary); s != "" && s != t.Description {
		t.Summary = s
	}
	trimmed := b.trim()
	return trimmed || !same(before, *t)
}

func (b *Board) trim() bool {
	var finished []*Task
	for _, id := range b.order {
		if t := b.entries[id]; !t.Running() {
			finished = append(finished, t)
		}
	}
	if len(finished) <= b.keepFinished {
		return false
	}
	slices.SortStableFunc(finished, func(x, y *Task) int {
		switch ex, ey := finishedAt(x), finishedAt(y); {
		case ex > ey:
			return -1
		case ex < ey:
			return 1
		}
		return 0
	})
	drop := map[*Task]bool{}
	for _, t := range finished[b.keepFinished:] {
		drop[t] = true
	}
	return b.removeWhere(func(t *Task) bool { return drop[t] })
}

func finishedAt(t *Task) int64 {
	if t.EndedAt != nil {
		return *t.EndedAt
	}
	return t.StartedAt
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// kindOf 由 task_type 和发起它的工具（不知道时为空）定种类：local_bash 由 Monitor 起的是监视器。
func kindOf(taskType, tool string) Kind {
	switch taskType {
	case "local_bash":
		if tool == "Monitor" {
			return KindMonitor
		}
		return KindCommand
	case "local_agent", "remote_agent", "in_process_teammate", "workflow_subagent", "workflow", "local_workflow", "swarm_member":
		return KindAgent
	}
	if strings.HasSuffix(taskType, "_agent") || strings.HasSuffix(taskType, "_subagent") {
		return KindAgent
	}
	if def, ok := harnessdef.ToolNamed(tool); ok && def.Kind == harnessdef.ToolWorkflow {
		return KindAgent
	}
	return KindOther
}

func commandOf(c call) string {
	in := c.input
	if in == nil {
		return ""
	}
	var command *string
	switch c.name {
	case "Monitor":
		command = in.Command
		if command == nil && in.WS != nil {
			command = in.WS.URL
		}
	default:
		if def, ok := harnessdef.ToolNamed(c.name); ok {
			switch def.Kind {
			case harnessdef.ToolCommand:
				command = firstNonBlankPtr(in.CommandLine, in.Cmd, in.Command)
			case harnessdef.ToolWorkflow:
				command = firstNonBlankPtr(in.ScriptPath, in.PromptUpper, in.Prompt)
			default:
				command = firstNonBlankPtr(in.Prompt, in.PromptUpper, in.Message, in.Role)
			}
		} else {
			command = firstNonBlankPtr(in.Prompt, in.PromptUpper, in.Message, in.Role)
		}
	}
	if command == nil || blank(*command) {
		return ""
	}
	return *command
}

func firstNonBlankPtr(ptrs ...*string) *string {
	for _, p := range ptrs {
		if p != nil && !blank(*p) {
			return p
		}
	}
	return nil
}

type recent[V any] struct {
	limit int
	keys  []string
	vals  map[string]V
}

func newRecent[V any](limit int) *recent[V] { return &recent[V]{limit: limit, vals: map[string]V{}} }

func (r *recent[V]) get(key string) (V, bool) {
	v, ok := r.vals[key]
	return v, ok
}

func (r *recent[V]) put(key string, v V) {
	r.remove(key)
	r.keys = append(r.keys, key)
	r.vals[key] = v
	for len(r.keys) > r.limit {
		delete(r.vals, r.keys[0])
		r.keys = r.keys[1:]
	}
}

func (r *recent[V]) remove(key string) (V, bool) {
	v, ok := r.vals[key]
	if ok {
		delete(r.vals, key)
		r.keys = slices.DeleteFunc(r.keys, func(k string) bool { return k == key })
	}
	return v, ok
}

func (r *recent[V]) clear() {
	r.keys = nil
	clear(r.vals)
}

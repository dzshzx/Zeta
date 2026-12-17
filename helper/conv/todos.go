package conv

import (
	"bytes"
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 任务清单（conv.state 的 todos）：从对话里 Claude 的清单工具调用还原它当前的清单，核心归约时顺手维护，客户端照着画。
//
// Claude Code 有两套清单工具，同一时间只开其中一套：
//   - 任务工具（默认）：TaskCreate（subject、activeForm，结果文字「Task #<id> created successfully: …」给出编号）逐项新建，
//     TaskUpdate（taskId，可选 status、subject、activeForm；status 为 deleted 时删掉）逐项改；
//   - TodoWrite（设了 CLAUDE_CODE_ENABLE_TASKS=false 时）：每次给出整份清单 todos: [{content, status, activeForm}]。
//
// 归并照 Claude Code 自己给远程会话还原清单的做法：任务工具的清单不空就用它，否则用最后一次 TodoWrite。
// 另加一条：旧清单全部做完后又新建任务，算开了一份新清单，旧的那些不再显示。
// 接着旧会话时，没载入的更早历史里的清单工具调用在读历史时一并给出（todo_seed），先套用它们。
// 清单的一项是 sessionproto.Todo，客户端照它解。

var todoTools = map[string]bool{"TodoWrite": true, "TaskCreate": true, "TaskUpdate": true, "update_steps": true}

type livePlanState struct {
	valid     bool
	todos     []sessionproto.Todo
	proc      *process
	epochGen  uint64
	session   string
	baseline  []sessionproto.Todo
	todoSteps int
}

func (c *Conversation) todos() []sessionproto.Todo {
	cur := todosOf(c.todoSeed, c.r.Items)
	if c.livePlan.valid {
		if c.proc != c.livePlan.proc || c.epochGen != c.livePlan.epochGen || c.session != c.livePlan.session ||
			!slices.Equal(c.livePlan.baseline, cur) || countPopulatedTodoSteps(c.r.Items) > c.livePlan.todoSteps {
			c.livePlan = livePlanState{}
			return cur
		}
		return nonNilSlice(c.livePlan.todos)
	}
	return cur
}

func (c *Conversation) setLivePlan(todos []sessionproto.Todo) bool {
	baseline := todosOf(c.todoSeed, c.r.Items)
	steps := countPopulatedTodoSteps(c.r.Items)
	if c.livePlan.valid &&
		c.livePlan.proc == c.proc &&
		c.livePlan.epochGen == c.epochGen &&
		c.livePlan.session == c.session &&
		slices.Equal(c.livePlan.baseline, baseline) &&
		c.livePlan.todoSteps == steps &&
		slices.Equal(c.livePlan.todos, todos) {
		return false
	}
	c.livePlan = livePlanState{
		valid:     true,
		todos:     todos,
		proc:      c.proc,
		epochGen:  c.epochGen,
		session:   c.session,
		baseline:  baseline,
		todoSteps: steps,
	}
	return true
}

func (c *Conversation) reanchorLivePlanAfterEarlier() {
	if !c.livePlan.valid {
		return
	}
	c.livePlan.epochGen = c.epochGen
	c.livePlan.baseline = todosOf(c.todoSeed, c.r.Items)
	c.livePlan.todoSteps = countPopulatedTodoSteps(c.r.Items)
}

func countPopulatedTodoSteps(items []*transcript.Item) int {
	n := 0
	for _, it := range items {
		if it.Kind != transcript.KindWork {
			continue
		}
		for _, s := range it.Steps {
			if s.Kind == transcript.StepTool && todoTools[s.Name] && len(s.Input) > 0 && s.Status != transcript.ToolFailed {
				n++
			}
		}
	}
	return n
}

func parsePlanTodos(raw json.RawMessage) ([]sessionproto.Todo, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, false
	}
	var items []sessionproto.Todo
	if json.Unmarshal(trimmed, &items) != nil {
		return nil, false
	}
	return sessionproto.NormalizePlanTodos(items)
}

// createdID 认 TaskCreate 的结果里给的编号。
var createdID = regexp.MustCompile(`^Task #(\S+) created successfully`)

func todosOf(seed []*transcript.Step, items []*transcript.Item) []sessionproto.Todo {
	var b todoBoard
	for _, s := range seed {
		b.apply(s)
	}
	for _, it := range items {
		if it.Kind != transcript.KindWork {
			continue
		}
		for _, s := range it.Steps {
			if s.Kind == transcript.StepTool && todoTools[s.Name] {
				b.apply(s)
			}
		}
	}
	return b.list()
}

// TodoSeedReducer 从未载入的更早历史里挑出清单工具调用与对应结果，直接归约成任务清单可接续的工具步骤。
type TodoSeedReducer struct {
	r   *transcript.Reducer
	ids map[string]bool
}

// AddToolUse 收下一条 assistant 消息里的 tool_use 块；不是清单工具时不调用 input。
func (t *TodoSeedReducer) AddToolUse(msgID, id, name string, input func() json.RawMessage) {
	if !todoTools[name] {
		return
	}
	if t.r == nil {
		t.r = transcript.New("seed")
		t.ids = map[string]bool{}
	}
	t.ids[id] = true
	t.r.ApplyAssistant(transcript.Message{
		ID: msgID,
		Content: transcript.Content{Blocks: []transcript.Block{{
			Type:  "tool_use",
			ID:    id,
			Name:  name,
			Input: input(),
		}}},
	}, true)
}

// AddToolResult 收下一条 user 消息里的 tool_result 块；不属于已收下的清单工具时不调用 content。
func (t *TodoSeedReducer) AddToolResult(toolUseID string, isError bool, content func() transcript.Content) {
	if !t.ids[toolUseID] {
		return
	}
	t.r.ApplyUser(transcript.Message{
		Content: transcript.Content{Blocks: []transcript.Block{{
			Type:      "tool_result",
			ToolUseID: toolUseID,
			IsError:   isError,
			Content:   content(),
		}}},
	}, false, transcript.UserOptions{})
}

// Steps 返回归约好的清单工具步骤。
func (t *TodoSeedReducer) Steps() []*transcript.Step {
	if t.r == nil {
		return nil
	}
	var steps []*transcript.Step
	for _, it := range t.r.Items {
		for _, s := range it.Steps {
			if s.Kind == transcript.StepTool {
				steps = append(steps, s)
			}
		}
	}
	return steps
}

// ReduceTodoSeed 从若干历史事件里挑出清单工具调用与对应结果，归约成任务清单可接续的工具步骤。
func ReduceTodoSeed(events []HistoryEvent) []*transcript.Step {
	var b TodoSeedReducer
	for _, ev := range events {
		if ev.Message == nil {
			continue
		}
		for _, blk := range ev.Message.Content.Blocks {
			switch {
			case ev.Type == "assistant" && blk.Type == "tool_use":
				in := blk.Input
				b.AddToolUse(ev.Message.ID, blk.ID, blk.Name, func() json.RawMessage { return in })
			case ev.Type == "user" && blk.Type == "tool_result":
				ct := blk.Content
				b.AddToolResult(blk.ToolUseID, blk.IsError, func() transcript.Content { return ct })
			}
		}
	}
	return b.Steps()
}

type todoBoard struct {
	tasks    map[string]sessionproto.Todo
	order    []string
	creating []sessionproto.Todo // 发出了、还没拿到编号的 TaskCreate（键是工具调用的 id）
	written  []sessionproto.Todo // 最后一次 TodoWrite 的整份清单
}

func (b *todoBoard) apply(s *transcript.Step) {
	var input map[string]any
	if s.Status == transcript.ToolFailed || json.Unmarshal(s.Input, &input) != nil || input == nil {
		return
	}
	t, _ := harnessdef.ToolNamed(s.Name)
	switch t.Kind {
	case harnessdef.ToolTaskCreate:
		b.create(s, input)
	case harnessdef.ToolTaskUpdate:
		b.update(input)
	case harnessdef.ToolTodos:
		b.written = todoWrite(input)
	case harnessdef.ToolSteps:
		b.written = updateSteps(input)
	}
}

func updateSteps(input map[string]any) []sessionproto.Todo {
	all, _ := input["steps"].([]any)
	list := []sessionproto.Todo{}
	for i, v := range all {
		item, _ := v.(map[string]any)
		title := cmp.Or(str(item, "title"), str(item, "content"))
		if title == "" {
			continue
		}
		list = append(list, sessionproto.Todo{
			Key:        "step-" + strconv.Itoa(i),
			Content:    title,
			ActiveForm: title,
			Status:     agyStepStatus(str(item, "status")),
		})
	}
	return list
}

func agyStepStatus(s string) string {
	return sessionproto.NormalizeStepStatus(s)
}

func todoWrite(input map[string]any) []sessionproto.Todo {
	all, _ := input["todos"].([]any)
	list := []sessionproto.Todo{}
	for i, v := range all {
		item, _ := v.(map[string]any)
		content := str(item, "content")
		if content == "" {
			continue
		}
		list = append(list, sessionproto.Todo{Key: "todo-" + strconv.Itoa(i), Content: content,
			ActiveForm: cmp.Or(str(item, "activeForm"), content), Status: cmp.Or(todoStatus(str(item, "status")), sessionproto.TodoPending)})
	}
	return list
}

func (b *todoBoard) create(s *transcript.Step, input map[string]any) {
	subject := cmp.Or(str(input, "subject"), str(input, "title"), str(input, "name"))
	if subject == "" {
		return
	}
	t := sessionproto.Todo{Content: subject, ActiveForm: cmp.Or(str(input, "activeForm"), str(input, "active_form"), subject), Status: sessionproto.TodoPending}
	if len(b.creating) == 0 && len(b.order) > 0 && b.allDone() {
		b.tasks, b.order = nil, nil
	}
	m := createdID.FindStringSubmatch(strings.TrimSpace(s.Result))
	if s.Status != transcript.ToolSuccess || m == nil {
		t.Key = s.ID
		b.creating = append(b.creating, t)
		return
	}
	if _, ok := b.tasks[m[1]]; !ok {
		t.Key = m[1]
		b.put(t)
	}
}

func (b *todoBoard) update(input map[string]any) {
	id := cmp.Or(str(input, "taskId"), str(input, "task_id"), str(input, "id"))
	if id == "" {
		return
	}
	requested := str(input, "status")
	if requested == "deleted" {
		b.remove(id)
		return
	}
	old, known := b.tasks[id]
	subject := str(input, "subject")
	content, code := cmp.Or(subject, old.Content), ""
	switch {
	case content == "":
		fallback := locales.M("todoUntitled", "id", id)
		content, code = fallback.String(), fallback.Key
	case subject == "":
		code = old.ContentCode
	}
	active := cmp.Or(str(input, "activeForm"), str(input, "active_form"))
	// 原来的进行中说法就是旧标题（没单写过）时，换了标题它也跟着换
	if active == "" && known && (subject == "" || old.ActiveForm != old.Content) {
		active = old.ActiveForm
	}
	b.put(sessionproto.Todo{Key: id, Content: content, ActiveForm: cmp.Or(active, content),
		Status: cmp.Or(todoStatus(requested), old.Status, sessionproto.TodoPending), ContentCode: code})
}

func (b *todoBoard) put(t sessionproto.Todo) {
	if b.tasks == nil {
		b.tasks = map[string]sessionproto.Todo{}
	}
	if _, ok := b.tasks[t.Key]; !ok {
		b.order = append(b.order, t.Key)
	}
	b.tasks[t.Key] = t
}

func (b *todoBoard) remove(id string) {
	if _, ok := b.tasks[id]; !ok {
		return
	}
	delete(b.tasks, id)
	for i, k := range b.order {
		if k == id {
			b.order = append(b.order[:i:i], b.order[i+1:]...)
			break
		}
	}
}

func (b *todoBoard) allDone() bool {
	for _, t := range b.tasks {
		if t.Status != sessionproto.TodoCompleted {
			return false
		}
	}
	return true
}

// list 是现在的清单：任务工具的不空就用它，否则用最后一次 TodoWrite。
func (b *todoBoard) list() []sessionproto.Todo {
	out := []sessionproto.Todo{}
	for _, k := range b.order {
		out = append(out, b.tasks[k])
	}
	out = append(out, b.creating...)
	if len(out) == 0 && b.written != nil {
		out = b.written
	}
	return out
}

func todoStatus(s string) string {
	switch s {
	case sessionproto.TodoPending, sessionproto.TodoInProgress, sessionproto.TodoCompleted:
		return s
	}
	return ""
}

func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

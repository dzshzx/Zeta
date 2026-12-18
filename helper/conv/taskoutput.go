package conv

import (
	"bytes"
	"errors"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 后台命令的输出页：客户端发 conv.task_output {task, watch} 开始或停止看一个后台任务的输出，核心在有人看着时
// 隔 taskOutputPoll 问一次 Claude Code（get_task_output），输出变了才推 conv.task_output。任务结束后再读一次就不再问。
// 不带 watch 的 conv.task_output 照旧只读一次（taskOutput）。

var taskOutputPoll = time.Second

type taskOutputWatch struct {
	watchers map[int]bool
	last     []byte
	output   tasks.Output
	reading  bool
	timer    *time.Timer
	settled  bool
}

type taskOutputMsg struct {
	Type string `json:"type"`
	Conv string `json:"conv"`
	Task string `json:"task"`
	tasks.Output
}

func (c *Conversation) watchTaskOutput(client int, id string, watch bool) error {
	if id == "" {
		return errors.New("缺 task")
	}
	w := c.taskOutputs[id]
	if !watch {
		if w != nil {
			c.unwatchTaskOutput(id, w, client)
		}
		return nil
	}
	if w == nil {
		if c.taskOutputs == nil {
			c.taskOutputs = map[string]*taskOutputWatch{}
		}
		w = &taskOutputWatch{watchers: map[int]bool{}}
		c.taskOutputs[id] = w
	}
	w.watchers[client] = true
	if w.last != nil {
		c.sendTaskOutput(client, id, w.output)
	}
	if !w.settled && w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	c.readTaskOutput(id, w)
	return nil
}

func stopTaskOutputTimer(w *taskOutputWatch) {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
}

func (c *Conversation) hasNonSilentTaskWatcher(w *taskOutputWatch) bool {
	if w == nil {
		return false
	}
	for client := range w.watchers {
		if !c.isClientSilent(client) {
			return true
		}
	}
	return false
}

func (c *Conversation) syncTaskOutputSilent(client int, leftSilent bool) {
	for id, w := range c.taskOutputs {
		if !c.hasNonSilentTaskWatcher(w) {
			stopTaskOutputTimer(w)
			continue
		}
		if leftSilent && w.watchers[client] && !c.isClientSilent(client) {
			if w.last != nil {
				c.sendTaskOutput(client, id, w.output)
			}
			if !w.settled {
				c.readTaskOutput(id, w)
			}
		}
	}
}

func (c *Conversation) unwatchTaskOutput(id string, w *taskOutputWatch, client int) {
	delete(w.watchers, client)
	if len(w.watchers) == 0 {
		stopTaskOutputTimer(w)
		delete(c.taskOutputs, id)
		return
	}
	if !c.hasNonSilentTaskWatcher(w) {
		stopTaskOutputTimer(w)
	}
}

func (c *Conversation) unwatchTaskOutputs(client int) {
	for id, w := range c.taskOutputs {
		c.unwatchTaskOutput(id, w, client)
	}
}

func (c *Conversation) stepRunning(id string) bool {
	if c.r == nil {
		return false
	}
	s, ok := findWorkToolStep(c.r.Items, "", id)
	return ok && s.Status == transcript.ToolRunning
}

// syncLiveOutputSteps 统一按当前进程存亡、运行中主机命令与可读后台任务更新各步骤的 Look.LiveOutput，
// 让两端直接依据该显式能力标志订阅或退订 conv.task_output。
func (c *Conversation) syncLiveOutputSteps() {
	if c.r == nil {
		return
	}
	alive := c.proc != nil
	var activeBg map[string]bool
	if alive {
		for _, t := range c.tasks.Tasks() {
			if t.State != tasks.StateRunning || !t.Readable() {
				continue
			}
			if activeBg == nil {
				activeBg = map[string]bool{}
			}
			if t.ID != "" {
				activeBg[t.ID] = true
			}
			if t.ToolUseID != "" {
				activeBg[t.ToolUseID] = true
			}
		}
	}
	for _, it := range c.r.Items {
		if it.Kind != transcript.KindWork {
			continue
		}
		for _, s := range it.Steps {
			if s.Kind != transcript.StepTool {
				continue
			}
			want := alive && s.ID != "" &&
				((s.Status == transcript.ToolRunning && transcript.IsCommandTool(s.Name)) || activeBg[s.ID])
			it.SetStepLiveOutput(s, want)
		}
	}
}

// resolveTaskOutputID 解析传给子进程 get_task_output 的编号并判断来源是否仍在运行：
// 1. 精确命中后台任务 ID 时沿用后台任务状态；
// 2. 命中可读后台任务的 ToolUseID 时转查该后台任务（兼容 Claude/Agy 后台命令卡片按 step.ID 订阅）；
// 3. 其余检查当前条目中是否存在同 ID 的运行中工具步骤（Codex 运行中命令实时输出）。
func (c *Conversation) resolveTaskOutputID(id string) (queryID string, running bool) {
	if t, ok := c.tasks.Find(id); ok {
		return t.ID, t.State == tasks.StateRunning
	}
	if t, ok := c.tasks.FindReadableByToolUse(id); ok {
		return t.ID, t.State == tasks.StateRunning || c.stepRunning(id)
	}
	return id, c.stepRunning(id)
}

func (c *Conversation) readTaskOutput(id string, w *taskOutputWatch) {
	if w.reading || w.settled || c.taskOutputs[id] != w {
		return
	}
	if !c.hasNonSilentTaskWatcher(w) {
		stopTaskOutputTimer(w)
		return
	}
	p := c.proc
	if p == nil {
		w.settled = true
		if w.last == nil {
			c.publishTaskOutput(id, w, tasks.Output{Error: errNoProcess.Error()})
		}
		return
	}
	queryID, running := c.resolveTaskOutputID(id)
	w.reading = true
	p.request(control("get_task_output", "task_id", queryID), func(r controlResponse) {
		w.reading = false
		o := tasks.ParseOutput(raw(r))
		o.Text = tasks.PlainTerminalText(o.Text)
		c.publishTaskOutput(id, w, o)
		if !running {
			w.settled = true
			return
		}
		c.scheduleTaskOutput(id, w)
	})
}

func (c *Conversation) scheduleTaskOutput(id string, w *taskOutputWatch) {
	if c.taskOutputs[id] != w {
		return
	}
	if !c.hasNonSilentTaskWatcher(w) {
		stopTaskOutputTimer(w)
		return
	}
	var t *time.Timer
	t = time.AfterFunc(taskOutputPoll, func() {
		c.do(func() {
			if w.timer != t {
				return
			}
			w.timer = nil
			c.readTaskOutput(id, w)
		})
	})
	w.timer = t
}

func (c *Conversation) publishTaskOutput(id string, w *taskOutputWatch, o tasks.Output) {
	encoded := raw(o)
	if bytes.Equal(encoded, w.last) {
		return
	}
	w.last, w.output = encoded, o
	for client := range w.watchers {
		c.sendTaskOutput(client, id, o)
	}
}

func (c *Conversation) sendTaskOutput(client int, id string, o tasks.Output) {
	if c.isClientSilent(client) {
		return
	}
	if name, ok := c.holders[client]; ok {
		c.send(client, &taskOutputMsg{Type: "conv.task_output", Conv: name, Task: id, Output: o})
	}
}

func (c *Conversation) taskOutputsProcessEnded() {
	for _, w := range c.taskOutputs {
		if w.timer != nil {
			w.timer.Stop()
			w.timer = nil
		}
		w.reading, w.settled = false, true
	}
}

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
	reducerChanged := c.liveOutputReducer != c.r
	if reducerChanged {
		c.liveOutputReducer = c.r
		c.liveOutputActive = nil
		c.liveOutputRev = nil
	}
	if c.proc == nil {
		if reducerChanged {
			// 新替换进来的 reducer 可能继承了旧实时条目（历史加载合并或分叉复制），做一次清零扫描。
			for _, it := range c.r.Items {
				if it.Kind != transcript.KindWork {
					continue
				}
				for _, s := range it.Steps {
					if s.Kind == transcript.StepTool {
						it.SetStepLiveOutput(s, false)
					}
				}
				if c.liveOutputRev == nil {
					c.liveOutputRev = map[*transcript.Item]int{}
				}
				c.liveOutputRev[it] = it.Rev()
			}
			return
		}
		for s, it := range c.liveOutputActive {
			oldRev := it.Rev()
			it.SetStepLiveOutput(s, false)
			if c.liveOutputRev != nil {
				if prev, ok := c.liveOutputRev[it]; ok && prev == oldRev {
					c.liveOutputRev[it] = it.Rev()
				}
			}
		}
		clear(c.liveOutputActive)
		return
	}

	type bgPair struct{ id, toolUseID string }
	var bgPairs []bgPair
	var activeBg map[string]bool
	c.tasks.ForEachRunningReadable(func(id, toolUseID string) {
		if activeBg == nil {
			activeBg = map[string]bool{}
		}
		if id != "" {
			activeBg[id] = true
		}
		if toolUseID != "" {
			activeBg[toolUseID] = true
		}
		if id != "" || toolUseID != "" {
			bgPairs = append(bgPairs, bgPair{id: id, toolUseID: toolUseID})
		}
	})

	setLive := func(it *transcript.Item, s *transcript.Step, want bool) {
		it.SetStepLiveOutput(s, want)
		if want {
			if c.liveOutputActive == nil {
				c.liveOutputActive = map[*transcript.Step]*transcript.Item{}
			}
			c.liveOutputActive[s] = it
		} else {
			delete(c.liveOutputActive, s)
		}
	}
	wantLive := func(s *transcript.Step) bool {
		return s.ID != "" &&
			((s.Status == transcript.ToolRunning && transcript.IsCommandTool(s.Name)) || activeBg[s.ID])
	}
	advanceIfUnchanged := func(it *transcript.Item, oldRev int) {
		if c.liveOutputRev == nil {
			return
		}
		if prev, ok := c.liveOutputRev[it]; ok && prev == oldRev {
			c.liveOutputRev[it] = it.Rev()
		}
	}

	// 先复核当前已置位的步骤（进程在但命令已结束或后台任务已退出时即时清回 false）。
	for s, it := range c.liveOutputActive {
		oldRev := it.Rev()
		setLive(it, s, wantLive(s))
		advanceIfUnchanged(it, oldRev)
	}

	// 按任务粒度定位步骤（优先 ToolUseID，回退任务 ID）；仅两者都未进 r.tools 索引时才退回全量扫一次。
	needFullScan := false
	for _, p := range bgPairs {
		it, s, ok := c.r.ToolStep(p.toolUseID)
		if !ok {
			it, s, ok = c.r.ToolStep(p.id)
		}
		if !ok {
			needFullScan = true
			continue
		}
		if s.Kind != transcript.StepTool {
			continue
		}
		oldRev := it.Rev()
		setLive(it, s, true)
		advanceIfUnchanged(it, oldRev)
	}

	// 仅扫描新增或版本已变化的工作组条目，跳过未变动历史项。
	for _, it := range c.r.Items {
		if it.Kind != transcript.KindWork {
			continue
		}
		if !needFullScan && c.liveOutputRev != nil {
			if rev, ok := c.liveOutputRev[it]; ok && rev == it.Rev() {
				continue
			}
		}
		for _, s := range it.Steps {
			if s.Kind != transcript.StepTool {
				continue
			}
			setLive(it, s, wantLive(s))
		}
		if c.liveOutputRev == nil {
			c.liveOutputRev = map[*transcript.Item]int{}
		}
		c.liveOutputRev[it] = it.Rev()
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

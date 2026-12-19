package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

var errSubagentControl = locales.Err("errSubagentControlUnavailable")

func (c *Conversation) agentControlMode() string {
	if c.proc == nil || c.blocked || c.loadingHistory || c.rewind != nil {
		return ""
	}
	switch c.harness {
	case sessionproto.HarnessClaude:
		return sessionproto.SubagentControlTask
	case sessionproto.HarnessCodex:
		if c.proc.subagentControl {
			return sessionproto.SubagentControlThread
		}
	}
	return ""
}

// 只认本对话已收到的任务或当前执行树。不能借控制请求打开别的本机会话或恢复存档。
func (c *Conversation) agentTarget(id string) (string, tasks.Task) {
	if id == "" || id == c.session {
		return "", tasks.Task{}
	}
	for _, t := range c.tasks.Tasks() {
		if t.Kind == tasks.KindAgent && (t.ID == id || t.ToolUseID == id) {
			return t.ID, t
		}
	}
	if _, ok := c.agentTree.snap.NodeByID(id); ok {
		return id, tasks.Task{}
	}
	agentID := cmp.Or(c.subagents.ids.get(id), c.r.SubagentID(id))
	if _, ok := c.agentTree.snap.NodeByID(agentID); ok {
		return agentID, tasks.Task{}
	}
	return "", tasks.Task{}
}

func (c *Conversation) controlSubagent(id, operation, text string) <-chan answer {
	out := make(chan answer, 1)
	fail := func(err error) <-chan answer { out <- answer{err: err}; return out }
	mode := c.agentControlMode()
	if mode == "" || (operation != "query" && operation != "send" && operation != "stop") || operation == "send" && strings.TrimSpace(text) == "" {
		return fail(errSubagentControl)
	}
	target, task := c.agentTarget(id)
	if target == "" || target == c.session {
		return fail(locales.Err("errSubagentNotInTree"))
	}
	if strings.HasPrefix(target, delegatedNodePrefix) {
		if operation == "query" {
			out <- answer{v: sessionproto.SubagentControls{}}
			return out
		}
		return fail(errSubagentControl)
	}
	p, session := c.proc, c.session
	var body map[string]any
	if mode == sessionproto.SubagentControlTask {
		canStop := task.ID != "" && task.Running() && !task.Stopping
		if operation == "query" {
			out <- answer{v: sessionproto.SubagentControls{CanStop: canStop}}
			return out
		}
		if operation != "stop" || !canStop {
			return fail(errSubagentControl)
		}
		body = control("stop_task", "task_id", target)
	} else {
		if session == "" {
			return fail(errNoProcess)
		}
		callID := cmp.Or(task.ToolUseID, c.subagents.ids.keyOf(target))
		body = control("subagent_control", "session_id", session, "subagent_id", target,
			"tool_use_id", callID, "operation", operation, "text", text)
	}
	stopping := operation == "stop" && c.tasks.StopRequested(target)
	if stopping {
		c.changed()
	}
	p.requestOr(body, func(r controlResponse) {
		if c.proc != p || c.session != session {
			fail(errNoProcess)
			return
		}
		if !r.ok() {
			if stopping && c.tasks.StopAnswered(target, raw(r)) {
				c.changed()
			}
			if r.Error == "" || r.Error == "subagent_control_unavailable" {
				fail(errSubagentControl)
			} else {
				fail(errors.New(r.Error))
			}
			return
		}
		var controls sessionproto.SubagentControls
		if mode == sessionproto.SubagentControlThread && json.Unmarshal(r.Response, &controls) != nil {
			fail(errSubagentControl)
			return
		}
		if operation != "query" {
			c.agentTree.refreshAsync()
			if l := c.subagents.resolveLog(target); l != nil && len(l.watchers) > 0 {
				c.subagents.readNow(l)
			}
		}
		out <- answer{v: controls}
	}, func() { fail(errNoProcess) })
	return out
}

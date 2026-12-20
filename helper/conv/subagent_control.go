package conv

import (
	"cmp"
	"errors"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

var errSubagentControl = locales.Err("errSubagentControlUnavailable")

func (c *Conversation) agentControlMode() string {
	if c.proc == nil || c.blocked || c.loadingHistory {
		return ""
	}
	if c.proc.subagentControl {
		return sessionproto.SubagentControlThread
	}
	if c.harness == sessionproto.HarnessAgy {
		return sessionproto.SubagentControlTask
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
	if mode == "" || (operation != "query" && operation != "send" && operation != "stop" && operation != "list" && operation != "kill") || (operation == "send" && strings.TrimSpace(text) == "") {
		return fail(errSubagentControl)
	}
	var target string
	var task tasks.Task
	if operation != "list" {
		target, task = c.agentTarget(id)
		if target == "" || target == c.session {
			return fail(locales.Err("errSubagentNotInTree"))
		}
		if isDelegatedNodeID(target) {
			if operation == "query" {
				out <- answer{v: sessionproto.SubagentControls{}}
				return out
			}
			return fail(errSubagentControl)
		}
	}
	p, session := c.proc, c.session
	if mode == sessionproto.SubagentControlTask {
		canStop := task.ID != "" && task.Running() && !task.Stopping
		if operation == "query" {
			out <- answer{v: sessionproto.SubagentControls{CanStop: canStop}}
			return out
		}
		if operation != "stop" || !canStop {
			return fail(errSubagentControl)
		}
		if c.tasks.StopRequested(target) {
			c.changed()
		}
		p.requestOr(bridgeproto.ControlRequestBody{
			Action: bridgeproto.ControlStopTask,
			TaskID: target,
		}, func(r bridgeproto.ControlResponseBody) {
			if c.proc != p {
				fail(errNoProcess)
				return
			}
			if !r.OK {
				if c.tasks.StopAnsweredBus(target, r) {
					c.changed()
				}
				fail(errors.New(cmp.Or(r.Error, errSubagentControl.Error())))
				return
			}
			out <- answer{}
		}, func() { fail(errNoProcess) })
		return out
	}
	if session == "" {
		return fail(errNoProcess)
	}
	callID := cmp.Or(task.ToolUseID, c.subagents.ids.keyOf(target))
	req := bridgeproto.ControlRequestBody{
		Action: bridgeproto.ControlSubagentControl,
		Subagent: &bridgeproto.SubagentControlRequest{
			SessionID:  session,
			SubagentID: target,
			ToolUseID:  callID,
			Operation:  bridgeproto.SubagentControlOp(operation),
			Text:       text,
		},
	}
	stopping := (operation == "stop" || operation == "kill") && target != "" && c.tasks.StopRequested(target)
	if stopping {
		c.changed()
	}
	p.requestOr(req, func(r bridgeproto.ControlResponseBody) {
		if c.proc != p || c.session != session {
			fail(errNoProcess)
			return
		}
		if !r.OK {
			if stopping && c.tasks.StopAnsweredBus(target, r) {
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
		if len(r.Result) > 0 && bridgeproto.DecodeControlResult(r, &controls) != nil {
			fail(errSubagentControl)
			return
		}
		if operation != "query" && operation != "list" {
			c.agentTree.refreshAsync()
			if l := c.subagents.resolveLog(target); l != nil && len(l.watchers) > 0 {
				c.subagents.readNow(l)
			}
		}
		out <- answer{v: controls}
	}, func() { fail(errNoProcess) })
	return out
}

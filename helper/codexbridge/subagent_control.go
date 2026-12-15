package codexbridge

import (
	"cmp"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

var errAgentControl = errors.New("subagent_control_unavailable")

type agentControlRequest struct {
	Session   string `json:"session_id"`
	ID        string `json:"subagent_id"`
	CallID    string `json:"tool_use_id"`
	Operation string `json:"operation"`
	Text      string `json:"text"`
}

type agentAction struct {
	agentControlRequest
	sessionproto.SubagentControls
	turnID string
	name   string
}

type agentThread struct {
	ID     string `json:"id"`
	Parent string `json:"parentThreadId"`
	Direct bool   `json:"canAcceptDirectInput"`
	Status struct {
		Type string `json:"type"`
	} `json:"status"`
	Model    string `json:"model"`
	Effort   string `json:"reasoningEffort"`
	Nickname string `json:"agentNickname"`
	Role     string `json:"agentRole"`
}

type agentTurn struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// 只用当前 app-server 查询。每一跳必须匹配要读的线程，并沿原生 parentThreadId 回到当前主线程。
// 不恢复已卸载的子线程，不传递权限、模型、工作目录等覆盖项。
func (b *bridge) readAgentThread(req agentControlRequest, deadline time.Time) (agentThread, error) {
	var child agentThread
	seen := map[string]bool{}
	for id := req.ID; id != req.Session; {
		remaining := time.Until(deadline)
		if id == "" || seen[id] || len(seen) >= 32 || remaining <= 0 {
			return agentThread{}, errAgentControl
		}
		seen[id] = true
		raw, err := b.rpc.CallWithTimeout("thread/read", map[string]any{"threadId": id, "includeTurns": false}, remaining, nil)
		if err != nil {
			return agentThread{}, err
		}
		var result struct {
			Thread agentThread `json:"thread"`
		}
		if json.Unmarshal(raw, &result) != nil || result.Thread.ID != id {
			return agentThread{}, errAgentControl
		}
		if id == req.ID {
			child = result.Thread
		}
		id = result.Thread.Parent
	}
	if child.ID == "" {
		return agentThread{}, errAgentControl
	}
	return child, nil
}

func (b *bridge) agentControls(req agentControlRequest) (agentAction, error) {
	deadline := time.Now().Add(10 * time.Second)
	thread, err := b.readAgentThread(req, deadline)
	state := agentAction{agentControlRequest: req}
	if err != nil {
		return state, err
	}
	state.Model, state.Effort = thread.Model, thread.Effort
	state.name = cmp.Or(thread.Nickname, thread.Role)
	switch thread.Status.Type {
	case "idle":
		state.CanSend = thread.Direct
	case "active":
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return state, errAgentControl
		}
		raw, err := b.rpc.CallWithTimeout("thread/turns/list", map[string]any{"threadId": req.ID, "limit": 1, "sortDirection": "desc", "itemsView": "notLoaded"}, remaining, nil)
		if err != nil {
			return state, err
		}
		var result struct {
			Data []agentTurn `json:"data"`
		}
		if json.Unmarshal(raw, &result) == nil && len(result.Data) == 1 && result.Data[0].Status == "inProgress" {
			state.turnID = result.Data[0].ID
			state.CanSend = thread.Direct && state.turnID != ""
			state.CanStop = state.turnID != ""
		}
	}
	return state, nil
}

func (b *bridge) controlSubagent(reqID string, raw json.RawMessage) {
	var req agentControlRequest
	if json.Unmarshal(raw, &req) != nil || req.Session == "" || req.Session != b.SessionID() || req.ID == "" || req.ID == req.Session || b.Closing.Load() {
		b.ReplyControlError(reqID, errAgentControl.Error())
		return
	}
	go func() {
		a, err := b.agentControls(req)
		b.PostToLoop(func() {
			if err != nil {
				b.ReplyControlError(reqID, err.Error())
				return
			}
			b.dispatchAgentAction(reqID, a)
		})
	}()
}

func (b *bridge) dispatchAgentAction(reqID string, a agentAction) {
	if b.SessionID() != a.Session || b.Closing.Load() || b.activeTurn != nil && b.activeTurn.clearing {
		b.ReplyControlError(reqID, errAgentControl.Error())
		return
	}
	params := map[string]any{"threadId": a.ID}
	var method string
	switch {
	case a.Operation == "query":
		b.ReplyControlSuccess(reqID, a.SubagentControls)
		return
	case a.Operation == "stop" && a.CanStop:
		method = "turn/interrupt"
		params["turnId"] = a.turnID
	case a.Operation == "send" && a.CanSend && strings.TrimSpace(a.Text) != "":
		params["input"] = []map[string]any{{"type": "text", "text": a.Text, "text_elements": []any{}}}
		method = "turn/start"
		if a.turnID != "" {
			method = "turn/steer"
			params["expectedTurnId"] = a.turnID
		}
	default:
		b.ReplyControlError(reqID, errAgentControl.Error())
		return
	}
	// 应答按与通知相同的顺序排队，避免很快完成的子轮在结束后被误记成还在运行。
	go func() {
		_, _ = b.rpc.CallOrdered(method, params, func(result json.RawMessage, err error) {
			b.PostToLoop(func() { b.finishAgentAction(reqID, a, method, result, err) })
		})
	}()
}

func (b *bridge) finishAgentAction(reqID string, a agentAction, method string, result json.RawMessage, err error) {
	if err != nil {
		b.ReplyControlError(reqID, err.Error())
		return
	}
	if b.SessionID() != a.Session {
		b.ReplyControlError(reqID, errAgentControl.Error())
		return
	}
	if method == "turn/start" {
		var reply struct {
			Turn agentTurn `json:"turn"`
		}
		if json.Unmarshal(result, &reply) != nil || reply.Turn.ID == "" || (reply.Turn.Status != "completed" && reply.Turn.Status != "inProgress") {
			b.ReplyControlError(reqID, errAgentControl.Error())
			return
		}
		if reply.Turn.Status == "inProgress" {
			b.trackSubagentStarted(cmp.Or(a.CallID, a.ID), a.ID, a.name)
			b.activeTasks[a.ID].turnID = reply.Turn.ID
		}
	}
	b.ReplyControlSuccess(reqID, a.SubagentControls)
}

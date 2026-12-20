package codexbridge

import (
	"cmp"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

var errAgentControl = errors.New("subagent_control_unavailable")

type agentAction struct {
	req bridgeproto.SubagentControlRequest
	bridgeproto.SubagentControls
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

func (b *bridge) readAgentThread(req bridgeproto.SubagentControlRequest, deadline time.Time) (agentThread, error) {
	var child agentThread
	seen := map[string]bool{}
	for id := req.SubagentID; id != req.SessionID; {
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
		if id == req.SubagentID {
			child = result.Thread
		}
		id = result.Thread.Parent
	}
	if child.ID == "" {
		return agentThread{}, errAgentControl
	}
	return child, nil
}

func (b *bridge) agentControls(req bridgeproto.SubagentControlRequest) (agentAction, error) {
	deadline := time.Now().Add(10 * time.Second)
	thread, err := b.readAgentThread(req, deadline)
	state := agentAction{req: req}
	if err != nil {
		return state, err
	}
	state.Model, state.Effort = thread.Model, thread.Effort
	state.Status = thread.Status.Type
	state.name = cmp.Or(thread.Nickname, thread.Role)
	switch thread.Status.Type {
	case "idle":
		state.CanSend = thread.Direct
	case "active":
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return state, errAgentControl
		}
		raw, err := b.rpc.CallWithTimeout("thread/turns/list", map[string]any{"threadId": req.SubagentID, "limit": 1, "sortDirection": "desc", "itemsView": "notLoaded"}, remaining, nil)
		if err != nil {
			return state, err
		}
		var result struct {
			Data []agentTurn `json:"data"`
		}
		if json.Unmarshal(raw, &result) == nil && len(result.Data) == 1 && result.Data[0].Status == "inProgress" {
			state.turnID = result.Data[0].ID
			state.ActiveTurnID = state.turnID
			state.CanSend = thread.Direct && state.turnID != ""
			state.CanStop = state.turnID != ""
		}
	}
	return state, nil
}

func (b *bridge) controlSubagent(reqID string, req *bridgeproto.SubagentControlRequest) {
	if req == nil || req.SessionID == "" || req.SessionID != b.SessionID() || req.SubagentID == "" || req.SubagentID == req.SessionID || b.Closing.Load() {
		b.replyControlError(reqID, errAgentControl.Error())
		return
	}
	cp := *req
	go func() {
		a, err := b.agentControls(cp)
		b.PostToLoop(func() {
			if err != nil {
				b.replyControlError(reqID, err.Error())
				return
			}
			b.dispatchAgentAction(reqID, a)
		})
	}()
}

func (b *bridge) dispatchAgentAction(reqID string, a agentAction) {
	if b.SessionID() != a.req.SessionID || b.Closing.Load() || b.activeTurn != nil && b.activeTurn.clearing {
		b.replyControlError(reqID, errAgentControl.Error())
		return
	}
	params := map[string]any{"threadId": a.req.SubagentID}
	var method string
	switch {
	case a.req.Operation == bridgeproto.SubagentOpQuery:
		b.replyControlSuccess(reqID, a.SubagentControls)
		return
	case a.req.Operation == bridgeproto.SubagentOpStop && a.CanStop:
		method = "turn/interrupt"
		params["turnId"] = a.turnID
	case a.req.Operation == bridgeproto.SubagentOpSend && a.CanSend && strings.TrimSpace(a.req.Text) != "":
		params["input"] = []map[string]any{{"type": "text", "text": a.req.Text, "text_elements": []any{}}}
		method = "turn/start"
		if a.turnID != "" {
			method = "turn/steer"
			params["expectedTurnId"] = a.turnID
		}
	default:
		b.replyControlError(reqID, errAgentControl.Error())
		return
	}
	go func() {
		_, _ = b.rpc.CallOrdered(method, params, func(result json.RawMessage, err error) {
			b.PostToLoop(func() { b.finishAgentAction(reqID, a, method, result, err) })
		})
	}()
}

func (b *bridge) finishAgentAction(reqID string, a agentAction, method string, result json.RawMessage, err error) {
	if err != nil {
		b.replyControlError(reqID, err.Error())
		return
	}
	if b.SessionID() != a.req.SessionID {
		b.replyControlError(reqID, errAgentControl.Error())
		return
	}
	if method == "turn/start" {
		var reply struct {
			Turn agentTurn `json:"turn"`
		}
		if json.Unmarshal(result, &reply) != nil || reply.Turn.ID == "" || (reply.Turn.Status != "completed" && reply.Turn.Status != "inProgress") {
			b.replyControlError(reqID, errAgentControl.Error())
			return
		}
		if reply.Turn.Status == "inProgress" {
			b.trackSubagentStarted(cmp.Or(a.req.ToolUseID, a.req.SubagentID), a.req.SubagentID, a.name)
			b.activeTasks[a.req.SubagentID].turnID = reply.Turn.ID
		}
	}
	b.replyControlSuccess(reqID, a.SubagentControls)
}

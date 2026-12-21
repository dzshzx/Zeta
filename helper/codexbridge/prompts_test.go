package codexbridge

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestHandlePermissionResponseDenyOverridesAllowOptionID(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})

	cases := []struct {
		name     string
		method   string
		toolName string
		optionID string
		scope    string
	}{
		{
			name:     "command_deny_with_accept",
			method:   "item/commandExecution/requestApproval",
			toolName: "exec_command",
			optionID: "accept",
		},
		{
			name:     "command_deny_with_acceptForSession",
			method:   "item/commandExecution/requestApproval",
			toolName: "exec_command",
			optionID: "acceptForSession",
			scope:    "session",
		},
		{
			name:     "fileChange_deny_with_accept",
			method:   "item/fileChange/requestApproval",
			toolName: "file_change",
			optionID: "accept",
		},
		{
			name:     "fileChange_deny_with_acceptForSession",
			method:   "item/fileChange/requestApproval",
			toolName: "file_change",
			optionID: "acceptForSession",
			scope:    "always",
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			itemID := fmt.Sprintf("item-deny-override-%d", i)
			rpcID := fmt.Sprintf("rpc-deny-override-%d", i)
			params := map[string]any{
				"threadId": "thr-1",
				"turnId":   "t-1",
				"itemId":   itemID,
			}
			if tc.toolName == "exec_command" {
				params["command"] = "echo test"
			}

			replyCh := make(chan bridgekit.RPCMessage, 1)
			go func() {
				replyCh <- h.srv.request(rpcID, tc.method, params)
			}()
			ev := h.waitBus(func(ev busEvent) bool {
				req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
				return ok && req.ToolCallID == itemID
			})
			req := ev.Body.(bridgeproto.PermissionRequestBody)

			h.sendPermissionResp(bridgeproto.PermissionResponseBody{
				RequestID: req.RequestID,
				Outcome:   "selected",
				OptionID:  tc.optionID,
				Behavior:  "deny",
				Scope:     tc.scope,
			})

			reply := <-replyCh
			var res map[string]any
			if err := json.Unmarshal(reply.Result, &res); err != nil {
				t.Fatalf("unmarshal reply failed: %v; raw=%s", err, string(reply.Result))
			}
			if res["decision"] != "decline" {
				t.Fatalf("expected decision=decline for %s, got %s", tc.name, string(reply.Result))
			}
		})
	}

	t.Run("permissions_deny_with_acceptForSession", func(t *testing.T) {
		replyCh := make(chan bridgekit.RPCMessage, 1)
		go func() {
			replyCh <- h.srv.request("rpc-perm-deny-override", "item/permissions/requestApproval", map[string]any{
				"threadId":    "thr-1",
				"turnId":      "t-1",
				"itemId":      "item-perm-deny-override",
				"permissions": map[string]any{"network": true},
			})
		}()
		ev := h.waitBus(func(ev busEvent) bool {
			req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
			return ok && req.ToolCallID == "item-perm-deny-override"
		})
		req := ev.Body.(bridgeproto.PermissionRequestBody)

		h.sendPermissionResp(bridgeproto.PermissionResponseBody{
			RequestID: req.RequestID,
			Outcome:   "selected",
			OptionID:  "acceptForSession",
			Behavior:  "deny",
			Scope:     "session",
		})

		reply := <-replyCh
		var res struct {
			Permissions map[string]any `json:"permissions"`
			Scope       string         `json:"scope"`
		}
		if err := json.Unmarshal(reply.Result, &res); err != nil {
			t.Fatalf("unmarshal permissions reply failed: %v; raw=%s", err, string(reply.Result))
		}
		if len(res.Permissions) != 0 || res.Scope != "" {
			t.Fatalf("expected empty permissions and no scope, got %s", string(reply.Result))
		}
	})
}

func TestReplyUserInputDenyWithSelectedReturnsEmptyAnswers(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	replyCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		replyCh <- h.srv.request("rpc-ui-deny", "item/tool/requestUserInput", map[string]any{
			"threadId": "thr-1",
			"turnId":   "t-1",
			"itemId":   "item-ui-deny",
			"questions": []map[string]any{{
				"id":       "q1",
				"question": "Continue?",
			}},
		})
	}()
	ev := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok && req.ToolCallID == "item-ui-deny"
	})
	req := ev.Body.(bridgeproto.PermissionRequestBody)

	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID:    req.RequestID,
		Behavior:     "deny",
		Outcome:      "selected",
		UpdatedInput: json.RawMessage(`{"answers":{"q1":"yes"}}`),
	})

	reply := <-replyCh
	var res struct {
		Answers map[string]any `json:"answers"`
	}
	if err := json.Unmarshal(reply.Result, &res); err != nil {
		t.Fatalf("unmarshal reply failed: %v; raw=%s", err, string(reply.Result))
	}
	if len(res.Answers) != 0 {
		t.Fatalf("Behavior=deny 且 Outcome=selected 不应提交答案，got %s", string(reply.Result))
	}
}

func TestAnsweredPromptsEmitPromptCancel(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})

	// 1. userInput 提问
	uiReply := make(chan bridgekit.RPCMessage, 1)
	go func() {
		uiReply <- h.srv.request("rpc-ui-cancel", "item/tool/requestUserInput", map[string]any{
			"threadId":  "thr-1",
			"turnId":    "t-1",
			"itemId":    "item-ui-cancel",
			"questions": []map[string]any{{"id": "q1", "question": "Continue?"}},
		})
	}()
	uiReq := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok && req.ToolCallID == "item-ui-cancel"
	}).Body.(bridgeproto.PermissionRequestBody)
	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID:    uiReq.RequestID,
		Outcome:      "selected",
		Behavior:     "allow",
		UpdatedInput: json.RawMessage(`{"answers":{"q1":"yes"}}`),
	})
	<-uiReply
	h.waitBus(func(ev busEvent) bool {
		c, ok := ev.Body.(bridgeproto.PromptCancelBody)
		return ok && c.RequestID == uiReq.RequestID
	})

	// 2. command 审批
	cmdReply := make(chan bridgekit.RPCMessage, 1)
	go func() {
		cmdReply <- h.srv.request("rpc-cmd-cancel", "item/commandExecution/requestApproval", map[string]any{
			"threadId": "thr-1",
			"turnId":   "t-1",
			"itemId":   "item-cmd-cancel",
			"command":  "sleep 30",
		})
	}()
	cmdReq := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok && req.ToolCallID == "item-cmd-cancel"
	}).Body.(bridgeproto.PermissionRequestBody)
	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID: cmdReq.RequestID,
		Outcome:   "selected",
		OptionID:  "accept",
		Behavior:  "allow",
	})
	<-cmdReply
	h.waitBus(func(ev busEvent) bool {
		c, ok := ev.Body.(bridgeproto.PromptCancelBody)
		return ok && c.RequestID == cmdReq.RequestID
	})

	// 3. MCP elicitation
	elReply := make(chan bridgekit.RPCMessage, 1)
	go func() {
		elReply <- h.srv.request("rpc-el-cancel", "mcpServer/elicitation/request", map[string]any{
			"serverName": "srv",
			"message":    "Need confirm",
			"mode":       "form",
		})
	}()
	elReq := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.ElicitationRequestBody)
		return ok && req.ServerName == "srv"
	}).Body.(bridgeproto.ElicitationRequestBody)
	h.sendElicitationResp(bridgeproto.ElicitationResponseBody{
		RequestID: elReq.RequestID,
		Action:    "accept",
		Content:   json.RawMessage(`{"ok":true}`),
	})
	<-elReply
	h.waitBus(func(ev busEvent) bool {
		c, ok := ev.Body.(bridgeproto.PromptCancelBody)
		return ok && c.RequestID == elReq.RequestID
	})
}

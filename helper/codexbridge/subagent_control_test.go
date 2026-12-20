package codexbridge

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestAgentThreadControls(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		op           bridgeproto.SubagentControlOp
		direct       bool
		parent       string
		want         string
	}{
		{"追问空闲线程", "idle", bridgeproto.SubagentOpSend, true, "thr-1", "turn/start"},
		{"插话到孙线程", "active", bridgeproto.SubagentOpSend, true, "middle", "turn/steer"},
		{"原生限制直发", "active", bridgeproto.SubagentOpSend, false, "thr-1", ""},
		{"不能唤醒受限代理", "idle", bridgeproto.SubagentOpSend, false, "thr-1", ""},
		{"原生允许停止", "active", bridgeproto.SubagentOpStop, false, "thr-1", "turn/interrupt"},
		{"不恢复历史", "notLoaded", bridgeproto.SubagentOpSend, true, "thr-1", ""},
		{"不是后代", "active", bridgeproto.SubagentOpStop, true, "elsewhere", ""},
		{"循环归属", "active", bridgeproto.SubagentOpSend, true, "child", ""},
		{"空闲不发中断", "idle", bridgeproto.SubagentOpStop, true, "thr-1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness(t, RunOptions{})
			h.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlInitialize})
			h.srv.on("thread/read", func(id, raw json.RawMessage) {
				var p struct {
					ThreadID     string `json:"threadId"`
					IncludeTurns bool   `json:"includeTurns"`
				}
				if json.Unmarshal(raw, &p) != nil || p.IncludeTurns || p.ThreadID == "thr-1" {
					t.Errorf("读取线程 %s", raw)
				}
				parent := map[string]string{"child": tc.parent, "middle": "thr-1"}[p.ThreadID]
				h.srv.reply(id, map[string]any{"thread": map[string]any{"id": p.ThreadID, "parentThreadId": parent, "status": map[string]string{"type": tc.status}, "canAcceptDirectInput": tc.direct, "model": "demo", "reasoningEffort": "high"}})
			})
			h.srv.on("thread/turns/list", func(id, raw json.RawMessage) {
				var p map[string]any
				if json.Unmarshal(raw, &p) != nil || p["threadId"] != "child" || p["limit"] != float64(1) || p["itemsView"] != "notLoaded" {
					t.Errorf("查询轮次 %s", raw)
				}
				h.srv.reply(id, map[string]any{"data": []agentTurn{{ID: "t1", Status: "inProgress"}}})
			})
			for _, method := range []string{"turn/start", "turn/steer", "turn/interrupt"} {
				h.srv.on(method, func(id, raw json.RawMessage) {
					if method != tc.want {
						t.Errorf("意外操作 %s", method)
					}
					var got map[string]any
					want := map[string]any{"threadId": "child"}
					if method == "turn/interrupt" {
						want["turnId"] = "t1"
					} else {
						want["input"] = []any{map[string]any{"type": "text", "text": "hello", "text_elements": []any{}}}
						if method == "turn/steer" {
							want["expectedTurnId"] = "t1"
						}
					}
					if json.Unmarshal(raw, &got) != nil || !reflect.DeepEqual(got, want) {
						t.Errorf("参数 %s", raw)
					}
					h.srv.reply(id, map[string]any{"turn": agentTurn{ID: "next", Status: "inProgress"}})
				})
			}
			got := h.controlReq(bridgeproto.ControlRequestBody{
				Action: bridgeproto.ControlSubagentControl,
				Subagent: &bridgeproto.SubagentControlRequest{
					Operation:  tc.op,
					SubagentID: "child",
					SessionID:  "thr-1",
					Text:       "hello",
				},
			})
			if got.OK != (tc.want != "") {
				t.Fatalf("操作应答 %+v", got)
			}
			if tc.want == "turn/start" {
				h.notifyRaw("turn/completed", `{"threadId":"child","turn":{"id":"old","status":"interrupted"}}`)
				h.b.RunOnLoop(func() {
					if h.b.activeTasks["child"] == nil || h.b.activeTurn != nil || h.b.SessionID() != "thr-1" {
						t.Error("子代理被旧轮次结束或污染了主会话")
					}
				})
				h.notifyRaw("turn/completed", `{"threadId":"child","turn":{"id":"next","status":"completed"}}`)
				h.waitBus(func(ev busEvent) bool {
					tc, ok := ev.Body.(bridgeproto.TaskCompletedBody)
					return ok && tc.TaskID == "child" && tc.Status == "completed"
				})
			}
		})
	}
}

func TestChildPermissionRemainsIndependent(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlInitialize})
	h.b.RunOnLoop(func() {
		h.b.handleServerRequest(json.RawMessage("7"), "item/fileChange/requestApproval", json.RawMessage(`{"threadId":"child","turnId":"child-turn","itemId":"edit"}`))
		h.b.handleServerRequest(json.RawMessage("8"), "item/commandExecution/requestApproval", json.RawMessage(`{"threadId":"thr-1","turnId":"main-turn","itemId":"exec"}`))
		h.b.handleServerRequest(json.RawMessage("9"), "item/commandExecution/requestApproval", json.RawMessage(`{"threadId":"sibling","turnId":"sibling-turn","itemId":"exec-other"}`))
		all := h.b.prompts.Pending()
		if len(all) != 3 || all[0].Data.agentID != "child" {
			t.Errorf("主线程权限覆盖了子线程或吞了请求：%d", len(all))
		}
		h.b.onSubagentTurnCompleted("child", json.RawMessage(`{"turn":{"id":"child-turn","status":"interrupted"}}`))
		if len(h.b.prompts.Pending()) != 2 {
			t.Error("停止时未隔离审批")
		}
		h.b.cancelAgentPrompts("", "")
		if pending := h.b.prompts.Pending(); len(pending) != 1 || pending[0].Data.agentID != "sibling" {
			t.Error("主线程停止时撤掉了其他子线程的审批")
		}
	})
}

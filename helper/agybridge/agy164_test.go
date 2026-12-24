package agybridge

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
)

func askQuestionElicitSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"q1": map[string]any{
				"type":  "string",
				"title": "Proceed with deployment?",
				"oneOf": []map[string]any{
					{"const": "opt_yes", "title": "Yes"},
					{"const": "opt_no", "title": "No"},
				},
			},
			"q1_other": map[string]any{"type": "string"},
		},
	}
}

func TestChildSessionAskQuestionPermissionThenElicitation(t *testing.T) {
	const subID = "11111111-2222-3333-4444-555555555555"
	const callID = subID + ":call-ask-1"

	h := startInProcBridge(t, testQueueSID)
	h.sendStdin(busUserText("u-child-ask", "run subagent"))
	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	// 预先登记子代理标签，便于验证 child session elicitation 携带 AgentLabel。
	h.b.RunOnLoop(func() {
		if h.b.activeTasks == nil {
			h.b.activeTasks = map[string]*bgTask{}
		}
		h.b.activeTasks[subID] = &bgTask{id: subID, taskType: "local_agent", description: "Deploy Worker"}
	})

	// 1. 子代理的 ask_question 步骤先触发 PreToolUse 权限审批。
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": 601, "method": "session/request_permission",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"toolCall": map[string]any{
				"toolCallId": callID,
				"name":       "ask_question",
				"title":      "Allow ask_question",
				"kind":       "other",
				"rawInput":   map[string]any{"questions": []any{}},
			},
			"options": []map[string]any{
				{"optionId": "opt-allow", "name": "Allow once", "kind": "allow_once"},
				{"optionId": "opt-reject", "name": "Reject", "kind": "reject_once"},
			},
		},
	})
	p1 := h.waitOut("child ask_question permission", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindPermissionRequest })
	p1Body := busEvPayload(p1)
	if p1Body["agent_id"] != subID || p1Body["agent_label"] != "Deploy Worker" {
		t.Fatalf("第 1 步 permission 缺少子代理归属：%v", p1Body)
	}
	reqID1, _ := p1Body["request_id"].(string)
	h.sendStdin(allowResponseLine(reqID1))
	r1 := h.waitACP("reply 601", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "601" })
	if !strings.Contains(string(r1.Result), `"opt-allow"`) {
		t.Fatalf("permission reply = %s", string(r1.Result))
	}

	// 2. 批准后同一步发来 child session 的 ask_question elicitation/create（带 toolCallId 与 _meta）。
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": 602, "method": "elicitation/create",
		"params": map[string]any{
			"sessionId":       testQueueSID,
			"toolCallId":      callID,
			"serverName":      "Antigravity",
			"message":         "Please answer",
			"mode":            "form",
			"requestedSchema": askQuestionElicitSchema(),
			"_meta":           map[string]any{"source": "ask_question"},
		},
	})
	p2 := h.waitOut("child ask_question elicitation", func(ev map[string]any) bool {
		if busEvKind(ev) != bridgeproto.KindPermissionRequest {
			return false
		}
		return busEvPayload(ev)["request_id"] != reqID1
	})
	p2Body := busEvPayload(p2)
	if p2Body["tool_name"] != "ask_question" {
		t.Fatalf("tool_name = %v, want ask_question", p2Body["tool_name"])
	}
	if p2Body["tool_call_id"] != callID {
		t.Fatalf("ask_question 应保留 tool_call_id=%q，实际=%v", callID, p2Body["tool_call_id"])
	}
	if p2Body["agent_id"] != subID {
		t.Fatalf("child session ask_question 应保留 agent_id=%q，实际=%v", subID, p2Body["agent_id"])
	}
	if p2Body["agent_label"] != "Deploy Worker" {
		t.Fatalf("child session ask_question 应保留 agent_label=%q，实际=%v", "Deploy Worker", p2Body["agent_label"])
	}
	if p2["prompt_agent_id"] != subID {
		t.Fatalf("总线帧头 prompt_agent_id=%v，期望 %q", p2["prompt_agent_id"], subID)
	}
	if p2["tool_call_id"] != callID {
		t.Fatalf("总线帧头 tool_call_id=%v，期望 %q", p2["tool_call_id"], callID)
	}

	// 3. 主协调者本轮结束（仅清理 agentID=="" 的主会话 prompt），不得误清子代理挂起中的 ask_question！
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("turn_result", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindTurnResult })

	reqID2, _ := p2Body["request_id"].(string)
	ansLine, err := bridgeproto.EncodeFrame(
		bridgeproto.Header{Harness: bridgeproto.HarnessAgy, Direction: bridgeproto.DirIn},
		bridgeproto.PermissionResponseBody{
			RequestID:    reqID2,
			Behavior:     "allow",
			UpdatedInput: json.RawMessage(`{"answers":{"Proceed with deployment?":"Yes"}}`),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	h.sendStdin(json.RawMessage(ansLine))
	r2 := h.waitACP("reply 602", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "602" })
	if !strings.Contains(string(r2.Result), `"opt_yes"`) {
		t.Fatalf("主轮结束后子代理 ask_question 应仍可正常应答，实际 reply = %s", string(r2.Result))
	}
}

func TestAskQuestionElicitationSupersedesStaleSameToolCallIDPrompt(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.SetSessionID(testQueueSID)
	b.curStream = b.newTurnStream()

	// 同一步的旧权限弹窗未在 Zeta 端回答，同时另一个并发工具的权限弹窗也在等待。
	b.onPermissionRequest(json.RawMessage(`701`), json.RawMessage(`{
		"sessionId":"`+testQueueSID+`",
		"toolCall":{"toolCallId":"tc-ask-1","name":"ask_question","title":"PreToolUse check"},
		"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"}]
	}`))
	b.onPermissionRequest(json.RawMessage(`702`), json.RawMessage(`{
		"sessionId":"`+testQueueSID+`",
		"toolCall":{"toolCallId":"tc-other-2","name":"run_command","title":"Other parallel tool"},
		"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"}]
	}`))

	initial := decodeBusFrames(t, &out)
	if len(initial) != 2 {
		t.Fatalf("期望初始 2 条 permission_request，实际 %d", len(initial))
	}
	staleReqID := initial[0].body.(bridgeproto.PermissionRequestBody).RequestID
	otherReqID := initial[1].body.(bridgeproto.PermissionRequestBody).RequestID
	out.Reset()
	acpOut.Reset()

	// 1.6.4 当 ask_question 问答到达同 toolCallId 时，应主动清理同 toolCallId 的旧 prompt 且不波及其他并发工具。
	elicitRaw, _ := json.Marshal(map[string]any{
		"sessionId":       testQueueSID,
		"toolCallId":      "tc-ask-1",
		"serverName":      "Antigravity",
		"message":         "Choose an option",
		"mode":            "form",
		"requestedSchema": askQuestionElicitSchema(),
	})
	b.onElicitationRequest(json.RawMessage(`703`), elicitRaw)

	frames := decodeBusFrames(t, &out)
	var sawCancelStale, sawCancelOther, sawAsk bool
	var askReqID string
	for _, f := range frames {
		switch body := f.body.(type) {
		case bridgeproto.PromptCancelBody:
			if body.RequestID == staleReqID {
				sawCancelStale = true
			}
			if body.RequestID == otherReqID {
				sawCancelOther = true
			}
		case bridgeproto.PermissionRequestBody:
			if body.ToolName == "ask_question" && body.ToolCallID == "tc-ask-1" {
				sawAsk = true
				askReqID = body.RequestID
			}
		}
	}
	if !sawCancelStale {
		t.Fatalf("收到同 toolCallId 的 ask_question 时未清理更早挂起的 prompt %q，实际帧：%#v", staleReqID, frames)
	}
	if sawCancelOther {
		t.Fatalf("不得误清理其他并发工具的 prompt %q", otherReqID)
	}
	if !sawAsk || askReqID == "" {
		t.Fatalf("未发出新的 ask_question 请求：%#v", frames)
	}
	if acpOut.Len() != 0 {
		t.Fatalf("清理服务端已替代的旧 prompt 不应伪造 ACP 拒绝应答：%s", acpOut.String())
	}
	if _, ok := b.prompts.Take(otherReqID); !ok {
		t.Fatalf("其他并发工具 prompt %q 应仍在等待表里", otherReqID)
	}

	// 验证 host.Tracker 也能按 tool_call_id 准确收起 ask_question 等待项。
	var tr host.Tracker
	tr.Observe(b.encodeBusFrame(bridgeproto.Header{}, bridgeproto.PermissionRequestBody{
		RequestID:  askReqID,
		ToolCallID: "tc-ask-1",
		ToolName:   "ask_question",
		NoClarify:  true,
		Input:      json.RawMessage(`{"questions":[]}`),
	}))
	if got := len(tr.Snapshot("k", host.Meta{}, 0).Pending); got != 1 {
		t.Fatalf("tracker waiting = %d, want 1", got)
	}
	tr.Observe(b.encodeBusFrame(bridgeproto.Header{}, bridgeproto.ToolResultBody{
		ToolCallID: "tc-ask-1",
		Content:    []bridgeproto.ToolContentBlock{{Type: "text", Text: "answered"}},
	}))
	if got := len(tr.Snapshot("k", host.Meta{}, 0).Pending); got != 0 {
		t.Fatalf("tool_result 到达后 tracker 应按 tool_call_id 清掉 ask_question 等待项，剩余 %d", got)
	}
}

func TestChildSessionGenericElicitationCarriesAgentScope(t *testing.T) {
	const subID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.SetSessionID(testQueueSID)
	b.activeTasks = map[string]*bgTask{
		subID: {id: subID, taskType: "local_agent", description: "MCP Helper"},
	}

	b.onElicitationRequest(json.RawMessage(`801`), json.RawMessage(`{
		"sessionId":"`+testQueueSID+`",
		"toolCallId":"`+subID+`:call-mcp-1",
		"serverName":"deploy-mcp",
		"message":"Confirm tag",
		"mode":"form",
		"requestedSchema":{"type":"object","properties":{"tag":{"type":"string"}}},
		"_meta":{"agentId":"`+subID+`","origin":"hook"}
	}`))

	frames := decodeBusFrames(t, &out)
	if len(frames) != 1 {
		t.Fatalf("期望 1 条 elicitation_request，实际 %d", len(frames))
	}
	body, ok := frames[0].body.(bridgeproto.ElicitationRequestBody)
	if !ok {
		t.Fatalf("期望 ElicitationRequestBody，实际 %T", frames[0].body)
	}
	if body.AgentID != subID || body.AgentLabel != "MCP Helper" {
		t.Fatalf("子代理 elicitation 缺少归属：agentID=%q agentLabel=%q", body.AgentID, body.AgentLabel)
	}
	if frames[0].frame.PromptAgentID != subID {
		t.Fatalf("帧头 PromptAgentID=%q，期望 %q", frames[0].frame.PromptAgentID, subID)
	}
	if !strings.Contains(string(body.Meta), `"origin":"hook"`) {
		t.Fatalf("elicitation 未透传 _meta：%s", string(body.Meta))
	}

	// cancelPendingPrompts(false) 仅清理主会话，子代理 elicitation 应保留。
	b.cancelPendingPrompts(false)
	if acpOut.Len() != 0 {
		t.Fatalf("主轮清理不应撤回子代理 elicitation：%s", acpOut.String())
	}
}

func TestElicitationSessionIDFallbackAndMainSessionNotMisclassified(t *testing.T) {
	const childSID = "22222222-3333-4444-5555-666666666666"
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.SetSessionID(testQueueSID)

	// 1. sessionId == 主会话 ID 时，agentID 必须为空。
	b.onElicitationRequest(json.RawMessage(`901`), json.RawMessage(`{
		"sessionId":"`+testQueueSID+`",
		"serverName":"srv",
		"message":"main prompt",
		"mode":"form",
		"requestedSchema":{"type":"object","properties":{"x":{"type":"string"}}}
	}`))
	// 2. sessionId 为独立子会话 UUID 且无 toolCallId/_meta 时，回退识别为 child agentID。
	b.onElicitationRequest(json.RawMessage(`902`), json.RawMessage(`{
		"sessionId":"`+childSID+`",
		"serverName":"srv",
		"message":"child prompt",
		"mode":"form",
		"requestedSchema":{"type":"object","properties":{"x":{"type":"string"}}}
	}`))

	frames := decodeBusFrames(t, &out)
	if len(frames) != 2 {
		t.Fatalf("期望 2 条 elicitation_request，实际 %d", len(frames))
	}
	mainBody := frames[0].body.(bridgeproto.ElicitationRequestBody)
	childBody := frames[1].body.(bridgeproto.ElicitationRequestBody)
	if mainBody.AgentID != "" {
		t.Fatalf("主会话 sessionId 不得误判为子代理：%q", mainBody.AgentID)
	}
	if childBody.AgentID != childSID {
		t.Fatalf("子会话 sessionId 回退失败：got %q, want %q", childBody.AgentID, childSID)
	}
}

func TestRefusalCancelsPendingStepSteers(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.SetSessionID(testQueueSID)
	turn := &turnState{sid: testQueueSID, stream: b.newTurnStream()}
	b.curStream = turn.stream
	b.activeTurn = turn
	b.pendingStepSteers = []queuedPrompt{{PromptMeta: bridgekit.PromptMeta{UUID: "steer-after-refusal"}, text: "follow up"}}

	b.settlePromptReplyLocked(turn, acpPromptResult{StopReason: bridgeproto.StopReasonRefusal}, nil)

	if len(b.pendingStepSteers) != 0 {
		t.Fatalf("refusal 后 pendingStepSteers 应被清空，剩余 %d", len(b.pendingStepSteers))
	}
	var sawCancelled bool
	for _, f := range decodeBusFrames(t, &out) {
		if cl, ok := f.body.(bridgeproto.CommandLifecycleBody); ok && cl.CommandUUID == "steer-after-refusal" && cl.State == bridgeproto.LifecycleCancelled {
			sawCancelled = true
		}
	}
	if !sawCancelled {
		t.Fatalf("refusal 应取消待发 step-steer 并发出 cancelled 生命周期帧，实际：%s", out.String())
	}
}

func TestAskQuestionSupersedeIsolatedByAgentScope(t *testing.T) {
	const childSID = "33333333-4444-5555-6666-777777777777"
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.SetSessionID(testQueueSID)
	b.curStream = b.newTurnStream()

	// 主会话与子会话同时持有相同裸 toolCallId，子会话通过 sessionId 标识归属。
	b.onPermissionRequest(json.RawMessage(`951`), json.RawMessage(`{
		"sessionId":"`+testQueueSID+`",
		"toolCall":{"toolCallId":"bare-call-1","name":"run_command","title":"Main prompt"},
		"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"}]
	}`))
	b.onPermissionRequest(json.RawMessage(`952`), json.RawMessage(`{
		"sessionId":"`+childSID+`",
		"toolCall":{"toolCallId":"bare-call-1","name":"ask_question","title":"Child prompt"},
		"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"}]
	}`))

	initial := decodeBusFrames(t, &out)
	if len(initial) != 2 {
		t.Fatalf("期望 2 条初始 permission_request，实际 %d", len(initial))
	}
	mainBody := initial[0].body.(bridgeproto.PermissionRequestBody)
	childBody := initial[1].body.(bridgeproto.PermissionRequestBody)
	if mainBody.AgentID != "" || childBody.AgentID != childSID {
		t.Fatalf("作用域解析不符：main=%q child=%q", mainBody.AgentID, childBody.AgentID)
	}
	out.Reset()

	// 子会话的 ask_question 到达后，只能清理子会话自己的旧 prompt，绝不能清理主会话的同名裸 toolCallId。
	elicitRaw, _ := json.Marshal(map[string]any{
		"sessionId":       childSID,
		"toolCallId":      "bare-call-1",
		"serverName":      "Antigravity",
		"message":         "Child question",
		"mode":            "form",
		"requestedSchema": askQuestionElicitSchema(),
	})
	b.onElicitationRequest(json.RawMessage(`953`), elicitRaw)

	var canceledChild, canceledMain bool
	for _, f := range decodeBusFrames(t, &out) {
		if c, ok := f.body.(bridgeproto.PromptCancelBody); ok {
			if c.RequestID == childBody.RequestID {
				canceledChild = true
			}
			if c.RequestID == mainBody.RequestID {
				canceledMain = true
			}
		}
	}
	if !canceledChild {
		t.Fatalf("未清理同作用域子会话旧 prompt %q", childBody.RequestID)
	}
	if canceledMain {
		t.Fatalf("不得跨作用域误清主会话同名裸 toolCallId 的 prompt %q", mainBody.RequestID)
	}
	if _, ok := b.prompts.Take(mainBody.RequestID); !ok {
		t.Fatalf("主会话 prompt %q 应仍在等待表中", mainBody.RequestID)
	}
}

func TestAskQuestionSupersedeMixedPrefixAndBareChildToolCallID(t *testing.T) {
	const childSID = "44444444-5555-6666-7777-888888888888"
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.SetSessionID(testQueueSID)
	b.curStream = b.newTurnStream()

	// 第 1 步 permission 携带 "<childSID>:call-ask-mix"，第 2 步 elicitation 携带 sessionId=childSID + 裸 "call-ask-mix"。
	b.onPermissionRequest(json.RawMessage(`961`), json.RawMessage(`{
		"sessionId":"`+testQueueSID+`",
		"toolCall":{"toolCallId":"`+childSID+`:call-ask-mix","name":"ask_question","title":"PreToolUse check"},
		"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"}]
	}`))
	initial := decodeBusFrames(t, &out)
	permReqID := initial[0].body.(bridgeproto.PermissionRequestBody).RequestID
	out.Reset()

	elicitRaw, _ := json.Marshal(map[string]any{
		"sessionId":       childSID,
		"toolCallId":      "call-ask-mix",
		"serverName":      "Antigravity",
		"message":         "Choose",
		"mode":            "form",
		"requestedSchema": askQuestionElicitSchema(),
	})
	b.onElicitationRequest(json.RawMessage(`962`), elicitRaw)

	var canceled bool
	for _, f := range decodeBusFrames(t, &out) {
		if c, ok := f.body.(bridgeproto.PromptCancelBody); ok && c.RequestID == permReqID {
			canceled = true
		}
	}
	if !canceled {
		t.Fatalf("混用前缀/裸 ID 时应按作用域归一并清理旧 prompt %q", permReqID)
	}
}

func TestChildBareToolCallIDDoesNotCollideWithMainCurStreamTools(t *testing.T) {
	const childSID = "55555555-6666-7777-8888-999999999999"
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.SetSessionID(testQueueSID)
	b.curStream = b.newTurnStream()

	// 主会话登记裸 toolCallId = "bare-call-1"。
	b.handleACPNotify("session/update", json.RawMessage(`{
		"sessionId":"`+testQueueSID+`",
		"update":{"sessionUpdate":"tool_call","toolCallId":"bare-call-1","name":"run_command","status":"in_progress","rawInput":{"CommandLine":"echo main"}}
	}`))
	// 子会话经 sessionId 路由同名裸 toolCallId = "bare-call-1"。
	b.handleACPNotify("session/update", json.RawMessage(`{
		"sessionId":"`+childSID+`",
		"update":{"sessionUpdate":"tool_call","toolCallId":"bare-call-1","name":"ask_question","status":"in_progress","rawInput":{"questions":[]}}
	}`))
	out.Reset()

	// 子会话发来同名裸 toolCallId 的 permission，不应篡改主会话 curStream.tools["bare-call-1"]。
	b.onPermissionRequest(json.RawMessage(`971`), json.RawMessage(`{
		"sessionId":"`+childSID+`",
		"toolCall":{"toolCallId":"bare-call-1","name":"ask_question","title":"Child ask"},
		"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"}]
	}`))
	if got := b.curStream.tools["bare-call-1"].name; got != "run_command" {
		t.Fatalf("子会话权限帧污染了主会话工具：name=%q, want run_command", got)
	}
	var childPerm bridgeproto.PermissionRequestBody
	for _, f := range decodeBusFrames(t, &out) {
		if p, ok := f.body.(bridgeproto.PermissionRequestBody); ok {
			childPerm = p
		}
		if u, ok := f.body.(bridgeproto.ToolUpdateBody); ok && f.frame.ParentAgentID == "" {
			t.Fatalf("子会话权限帧不应向主会话发出 ToolUpdateBody：%+v", u)
		}
	}
	if childPerm.AgentID != childSID || childPerm.ToolName != "ask_question" {
		t.Fatalf("子会话权限帧内容异常：%+v", childPerm)
	}

	// 验证 host.Tracker：主会话完成同名裸 toolCallId 时，不得误删子会话仍在等待的 ask_question。
	var tr host.Tracker
	tr.Observe(b.encodeBusFrame(bridgeproto.Header{}, childPerm))
	tr.Observe(b.encodeBusFrame(bridgeproto.Header{}, bridgeproto.ToolResultBody{
		ToolCallID: "bare-call-1",
		Content:    []bridgeproto.ToolContentBlock{{Type: "text", Text: "main done"}},
	}))
	if got := len(tr.Snapshot("k", host.Meta{}, 0).Pending); got != 1 {
		t.Fatalf("主会话同名裸 tool_result 不得清掉子会话待确认项，剩余 %d", got)
	}
	// 子会话自己的 tool_result（带 ParentAgentID=childSID）到达后应精确清掉。
	tr.Observe(b.encodeBusFrame(bridgeproto.Header{ParentAgentID: childSID}, bridgeproto.ToolResultBody{
		ToolCallID: "bare-call-1",
		Content:    []bridgeproto.ToolContentBlock{{Type: "text", Text: "child done"}},
	}))
	if got := len(tr.Snapshot("k", host.Meta{}, 0).Pending); got != 0 {
		t.Fatalf("子会话同名 tool_result 应精确清掉子会话待确认项，剩余 %d", got)
	}
}

func TestSteeredRefusalStillHandsOffStepInjectToActiveTurn(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.SetSessionID(testQueueSID)
	ts := b.newTurnStream()
	b.curStream = ts
	p1 := &turnState{sid: testQueueSID, stream: ts, steered: true}
	p2 := &turnState{sid: testQueueSID, stream: ts}
	b.activeTurn = p2
	b.pendingStepSteers = []queuedPrompt{{PromptMeta: bridgekit.PromptMeta{UUID: "steer-p2"}, text: "next"}}

	// P1 已被插话接管且以 refusal 结束，并发在途的 P2 仍正常运行时，应完成交接（置位 stepInjectHandedOff / 刷出 started）。
	b.settlePromptReplyLocked(p1, acpPromptResult{StopReason: bridgeproto.StopReasonRefusal}, nil)

	var sawStarted bool
	for _, f := range decodeBusFrames(t, &out) {
		if cl, ok := f.body.(bridgeproto.CommandLifecycleBody); ok && cl.CommandUUID == "steer-p2" && cl.State == bridgeproto.LifecycleStarted {
			sawStarted = true
		}
	}
	if !sawStarted {
		t.Fatalf("steered P1 refusal 后应正常向在途 P2 交接并刷出 started，实际：%s", out.String())
	}
}

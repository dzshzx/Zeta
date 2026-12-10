package agybridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
)

const testQueueSID = "11111111-1111-1111-1111-111111111111"

// inProcBridge 把真实的 Runtime（双队列、readStdin）与 bridgekit.Client 接到内存管道上，
// 供测试精确控制入站消息、ACP 通知/请求与慢 RPC 放行时机，不依赖 sleep 或假 bash 脚本。
type inProcBridge struct {
	t            *testing.T
	b            *bridge
	stdinW       *io.PipeWriter
	outW         *io.PipeWriter
	outCh        chan map[string]any
	acpInCh      chan bridgekit.RPCMessage
	acpWrite     chan []byte
	closeACPOnce sync.Once
	closed       bool
}

func startInProcBridge(t *testing.T, sid string) *inProcBridge {
	return startInProcBridgeWithOpts(t, sid, RunOptions{})
}

func startInProcBridgeWithOpts(t *testing.T, sid string, opts RunOptions) *inProcBridge {
	t.Helper()
	stdinR, stdinW := io.Pipe()
	outR, outW := io.Pipe()
	acpStdinR, acpStdinW := io.Pipe()
	acpStdoutR, acpStdoutW := io.Pipe()

	if opts.Cwd == "" {
		opts.Cwd = t.TempDir()
	}
	if opts.Home == "" {
		opts.Home = t.TempDir()
	}
	b := &bridge{
		Runtime:       bridgekit.NewRuntime(context.Background(), outW),
		opts:          opts,
		home:          opts.Home,
		agyDir:        agystore.Dir(opts.Home),
		stderr:        io.Discard,
		userMode:      opts.PermissionMode,
		allowAll:      opts.AllowAll,
		title:         opts.Title,
		commandsReady: make(chan struct{}, 1),
	}
	b.SetSessionID(sid)
	b.sessionReady = sid != ""
	b.StartQueues()
	b.acp = bridgekit.NewClient(acpStdinW, acpStdoutR, acpClientConfig(b.enqueueACPNotify, b.enqueueACPRequest))

	h := &inProcBridge{
		t:        t,
		b:        b,
		stdinW:   stdinW,
		outW:     outW,
		outCh:    make(chan map[string]any, 256),
		acpInCh:  make(chan bridgekit.RPCMessage, 256),
		acpWrite: make(chan []byte, 256),
	}

	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var ev map[string]any
			if json.Unmarshal(sc.Bytes(), &ev) == nil {
				h.outCh <- ev
			}
		}
		close(h.outCh)
	}()

	go func() {
		sc := bufio.NewScanner(acpStdinR)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var m bridgekit.RPCMessage
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				h.acpInCh <- m
			}
		}
		close(h.acpInCh)
	}()

	go func() {
		for raw := range h.acpWrite {
			if _, err := acpStdoutW.Write(append(raw, '\n')); err != nil {
				return
			}
		}
		_ = acpStdoutW.Close()
	}()

	go b.ReadStdin(stdinR, b.inboundHandler())
	t.Cleanup(h.close)
	return h
}

func (h *inProcBridge) closeACPWriter() {
	h.closeACPOnce.Do(func() {
		close(h.acpWrite)
	})
}

func (h *inProcBridge) close() {
	if h.closed {
		return
	}
	h.closed = true
	_ = h.stdinW.Close()
	h.closeACPWriter()
	h.b.shutdown()
	_ = h.outW.Close()
}

func (h *inProcBridge) sendStdin(lines ...any) {
	h.t.Helper()
	var buf bytes.Buffer
	for _, v := range lines {
		b, err := json.Marshal(v)
		if err != nil {
			h.t.Fatal(err)
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	if _, err := h.stdinW.Write(buf.Bytes()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *inProcBridge) sendACP(v any) {
	h.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		h.t.Fatal(err)
	}
	h.acpWrite <- b
}

func (h *inProcBridge) waitOut(what string, match func(map[string]any) bool) map[string]any {
	h.t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-h.outCh:
			if !ok {
				h.t.Fatalf("桥输出提前结束，未等到%s", what)
			}
			if match(ev) {
				return ev
			}
		case <-timer.C:
			h.t.Fatalf("等待%s超时", what)
		}
	}
}

func (h *inProcBridge) waitControlReply(reqID string) map[string]any {
	h.t.Helper()
	return h.waitOut("控制应答 "+reqID, func(ev map[string]any) bool {
		return isControlReply(ev, reqID)
	})
}

func (h *inProcBridge) waitFenceNoPrompt(fenceID, context string) {
	h.t.Helper()
	h.sendStdin(map[string]any{"type": "control_request", "request_id": fenceID, "request": map[string]any{"subtype": "get_settings"}})
	h.waitOut("栅栏 "+fenceID, func(ev map[string]any) bool {
		if ev["type"] == "control_request" {
			h.t.Fatalf("%s 不应弹出 can_use_tool: %v", context, ev)
		}
		return isControlReply(ev, fenceID)
	})
}

func (h *inProcBridge) waitACP(what string, match func(bridgekit.RPCMessage) bool) bridgekit.RPCMessage {
	h.t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case m, ok := <-h.acpInCh:
			if !ok {
				h.t.Fatalf("ACP 输入提前结束，未等到%s", what)
			}
			if match(m) {
				return m
			}
		case <-timer.C:
			h.t.Fatalf("等待%s超时", what)
		}
	}
}

func isControlReply(ev map[string]any, reqID string) bool {
	if ev["type"] != "control_response" {
		return false
	}
	resp, _ := ev["response"].(map[string]any)
	return resp["request_id"] == reqID
}

func allowResponseLine(reqID string) map[string]any {
	return map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": reqID,
			"response":   map[string]any{"behavior": "allow"},
		},
	}
}

func permRequestMsg(rpcID int, sid, callID, toolName string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      rpcID,
		"method":  "session/request_permission",
		"params": map[string]any{
			"sessionId": sid,
			"toolCall": map[string]any{
				"toolCallId": callID,
				"name":       toolName,
				"title":      toolName,
				"kind":       "edit",
				"rawInput":   map[string]any{"Path": "a.go", "Target": "a", "Replacement": "b"},
			},
			"options": []any{
				map[string]any{"optionId": "opt-allow", "name": "Allow", "kind": "allow_once"},
				map[string]any{"optionId": "opt-deny", "name": "Deny", "kind": "reject_once"},
			},
		},
	}
}

// TestQueueAllowAllAdjacentPermissionAutoApproved 验证同一事件队列里紧挨着的 set_allow_all(true)
// 与 session/request_permission 严格保序，确认请求按更新后的 allowAll 自动批准且不弹出。
func TestQueueAllowAllAdjacentPermissionAutoApproved(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	for i := range 30 {
		h.sendStdin(map[string]any{"type": "control_request", "request_id": "reset-adj", "request": map[string]any{"subtype": "set_allow_all", "allow_all": false}})
		h.waitControlReply("reset-adj")

		h.b.PostToLoop(func() {
			h.b.HandleInboundLine([]byte(`{"type":"control_request","request_id":"aa-adj","request":{"subtype":"set_allow_all","allow_all":true}}`), h.b.inboundHandler())
		})
		h.b.enqueueACPRequest(
			json.RawMessage(strconv.Itoa(1500+i)),
			"session/request_permission",
			json.RawMessage(`{"sessionId":"`+testQueueSID+`","toolCall":{"toolCallId":"tc-adj","name":"edit_file","title":"Edit","kind":"edit","rawInput":{"Path":"a.go","Target":"a","Replacement":"b"}},"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"},{"optionId":"opt-deny","name":"Deny","kind":"reject_once"}]}`),
		)

		reply := h.waitACP("自动批准", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == strconv.Itoa(1500+i) })
		if !strings.Contains(string(reply.Result), `"opt-allow"`) {
			t.Fatalf("第 %d 轮紧挨着的确认应自动批准，实际：%s", i, string(reply.Result))
		}
		h.waitFenceNoPrompt("fence-adj", "第 "+strconv.Itoa(i)+" 轮紧挨着的确认")
	}
}

// TestQueueAllowAllThenControlResponseTriggersAutoApprove 验证同一批次先发 set_allow_all(true)
// 再发上一条确认的 control_response，ACP 立刻发出的下一条确认必自动批准。
func TestQueueAllowAllThenControlResponseTriggersAutoApprove(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	for i := range 30 {
		h.sendStdin(map[string]any{"type": "control_request", "request_id": "reset", "request": map[string]any{"subtype": "set_allow_all", "allow_all": false}})
		h.waitControlReply("reset")

		h.sendACP(permRequestMsg(1000+i*2, testQueueSID, "tc-1", "edit_file"))
		p1 := h.waitOut("P1弹出", func(ev map[string]any) bool { return ev["type"] == "control_request" })
		p1ReqID, _ := p1["request_id"].(string)

		h.sendStdin(
			map[string]any{"type": "control_request", "request_id": "aa-on", "request": map[string]any{"subtype": "set_allow_all", "allow_all": true}},
			allowResponseLine(p1ReqID),
		)
		h.waitACP("P1回复", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == strconv.Itoa(1000+i*2) })

		h.sendACP(permRequestMsg(1000+i*2+1, testQueueSID, "tc-2", "edit_file"))
		p2Reply := h.waitACP("P2自动批准", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == strconv.Itoa(1000+i*2+1) })
		if !strings.Contains(string(p2Reply.Result), `"opt-allow"`) {
			t.Fatalf("第 %d 轮 P2 回复应为 opt-allow，实际：%s", i, string(p2Reply.Result))
		}
		h.waitFenceNoPrompt("fence", "第 "+strconv.Itoa(i)+" 轮 P2")
	}
}

// TestQueueApplyFlagSettingsDenyBeforeNextPermission 验证 apply_flag_settings 的禁用规则
// 在事件循环上立即可见，紧随其后的确认请求自动拒绝、不弹出。
func TestQueueApplyFlagSettingsDenyBeforeNextPermission(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	h.sendACP(permRequestMsg(2001, testQueueSID, "tc-first", "edit_file"))
	p1 := h.waitOut("P1弹出", func(ev map[string]any) bool { return ev["type"] == "control_request" })
	p1ReqID, _ := p1["request_id"].(string)

	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "flag-1", "request": map[string]any{
			"subtype":  "apply_flag_settings",
			"settings": map[string]any{"permissions": map[string]any{"deny": []string{"run_command"}}},
		}},
		allowResponseLine(p1ReqID),
	)
	h.waitACP("P1回复", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "2001" })

	h.sendACP(permRequestMsg(2002, testQueueSID, "tc-deny", "run_command"))
	denyReply := h.waitACP("run_command自动拒绝", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "2002" })
	if !strings.Contains(string(denyReply.Result), `"opt-deny"`) {
		t.Fatalf("应自动拒绝 opt-deny，实际：%s", string(denyReply.Result))
	}
	h.waitFenceNoPrompt("fence", "被禁用工具")
}

// TestQueueConsecutiveSetAllowAllPreservesOrder 验证连续切换 set_allow_all(true -> false) 严格按入队顺序生效。
func TestQueueConsecutiveSetAllowAllPreservesOrder(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "s1", "request": map[string]any{"subtype": "set_allow_all", "allow_all": true}},
		map[string]any{"type": "control_request", "request_id": "s2", "request": map[string]any{"subtype": "set_allow_all", "allow_all": false}},
	)
	var statuses []bool
	var replies []string
	h.waitOut("s2应答", func(ev map[string]any) bool {
		if ev["type"] == "system" && ev["subtype"] == "status" {
			on, _ := ev["allowAll"].(bool)
			statuses = append(statuses, on)
		}
		if ev["type"] == "control_response" {
			resp, _ := ev["response"].(map[string]any)
			id, _ := resp["request_id"].(string)
			replies = append(replies, id)
			return id == "s2"
		}
		return false
	})
	if !slices.Equal(statuses, []bool{true, false}) {
		t.Fatalf("status 顺序 = %v，应为 [true false]", statuses)
	}
	if !slices.Equal(replies, []string{"s1", "s2"}) {
		t.Fatalf("应答顺序 = %v，应为 [s1 s2]", replies)
	}
}

func classifyTurnOrderEvent(ev map[string]any) (tag string, done bool) {
	switch ev["type"] {
	case "assistant":
		if b, _ := json.Marshal(ev); strings.Contains(string(b), `"type":"tool_use"`) {
			return "tool_use", false
		}
	case "control_request":
		return "can_use_tool", false
	case "stream_event":
		if b, _ := json.Marshal(ev); strings.Contains(string(b), `"after-perm"`) {
			return "after-perm", false
		}
	case "control_cancel_request":
		return "cancel_prompt", false
	case "result":
		return "result", true
	}
	return "", false
}

// TestQueueACPStreamAndPermissionAndTurnEndOrder 验证 ACP 的 tool_call -> request_permission
// -> agent_message_chunk -> prompt 结束严格保序，不会出现确认晚于后续流式块或晚于 result 的僵尸确认。
func TestQueueACPStreamAndPermissionAndTurnEndOrder(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	want := []string{"tool_use", "can_use_tool", "after-perm", "cancel_prompt", "result"}
	for i := range 20 {
		h.sendStdin(map[string]any{"type": "user", "uuid": "u-ord", "message": map[string]any{"content": "go"}})
		promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

		h.sendACP(map[string]any{
			"jsonrpc": "2.0", "method": "session/update",
			"params": map[string]any{
				"sessionId": testQueueSID,
				"update": map[string]any{
					"sessionUpdate": "tool_call", "toolCallId": "tc-1", "title": "edit_file",
					"kind": "edit", "status": "in_progress",
					"rawInput": map[string]any{"Path": "a.go", "Target": "old", "Replacement": "new"},
				},
			},
		})
		h.sendACP(permRequestMsg(3000+i, testQueueSID, "tc-1", "edit_file"))
		h.sendACP(map[string]any{
			"jsonrpc": "2.0", "method": "session/update",
			"params": map[string]any{
				"sessionId": testQueueSID,
				"update": map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": "after-perm"},
				},
			},
		})
		h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "end_turn"}})

		var order []string
		h.waitOut("本轮result", func(ev map[string]any) bool {
			tag, done := classifyTurnOrderEvent(ev)
			if tag != "" {
				order = append(order, tag)
			}
			return done
		})
		if !slices.Equal(order, want) {
			t.Fatalf("第 %d 轮事件顺序 = %v，应为 %v", i, order, want)
		}
		cancelReply := h.waitACP("确认取消回复", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == strconv.Itoa(3000+i) })
		if !strings.Contains(string(cancelReply.Result), `"cancelled"`) {
			t.Fatalf("本轮结束时未决确认应回复 cancelled，实际：%s", string(cancelReply.Result))
		}
	}
}

// TestQueueSlowGetUsageDoesNotBlockEvents 验证慢 get_usage 不阻塞状态控制与确认请求。
func TestQueueSlowGetUsageDoesNotBlockEvents(t *testing.T) {
	usageStarted := make(chan struct{})
	releaseUsage := make(chan struct{})
	h := startInProcBridge(t, testQueueSID)
	h.b.opts.UsageQuery = func(ctx context.Context, _ string) (json.RawMessage, error) {
		close(usageStarted)
		select {
		case <-releaseUsage:
			return json.RawMessage(`{"ok":true}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "u-1", "request": map[string]any{"subtype": "get_usage"}})
	<-usageStarted

	h.sendStdin(map[string]any{"type": "control_request", "request_id": "aa-1", "request": map[string]any{"subtype": "set_allow_all", "allow_all": true}})
	h.waitControlReply("aa-1")

	h.sendACP(permRequestMsg(4001, testQueueSID, "tc-during-usage", "edit_file"))
	reply := h.waitACP("自动批准", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "4001" })
	if !strings.Contains(string(reply.Result), `"opt-allow"`) {
		t.Fatalf("慢 get_usage 期间确认未自动批准：%s", string(reply.Result))
	}

	close(releaseUsage)
	h.waitControlReply("u-1")
}

// TestQueueSlowConfigOptionDoesNotBlockTurnOrInterrupt 验证慢 session/set_config_option
// 不阻塞正在进行的 session/prompt 流式通知、set_allow_all、确认自动批准与 interrupt。
func TestQueueSlowConfigOptionDoesNotBlockTurnOrInterrupt(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-slow", "message": map[string]any{"content": "work"}})
	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	// 发起慢 session/set_config_option，ACP 暂不回复
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "mode-1", "request": map[string]any{"subtype": "set_permission_mode", "mode": "plan"}})
	cfgReq := h.waitACP("session/set_config_option", func(m bridgekit.RPCMessage) bool { return m.Method == "session/set_config_option" })

	// 流式通知正常流出
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "live-chunk"}},
		},
	})
	h.waitOut("流式chunk", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"live-chunk"`)
	})

	// set_allow_all(true) 立即生效且后续确认自动批准
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "aa-live", "request": map[string]any{"subtype": "set_allow_all", "allow_all": true}})
	h.waitControlReply("aa-live")
	h.sendACP(permRequestMsg(5001, testQueueSID, "tc-live", "edit_file"))
	autoReply := h.waitACP("tc-live自动批准", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "5001" })
	if !strings.Contains(string(autoReply.Result), `"opt-allow"`) {
		t.Fatalf("慢配置 RPC 期间确认未自动批准：%s", string(autoReply.Result))
	}

	// 提问类确认弹出后，interrupt 立即取消并下发单向 session/cancel 通知，不被慢配置 RPC 挡住
	h.sendACP(permRequestMsg(5002, testQueueSID, "tc-ask", "AskUserQuestion"))
	h.waitOut("提问弹出", func(ev map[string]any) bool { return ev["type"] == "control_request" })
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "int-1", "request": map[string]any{"subtype": "interrupt"}})
	h.waitOut("取消确认通知", func(ev map[string]any) bool { return ev["type"] == "control_cancel_request" })
	cancelReq := h.waitACP("session/cancel", func(m bridgekit.RPCMessage) bool { return m.Method == "session/cancel" })
	if len(cancelReq.ID) != 0 {
		t.Fatalf("session/cancel 必须是无 id 的单向通知，实际 id=%s", string(cancelReq.ID))
	}
	h.waitControlReply("int-1")

	// 放行慢配置 RPC 与本轮 prompt，均正常收尾
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": cfgReq.ID, "result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": "plan"}}}})
	h.waitControlReply("mode-1")
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "cancelled"}})
	h.waitOut("本轮result", func(ev map[string]any) bool { return ev["type"] == "result" })
}

// TestQueueConsecutiveSetPermissionModeSerialized 验证连续的 set_permission_mode 按入队顺序串行发给 ACP。
func TestQueueConsecutiveSetPermissionModeSerialized(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "m1", "request": map[string]any{"subtype": "set_permission_mode", "mode": "plan"}},
		map[string]any{"type": "control_request", "request_id": "m2", "request": map[string]any{"subtype": "set_permission_mode", "mode": "default"}},
	)

	req1 := h.waitACP("第一个set_config_option", func(m bridgekit.RPCMessage) bool { return m.Method == "session/set_config_option" })
	if !strings.Contains(string(req1.Params), `"value":"plan"`) {
		t.Fatalf("第一个模式配置应为 plan，实际：%s", string(req1.Params))
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req1.ID, "result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": "plan"}}}})
	h.waitControlReply("m1")

	req2 := h.waitACP("第二个set_config_option", func(m bridgekit.RPCMessage) bool { return m.Method == "session/set_config_option" })
	if !strings.Contains(string(req2.Params), `"value":"default"`) {
		t.Fatalf("第二个模式配置应为 default，实际：%s", string(req2.Params))
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req2.ID, "result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": "default"}}}})
	h.waitControlReply("m2")
}

// TestUnknownPermissionModeIsRejected：agy 只有 default、acceptEdits、auto、plan 四种模式。别的值（例如旧的 bypassPermissions）
// 答出错，不交给 agy、也不记成当前模式；之后正常的切换照常生效。
func TestUnknownPermissionModeIsRejected(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "m1", "request": map[string]any{"subtype": "set_permission_mode", "mode": "bypassPermissions"}},
		map[string]any{"type": "control_request", "request_id": "m2", "request": map[string]any{"subtype": "set_permission_mode", "mode": "plan"}},
	)
	reply := h.waitControlReply("m1")
	if resp, _ := reply["response"].(map[string]any); resp["subtype"] != "error" {
		t.Fatalf("不认识的模式应答出错：%v", reply)
	}
	req := h.waitACP("set_config_option", func(m bridgekit.RPCMessage) bool { return m.Method == "session/set_config_option" })
	if !strings.Contains(string(req.Params), `"value":"plan"`) {
		t.Fatalf("交给 agy 的第一个模式应为 plan，实际：%s", string(req.Params))
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": "plan"}}}})
	h.waitControlReply("m2")
}

// TestQueueStepInjectBarrierCancelledBeforePromptSent 验证 ConfigBarrier 阻塞期间单步插话被
// interrupt(cancel_queued=true) 取消：立即发出 command_lifecycle/cancelled，且屏障放行后绝不再向 ACP 发 session/prompt。
func TestQueueStepInjectBarrierCancelledBeforePromptSent(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	u2Released := make(chan struct{}, 1)
	h.b.RunOnLoop(func() {
		h.b.onTurnReleased = func(ts *turnState) {
			if ts.q.UUID == "u-2" {
				select {
				case u2Released <- struct{}{}:
				default:
				}
			}
		}
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "run"}})
	p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	// 发起一个慢 set_permission_mode 占住 ConfigRPC 屏障
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "mode-slow", "request": map[string]any{"subtype": "set_permission_mode", "mode": "plan"}})
	cfgReq := h.waitACP("set_config_option", func(m bridgekit.RPCMessage) bool { return m.Method == "session/set_config_option" })

	// 屏障阻塞期间收到 u-2（单步插话挂起在 WaitCh 上），随后立即 interrupt(cancel_queued=true)
	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "should not send"}},
		map[string]any{"type": "control_request", "request_id": "int-1", "request": map[string]any{"subtype": "interrupt", "cancel_queued": true}},
	)
	h.waitACP("session/cancel", func(m bridgekit.RPCMessage) bool { return m.Method == "session/cancel" })
	var sawCancelled, sawFalseStarted bool
	h.waitOut("int-1 reply", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" {
			switch ev["state"] {
			case "cancelled":
				sawCancelled = true
			case "started":
				sawFalseStarted = true
			}
		}
		return isControlReply(ev, "int-1")
	})

	// 放行配置 RPC（解除 WaitBarrier）并等 u-2 协程释放，以及 P1 结束，确认 ACP 未收到 u-2 的 session/prompt
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": cfgReq.ID, "result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": "plan"}}}})
	h.waitControlReply("mode-slow")
	select {
	case <-u2Released:
	case <-h.b.acpDone():
		t.Fatal("ACP 提前关闭")
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "cancelled"}})
	h.waitOut("turn result", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" && ev["state"] == "started" {
			sawFalseStarted = true
		}
		return ev["type"] == "result"
	})
	h.waitFenceNoPrompt("fence-after-barrier", "屏障解除后")

	select {
	case unexpected := <-h.acpInCh:
		t.Fatalf("已取消的单步插话在屏障放行后不应再发给 ACP：%s %s", unexpected.Method, string(unexpected.Params))
	default:
	}
	if !sawCancelled || sawFalseStarted {
		t.Fatalf("取消状态异常：cancelled=%v falseStarted=%v", sawCancelled, sawFalseStarted)
	}
}

// TestQueueInterruptCancelQueuedClearsQueueAndPendingStepSteers 验证：
// 1. interrupt(cancel_queued=true) 会取消仍在 b.queue 中等待的排队消息并清空队列；
// 2. cancel_async_message 仅撤回 b.queue 中的消息，不影响已并发递交的 pendingStepSteers。
func TestQueueInterruptCancelQueuedClearsQueueAndPendingStepSteers(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	p1Released := make(chan struct{}, 1)
	h.b.RunOnLoop(func() {
		h.b.onTurnReleased = func(ts *turnState) {
			if ts.q.UUID == "u-1" {
				select {
				case p1Released <- struct{}{}:
				default:
				}
			}
		}
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "P1"}})
	p1Req := h.waitACP("P1", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	// 发 P2（进入 pendingStepSteers），对 P2 发 cancel_async_message 应被忽略（不可单条撤回）
	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "P2"}},
		map[string]any{"type": "control_request", "request_id": "can-p2", "request": map[string]any{"subtype": "cancel_async_message", "message_uuid": "u-2"}},
	)
	p2Req := h.waitACP("P2", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
	})
	h.waitOut("can-p2 reply", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" {
			t.Fatalf("pendingStepSteers 不可由 cancel_async_message 单条撤回：%v", ev)
		}
		return isControlReply(ev, "can-p2")
	})

	// P2 先完成并触发 u-2 started 与 result，同时 P1 仍在途（b.activeTurn == nil && b.inFlightTurns == 1）
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("P2 result", func(ev map[string]any) bool { return ev["type"] == "result" })

	// 此时发 u-3 会进入 b.queue 等待 P1 释放；再发 interrupt(cancel_queued=true) 应撤回 u-3
	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-3", "message": map[string]any{"content": "queued-u3"}},
		map[string]any{"type": "control_request", "request_id": "int-q", "request": map[string]any{"subtype": "interrupt", "cancel_queued": true}},
	)
	h.waitACP("session/cancel", func(m bridgekit.RPCMessage) bool { return m.Method == "session/cancel" })
	var u3Cancelled bool
	h.waitOut("int-q reply", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-3" && ev["state"] == "cancelled" {
			u3Cancelled = true
		}
		return isControlReply(ev, "int-q")
	})
	if !u3Cancelled {
		t.Fatal("interrupt(cancel_queued=true) 未撤回 b.queue 中的排队消息 u-3")
	}

	// P1 最终释放后，u-3 不得再启动
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "cancelled"}})
	select {
	case <-p1Released:
	case <-h.b.acpDone():
		t.Fatal("ACP 提前关闭")
	}
	h.waitFenceNoPrompt("fence-drained", "P1 释放后")
	select {
	case unexpected := <-h.acpInCh:
		t.Fatalf("已取消的队列消息 u-3 不应发出：%s %s", unexpected.Method, string(unexpected.Params))
	default:
	}
}

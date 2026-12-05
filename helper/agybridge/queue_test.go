package agybridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
)

const testQueueSID = "11111111-1111-1111-1111-111111111111"

// inProcBridge 把真实的 eventQueue、configRPC、readStdin 与 acpClient.readLoop 接到内存管道上，
// 供测试精确控制入站消息、ACP 通知/请求与慢 RPC 放行时机，不依赖 sleep。
type inProcBridge struct {
	t        *testing.T
	b        *bridge
	stdinW   *io.PipeWriter
	outW     *io.PipeWriter
	outCh    chan map[string]any
	acpInCh  chan rpcMsg
	acpWrite chan []byte
	closed   bool
}

func startInProcBridge(t *testing.T, sid string) *inProcBridge {
	t.Helper()
	stdinR, stdinW := io.Pipe()
	outR, outW := io.Pipe()
	acpStdinR, acpStdinW := io.Pipe()
	acpStdoutR, acpStdoutW := io.Pipe()

	b := &bridge{
		opts:          RunOptions{Options: bridgekit.Options{Cwd: t.TempDir()}},
		home:          t.TempDir(),
		out:           bridgekit.NewEmitter(outW),
		stderr:        io.Discard,
		exitCh:        make(chan int, 1),
		commandsReady: make(chan struct{}, 1),
		sessionID:     sid,
		events:        bridgekit.NewEventQueue(),
		configRPC:     bridgekit.NewEventQueue(),
	}
	b.acp = newACPClient(nil, acpStdinW, acpStdoutR, b.enqueueACPNotify, b.enqueueACPRequest)

	h := &inProcBridge{
		t:        t,
		b:        b,
		stdinW:   stdinW,
		outW:     outW,
		outCh:    make(chan map[string]any, 128),
		acpInCh:  make(chan rpcMsg, 128),
		acpWrite: make(chan []byte, 128),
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
			var m rpcMsg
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

	go b.readStdin(stdinR)
	t.Cleanup(h.close)
	return h
}

func (h *inProcBridge) close() {
	if h.closed {
		return
	}
	h.closed = true
	_ = h.stdinW.Close()
	close(h.acpWrite)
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

func (h *inProcBridge) waitACP(what string, match func(rpcMsg) bool) rpcMsg {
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

func writeOrderFakeACP(t *testing.T, dir, sid string) string {
	t.Helper()
	fakeBin := filepath.Join(dir, "fake-agy-order.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
sid=` + sid + `
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.20"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"%s","configOptions":[{"id":"mode","currentValue":"default"}]}}\n' "$id" "$sid"
  elif [[ "$line" == *'"method":"session/prompt"'* ]]; then
    printf '{"jsonrpc":"2.0","id":901,"method":"session/request_permission","params":{"sessionId":"%s","toolCall":{"toolCallId":"tc-1","title":"Edit 1","kind":"edit","rawInput":{"Path":"a.go","Target":"1","Replacement":"2"}},"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"},{"optionId":"opt-deny","name":"Deny","kind":"reject_once"}]}}\n' "$sid"
    IFS= read -r reply1
    [[ "$reply1" == *'"opt-allow"'* ]] || exit 2
    printf '{"jsonrpc":"2.0","id":902,"method":"session/request_permission","params":{"sessionId":"%s","toolCall":{"toolCallId":"tc-2","title":"Edit 2","kind":"edit","rawInput":{"Path":"b.go","Target":"1","Replacement":"2"}},"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"},{"optionId":"opt-deny","name":"Deny","kind":"reject_once"}]}}\n' "$sid"
    IFS= read -r reply2
    [[ "$reply2" == *'"opt-allow"'* ]] || exit 3
    printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
  elif [[ "$line" == *'"method":"session/close"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
    exit 0
  fi
done
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return fakeBin
}

// TestQueueSetAllowAllBeforePermissionDuringTurn 端到端验证：对话进行中同一批次先切「本对话全部放行」
// 再放行上一条确认，紧随其后到达的下一条确认必须按有序后的 allowAll 自动批准，不再弹出。
func TestQueueSetAllowAllBeforePermissionDuringTurn(t *testing.T) {
	const sid = "55555555-6666-7777-8888-999999999999"
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("ZETA_AGY_BIN", writeOrderFakeACP(t, tmp, sid))
	t.Setenv("GEMINI_API_KEY", "")

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- Run([]string{"--cwd", tmp}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	writeLines := func(lines ...any) {
		var buf bytes.Buffer
		for _, v := range lines {
			b, _ := json.Marshal(v)
			buf.Write(b)
			buf.WriteByte('\n')
		}
		_, _ = inW.Write(buf.Bytes())
	}

	writeLines(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})

	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var asked []string
	var sawAllowAllReply bool
	for sc.Scan() {
		var ev map[string]any
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		switch ev["type"] {
		case "control_response":
			if isControlReply(ev, "init-1") {
				go writeLines(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "edit two files"}})
			} else if isControlReply(ev, "aa-1") {
				sawAllowAllReply = true
			}
		case "control_request":
			req, _ := ev["request"].(map[string]any)
			if req["subtype"] != "can_use_tool" {
				continue
			}
			toolUseID, _ := req["tool_use_id"].(string)
			reqID, _ := ev["request_id"].(string)
			asked = append(asked, toolUseID)
			if toolUseID == "tc-1" {
				go writeLines(
					map[string]any{"type": "control_request", "request_id": "aa-1", "request": map[string]any{"subtype": "set_allow_all", "allow_all": true}},
					allowResponseLine(reqID),
				)
			} else {
				go writeLines(allowResponseLine(reqID))
			}
		case "result":
			go writeLines(map[string]any{"type": "control_request", "request_id": "end-1", "request": map[string]any{"subtype": "end_session"}})
		}
	}

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("桥退出码 %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("桥没有退出")
	}
	if !sawAllowAllReply {
		t.Fatal("没有收到 set_allow_all 应答")
	}
	if !slices.Equal(asked, []string{"tc-1"}) {
		t.Fatalf("弹出给用户的确认 = %v，应只有 [tc-1]", asked)
	}
}

// TestQueueAllowAllAdjacentPermissionAutoApproved 验证同一事件队列里紧挨着的 set_allow_all(true)
// 与 session/request_permission 严格保序，确认请求按更新后的 allowAll 自动批准且不弹出。
func TestQueueAllowAllAdjacentPermissionAutoApproved(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	for i := range 30 {
		h.sendStdin(map[string]any{"type": "control_request", "request_id": "reset-adj", "request": map[string]any{"subtype": "set_allow_all", "allow_all": false}})
		h.waitControlReply("reset-adj")

		h.b.postToLoop(func() {
			h.b.handleInboundLine([]byte(`{"type":"control_request","request_id":"aa-adj","request":{"subtype":"set_allow_all","allow_all":true}}`))
		})
		h.b.enqueueACPRequest(
			json.RawMessage(strconv.Itoa(1500+i)),
			"session/request_permission",
			json.RawMessage(`{"sessionId":"`+testQueueSID+`","toolCall":{"toolCallId":"tc-adj","name":"edit_file","title":"Edit","kind":"edit","rawInput":{"Path":"a.go","Target":"a","Replacement":"b"}},"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"},{"optionId":"opt-deny","name":"Deny","kind":"reject_once"}]}`),
		)

		reply := h.waitACP("自动批准", func(m rpcMsg) bool { return idKey(m.ID) == strconv.Itoa(1500+i) })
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
		h.waitACP("P1回复", func(m rpcMsg) bool { return idKey(m.ID) == strconv.Itoa(1000+i*2) })

		h.sendACP(permRequestMsg(1000+i*2+1, testQueueSID, "tc-2", "edit_file"))
		p2Reply := h.waitACP("P2自动批准", func(m rpcMsg) bool { return idKey(m.ID) == strconv.Itoa(1000+i*2+1) })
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
	h.waitACP("P1回复", func(m rpcMsg) bool { return idKey(m.ID) == "2001" })

	h.sendACP(permRequestMsg(2002, testQueueSID, "tc-deny", "run_command"))
	denyReply := h.waitACP("run_command自动拒绝", func(m rpcMsg) bool { return idKey(m.ID) == "2002" })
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
		promptReq := h.waitACP("session/prompt", func(m rpcMsg) bool { return m.Method == "session/prompt" })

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
		cancelReply := h.waitACP("确认取消回复", func(m rpcMsg) bool { return idKey(m.ID) == strconv.Itoa(3000+i) })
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
	reply := h.waitACP("自动批准", func(m rpcMsg) bool { return idKey(m.ID) == "4001" })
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
	promptReq := h.waitACP("session/prompt", func(m rpcMsg) bool { return m.Method == "session/prompt" })

	// 发起慢 session/set_config_option，ACP 暂不回复
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "mode-1", "request": map[string]any{"subtype": "set_permission_mode", "mode": "plan"}})
	cfgReq := h.waitACP("session/set_config_option", func(m rpcMsg) bool { return m.Method == "session/set_config_option" })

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
	autoReply := h.waitACP("tc-live自动批准", func(m rpcMsg) bool { return idKey(m.ID) == "5001" })
	if !strings.Contains(string(autoReply.Result), `"opt-allow"`) {
		t.Fatalf("慢配置 RPC 期间确认未自动批准：%s", string(autoReply.Result))
	}

	// 提问类确认弹出后，interrupt 立即取消并下发单向 session/cancel 通知，不被慢配置 RPC 挡住
	h.sendACP(permRequestMsg(5002, testQueueSID, "tc-ask", "AskUserQuestion"))
	h.waitOut("提问弹出", func(ev map[string]any) bool { return ev["type"] == "control_request" })
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "int-1", "request": map[string]any{"subtype": "interrupt"}})
	h.waitOut("取消确认通知", func(ev map[string]any) bool { return ev["type"] == "control_cancel_request" })
	cancelReq := h.waitACP("session/cancel", func(m rpcMsg) bool { return m.Method == "session/cancel" })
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

	req1 := h.waitACP("第一个set_config_option", func(m rpcMsg) bool { return m.Method == "session/set_config_option" })
	if !strings.Contains(string(req1.Params), `"value":"plan"`) {
		t.Fatalf("第一个模式配置应为 plan，实际：%s", string(req1.Params))
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req1.ID, "result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": "plan"}}}})
	h.waitControlReply("m1")

	req2 := h.waitACP("第二个set_config_option", func(m rpcMsg) bool { return m.Method == "session/set_config_option" })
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
	req := h.waitACP("set_config_option", func(m rpcMsg) bool { return m.Method == "session/set_config_option" })
	if !strings.Contains(string(req.Params), `"value":"plan"`) {
		t.Fatalf("交给 agy 的第一个模式应为 plan，实际：%s", string(req.Params))
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": "plan"}}}})
	h.waitControlReply("m2")
}

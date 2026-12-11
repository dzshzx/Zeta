package agybridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
)

func TestSessionForkEnsureSessionAndPrompt(t *testing.T) {
	const (
		srcSID  = "aaaaaaaa-1111-2222-3333-444444444444"
		forkSID = "bbbbbbbb-1111-2222-3333-444444444444"
	)
	h := startInProcBridge(t, "")
	h.b.agyDir = agystore.Dir(h.b.home)
	h.b.opts.Resume = srcSID
	h.b.opts.ForkSession = true
	h.b.title = "分支 · 原对话"
	// 模拟 agy acp 在 session/fork 时创建的 brain/<forkSID> 目录，以便 WriteZetaMeta 写入文件。
	if err := os.MkdirAll(filepath.Join(h.b.agyDir, "brain", forkSID), 0o755); err != nil {
		t.Fatal(err)
	}
	// 在 settings.json 写不同的默认模型，验证 session/fork 继承原会话模型而不被 settings 覆盖。
	settingsPath := agystore.SettingsPath(h.b.agyDir)
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, []byte(`{"model":"other-default-model"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	h.sendStdin(map[string]any{
		"type":       "control_request",
		"request_id": "init-1",
		"request":    map[string]any{"subtype": "initialize"},
	})

	forkReq := h.waitACP("session/fork", func(m bridgekit.RPCMessage) bool { return m.Method == "session/fork" })
	var fp struct {
		SessionID  string `json:"sessionId"`
		Cwd        string `json:"cwd"`
		MCPServers []any  `json:"mcpServers"`
	}
	if err := json.Unmarshal(forkReq.Params, &fp); err != nil {
		t.Fatalf("解析 session/fork 参数失败：%v", err)
	}
	if fp.SessionID != srcSID || fp.Cwd != h.b.opts.Cwd || fp.MCPServers == nil {
		t.Fatalf("session/fork 参数不对：%+v", fp)
	}
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"id":      forkReq.ID,
		"result": map[string]any{
			"sessionId": forkSID,
			"configOptions": []map[string]any{
				{
					"id":           "model",
					"currentValue": "gemini-inherited",
					"options": []map[string]any{
						{"value": "gemini-inherited", "name": "Gemini Inherited"},
					},
				},
				{"id": "thought_level", "currentValue": "high"},
				{"id": "mode", "currentValue": "auto"},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": forkSID,
			"update": map[string]any{
				"sessionUpdate":     "available_commands_update",
				"availableCommands": []map[string]any{{"name": "plan", "description": "计划"}},
			},
		},
	})

	initResp := h.waitOut("initialize 应答", func(ev map[string]any) bool {
		if ev["type"] != "control_response" {
			return false
		}
		resp, _ := ev["response"].(map[string]any)
		return resp["request_id"] == "init-1"
	})
	respBody := initResp["response"].(map[string]any)["response"].(map[string]any)
	caps, _ := respBody["capabilities"].([]any)
	if !slices.Contains(caps, any("step_inject_non_cancellable_v1")) {
		t.Fatalf("initialize 应声明 step_inject_non_cancellable_v1，实际 %v", caps)
	}
	if slices.Contains(caps, any("interrupt_send_now_v1")) {
		t.Fatalf("initialize 不应再声明 interrupt_send_now_v1，实际 %v", caps)
	}

	// 核对 zeta-meta.json 保存的标题与继承模型
	meta := agystore.ReadZetaMeta(h.b.agyDir, forkSID)
	if meta.Title != "分支 · 原对话" || meta.Model != "gemini-inherited" || meta.Effort != "high" {
		t.Fatalf("fork 会话元数据不对：%+v", meta)
	}

	// 直接发消息：应直接对新 sessionId 发 session/prompt，无需 session/load 或 session/resume
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-fork-1", "message": map[string]any{"content": "继续"}})
	promptReq := h.waitACP("fork 后直接 session/prompt", func(m bridgekit.RPCMessage) bool {
		if m.Method == "session/load" || m.Method == "session/resume" {
			t.Fatalf("session/fork 后不应再调用 %s", m.Method)
		}
		return m.Method == "session/prompt"
	})
	var pp struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(promptReq.Params, &pp)
	if pp.SessionID != forkSID {
		t.Fatalf("session/prompt sessionId = %q，期望 %q", pp.SessionID, forkSID)
	}
	initEv := h.waitOut("system/init", func(ev map[string]any) bool {
		return ev["type"] == "system" && ev["subtype"] == "init"
	})
	initCaps, _ := initEv["capabilities"].([]any)
	if !slices.Contains(initCaps, any("step_inject_non_cancellable_v1")) {
		t.Fatalf("system/init 应声明 step_inject_non_cancellable_v1，实际 %v", initCaps)
	}
	if initEv["session_id"] != forkSID || initEv["model"] != "gemini-inherited" {
		t.Fatalf("system/init 不对：%v", initEv)
	}
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"id":      promptReq.ID,
		"result":  map[string]any{"stopReason": "end_turn"},
	})
	h.waitOut("result", func(ev map[string]any) bool { return ev["type"] == "result" })
}

func TestSessionForkUnpromptedCleanupDoesNotDeleteSource(t *testing.T) {
	const (
		srcSID  = "cccccccc-1111-2222-3333-444444444444"
		forkSID = "dddddddd-1111-2222-3333-444444444444"
	)
	h := startInProcBridge(t, "")
	h.b.agyDir = agystore.Dir(h.b.home)
	h.b.opts.Resume = srcSID
	h.b.opts.ForkSession = true

	srcDir := filepath.Join(h.b.agyDir, "brain", srcSID)
	forkDir := filepath.Join(h.b.agyDir, "brain", forkSID)
	for _, d := range []string{srcDir, forkDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	h.sendStdin(map[string]any{
		"type":       "control_request",
		"request_id": "init-clean",
		"request":    map[string]any{"subtype": "initialize"},
	})
	forkReq := h.waitACP("session/fork", func(m bridgekit.RPCMessage) bool { return m.Method == "session/fork" })
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"id":      forkReq.ID,
		"result":  map[string]any{"sessionId": forkSID},
	})
	h.waitOut("initialize 应答", func(ev map[string]any) bool { return ev["type"] == "control_response" })

	// 未发任何消息即关闭：只清理新分支目录，绝不动原会话目录
	h.close()
	if _, err := os.Stat(srcDir); err != nil {
		t.Fatalf("原会话目录被误删：%v", err)
	}
	if _, err := os.Stat(forkDir); !os.IsNotExist(err) {
		t.Fatalf("未发消息的新分支目录应被清理，实际 err=%v", err)
	}
}

// TestStepInjectToolRunningDefersStartedUntilToolResult 验证单步插话完整时序：
// 工具运行中收到新用户消息 -> 立即并发发送 session/prompt -> P1 返回 end_turn 交棒但工具仍在运行 ->
// command_lifecycle/started 暂不发出 -> 工具完成发出 tool_result 后再推进消息号并发出 started -> 模型继续回复。
func TestStepInjectToolRunningDefersStartedUntilToolResult(t *testing.T) {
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

	// 1) 启动 P1，并让一个工具处于运行中
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "先跑工具"}})
	p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"type": "text", "text": "正在执行"},
			},
		},
	})
	msg1Start := h.waitOut("P1 message_start", func(ev map[string]any) bool {
		if ev["type"] != "stream_event" {
			return false
		}
		se, _ := ev["event"].(map[string]any)
		return se["type"] == "message_start"
	})
	msg1ID := msg1Start["event"].(map[string]any)["message"].(map[string]any)["id"].(string)

	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update": map[string]any{
				"sessionUpdate": "tool_call",
				"toolCallId":    "tc-1",
				"name":          "run_command",
				"status":        "in_progress",
				"rawInput":      map[string]any{"command": "sleep 5"},
			},
		},
	})
	h.waitOut("tc-1 tool_use", func(ev map[string]any) bool {
		if ev["type"] != "assistant" {
			return false
		}
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"id":"tc-1"`)
	})

	// 2) 工具运行中直接发 P2，无需 send_now：应立即并发发出 session/prompt，但不提前发出 command_lifecycle/started
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "改看重点"}})
	p2Req := h.waitACP("P2 并发 session/prompt", func(m bridgekit.RPCMessage) bool {
		if m.Method == "session/cancel" {
			t.Fatal("自动单步插话不应退化为 session/cancel")
		}
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
	})
	assertNoStartedOrResultBeforeFence(t, h, "fence-before-handoff", "u-2")

	// 3) P1 先返回 end_turn 交棒，此时 tc-1 仍在运行，started 仍不得发出
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"id":      p1Req.ID,
		"result": map[string]any{
			"stopReason": "end_turn",
			"usage":      map[string]any{"inputTokens": 100, "outputTokens": 20},
		},
	})
	select {
	case <-p1Released:
	case <-h.b.acpDone():
		t.Fatal("ACP 提前关闭，未等到 P1 交棒释放")
	}
	assertNoStartedOrResultBeforeFence(t, h, "fence-after-handoff", "u-2")

	var handedOff bool
	var pendingLen int
	h.b.RunOnLoop(func() {
		handedOff = h.b.stepInjectHandedOff
		pendingLen = len(h.b.pendingStepSteers)
	})
	if !handedOff || pendingLen != 1 {
		t.Fatalf("P1 交棒且工具未完成时状态不对：handedOff=%v pendingLen=%d", handedOff, pendingLen)
	}

	// 4) 工具完成并输出新模型块，最后 P2 返回 end_turn
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update": map[string]any{
				"sessionUpdate": "tool_call_update",
				"toolCallId":    "tc-1",
				"status":        "completed",
				"rawOutput":     map[string]any{"output": "tool-ok"},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"type": "text", "text": "收到插话并结合工具结果"},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"id":      p2Req.ID,
		"result": map[string]any{
			"stopReason": "end_turn",
			"usage":      map[string]any{"inputTokens": 50, "outputTokens": 30},
		},
	})

	summary := collectStepInjectUntilResult(h, "u-2", "tc-1", "tool-ok", "收到插话并结合工具结果")
	wantOrder := []string{"tool_result", "u2_started", "msg_start", "msg_text", "result"}
	if !slices.Equal(summary.order, wantOrder) {
		t.Fatalf("单步插话事件顺序 = %v，期望 %v", summary.order, wantOrder)
	}
	if summary.msgID == "" || summary.msgID == msg1ID {
		t.Fatalf("插话后输出应推进新消息号，msg1=%q msg2=%q", msg1ID, summary.msgID)
	}
	// 核对合并后的累计用量包含 P1(100/20) + P2(50/30) = 150/50
	mu, _ := summary.result["modelUsage"].(map[string]any)
	rawMU, _ := json.Marshal(mu)
	if !strings.Contains(string(rawMU), `"inputTokens":150`) || !strings.Contains(string(rawMU), `"outputTokens":50`) {
		t.Fatalf("累计用量未合入交棒前 P1 的用量：%s", rawMU)
	}
}

func assertNoStartedOrResultBeforeFence(t *testing.T, h *inProcBridge, fenceID, cmdUUID string) {
	t.Helper()
	h.sendStdin(map[string]any{"type": "control_request", "request_id": fenceID, "request": map[string]any{"subtype": "get_settings"}})
	h.waitOut("栅栏 "+fenceID, func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == cmdUUID && ev["state"] == "started" {
			t.Fatalf("%s 期间不应提前发出 command_lifecycle/started：%v", fenceID, ev)
		}
		if ev["type"] == "result" {
			t.Fatalf("%s 期间不应提前发出 result：%v", fenceID, ev)
		}
		return isControlReply(ev, fenceID)
	})
}

type stepInjectEventSummary struct {
	order  []string
	msgID  string
	result map[string]any
}

func collectStepInjectUntilResult(h *inProcBridge, u2UUID, toolID, toolText, replyText string) stepInjectEventSummary {
	var out stepInjectEventSummary
	for out.result == nil {
		ev := h.waitOut("单步插话后续事件", func(map[string]any) bool { return true })
		switch ev["type"] {
		case "command_lifecycle":
			if ev["command_uuid"] == u2UUID && ev["state"] == "started" {
				out.order = append(out.order, "u2_started")
			}
		case "user":
			b, _ := json.Marshal(ev)
			if strings.Contains(string(b), `"tool_use_id":"`+toolID+`"`) && strings.Contains(string(b), toolText) {
				out.order = append(out.order, "tool_result")
			}
		case "stream_event":
			se, _ := ev["event"].(map[string]any)
			msg, _ := se["message"].(map[string]any)
			if se["type"] == "message_start" && msg != nil {
				out.msgID, _ = msg["id"].(string)
				out.order = append(out.order, "msg_start")
			}
			if se["type"] == "content_block_delta" {
				if b, _ := json.Marshal(se); strings.Contains(string(b), replyText) {
					out.order = append(out.order, "msg_text")
				}
			}
		case "result":
			out.order = append(out.order, "result")
			out.result = ev
		}
	}
	return out
}

// TestStepInjectTextOnlyHandoffFlushesAtHandoff 验证无工具运行、模型仅输出文字期间收到单步插话：
// 交棒前继续到达的旧片段仍落入旧消息号且不触发 started；P1 返回 end_turn 交棒时立即关闭旧块、推进消息号并冲刷 started。
func TestStepInjectTextOnlyHandoffFlushesAtHandoff(t *testing.T) {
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
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "讲一下"}})
	p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "前半句"},
	}))
	msg1Start := h.waitOut("P1 message_start", func(ev map[string]any) bool {
		se, _ := ev["event"].(map[string]any)
		return ev["type"] == "stream_event" && se["type"] == "message_start"
	})
	msg1ID := msg1Start["event"].(map[string]any)["message"].(map[string]any)["id"].(string)

	// 纯文字输出中发 P2：立即并发 session/prompt，暂不发 started
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "补充一句"}})
	p2Req := h.waitACP("P2 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
	})
	// P1 交棒前又有尾巴文字到达：不应提前触发 started
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "尾巴"},
	}))
	h.waitOut("P1 尾巴 delta", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" && ev["state"] == "started" {
			t.Fatal("P1 交棒前到达的旧文字不应触发 u-2 started")
		}
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"尾巴"`)
	})

	// P1 返回 end_turn 交棒 -> 等待 P1 完成交棒后再发 P2 的新块，保证在单步边界后到达
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	select {
	case <-p1Released:
	case <-h.b.acpDone():
		t.Fatal("ACP 提前关闭")
	}
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "收到补充"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var order []string
	var msg2ID string
	h.waitOut("P2 result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		switch ev["type"] {
		case "assistant":
			if strings.Contains(line, "前半句尾巴") {
				order = append(order, "p1_closed")
			}
		case "command_lifecycle":
			if ev["command_uuid"] == "u-2" && ev["state"] == "started" {
				order = append(order, "u2_started")
			}
		case "stream_event":
			se, _ := ev["event"].(map[string]any)
			if se["type"] == "message_start" {
				msg2ID, _ = se["message"].(map[string]any)["id"].(string)
				order = append(order, "msg2_start")
			} else if strings.Contains(line, `"收到补充"`) {
				order = append(order, "p2_text")
			}
		case "result":
			order = append(order, "result")
			return true
		}
		return false
	})
	want := []string{"p1_closed", "u2_started", "msg2_start", "p2_text", "result"}
	if !slices.Equal(order, want) {
		t.Fatalf("纯文字交棒事件顺序 = %v，期望 %v", order, want)
	}
	if msg2ID == "" || msg2ID == msg1ID {
		t.Fatalf("交棒后消息号未推进：msg1=%q msg2=%q", msg1ID, msg2ID)
	}
}

// TestStepInjectCancelWhileToolRunning 验证工具运行中单步插话挂起时收到 interrupt(cancel_queued=true)：
// 立即发出 command_lifecycle/cancelled 与 session/cancel；即使取消中途工具完成或前轮返回，也绝不误发 started。
func TestStepInjectCancelWhileToolRunning(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "长任务"}})
	p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "tc-cancel", "name": "run_command",
		"status": "in_progress", "rawInput": map[string]any{"command": "sleep 30"},
	}))
	h.waitOut("tc-cancel tool_use", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return ev["type"] == "assistant" && strings.Contains(string(b), `"tc-cancel"`)
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "待取消的插话"}})
	p2Req := h.waitACP("P2 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
	})
	assertNoStartedOrResultBeforeFence(t, h, "fence-pending", "u-2")

	// 用户发 interrupt(cancel_queued=true) 取消本轮及未开始的插话
	h.sendStdin(map[string]any{
		"type":       "control_request",
		"request_id": "cancel-1",
		"request":    map[string]any{"subtype": "interrupt", "cancel_queued": true},
	})
	cancelMsg := h.waitACP("session/cancel", func(m bridgekit.RPCMessage) bool { return m.Method == "session/cancel" })
	if len(cancelMsg.ID) != 0 {
		t.Fatalf("session/cancel 必须是单向通知，实际 id=%s", string(cancelMsg.ID))
	}

	var sawCancelled, sawFalseStarted, sawCancelReply bool
	h.waitOut("interrupt 控制应答", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" {
			switch ev["state"] {
			case "cancelled":
				sawCancelled = true
			case "started":
				sawFalseStarted = true
			}
		}
		if isControlReply(ev, "cancel-1") {
			sawCancelReply = true
			return true
		}
		return false
	})

	// 模拟取消生效前 ACP 先推来前轮 end_turn、工具完成与尾块，然后 P2 返回 cancelled
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "tc-cancel",
		"status": "completed", "rawOutput": map[string]any{"output": "aborted"},
	}))
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "trailing"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "cancelled"}})

	res := h.waitOut("cancelled result", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" {
			switch ev["state"] {
			case "cancelled":
				sawCancelled = true
			case "started":
				sawFalseStarted = true
			}
		}
		return ev["type"] == "result"
	})
	if !sawCancelReply || !sawCancelled {
		t.Fatalf("未收到取消应答或 command_lifecycle/cancelled：reply=%v cancelled=%v", sawCancelReply, sawCancelled)
	}
	if sawFalseStarted {
		t.Fatal("已取消的待单步插话消息不应误发 command_lifecycle/started")
	}
	if res["stop_reason"] != "cancelled" {
		t.Fatalf("取消后 stop_reason = %v，期望 cancelled", res["stop_reason"])
	}

	// 取消结束后，后续新消息应正常启动新轮次
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-3", "message": map[string]any{"content": "下一轮"}})
	p3Req := h.waitACP("P3 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p2Req.ID)
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p3Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("P3 result", func(ev map[string]any) bool { return ev["type"] == "result" })
}

// TestStepInjectChainedReverseOrderAndSerialAfterRelease 验证连续自动单步插话（P1 -> P2 -> P3）：
// P3 先逆序返回时在 result 前补发 [u-2, u-3] started 且只发唯一 result；
// 此时若在 P2/P1 尚未释放期间又来 u-4，必须排队等待 P2/P1 全部释放后再开启新一轮。
func TestStepInjectChainedReverseOrderAndSerialAfterRelease(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "P1"}})
	p1Req := h.waitACP("P1", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "P2"}})
	p2Req := h.waitACP("P2", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-3", "message": map[string]any{"content": "P3"}})
	p3Req := h.waitACP("P3", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p2Req.ID)
	})
	assertNoStartedOrResultBeforeFence(t, h, "fence-chain", "u-2")

	// 逆序先返回 P3（活跃轮次）：result 前应依次补齐 u-2, u-3 的 started，并发出唯一 result
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p3Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	var beforeResult []string
	h.waitOut("P3 result", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["state"] == "started" {
			id, _ := ev["command_uuid"].(string)
			beforeResult = append(beforeResult, id)
		}
		return ev["type"] == "result"
	})
	if !slices.Equal(beforeResult, []string{"u-2", "u-3"}) {
		t.Fatalf("P3 提前返回时未按序冲刷 started：%v", beforeResult)
	}

	// P2、P1 尚未释放期间再发 P4：只能入队等待，不得在 P2/P1 返回前并发发出
	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-4", "message": map[string]any{"content": "P4"}},
		map[string]any{"type": "control_request", "request_id": "fence-drain", "request": map[string]any{"subtype": "get_settings"}},
	)
	h.waitControlReply("fence-drain")
	select {
	case unexpected := <-h.acpInCh:
		t.Fatalf("旧交棒轮次未释放前 P4 不应提前发出，却收到：%s %s", unexpected.Method, string(unexpected.Params))
	default:
	}

	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "end_turn"}})

	// 全部释放后 P4 才启动，且期间不应再收到多余的 result
	p4Req := h.waitACP("P4", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	var extraResults int
	h.waitOut("P4 init", func(ev map[string]any) bool {
		if ev["type"] == "result" {
			extraResults++
		}
		return ev["type"] == "system" && ev["subtype"] == "init"
	})
	if extraResults != 0 {
		t.Fatalf("已交棒的 P2/P1 不应再发 result，多发了 %d 个", extraResults)
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p4Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("P4 result", func(ev map[string]any) bool { return ev["type"] == "result" })
}

// TestStepInjectFlushesWhileBackgroundToolStaysInProgress 验证长驻后台工具（如 schedule 定时器）
// 保持 in_progress 期间发生单步插话：P1 在发出文字后交棒，应立即发出 u-2 的 command_lifecycle/started，
// 不得把排队状态一路卡到后台工具完成或整轮结束。
func TestStepInjectFlushesWhileBackgroundToolStaysInProgress(t *testing.T) {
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

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "派子代理并挂定时"}})
	p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	// 实测 agy acp：schedule 在定时器触发或被取消前一直保持 in_progress，同时模型继续输出文字并等待子代理。
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "tc-sched",
		"name":          "schedule",
		"status":        "in_progress",
		"rawInput":      map[string]any{"DurationSeconds": 480, "Prompt": "watchdog"},
	}))
	h.waitOut("schedule tool_use", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return ev["type"] == "assistant" && strings.Contains(string(b), `"id":"tc-sched"`)
	})
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "等待子代理回报"},
	}))
	h.waitOut("P1 text", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return ev["type"] == "stream_event" && strings.Contains(string(b), `"等待子代理回报"`)
	})

	// P1 仍在挂起中，用户发单步插话 P2；P1 交棒后，即便 tc-sched 仍是 in_progress，也必须立即宣布 u-2 started。
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "扩大验收"}})
	p2Req := h.waitACP("P2 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	select {
	case <-p1Released:
	case <-h.b.acpDone():
		t.Fatal("ACP 提前关闭，未等到 P1 交棒释放")
	}

	h.sendStdin(map[string]any{"type": "control_request", "request_id": "fence-bg-started", "request": map[string]any{"subtype": "get_settings"}})
	var sawStarted bool
	h.waitOut("fence-bg-started", func(ev map[string]any) bool {
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" && ev["state"] == "started" {
			sawStarted = true
		}
		return isControlReply(ev, "fence-bg-started")
	})
	if !sawStarted {
		t.Fatal("后台工具仍为 in_progress 时 P1 在文字后交棒，未立即发出 u-2 的 command_lifecycle/started")
	}

	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("P2 result", func(ev map[string]any) bool { return ev["type"] == "result" })
}

// TestStepInjectFlushesBeforeP2NewOutputWithBackgroundToolRunning 验证无收尾文字时，
// 若 P1 交棒后仍有后台工具保持 in_progress，P2 发出新工具调用或新正文前必须先发出 u-2 started。
func TestStepInjectFlushesBeforeP2NewOutputWithBackgroundToolRunning(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "挂后台定时"}})
	p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "tc-sched",
		"name":          "schedule",
		"status":        "in_progress",
		"rawInput":      map[string]any{"DurationSeconds": 480, "Prompt": "watchdog"},
	}))
	h.waitOut("schedule tool_use", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return ev["type"] == "assistant" && strings.Contains(string(b), `"id":"tc-sched"`)
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "先查文件再回复"}})
	p2Req := h.waitACP("P2 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "end_turn"}})

	// P2 开始新工具调用并输出正文，此时 tc-sched 仍未完成。
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "tc-p2-read",
		"name":          "read_file",
		"status":        "in_progress",
		"rawInput":      map[string]any{"Path": "/tmp/a.md"},
	}))
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    "tc-p2-read",
		"status":        "completed",
		"rawOutput":     map[string]any{"output": "ok"},
	}))
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "已开始处理插话"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var order []string
	h.waitOut("P2 result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		switch ev["type"] {
		case "command_lifecycle":
			if ev["command_uuid"] == "u-2" && ev["state"] == "started" {
				order = append(order, "u2_started")
			}
		case "assistant":
			if strings.Contains(line, `"id":"tc-p2-read"`) {
				order = append(order, "p2_tool")
			}
		case "stream_event":
			if strings.Contains(line, `"已开始处理插话"`) {
				order = append(order, "p2_text")
			}
		case "result":
			order = append(order, "result")
			return true
		}
		return false
	})
	want := []string{"u2_started", "p2_tool", "p2_text", "result"}
	if !slices.Equal(order, want) {
		t.Fatalf("后台工具未完成期间 P2 输出事件顺序 = %v，期望 %v", order, want)
	}
}

// TestStepInjectHandoffKeepsWireOrderWhenPromptCallerWakesLate 验证 P1 的 session/prompt 应答与 P2 的后续通知背靠背到达时，
// 桥按到达顺序处理：即便等在 Call 上的协程醒得晚（用闸门拦住），P1 交棒也必须先于 P2 的工具调用生效，
// 使 u-2 的 started 排在 P2 新输出之前。
func TestStepInjectHandoffKeepsWireOrderWhenPromptCallerWakesLate(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	gate := make(chan struct{})
	var gateOnce sync.Once
	openGate := func() { gateOnce.Do(func() { close(gate) }) }
	t.Cleanup(openGate)
	h.b.RunOnLoop(func() {
		h.b.afterPromptReply = func(ts *turnState) {
			if ts.q.UUID == "u-1" {
				<-gate
			}
		}
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "挂后台定时"}})
	p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "tc-sched",
		"name":          "schedule",
		"status":        "in_progress",
		"rawInput":      map[string]any{"DurationSeconds": 480, "Prompt": "watchdog"},
	}))
	h.waitOut("schedule tool_use", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return ev["type"] == "assistant" && strings.Contains(string(b), `"id":"tc-sched"`)
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "先查文件再回复"}})
	p2Req := h.waitACP("P2 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
	})

	// 子进程背靠背发来 P1 结束与 P2 的工具调用、正文；P1 的调用协程被闸门拦住，模拟负载下晚醒。
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "tc-p2-read",
		"name":          "read_file",
		"status":        "in_progress",
		"rawInput":      map[string]any{"Path": "a.md"},
	}))
	h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "已开始处理插话"},
	}))

	var order []string
	h.waitOut("P2 text", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		switch ev["type"] {
		case "command_lifecycle":
			if ev["command_uuid"] == "u-2" && ev["state"] == "started" {
				order = append(order, "u2_started")
			}
		case "assistant":
			if strings.Contains(line, `"id":"tc-p2-read"`) {
				order = append(order, "p2_tool")
			}
		case "stream_event":
			if strings.Contains(line, `"已开始处理插话"`) {
				order = append(order, "p2_text")
				return true
			}
		}
		return false
	})
	openGate()
	if want := []string{"u2_started", "p2_tool", "p2_text"}; !slices.Equal(order, want) {
		t.Fatalf("P1 调用协程晚醒时事件顺序 = %v，期望 %v", order, want)
	}

	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("P2 result", func(ev map[string]any) bool { return ev["type"] == "result" })
}

func loadAgy1528ContractFrames(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "agy-1.5.28-per-turn-fork.jsonl"))
	if err != nil {
		t.Fatalf("读取 1.5.28 契约样本失败：%v", err)
	}
	frames := map[string]json.RawMessage{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var row struct {
			Kind  string          `json:"kind"`
			Frame json.RawMessage `json:"frame"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("解析契约样本行失败：%v (%s)", err, line)
		}
		frames[row.Kind] = row.Frame
	}
	return frames
}

// TestSessionForkWithMessageIDContract 用真实 agy 1.5.28 抓包帧验证：
// 1. agent_message_chunk/agent_thought_chunk 的 messageId 透出为 result.fork_message_id；
// 2. session/fork 带 ForkMessageID 时构造 _meta.jetbrains.air.fork.messageId 且与 _meta.antigravity.systemPrompt.append 共存；
// 3. session/fork 返回真实 -32602 错误时不污染 SessionID、不留空会话。
func TestSessionForkWithMessageIDContract(t *testing.T) {
	frames := loadAgy1528ContractFrames(t)

	// 1. 流式 messageId 透出为 result.fork_message_id
	t.Run("流式messageId透出为fork_message_id", func(t *testing.T) {
		const sid = "d7873be6-6665-48ab-97ba-0e71f0ee16b9"
		h := startInProcBridge(t, sid)
		h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "turn1"}})
		req := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

		var chunk map[string]any
		if err := json.Unmarshal(frames["turn1_agent_message_chunk"], &chunk); err != nil {
			t.Fatal(err)
		}
		h.sendACP(chunk)

		var promptRes struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(frames["turn1_prompt_result"], &promptRes); err != nil {
			t.Fatal(err)
		}
		h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": promptRes.Result})

		res := h.waitOut("turn1 result", func(ev map[string]any) bool { return ev["type"] == "result" })
		if got, _ := res["fork_message_id"].(string); got != "step-1" {
			t.Fatalf("result.fork_message_id = %q，期望 step-1（res=%v）", got, res)
		}
	})

	// 2. session/fork 带 ForkMessageID 与 SystemPrompt 共存，且成功消费后清空 opts.ForkMessageID
	t.Run("session_fork携带jetbrains_air_fork与systemPrompt共存", func(t *testing.T) {
		const srcSID = "d7873be6-6665-48ab-97ba-0e71f0ee16b9"
		h := startInProcBridge(t, "")
		h.b.agyDir = agystore.Dir(h.b.home)
		h.b.opts.Resume = srcSID
		h.b.opts.ForkSession = true
		h.b.opts.ForkMessageID = "step-1"
		h.b.opts.SystemPrompt = "extra instruction"
		h.b.supportsAppendSystemPrompt = true

		h.sendStdin(map[string]any{
			"type":       "control_request",
			"request_id": "init-fork",
			"request":    map[string]any{"subtype": "initialize"},
		})

		forkReq := h.waitACP("session/fork", func(m bridgekit.RPCMessage) bool { return m.Method == "session/fork" })
		var fp struct {
			SessionID string `json:"sessionId"`
			Meta      struct {
				Antigravity struct {
					SystemPrompt struct {
						Append string `json:"append"`
					} `json:"systemPrompt"`
				} `json:"antigravity"`
				JetBrains struct {
					Air struct {
						Fork struct {
							MessageID string `json:"messageId"`
						} `json:"fork"`
					} `json:"air"`
				} `json:"jetbrains"`
			} `json:"_meta"`
		}
		if err := json.Unmarshal(forkReq.Params, &fp); err != nil {
			t.Fatalf("解析 session/fork 参数失败：%v", err)
		}
		if fp.SessionID != srcSID || fp.Meta.JetBrains.Air.Fork.MessageID != "step-1" || fp.Meta.Antigravity.SystemPrompt.Append != "extra instruction" {
			t.Fatalf("session/fork _meta 不对：%+v", fp)
		}

		var forkRes struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(frames["fork_result"], &forkRes); err != nil {
			t.Fatal(err)
		}
		h.sendACP(map[string]any{"jsonrpc": "2.0", "id": forkReq.ID, "result": forkRes.Result})

		initResp := h.waitControlReply("init-fork")
		resp, _ := initResp["response"].(map[string]any)
		if resp["subtype"] != "success" {
			t.Fatalf("initialize 失败：%v", initResp)
		}
		if got := h.b.SessionID(); got != "b54d1a1c-c9ac-4e44-84fa-ad1ee0396a4e" {
			t.Fatalf("SessionID = %q，期望 b54d1a1c-c9ac-4e44-84fa-ad1ee0396a4e", got)
		}
		if h.b.opts.ForkMessageID != "" {
			t.Fatalf("session/fork 消费后应清空 opts.ForkMessageID，实际 %q", h.b.opts.ForkMessageID)
		}
	})

	// 3. session/fork 返回真实 -32602 错误时不设置 SessionID，不落盘空会话
	for _, errKind := range []string{"fork_error_invalid_id", "fork_error_out_of_range"} {
		t.Run(errKind, func(t *testing.T) {
			const srcSID = "d7873be6-6665-48ab-97ba-0e71f0ee16b9"
			h := startInProcBridge(t, "")
			h.b.agyDir = agystore.Dir(h.b.home)
			h.b.opts.Resume = srcSID
			h.b.opts.ForkSession = true
			h.b.opts.ForkMessageID = "nonexistent-msg-id-999"

			h.sendStdin(map[string]any{"type": "user", "uuid": "u-fail", "message": map[string]any{"content": "try fork"}})
			forkReq := h.waitACP("session/fork", func(m bridgekit.RPCMessage) bool { return m.Method == "session/fork" })

			var errFrame struct {
				Error json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal(frames[errKind], &errFrame); err != nil {
				t.Fatal(err)
			}
			h.sendACP(map[string]any{"jsonrpc": "2.0", "id": forkReq.ID, "error": errFrame.Error})

			res := h.waitOut("error result", func(ev map[string]any) bool { return ev["type"] == "result" })
			if res["is_error"] != true {
				t.Fatalf("预期失败 result，实际：%v", res)
			}
			if got := h.b.SessionID(); got != "" {
				t.Fatalf("session/fork 失败后 SessionID 应为空，实际 %q", got)
			}
			if entries, err := os.ReadDir(filepath.Join(h.b.agyDir, "brain")); err == nil && len(entries) != 0 {
				t.Fatalf("session/fork 失败不应残留空会话目录：%v", entries)
			}
		})
	}
}

// TestStepInjectDropsForkAnchorFromBeforeHandoff 验证单步插话交棒后，整轮结果挂在插话那条用户消息上，
// 分叉锚点只能取插话之后的消息号；插话后没有新消息号时不得沿用交棒前那一步。
func TestStepInjectDropsForkAnchorFromBeforeHandoff(t *testing.T) {
	for _, tc := range []struct {
		name    string
		p2MsgID string
		want    string
	}{
		{name: "插话后没有新消息号", p2MsgID: "", want: ""},
		{name: "插话后有新消息号", p2MsgID: "step-5", want: "step-5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := startInProcBridge(t, testQueueSID)
			h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "先讲一段"}})
			p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
			h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"messageId":     "step-3",
				"content":       map[string]any{"type": "text", "text": "第一步"},
			}))
			h.waitOut("P1 text", func(ev map[string]any) bool {
				b, _ := json.Marshal(ev)
				return ev["type"] == "stream_event" && strings.Contains(string(b), `"第一步"`)
			})

			h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "换个方向"}})
			p2Req := h.waitACP("P2 session/prompt", func(m bridgekit.RPCMessage) bool {
				return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1Req.ID)
			})
			h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
			h.waitOut("u-2 started", func(ev map[string]any) bool {
				return ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" && ev["state"] == "started"
			})
			if tc.p2MsgID != "" {
				h.sendACP(acpUpdateMsg(testQueueSID, map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"messageId":     tc.p2MsgID,
					"content":       map[string]any{"type": "text", "text": "第二步"},
				}))
			}
			h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
			res := h.waitOut("P2 result", func(ev map[string]any) bool { return ev["type"] == "result" })
			if got, _ := res["fork_message_id"].(string); got != tc.want {
				t.Fatalf("result.fork_message_id = %q，期望 %q", got, tc.want)
			}
		})
	}
}

// TestForkAnchorFallsBackToNewTranscriptStep 验证流里没带消息号时，按磁盘记录里新增的最大步号补分叉锚点；
// 记录没有新步号时不重复挂上一轮已报过的那一步。
func TestForkAnchorFallsBackToNewTranscriptStep(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	agyDir := t.TempDir()
	h.b.RunOnLoop(func() { h.b.agyDir = agyDir })
	tp := agystore.TranscriptPath(agyDir, testQueueSID)
	if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSteps := func(maxStep int) {
		var lines []string
		for i := 0; i <= maxStep; i++ {
			lines = append(lines, fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE"}`, i))
		}
		if err := os.WriteFile(tp, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	turn := func(uuid string) string {
		h.sendStdin(map[string]any{"type": "user", "uuid": uuid, "message": map[string]any{"content": uuid}})
		req := h.waitACP(uuid+" session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
		h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"stopReason": "end_turn"}})
		res := h.waitOut(uuid+" result", func(ev map[string]any) bool { return ev["type"] == "result" })
		got, _ := res["fork_message_id"].(string)
		return got
	}

	writeSteps(7)
	if got := turn("u-1"); got != "step-7" {
		t.Fatalf("第一轮 fork_message_id = %q，期望按磁盘记录补成 step-7", got)
	}
	if got := turn("u-2"); got != "" {
		t.Fatalf("记录没有新步号时 fork_message_id = %q，期望为空", got)
	}
}

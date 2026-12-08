package agybridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	if !slices.Contains(caps, any("interrupt_send_now_v1")) {
		t.Fatalf("initialize 应声明 interrupt_send_now_v1，实际 %v", caps)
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

func TestSteerConcurrentPromptHandoff(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)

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

	// 2) 运行中发 P2（先排队），再发 interrupt(send_now=true) 触发 steering
	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "改看重点"}},
		map[string]any{
			"type":       "control_request",
			"request_id": "steer-1",
			"request":    map[string]any{"subtype": "interrupt", "send_now": true, "message_uuid": "u-2"},
		},
	)
	p2Req := h.waitACP("P2 并发 session/prompt", func(m bridgekit.RPCMessage) bool {
		if m.Method == "session/cancel" {
			t.Fatal("并发 steering 不应退化为 session/cancel")
		}
		return m.Method == "session/prompt"
	})

	// 3) 模拟真实 agy 1.5.25 顺序：P1 约 3ms 后先返回 end_turn 交棒，原工具继续完成，最后模型输出并由 P2 返回 end_turn
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"id":      p1Req.ID,
		"result": map[string]any{
			"stopReason": "end_turn",
			"usage":      map[string]any{"inputTokens": 100, "outputTokens": 20},
		},
	})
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

	summary := collectSteerUntilResult(h, "steer-1", "u-2", "tc-1", "tool-ok")
	if !summary.delivering || !summary.u2Started || !summary.toolResult {
		t.Fatalf("steering 关键事件缺失：%+v", summary)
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

type steerEventSummary struct {
	delivering bool
	u2Started  bool
	toolResult bool
	msgID      string
	result     map[string]any
}

func collectSteerUntilResult(h *inProcBridge, steerReqID, u2UUID, toolID, toolText string) steerEventSummary {
	var out steerEventSummary
	for out.result == nil {
		ev := h.waitOut("steering 后续事件", func(map[string]any) bool { return true })
		switch ev["type"] {
		case "control_response":
			resp, _ := ev["response"].(map[string]any)
			body, _ := resp["response"].(map[string]any)
			if resp["request_id"] == steerReqID && body["send_now"] == "delivering" {
				out.delivering = true
			}
		case "command_lifecycle":
			if ev["command_uuid"] == u2UUID && ev["state"] == "started" {
				out.u2Started = true
			}
		case "user":
			b, _ := json.Marshal(ev)
			if strings.Contains(string(b), `"tool_use_id":"`+toolID+`"`) && strings.Contains(string(b), toolText) {
				out.toolResult = true
			}
		case "stream_event":
			se, _ := ev["event"].(map[string]any)
			msg, _ := se["message"].(map[string]any)
			if se["type"] == "message_start" && msg != nil {
				out.msgID, _ = msg["id"].(string)
			}
		case "result":
			out.result = ev
		}
	}
	return out
}

func TestSteerCancelDuringDualPrompt(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "长任务"}})
	p1Req := h.waitACP("P1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "插话"}},
		map[string]any{
			"type":       "control_request",
			"request_id": "steer-cancel",
			"request":    map[string]any{"subtype": "interrupt", "send_now": true, "message_uuid": "u-2"},
		},
	)
	p2Req := h.waitACP("P2 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	// P1 先以 end_turn 交棒
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1Req.ID, "result": map[string]any{"stopReason": "end_turn"}})

	// 用户发普通 interrupt 取消整轮
	h.sendStdin(map[string]any{
		"type":       "control_request",
		"request_id": "cancel-1",
		"request":    map[string]any{"subtype": "interrupt"},
	})
	h.waitACP("session/cancel", func(m bridgekit.RPCMessage) bool { return m.Method == "session/cancel" })

	// P2 返回 cancelled（正常 result）
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2Req.ID, "result": map[string]any{"stopReason": "cancelled"}})

	res := h.waitOut("cancelled result", func(ev map[string]any) bool { return ev["type"] == "result" })
	if res["stop_reason"] != "cancelled" {
		t.Fatalf("取消后 stop_reason = %v，期望 cancelled", res["stop_reason"])
	}

	// 取消结束后，后续新消息应正常启动新轮次
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-3", "message": map[string]any{"content": "下一轮"}})
	p3Req := h.waitACP("P3 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p3Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("P3 result", func(ev map[string]any) bool { return ev["type"] == "result" })
}

func TestSteerChainedReverseOrderAndNothingWaiting(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)

	// 空队列时 send_now 应答 nothing_waiting
	h.sendStdin(map[string]any{
		"type":       "control_request",
		"request_id": "empty-steer",
		"request":    map[string]any{"subtype": "interrupt", "send_now": true, "message_uuid": "missing"},
	})
	emptyResp := h.waitOut("nothing_waiting", func(ev map[string]any) bool {
		if ev["type"] != "control_response" {
			return false
		}
		resp, _ := ev["response"].(map[string]any)
		return resp["request_id"] == "empty-steer"
	})
	if emptyResp["response"].(map[string]any)["response"].(map[string]any)["send_now"] != "nothing_waiting" {
		t.Fatalf("空队列应答不对：%v", emptyResp)
	}

	// 连续交棒：P1 -> P2 -> P3，且另排队一条 P4；逆序返回 P3 -> P2 -> P1
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "P1"}})
	p1Req := h.waitACP("P1", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.waitOut("P1 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "P2"}},
		map[string]any{"type": "control_request", "request_id": "s2", "request": map[string]any{"subtype": "interrupt", "send_now": true, "message_uuid": "u-2"}},
	)
	p2Req := h.waitACP("P2", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-3", "message": map[string]any{"content": "P3"}},
		map[string]any{"type": "control_request", "request_id": "s3", "request": map[string]any{"subtype": "interrupt", "send_now": true, "message_uuid": "u-3"}},
	)
	p3Req := h.waitACP("P3", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	// 排队 P4，不 steer；只有 P1/P2/P3 全部释放后才应发出 P4
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-4", "message": map[string]any{"content": "P4"}})

	// 逆序先返回 P3（活跃轮次），发唯一 result；再返回 P2、P1（已交棒，不发 result）
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p3Req.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("P3 result", func(ev map[string]any) bool { return ev["type"] == "result" })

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

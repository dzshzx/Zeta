package agybridge

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestACPPlanEmitsSystemFrameWithoutBreakingTextStream(t *testing.T) {
	const sid = "11111111-2222-3333-4444-555555555556"
	h := startInProcBridgeWithOpts(t, "", RunOptions{
		Options: bridgekit.Options{Title: "计划测试"},
	})

	h.sendStdin(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})
	newReq := h.waitACP("session/new", func(m bridgekit.RPCMessage) bool { return m.Method == "session/new" })
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": newReq.ID,
		"result": map[string]any{
			"sessionId": sid,
			"configOptions": []any{
				map[string]any{"id": "model", "currentValue": "gemini-4-pro"},
			},
		},
	})
	_ = h.waitControlReply("init-1")

	h.sendStdin(map[string]any{
		"type":    "user",
		"uuid":    "u-1",
		"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "按计划推进"}}},
	})
	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	// 正在流式输出正文期间穿插 ACP plan 通知（含 priority、多态状态与空白项）
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"type": "text", "text": "前半段"},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "plan",
				"entries": []any{
					map[string]any{"content": " 调研代码 ", "status": "done", "priority": "high"},
					map[string]any{"content": "失败步骤", "status": "failed"},
					map[string]any{"content": "跳过步骤", "status": "skipped"},
					map[string]any{"content": "取消步骤", "status": "cancelled"},
					map[string]any{"content": "实现逻辑", "status": "in_progress", "priority": "medium"},
					map[string]any{"content": "   ", "status": "pending"},
					map[string]any{"content": "运行测试", "status": "pending", "priority": "low"},
					map[string]any{"content": "未知状态默认待办", "status": "queued"},
				},
			},
		},
	})
	// 缺少 entries 或全为空白项的异常 plan 帧应静默忽略
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update":    map[string]any{"sessionUpdate": "plan"},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "plan",
				"entries":       []any{map[string]any{"content": "   ", "status": "pending"}},
			},
		},
	})
	// 继续输出同一段正文
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"type": "text", "text": "后半段"},
			},
		},
	})
	// 空 entries 显式清空计划
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "plan",
				"entries":       []any{},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": promptReq.ID,
		"result": map[string]any{"stopReason": "end_turn"},
	})

	var (
		planFrames      [][]sessionproto.Todo
		textBlockStarts int
		assistantTexts  []string
	)
	h.waitOut("result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		if strings.Contains(line, `"tool_use"`) || strings.Contains(line, `"TodoWrite"`) {
			t.Fatalf("ACP plan 不得伪造 tool_use 或 TodoWrite：%s", line)
		}
		switch ev["type"] {
		case "system":
			if ev["subtype"] == "plan_updated" {
				var parsed struct {
					Todos []sessionproto.Todo `json:"todos"`
				}
				if err := json.Unmarshal(b, &parsed); err != nil {
					t.Fatalf("解析 plan_updated 失败：%v（%s）", err, line)
				}
				planFrames = append(planFrames, parsed.Todos)
			}
		case "stream_event":
			inner, _ := ev["event"].(map[string]any)
			if inner["type"] == "content_block_start" {
				blk, _ := inner["content_block"].(map[string]any)
				if blk["type"] == "text" {
					textBlockStarts++
				}
			}
		case "assistant":
			msg, _ := ev["message"].(map[string]any)
			blocks, _ := msg["content"].([]any)
			for _, rawBlk := range blocks {
				blk, _ := rawBlk.(map[string]any)
				if blk["type"] == "text" {
					text, _ := blk["text"].(string)
					assistantTexts = append(assistantTexts, text)
				}
			}
		case "result":
			return true
		}
		return false
	})

	if len(planFrames) != 2 {
		t.Fatalf("期望收到 2 帧 plan_updated（有效计划 + 显式清空），实际 %d：%#v", len(planFrames), planFrames)
	}
	wantFirst := []sessionproto.Todo{
		{Key: "plan-0", Content: "调研代码", ActiveForm: "调研代码", Status: sessionproto.TodoCompleted},
		{Key: "plan-1", Content: "失败步骤", ActiveForm: "失败步骤", Status: sessionproto.TodoCompleted},
		{Key: "plan-2", Content: "跳过步骤", ActiveForm: "跳过步骤", Status: sessionproto.TodoCompleted},
		{Key: "plan-3", Content: "取消步骤", ActiveForm: "取消步骤", Status: sessionproto.TodoCompleted},
		{Key: "plan-4", Content: "实现逻辑", ActiveForm: "实现逻辑", Status: sessionproto.TodoInProgress},
		{Key: "plan-5", Content: "运行测试", ActiveForm: "运行测试", Status: sessionproto.TodoPending},
		{Key: "plan-6", Content: "未知状态默认待办", ActiveForm: "未知状态默认待办", Status: sessionproto.TodoPending},
	}
	if !reflect.DeepEqual(planFrames[0], wantFirst) {
		t.Fatalf("首帧 plan_updated 内容不符：\ngot:  %#v\nwant: %#v", planFrames[0], wantFirst)
	}
	if planFrames[1] == nil || len(planFrames[1]) != 0 {
		t.Fatalf("第二帧 plan_updated 应为非 nil 空切片，实际 %#v", planFrames[1])
	}
	if textBlockStarts != 1 {
		t.Fatalf("plan 通知不得打断正文文本块：text content_block_start 次数 = %d，期望 1", textBlockStarts)
	}
	if !reflect.DeepEqual(assistantTexts, []string{"前半段后半段"}) {
		t.Fatalf("正文文本被拆断：assistantTexts = %#v，期望 [\"前半段后半段\"]", assistantTexts)
	}
}

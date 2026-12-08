package conv

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestBoostNestedSubagentPromptLabelAndAgentCallFallback(t *testing.T) {
	const (
		rootID  = "f3929e14-b14c-4169-9fca-fab9dc9dbd57"
		coordID = "4bf93756-f139-48fa-b936-80fe253561cf"
		l0ID    = "926eee31-9974-428c-8c78-6583a58525ef"
	)
	subagentCalls := map[string]SubagentResult{
		"call_boost_1": {
			File:   "/tmp/coord.jsonl",
			Meta:   SubagentMeta{AgentID: coordID, AgentType: "DeepCoder", Description: "Zeta Boost Adapter"},
			Offset: 100,
			Line:   2,
			Events: []SubagentEvent{
				{
					Type:   "user",
					Prompt: true,
					Message: transcript.Message{
						Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "**Task**: /boost fix bug"}}},
					},
				},
				{
					Type: "assistant",
					Message: transcript.Message{
						ID:    "agy-msg-2",
						Model: "gemini-4-neon-high",
						Content: transcript.Content{Blocks: []transcript.Block{{
							Type:  "tool_use",
							ID:    "agy-" + coordID + "-2-0",
							Name:  "invoke_subagent",
							Input: json.RawMessage(`{"TypeName":"DeepCoderWorkerL0","Role":"Layer 0 Coding Worker","Prompt":"Fix the bug in calc.go"}`),
						}}},
					},
				},
			},
		},
		"agy-" + coordID + "-2-0": {Missing: true},
	}

	h := newAgyHarness(t, func(d *Deps) {
		d.Store.Subagent = func(req SubagentRequest) (SubagentResult, error) {
			if out, ok := subagentCalls[req.ToolUse]; ok {
				return out, nil
			}
			return SubagentResult{Missing: true}, nil
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/boost fix bug"})
	c, l := h.conv(1, "a"), h.link(0)

	// 1. 来自嵌套 L0 worker 的权限请求保留 agent_label，不退回通用“后台子代理”
	h.feed(c, l,
		initLine(rootID),
		`{"type":"control_request","request_id":"agy-perm-1","request":{"subtype":"can_use_tool","tool_name":"run_command","tool_use_id":"`+l0ID+`:call_1","input":{"CommandLine":"go test ./..."},"agent_id":"`+l0ID+`","agent_label":"Layer 0 Coding Worker"}}`,
	)
	promptsJSON := stringify(h.state(1, "prompts"))
	if !strings.Contains(promptsJSON, `"agent_label":"Layer 0 Coding Worker"`) {
		t.Fatalf("嵌套子代理权限确认未保留 agent_label: %s", promptsJSON)
	}
	if strings.Contains(promptsJSON, `"agent_label_code":"promptBackgroundSubagent"`) {
		t.Fatalf("不应回退到通用 agent_label_code: %s", promptsJSON)
	}

	// 2. 先 watch 一级子代理 DeepCoder，再 watch 其内部发起的二级子代理 L0（记录尚未写入文件）
	fastPace(c)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "call_boost_1", "watch": true})
	waitFor(t, "一级子代理加载完成", func() bool {
		_, last := h.subagentView(1, "call_boost_1")
		return last != nil && last["loaded"] == true
	})

	nestedID := "agy-" + coordID + "-2-0"
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": nestedID, "watch": true})
	var msg map[string]any
	waitFor(t, "二级子代理从父子代理记录回填概要", func() bool {
		_, last := h.subagentView(1, nestedID)
		if last == nil {
			return false
		}
		meta, _ := last["meta"].(map[string]any)
		if meta != nil && meta["description"] == "Layer 0 Coding Worker" {
			msg = last
			return true
		}
		return false
	})
	meta, _ := msg["meta"].(map[string]any)
	if meta["agent_type"] != "DeepCoderWorkerL0" || msg["prompt"] != "Fix the bug in calc.go" {
		b, _ := json.Marshal(msg)
		t.Fatalf("二级子代理未从父子代理记录回填概要与指令: %s", string(b))
	}

	// 3. L1 正在被查看时，L2 发出带独立 parent_tool_use_id=l0ID 的工具调用与结果：
	//    不得污染 L1 查看页，同时应自动清理对应权限请求。
	h.feed(c, l,
		`{"type":"assistant","parent_tool_use_id":"`+l0ID+`","message":{"id":"agy-sub-`+l0ID+`-1","model":"gemini-4-neon-high","content":[{"type":"tool_use","id":"`+l0ID+`:call_1","name":"run_command","input":{"CommandLine":"go test ./..."}}]}}`,
		`{"type":"user","parent_tool_use_id":"`+l0ID+`","message":{"content":[{"type":"tool_result","tool_use_id":"`+l0ID+`:call_1","is_error":false,"content":"ok"}]}}`,
	)
	if promptsAfter := stringify(h.state(1, "prompts")); promptsAfter != "[]" {
		t.Fatalf("L2 tool_result 应清理对应权限确认，实际 prompts=%s", promptsAfter)
	}
	_, coordLast := h.subagentView(1, "call_boost_1")
	if strings.Contains(stringify(coordLast), "run_command") {
		t.Fatalf("L2 工具调用不应污染 L1 Coordinator 查看页: %s", stringify(coordLast))
	}
}

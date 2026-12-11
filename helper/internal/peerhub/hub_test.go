package peerhub

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func callTool(t *testing.T, h *Hub, host, name string, args map[string]any) (text string, isErr bool) {
	t.Helper()
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      name,
			"arguments": args,
		},
	})
	raw, _ := json.Marshal(map[string]any{
		"host":    host,
		"message": json.RawMessage(msg),
	})
	v, err := h.Request(nil, core.Request{Method: "peer.call", Raw: raw})
	if err != nil {
		t.Fatalf("peer.call 失败: %v", err)
	}
	resMap := v.(map[string]any)
	respBytes := resMap["response"].(json.RawMessage)
	var rpc struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(respBytes, &rpc); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(rpc.Result.Content) > 0 {
		text = rpc.Result.Content[0].Text
	}
	return text, rpc.Result.IsError
}

func TestToolDefinitionsExposeOnlyTwoTools(t *testing.T) {
	defs := ToolDefinitions()
	if len(defs) != 2 {
		t.Fatalf("zeta-peers 只应暴露 2 个工具，got=%d", len(defs))
	}
	names := map[string]bool{}
	for _, d := range defs {
		var item struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(d, &item); err != nil {
			t.Fatal(err)
		}
		names[item.Name] = true
	}
	if !names["list_conversations"] || !names["send_to_conversation"] {
		t.Fatalf("工具清单应仅含 list_conversations 与 send_to_conversation，got=%v", names)
	}
}

func TestListConversationsFiltersClaudeNativePeers(t *testing.T) {
	h := New(Options{
		ZetaName: "zeta",
		SenderByHostKey: func(key string) (conv.PeerConvSummary, bool) {
			if key == "hk-c1" {
				return conv.PeerConvSummary{
					SessionID: "c1",
					Harness:   sessionproto.HarnessClaude,
					Title:     "Claude 主对话",
				}, true
			}
			return conv.PeerConvSummary{}, false
		},
		ActiveConvs: func() []conv.PeerConvSummary {
			return []conv.PeerConvSummary{
				{SessionID: "c1", Harness: sessionproto.HarnessClaude, Title: "Claude 主对话", State: "answering"},
				{SessionID: "c2", Harness: sessionproto.HarnessClaude, Title: "Claude 在线对等", State: "idle"},
				{SessionID: "a1", Harness: sessionproto.HarnessAgy, Title: "Agy 助手", State: "idle"},
				{SessionID: "x1", Harness: sessionproto.HarnessCodex, Title: "Codex 审查", State: "answering"},
			}
		},
		LiveClaudePeers: func() map[string]bool {
			return map[string]bool{"c1": true, "c2": true}
		},
	})

	text, isErr := callTool(t, h, "zeta/hk-c1", "list_conversations", map[string]any{})
	if isErr {
		t.Fatalf("不应报错: %s", text)
	}
	var listed struct {
		Conversations []listedPeer `json:"conversations"`
	}
	if err := json.Unmarshal([]byte(text), &listed); err != nil {
		t.Fatalf("解析 list_conversations 结果失败: %v", err)
	}
	ids := map[string]bool{}
	for _, c := range listed.Conversations {
		ids[c.SessionID] = true
	}
	if ids["c1"] {
		t.Fatalf("不应列出调用方自身: %s", text)
	}
	if ids["c2"] {
		t.Fatalf("Claude 调用方默认应过滤原生可达的在线 Claude 会话 c2: %s", text)
	}
	if !ids["a1"] || !ids["x1"] {
		t.Fatalf("应包含跨 CLI 目标 a1 与 x1: %s", text)
	}

	// 显式 include_native_claude=true 时返回 c2
	textAll, isErr := callTool(t, h, "zeta/hk-c1", "list_conversations", map[string]any{"include_native_claude": true})
	if isErr || !strings.Contains(textAll, `"c2"`) {
		t.Fatalf("显式 include_native_claude 应返回 c2: %s", textAll)
	}
}

func TestSendAndRulesDeny(t *testing.T) {
	var delivered conv.PeerDeliveryRequest
	var deliveredTo string
	h := New(Options{
		ZetaName: "zeta",
		SenderByHostKey: func(key string) (conv.PeerConvSummary, bool) {
			switch key {
			case "hk-a1":
				return conv.PeerConvSummary{
					SessionID:   "a1",
					Harness:     sessionproto.HarnessAgy,
					Title:       "Agy 规划",
					AutoApprove: false,
					HopCount:    2,
				}, true
			case "hk-denied":
				return conv.PeerConvSummary{
					SessionID: "a2",
					Harness:   sessionproto.HarnessAgy,
					Denied:    map[string]bool{"send_to_conversation": true},
				}, true
			}
			return conv.PeerConvSummary{}, false
		},
		LookupSession: func(sid string) (SessionEntry, bool) {
			if sid == "x1" {
				return SessionEntry{SessionID: "x1", Harness: sessionproto.HarnessCodex, Title: "Codex 实现", Cwd: "/repo"}, true
			}
			return SessionEntry{}, false
		},
		Deliver: func(sid, _, _, harness, title string, req conv.PeerDeliveryRequest) (conv.PeerDeliveryResult, error) {
			deliveredTo = sid
			delivered = req
			return conv.PeerDeliveryResult{Status: "queued_for_open", SessionID: sid, Harness: harness, Title: title}, nil
		},
	})

	text, isErr := callTool(t, h, "zeta/hk-a1", "send_to_conversation", map[string]any{
		"target_session_id": "x1",
		"message":           "请跑一次测试",
	})
	if isErr || !strings.Contains(text, `"queued_for_open"`) {
		t.Fatalf("send 失败: isErr=%v text=%s", isErr, text)
	}
	if deliveredTo != "x1" || delivered.From.Harness != sessionproto.HarnessAgy || delivered.FromHop != 2 {
		t.Fatalf("投递参数不符: to=%s req=%+v", deliveredTo, delivered)
	}

	// 缺失 ZETA_HOST 时应给出清晰错误提示
	errText, isErr := callTool(t, h, "", "list_conversations", map[string]any{})
	if !isErr || !strings.Contains(errText, "ZETA_HOST") {
		t.Fatalf("缺 ZETA_HOST 应返回错误: isErr=%v text=%s", isErr, errText)
	}

	// rules 禁止 send_to_conversation 时拦截 send，但放行 list_conversations
	denyText, isErr := callTool(t, h, "zeta/hk-denied", "send_to_conversation", map[string]any{
		"target_session_id": "x1",
		"message":           "被禁消息",
	})
	if !isErr || !strings.Contains(denyText, "禁用") {
		t.Fatalf("被 rules 禁止的 send 应返回错误: isErr=%v text=%s", isErr, denyText)
	}
	if _, isErr := callTool(t, h, "zeta/hk-denied", "list_conversations", map[string]any{}); isErr {
		t.Fatalf("未被禁止的 list_conversations 应放行")
	}

	// 不暴露读取历史工具
	if _, isErr := callTool(t, h, "zeta/hk-a1", "read_conversation_recent", map[string]any{"target_session_id": "x1"}); !isErr {
		t.Fatalf("不应暴露 read_conversation_recent 工具")
	}
}

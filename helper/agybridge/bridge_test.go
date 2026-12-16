package agybridge

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/usage"
)

func TestBridgeEndToEndWithInProcACP(t *testing.T) {
	const sid = "11111111-2222-3333-4444-555555555555"
	t.Setenv(compactOverrideEnv, "400K")
	h := startInProcBridgeWithOpts(t, "", RunOptions{
		Options: bridgekit.Options{Title: "测试对话"},
	})

	h.sendStdin(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})
	newReq := h.waitACP("session/new", func(m bridgekit.RPCMessage) bool { return m.Method == "session/new" })
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate":     "available_commands_update",
				"availableCommands": []any{map[string]any{"name": "compact", "description": "Compact context"}},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": newReq.ID,
		"result": map[string]any{
			"sessionId": sid,
			"configOptions": []any{
				map[string]any{"id": "model", "currentValue": "gemini-4-pro", "options": []any{map[string]any{"value": "gemini-4-pro", "name": "Gemini 4 Pro"}}},
				map[string]any{"id": "thought_level", "currentValue": "high", "options": []any{map[string]any{"value": "high", "name": "High"}}},
				map[string]any{"id": "mode", "currentValue": "default", "options": []any{map[string]any{"value": "default", "name": "Default"}, map[string]any{"value": "auto", "name": "Auto"}}},
			},
		},
	})

	initEv := h.waitControlReply("init-1")
	initLine, _ := json.Marshal(initEv)
	if !strings.Contains(string(initLine), `"gemini-4-pro"`) || !strings.Contains(string(initLine), `"compact"`) {
		t.Fatalf("init response missing model or command: %s", initLine)
	}

	h.sendStdin(map[string]any{
		"type":    "user",
		"uuid":    "u-1",
		"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "修改 a.go"}}},
	})
	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{"sessionId": sid, "update": map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "Thinking..."}}},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "tool_call", "toolCallId": "tc-1", "title": "edit_file",
				"kind": "edit", "status": "in_progress",
				"rawInput": map[string]any{"Path": "a.go", "Target": "old", "Replacement": "new"},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": 99, "method": "session/request_permission",
		"params": map[string]any{
			"sessionId": sid,
			"toolCall": map[string]any{
				"toolCallId": "tc-1", "title": "Edit a.go", "kind": "edit",
				"rawInput": map[string]any{"Path": "a.go", "Target": "old", "Replacement": "new"},
			},
			"options": []any{
				map[string]any{"optionId": "opt-allow", "name": "Allow", "kind": "allow_once"},
				map[string]any{"optionId": "opt-deny", "name": "Deny", "kind": "reject_once"},
			},
		},
	})

	tracker := usage.New()
	var sawPerm, sawPatch, sawAnswer, sawResult bool
	permEv := h.waitOut("can_use_tool", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		tracker.Observe(b)
		if strings.Contains(string(b), `"type":"thinking"`) && !strings.Contains(string(b), `"fold":true`) {
			t.Fatalf("thinking event missing fold:true: %s", b)
		}
		return ev["type"] == "control_request"
	})
	sawPerm = true
	h.sendStdin(allowResponseLine(permEv["request_id"].(string)))

	permReply := h.waitACP("perm reply", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "99" })
	if !strings.Contains(string(permReply.Result), `"opt-allow"`) {
		t.Fatalf("expected opt-allow, got %s", permReply.Result)
	}

	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "tool_call_update", "toolCallId": "tc-1", "status": "completed",
				"content": []any{map[string]any{"type": "diff", "path": "a.go", "oldText": "line1\nold\n", "newText": "line1\nnew\n"}},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{"sessionId": sid, "update": map[string]any{"sessionUpdate": "usage_update", "used": 12000, "size": 1048576}},
	})
	for _, chunk := range []string{"[说明](file:///repo/README.md#L", "5) [包](out/", "app.zip)"} {
		h.sendACP(map[string]any{
			"jsonrpc": "2.0", "method": "session/update",
			"params": map[string]any{"sessionId": sid, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": chunk}}},
		})
	}
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": promptReq.ID,
		"result": map[string]any{
			"stopReason": "end_turn",
			"usage":      map[string]any{"inputTokens": 10000, "cachedReadTokens": 2000, "outputTokens": 100, "thoughtTokens": 50},
		},
	})

	h.waitOut("result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		tracker.Observe(b)
		if strings.Contains(line, `"structuredPatch"`) {
			sawPatch = true
		}
		if ev["type"] == "assistant" && strings.Contains(line, `"[说明](file:///repo/README.md#L5) [包](out/app.zip)"`) {
			sawAnswer = true
		}
		if ev["type"] == "result" {
			sawResult = strings.Contains(line, `"contextWindow":400000`)
			return true
		}
		return false
	})

	if !sawPerm || !sawPatch || !sawAnswer || !sawResult {
		t.Fatalf("missing events: perm=%v patch=%v answer=%v result=%v", sawPerm, sawPatch, sawAnswer, sawResult)
	}
	snap := tracker.Snapshot(nil)
	if snap.ContextTokens == nil || *snap.ContextTokens != 12000 {
		t.Fatalf("上下文占用应为 usage_update 的 12000，实际 %+v", snap)
	}
	wantTotal := usage.Tokens{Input: 10000, Output: 100, CacheRead: 2000, CacheWrite: 0}
	if snap.Total != wantTotal {
		t.Fatalf("本轮累计用量 = %+v，应为 %+v", snap.Total, wantTotal)
	}
}

func TestAccumulateUsageMatchesAgySemantics(t *testing.T) {
	b := &bridge{}
	// agy ACP 里 inputTokens 已扣掉缓存命中、outputTokens 已包含 thoughtTokens。
	pr := acpPromptResult{Usage: &acpUsage{
		InputTokens:       9323,
		CachedReadTokens:  25247,
		CachedWriteTokens: 0,
		OutputTokens:      413,
		ThoughtTokens:     95,
	}}
	inTok, outTok, cacheRead, cacheWrite := b.accumulateUsageLocked(pr)
	if inTok != 9323 || outTok != 413 || cacheRead != 25247 || cacheWrite != 0 {
		t.Fatalf("got (%d,%d,%d,%d), want (9323,413,25247,0)", inTok, outTok, cacheRead, cacheWrite)
	}

	pr2 := acpPromptResult{Usage: &acpUsage{
		InputTokens:   500,
		OutputTokens:  0,
		ThoughtTokens: 120,
	}}
	in2, out2, _, _ := b.accumulateUsageLocked(pr2)
	if in2 != 500 || out2 != 120 {
		t.Fatalf("fallback got (%d,%d), want (500,120)", in2, out2)
	}
}

func TestBridgeConcurrentInitAndUnpromptedCleanup(t *testing.T) {
	const (
		sid1 = "22222222-3333-4444-5555-000000000001"
		sid2 = "22222222-3333-4444-5555-000000000002"
	)

	home1 := t.TempDir()
	h1 := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: home1, Cwd: home1}})
	var newCount atomic.Int32
	go func() {
		for m := range h1.acpInCh {
			switch m.Method {
			case "session/new":
				newCount.Add(1)
				_ = os.MkdirAll(filepath.Join(home1, ".gemini/antigravity-cli/brain", sid1), 0o755)
				h1.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"sessionId": sid1, "configOptions": []any{}}})
			case "session/prompt":
				h1.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"stopReason": "end_turn"}})
			case "session/close":
				h1.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
			}
		}
	}()
	h1.sendStdin(
		map[string]any{"type": "control_request", "request_id": "i1", "request": map[string]any{"subtype": "initialize"}},
		map[string]any{"type": "user", "uuid": "u1", "message": map[string]any{"content": "hi"}},
	)
	h1.waitOut("result", func(ev map[string]any) bool { return ev["type"] == "result" })
	h1.sendStdin(map[string]any{"type": "control_request", "request_id": "e1", "request": map[string]any{"subtype": "end_session"}})
	h1.waitControlReply("e1")
	h1.close()

	if got := newCount.Load(); got != 1 {
		t.Fatalf("session/new count = %d, want 1", got)
	}
	if _, err := os.Stat(filepath.Join(home1, ".gemini/antigravity-cli/brain", sid1)); err != nil {
		t.Fatalf("prompted session brain should remain: %v", err)
	}

	home2 := t.TempDir()
	h2 := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: home2, Cwd: home2}})
	go func() {
		for m := range h2.acpInCh {
			switch m.Method {
			case "session/new":
				_ = os.MkdirAll(filepath.Join(home2, ".gemini/antigravity-cli/brain", sid2), 0o755)
				h2.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"sessionId": sid2, "configOptions": []any{}}})
			case "session/close":
				h2.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
			}
		}
	}()
	h2.sendStdin(map[string]any{"type": "control_request", "request_id": "i2", "request": map[string]any{"subtype": "initialize"}})
	h2.waitControlReply("i2")
	h2.sendStdin(map[string]any{"type": "control_request", "request_id": "e2", "request": map[string]any{"subtype": "end_session"}})
	h2.waitControlReply("e2")
	h2.close()

	entries, _ := os.ReadDir(filepath.Join(home2, ".gemini/antigravity-cli/brain"))
	if len(entries) != 0 {
		t.Fatalf("unprompted session brain was not cleaned up: %v", entries)
	}
}

func TestBridgeModeMappingSystemPromptEffortTierAndSubagent(t *testing.T) {
	const sid = "11111111-2222-3333-4444-555555555555"
	var reportedTier string
	h := startInProcBridgeWithOpts(t, "", RunOptions{
		Options: bridgekit.Options{
			PermissionMode: "acceptEdits",
			SystemPrompt:   "SYS_HINT_MARKER",
		},
		TierReporter: func(_ string, tier string) { reportedTier = tier },
	})
	h.b.supportsAppendSystemPrompt = true

	h.sendStdin(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})
	newReq := h.waitACP("session/new", func(m bridgekit.RPCMessage) bool { return m.Method == "session/new" })
	if !strings.Contains(string(newReq.Params), "SYS_HINT_MARKER") {
		t.Fatalf("systemPrompt should be in session/new _meta: %s", newReq.Params)
	}
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": newReq.ID,
		"result": map[string]any{
			"sessionId": sid,
			"models": map[string]any{
				"availableModels": []any{
					map[string]any{"modelId": "gemini-4-neon-low", "name": "Neon Low"},
					map[string]any{"modelId": "gemini-4-neon-high", "name": "Neon High"},
					map[string]any{"modelId": "gemini-4-neon-xhigh", "name": "Neon XHigh"},
					map[string]any{"modelId": "gpt-oss-120b-medium", "name": "GPT-OSS"},
				},
			},
			"configOptions": []any{
				map[string]any{
					"id": "model", "currentValue": "gemini-4-neon",
					"options": []any{
						map[string]any{"value": "gemini-4-neon", "name": "Gemini 4 Neon"},
						map[string]any{"value": "gpt-oss-120b-medium", "name": "GPT-OSS 120B"},
					},
				},
				map[string]any{
					"id": "mode", "currentValue": "accept-edits",
					"options": []any{
						map[string]any{"value": "default", "name": "Default"},
						map[string]any{"value": "accept-edits", "name": "Accept edits"},
					},
				},
			},
			"_meta": map[string]any{"antigravity": map[string]any{"tier": map[string]any{"name": "Google AI Ultra"}}},
		},
	})

	initEv := h.waitControlReply("init-1")
	initLineBytes, _ := json.Marshal(initEv)
	initLine := string(initLineBytes)
	if !strings.Contains(initLine, `"supportedEffortLevels":["low","high","xhigh"]`) ||
		!strings.Contains(initLine, `"supportsEffort":false`) ||
		!strings.Contains(initLine, `"current_permission_mode":"acceptEdits"`) {
		t.Fatalf("init checks failed: %s", initLine)
	}
	if reportedTier != "Google AI Ultra" {
		t.Fatalf("reportedTier = %q, want Google AI Ultra", reportedTier)
	}

	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "m-1", "request": map[string]any{"subtype": "set_permission_mode", "mode": "acceptEdits"}},
		map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "hello"}},
	)
	modeReq := h.waitACP("session/set_config_option", func(m bridgekit.RPCMessage) bool { return m.Method == "session/set_config_option" })
	if !strings.Contains(string(modeReq.Params), `"value":"accept-edits"`) || strings.Contains(string(modeReq.Params), `"value":"acceptEdits"`) {
		t.Fatalf("ACP mode mapping wrong: %s", modeReq.Params)
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": modeReq.ID, "result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": "accept-edits"}}}})

	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	if strings.Contains(string(promptReq.Params), "SYS_HINT_MARKER") {
		t.Fatalf("systemPrompt should not be prepended to user prompt when append is supported: %s", promptReq.Params)
	}

	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "tool_call", "toolCallId": "sub-1", "title": "invoke_subagent",
				"kind": "other", "status": "in_progress",
				"rawInput": map[string]any{"TypeName": "research", "Role": "Code Researcher", "Prompt": "inspect"},
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "tool_call_update", "toolCallId": "sub-1", "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "conversationId: 99999999-8888-7777-6666-555555555555\ndone"}}},
			},
		},
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var sawTaskStarted, sawAgentID, sawTaskNotif bool
	h.waitOut("result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		if strings.Contains(line, `"subtype":"task_started"`) && strings.Contains(line, `"task_id":"99999999-8888-7777-6666-555555555555"`) && strings.Contains(line, `"tool_use_id":"sub-1"`) {
			sawTaskStarted = true
		}
		if strings.Contains(line, `"agentId":"99999999-8888-7777-6666-555555555555"`) {
			sawAgentID = true
		}
		if strings.Contains(line, `"subtype":"task_notification"`) && strings.Contains(line, `"status":"completed"`) {
			sawTaskNotif = true
		}
		return ev["type"] == "result"
	})
	if !sawTaskStarted || !sawAgentID || !sawTaskNotif {
		t.Fatalf("subagent checks failed: started=%v agentId=%v notif=%v", sawTaskStarted, sawAgentID, sawTaskNotif)
	}
}

func TestInferToolNameTopLevelExitPlanMode(t *testing.T) {
	u := acpToolUpdate{
		ToolCallID: "tc-exit-plan",
		Name:       "exit_plan_mode",
		Title:      "Run exit_plan_mode",
		Kind:       "other",
		RawInput:   json.RawMessage(`{"plan":"step 1"}`),
	}
	if got := inferToolName(u); got != "exit_plan_mode" {
		t.Fatalf("inferToolName(top-level name) = %q, want exit_plan_mode", got)
	}

	uFallback := acpToolUpdate{
		ToolCallID: "tc-exit-plan-2",
		Title:      "Run exit_plan_mode",
		Kind:       "other",
		RawInput:   json.RawMessage(`{"plan":"step 1"}`),
	}
	if got := inferToolName(uFallback); got != "exit_plan_mode" {
		t.Fatalf("inferToolName(plan fallback) = %q, want exit_plan_mode", got)
	}
}

func TestBridgeClearDuringActiveTurnCancelsAndSerializes(t *testing.T) {
	const (
		sid1 = "aaaaaaaa-bbbb-cccc-dddd-000000000001"
		sid2 = "aaaaaaaa-bbbb-cccc-dddd-000000000002"
	)
	h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Title: "清空之前"}})
	if err := os.MkdirAll(filepath.Join(h.b.agyDir, "brain", sid2), 0700); err != nil {
		t.Fatal(err)
	}

	h.sendStdin(map[string]any{"type": "user", "uuid": "u1", "message": map[string]any{"content": "first turn"}})
	new1 := h.waitACP("first session/new", func(m bridgekit.RPCMessage) bool { return m.Method == "session/new" })
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": new1.ID, "result": map[string]any{"sessionId": sid1, "configOptions": []any{map[string]any{"id": "model", "currentValue": "gemini-4-pro"}}}})

	p1 := h.waitACP("first session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{"sessionId": sid1, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "working..."}}},
	})
	// 消息编号在 /clear 前后不能重复：核心按它把流式片段和终稿对上，重复会把新回答写进旧条目
	var msgIDs []string
	noteMsg := func(ev map[string]any) {
		if se, ok := ev["event"].(map[string]any); ok && se["type"] == "message_start" {
			msgIDs = append(msgIDs, se["message"].(map[string]any)["id"].(string))
		}
	}
	h.waitOut("working chunk", func(ev map[string]any) bool {
		noteMsg(ev)
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"working..."`)
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-queued", "message": map[string]any{"content": "should be cancelled"}})
	pStep := h.waitACP("step-inject session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1.ID)
	})
	h.sendStdin(
		map[string]any{"type": "user", "uuid": "u-clear", "message": map[string]any{"content": "/clear"}},
		map[string]any{"type": "user", "uuid": "u-after", "message": map[string]any{"content": "after clear"}},
	)

	cancelReq := h.waitACP("session/cancel", func(m bridgekit.RPCMessage) bool { return m.Method == "session/cancel" })
	if len(cancelReq.ID) != 0 || !strings.Contains(string(cancelReq.Params), sid1) {
		t.Fatalf("session/cancel should be notification for %s, got id=%s params=%s", sid1, cancelReq.ID, cancelReq.Params)
	}
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1.ID, "result": map[string]any{"stopReason": "cancelled"}})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": pStep.ID, "result": map[string]any{"stopReason": "cancelled"}})

	closeReq := h.waitACP("session/close", func(m bridgekit.RPCMessage) bool { return m.Method == "session/close" })
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": closeReq.ID, "result": map[string]any{}})

	new2 := h.waitACP("second session/new", func(m bridgekit.RPCMessage) bool { return m.Method == "session/new" })
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": new2.ID, "result": map[string]any{"sessionId": sid2, "configOptions": []any{map[string]any{"id": "model", "currentValue": "gemini-4-pro"}}}})

	p2 := h.waitACP("post-clear session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	if meta := agystore.ReadZetaMeta(h.b.agyDir, sid2); meta.Cwd == "" || meta.Title != "" {
		t.Fatalf("清空后记录未写入或继承了旧标题 %q", meta.Title)
	}
	if strings.Contains(string(p2.Params), "should be cancelled") {
		t.Fatalf("step-inject message before /clear should not run after /clear: %s", p2.Params)
	}
	if !strings.Contains(string(p2.Params), sid2) || !strings.Contains(string(p2.Params), "after clear") {
		t.Fatalf("post-clear prompt should run on %s: %s", sid2, p2.Params)
	}
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{"sessionId": sid2, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "fresh"}}},
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var (
		idx                 int
		sawQueuedCancel     bool
		sawQueuedFalseStart bool
		firstResultIdx      = -1
		resetIdx            = -1
		sid2Results         int
	)
	h.waitOut("second turn result", func(ev map[string]any) bool {
		noteMsg(ev)
		b, _ := json.Marshal(ev)
		line := string(b)
		cur := idx
		idx++
		switch {
		case strings.Contains(line, `"command_uuid":"u-queued"`) && strings.Contains(line, `"state":"cancelled"`):
			sawQueuedCancel = true
		case strings.Contains(line, `"command_uuid":"u-queued"`) && strings.Contains(line, `"state":"started"`):
			sawQueuedFalseStart = true
		case ev["type"] == "result" && strings.Contains(line, sid1):
			firstResultIdx = cur
		case ev["type"] == "conversation_reset":
			if !strings.Contains(line, `"new_conversation_id":"`+sid2+`"`) {
				t.Fatalf("unexpected reset event: %s", line)
			}
			resetIdx = cur
		case resetIdx >= 0 && ev["type"] == "result" && strings.Contains(line, sid2):
			sid2Results++
			return sid2Results == 2
		}
		return false
	})
	if !sawQueuedCancel {
		t.Fatal("queued message was not cancelled before /clear")
	}
	if sawQueuedFalseStart {
		t.Fatal("step-inject message cancelled by /clear must not emit command_lifecycle/started")
	}
	if firstResultIdx < 0 || resetIdx < 0 || firstResultIdx > resetIdx {
		t.Fatalf("expected old turn result (%d) strictly before conversation_reset (%d)", firstResultIdx, resetIdx)
	}
	if len(msgIDs) < 2 {
		t.Fatalf("expected message_start before and after /clear, got %v", msgIDs)
	}
	if slices.Contains(msgIDs[1:], msgIDs[0]) {
		t.Fatalf("message id reused after /clear: %v", msgIDs)
	}
}

func TestRunWithOptionsInProcessAndCancel(t *testing.T) {
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "fake-agy.sh")
	initLog := filepath.Join(tmp, "init.log")
	argvLog := filepath.Join(tmp, "argv.log")
	script := `#!/usr/bin/env bash
set -euo pipefail
printf 'ARGS=%s\nBROWSER=%s\n' "$*" "${BROWSER:-}" > "` + argvLog + `"
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '%s\n' "$line" >> "` + initLog + `"
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"Antigravity ACP Server","version":"1.5.32"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"11111111-2222-3333-4444-555555555555","configOptions":[{"id":"model","currentValue":"m1","options":[{"value":"m1","name":"M1"}]}],"_meta":{"antigravity":{"tier":{"name":"Pro Plan"}}}}}\n' "$id"
  fi
done
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var reportedTier string
	inR, inW := io.Pipe()
	defer inW.Close()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- RunWithOptions(ctx, RunOptions{
			Options: bridgekit.Options{
				Cwd:           tmp,
				Home:          tmp,
				ClientVersion: "9.9.9-inproc",
				UsageQuery: func(_ context.Context, home string) (json.RawMessage, error) {
					return json.RawMessage(`{"home":"` + home + `"}`), nil
				},
			},
			AgyBin: fakeBin,
			TierReporter: func(_ string, tier string) {
				reportedTier = tier
			},
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	_, _ = io.WriteString(inW, `{"type":"control_request","request_id":"i1","request":{"subtype":"initialize"}}`+"\n")
	_, _ = io.WriteString(inW, `{"type":"control_request","request_id":"u1","request":{"subtype":"get_usage"}}`+"\n")

	sc := bufio.NewScanner(outR)
	gotInit, gotUsage := false, false
	for !(gotInit && gotUsage) && sc.Scan() {
		line := sc.Text()
		if strings.Contains(line, `"request_id":"i1"`) {
			gotInit = true
		}
		if strings.Contains(line, `"request_id":"u1"`) && strings.Contains(line, tmp) {
			gotUsage = true
		}
	}
	if !gotInit || !gotUsage {
		t.Fatalf("missing replies: init=%v usage=%v", gotInit, gotUsage)
	}
	if reportedTier != "Pro Plan" {
		t.Fatalf("reportedTier = %q, want Pro Plan", reportedTier)
	}
	initBytes, _ := os.ReadFile(initLog)
	if !strings.Contains(string(initBytes), `"version":"9.9.9-inproc"`) {
		t.Fatalf("ClientVersion not forwarded in initialize: %s", string(initBytes))
	}
	argvBytes, err := os.ReadFile(argvLog)
	if err != nil {
		t.Fatalf("read argv.log: %v", err)
	}
	if !strings.Contains(string(argvBytes), "--disable-telemetry") || !strings.Contains(string(argvBytes), "BROWSER=true") {
		t.Fatalf("startACP missing expected args/env: %s", string(argvBytes))
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("RunWithOptions exit = %d, want 0", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunWithOptions did not exit after cancel")
	}
}

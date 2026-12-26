package phonehub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/fastgui"
)

func standardPhoneTools() []map[string]any {
	return []map[string]any{
		{"name": "screen", "description": "Read screen", "inputSchema": map[string]any{"type": "object"}},
		{"name": "tap", "description": "Tap UI", "inputSchema": map[string]any{"type": "object"}},
		{"name": "open_app", "description": "Open app", "inputSchema": map[string]any{"type": "object"}},
		{"name": "run_steps", "description": "Batch steps", "inputSchema": map[string]any{"type": "object"}},
		{"name": "wait", "description": "Wait", "inputSchema": map[string]any{"type": "object"}},
		{"name": "release_gui", "description": "Release GUI", "inputSchema": map[string]any{"type": "object"}},
		{"name": "show_to_user", "description": "Show to user", "inputSchema": map[string]any{"type": "object"}},
		{"name": "notifications", "description": "Read notifications", "inputSchema": map[string]any{"type": "object"}},
		{"name": "clipboard", "description": "Read clipboard", "inputSchema": map[string]any{"type": "object"}},
		{"name": "shell", "description": "Run shell", "inputSchema": map[string]any{"type": "object"}},
	}
}

func startScriptedOpenAIServer(t *testing.T, handler func(turn int, body map[string]any) map[string]any) *httptest.Server {
	t.Helper()
	var turn atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		n := int(turn.Add(1))
		resp := handler(n, body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func openAIToolCallsResp(calls ...map[string]any) map[string]any {
	return map[string]any{
		"choices": []map[string]any{
			{
				"finish_reason": "tool_calls",
				"message": map[string]any{
					"role":       "assistant",
					"content":    "",
					"tool_calls": calls,
				},
			},
		},
	}
}

func openAITextResp(text string) map[string]any {
	return map[string]any{
		"choices": []map[string]any{
			{
				"finish_reason": "stop",
				"message": map[string]any{
					"role":    "assistant",
					"content": text,
				},
			},
		},
	}
}

func makeToolCall(id, name string, args map[string]any) map[string]any {
	b, _ := json.Marshal(args)
	return map[string]any{
		"id":   id,
		"type": "function",
		"function": map[string]any{
			"name":      name,
			"arguments": string(b),
		},
	}
}

func extractMCPTextResult(t *testing.T, coreReply map[string]any) (text string, isError bool) {
	t.Helper()
	if ok, _ := coreReply["ok"].(bool); !ok {
		t.Fatalf("expected ok core reply, got %v", coreReply)
	}
	res := coreReply["result"].(map[string]any)
	resp := res["response"].(map[string]any)
	mcpRes := resp["result"].(map[string]any)
	isError, _ = mcpRes["isError"].(bool)
	content := mcpRes["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("MCP content must contain exactly 1 text block, got %d: %v", len(content), content)
	}
	blk := content[0].(map[string]any)
	if blk["type"] != "text" {
		t.Fatalf("MCP content block must be text only (no screenshots), got %v", blk)
	}
	text, _ = blk["text"].(string)
	return text, isError
}

func parsePushedToolCall(t *testing.T, push map[string]any) (reqID, toolName, messageID string, args map[string]any, rpcID any) {
	t.Helper()
	if push["type"] != "phone.call" {
		t.Fatalf("expected phone.call push, got %v", push)
	}
	reqID, _ = push["request_id"].(string)
	messageID, _ = push["message_id"].(string)
	msg := push["message"].(map[string]any)
	rpcID = msg["id"]
	params := msg["params"].(map[string]any)
	toolName, _ = params["name"].(string)
	args, _ = params["arguments"].(map[string]any)
	return reqID, toolName, messageID, args, rpcID
}

func sendPhoneToolReply(t *testing.T, prov *testConn, reqID string, rpcID any, blocks []map[string]any, isErr bool) {
	t.Helper()
	prov.send(t, map[string]any{
		"id":         "rp-" + reqID,
		"method":     "phone.reply",
		"request_id": reqID,
		"response": map[string]any{
			"jsonrpc": "2.0",
			"id":      rpcID,
			"result": map[string]any{
				"isError": isErr,
				"content": blocks,
			},
		},
	})
	if ok, _ := prov.readReply(t, "rp-"+reqID)["ok"].(bool); !ok {
		t.Fatalf("phone.reply failed for %s", reqID)
	}
}

func TestRequestIDHasInstancePrefixAndCancelIncludesRequestID(t *testing.T) {
	h1 := New(Options{ZetaName: "zeta"})
	h2 := New(Options{ZetaName: "zeta"})
	if h1.instPrefix == "" || h2.instPrefix == "" || h1.instPrefix == h2.instPrefix {
		t.Fatalf("expected distinct random instance prefixes, got %q and %q", h1.instPrefix, h2.instPrefix)
	}

	var mux core.Mux
	mux.Handle("phone.", h1)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d1", "tools": standardPhoneTools()})
	prov.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":         "c1",
		"method":     "phone.call",
		"client_key": "ext-1",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "wait"}},
	})
	push := prov.readMap(t)
	reqID, _ := push["request_id"].(string)
	pat := regexp.MustCompile(`^ph-[a-f0-9]+-[0-9]+$`)
	if !pat.MatchString(reqID) {
		t.Fatalf("request_id %q does not match ph-<inst>-<seq>", reqID)
	}

	_ = caller.c.Close()
	cancelPush := prov.readMap(t)
	if cancelPush["type"] != "phone.cancel" || cancelPush["request_id"] != reqID {
		t.Fatalf("expected phone.cancel with request_id=%q, got %v", reqID, cancelPush)
	}
}

func TestRunGUITaskEndToEndTextOnlyProgressMessageIDAndNonBlockingCore(t *testing.T) {
	fakeScreenshotB64 := base64.StdEncoding.EncodeToString([]byte("FAKE_JPEG_BINARY_PAYLOAD_NEVER_RETURN_TO_CALLER"))

	var modelTurn atomic.Int32
	srv := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
		modelTurn.Store(int32(turn))
		switch turn {
		case 1:
			// 同轮发出两个工具调用（第二个非 GUI 的 notifications 与第一个 screen），验证 OnStep 按模型轮去重。
			return openAIToolCallsResp(
				makeToolCall("tc1", "screen", map[string]any{}),
				makeToolCall("tc2", "notifications", map[string]any{}),
			)
		case 2:
			return openAIToolCallsResp(
				makeToolCall("tc3", "tap", map[string]any{"node": 0}),
			)
		case 3:
			return openAITextResp("已成功打开目标开关。")
		default:
			return openAITextResp("done")
		}
	})

	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Vision Primary",
		BaseURL:      srv.URL + "/v1",
		Model:        "vision-m1",
		MaxTurns:     5,
		StandbyCount: 1,
	})
	hub := New(Options{
		ZetaName: "zeta",
		FastGUI:  svc,
		Lookup: func(hostKey string, _ int) (conv.PhoneBinding, bool) {
			if hostKey == "hk-1" {
				return conv.PhoneBinding{ConvKey: "conv-1", HostKey: "hk-1", SessionID: "s1", Harness: "codex"}, true
			}
			return conv.PhoneBinding{}, false
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{
		"id":        "r1",
		"method":    "phone.register",
		"device_id": "dev-1",
		"tools":     standardPhoneTools(),
	})
	prov.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":     "gui-1",
		"method": "phone.call",
		"host":   "zeta/hk-1",
		"message": map[string]any{
			"jsonrpc": "2.0",
			"id":      42,
			"method":  "tools/call",
			"params": map[string]any{
				"name": "run_gui_task",
				"arguments": map[string]any{
					"task":        "打开开关",
					"max_turns":   3,
					"extra_tools": []string{"notifications"},
				},
			},
		},
	})

	// 1. 第 1 步 screen 到达手机端；期间在同一 caller 连接上再发 phone.tools，验证 core.Later 未阻塞读循环！
	req1, tool1, msgID1, args1, rpcID1 := parsePushedToolCall(t, prov.readMap(t))
	if tool1 != "screen" {
		t.Fatalf("step 1 tool = %q, want screen", tool1)
	}
	if !strings.HasPrefix(msgID1, "fg-") || !strings.HasSuffix(msgID1, "-t1") {
		t.Fatalf("step 1 message_id = %q, want fg-<taskID>-t1", msgID1)
	}
	if edge, _ := args1["image_max_edge"].(float64); int(edge) != 1056 {
		t.Fatalf("expected default image_max_edge=1056, got %v", args1["image_max_edge"])
	}
	if hub.Idle() {
		t.Fatal("hub.Idle() must be false while run_gui_task is in flight")
	}

	// 验证不阻塞 core.Server 读循环：立即在同一连接发 phone.tools 能立刻收到回包。
	caller.send(t, map[string]any{"id": "ping-tools", "method": "phone.tools"})
	toolsRep := caller.readReply(t, "ping-tools")
	if toolsRep["id"] != "ping-tools" || toolsRep["ok"] != true {
		t.Fatalf("core read loop blocked by run_gui_task: got %v", toolsRep)
	}

	// 手机回传文本 + 截图
	sendPhoneToolReply(t, prov, req1, rpcID1, []map[string]any{
		{"type": "text", "text": "[0] Toggle Switch"},
		{"type": "image", "mimeType": "image/jpeg", "data": fakeScreenshotB64},
	}, false)

	// 同第 1 轮的第二个工具 notifications
	req1b, tool1b, msgID1b, _, rpcID1b := parsePushedToolCall(t, prov.readMap(t))
	if tool1b != "notifications" || msgID1b != msgID1 {
		t.Fatalf("step 1b = (%q, %q), want (notifications, %q)", tool1b, msgID1b, msgID1)
	}
	sendPhoneToolReply(t, prov, req1b, rpcID1b, []map[string]any{{"type": "text", "text": "no notifications"}}, false)

	// 第 2 轮 tap：message_id 必须推进到 -t2
	req2, tool2, msgID2, _, rpcID2 := parsePushedToolCall(t, prov.readMap(t))
	if tool2 != "tap" {
		t.Fatalf("step 2 tool = %q, want tap", tool2)
	}
	if !strings.HasSuffix(msgID2, "-t2") || msgID2 == msgID1 {
		t.Fatalf("step 2 message_id = %q, want advanced -t2 (prev %q)", msgID2, msgID1)
	}
	sendPhoneToolReply(t, prov, req2, rpcID2, []map[string]any{{"type": "text", "text": "[0] Toggle Switch ON"}}, false)

	// 模型第 3 轮直接回复完成 -> Executor defer 触发 release_gui(close_background: false)
	reqRel, toolRel, _, argsRel, rpcIDRel := parsePushedToolCall(t, prov.readMap(t))
	if toolRel != "release_gui" || argsRel["close_background"] != false {
		t.Fatalf("expected fallback release_gui(close_background=false), got (%q, %v)", toolRel, argsRel)
	}
	sendPhoneToolReply(t, prov, reqRel, rpcIDRel, []map[string]any{{"type": "text", "text": "released"}}, false)

	// 读取 caller 收到的所有 zeta_progress 与最终 zeta_reply
	var progresses []map[string]any
	var finalReply map[string]any
	for {
		msg := caller.readMap(t)
		if msg["type"] == "zeta_progress" {
			progresses = append(progresses, msg)
			continue
		}
		finalReply = msg
		break
	}
	if len(progresses) != 3 {
		t.Fatalf("expected 3 deduplicated per-turn zeta_progress events (turns 1,2,3), got %d: %v", len(progresses), progresses)
	}
	for i, pr := range progresses {
		prog := int(pr["progress"].(float64))
		tot := int(pr["total"].(float64))
		if prog != i+1 || tot != 3 || prog > tot {
			t.Fatalf("unexpected progress[%d]: %v", i, pr)
		}
	}

	text, isErr := extractMCPTextResult(t, finalReply)
	if isErr {
		t.Fatalf("expected isError=false, got text=%q", text)
	}
	for _, want := range []string{"status: completed", "endpoint: Vision Primary", "turns: 3", "released_gui: true", "已成功打开目标开关"} {
		if !strings.Contains(text, want) {
			t.Fatalf("summary missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, fakeScreenshotB64) || strings.Contains(text, "FAKE_JPEG") {
		t.Fatalf("screenshot data leaked into text summary: %s", text)
	}
	if !hub.Idle() {
		t.Fatal("hub.Idle() must return true after run_gui_task completes")
	}
}

func TestRunGUITaskWakeReDispatchAndReadyRecheck(t *testing.T) {
	srv := startScriptedOpenAIServer(t, func(_ int, _ map[string]any) map[string]any {
		return openAITextResp("wake done")
	})

	var wakeCount atomic.Int32
	wakeStarted := make(chan struct{}, 2)

	// 1. FastGUI 未就绪时不触发唤醒且直接返回 isError
	disabledSvc := fastgui.NewService(fastgui.ServiceConfig{Enabled: false})
	hubDisabled := New(Options{
		ZetaName: "zeta",
		FastGUI:  disabledSvc,
		WakeConfig: func() WakeConfig {
			return WakeConfig{Command: "wake", TimeoutSeconds: 10}
		},
		WakeRunner: func(_ context.Context, _ string, _ []string) error {
			wakeCount.Add(1)
			return nil
		},
	})
	var muxD core.Mux
	muxD.Handle("phone.", hubDisabled)
	pD, _, _ := startTestCore(t, &muxD, time.Minute)
	cD := dialTestCore(t, pD)
	cD.send(t, map[string]any{
		"id":      "d1",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "open wifi"}}},
	})
	txt, isErr := extractMCPTextResult(t, cD.readMap(t))
	if !isErr || txt == "" {
		t.Fatalf("disabled FastGUI must return isError=true, got isErr=%v txt=%q", isErr, txt)
	}
	if wakeCount.Load() != 0 {
		t.Fatalf("disabled FastGUI must not trigger wake, got %d", wakeCount.Load())
	}

	// 2. FastGUI 就绪且手机离线 -> 触发单飞唤醒 -> 上线后经 wake.go 重派直接拦截执行
	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srv.URL + "/v1",
		Model:        "m1",
	})
	hub := New(Options{
		ZetaName: "zeta",
		FastGUI:  svc,
		WakeConfig: func() WakeConfig {
			return WakeConfig{Command: "wake", TimeoutSeconds: 10}
		},
		WakeRunner: func(_ context.Context, _ string, _ []string) error {
			wakeCount.Add(1)
			wakeStarted <- struct{}{}
			return nil
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":        "w1",
		"method":    "phone.call",
		"device_id": "dev-wake",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "check home"}}},
	})
	<-wakeStarted

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{
		"id":        "rw",
		"method":    "phone.register",
		"device_id": "dev-wake",
		"tools":     standardPhoneTools(),
	})
	prov.readMap(t)

	var rep map[string]any
	for {
		m := caller.readMap(t)
		if m["type"] == "zeta_progress" {
			continue
		}
		rep = m
		break
	}
	text, isErr := extractMCPTextResult(t, rep)
	if isErr || !strings.Contains(text, "wake done") {
		t.Fatalf("expected wake re-dispatch run_gui_task success, isErr=%v text=%q", isErr, text)
	}
	if wakeCount.Load() != 1 {
		t.Fatalf("wakeCount = %d, want 1", wakeCount.Load())
	}
}

func TestRunGUITaskFixedProviderDisconnectAndReplacementAbortNoDrift(t *testing.T) {
	srv := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
		if turn == 1 {
			return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
		}
		return openAITextResp("unexpected")
	})
	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srv.URL + "/v1",
		Model:        "m1",
	})
	hub := New(Options{ZetaName: "zeta", FastGUI: svc})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	// 先注册 devA，再注册 devB（默认未指定设备路由到最近注册的 devB）
	devA := dialTestCore(t, p)
	devA.send(t, map[string]any{"id": "ra", "method": "phone.register", "device_id": "devA", "tools": standardPhoneTools()})
	devA.readMap(t)

	devB := dialTestCore(t, p)
	devB.send(t, map[string]any{"id": "rb", "method": "phone.register", "device_id": "devB", "tools": standardPhoneTools()})
	devB.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":      "c-drift",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "check"}}},
	})
	// 第 1 步落在 devB
	_, tool, _, _, _ := parsePushedToolCall(t, devB.readMap(t))
	if tool != "screen" {
		t.Fatalf("expected screen on devB, got %q", tool)
	}

	// devB 断连：任务必须立即中止，且绝不能把 release_gui 或任何调用漂移到 devA！
	_ = devB.c.Close()

	var rep map[string]any
	for {
		m := caller.readMap(t)
		if m["type"] == "zeta_progress" {
			continue
		}
		rep = m
		break
	}
	txt, isErr := extractMCPTextResult(t, rep)
	if !isErr || !strings.Contains(txt, "断开") {
		t.Fatalf("expected disconnect error reply, isErr=%v txt=%q", isErr, txt)
	}

	// 确认 devA 未收到任何漂移过来的调用
	_ = devA.c.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	if _, err := devA.br.ReadBytes('\n'); err == nil {
		t.Fatal("drifted call to devA after devB disconnected")
	}

	// 场景 2：同槽新提供端替换旧提供端，同样中止不漂移
	devB2 := dialTestCore(t, p)
	devB2.send(t, map[string]any{"id": "rb2", "method": "phone.register", "device_id": "devB", "tools": standardPhoneTools()})
	devB2.readMap(t)

	srv2 := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
		return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
	})
	_ = svc.UpdateConfig(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srv2.URL + "/v1",
		Model:        "m1",
	})

	caller.send(t, map[string]any{
		"id":        "c-replace",
		"method":    "phone.call",
		"device_id": "devB",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "check2"}}},
	})
	parsePushedToolCall(t, devB2.readMap(t))

	devB3 := dialTestCore(t, p)
	devB3.send(t, map[string]any{"id": "rb3", "method": "phone.register", "device_id": "devB", "tools": standardPhoneTools()})
	devB3.readMap(t)

	for {
		m := caller.readMap(t)
		if m["type"] == "zeta_progress" {
			continue
		}
		rep = m
		break
	}
	txt2, isErr2 := extractMCPTextResult(t, rep)
	if !isErr2 || !strings.Contains(txt2, "重新连接") {
		t.Fatalf("expected provider replacement error, isErr=%v txt=%q", isErr2, txt2)
	}
	_ = devB3.c.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	if _, err := devB3.br.ReadBytes('\n'); err == nil {
		t.Fatal("drifted call to replacement provider devB3")
	}
	if !hub.Idle() {
		t.Fatal("hub should be idle after provider disconnect/replacement")
	}
}

func TestRunGUITaskBidirectionalSlotMutexAndMainDisplayMutex(t *testing.T) {
	srv := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
		if turn%2 == 1 {
			return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
		}
		return openAITextResp("done")
	})
	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srv.URL + "/v1",
		Model:        "m1",
	})
	hub := New(Options{ZetaName: "zeta", FastGUI: svc})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d1", "tools": standardPhoneTools()})
	prov.readMap(t)

	// ── 方向 A：run_gui_task (display=main) 进行中 ──
	caller1 := dialTestCore(t, p)
	caller1.send(t, map[string]any{
		"id":         "g1",
		"method":     "phone.call",
		"client_key": "sess-1",
		"message": map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      "run_gui_task",
				"arguments": map[string]any{"task": "main task", "display": "main", "release_gui": false},
			},
		},
	})
	req1, tool1, _, _, rpcID1 := parsePushedToolCall(t, prov.readMap(t))
	if tool1 != "screen" {
		t.Fatalf("expected screen, got %q", tool1)
	}

	// 同槽外部 GUI 工具（tap / release_gui）与第二个 run_gui_task 均应被互斥拦截
	for _, blocked := range []map[string]any{
		{"name": "tap", "arguments": map[string]any{"node": 0}},
		{"name": "release_gui", "arguments": map[string]any{}},
		{"name": "run_gui_task", "arguments": map[string]any{"task": "dup"}},
	} {
		caller1.send(t, map[string]any{
			"id":         "blk-" + blocked["name"].(string),
			"method":     "phone.call",
			"client_key": "sess-1",
			"message":    map[string]any{"jsonrpc": "2.0", "id": 9, "method": "tools/call", "params": blocked},
		})
		_, isErr := extractMCPTextResult(t, caller1.readMap(t))
		if !isErr {
			t.Fatalf("expected %s to be blocked by active run_gui_task on same slot", blocked["name"])
		}
	}

	// 同槽非 GUI 工具（notifications）应放行！
	caller1.send(t, map[string]any{
		"id":         "non-gui",
		"method":     "phone.call",
		"client_key": "sess-1",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 10, "method": "tools/call", "params": map[string]any{"name": "notifications"}},
	})
	reqN, toolN, _, _, rpcIDN := parsePushedToolCall(t, prov.readMap(t))
	if toolN != "notifications" {
		t.Fatalf("expected notifications allowed, got %q", toolN)
	}
	sendPhoneToolReply(t, prov, reqN, rpcIDN, []map[string]any{{"type": "text", "text": "ok"}}, false)
	if ok, _ := caller1.readMap(t)["ok"].(bool); !ok {
		t.Fatal("notifications call failed")
	}

	// 不同会话同设备请求 display="main" 应被主屏互斥拦截
	caller2 := dialTestCore(t, p)
	caller2.send(t, map[string]any{
		"id":         "g2-main",
		"method":     "phone.call",
		"client_key": "sess-2",
		"message": map[string]any{
			"jsonrpc": "2.0",
			"id":      20,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      "run_gui_task",
				"arguments": map[string]any{"task": "another main", "display": "main"},
			},
		},
	})
	txtMain, isErrMain := extractMCPTextResult(t, caller2.readMap(t))
	if !isErrMain || !strings.Contains(txtMain, "主屏") {
		t.Fatalf("expected main display mutex error, isErr=%v txt=%q", isErrMain, txtMain)
	}

	// 完成 caller1 的 run_gui_task（release_gui=false 正常结束不发 release_gui）
	sendPhoneToolReply(t, prov, req1, rpcID1, []map[string]any{{"type": "text", "text": "[0] OK"}}, false)
	for {
		m := caller1.readMap(t)
		if m["type"] != "zeta_progress" {
			if _, isErr := extractMCPTextResult(t, m); isErr {
				t.Fatalf("caller1 run_gui_task should succeed: %v", m)
			}
			break
		}
	}

	// ── 方向 B：外部 GUI 工具在途时，同槽 run_gui_task 被拦截；完成后立刻恢复 ──
	caller2.send(t, map[string]any{
		"id":         "ext-screen",
		"method":     "phone.call",
		"client_key": "sess-2",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 21, "method": "tools/call", "params": map[string]any{"name": "screen"}},
	})
	reqExt, _, _, _, rpcIDExt := parsePushedToolCall(t, prov.readMap(t))

	caller2.send(t, map[string]any{
		"id":         "g2-blocked",
		"method":     "phone.call",
		"client_key": "sess-2",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 22, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "blocked by ext screen"}}},
	})
	_, isErrB := extractMCPTextResult(t, caller2.readMap(t))
	if !isErrB {
		t.Fatal("run_gui_task must be blocked while external GUI tool is in flight on same slot")
	}

	// 结束外部 screen 后，sess-2 的 display="main" run_gui_task 应能成功启动（验证主屏锁和外部槽位计数均无泄漏）
	sendPhoneToolReply(t, prov, reqExt, rpcIDExt, []map[string]any{{"type": "text", "text": "ext ok"}}, false)
	caller2.readMap(t)

	caller2.send(t, map[string]any{
		"id":         "g2-now-ok",
		"method":     "phone.call",
		"client_key": "sess-2",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 23, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "now ok", "display": "main", "release_gui": false}}},
	})
	req2, _, _, _, rpcID2 := parsePushedToolCall(t, prov.readMap(t))
	sendPhoneToolReply(t, prov, req2, rpcID2, []map[string]any{{"type": "text", "text": "[0] OK"}}, false)
	for {
		m := caller2.readMap(t)
		if m["type"] != "zeta_progress" {
			if _, isErr := extractMCPTextResult(t, m); isErr {
				t.Fatalf("caller2 run_gui_task should succeed after locks released: %v", m)
			}
			break
		}
	}
	if !hub.Idle() {
		t.Fatal("hub must be idle after all tasks complete")
	}
}

func TestRunGUITaskPermissionsRunStepsExtraToolsCleanupAndConvSwitch(t *testing.T) {
	var mu sync.Mutex
	curBinding := conv.PhoneBinding{
		ConvKey: "conv-1",
		HostKey: "hk-1",
		Denied: map[string]bool{
			"shell":       true,
			"release_gui": true, // 单工具 deny：模型不可主动调，但已触碰 GUI 的内部 defer 清理须豁免
		},
	}
	hasBinding := true

	var seenTools []string
	var modelTurn atomic.Int32
	srv := startScriptedOpenAIServer(t, func(turn int, body map[string]any) map[string]any {
		modelTurn.Store(int32(turn))
		if turn == 1 {
			if rawTools, ok := body["tools"].([]any); ok {
				for _, item := range rawTools {
					fn := item.(map[string]any)["function"].(map[string]any)
					seenTools = append(seenTools, fn["name"].(string))
				}
			}
			return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
		}
		if turn == 2 {
			// 第 2 轮时动态禁止 tap，模型通过 run_steps 夹带 action:"tap" 尝试绕过 -> 必须被一层复核拒绝
			mu.Lock()
			curBinding.Denied["tap"] = true
			mu.Unlock()
			return openAIToolCallsResp(makeToolCall("tc2", "run_steps", map[string]any{
				"steps": []map[string]any{{"action": "tap", "node": 0}},
			}))
		}
		if turn == 3 {
			// 检查上一轮工具错误确实告知 tap 被禁用
			msgs := body["messages"].([]any)
			last := msgs[len(msgs)-1].(map[string]any)
			if !strings.Contains(last["content"].(string), "tap") {
				t.Errorf("expected denied tap tool error fed back to model, got %v", last)
			}
			return openAITextResp("tap 被禁用，已汇报")
		}
		return openAITextResp("done")
	})

	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srv.URL + "/v1",
		Model:        "m1",
	})
	hub := New(Options{
		ZetaName: "zeta",
		FastGUI:  svc,
		Lookup: func(hostKey string, _ int) (conv.PhoneBinding, bool) {
			mu.Lock()
			defer mu.Unlock()
			if hostKey == "hk-1" && hasBinding {
				return curBinding, true
			}
			return conv.PhoneBinding{}, false
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	// 故意在提供端工具表里混入一个 run_gui_task，验证永久硬排除防递归
	toolsWithRecursive := append(standardPhoneTools(), map[string]any{"name": "run_gui_task", "description": "recursive"})
	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d1", "tools": toolsWithRecursive})
	prov.readMap(t)

	caller := dialTestCore(t, p)
	// 1. 验证外部直调 run_steps 夹带被禁用的 shell op 也被 deniedToolInCall 拦截
	caller.send(t, map[string]any{
		"id":     "ext-rs",
		"method": "phone.call",
		"host":   "zeta/hk-1",
		"message": map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      "run_steps",
				"arguments": map[string]any{"steps": []map[string]any{{"op": "shell"}}},
			},
		},
	})
	txtExt, isErrExt := extractMCPTextResult(t, caller.readMap(t))
	if !isErrExt || !strings.Contains(txtExt, "shell") {
		t.Fatalf("external run_steps with denied op should be blocked, isErr=%v txt=%q", isErrExt, txtExt)
	}

	// 2. 启动 run_gui_task，显式 extra_tools=["shell", "clipboard"]
	caller.send(t, map[string]any{
		"id":     "g-perm",
		"method": "phone.call",
		"host":   "zeta/hk-1",
		"message": map[string]any{
			"jsonrpc": "2.0",
			"id":      2,
			"method":  "tools/call",
			"params": map[string]any{
				"name": "run_gui_task",
				"arguments": map[string]any{
					"task":        "测试权限与清理",
					"extra_tools": []string{"shell", "clipboard"},
				},
			},
		},
	})

	// 第 1 步 screen 到达手机端
	req1, tool1, _, _, rpcID1 := parsePushedToolCall(t, prov.readMap(t))
	if tool1 != "screen" {
		t.Fatalf("expected screen, got %q", tool1)
	}
	sendPhoneToolReply(t, prov, req1, rpcID1, []map[string]any{{"type": "text", "text": "[0] Button"}}, false)

	// 第 2 步 run_steps(tap) 必须被实时拦截（绝不到达手机端），接下来到达手机端的必须是内部 defer release_gui(close_background: false)！
	reqRel, toolRel, _, argsRel, rpcIDRel := parsePushedToolCall(t, prov.readMap(t))
	if toolRel != "release_gui" || argsRel["close_background"] != false {
		t.Fatalf("expected exempted internal cleanup release_gui(close_background=false), got (%q, %v)", toolRel, argsRel)
	}
	sendPhoneToolReply(t, prov, reqRel, rpcIDRel, []map[string]any{{"type": "text", "text": "released"}}, false)

	var rep map[string]any
	for {
		m := caller.readMap(t)
		if m["type"] != "zeta_progress" {
			rep = m
			break
		}
	}
	text, isErr := extractMCPTextResult(t, rep)
	if isErr {
		t.Fatalf("expected completed reply, got isErr=true text=%q", text)
	}
	if !strings.Contains(text, "released_gui: true") {
		t.Fatalf("expected released_gui: true via exempted cleanup, got:\n%s", text)
	}
	if !strings.Contains(text, "warnings:") || !strings.Contains(text, "shell") {
		t.Fatalf("expected pruned extra_tool shell warning in summary, got:\n%s", text)
	}
	for _, n := range seenTools {
		if n == "shell" || n == "run_gui_task" || n == "release_gui" {
			t.Fatalf("tool %q must not be exposed to model, seen=%v", n, seenTools)
		}
	}

	// 3. 验证对话切换（ConvKey 变化）立即中止任务
	srvSwitch := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
		if turn == 1 {
			return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
		}
		mu.Lock()
		curBinding.ConvKey = "conv-2"
		mu.Unlock()
		return openAIToolCallsResp(makeToolCall("tc2", "wait", map[string]any{"duration_ms": 100}))
	})
	_ = svc.UpdateConfig(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srvSwitch.URL + "/v1",
		Model:        "m1",
	})
	mu.Lock()
	curBinding.ConvKey = "conv-1"
	delete(curBinding.Denied, "tap")
	mu.Unlock()

	caller.send(t, map[string]any{
		"id":      "g-switch",
		"method":  "phone.call",
		"host":    "zeta/hk-1",
		"message": map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "switch"}}},
	})
	reqS1, _, _, _, rpcS1 := parsePushedToolCall(t, prov.readMap(t))
	sendPhoneToolReply(t, prov, reqS1, rpcS1, []map[string]any{{"type": "text", "text": "[0] A"}}, false)

	// 第 2 步 wait 因 ConvKey 变更中止，不发往手机，直接进入内部清理 release_gui！
	reqSRel, toolSRel, _, _, rpcSRel := parsePushedToolCall(t, prov.readMap(t))
	if toolSRel != "release_gui" {
		t.Fatalf("expected release_gui after conv switch abort, got %q", toolSRel)
	}
	sendPhoneToolReply(t, prov, reqSRel, rpcSRel, []map[string]any{{"type": "text", "text": "released"}}, false)

	for {
		m := caller.readMap(t)
		if m["type"] != "zeta_progress" {
			txtSw, isErrSw := extractMCPTextResult(t, m)
			if !isErrSw || !strings.Contains(txtSw, "对话") {
				t.Fatalf("expected conv switch abort error, isErr=%v txt=%q", isErrSw, txtSw)
			}
			break
		}
	}

	// 4. 独立外部 MCP 客户端（initialHasBinding == false）正常放行
	srvExt := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
		if turn == 1 {
			return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
		}
		return openAITextResp("external ok")
	})
	_ = svc.UpdateConfig(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srvExt.URL + "/v1",
		Model:        "m1",
	})
	caller.send(t, map[string]any{
		"id":         "g-ext",
		"method":     "phone.call",
		"client_key": "ext-standalone",
		"message":    map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "ext", "release_gui": false}}},
	})
	reqE1, _, _, _, rpcE1 := parsePushedToolCall(t, prov.readMap(t))
	sendPhoneToolReply(t, prov, reqE1, rpcE1, []map[string]any{{"type": "text", "text": "[0] Ext"}}, false)
	for {
		m := caller.readMap(t)
		if m["type"] != "zeta_progress" {
			txtE, isErrE := extractMCPTextResult(t, m)
			if isErrE || !strings.Contains(txtE, "external ok") {
				t.Fatalf("standalone external MCP client should succeed, isErr=%v txt=%q", isErrE, txtE)
			}
			break
		}
	}
}

func TestRunGUITaskDualCancelPenetrationAndCleanupIsolation(t *testing.T) {
	runCase := func(t *testing.T, trigger string) {
		srv := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
			switch turn {
			case 1:
				return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
			case 2:
				return openAIToolCallsResp(makeToolCall("tc2", "wait", map[string]any{"duration_ms": 5000}))
			default:
				return openAITextResp("done")
			}
		})
		svc := fastgui.NewService(fastgui.ServiceConfig{
			Enabled:      true,
			EndpointID:   "ep1",
			EndpointName: "Primary",
			BaseURL:      srv.URL + "/v1",
			Model:        "m1",
		})
		hub := New(Options{
			ZetaName: "zeta",
			FastGUI:  svc,
			Lookup: func(hostKey string, _ int) (conv.PhoneBinding, bool) {
				if hostKey == "hk-cancel" {
					return conv.PhoneBinding{ConvKey: "conv-cancel", HostKey: "hk-cancel", SessionID: "sess-cancel"}, true
				}
				return conv.PhoneBinding{}, false
			},
		})
		var mux core.Mux
		mux.Handle("phone.", hub)
		p, _, _ := startTestCore(t, &mux, time.Minute)

		prov := dialTestCore(t, p)
		prov.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d1", "tools": standardPhoneTools()})
		prov.readMap(t)

		caller := dialTestCore(t, p)
		caller.send(t, map[string]any{
			"id":      "c-cancel",
			"method":  "phone.call",
			"host":    "zeta/hk-cancel",
			"message": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "long wait"}}},
		})

		// 第 1 步 screen 触碰 GUI
		req1, _, _, _, rpcID1 := parsePushedToolCall(t, prov.readMap(t))
		sendPhoneToolReply(t, prov, req1, rpcID1, []map[string]any{{"type": "text", "text": "[0] Ready"}}, false)

		// 第 2 步 wait 在途
		reqWait, toolWait, _, _, _ := parsePushedToolCall(t, prov.readMap(t))
		if toolWait != "wait" {
			t.Fatalf("expected wait, got %q", toolWait)
		}

		// 触发取消（Gone 或 OnCancel）
		cancelEvent := conv.PhoneHostEvent{
			ConvKey:   "conv-cancel",
			HostKey:   "hk-cancel",
			SessionID: "sess-cancel",
		}
		if trigger == "gone" {
			_ = caller.c.Close()
		} else {
			hub.OnCancel(cancelEvent)
		}

		// 手机端必须收到带 wait request_id 的 phone.cancel，随后收到兜底 release_gui(close_background: false)
		var sawWaitCancel bool
		var relReqID string
		var relRPCID any
		for !sawWaitCancel || relReqID == "" {
			msg := prov.readMap(t)
			switch msg["type"] {
			case "phone.cancel":
				if msg["request_id"] == reqWait {
					sawWaitCancel = true
				}
			case "phone.call":
				rid, tn, _, args, rpcid := parsePushedToolCall(t, msg)
				if tn == "release_gui" && args["close_background"] == false {
					relReqID = rid
					relRPCID = rpcid
				} else {
					t.Fatalf("unexpected phone.call during cancel: %v", msg)
				}
			}
		}

		// 在兜底 release_gui 仍在途时再次触发 OnCancel 与断开 caller，绝不可向 release_gui 发 phone.cancel！
		hub.OnCancel(cancelEvent)
		if trigger == "oncancel" {
			// 先读 caller 的取消应答不在此处阻塞，稍后断开测试二次取消隔离
			hub.OnCancel(cancelEvent)
		}
		_ = prov.c.SetReadDeadline(time.Now().Add(120 * time.Millisecond))
		if stray, err := prov.br.ReadBytes('\n'); err == nil {
			t.Fatalf("fallback release_gui must not be canceled by duplicate cancel/Gone, got: %s", stray)
		}

		// 回复兜底 release_gui，整个任务干净结束且 Hub.Idle() 回到 true
		sendPhoneToolReply(t, prov, relReqID, relRPCID, []map[string]any{{"type": "text", "text": "released"}}, false)

		if trigger == "oncancel" {
			for {
				m := caller.readMap(t)
				if m["type"] != "zeta_progress" {
					txt, isErr := extractMCPTextResult(t, m)
					if !isErr || !strings.Contains(txt, "status: cancelled") {
						t.Fatalf("expected cancelled summary on OnCancel, isErr=%v txt=%q", isErr, txt)
					}
					break
				}
			}
		}

		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if hub.Idle() {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !hub.Idle() {
			t.Fatalf("hub not idle after %s cancel and release_gui", trigger)
		}
	}

	t.Run("Gone", func(t *testing.T) { runCase(t, "gone") })
	t.Run("OnCancel", func(t *testing.T) { runCase(t, "oncancel") })
}

func TestRunGUITaskDrainWaitsForFallbackRelease(t *testing.T) {
	srv := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
		switch turn {
		case 1:
			return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
		default:
			return openAIToolCallsResp(makeToolCall("tc2", "wait", map[string]any{"duration_ms": 5000}))
		}
	})
	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srv.URL + "/v1",
		Model:        "m1",
	})
	hub := New(Options{ZetaName: "zeta", FastGUI: svc})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d1", "tools": standardPhoneTools()})
	prov.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":      "c-drain",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "drain test"}}},
	})

	req1, _, _, _, rpcID1 := parsePushedToolCall(t, prov.readMap(t))
	sendPhoneToolReply(t, prov, req1, rpcID1, []map[string]any{{"type": "text", "text": "[0] Ready"}}, false)
	reqWait, toolWait, _, _, _ := parsePushedToolCall(t, prov.readMap(t))
	if toolWait != "wait" {
		t.Fatalf("expected wait, got %q", toolWait)
	}

	drainDone := make(chan struct{})
	go func() {
		mux.Drain()
		close(drainDone)
	}()

	var sawWaitCancel bool
	var relReqID string
	var relRPCID any
	for !sawWaitCancel || relReqID == "" {
		msg := prov.readMap(t)
		switch msg["type"] {
		case "phone.cancel":
			if msg["request_id"] == reqWait {
				sawWaitCancel = true
			}
		case "phone.call":
			rid, tn, _, args, rpcid := parsePushedToolCall(t, msg)
			if tn == "release_gui" && args["close_background"] == false {
				relReqID = rid
				relRPCID = rpcid
			} else {
				t.Fatalf("unexpected phone.call during drain: %v", msg)
			}
		}
	}

	select {
	case <-drainDone:
		t.Fatal("Drain returned before fallback release_gui finished")
	case <-time.After(50 * time.Millisecond):
	}

	sendPhoneToolReply(t, prov, relReqID, relRPCID, []map[string]any{{"type": "text", "text": "released"}}, false)

	select {
	case <-drainDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Drain did not complete after fallback release_gui replied")
	}
	if !hub.Idle() || !svc.Idle() {
		t.Fatalf("expected idle after Drain, hub=%v svc=%v", hub.Idle(), svc.Idle())
	}
	_ = fmt.Sprint(relReqID)
}

func TestRunGUITaskParamClampingSynthesisProgressClampAndFailureGuidance(t *testing.T) {
	// 1. 验证 max_turns=1 触顶进入合成轮（Turn=2）时，zeta_progress 严格钳位 progress <= total(=1)，
	// 以及 image_max_edge 钳位到 [320, 1568] 与 last_observation 回交。
	srv := startScriptedOpenAIServer(t, func(turn int, body map[string]any) map[string]any {
		if turn == 1 {
			return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
		}
		// 合成轮（tool_choice: "none"）
		return openAITextResp("已达轮次上限，当前停留在设置页。")
	})
	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      srv.URL + "/v1",
		Model:        "m1",
		StandbyCount: 1,
	})
	hub := New(Options{ZetaName: "zeta", FastGUI: svc})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d1", "tools": standardPhoneTools()})
	prov.readMap(t)

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":     "clamp-1",
		"method": "phone.call",
		"message": map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name": "run_gui_task",
				"arguments": map[string]any{
					"task":           "检查设置",
					"max_turns":      1,
					"image_max_edge": 100, // 应钳位到 320
				},
			},
		},
	})

	req1, tool1, _, args1, rpcID1 := parsePushedToolCall(t, prov.readMap(t))
	if tool1 != "screen" {
		t.Fatalf("expected screen, got %q", tool1)
	}
	if edge, _ := args1["image_max_edge"].(float64); int(edge) != 320 {
		t.Fatalf("image_max_edge=100 should clamp to 320, got %v", args1["image_max_edge"])
	}
	sendPhoneToolReply(t, prov, req1, rpcID1, []map[string]any{{"type": "text", "text": "[0] Settings Page"}}, false)

	// 合成前释放屏控
	reqRel, toolRel, _, _, rpcRel := parsePushedToolCall(t, prov.readMap(t))
	if toolRel != "release_gui" {
		t.Fatalf("expected release_gui before synthesis, got %q", toolRel)
	}
	sendPhoneToolReply(t, prov, reqRel, rpcRel, []map[string]any{{"type": "text", "text": "released"}}, false)

	var progresses []map[string]any
	var finalRep map[string]any
	for {
		m := caller.readMap(t)
		if m["type"] == "zeta_progress" {
			progresses = append(progresses, m)
			continue
		}
		finalRep = m
		break
	}
	for _, pr := range progresses {
		prog := int(pr["progress"].(float64))
		tot := int(pr["total"].(float64))
		if tot != 1 || prog > tot {
			t.Fatalf("progress must be clamped <= total(1), got %v", pr)
		}
	}
	txt, isErr := extractMCPTextResult(t, finalRep)
	if isErr {
		t.Fatalf("max_turns should return structured non-error summary, got isErr=true text=%q", txt)
	}
	for _, want := range []string{"status: max_turns", "last_observation:", "[0] Settings Page", "已达轮次上限"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("summary missing %q:\n%s", want, txt)
		}
	}

	// 2. 激活端点调用失败（401 含密钥）-> 返回脱敏错误与手动切换指引，不泄露密钥
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_api_key","message":"bad key secret-ep-token-999"}}`))
	}))
	defer errSrv.Close()
	_ = svc.UpdateConfig(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      errSrv.URL + "/v1",
		APIKey:       "secret-ep-token-999",
		Model:        "m1",
		StandbyCount: 1,
		MaxRetries:   -1,
	})
	caller.send(t, map[string]any{
		"id":      "err-ep",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "fail"}}},
	})
	errTxt, errIsErr := extractMCPTextResult(t, caller.readMap(t))
	if !errIsErr || !strings.Contains(errTxt, "status: error") || !strings.Contains(errTxt, "切换备用端点") {
		t.Fatalf("expected error summary with manual switch guidance, isErr=%v txt=%q", errIsErr, errTxt)
	}
	if strings.Contains(errTxt, "secret-ep-token-999") {
		t.Fatalf("secret leaked in run_gui_task error summary: %q", errTxt)
	}

	// 3. 参数解析单元测试（上限钳位、非法 display、空 task）
	if _, err := parseRunGUITaskParams(json.RawMessage(`{"task":"   "}`)); err == nil {
		t.Fatal("empty task must fail")
	}
	if _, err := parseRunGUITaskParams(json.RawMessage(`{"task":"ok","display":"side"}`)); err == nil {
		t.Fatal("invalid display must fail")
	}
	pHigh, err := parseRunGUITaskParams(json.RawMessage(`{"task":"ok","max_turns":999,"image_max_edge":4096}`))
	if err != nil || pHigh.maxTurns != 200 || pHigh.imageMaxEdge != 1568 || !pHigh.releaseGUI || pHigh.displayMode != fastgui.DisplayAuto {
		t.Fatalf("unexpected clamped params: %+v err=%v", pHigh, err)
	}
}

func TestRunGUITaskOnCancelSendsDeferredSessionCancelAfterReleaseGUI(t *testing.T) {
	srv := startScriptedOpenAIServer(t, func(turn int, _ map[string]any) map[string]any {
		switch turn {
		case 1:
			return openAIToolCallsResp(makeToolCall("tc1", "screen", map[string]any{}))
		default:
			return openAIToolCallsResp(makeToolCall("tc2", "wait", map[string]any{"duration_ms": 5000}))
		}
	})
	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Vision",
		BaseURL:      srv.URL + "/v1",
		Model:        "m1",
	})
	hub := New(Options{
		ZetaName: "zeta",
		FastGUI:  svc,
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			if hostKey == "hk-defer-cancel" {
				return conv.PhoneBinding{
					ConvKey:   "conv-defer-cancel",
					HostKey:   "hk-defer-cancel",
					SessionID: "sess-defer-cancel",
					Harness:   "agy",
				}, true
			}
			return conv.PhoneBinding{}, false
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{
		"id":        "r1",
		"method":    "phone.register",
		"device_id": "d-defer",
		"tools":     standardPhoneTools(),
	})
	if ok, _ := prov.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register failed")
	}
	hub.mu.Lock()
	provID := int(hub.resolveClientLocked("d-defer").ID())
	hub.mu.Unlock()

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":        "g-defer",
		"method":    "phone.call",
		"host":      "zeta/hk-defer-cancel",
		"device_id": "d-defer",
		"message":   map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "wait and cancel"}}},
	})
	req1, _, _, _, rpcID1 := parsePushedToolCall(t, prov.readMap(t))
	sendPhoneToolReply(t, prov, req1, rpcID1, []map[string]any{{"type": "text", "text": "[0] Ready"}}, false)
	reqWait, _, _, _, _ := parsePushedToolCall(t, prov.readMap(t))

	hub.OnCancel(conv.PhoneHostEvent{
		ConvKey:   "conv-defer-cancel",
		HostKey:   "hk-defer-cancel",
		SessionID: "sess-defer-cancel",
		Harness:   "agy",
		Holders:   map[int]string{provID: "conv-defer-holder"},
	})

	var relReqID string
	var relRPCID any
	for relReqID == "" {
		msg := prov.readMap(t)
		switch msg["type"] {
		case "phone.cancel":
			if msg["request_id"] == nil {
				t.Fatalf("session-level phone.cancel must not arrive before release_gui completes, got %v", msg)
			}
			if msg["request_id"] != reqWait {
				t.Fatalf("unexpected request_id in cancel: %v", msg)
			}
		case "phone.call":
			rid, tn, _, _, rpcid := parsePushedToolCall(t, msg)
			if tn == "release_gui" {
				relReqID = rid
				relRPCID = rpcid
			}
		}
	}
	sendPhoneToolReply(t, prov, relReqID, relRPCID, []map[string]any{{"type": "text", "text": "released"}}, false)

	// release_gui 完成后，runGUITask 的 defer 必须补发一次无 request_id 的会话级 phone.cancel。
	_ = prov.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	deferCancel := prov.readMap(t)
	if deferCancel["type"] != "phone.cancel" {
		t.Fatalf("expected deferred session phone.cancel after release_gui, got %v", deferCancel)
	}
	if _, hasReq := deferCancel["request_id"]; hasReq {
		t.Fatalf("deferred session phone.cancel must omit request_id, got %v", deferCancel)
	}
	if deferCancel["conv_key"] != "conv-defer-cancel" || deferCancel["conv"] != "conv-defer-holder" || deferCancel["harness"] != "agy" {
		t.Fatalf("unexpected deferred session phone.cancel payload: %v", deferCancel)
	}
}

func TestRunGUITaskProviderSwitchBindingLossOrConvChange(t *testing.T) {
	for _, tc := range []struct {
		name      string
		secondOK  bool
		secondKey string
	}{
		{name: "binding lost", secondOK: false},
		{name: "convKey switched", secondOK: true, secondKey: "conv-b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := fastgui.NewService(fastgui.ServiceConfig{
				Enabled:      true,
				EndpointID:   "ep1",
				EndpointName: "Vision",
				BaseURL:      "http://127.0.0.1:1/v1",
				Model:        "m1",
			})
			var prov2 *testConn
			var calls atomic.Int32
			hub := New(Options{
				ZetaName: "zeta",
				FastGUI:  svc,
				Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
					if calls.Add(1) == 1 {
						prov2.send(t, map[string]any{"id": "r2", "method": "phone.register", "device_id": "d-fg-c6", "tools": standardPhoneTools()})
						prov2.readMap(t)
						return conv.PhoneBinding{ConvKey: "conv-a", HostKey: hostKey, SessionID: "s1", Harness: "agy"}, true
					}
					if !tc.secondOK {
						return conv.PhoneBinding{}, false
					}
					return conv.PhoneBinding{ConvKey: tc.secondKey, HostKey: hostKey, SessionID: "s2", Harness: "agy"}, true
				},
			})
			var mux core.Mux
			mux.Handle("phone.", hub)
			p, _, _ := startTestCore(t, &mux, time.Minute)
			prov1 := dialTestCore(t, p)
			prov1.send(t, map[string]any{"id": "r1", "method": "phone.register", "device_id": "d-fg-c6", "tools": standardPhoneTools()})
			prov1.readMap(t)
			prov2 = dialTestCore(t, p)

			waiter := &wakeWaiter{wantDeviceID: "d-fg-c6"}
			hub.mu.Lock()
			hub.dispatchingWaiters[waiter] = struct{}{}
			hub.mu.Unlock()

			msg := json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_gui_task","arguments":{"task":"do something"}}}`)
			_, err := hub.dispatchCallForWaiter(nil, json.RawMessage(`"g1"`), "zeta/hk-fg-c6", "ck", "d-fg-c6", msg, false, waiter)
			if err == nil || !strings.Contains(err.Error(), "所属对话已结束或切换") {
				t.Fatalf("expected abort error on %s, got err=%v", tc.name, err)
			}
			hub.mu.Lock()
			_, stillWaiting := hub.dispatchingWaiters[waiter]
			activeTasks := len(hub.guiTasks)
			hub.mu.Unlock()
			if stillWaiting || activeTasks != 0 {
				t.Fatalf("must clean up waiter and start no task: stillWaiting=%v activeTasks=%d", stillWaiting, activeTasks)
			}
		})
	}
}

func TestDecodeMCPToolResult(t *testing.T) {
	t.Run("valid result", func(t *testing.T) {
		got, err := decodeMCPToolResult(json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"oops"}]}}`))
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if !got.IsError || len(got.Blocks) != 1 || got.Blocks[0].Text != "oops" {
			t.Fatalf("unexpected decoded ToolResult: %+v", got)
		}
	})
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{name: "empty object", raw: `{}`},
		{name: "missing result", raw: `{"jsonrpc":"2.0","id":1}`},
		{name: "null result", raw: `{"jsonrpc":"2.0","id":1,"result":null}`},
		{name: "top-level null", raw: `null`},
	} {
		t.Run(tc.name+" returns empty result error", func(t *testing.T) {
			if _, err := decodeMCPToolResult(json.RawMessage(tc.raw)); err == nil || !strings.Contains(err.Error(), "phone returned empty MCP result") {
				t.Fatalf("expected empty MCP result error for %s, got %v", tc.raw, err)
			}
		})
	}
	t.Run("rpc error", func(t *testing.T) {
		if _, err := decodeMCPToolResult(json.RawMessage(`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"boom"}}`)); err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("expected rpc error, got %v", err)
		}
	})
}

func TestParseRunGUITaskParamsAndSanitizeExtraToolsWarnings(t *testing.T) {
	p, err := parseRunGUITaskParams(json.RawMessage(`{"task":"检查设置","return_final_screenshot":true,"extra_tools":["notifications","typo_tool","release_gui"]}`))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !p.returnFinalScreenshot {
		t.Fatal("expected returnFinalScreenshot=true")
	}
	pDefault, err := parseRunGUITaskParams(json.RawMessage(`{"task":"检查设置"}`))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if pDefault.returnFinalScreenshot {
		t.Fatal("expected returnFinalScreenshot default false")
	}

	rawTools := []json.RawMessage{
		json.RawMessage(`{"name":"screen"}`),
		json.RawMessage(`{"name":"notifications"}`),
		json.RawMessage(`{"name":"clipboard"}`),
	}
	clean, warnings := sanitizeExtraTools(
		[]string{"notifications", "clipboard", "typo_tool", "run_gui_task", "clipboard"},
		true,
		conv.PhoneBinding{Denied: map[string]bool{"clipboard": true}},
		rawTools,
	)
	if len(clean) != 1 || clean[0] != "notifications" {
		t.Fatalf("clean = %v, want [notifications]", clean)
	}
	if len(warnings) != 2 {
		t.Fatalf("expected 2 warnings (denied + unknown), got %v", warnings)
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "clipboard") || !strings.Contains(joined, "typo_tool") {
		t.Fatalf("warnings missing expected names: %v", warnings)
	}
}

func TestFormatGUITaskSummaryAndRedactedLog(t *testing.T) {
	res := fastgui.RunResult{
		Status:          fastgui.StatusCompleted,
		EndpointID:      "ep-bak",
		EndpointName:    "备用视觉",
		FailoverFrom:    "主视觉",
		FailoverReason:  "HTTP 429",
		Reply:           "已完成操作",
		Turns:           3,
		ReleasedGUI:     true,
		WallDuration:    18200 * time.Millisecond,
		ModelDuration:   12000 * time.Millisecond,
		ToolDuration:    6000 * time.Millisecond,
		ToolErrors:      1,
		Usage:           fastgui.TokenUsage{PromptTokens: 1200, CachedTokens: 800, CompletionTokens: 150, ReasoningTokens: 40},
		BlackFrameTurns: []int{2},
		ANRDialogTurns:  []int{3},
		GuardTriggers: []fastgui.GuardAlert{
			{Turn: 2, Kind: fastgui.GuardBlackScreen, Message: "检测到黑屏帧"},
		},
		Steps: []fastgui.StepEvent{
			{Turn: 1, ToolName: "screen", ModelDuration: 4 * time.Second, ToolDuration: 2 * time.Second},
			{Turn: 2, ToolName: "tap", ModelDuration: 4 * time.Second, ToolDuration: 2 * time.Second, IsError: true, Guard: &fastgui.GuardAlert{Turn: 2, Kind: fastgui.GuardBlackScreen}},
		},
	}

	text, isErr := formatGUITaskSummary(res, []string{"已跳过未知工具：foo"}, "", false, "", "", nil)
	if isErr {
		t.Fatal("expected isError=false for completed failover")
	}
	for _, want := range []string{
		"status: completed",
		"endpoint: 备用视觉",
		"failover_from: 主视觉",
		"turns: 3",
		"wall_ms: 18200",
		"model_ms: 12000",
		"tool_ms: 6000",
		"released_gui: true",
		"usage:",
		"prompt=1200",
		"cached=800",
		"completion=150",
		"reasoning=40",
		"steps:",
		"t1 screen",
		"t2 tap",
		"guard_triggers:",
		"black_screen",
		"black_frame_turns: 2",
		"anr_dialog_turns: 3",
		"已跳过未知工具：foo",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("summary missing %q:\n%s", want, text)
		}
	}

	// 失败场景输出 standby_endpoint_id 与 standby_endpoint_name。
	errRes := fastgui.RunResult{
		Status:       fastgui.StatusError,
		EndpointID:   "ep-main",
		EndpointName: "主视觉",
		Error:        "HTTP 503（服务不可用）",
		Turns:        1,
		ReleasedGUI:  true,
	}
	errText, errIsErr := formatGUITaskSummary(errRes, nil, "", false, "ep-bak", "备用视觉", nil)
	if !errIsErr {
		t.Fatal("expected isError=true")
	}
	if !strings.Contains(errText, "standby_endpoint_id: ep-bak") || !strings.Contains(errText, "standby_endpoint_name: 备用视觉") {
		t.Fatalf("expected standby endpoint fields in error summary:\n%s", errText)
	}

	// 验证脱敏结构化日志不含任务正文/回复/观察文本/密钥。
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)
	res.Reply = "TOP_SECRET_REPLY_TEXT"
	res.LastObservation = "TOP_SECRET_OBS_TEXT"
	logFastGUIDone(res.Status, res, true)
	line := logBuf.String()
	for _, want := range []string{"phonehub: fastgui_done", "status=completed", "endpoint=ep-bak", "turns=3", "wall_ms=18200", "model_ms=12000", "tool_ms=6000", "prompt_tok=1200", "cached_tok=800", "comp_tok=150", "reason_tok=40", "tool_errors=1", "guards=1", "failover=true"} {
		if !strings.Contains(line, want) {
			t.Errorf("log missing %q: %s", want, line)
		}
	}
	if strings.Contains(line, "TOP_SECRET") {
		t.Fatalf("log leaked sensitive content: %s", line)
	}
}

func TestRunGUITaskFinalScreenshotImageBlockAndNeedsUserSuppression(t *testing.T) {
	// 1. 合法截图块在非 needs_user 时附加为 MCP image 内容块。
	rawBlock := &fastgui.ContentBlock{
		Type:     "image",
		MimeType: "image/jpeg",
		Data:     base64.StdEncoding.EncodeToString([]byte("fake-jpeg-bytes")),
	}
	respCompleted := mcpGUITaskResultJSON(json.RawMessage(`1`), "status: completed", false, fastgui.StatusCompleted, rawBlock)
	var dec map[string]any
	if err := json.Unmarshal(respCompleted, &dec); err != nil {
		t.Fatal(err)
	}
	content := dec["result"].(map[string]any)["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("expected 2 content blocks (text+image), got %d: %v", len(content), content)
	}
	img := content[1].(map[string]any)
	if img["type"] != "image" || img["mimeType"] != "image/jpeg" || img["data"] != rawBlock.Data {
		t.Fatalf("unexpected image block: %v", img)
	}

	// 2. StatusNeedsUser 严禁附带截图。
	respNeedsUser := mcpGUITaskResultJSON(json.RawMessage(`2`), "status: needs_user", false, fastgui.StatusNeedsUser, rawBlock)
	var dec2 map[string]any
	if err := json.Unmarshal(respNeedsUser, &dec2); err != nil {
		t.Fatal(err)
	}
	content2 := dec2["result"].(map[string]any)["content"].([]any)
	if len(content2) != 1 {
		t.Fatalf("StatusNeedsUser must never attach image block, got %v", content2)
	}
}

func TestRunGUITaskOnUserSupplementAndLiveProgress(t *testing.T) {
	var firstTurnReady atomic.Bool
	modelStarted := make(chan struct{}, 1)
	modelSrv := startScriptedOpenAIServer(t, func(turn int, body map[string]any) map[string]any {
		if turn == 1 {
			firstTurnReady.Store(true)
			select {
			case modelStarted <- struct{}{}:
			default:
			}
			return openAIToolCallsResp(makeToolCall("c1", "tap", map[string]any{"x": 10, "y": 20}))
		}
		return openAITextResp("继续执行")
	})

	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep-1",
		EndpointName: "Vision Test",
		BaseURL:      modelSrv.URL + "/v1",
		Model:        "m1",
		MaxTurns:     10,
	})
	var (
		progMu sync.Mutex
		progs  []GUIProgressEvent
	)
	hub := New(Options{
		ZetaName: "zeta",
		FastGUI:  svc,
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			if hostKey == "hk-sup" {
				return conv.PhoneBinding{ConvKey: "conv-sup", HostKey: "hk-sup", SessionID: "s-sup", Harness: "agy"}, true
			}
			return conv.PhoneBinding{}, false
		},
		OnGUIProgress: func(ev GUIProgressEvent) {
			progMu.Lock()
			progs = append(progs, ev)
			progMu.Unlock()
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "reg", "method": "phone.register", "device_id": "d-sup", "tools": standardPhoneTools()})
	prov.readMap(t)

	// 提供端收到 tap 后触发 OnUserSupplement；收到 release_gui 正常回复。
	releaseCalled := make(chan struct{}, 1)
	go func() {
		for {
			_ = prov.c.SetReadDeadline(time.Now().Add(5 * time.Second))
			line, err := prov.br.ReadBytes('\n')
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(line, &m) != nil || m["type"] != "phone.call" {
				continue
			}
			reqID := m["request_id"].(string)
			msg := m["message"].(map[string]any)
			params := msg["params"].(map[string]any)
			toolName := params["name"].(string)
			if toolName == "tap" {
				// 验证运行中 TaskOutput 可读取。
				if _, ok := hub.TaskOutput("conv-sup"); !ok {
					t.Errorf("expected active TaskOutput while tap is in flight")
				}
				matched := hub.OnUserSupplement(conv.PhoneHostEvent{ConvKey: "conv-sup", HostKey: "hk-sup", SessionID: "s-sup"})
				if !matched {
					t.Errorf("expected OnUserSupplement to match active task")
				}
				continue
			}
			if toolName == "release_gui" {
				select {
				case releaseCalled <- struct{}{}:
				default:
				}
			}
			b, _ := json.Marshal(map[string]any{
				"id":         "rp-" + reqID,
				"method":     "phone.reply",
				"request_id": reqID,
				"response": map[string]any{
					"jsonrpc": "2.0",
					"id":      msg["id"],
					"result":  map[string]any{"content": []any{map[string]any{"type": "text", "text": "released"}}},
				},
			})
			_, _ = prov.c.Write(append(b, '\n'))
		}
	}()

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":        "call-sup",
		"method":    "phone.call",
		"host":      "zeta/hk-sup",
		"device_id": "d-sup",
		"message": map[string]any{
			"jsonrpc": "2.0",
			"id":      9,
			"method":  "tools/call",
			"params":  map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "测试补充中止"}},
		},
	})

	var final map[string]any
	for {
		m := caller.readMap(t)
		if m["type"] == "zeta_progress" {
			continue
		}
		final = m
		break
	}
	text, isErr := extractMCPTextResult(t, final)
	if isErr {
		t.Fatalf("expected isError=false on user supplement abort, got:\n%s", text)
	}
	if !strings.Contains(text, "status: interrupted_by_user") || !strings.Contains(text, "用户发送了补充指令") {
		t.Fatalf("unexpected supplement summary:\n%s", text)
	}
	select {
	case <-releaseCalled:
	case <-time.After(3 * time.Second):
		t.Fatal("expected defer release_gui to execute on user supplement abort")
	}
	progMu.Lock()
	var sawThinking, sawTool, sawDone bool
	for _, ev := range progs {
		if strings.Contains(ev.Hint, "视觉模型思考中") {
			sawThinking = true
			if ev.Output != "" {
				t.Errorf("phase tick event must not copy liveLog into Output, got %q", ev.Output)
			}
		}
		if strings.Contains(ev.Hint, "点按") {
			sawTool = true
			if ev.Output != "" {
				t.Errorf("phase tick event must not copy liveLog into Output, got %q", ev.Output)
			}
		}
		if ev.Done {
			sawDone = true
		}
	}
	progMu.Unlock()
	if !sawThinking || !sawTool || !sawDone {
		t.Fatalf("expected thinking/tool/done progress events, got thinking=%v tool=%v done=%v", sawThinking, sawTool, sawDone)
	}
	if _, ok := hub.TaskOutput("conv-sup"); ok {
		t.Fatal("expected TaskOutput cleared after task completion")
	}
}

func TestResolveGUITaskStatusDoesNotOverwriteTerminalStates(t *testing.T) {
	cases := []struct {
		name         string
		status       fastgui.RunStatus
		abortReason  string
		supplemented bool
		runErr       error
		wantStatus   fastgui.RunStatus
		wantIsErr    bool
		wantNote     bool
	}{
		{
			name:         "completed-not-overwritten",
			status:       fastgui.StatusCompleted,
			supplemented: true,
			wantStatus:   fastgui.StatusCompleted,
			wantIsErr:    false,
			wantNote:     false,
		},
		{
			name:         "needs_user-not-overwritten",
			status:       fastgui.StatusNeedsUser,
			supplemented: true,
			wantStatus:   fastgui.StatusNeedsUser,
			wantIsErr:    false,
			wantNote:     false,
		},
		{
			name:         "error-not-overwritten",
			status:       fastgui.StatusError,
			supplemented: true,
			runErr:       errors.New("boom"),
			wantStatus:   fastgui.StatusError,
			wantIsErr:    true,
			wantNote:     false,
		},
		{
			name:         "cancelled-becomes-interrupted",
			status:       fastgui.StatusCancelled,
			supplemented: true,
			runErr:       context.Canceled,
			wantStatus:   statusInterruptedByUser,
			wantIsErr:    false,
			wantNote:     true,
		},
		{
			name:         "empty-status-with-context-canceled-becomes-interrupted",
			status:       "",
			supplemented: true,
			runErr:       context.Canceled,
			wantStatus:   statusInterruptedByUser,
			wantIsErr:    false,
			wantNote:     true,
		},
		{
			name:         "host-abort-beats-supplement",
			status:       fastgui.StatusCancelled,
			abortReason:  "对话已切换",
			supplemented: true,
			runErr:       context.Canceled,
			wantStatus:   fastgui.StatusError,
			wantIsErr:    true,
			wantNote:     false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveGUITaskStatus(tc.status, tc.abortReason, tc.supplemented, tc.runErr)
			if got != tc.wantStatus {
				t.Fatalf("resolveGUITaskStatus = %q, want %q", got, tc.wantStatus)
			}
			text, isErr := formatGUITaskSummary(fastgui.RunResult{Status: tc.status}, nil, tc.abortReason, tc.supplemented, "", "", tc.runErr)
			if isErr != tc.wantIsErr {
				t.Fatalf("isErr = %v, want %v\n%s", isErr, tc.wantIsErr, text)
			}
			hasNote := strings.Contains(text, "note: "+userSupplementNote)
			if hasNote != tc.wantNote {
				t.Fatalf("hasNote = %v, want %v\n%s", hasNote, tc.wantNote, text)
			}
		})
	}
}

func TestRunGUITaskOnCancelThenOnUserSupplementRace(t *testing.T) {
	modelSrv := startScriptedOpenAIServer(t, func(turn int, body map[string]any) map[string]any {
		if turn == 1 {
			return openAIToolCallsResp(makeToolCall("c1", "tap", map[string]any{"x": 10, "y": 20}))
		}
		return openAITextResp("unreachable")
	})

	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep-1",
		EndpointName: "Vision Test",
		BaseURL:      modelSrv.URL + "/v1",
		Model:        "m1",
		MaxTurns:     10,
	})
	hub := New(Options{
		ZetaName: "zeta",
		FastGUI:  svc,
		Lookup: func(hostKey string, providerClient int) (conv.PhoneBinding, bool) {
			if hostKey == "hk-race" {
				return conv.PhoneBinding{ConvKey: "conv-race", HostKey: "hk-race", SessionID: "s-race", Harness: "agy"}, true
			}
			return conv.PhoneBinding{}, false
		},
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	prov := dialTestCore(t, p)
	prov.send(t, map[string]any{"id": "reg", "method": "phone.register", "device_id": "d-race", "tools": standardPhoneTools()})
	prov.readMap(t)

	ev := conv.PhoneHostEvent{ConvKey: "conv-race", HostKey: "hk-race", SessionID: "s-race"}
	var lateSupMatched atomic.Bool
	lateSupChecked := make(chan struct{}, 1)
	go func() {
		for {
			_ = prov.c.SetReadDeadline(time.Now().Add(5 * time.Second))
			line, err := prov.br.ReadBytes('\n')
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(line, &m) != nil || m["type"] != "phone.call" {
				continue
			}
			reqID := m["request_id"].(string)
			msg := m["message"].(map[string]any)
			toolName := msg["params"].(map[string]any)["name"].(string)
			if toolName == "tap" {
				hub.OnCancel(ev)
				continue
			}
			if toolName == "release_gui" {
				// 此时任务已取消但仍在 h.guiTasks 中执行 defer release_gui 收尾。
				lateSupMatched.Store(hub.OnUserSupplement(ev))
				select {
				case lateSupChecked <- struct{}{}:
				default:
				}
			}
			b, _ := json.Marshal(map[string]any{
				"id":         "rp-" + reqID,
				"method":     "phone.reply",
				"request_id": reqID,
				"response": map[string]any{
					"jsonrpc": "2.0",
					"id":      msg["id"],
					"result":  map[string]any{"content": []any{map[string]any{"type": "text", "text": "released"}}},
				},
			})
			_, _ = prov.c.Write(append(b, '\n'))
		}
	}()

	caller := dialTestCore(t, p)
	caller.send(t, map[string]any{
		"id":        "call-race",
		"method":    "phone.call",
		"host":      "zeta/hk-race",
		"device_id": "d-race",
		"message": map[string]any{
			"jsonrpc": "2.0",
			"id":      11,
			"method":  "tools/call",
			"params":  map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "测试取消竞态"}},
		},
	})

	var final map[string]any
	for {
		m := caller.readMap(t)
		if m["type"] == "zeta_progress" {
			continue
		}
		final = m
		break
	}
	<-lateSupChecked
	if lateSupMatched.Load() {
		t.Fatal("OnUserSupplement must return false after OnCancel")
	}
	text, isErr := extractMCPTextResult(t, final)
	if !isErr || !strings.Contains(text, "status: cancelled") {
		t.Fatalf("expected cancelled + isError=true after OnCancel then OnUserSupplement, got isErr=%v:\n%s", isErr, text)
	}
}

func TestActiveGUITaskMarkFinishedAndCancelGuards(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	task := &activeGUITask{
		taskCtx:    ctx,
		taskCancel: cancel,
	}

	// 1. 正常 Run 返回后 markFinished，并发 OnUserSupplement（tryMarkSupplemented）必须拒绝。
	task.markFinished()
	if task.tryMarkSupplemented() {
		t.Fatal("tryMarkSupplemented must return false after markFinished")
	}
	if task.isSupplemented() {
		t.Fatal("supplemented must remain false after markFinished")
	}

	// 2. 先补充再被 OnCancel 抢占：recordHostCancel 清除 supplemented。
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	task2 := &activeGUITask{
		taskCtx:    ctx2,
		taskCancel: cancel2,
	}
	if !task2.tryMarkSupplemented() || !task2.isSupplemented() {
		t.Fatal("expected initial tryMarkSupplemented to succeed")
	}
	task2.recordHostCancel(conv.PhoneHostEvent{ConvKey: "c1"})
	if task2.isSupplemented() {
		t.Fatal("recordHostCancel must clear supplemented")
	}
	if task2.tryMarkSupplemented() {
		t.Fatal("tryMarkSupplemented must return false after recordHostCancel")
	}
}

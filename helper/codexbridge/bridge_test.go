package codexbridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

// fakeAppServer 在内存中用 io.Pipe 模拟 codex app-server 的 JSONL stdio 协议（不含 "jsonrpc":"2.0" 字段）。
type fakeAppServer struct {
	t      *testing.T
	c2sR   *io.PipeReader
	c2sW   *io.PipeWriter
	s2cR   *io.PipeReader
	s2cW   *io.PipeWriter
	writeM sync.Mutex

	mu       sync.Mutex
	handlers map[string]func(id json.RawMessage, params json.RawMessage)
	seen     []bridgekit.RPCMessage
	respCh   map[string]chan bridgekit.RPCMessage
	done     chan struct{}
}

func newFakeAppServer(t *testing.T) *fakeAppServer {
	t.Helper()
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	s := &fakeAppServer{
		t:        t,
		c2sR:     c2sR,
		c2sW:     c2sW,
		s2cR:     s2cR,
		s2cW:     s2cW,
		handlers: map[string]func(json.RawMessage, json.RawMessage){},
		respCh:   map[string]chan bridgekit.RPCMessage{},
		done:     make(chan struct{}),
	}
	go s.readLoop()
	t.Cleanup(func() {
		_ = c2sW.Close()
		_ = s2cW.Close()
		<-s.done
	})
	return s
}

func (s *fakeAppServer) on(method string, fn func(id json.RawMessage, params json.RawMessage)) {
	s.mu.Lock()
	s.handlers[method] = fn
	s.mu.Unlock()
}

func (s *fakeAppServer) readLoop() {
	defer close(s.done)
	br := bufio.NewReader(s.c2sR)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var m bridgekit.RPCMessage
			if json.Unmarshal(trimmed, &m) == nil {
				s.mu.Lock()
				s.seen = append(s.seen, m)
				h := s.handlers[m.Method]
				var rch chan bridgekit.RPCMessage
				if m.Method == "" && len(m.ID) > 0 {
					key := bridgekit.IDKey(m.ID)
					rch = s.respCh[key]
					delete(s.respCh, key)
				}
				s.mu.Unlock()
				if rch != nil {
					rch <- m
				} else if h != nil {
					go h(m.ID, m.Params)
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *fakeAppServer) send(v any) {
	b, _ := json.Marshal(v)
	b = append(b, '\n')
	s.writeM.Lock()
	_, _ = s.s2cW.Write(b)
	s.writeM.Unlock()
}

func (s *fakeAppServer) reply(id json.RawMessage, result any) {
	s.send(map[string]any{"id": id, "result": result})
}

func (s *fakeAppServer) notify(method string, params any) {
	s.send(map[string]any{"method": method, "params": params})
}

func (s *fakeAppServer) request(id string, method string, params any) bridgekit.RPCMessage {
	rawID := json.RawMessage(`"` + id + `"`)
	ch := make(chan bridgekit.RPCMessage, 1)
	s.mu.Lock()
	s.respCh[bridgekit.IDKey(rawID)] = ch
	s.mu.Unlock()
	s.send(map[string]any{"id": rawID, "method": method, "params": params})
	select {
	case m := <-ch:
		return m
	case <-time.After(3 * time.Second):
		s.t.Fatalf("timeout waiting for client reply to server request %s (%s)", method, id)
		return bridgekit.RPCMessage{}
	}
}

type testHarness struct {
	t      *testing.T
	srv    *fakeAppServer
	b      *bridge
	outBuf *syncBuffer
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (sb *syncBuffer) Write(p []byte) (int, error) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	return sb.buf.Write(p)
}

func (sb *syncBuffer) Lines() []map[string]any {
	sb.mu.Lock()
	raw := sb.buf.String()
	sb.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func newTestHarness(t *testing.T, opts RunOptions) *testHarness {
	t.Helper()
	srv := newFakeAppServer(t)
	srv.on("initialize", func(id, params json.RawMessage) {
		srv.reply(id, map[string]any{"userAgent": "Zeta/test", "codexHome": "/tmp/fake"})
	})
	srv.on("model/list", func(id, params json.RawMessage) {
		srv.reply(id, map[string]any{
			"data": []any{
				map[string]any{
					"id":          "gpt-5.4",
					"model":       "gpt-5.4",
					"displayName": "GPT-5.4",
					"isDefault":   true,
					"supportedReasoningEfforts": []any{
						map[string]any{"reasoningEffort": "low"},
						map[string]any{"reasoningEffort": "medium"},
						map[string]any{"reasoningEffort": "high"},
					},
				},
			},
		})
	})
	srv.on("skills/list", func(id, params json.RawMessage) {
		srv.reply(id, map[string]any{"data": []any{}})
	})
	srv.on("thread/start", func(id, params json.RawMessage) {
		srv.reply(id, map[string]any{
			"model": "gpt-5.4",
			"thread": map[string]any{
				"id": "thr-1",
			},
		})
	})

	home := opts.Home
	if home == "" {
		home = t.TempDir()
	}
	outBuf := &syncBuffer{}
	b := &bridge{
		Runtime:          bridgekit.NewRuntime(context.Background(), outBuf),
		opts:             opts,
		home:             home,
		stderr:           io.Discard,
		userMode:         normalizePermissionMode(opts.PermissionMode),
		currentModel:     opts.Model,
		currentEffort:    opts.Effort,
		effortOverridden: strings.TrimSpace(opts.Effort) != "",
		title:            opts.Title,
	}
	b.StartQueues()
	b.rpc = bridgekit.NewClient(srv.c2sW, srv.s2cR, codexClientConfig(
		func(method string, params json.RawMessage) {
			b.PostToLoop(func() { b.handleServerNotify(method, params) })
		},
		func(id json.RawMessage, method string, params json.RawMessage) {
			b.PostToLoop(func() { b.handleServerRequest(id, method, params) })
		},
	))
	t.Cleanup(func() { b.shutdown() })

	if _, err := initializeAppServer(b.rpc, "test"); err != nil {
		t.Fatalf("initialize failed: %v", err)
	}
	b.loadModels()
	b.loadSkills()
	return &testHarness{t: t, srv: srv, b: b, outBuf: outBuf}
}

func (h *testHarness) sendInbound(v any) {
	raw, _ := json.Marshal(v)
	h.b.PostToLoop(func() { h.b.HandleInboundLine(raw, h.b.inboundHandler()) })
}

func (h *testHarness) waitEvent(pred func(map[string]any) bool) map[string]any {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range h.outBuf.Lines() {
			if pred(m) {
				return m
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("timeout waiting for event; got lines: %v", h.outBuf.Lines())
	return nil
}

func TestBuildAppServerArgs(t *testing.T) {
	base := buildAppServerArgs()
	wantBase := []string{"app-server", "--listen", "stdio://"}
	if !slices.Equal(base, wantBase) {
		t.Fatalf("base args = %v, want %v", base, wantBase)
	}
}

func TestCodexNativePermissionModes(t *testing.T) {
	pOnReq := buildTurnPolicy("on-request", "/repo", []string{"/extra"}, "gpt-5.4", "high", "", false)
	if pOnReq.approvalPolicy != "on-request" || pOnReq.sandboxPolicy["type"] != "workspaceWrite" || pOnReq.collaborationMode != nil {
		t.Fatalf("on-request policy mismatch: %+v", pOnReq)
	}
	pReadOnly := buildTurnPolicy("read-only", "/repo", nil, "gpt-5.4", "high", "be concise", false)
	if pReadOnly.approvalPolicy != "on-request" || pReadOnly.sandboxPolicy["type"] != "readOnly" || pReadOnly.collaborationMode == nil || pReadOnly.collaborationMode["mode"] != "plan" {
		t.Fatalf("read-only policy mismatch: %+v", pReadOnly)
	}
	settings := pReadOnly.collaborationMode["settings"].(map[string]any)
	if settings["model"] != "gpt-5.4" || settings["reasoning_effort"] != "high" {
		t.Fatalf("read-only settings mismatch: %+v", settings)
	}
	pFullAuto := buildTurnPolicy("full-auto", "/repo", nil, "gpt-5.4", "", "", false)
	if pFullAuto.approvalPolicy != "never" || pFullAuto.sandboxPolicy["type"] != "workspaceWrite" {
		t.Fatalf("full-auto policy mismatch: %+v", pFullAuto)
	}
	pFullAccess := buildTurnPolicy("danger-full-access", "/repo", nil, "gpt-5.4", "", "", false)
	if pFullAccess.approvalPolicy != "never" || pFullAccess.sandboxPolicy["type"] != "dangerFullAccess" {
		t.Fatalf("danger-full-access policy mismatch: %+v", pFullAccess)
	}
	// sandbox=true 时 danger-full-access 强制收紧为 workspaceWrite
	pSandboxed := buildTurnPolicy("danger-full-access", "/repo", nil, "gpt-5.4", "", "", true)
	if pSandboxed.approvalPolicy != "never" || pSandboxed.sandboxPolicy["type"] != "workspaceWrite" {
		t.Fatalf("sandboxed danger-full-access mismatch: %+v", pSandboxed)
	}
	if got := threadSandboxMode("danger-full-access", true); got != "workspace-write" {
		t.Fatalf("threadSandboxMode(danger-full-access, true) = %q, want workspace-write", got)
	}
	// 旧别名归一化到原生快捷档
	for legacy, want := range map[string]string{
		"":                  "on-request",
		"default":           "on-request",
		"acceptEdits":       "on-request",
		"plan":              "read-only",
		"auto":              "full-auto",
		"bypassPermissions": "danger-full-access",
	} {
		if got := normalizePermissionMode(legacy); got != want {
			t.Fatalf("normalizePermissionMode(%q) = %q, want %q", legacy, got, want)
		}
	}
}

func TestHandshakeStreamToolsAndUsage(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})

	// 1. control_request: initialize
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "init-1",
		"request":    map[string]any{"subtype": "initialize"},
	})
	initResp := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_response" {
			return false
		}
		r, _ := m["response"].(map[string]any)
		return r["request_id"] == "init-1"
	})
	respBody := initResp["response"].(map[string]any)["response"].(map[string]any)
	models := respBody["models"].([]any)
	if len(models) != 1 || models[0].(map[string]any)["value"] != "gpt-5.4" {
		t.Fatalf("unexpected models in initialize response: %v", models)
	}

	// 2. turn/start + streaming reasoning, text, commandExecution, fileChange, tokenUsage, turn/completed
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-1", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1"}})
		h.srv.notify("item/reasoning/summaryTextDelta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "r-1", "summaryIndex": 0, "delta": "thinking..."})
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "r-1", "type": "reasoning", "summary": []string{"thinking..."}}})
		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "cmd-1", "type": "commandExecution", "command": "go test ./...", "cwd": "/repo"}})
		h.srv.notify("item/commandExecution/outputDelta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "cmd-1", "delta": "PASS\n"})
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "cmd-1", "type": "commandExecution", "command": "go test ./...", "status": "completed", "exitCode": 0, "aggregatedOutput": "PASS\n"}})
		h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "m-1", "delta": "All tests passed."})
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "m-1", "type": "agentMessage", "text": "All tests passed."}})
		h.srv.notify("thread/tokenUsage/updated", map[string]any{
			"threadId": "thr-1",
			"turnId":   "turn-1",
			"tokenUsage": map[string]any{
				"modelContextWindow": 200000,
				"last":               map[string]any{"inputTokens": 1200, "outputTokens": 300, "cachedInputTokens": 400},
				"total":              map[string]any{"inputTokens": 1200, "outputTokens": 300, "cachedInputTokens": 400},
			},
		})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1", "status": "completed", "durationMs": 42}})
	})

	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-1",
		"message": map[string]any{"content": "run tests"},
	})

	res := h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	if res["subtype"] != "success" || res["is_error"] != false {
		t.Fatalf("unexpected result: %v", res)
	}
	usage, _ := res["usage"].(map[string]any)
	if usage["input_tokens"] != float64(800) || usage["output_tokens"] != float64(300) || usage["cache_read_input_tokens"] != float64(400) {
		t.Fatalf("unexpected usage: %v", usage)
	}
	modelUsage, _ := res["modelUsage"].(map[string]any)
	mu, _ := modelUsage["gpt-5.4"].(map[string]any)
	if mu["inputTokens"] != float64(800) || mu["outputTokens"] != float64(300) || mu["cacheReadInputTokens"] != float64(400) {
		t.Fatalf("unexpected modelUsage: %v", modelUsage)
	}

	assertStreamedTurnBlocks(t, h.outBuf.Lines())
}

func assertStreamedTurnBlocks(t *testing.T, lines []map[string]any) {
	t.Helper()
	var sawThinking, sawToolUse, sawToolResult, sawText bool
	for _, m := range lines {
		typ, _ := m["type"].(string)
		if typ != "assistant" && typ != "user" {
			continue
		}
		msg, _ := m["message"].(map[string]any)
		content, _ := msg["content"].([]any)
		for _, rawBlk := range content {
			blk, _ := rawBlk.(map[string]any)
			switch blk["type"] {
			case "thinking":
				sawThinking = sawThinking || blk["thinking"] == "thinking..."
			case "tool_use":
				sawToolUse = sawToolUse || (blk["name"] == "exec_command" && blk["id"] == "cmd-1")
			case "text":
				sawText = sawText || blk["text"] == "All tests passed."
			case "tool_result":
				sawToolResult = sawToolResult || (blk["tool_use_id"] == "cmd-1" && blk["content"] == "PASS\n")
			}
		}
	}
	if !sawThinking || !sawToolUse || !sawToolResult || !sawText {
		t.Fatalf("missing expected blocks: thinking=%v toolUse=%v toolResult=%v text=%v", sawThinking, sawToolUse, sawToolResult, sawText)
	}
}

func TestApprovalsAndUserInput(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "on-request"}})

	// 1. on-request 下 fileChange 同样走交互审批（不再伪造 acceptEdits 自动放行）
	doneFC := make(chan bridgekit.RPCMessage, 1)
	go func() {
		doneFC <- h.srv.request("fc-1", "item/fileChange/requestApproval", map[string]any{
			"threadId": "thr-1", "turnId": "t-1", "itemId": "item-fc-1", "grantRoot": "/repo",
		})
	}()
	fcReq := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_request" {
			return false
		}
		req, _ := m["request"].(map[string]any)
		return req["subtype"] == "can_use_tool" && req["tool_name"] == "file_change"
	})
	h.sendInbound(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"request_id": fcReq["request_id"],
			"response":   map[string]any{"behavior": "allow"},
		},
	})
	fcReply := <-doneFC
	var fcDec struct {
		Decision string `json:"decision"`
	}
	if json.Unmarshal(fcReply.Result, &fcDec) != nil || fcDec.Decision != "accept" {
		t.Fatalf("expected interactive accept for fileChange, got %s", string(fcReply.Result))
	}

	// 2. commandExecution 走交互审批
	doneCmd := make(chan bridgekit.RPCMessage, 1)
	go func() {
		doneCmd <- h.srv.request("cmd-req-1", "item/commandExecution/requestApproval", map[string]any{
			"threadId": "thr-1", "turnId": "t-1", "itemId": "item-cmd-1", "command": "rm -rf /tmp/x", "cwd": "/repo",
		})
	}()
	ctrlReq := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_request" {
			return false
		}
		req, _ := m["request"].(map[string]any)
		return req["subtype"] == "can_use_tool" && req["tool_name"] == "exec_command"
	})
	h.sendInbound(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"request_id": ctrlReq["request_id"],
			"response": map[string]any{
				"behavior":           "allow",
				"updatedPermissions": []any{map[string]any{"type": "addRules"}},
			},
		},
	})
	cmdReply := <-doneCmd
	var cmdDec struct {
		Decision string `json:"decision"`
	}
	if json.Unmarshal(cmdReply.Result, &cmdDec) != nil || cmdDec.Decision != "acceptForSession" {
		t.Fatalf("expected acceptForSession, got %s", string(cmdReply.Result))
	}

	// 3. item/tool/requestUserInput -> AskUserQuestion
	doneAsk := make(chan bridgekit.RPCMessage, 1)
	go func() {
		doneAsk <- h.srv.request("ask-req-1", "item/tool/requestUserInput", map[string]any{
			"threadId": "thr-1", "turnId": "t-1", "itemId": "item-ask-1", "isBlocking": true,
			"questions": []any{
				map[string]any{"id": "q1", "header": "Choice", "question": "Pick one?"},
			},
		})
	}()
	askReq := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_request" {
			return false
		}
		req, _ := m["request"].(map[string]any)
		return req["tool_name"] == "AskUserQuestion"
	})
	h.sendInbound(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"request_id": askReq["request_id"],
			"response": map[string]any{
				"behavior":     "allow",
				"updatedInput": map[string]any{"answers": map[string]string{"Pick one?": "Option A"}},
			},
		},
	})
	askReply := <-doneAsk
	var askRes struct {
		Answers map[string]struct {
			Answers []string `json:"answers"`
		} `json:"answers"`
	}
	if json.Unmarshal(askReply.Result, &askRes) != nil || !slices.Equal(askRes.Answers["q1"].Answers, []string{"Option A"}) {
		t.Fatalf("unexpected requestUserInput reply: %s", string(askReply.Result))
	}
}

func TestPlanModeImageInputInterruptAndSteer(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "plan", Effort: "high"}})

	var gotTurnParams map[string]any
	turnStarted := make(chan struct{})
	steeredCh := make(chan map[string]any, 1)
	interruptedCh := make(chan map[string]any, 1)

	h.srv.on("turn/start", func(id, params json.RawMessage) {
		_ = json.Unmarshal(params, &gotTurnParams)
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-plan-1", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-plan-1"}})
		close(turnStarted)
	})
	h.srv.on("turn/steer", func(id, params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		steeredCh <- m
		h.srv.reply(id, map[string]any{"turnId": "turn-plan-1"})
	})
	h.srv.on("turn/interrupt", func(id, params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		interruptedCh <- m
		h.srv.reply(id, map[string]any{})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-plan-1", "status": "interrupted"}})
	})

	imgBytes := []byte("fake-png-bytes")
	h.sendInbound(map[string]any{
		"type": "user",
		"uuid": "u-img",
		"message": map[string]any{
			"content": []any{
				map[string]any{"type": "text", "text": "describe image"},
				map[string]any{
					"type":   "image",
					"source": map[string]any{"media_type": "image/png", "data": base64.StdEncoding.EncodeToString(imgBytes)},
				},
			},
		},
	})
	<-turnStarted

	// 验证 system/init 携带 interrupt_send_now_v1，防止 conv.handleInit 把 sendNow 重置为 false。
	initEv := h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "system" && m["subtype"] == "init"
	})
	caps, _ := initEv["capabilities"].([]any)
	if len(caps) == 0 || caps[0] != "interrupt_send_now_v1" {
		t.Fatalf("expected system/init capabilities to include interrupt_send_now_v1, got %v", initEv["capabilities"])
	}

	// 验证 Plan 模式与 localImage 写入文件
	cm, _ := gotTurnParams["collaborationMode"].(map[string]any)
	if cm == nil || cm["mode"] != "plan" {
		t.Fatalf("expected plan collaborationMode, got %v", gotTurnParams["collaborationMode"])
	}
	inputs := gotTurnParams["input"].([]any)
	if len(inputs) != 2 || inputs[1].(map[string]any)["type"] != "localImage" {
		t.Fatalf("expected text + localImage inputs, got %v", inputs)
	}
	imgPath := inputs[1].(map[string]any)["path"].(string)
	diskBytes, err := os.ReadFile(imgPath)
	if err != nil || !bytes.Equal(diskBytes, imgBytes) {
		t.Fatalf("localImage file mismatch: err=%v bytes=%q", err, diskBytes)
	}

	// 运行中发新消息先进排队，不自动 steer；收到 interrupt(send_now=true) 才走 turn/steer。
	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-steer",
		"message": map[string]any{"content": "also check edge cases"},
	})
	select {
	case st := <-steeredCh:
		t.Fatalf("queued message should wait before send_now, got premature steer: %v", st)
	case <-time.After(100 * time.Millisecond):
	}
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "steer-1",
		"request":    map[string]any{"subtype": "interrupt", "send_now": true, "message_uuid": "u-steer"},
	})
	select {
	case st := <-steeredCh:
		if st["expectedTurnId"] != "turn-plan-1" {
			t.Fatalf("unexpected steer expectedTurnId: %v", st)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/steer")
	}
	steerResp := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_response" {
			return false
		}
		resp, _ := m["response"].(map[string]any)
		return resp != nil && resp["request_id"] == "steer-1"
	})
	respBody, _ := steerResp["response"].(map[string]any)
	inner, _ := respBody["response"].(map[string]any)
	if inner["send_now"] != "delivering" {
		t.Fatalf("expected send_now=delivering, got %v", steerResp)
	}

	// 发送 interrupt 控制请求
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "int-1",
		"request":    map[string]any{"subtype": "interrupt"},
	})
	select {
	case intr := <-interruptedCh:
		if intr["turnId"] != "turn-plan-1" {
			t.Fatalf("unexpected interrupt params: %v", intr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/interrupt")
	}
	res := h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	if res["stop_reason"] != "cancelled" {
		t.Fatalf("expected cancelled stop_reason, got %v", res)
	}
}

// TestLiveCodexAppServerHandshake 使用临时 HOME 启动真实 codex app-server 做只读握手与 model/list（不发起付费请求）。
func TestLiveCodexAppServerHandshake(t *testing.T) {
	codexBin := harness.RequireLiveCLI(t, "codex", "ZETA_CODEX_VERSION")
	tmpHome := t.TempDir()
	client, err := startAppServer(codexBin, tmpHome, tmpHome, io.Discard, nil, nil)
	if err != nil {
		t.Fatalf("startAppServer: %v", err)
	}
	defer client.Close()

	initRaw, err := initializeAppServer(client, "test")
	if err != nil {
		t.Fatalf("live codex initialize failed: %v", err)
	}
	if !strings.Contains(string(initRaw), "userAgent") {
		t.Fatalf("unexpected live initialize response: %s", string(initRaw))
	}

	modelsRaw, err := client.Call("model/list", map[string]any{})
	if err != nil {
		t.Fatalf("live codex model/list failed: %v", err)
	}
	models, defModel := parseModelList(modelsRaw)
	if len(models) == 0 || defModel == "" {
		t.Fatalf("expected non-empty live model list, got %d (default=%q)", len(models), defModel)
	}
}

func TestRunWithOptionsInProcessAndCancel(t *testing.T) {
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "fake-codex.sh")
	initLog := filepath.Join(tmp, "init.log")
	script := `#!/usr/bin/env bash
set -euo pipefail
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '%s\n' "$line" >> "` + initLog + `"
    printf '{"id":%s,"result":{"userAgent":"fake-codex"}}\n' "$id"
  elif [[ "$line" == *'"method":"model/list"'* ]]; then
    printf '{"id":%s,"result":{"data":[{"id":"gpt-5.4","model":"gpt-5.4","displayName":"GPT-5.4","isDefault":true}]}}\n' "$id"
  elif [[ "$line" == *'"method":"skills/list"'* ]]; then
    printf '{"id":%s,"result":{"data":[]}}\n' "$id"
  elif [[ "$line" == *'"method":"thread/start"'* ]]; then
    printf '{"id":%s,"result":{"model":"gpt-5.4","thread":{"id":"thr-inproc"}}}\n' "$id"
  elif [[ "$line" == *'"method":"account/rateLimits/read"'* ]] || [[ "$line" == *'"method":"account/read"'* ]]; then
    printf '{"id":%s,"error":{"code":-1,"message":"not supported"}}\n' "$id"
  fi
done
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inR, inW := io.Pipe()
	defer inW.Close()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- RunWithOptions(ctx, RunOptions{
			Options: bridgekit.Options{
				Cwd:           tmp,
				Home:          tmp,
				ClientVersion: "8.8.8-inproc",
				UsageQuery: func(_ context.Context, home string) (json.RawMessage, error) {
					return json.RawMessage(`{"home":"` + home + `"}`), nil
				},
			},
			CodexBin: fakeBin,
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
	initBytes, _ := os.ReadFile(initLog)
	if !strings.Contains(string(initBytes), `"version":"8.8.8-inproc"`) {
		t.Fatalf("ClientVersion not forwarded in initialize: %s", string(initBytes))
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

func TestCodexControlRPCTimeouts(t *testing.T) {
	for _, m := range []string{"initialize", "model/list", "thread/start", "thread/resume", "thread/fork", "thread/name/set", "turn/start", "turn/interrupt"} {
		if d := defaultRPCTimeout(m); d <= 0 {
			t.Fatalf("%s should have a positive default timeout, got %s", m, d)
		}
	}
	if d := defaultRPCTimeout("thread/compact/start"); d != 0 {
		t.Fatalf("thread/compact/start should not have a short default timeout, got %s", d)
	}

	origOpen := rpcTimeoutThreadOpen
	rpcTimeoutThreadOpen = 50 * time.Millisecond
	t.Cleanup(func() { rpcTimeoutThreadOpen = origOpen })

	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.srv.on("thread/start", func(_ json.RawMessage, _ json.RawMessage) {
		// 故意不回复，验证 ensureThread 经 bridgekit 超时返回而不挂死。
	})
	if err := h.b.ensureThread(); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("ensureThread should time out when server hangs, got %v", err)
	}
}

func TestCodexAppServerCloseKillsStubbornProcessGroup(t *testing.T) {
	origGrace := codexCloseGrace
	codexCloseGrace = 60 * time.Millisecond
	t.Cleanup(func() { codexCloseGrace = origGrace })

	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "fake-codex-stubborn.sh")
	script := `#!/usr/bin/env bash
trap '' TERM
printf '{"method":"ready"}\n'
exec sleep 60
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	readyCh := make(chan struct{}, 1)
	client, err := startAppServer(fakeBin, tmp, tmp, io.Discard, func(method string, _ json.RawMessage) {
		if method == "ready" {
			select {
			case readyCh <- struct{}{}:
			default:
			}
		}
	}, nil)
	if err != nil {
		t.Fatalf("startAppServer: %v", err)
	}

	select {
	case <-readyCh:
	case <-time.After(5 * time.Second):
		client.Close()
		t.Fatal("fake codex did not signal ready")
	}

	client.Close()
	select {
	case <-client.Done():
	default:
		t.Fatal("client.Close returned before stubborn process exited")
	}
}

func TestBashCommandFollowedByShellContextSendsOnce(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: t.TempDir(), PermissionMode: "default"}})

	var (
		mu        sync.Mutex
		turnCount int
		gotInputs []map[string]any
	)
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p struct {
			Input []map[string]any `json:"input"`
		}
		if err := json.Unmarshal(params, &p); err == nil {
			mu.Lock()
			turnCount++
			gotInputs = p.Input
			mu.Unlock()
		}
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-sh-1", "status": "inProgress"}})
		h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-sh-1", "itemId": "m-1", "delta": "看到了"})
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-sh-1", "item": map[string]any{"id": "m-1", "type": "agentMessage", "text": "看到了"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-sh-1", "status": "completed", "durationMs": 12}})
	})

	h.sendInbound(map[string]any{"type": "bash_command", "uuid": "sh-1", "command": "echo hi-codex"})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "command_lifecycle" && m["command_uuid"] == "sh-1" && m["state"] == "completed"
	})

	// 模拟 conv.shellIntoContext：命令作 shouldQuery=false 旁注，输出作普通用户消息触发模型回复
	h.sendInbound(map[string]any{
		"type":        "user",
		"uuid":        "note-1",
		"shouldQuery": false,
		"message":     map[string]any{"role": "user", "content": "<bash-input>echo hi-codex</bash-input>"},
	})
	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "ask-1",
		"message": map[string]any{"role": "user", "content": "<bash-stdout>hi-codex\n</bash-stdout><bash-stderr></bash-stderr>"},
	})

	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "result" && m["stop_reason"] == "end_turn"
	})

	mu.Lock()
	gotTurnCount := turnCount
	inputs := gotInputs
	mu.Unlock()
	if gotTurnCount != 1 || len(inputs) != 2 {
		t.Fatalf("turn/start 应触发 1 次且只带命令和输出两项，实得 %d 次 / %d 项：%v", gotTurnCount, len(inputs), inputs)
	}
	if inputs[0]["text"] != "<bash-input>echo hi-codex</bash-input>" || inputs[1]["text"] != "<bash-stdout>hi-codex\n</bash-stdout><bash-stderr></bash-stderr>" {
		t.Fatalf("turn/start 输入不对：%v", inputs)
	}
}

func TestPipelinedInitSettingsAndEffortReset(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})
	h.srv.on("thread/start", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{
			"model":           "gpt-5.4",
			"reasoningEffort": "medium",
			"thread":          map[string]any{"id": "thr-eff"},
		})
	})

	var (
		turnMu     sync.Mutex
		turnParams []map[string]any
	)
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(params, &p)
		turnMu.Lock()
		turnParams = append(turnParams, p)
		idx := len(turnParams)
		turnMu.Unlock()
		tid := "turn-eff-" + string(rune('0'+idx))
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": tid, "status": "inProgress"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-eff", "turn": map[string]any{"id": tid, "status": "completed", "durationMs": 5}})
	})

	waitCtrl := func(reqID string) map[string]any {
		ev := h.waitEvent(func(m map[string]any) bool {
			if m["type"] != "control_response" {
				return false
			}
			r, _ := m["response"].(map[string]any)
			return r["request_id"] == reqID
		})
		r, _ := ev["response"].(map[string]any)
		body, _ := r["response"].(map[string]any)
		return body
	}

	// 1) 流水线发送 initialize + get_context_usage + get_settings
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "cu-1", "request": map[string]any{"subtype": "get_context_usage"}})
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "gs-1", "request": map[string]any{"subtype": "get_settings"}})

	initBody := waitCtrl("init-1")
	if initBody["current_model"] != "gpt-5.4" {
		t.Fatalf("initialize current_model = %v, want gpt-5.4", initBody["current_model"])
	}
	cuBody := waitCtrl("cu-1")
	if cuBody["model"] != "gpt-5.4" {
		t.Fatalf("get_context_usage model = %v, want gpt-5.4", cuBody["model"])
	}
	gs1 := waitCtrl("gs-1")
	applied1, _ := gs1["applied"].(map[string]any)
	if applied1["effort"] != "medium" {
		t.Fatalf("initial get_settings effort = %v, want medium", applied1["effort"])
	}

	// 2) 显式覆盖为 high -> turn/start 携带 effort=high
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "af-high", "request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": "high"}}})
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "gs-2", "request": map[string]any{"subtype": "get_settings"}})
	waitCtrl("af-high")
	gs2 := waitCtrl("gs-2")
	if gs2["applied"].(map[string]any)["effort"] != "high" {
		t.Fatalf("overridden get_settings effort = %v, want high", gs2["applied"])
	}
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "turn 1"}})
	h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "result" {
			return false
		}
		turnMu.Lock()
		defer turnMu.Unlock()
		return len(turnParams) == 1
	})

	// 3) 传入 effortLevel: null 恢复 defaultEffort -> get_settings 返回 medium，turn/start 省略 effort
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "af-null", "request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": nil}}})
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "gs-3", "request": map[string]any{"subtype": "get_settings"}})
	waitCtrl("af-null")
	gs3 := waitCtrl("gs-3")
	if gs3["applied"].(map[string]any)["effort"] != "medium" {
		t.Fatalf("reset get_settings effort = %v, want medium", gs3["applied"])
	}
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "turn 2"}})
	h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "result" {
			return false
		}
		turnMu.Lock()
		defer turnMu.Unlock()
		return len(turnParams) == 2
	})

	turnMu.Lock()
	defer turnMu.Unlock()
	if turnParams[0]["effort"] != "high" {
		t.Fatalf("first turn effort = %v, want high", turnParams[0]["effort"])
	}
	if _, has := turnParams[1]["effort"]; has {
		t.Fatalf("reset turn should omit effort, got %v", turnParams[1]["effort"])
	}
}

func TestPipelinedGetSettingsDoesNotRetryAfterInitializeFailure(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	var (
		mu         sync.Mutex
		startCalls int
	)
	h.srv.on("thread/start", func(id, _ json.RawMessage) {
		mu.Lock()
		startCalls++
		mu.Unlock()
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "boom"}})
	})

	h.sendInbound(map[string]any{"type": "control_request", "request_id": "init-fail", "request": map[string]any{"subtype": "initialize"}})
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "gs-after-fail", "request": map[string]any{"subtype": "get_settings"}})

	initEv := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_response" {
			return false
		}
		r, _ := m["response"].(map[string]any)
		return r["request_id"] == "init-fail"
	})
	if initEv["response"].(map[string]any)["subtype"] != "error" {
		t.Fatalf("initialize should fail, got %v", initEv)
	}
	h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_response" {
			return false
		}
		r, _ := m["response"].(map[string]any)
		return r["request_id"] == "gs-after-fail"
	})

	mu.Lock()
	gotCalls := startCalls
	mu.Unlock()
	if gotCalls != 1 {
		t.Fatalf("thread/start calls = %d, want 1 (get_settings must not retry ensureThread)", gotCalls)
	}
}

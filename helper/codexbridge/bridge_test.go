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
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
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
	mu     sync.Mutex
	buf    bytes.Buffer
	notify chan struct{}
}

func (sb *syncBuffer) Write(p []byte) (int, error) {
	sb.mu.Lock()
	n, err := sb.buf.Write(p)
	sb.mu.Unlock()
	if sb.notify != nil {
		select {
		case sb.notify <- struct{}{}:
		default:
		}
	}
	return n, err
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
	return newConfiguredHarness(t, opts, nil)
}

// newConfiguredHarness 起一个 Codex 生效配置为 config 的桥接。
func newConfiguredHarness(t *testing.T, opts RunOptions, config map[string]any) *testHarness {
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
	srv.on("thread/settings/update", func(id, params json.RawMessage) {
		srv.reply(id, map[string]any{})
	})
	srv.on("skills/list", func(id, params json.RawMessage) {
		srv.reply(id, map[string]any{"data": []any{}})
	})
	srv.on("config/read", func(id, params json.RawMessage) {
		srv.reply(id, map[string]any{"config": config, "origins": map[string]any{}, "layers": nil})
	})
	srv.on("thread/start", func(id, params json.RawMessage) {
		srv.reply(id, map[string]any{
			"model": "gpt-5.4",
			"thread": map[string]any{
				"id": "thr-1",
			},
		})
	})

	if opts.Home == "" {
		opts.Home = t.TempDir()
	}
	outBuf := &syncBuffer{notify: make(chan struct{}, 1)}
	b := newBridge(context.Background(), opts, outBuf, io.Discard)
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
	b.load()
	return &testHarness{t: t, srv: srv, b: b, outBuf: outBuf}
}

func (h *testHarness) sendInbound(v any) {
	raw, _ := json.Marshal(v)
	h.b.PostToLoop(func() { h.b.HandleInboundLine(raw, h.b.inboundHandler()) })
}

func (h *testHarness) waitEvent(pred func(map[string]any) bool) map[string]any {
	h.t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		for _, m := range h.outBuf.Lines() {
			if pred(m) {
				return m
			}
		}
		select {
		case <-h.outBuf.notify:
		case <-timer.C:
			h.t.Fatalf("timeout waiting for event; got lines: %v", h.outBuf.Lines())
			return nil
		}
	}
}

func TestBuildAppServerArgs(t *testing.T) {
	t.Parallel()
	base := buildAppServerArgs()
	wantBase := []string{"app-server", "--listen", "stdio://"}
	if !slices.Equal(base, wantBase) {
		t.Fatalf("base args = %v, want %v", base, wantBase)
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
	caps, _ := respBody["capabilities"].([]any)
	if !slices.Contains(caps, any("step_inject_non_cancellable_v1")) {
		t.Fatalf("unexpected capabilities in initialize response: %v", respBody["capabilities"])
	}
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
		for _, id := range []string{"other", "turn-1", "turn-1"} {
			n := 500
			if id == "other" {
				n = 5000
			}
			h.srv.notify("thread/tokenUsage/updated", map[string]any{
				"threadId": "thr-1", "turnId": id,
				"tokenUsage": map[string]any{
					"last":  map[string]any{"inputTokens": n, "outputTokens": 50},
					"total": map[string]any{"inputTokens": n, "outputTokens": 50},
				},
			})
		}
		h.srv.notify("thread/tokenUsage/updated", map[string]any{
			"threadId": "thr-1",
			"turnId":   "turn-1",
			"tokenUsage": map[string]any{
				"modelContextWindow": 200000,
				"last":               map[string]any{"inputTokens": 1200, "outputTokens": 300, "cachedInputTokens": 400},
				"total":              map[string]any{"inputTokens": 1700, "outputTokens": 350, "cachedInputTokens": 400},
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
	if mu["inputTokens"] != float64(1300) || mu["outputTokens"] != float64(350) || mu["cacheReadInputTokens"] != float64(400) {
		t.Fatalf("unexpected modelUsage: %v", modelUsage)
	}

	assertStreamedTurnBlocks(t, h.outBuf.Lines())
	tracker := ctxusage.New()
	for _, frame := range h.outBuf.Lines() {
		if frame["type"] == "result" {
			checkLiveUsage(t, tracker.Snapshot(nil))
		}
		line, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		tracker.Observe(line)
	}
	u := tracker.Snapshot(nil)
	checkLiveUsage(t, u)
	if u.Turns[0].DurationMs == nil || *u.Turns[0].DurationMs != 42 {
		t.Fatalf("轮次耗时 = %+v", u.Turns)
	}
}

func checkLiveUsage(t *testing.T, u ctxusage.Usage) {
	t.Helper()
	if len(u.Turns) != 1 || u.Total != (ctxusage.Tokens{Input: 1300, CacheRead: 400, Output: 350}) ||
		u.TotalCost == nil || u.CostPartial || u.ContextTokens == nil || *u.ContextTokens != 1200 || u.ContextWindow == nil || *u.ContextWindow != 200000 {
		t.Fatalf("用量 = %+v", u)
	}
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
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: harnessdef.CodexModeAutoReview}})

	// 1. 自动审批时仍落到用户这里的改文件确认由用户答，桥接不代答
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

func TestImageInputInterruptAndSteer(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Effort: "high"}})

	var gotTurnParams map[string]any
	turnStarted := make(chan struct{})
	steeredCh := make(chan map[string]any, 1)
	steerAcked := make(chan struct{}, 1)
	interruptedCh := make(chan map[string]any, 1)
	h.b.onSteerReply = func() { steerAcked <- struct{}{} }

	h.srv.on("turn/start", func(id, params json.RawMessage) {
		_ = json.Unmarshal(params, &gotTurnParams)
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-plan-1", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-plan-1"}})
		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-plan-1", "item": map[string]any{"id": "um-init", "type": "userMessage"}})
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

	// 验证 system/init 携带 step_inject_non_cancellable_v1，声明统一单步注入能力。
	initEv := h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "system" && m["subtype"] == "init"
	})
	caps, _ := initEv["capabilities"].([]any)
	if len(caps) == 0 || caps[0] != "step_inject_non_cancellable_v1" {
		t.Fatalf("expected system/init capabilities to include step_inject_non_cancellable_v1, got %v", initEv["capabilities"])
	}

	// 验证 localImage 写入文件
	inputs := gotTurnParams["input"].([]any)
	if len(inputs) != 2 || inputs[1].(map[string]any)["type"] != "localImage" {
		t.Fatalf("expected text + localImage inputs, got %v", inputs)
	}
	imgPath := inputs[1].(map[string]any)["path"].(string)
	diskBytes, err := os.ReadFile(imgPath)
	if err != nil || !bytes.Equal(diskBytes, imgBytes) {
		t.Fatalf("localImage file mismatch: err=%v bytes=%q", err, diskBytes)
	}

	// 运行中发新消息直接自动通过 turn/steer 注入，等待 item/started(userMessage) 才发 command_lifecycle/started。
	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-steer",
		"message": map[string]any{"content": "also check edge cases"},
	})
	select {
	case st := <-steeredCh:
		if st["expectedTurnId"] != "turn-plan-1" {
			t.Fatalf("unexpected steer expectedTurnId: %v", st)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/steer")
	}
	select {
	case <-steerAcked:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for steer ack")
	}
	h.b.RunOnLoop(func() {})
	for _, m := range h.outBuf.Lines() {
		if m["type"] == "command_lifecycle" && m["command_uuid"] == "u-steer" {
			t.Fatalf("u-steer should not emit command_lifecycle before item/started(userMessage), got %v", m)
		}
	}

	h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-plan-1", "item": map[string]any{"id": "um-steer", "type": "userMessage"}})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-steer" && m["state"] == "started"
	})

	// 发送 interrupt 控制请求
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "int-1",
		"request":    map[string]any{"subtype": "interrupt", "cancel_queued": true},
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
	page := parseModelList(modelsRaw)
	models, defModel := page.models, page.defModel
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
  elif [[ -n "$id" ]]; then
    # 同真实 app-server：不认识的请求立即回错误，不让调用方等到超时
    printf '{"id":%s,"error":{"code":-32601,"message":"method not found"}}\n' "$id"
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

	// 3) 传入 effortLevel: null 恢复 defaultEffort -> get_settings 返回 medium，turn/start 明确恢复 medium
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
	if turnParams[1]["effort"] != "medium" {
		t.Fatalf("恢复时应覆盖上轮的强度, got %v", turnParams[1]["effort"])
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

func (h *testHarness) waitControlResp(reqID string) map[string]any {
	h.t.Helper()
	ev := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_response" {
			return false
		}
		r, _ := m["response"].(map[string]any)
		return r["request_id"] == reqID
	})
	r, _ := ev["response"].(map[string]any)
	return r
}

func (h *testHarness) sendPromptResp(reqID string, body map[string]any) {
	h.sendInbound(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"request_id": reqID,
			"response":   body,
		},
	})
}

func TestCompactCommandStartsAndHandlesFailure(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	var (
		mu      sync.Mutex
		calls   int
		gotTIDs []string
	)
	h.srv.on("thread/compact/start", func(id, params json.RawMessage) {
		var p struct {
			ThreadID string `json:"threadId"`
		}
		_ = json.Unmarshal(params, &p)
		mu.Lock()
		calls++
		cur := calls
		gotTIDs = append(gotTIDs, p.ThreadID)
		mu.Unlock()
		if cur == 1 {
			h.srv.notify("turn/started", map[string]any{"threadId": p.ThreadID, "turn": map[string]any{"id": "compact-1"}})
			h.srv.notify("thread/tokenUsage/updated", map[string]any{"threadId": p.ThreadID, "turnId": "compact-1", "tokenUsage": map[string]any{"total": map[string]any{"inputTokens": 120}}})
			h.srv.reply(id, map[string]any{})
			item := map[string]any{"threadId": p.ThreadID, "turnId": "compact-1", "item": map[string]any{"type": "contextCompaction", "id": "cmp"}}
			h.srv.notify("item/started", item)
			h.srv.notify("item/completed", item)
			h.srv.notify("thread/compacted", map[string]any{"threadId": p.ThreadID, "turnId": "compact-1"})
			h.srv.notify("thread/tokenUsage/updated", map[string]any{"threadId": p.ThreadID, "turnId": "compact-1", "tokenUsage": map[string]any{"total": map[string]any{"inputTokens": 200}}})
			h.srv.notify("turn/completed", map[string]any{"threadId": p.ThreadID, "turn": map[string]any{"id": "compact-1", "status": "completed", "durationMs": 42}})
			return
		}
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "compact failed"}})
	})

	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-cmp-1",
		"message": map[string]any{"content": "/compact 保留关键结论"},
	})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "system" && m["subtype"] == "compact_boundary" && m["session_id"] == "thr-1"
	})
	resOK := h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "result" && m["subtype"] == "success" && m["session_id"] == "thr-1"
	})
	if resOK["is_error"] == true || resOK["duration_ms"] != float64(42) {
		t.Fatalf("compact success result should not be error: %v", resOK)
	}
	meter := ctxusage.New()
	for _, frame := range h.outBuf.Lines() {
		line, _ := json.Marshal(frame)
		meter.Observe(line)
	}
	if got := meter.Snapshot(nil); got.Compactions != 1 || len(got.Turns) != 1 || got.Total.Input != 200 {
		t.Fatalf("压缩用量 = %+v", got)
	}

	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-cmp-2",
		"message": map[string]any{"content": "/compact"},
	})
	resErr := h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "result" && m["subtype"] == "error_during_execution"
	})
	if resErr["is_error"] != true || !strings.Contains(resErr["result"].(string), "compact failed") {
		t.Fatalf("unexpected compact error result: %v", resErr)
	}

	mu.Lock()
	defer mu.Unlock()
	if calls != 2 || !slices.Equal(gotTIDs, []string{"thr-1", "thr-1"}) {
		t.Fatalf("thread/compact/start calls=%d tids=%v", calls, gotTIDs)
	}
}

func TestClearCommandInterruptsResetsSessionAndClearsState(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	var (
		mu        sync.Mutex
		startSeq  int
		turnTIDs  []string
		intCalled = make(chan map[string]any, 1)
	)
	h.srv.on("thread/start", func(id, _ json.RawMessage) {
		mu.Lock()
		startSeq++
		tid := "thr-" + string(rune('0'+startSeq))
		mu.Unlock()
		h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": tid}})
	})
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p struct {
			ThreadID string `json:"threadId"`
		}
		_ = json.Unmarshal(params, &p)
		mu.Lock()
		turnTIDs = append(turnTIDs, p.ThreadID)
		mu.Unlock()
		tid := "turn-" + p.ThreadID
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": tid, "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": p.ThreadID, "turn": map[string]any{"id": tid}})
		if p.ThreadID == "thr-1" {
			h.srv.notify("thread/tokenUsage/updated", map[string]any{
				"threadId": "thr-1",
				"turnId":   tid,
				"tokenUsage": map[string]any{
					"modelContextWindow": 200000,
					"last":               map[string]any{"inputTokens": 1200, "outputTokens": 100},
					"total":              map[string]any{"inputTokens": 1200, "outputTokens": 100},
				},
			})
			return
		}
		h.srv.notify("turn/completed", map[string]any{"threadId": p.ThreadID, "turn": map[string]any{"id": tid, "status": "completed"}})
	})
	h.srv.on("turn/interrupt", func(id, params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		intCalled <- m
		h.srv.reply(id, map[string]any{})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-thr-1", "status": "interrupted"}})
	})

	// 第一轮运行中，注入用量、挂起审批与排队消息，再发 /clear。
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "first"}})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "stream_event"
	})

	permCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		permCh <- h.srv.request("clr-perm", "item/commandExecution/requestApproval", map[string]any{
			"threadId": "thr-1", "turnId": "turn-thr-1", "itemId": "item-clr-1", "command": "ls",
		})
	}()
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "control_request"
	})

	h.sendInbound(map[string]any{"type": "user", "uuid": "u-note", "shouldQuery": false, "message": map[string]any{"content": "stale note"}})
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-queued", "message": map[string]any{"content": "queued"}})
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-clear", "message": map[string]any{"content": "/clear"}})

	select {
	case intr := <-intCalled:
		if intr["turnId"] != "turn-thr-1" {
			t.Fatalf("unexpected interrupt params: %v", intr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/interrupt on /clear")
	}
	if reply := <-permCh; !strings.Contains(string(reply.Result), `"cancel"`) {
		t.Fatalf("pending prompt should cancel on /clear, got %s", string(reply.Result))
	}

	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-queued" && m["state"] == "cancelled"
	})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "conversation_reset" && m["new_conversation_id"] == "thr-2"
	})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "result" && m["subtype"] == "success" && m["session_id"] == "thr-2"
	})

	// 重置后上下文占用应清零（省略 totalTokens），且后续消息发往新线程 thr-2。
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "cu-after", "request": map[string]any{"subtype": "get_context_usage"}})
	cuResp := h.waitControlResp("cu-after")["response"].(map[string]any)
	if _, has := cuResp["totalTokens"]; has {
		t.Fatalf("totalTokens after /clear = %v, want omitted", cuResp["totalTokens"])
	}

	h.sendInbound(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "after clear"}})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "result" && m["session_id"] == "thr-2" && m["stop_reason"] == "end_turn"
	})

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(turnTIDs, []string{"thr-1", "thr-2"}) {
		t.Fatalf("turn/start threadIds = %v, want [thr-1 thr-2]", turnTIDs)
	}
}

func (h *testHarness) waitOutTitle(want string) {
	h.t.Helper()
	h.waitEvent(func(m map[string]any) bool { return m["subtype"] == "session_title_changed" && m["title"] == want })
}

func TestThreadResumeAndForkOpenRequests(t *testing.T) {
	t.Run("resume", func(t *testing.T) {
		h := newTestHarness(t, RunOptions{Options: bridgekit.Options{
			Cwd: "/repo", Resume: "thr-old", Title: "忽略标题", SystemPrompt: "stay concise",
		}})
		var (
			gotParams map[string]any
			nameSet   int
		)
		h.srv.on("thread/resume", func(id, params json.RawMessage) {
			_ = json.Unmarshal(params, &gotParams)
			h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-old"}})
		})
		h.srv.on("thread/name/set", func(id, _ json.RawMessage) {
			nameSet++
			h.srv.reply(id, map[string]any{})
		})

		h.sendInbound(map[string]any{"type": "control_request", "request_id": "init-res", "request": map[string]any{"subtype": "initialize"}})
		resp := h.waitControlResp("init-res")
		if resp["subtype"] != "success" || h.b.SessionID() != "thr-old" {
			t.Fatalf("resume failed: resp=%v sid=%q", resp, h.b.SessionID())
		}
		if gotParams["threadId"] != "thr-old" || gotParams["developerInstructions"] != "stay concise" || gotParams["approvalsReviewer"] != "user" {
			t.Fatalf("unexpected thread/resume params: %v", gotParams)
		}
		if nameSet != 0 {
			t.Fatalf("resume must not call thread/name/set, called %d times", nameSet)
		}
	})

	t.Run("native_name", func(t *testing.T) {
		h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Resume: "thr-native"}})
		h.srv.on("thread/resume", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"thread": map[string]any{"id": "thr-native", "name": "原生名称", "preview": "用户首句"}})
		})
		h.sendInbound(map[string]any{"type": "control_request", "request_id": "init-native", "request": map[string]any{"subtype": "initialize"}})
		h.waitOutTitle("原生名称")
		h.notifyRaw("thread/name/updated", `{"threadId":"thr-native","threadName":"改名后"}`)
		h.waitOutTitle("改名后")
	})

	t.Run("fork_then_clear_starts_fresh", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{
			Cwd: "/repo", Resume: "thr-src", ForkSession: true, Title: "分支 · 原题",
		}}, map[string]any{"approvals_reviewer": "auto_review"})
		var forkParams map[string]any
		names := make(chan string, 2)
		h.srv.on("thread/name/set", func(id, params json.RawMessage) {
			var p struct {
				ThreadID string `json:"threadId"`
				Name     string
			}
			if err := json.Unmarshal(params, &p); err != nil {
				t.Error(err)
			}
			names <- p.ThreadID + "=" + p.Name
			h.srv.reply(id, map[string]any{})
		})
		startCalls := 0
		h.srv.on("thread/fork", func(id, params json.RawMessage) {
			_ = json.Unmarshal(params, &forkParams)
			h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-forked"}})
		})
		h.srv.on("thread/start", func(id, _ json.RawMessage) {
			startCalls++
			h.notifyRaw("thread/name/updated", `{"threadId":"thr-forked","threadName":"迟到的旧标题"}`)
			h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-new"}})
		})

		h.sendInbound(map[string]any{"type": "control_request", "request_id": "init-fork", "request": map[string]any{"subtype": "initialize"}})
		resp := h.waitControlResp("init-fork")
		if resp["subtype"] != "success" || h.b.SessionID() != "thr-forked" {
			t.Fatalf("fork failed: resp=%v sid=%q", resp, h.b.SessionID())
		}
		if forkParams["threadId"] != "thr-src" || forkParams["approvalsReviewer"] != "auto_review" {
			t.Fatalf("unexpected thread/fork params: %v", forkParams)
		}

		// ForkSession / Resume 消费一次后清空，后续 /clear 应新建 thread/start。
		h.sendInbound(map[string]any{"type": "user", "uuid": "u-clr", "message": map[string]any{"content": "/clear"}})
		h.waitEvent(func(m map[string]any) bool {
			return m["type"] == "conversation_reset" && m["new_conversation_id"] == "thr-new"
		})
		if startCalls != 1 {
			t.Fatalf("expected thread/start once after /clear, got %d", startCalls)
		}
		if len(names) != 1 || <-names != "thr-forked=分支 · 原题" {
			t.Fatal("分支标题只应写给新分支，/clear 后不能再写上一条的标题")
		}
	})
}

type permApprovalCase struct {
	name      string
	itemID    string
	perms     any
	resp      map[string]any
	wantScope string
	emptyPerm bool
}

func assertPermissionApprovalCase(t *testing.T, h *testHarness, tc permApprovalCase) {
	t.Helper()
	params := map[string]any{"threadId": "thr-1", "turnId": "t-1", "itemId": tc.itemID, "cwd": "/repo", "reason": "need write"}
	if tc.perms != nil {
		params["permissions"] = tc.perms
	}
	replyCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		replyCh <- h.srv.request("rpc-"+tc.itemID, "item/permissions/requestApproval", params)
	}()
	ctrl := h.waitEvent(func(m map[string]any) bool {
		req, _ := m["request"].(map[string]any)
		return m["type"] == "control_request" && req != nil && req["subtype"] == "can_use_tool" && req["tool_use_id"] == tc.itemID
	})
	reqBody := ctrl["request"].(map[string]any)
	if reqBody["tool_name"] != "exec_command" || reqBody["decision_reason"] != "need write" || reqBody["permission_suggestions"] != nil {
		t.Fatalf("unexpected permissions control_request: %v", reqBody)
	}
	h.sendPromptResp(ctrl["request_id"].(string), tc.resp)

	rpcReply := <-replyCh
	var res map[string]any
	if json.Unmarshal(rpcReply.Result, &res) != nil {
		t.Fatalf("unmarshal reply: %s", string(rpcReply.Result))
	}
	assertPermissionApprovalResult(t, res, tc)
}

func assertPermissionApprovalResult(t *testing.T, res map[string]any, tc permApprovalCase) {
	t.Helper()
	if tc.wantScope != "" && res["scope"] != tc.wantScope {
		t.Fatalf("scope = %v, want %q", res["scope"], tc.wantScope)
	}
	if tc.wantScope == "" && res["scope"] != nil {
		t.Fatalf("deny should omit scope, got %v", res)
	}
	gotPerms, _ := res["permissions"].(map[string]any)
	if tc.emptyPerm != (len(gotPerms) == 0) {
		t.Fatalf("permissions = %v, want empty=%v", gotPerms, tc.emptyPerm)
	}
}

func TestPermissionsApprovalPrompts(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: harnessdef.CodexModeAutoReview}})
	permCases := []permApprovalCase{
		{
			name:      "allow_turn",
			itemID:    "p-1",
			perms:     map[string]any{"fileSystem": map[string]any{"write": []string{"/tmp"}}},
			resp:      map[string]any{"behavior": "allow"},
			wantScope: "turn",
		},
		{
			name:      "allow_session",
			itemID:    "p-2",
			perms:     map[string]any{"network": true},
			resp:      map[string]any{"behavior": "allow", "updatedPermissions": []any{map[string]any{"type": "addRules"}}},
			wantScope: "session",
		},
		{
			name:      "allow_empty_permissions",
			itemID:    "p-3",
			perms:     nil,
			resp:      map[string]any{"behavior": "allow"},
			wantScope: "turn",
			emptyPerm: true,
		},
		{
			name:      "deny",
			itemID:    "p-4",
			perms:     map[string]any{"network": true},
			resp:      map[string]any{"behavior": "deny"},
			emptyPerm: true,
		},
	}
	for _, tc := range permCases {
		t.Run(tc.name, func(t *testing.T) {
			assertPermissionApprovalCase(t, h, tc)
		})
	}
}

func TestElicitationPrompts(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: harnessdef.CodexModeAutoReview}})

	elReply1 := make(chan bridgekit.RPCMessage, 1)
	go func() {
		elReply1 <- h.srv.request("el-1", "mcpServer/elicitation/request", map[string]any{
			"serverName":      "github",
			"message":         "请输入凭据",
			"mode":            "form",
			"url":             "https://example.com/auth",
			"requestedSchema": map[string]any{"type": "object"},
		})
	}()
	elReq1 := h.waitEvent(func(m map[string]any) bool {
		req, _ := m["request"].(map[string]any)
		return m["type"] == "control_request" && req != nil && req["subtype"] == "elicitation"
	})
	body1 := elReq1["request"].(map[string]any)
	if body1["mcp_server_name"] != "github" || body1["message"] != "请输入凭据" || body1["requested_schema"] == nil {
		t.Fatalf("unexpected elicitation request: %v", body1)
	}
	h.sendPromptResp(elReq1["request_id"].(string), map[string]any{
		"action":  "accept",
		"content": map[string]any{"token": "sec"},
	})
	var r1 struct {
		Action  string         `json:"action"`
		Content map[string]any `json:"content"`
	}
	if err := json.Unmarshal((<-elReply1).Result, &r1); err != nil || r1.Action != "accept" || r1.Content["token"] != "sec" {
		t.Fatalf("unexpected elicitation accept reply: %+v (%v)", r1, err)
	}

	elReply2 := make(chan bridgekit.RPCMessage, 1)
	go func() {
		elReply2 <- h.srv.request("el-2", "mcpServer/elicitation/request", map[string]any{"message": "confirm"})
	}()
	elReq2 := h.waitEvent(func(m map[string]any) bool {
		req, _ := m["request"].(map[string]any)
		return m["type"] == "control_request" && m["request_id"] != elReq1["request_id"] && req != nil && req["subtype"] == "elicitation"
	})
	if elReq2["request"].(map[string]any)["mcp_server_name"] != "Codex" {
		t.Fatalf("empty serverName should fallback to Codex, got %v", elReq2["request"])
	}
	h.sendPromptResp(elReq2["request_id"].(string), map[string]any{})
	var r2 struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal((<-elReply2).Result, &r2); err != nil || r2.Action != "cancel" {
		t.Fatalf("empty elicitation response should default to cancel, got %+v (%v)", r2, err)
	}
}

func TestDeniedToolsRulesAndAutoDecline(t *testing.T) {
	denied := []string{"exec_command(rm *)", "file_change"}
	if !isToolDenied("exec_command", denied) || !isToolDenied("file_change", denied) {
		t.Fatal("isToolDenied should match exact and prefix(rule)")
	}
	if isToolDenied("exec_command_extra", denied) || isToolDenied("web_search", denied) {
		t.Fatal("isToolDenied matched unrelated tool")
	}

	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: harnessdef.CodexModeAutoReview}})
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "deny-set",
		"request": map[string]any{
			"subtype":  "apply_flag_settings",
			"settings": map[string]any{"permissions": map[string]any{"deny": []string{" exec_command(rm *) ", "file_change"}}},
		},
	})
	h.waitControlResp("deny-set")

	cmdReply := h.srv.request("deny-cmd", "item/commandExecution/requestApproval", map[string]any{
		"threadId": "thr-1", "turnId": "t-1", "itemId": "i-cmd", "command": "rm -rf /tmp/x",
	})
	fcReply := h.srv.request("deny-fc", "item/fileChange/requestApproval", map[string]any{
		"threadId": "thr-1", "turnId": "t-1", "itemId": "i-fc", "grantRoot": "/repo",
	})
	if !strings.Contains(string(cmdReply.Result), `"decline"`) || !strings.Contains(string(fcReply.Result), `"decline"`) {
		t.Fatalf("denied tools should auto-decline: cmd=%s fc=%s", string(cmdReply.Result), string(fcReply.Result))
	}
	for _, m := range h.outBuf.Lines() {
		if m["type"] == "control_request" {
			t.Fatalf("denied tools must not emit control_request: %v", m)
		}
	}

	// 清空 deny 规则后应恢复弹窗确认。
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "deny-clear",
		"request": map[string]any{
			"subtype":  "apply_flag_settings",
			"settings": map[string]any{"permissions": map[string]any{"deny": []string{}}},
		},
	})
	h.waitControlResp("deny-clear")

	allowCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		allowCh <- h.srv.request("allow-cmd", "item/commandExecution/requestApproval", map[string]any{
			"threadId": "thr-1", "turnId": "t-1", "itemId": "i-cmd-2", "command": "ls",
		})
	}()
	ctrl := h.waitEvent(func(m map[string]any) bool { return m["type"] == "control_request" })
	h.sendPromptResp(ctrl["request_id"].(string), map[string]any{"behavior": "allow"})
	if reply := <-allowCh; !strings.Contains(string(reply.Result), `"accept"`) {
		t.Fatalf("cleared deny list should prompt and accept, got %s", string(reply.Result))
	}
}

func TestControlEndSessionCancelsPromptsAndInterruptsTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: harnessdef.CodexModeAutoReview}})
	exitCh := make(chan int, 1)
	go func() {
		exitCh <- h.b.WaitExit(h.b.rpcDone())
	}()

	turnReady := make(chan struct{})
	intrCh := make(chan map[string]any, 1)
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-end-1", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-end-1"}})
		close(turnReady)
	})
	h.srv.on("turn/interrupt", func(id, params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		intrCh <- m
		h.srv.reply(id, map[string]any{})
	})

	h.sendInbound(map[string]any{"type": "user", "uuid": "u-end", "message": map[string]any{"content": "working"}})
	<-turnReady
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "system" && m["subtype"] == "init"
	})

	elReplyCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		elReplyCh <- h.srv.request("el-end", "mcpServer/elicitation/request", map[string]any{"serverName": "s", "message": "wait"})
	}()
	elReq := h.waitEvent(func(m map[string]any) bool { return m["type"] == "control_request" })

	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "end-1",
		"request":    map[string]any{"subtype": "end_session"},
	})

	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "control_cancel_request" && m["request_id"] == elReq["request_id"]
	})
	if reply := <-elReplyCh; !strings.Contains(string(reply.Result), `"cancel"`) {
		t.Fatalf("pending elicitation should cancel on end_session, got %s", string(reply.Result))
	}
	select {
	case intr := <-intrCh:
		if intr["threadId"] != "thr-1" || intr["turnId"] != "turn-end-1" {
			t.Fatalf("unexpected turn/interrupt params: %v", intr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/interrupt on end_session")
	}

	endResp := h.waitControlResp("end-1")
	if endResp["subtype"] != "success" || !h.b.Closing.Load() {
		t.Fatalf("end_session response=%v closing=%v", endResp, h.b.Closing.Load())
	}
	select {
	case code := <-exitCh:
		if code != 0 {
			t.Fatalf("WaitExit returned %d, want 0", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for RequestExit(0)")
	}
}

// model/list 没回来时的回退模型表：没按模型限定档位的用 sessionproto.FallbackEffortLevels，不冒出 none（Codex 的模型目前都不提供它）。
func TestFallbackModelsEffortLevelsExcludeNone(t *testing.T) {
	models, _ := fallbackModels()
	if len(models) == 0 {
		t.Fatal("回退模型表为空")
	}
	full := 0
	for _, m := range models {
		levels, _ := m["supportedEffortLevels"].([]string)
		if slices.Contains(levels, "none") {
			t.Errorf("%v 的档位不该含 none：%v", m["value"], levels)
		}
		if slices.Equal(levels, sessionproto.FallbackEffortLevels) {
			full++
		}
	}
	if full == 0 {
		t.Errorf("没有一个回退模型用了 FallbackEffortLevels：%v", models)
	}
}

func TestStepInjectStartsOnUserMessageAfterToolAndAdvancesMsgPart(t *testing.T) {
	t.Run("after_tool_completion_and_notes", func(t *testing.T) {
		h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})
		steerReqCh := make(chan map[string]any, 4)
		steerAcked := make(chan struct{}, 4)
		h.b.onSteerReply = func() { steerAcked <- struct{}{} }

		h.srv.on("turn/start", func(id, params json.RawMessage) {
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-1", "status": "inProgress"}})
			h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1"}})
			h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "um-init", "type": "userMessage"}})
			h.srv.notify("item/started", map[string]any{
				"threadId": "thr-1", "turnId": "turn-1",
				"item": map[string]any{"id": "cmd-1", "type": "commandExecution", "command": "sleep 1", "cwd": "/repo"},
			})
		})
		h.srv.on("turn/steer", func(id, params json.RawMessage) {
			var m map[string]any
			_ = json.Unmarshal(params, &m)
			steerReqCh <- m
			h.srv.reply(id, map[string]any{"turnId": "turn-1"})
		})

		h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "run tool"}})
		toolStartEv := h.waitEvent(func(m map[string]any) bool {
			if m["type"] != "stream_event" {
				return false
			}
			se, _ := m["event"].(map[string]any)
			msg, _ := se["message"].(map[string]any)
			return se["type"] == "message_start" && msg != nil
		})
		part1MsgID := toolStartEv["event"].(map[string]any)["message"].(map[string]any)["id"].(string)
		h.waitEvent(func(m map[string]any) bool {
			if m["type"] != "assistant" {
				return false
			}
			b, _ := json.Marshal(m)
			return strings.Contains(string(b), `"id":"cmd-1"`)
		})

		// 附带一条旁注 + 一条插话，验证 notes 被传入 turn/steer，且 RPC 应答前不发出 command_lifecycle/started。
		h.sendInbound(map[string]any{"type": "user", "uuid": "u-note", "shouldQuery": false, "message": map[string]any{"content": "note context"}})
		h.sendInbound(map[string]any{"type": "user", "uuid": "u-steer", "message": map[string]any{"content": "check edge"}})

		var steerReq map[string]any
		select {
		case steerReq = <-steerReqCh:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for turn/steer")
		}
		steerInputs, _ := steerReq["input"].([]any)
		if len(steerInputs) != 2 || steerInputs[0].(map[string]any)["text"] != "note context" || steerInputs[1].(map[string]any)["text"] != "check edge" {
			t.Fatalf("turn/steer input 应含 context note 与插话正文，实得：%v", steerInputs)
		}
		select {
		case <-steerAcked:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for turn/steer ack")
		}
		h.b.RunOnLoop(func() {})
		for _, m := range h.outBuf.Lines() {
			if m["type"] == "command_lifecycle" && m["command_uuid"] == "u-steer" {
				t.Fatalf("turn/steer 应答后尚未收到 item/started(userMessage)，不应提前发出 started：%v", m)
			}
		}

		// 工具完成，仍不发 started；直到 item/started(userMessage) 到达后才发 started 且紧跟 tool_result 之后。
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "turn-1",
			"item": map[string]any{"id": "cmd-1", "type": "commandExecution", "command": "sleep 1", "status": "completed", "exitCode": 0, "aggregatedOutput": "ok"},
		})
		h.waitEvent(func(m map[string]any) bool {
			if m["type"] != "user" {
				return false
			}
			b, _ := json.Marshal(m)
			return strings.Contains(string(b), `"tool_use_id":"cmd-1"`)
		})
		h.b.RunOnLoop(func() {})
		for _, m := range h.outBuf.Lines() {
			if m["type"] == "command_lifecycle" && m["command_uuid"] == "u-steer" {
				t.Fatalf("tool 刚完成、item/started(userMessage) 未到前不应发出 started：%v", m)
			}
		}

		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "um-steer", "type": "userMessage"}})
		h.waitEvent(func(m map[string]any) bool {
			return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-steer" && m["state"] == "started"
		})

		h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "m-after", "delta": "got steer"})
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "m-after", "type": "agentMessage", "text": "got steer"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1", "status": "completed", "durationMs": 20}})
		// 等这一轮自己的 result：前面那条旁注（shouldQuery=false）已经补发过一条带 zeta_context_note 的 result，
		// 只认 type 会立刻匹配到它，下面检查事件顺序时第二段回答可能还没输出。
		h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" && m["zeta_context_note"] == nil })

		lines := h.outBuf.Lines()
		var idxToolResult, idxSteerStarted, idxSecondMsgStart int = -1, -1, -1
		var part2MsgID string
		for i, m := range lines {
			switch m["type"] {
			case "user":
				b, _ := json.Marshal(m)
				if strings.Contains(string(b), `"tool_use_id":"cmd-1"`) {
					idxToolResult = i
				}
			case "command_lifecycle":
				if m["command_uuid"] == "u-steer" && m["state"] == "started" {
					idxSteerStarted = i
				}
			case "stream_event":
				se, _ := m["event"].(map[string]any)
				msg, _ := se["message"].(map[string]any)
				if se["type"] == "message_start" && msg != nil && i > idxSteerStarted && idxSteerStarted >= 0 && idxSecondMsgStart < 0 {
					idxSecondMsgStart = i
					part2MsgID, _ = msg["id"].(string)
				}
			}
		}
		if idxToolResult < 0 || idxSteerStarted <= idxToolResult || idxSecondMsgStart <= idxSteerStarted {
			t.Fatalf("事件顺序不对：toolResult=%d steerStarted=%d secondMsgStart=%d", idxToolResult, idxSteerStarted, idxSecondMsgStart)
		}
		if part1MsgID == "" || part2MsgID == "" || part1MsgID == part2MsgID || !strings.HasSuffix(part1MsgID, "-1") || !strings.HasSuffix(part2MsgID, "-2") {
			t.Fatalf("msgPart 未按预期从 -1 推进到 -2：part1=%q part2=%q", part1MsgID, part2MsgID)
		}
	})

	t.Run("sequential_steers_and_text_block_close_advance", func(t *testing.T) {
		h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})
		steer1Called := make(chan json.RawMessage, 1)
		steer2Called := make(chan string, 2)
		steerAcked := make(chan struct{}, 4)
		h.b.onSteerReply = func() { steerAcked <- struct{}{} }

		h.srv.on("turn/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-seq", "status": "inProgress"}})
			h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-seq"}})
			h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "item": map[string]any{"id": "um-0", "type": "userMessage"}})
			h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "itemId": "m-1", "delta": "working..."})
		})
		var seq int
		var seqMu sync.Mutex
		h.srv.on("turn/steer", func(id, params json.RawMessage) {
			var p struct {
				Input []struct {
					Text string `json:"text"`
				} `json:"input"`
			}
			_ = json.Unmarshal(params, &p)
			seqMu.Lock()
			seq++
			cur := seq
			seqMu.Unlock()
			if cur == 1 {
				steer1Called <- id
				return
			}
			steer2Called <- p.Input[0].Text
			h.srv.reply(id, map[string]any{"turnId": "turn-seq"})
		})

		h.sendInbound(map[string]any{"type": "user", "uuid": "u-0", "message": map[string]any{"content": "start"}})
		h.waitEvent(func(m map[string]any) bool {
			se, _ := m["event"].(map[string]any)
			return m["type"] == "stream_event" && se["type"] == "content_block_delta"
		})

		// 连发两条插话：第 1 条 RPC 未返回前，第 2 条不得发出；放行第 1 条后才按顺序发出第 2 条。
		h.sendInbound(map[string]any{"type": "user", "uuid": "u-s1", "message": map[string]any{"content": "steer-one"}})
		var id1 json.RawMessage
		select {
		case id1 = <-steer1Called:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for first turn/steer")
		}
		h.sendInbound(map[string]any{"type": "user", "uuid": "u-s2", "message": map[string]any{"content": "steer-two"}})
		h.b.RunOnLoop(func() {})
		select {
		case got := <-steer2Called:
			t.Fatalf("first turn/steer still in flight, second should wait; got %q", got)
		default:
		}

		h.srv.reply(id1, map[string]any{"turnId": "turn-seq"})
		select {
		case <-steerAcked:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for steer 1 ack")
		}
		select {
		case got := <-steer2Called:
			if got != "steer-two" {
				t.Fatalf("second steer text = %q, want steer-two", got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for second turn/steer")
		}
		select {
		case <-steerAcked:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for steer 2 ack")
		}

		// 第一条 userMessage 到达：关闭开放中的 text 块（留在 -1）并推进到 -2，再发 u-s1 started。
		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "item": map[string]any{"id": "um-1", "type": "userMessage"}})
		h.waitEvent(func(m map[string]any) bool {
			return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-s1" && m["state"] == "started"
		})
		h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "itemId": "m-2", "delta": "part2"})
		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "item": map[string]any{"id": "um-2", "type": "userMessage"}})
		h.waitEvent(func(m map[string]any) bool {
			return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-s2" && m["state"] == "started"
		})
		h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "itemId": "m-3", "delta": "part3"})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-seq", "status": "completed"}})
		h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })

		var msgIDs []string
		for _, m := range h.outBuf.Lines() {
			if m["type"] == "assistant" {
				msg, _ := m["message"].(map[string]any)
				if id, _ := msg["id"].(string); id != "" {
					msgIDs = append(msgIDs, id)
				}
			}
		}
		if len(msgIDs) != 3 || !strings.HasSuffix(msgIDs[0], "-1") || !strings.HasSuffix(msgIDs[1], "-2") || !strings.HasSuffix(msgIDs[2], "-3") {
			t.Fatalf("expected 3 assistant parts (-1, -2, -3), got %v", msgIDs)
		}
	})
}

func TestInterruptCancelQueuedCancelsPendingSteersAndQueue(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})

	turnCount := 0
	var turnMu sync.Mutex
	steerAcked := make(chan struct{}, 4)
	h.b.onSteerReply = func() { steerAcked <- struct{}{} }
	steer1Done := make(chan struct{}, 1)
	steer2IDCh := make(chan json.RawMessage, 1)
	intrCh := make(chan map[string]any, 1)
	turn2Started := make(chan map[string]any, 1)

	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(params, &p)
		turnMu.Lock()
		turnCount++
		n := turnCount
		turnMu.Unlock()
		if n == 1 {
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-1", "status": "inProgress"}})
			h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1"}})
			h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "um-1", "type": "userMessage"}})
			h.srv.notify("item/started", map[string]any{
				"threadId": "thr-1", "turnId": "turn-1",
				"item": map[string]any{"id": "cmd-1", "type": "commandExecution", "command": "sleep 5"},
			})
			return
		}
		turn2Started <- p
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-2", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-2"}})
		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-2", "item": map[string]any{"id": "um-next", "type": "userMessage"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-2", "status": "completed"}})
	})

	steerCalls := 0
	var steerMu sync.Mutex
	h.srv.on("turn/steer", func(id, _ json.RawMessage) {
		steerMu.Lock()
		steerCalls++
		cur := steerCalls
		steerMu.Unlock()
		if cur == 1 {
			h.srv.reply(id, map[string]any{"turnId": "turn-1"})
			steer1Done <- struct{}{}
			return
		}
		// 第 2 条保持在途，等 interrupt(cancel_queued=true) 发出后再回包。
		steer2IDCh <- id
	})
	h.srv.on("turn/interrupt", func(id, params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		intrCh <- m
		h.srv.reply(id, map[string]any{})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1", "status": "interrupted"}})
	})

	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "start tool"}})
	h.waitEvent(func(m map[string]any) bool {
		b, _ := json.Marshal(m)
		return m["type"] == "assistant" && strings.Contains(string(b), `"id":"cmd-1"`)
	})

	// 1. 已接收但尚未消费的 steer + 正在途中的 steer + b.queue 中的 /compact
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-s1", "message": map[string]any{"content": "steer accepted"}})
	<-steer1Done
	<-steerAcked

	h.sendInbound(map[string]any{"type": "user", "uuid": "u-s2", "message": map[string]any{"content": "steer inflight"}})
	var inflightID json.RawMessage
	select {
	case inflightID = <-steer2IDCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for second turn/steer")
	}
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-cmp", "message": map[string]any{"content": "/compact"}})
	h.b.RunOnLoop(func() {})

	// 2. interrupt(cancel_queued=true) 应立即取消 u-s1, u-s2, u-cmp 并调用 turn/interrupt
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "int-cq",
		"request":    map[string]any{"subtype": "interrupt", "cancel_queued": true},
	})
	for _, uuid := range []string{"u-s1", "u-s2", "u-cmp"} {
		want := uuid
		h.waitEvent(func(m map[string]any) bool {
			return m["type"] == "command_lifecycle" && m["command_uuid"] == want && m["state"] == "cancelled"
		})
	}
	select {
	case intr := <-intrCh:
		if intr["turnId"] != "turn-1" {
			t.Fatalf("unexpected interrupt params: %v", intr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/interrupt")
	}

	// 释放迟到的在途 turn/steer 应答：既不得发 started，也不得放回 b.queue。
	h.srv.reply(inflightID, map[string]any{"turnId": "turn-1"})
	<-steerAcked

	h.waitControlResp("int-cq")
	res1 := h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" && m["stop_reason"] == "cancelled" })
	if res1 == nil {
		t.Fatal("missing cancelled result")
	}

	// 3. 下一轮消息正常启动，不受已取消插话污染
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-next", "message": map[string]any{"content": "fresh turn"}})
	select {
	case p := <-turn2Started:
		inp := p["input"].([]any)
		if len(inp) != 1 || inp[0].(map[string]any)["text"] != "fresh turn" {
			t.Fatalf("unexpected turn 2 input: %v", inp)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn 2")
	}
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-next" && m["state"] == "started"
	})
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" && m["stop_reason"] == "end_turn" })

	for _, m := range h.outBuf.Lines() {
		if m["type"] == "command_lifecycle" && m["state"] == "started" {
			if m["command_uuid"] == "u-s1" || m["command_uuid"] == "u-s2" || m["command_uuid"] == "u-cmp" {
				t.Fatalf("cancelled message must not emit started: %v", m)
			}
		}
	}
}

func TestSteerBeforeTurnIDWaitsForTurnStarted(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})

	turnStartIDCh := make(chan json.RawMessage, 1)
	steerCh := make(chan map[string]any, 1)
	steerAcked := make(chan struct{}, 1)
	h.b.onSteerReply = func() { steerAcked <- struct{}{} }

	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		turnStartIDCh <- id
	})
	h.srv.on("turn/steer", func(id, params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		steerCh <- m
		h.srv.reply(id, map[string]any{"turnId": "turn-early-1"})
	})

	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "initial"}})
	var startRPCID json.RawMessage
	select {
	case startRPCID = <-turnStartIDCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/start")
	}

	// turnID 尚未填入前发新消息，必须先挂在 pendingSteers，暂不发 turn/steer。
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-early", "message": map[string]any{"content": "early steer"}})
	h.b.RunOnLoop(func() {
		if h.b.activeTurn == nil || h.b.activeTurn.turnID != "" || len(h.b.activeTurn.pendingSteers) != 1 || h.b.activeTurn.pendingSteers[0].sent {
			t.Errorf("expected unsent pendingSteer waiting for turnID, activeTurn=%+v", h.b.activeTurn)
		}
	})
	select {
	case st := <-steerCh:
		t.Fatalf("turn/steer sent before turnID was ready: %v", st)
	default:
	}

	// turn/started 到达回填 turnID，立即触发 turn/steer。
	h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-early-1"}})
	h.srv.reply(startRPCID, map[string]any{"turn": map[string]any{"id": "turn-early-1", "status": "inProgress"}})

	select {
	case st := <-steerCh:
		if st["threadId"] != "thr-1" || st["expectedTurnId"] != "turn-early-1" {
			t.Fatalf("unexpected turn/steer params: %v", st)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/steer after turn/started")
	}
	<-steerAcked

	h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-early-1", "item": map[string]any{"id": "um-init", "type": "userMessage"}})
	h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-early-1", "item": map[string]any{"id": "um-early", "type": "userMessage"}})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-early" && m["state"] == "started"
	})
	h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-early-1", "status": "completed"}})
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" && m["stop_reason"] == "end_turn" })
}

func TestSteerRPCFailureFallsBackToQueueAndNextTurn(t *testing.T) {
	t.Run("rpc_error_preserves_fifo_order", func(t *testing.T) {
		h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})

		var (
			turnMu     sync.Mutex
			turnTexts  []string
			steerCalls int
		)
		steer1Hold := make(chan json.RawMessage, 1)
		steerAcked := make(chan struct{}, 2)
		h.b.onSteerReply = func() { steerAcked <- struct{}{} }

		h.srv.on("turn/start", func(id, params json.RawMessage) {
			var p struct {
				Input []struct {
					Text string `json:"text"`
				} `json:"input"`
			}
			_ = json.Unmarshal(params, &p)
			turnMu.Lock()
			turnTexts = append(turnTexts, p.Input[0].Text)
			n := len(turnTexts)
			turnMu.Unlock()
			tid := "turn-fb-" + string(rune('0'+n))
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": tid, "status": "inProgress"}})
			h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": tid}})
			h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": tid, "item": map[string]any{"id": "um-" + tid, "type": "userMessage"}})
			if n >= 2 {
				h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": tid, "status": "completed"}})
			}
		})
		h.srv.on("turn/steer", func(id, _ json.RawMessage) {
			turnMu.Lock()
			steerCalls++
			turnMu.Unlock()
			steer1Hold <- id
		})

		h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "turn1"}})
		h.waitEvent(func(m map[string]any) bool { return m["type"] == "system" && m["subtype"] == "init" })

		// 在第 1 条 steer RPC 阻塞期间再发第 2 条，然后让第 1 条返回错误，两者应按 FIFO 退回 b.queue。
		h.sendInbound(map[string]any{"type": "user", "uuid": "u-fb-1", "message": map[string]any{"content": "fallback-1"}})
		var steerID json.RawMessage
		select {
		case steerID = <-steer1Hold:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for turn/steer")
		}
		h.sendInbound(map[string]any{"type": "user", "uuid": "u-fb-2", "message": map[string]any{"content": "fallback-2"}})
		h.b.RunOnLoop(func() {})

		h.srv.send(map[string]any{"id": steerID, "error": map[string]any{"code": -32000, "message": "steer rejected"}})
		<-steerAcked

		h.b.RunOnLoop(func() {
			if h.b.queue.Len() != 2 {
				t.Errorf("expected 2 fallback items in b.queue, got %d", h.b.queue.Len())
			}
		})
		for _, m := range h.outBuf.Lines() {
			if m["type"] == "command_lifecycle" && (m["command_uuid"] == "u-fb-1" || m["command_uuid"] == "u-fb-2") {
				t.Fatalf("fallback steers must not emit command_lifecycle before next turn starts: %v", m)
			}
		}

		// 结束 turn 1，两条消息应按 fallback-1 -> fallback-2 依次作为新 turn 运行。
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-fb-1", "status": "completed"}})
		h.waitEvent(func(m map[string]any) bool {
			return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-fb-1" && m["state"] == "started"
		})
		h.waitEvent(func(m map[string]any) bool {
			return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-fb-2" && m["state"] == "started"
		})
		h.waitEvent(func(m map[string]any) bool {
			resCount := 0
			for _, line := range h.outBuf.Lines() {
				if line["type"] == "result" {
					resCount++
				}
			}
			return resCount == 3
		})

		turnMu.Lock()
		gotTexts := slices.Clone(turnTexts)
		gotSteerCalls := steerCalls
		turnMu.Unlock()
		if gotSteerCalls != 1 {
			t.Fatalf("expected only 1 turn/steer attempt before fallback, got %d", gotSteerCalls)
		}
		if !slices.Equal(gotTexts, []string{"turn1", "fallback-1", "fallback-2"}) {
			t.Fatalf("unexpected turn execution order: %v", gotTexts)
		}
	})

	t.Run("unconsumed_accepted_steer_runs_after_turn_completed", func(t *testing.T) {
		h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})

		var (
			turnMu    sync.Mutex
			turnTexts []string
		)
		steerAcked := make(chan struct{}, 1)
		h.b.onSteerReply = func() { steerAcked <- struct{}{} }

		h.srv.on("turn/start", func(id, params json.RawMessage) {
			var p struct {
				Input []struct {
					Text string `json:"text"`
				} `json:"input"`
			}
			_ = json.Unmarshal(params, &p)
			turnMu.Lock()
			turnTexts = append(turnTexts, p.Input[0].Text)
			n := len(turnTexts)
			turnMu.Unlock()
			tid := "turn-uc-" + string(rune('0'+n))
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": tid, "status": "inProgress"}})
			h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": tid}})
			h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": tid, "item": map[string]any{"id": "um-" + tid, "type": "userMessage"}})
			if n >= 2 {
				h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": tid, "status": "completed"}})
			}
		})
		h.srv.on("turn/steer", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"turnId": "turn-uc-1"})
		})

		h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "first"}})
		h.waitEvent(func(m map[string]any) bool { return m["type"] == "system" && m["subtype"] == "init" })

		h.sendInbound(map[string]any{"type": "user", "uuid": "u-uc", "message": map[string]any{"content": "unconsumed-steer"}})
		<-steerAcked

		// 不发 item/started(userMessage) 直接结束第 1 轮，未消费的 steer 必须兜底进入第 2 轮。
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-uc-1", "status": "completed"}})
		h.waitEvent(func(m map[string]any) bool {
			return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-uc" && m["state"] == "started"
		})
		h.waitEvent(func(m map[string]any) bool {
			resCount := 0
			for _, line := range h.outBuf.Lines() {
				if line["type"] == "result" {
					resCount++
				}
			}
			return resCount == 2
		})

		turnMu.Lock()
		gotTexts := slices.Clone(turnTexts)
		turnMu.Unlock()
		if !slices.Equal(gotTexts, []string{"first", "unconsumed-steer"}) {
			t.Fatalf("unexpected turn texts: %v", gotTexts)
		}
	})
}

func TestCodexUsageKeepsTurnModel(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Model: "gpt-5.4"}})
	notify := func(n int) {
		h.srv.notify("thread/tokenUsage/updated", map[string]any{"threadId": "thr-1", "turnId": "a", "tokenUsage": map[string]any{"total": map[string]any{"inputTokens": n}}})
	}
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "a", "status": "inProgress"}})
		notify(100)
	})
	h.sendInbound(map[string]any{"type": "user", "message": map[string]any{"content": "start"}})
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "stream_event" })
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "switch", "request": map[string]any{"subtype": "set_model", "model": "gpt-6.3-astra"}})
	h.waitControlResp("switch")
	notify(200)
	h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "a", "status": "completed"}})
	res := h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	models, _ := res["modelUsage"].(map[string]any)
	if models["gpt-5.4"] == nil {
		t.Fatalf("结算模型不对：%v", models)
	}
	meter := ctxusage.New()
	for _, frame := range h.outBuf.Lines() {
		line, _ := json.Marshal(frame)
		meter.Observe(line)
	}
	if got := meter.Snapshot(nil); got.Model != "gpt-5.4" || got.Total.Input != 200 {
		t.Fatalf("本轮模型不对：%+v", got)
	}
}

// Codex CLI 0.177.3 上 thread/resume 返回模式原值。只切模型、不发 effort 时，
// 即使目标模型不支持 Persistent，下一轮请求仍然携带该模式的指令。
func TestCodexModeModelSwitch(t *testing.T) {
	page := parseModelList(json.RawMessage(`{"data":[
 {"model":"astra","defaultReasoningEffort":"medium","supportedReasoningEfforts":[{"reasoningEffort":"medium"},{"reasoningEffort":"ultra"},{"reasoningEffort":"persistent"}]},
 {"model":"sol","defaultReasoningEffort":"low","supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"ultra"}]}]}`))
	for _, mode := range []string{"persistent", "ultra"} {
		b := &bridge{efforts: page.efforts, currentModel: "astra", currentEffort: mode, defaultEffort: mode, sentEffort: mode}
		b.speed.chosen = "priority"
		if b.effectiveEffort() != mode {
			t.Fatal(mode)
		}
		b.currentModel = "sol"
		p := b.turnChoicesLocked().params()
		if b.sentEffort != mode || b.turnChoicesLocked().params()["effort"] != p["effort"] {
			t.Fatal("尚未成功开轮，重试时丢失了思考强度")
		}
		if p["serviceTier"] != "priority" {
			t.Fatal(p)
		}
		if mode == "persistent" && p["effort"] != "low" {
			t.Fatal(p)
		}
		if mode == "ultra" && b.effectiveEffort() != mode {
			t.Fatal(p)
		}
	}
}

package codexbridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

func strPtr(s string) *string { return &s }
func boolPtr(v bool) *bool    { return &v }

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

type busEvent struct {
	Frame bridgeproto.Frame
	Body  bridgeproto.Body
	Raw   []byte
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

func (sb *syncBuffer) RawLines() [][]byte {
	sb.mu.Lock()
	raw := sb.buf.String()
	sb.mu.Unlock()
	var out [][]byte
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		out = append(out, []byte(trimmed))
	}
	return out
}

func (sb *syncBuffer) Events(t *testing.T) []busEvent {
	t.Helper()
	raws := sb.RawLines()
	out := make([]busEvent, 0, len(raws))
	for _, raw := range raws {
		f, body, err := bridgeproto.Decode(raw)
		if err != nil {
			t.Fatalf("invalid bridgeproto v2 frame: %v; line=%s", err, string(raw))
		}
		if f.BusProtocol != bridgeproto.ProtocolVersion || f.Harness != bridgeproto.HarnessCodex || f.Direction != bridgeproto.DirOut {
			t.Fatalf("unexpected frame header: %+v", f.Header)
		}
		out = append(out, busEvent{Frame: f, Body: body, Raw: raw})
	}
	return out
}

func newTestHarness(t *testing.T, opts RunOptions) *testHarness {
	t.Helper()
	return newConfiguredHarness(t, opts, map[string]any{})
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

var controlSeq atomic.Int64

func (h *testHarness) sendBus(body bridgeproto.Body) {
	h.t.Helper()
	raw, err := bridgeproto.EncodeFrame(bridgeproto.Header{
		Harness:   bridgeproto.HarnessCodex,
		Direction: bridgeproto.DirIn,
	}, body)
	if err != nil {
		h.t.Fatalf("encode inbound frame: %v", err)
	}
	h.b.PostToLoop(func() { h.b.handleInboundBusLine(raw) })
}

func (h *testHarness) sendUserText(uuid, text string) {
	h.t.Helper()
	h.sendBus(bridgeproto.UserPromptBody{
		CommandUUID: uuid,
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: text}},
	})
}

func (h *testHarness) sendControl(req bridgeproto.ControlRequestBody) {
	h.t.Helper()
	h.sendBus(req)
}

func (h *testHarness) sendPermissionResp(resp bridgeproto.PermissionResponseBody) {
	h.t.Helper()
	h.sendBus(resp)
}

func (h *testHarness) sendElicitationResp(resp bridgeproto.ElicitationResponseBody) {
	h.t.Helper()
	h.sendBus(resp)
}

func (h *testHarness) waitBus(pred func(busEvent) bool) busEvent {
	h.t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		for _, ev := range h.outBuf.Events(h.t) {
			if pred(ev) {
				return ev
			}
		}
		select {
		case <-h.outBuf.notify:
		case <-timer.C:
			var dump []string
			for _, raw := range h.outBuf.RawLines() {
				dump = append(dump, string(raw))
			}
			h.t.Fatalf("timeout waiting for bus event; got lines:\n%s", strings.Join(dump, "\n"))
			return busEvent{}
		}
	}
}

func (h *testHarness) waitControlResp(reqID string) bridgeproto.ControlResponseBody {
	h.t.Helper()
	ev := h.waitBus(func(ev busEvent) bool {
		resp, ok := ev.Body.(bridgeproto.ControlResponseBody)
		return ok && resp.RequestID == reqID
	})
	return ev.Body.(bridgeproto.ControlResponseBody)
}

func (h *testHarness) controlReq(req bridgeproto.ControlRequestBody) bridgeproto.ControlResponseBody {
	h.t.Helper()
	if req.RequestID == "" {
		req.RequestID = fmt.Sprintf("%s-%d", req.Action, controlSeq.Add(1))
	}
	h.sendControl(req)
	return h.waitControlResp(req.RequestID)
}

func (h *testHarness) decodeControlResult(resp bridgeproto.ControlResponseBody, dst any) {
	h.t.Helper()
	if !resp.OK {
		h.t.Fatalf("control response %s failed: %s", resp.RequestID, resp.Error)
	}
	if err := bridgeproto.DecodeControlResult(resp, dst); err != nil {
		h.t.Fatalf("decode control result %s: %v (raw=%s)", resp.RequestID, err, string(resp.Result))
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

	initResp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "init-1",
		Action:    bridgeproto.ControlInitialize,
	})
	var initRes bridgeproto.InitializeResult
	h.decodeControlResult(initResp, &initRes)
	if !slices.Contains(initRes.Capabilities, "step_inject_non_cancellable_v1") {
		t.Fatalf("unexpected capabilities in initialize response: %v", initRes.Capabilities)
	}
	if len(initRes.Models) != 1 || initRes.Models[0].Value != "gpt-5.4" {
		t.Fatalf("unexpected models in initialize response: %+v", initRes.Models)
	}

	h.srv.on("turn/start", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-1", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1"}})
		h.srv.notify("item/reasoning/summaryTextDelta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "r-1", "summaryIndex": 0, "delta": "thinking..."})
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "r-1", "type": "reasoning", "summary": []string{"thinking..."}}})
		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "cmd-1", "type": "commandExecution", "command": "go test ./...", "cwd": "/repo"}})
		h.srv.notify("item/commandExecution/outputDelta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "cmd-1", "delta": "PASS\n"})
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "cmd-1", "type": "commandExecution", "command": "go test ./...", "status": "completed", "exitCode": 0, "aggregatedOutput": "PASS\n"}})
		for _, chunk := range []string{"[源码](/repo/main.go:", "42:3) [包](out/", "app.zip)"} {
			h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "m-1", "delta": chunk})
		}
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "m-1", "type": "agentMessage", "text": "[源码](/repo/main.go:42:3) [包](out/app.zip)"}})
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

	h.sendUserText("u-1", "run tests")

	resEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	res := resEv.Body.(bridgeproto.TurnResultBody)
	if res.Outcome != bridgeproto.OutcomeCompleted || res.IsError {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Usage == nil || res.Usage.InputTokens != 800 || res.Usage.OutputTokens != 300 || res.Usage.CacheReadTokens != 400 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
	mu, ok := res.ModelUsage["gpt-5.4"]
	if !ok || mu.InputTokens != 1300 || mu.OutputTokens != 350 || mu.CacheReadTokens != 400 {
		t.Fatalf("unexpected modelUsage: %+v", res.ModelUsage)
	}

	events := h.outBuf.Events(t)
	assertStreamedTurnBlocks(t, events)
	tracker := ctxusage.New()
	for _, ev := range events {
		if _, isRes := ev.Body.(bridgeproto.TurnResultBody); isRes {
			checkLiveUsage(t, tracker.Snapshot(nil))
		}
		tracker.Observe(ev.Raw)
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

func assertStreamedTurnBlocks(t *testing.T, events []busEvent) {
	t.Helper()
	var sawThinking, sawToolUse, sawToolResult, sawText bool
	for _, ev := range events {
		switch b := ev.Body.(type) {
		case bridgeproto.ContentBlockStopBody:
			if b.BlockKind == "thinking" && b.Text == "thinking..." {
				sawThinking = true
			}
			if b.BlockKind == "text" && b.Text == "[源码](/repo/main.go:42:3) [包](out/app.zip)" {
				sawText = true
			}
		case bridgeproto.ToolCallBody:
			if b.Name == "exec_command" && b.ToolCallID == "cmd-1" {
				sawToolUse = true
			}
		case bridgeproto.ToolResultBody:
			if b.ToolCallID == "cmd-1" && b.Text == "PASS\n" {
				sawToolResult = true
			}
		}
	}
	if !sawThinking || !sawToolUse || !sawToolResult || !sawText {
		t.Fatalf("missing expected blocks: thinking=%v toolUse=%v toolResult=%v text=%v", sawThinking, sawToolUse, sawToolResult, sawText)
	}
}

func TestApprovalsAndUserInput(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})

	doneFC := make(chan bridgekit.RPCMessage, 1)
	go func() {
		doneFC <- h.srv.request("fc-1", "item/fileChange/requestApproval", map[string]any{
			"threadId": "thr-1", "turnId": "t-1", "itemId": "item-fc-1", "grantRoot": "/repo",
		})
	}()
	fcEv := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok && req.ToolName == "file_change"
	})
	fcReq := fcEv.Body.(bridgeproto.PermissionRequestBody)
	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID: fcReq.RequestID,
		Outcome:   "selected",
		Behavior:  "allow",
	})
	fcReply := <-doneFC
	var fcDec struct {
		Decision string `json:"decision"`
	}
	if json.Unmarshal(fcReply.Result, &fcDec) != nil || fcDec.Decision != "accept" {
		t.Fatalf("expected interactive accept for fileChange, got %s", string(fcReply.Result))
	}

	doneCmd := make(chan bridgekit.RPCMessage, 1)
	go func() {
		doneCmd <- h.srv.request("cmd-req-1", "item/commandExecution/requestApproval", map[string]any{
			"threadId": "thr-1", "turnId": "t-1", "itemId": "item-cmd-1", "command": "rm -rf /tmp/x", "cwd": "/repo",
		})
	}()
	cmdEv := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok && req.ToolName == "exec_command"
	})
	cmdReq := cmdEv.Body.(bridgeproto.PermissionRequestBody)
	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID: cmdReq.RequestID,
		Outcome:   "selected",
		OptionID:  "acceptForSession",
		Behavior:  "allow",
		Scope:     "session",
	})
	cmdReply := <-doneCmd
	var cmdDec struct {
		Decision string `json:"decision"`
	}
	if json.Unmarshal(cmdReply.Result, &cmdDec) != nil || cmdDec.Decision != "acceptForSession" {
		t.Fatalf("expected acceptForSession, got %s", string(cmdReply.Result))
	}

	doneAsk := make(chan bridgekit.RPCMessage, 1)
	go func() {
		doneAsk <- h.srv.request("ask-req-1", "item/tool/requestUserInput", map[string]any{
			"threadId": "thr-1", "turnId": "t-1", "itemId": "item-ask-1", "isBlocking": true,
			"questions": []any{
				map[string]any{"id": "q1", "header": "Choice", "question": "Pick one?"},
			},
		})
	}()
	askEv := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok && req.ToolName == "AskUserQuestion"
	})
	askReq := askEv.Body.(bridgeproto.PermissionRequestBody)
	ansRaw, _ := json.Marshal(map[string]any{"answers": map[string]string{"Pick one?": "Option A"}})
	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID:    askReq.RequestID,
		Outcome:      "selected",
		Behavior:     "allow",
		UpdatedInput: ansRaw,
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
	origImgPath := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(origImgPath, imgBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	heicImgPath := filepath.Join(t.TempDir(), "photo.heic")
	if err := os.WriteFile(heicImgPath, []byte("heic-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.sendBus(bridgeproto.UserPromptBody{
		CommandUUID: "u-img",
		Blocks: []bridgeproto.ContentBlock{
			{Type: "text", Text: "describe image"},
			{Type: "image", Ref: origImgPath},
			{Type: "image", Ref: heicImgPath},
		},
	})
	<-turnStarted

	initEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.SessionInitBody)
		return ok
	})
	initBody := initEv.Body.(bridgeproto.SessionInitBody)
	if len(initBody.Capabilities) == 0 || initBody.Capabilities[0] != "step_inject_non_cancellable_v1" {
		t.Fatalf("expected session_init capabilities to include step_inject_non_cancellable_v1, got %v", initBody.Capabilities)
	}

	inputs := gotTurnParams["input"].([]any)
	if len(inputs) != 2 || inputs[1].(map[string]any)["type"] != "localImage" {
		t.Fatalf("expected text + localImage inputs (skipping .heic), got %v", inputs)
	}
	imgPath := inputs[1].(map[string]any)["path"].(string)
	if imgPath != origImgPath {
		t.Fatalf("expected localImage to point directly to original path %q without /tmp copy, got %q", origImgPath, imgPath)
	}

	h.sendUserText("u-steer", "also check edge cases")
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
	for _, ev := range h.outBuf.Events(t) {
		if lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody); ok && lc.CommandUUID == "u-steer" {
			t.Fatalf("u-steer should not emit command_lifecycle before item/started(userMessage), got %+v", lc)
		}
	}

	h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-plan-1", "item": map[string]any{"id": "um-steer", "type": "userMessage"}})
	h.waitBus(func(ev busEvent) bool {
		lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
		return ok && lc.CommandUUID == "u-steer" && lc.State == bridgeproto.LifecycleStarted
	})

	h.sendControl(bridgeproto.ControlRequestBody{
		RequestID:    "int-1",
		Action:       bridgeproto.ControlInterrupt,
		CancelQueued: true,
	})
	select {
	case intr := <-interruptedCh:
		if intr["turnId"] != "turn-plan-1" {
			t.Fatalf("unexpected interrupt params: %v", intr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/interrupt")
	}
	resEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	res := resEv.Body.(bridgeproto.TurnResultBody)
	if res.StopReason != bridgeproto.StopReasonCancelled || res.Outcome != bridgeproto.OutcomeCancelled {
		t.Fatalf("expected cancelled stop_reason, got %+v", res)
	}
}

func TestLiveCodexAppServerHandshake(t *testing.T) {
	codexBin := harness.RequireLiveCLI(t, "codex", "ZETA_CODEX_VERSION")
	t.Setenv("OPENAI_BASE_URL", "")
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
	var initRes struct {
		UserAgent string `json:"userAgent"`
	}
	if json.Unmarshal(initRaw, &initRes) != nil || initRes.UserAgent == "" {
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

	// 验证 Codex 0.180.0 config/read 支持 excludeOrigins=true 并返回空 origins。
	cfgRaw, err := client.Call("config/read", map[string]any{"cwd": tmpHome, "excludeOrigins": true})
	if err != nil {
		t.Fatalf("live codex config/read failed: %v", err)
	}
	var cfgRes struct {
		Config  map[string]any `json:"config"`
		Origins map[string]any `json:"origins"`
	}
	if err := json.Unmarshal(cfgRaw, &cfgRes); err != nil || cfgRes.Config == nil {
		t.Fatalf("unexpected config/read response: %s", string(cfgRaw))
	}
	if len(cfgRes.Origins) != 0 {
		t.Fatalf("expected empty origins with excludeOrigins=true, got %d entries", len(cfgRes.Origins))
	}

	// 验证标题生成临时线程配置在真实 Codex 上零报错可启动与退订。
	titleStartRaw, err := client.Call("thread/start", map[string]any{
		"cwd":                   tmpHome,
		"approvalPolicy":        "never",
		"sandbox":               "read-only",
		"ephemeral":             true,
		"threadSource":          "thread_title",
		"developerInstructions": "",
		"config":                titleThreadConfig(nil),
	})
	if err != nil {
		t.Fatalf("live codex title thread/start failed: %v", err)
	}
	var titleStart struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(titleStartRaw, &titleStart) != nil || titleStart.Thread.ID == "" {
		t.Fatalf("unexpected title thread/start response: %s", string(titleStartRaw))
	}
	if _, err := client.Call("thread/unsubscribe", map[string]any{"threadId": titleStart.Thread.ID}); err != nil {
		t.Fatalf("live codex title thread/unsubscribe failed: %v", err)
	}

	// 验证 Codex 0.180.0 合规 workspace-write 未显式指定 approvalsReviewer 时默认 auto_review，显式传 user 时尊重 user。
	autoStartRaw, err := client.Call("thread/start", map[string]any{
		"cwd":            tmpHome,
		"approvalPolicy": "on-request",
		"sandbox":        "workspace-write",
		"ephemeral":      true,
	})
	if err != nil {
		t.Fatalf("live codex workspace-write thread/start failed: %v", err)
	}
	var autoStart struct {
		ApprovalsReviewer string `json:"approvalsReviewer"`
		Thread            struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(autoStartRaw, &autoStart) != nil || autoStart.Thread.ID == "" {
		t.Fatalf("unexpected workspace-write thread/start response: %s", string(autoStartRaw))
	}
	_, _ = client.Call("thread/unsubscribe", map[string]any{"threadId": autoStart.Thread.ID})
	if autoStart.ApprovalsReviewer != "auto_review" {
		t.Fatalf("expected Codex 0.180.0 default approvalsReviewer=auto_review for eligible workspace-write, got %q (ua=%q)", autoStart.ApprovalsReviewer, initRes.UserAgent)
	}

	explicitStartRaw, err := client.Call("thread/start", map[string]any{
		"cwd":               tmpHome,
		"approvalPolicy":    "on-request",
		"approvalsReviewer": "user",
		"sandbox":           "workspace-write",
		"ephemeral":         true,
	})
	if err != nil {
		t.Fatalf("live codex explicit user thread/start failed: %v", err)
	}
	var explicitStart struct {
		ApprovalsReviewer string `json:"approvalsReviewer"`
		Thread            struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(explicitStartRaw, &explicitStart) != nil || explicitStart.Thread.ID == "" {
		t.Fatalf("unexpected explicit user thread/start response: %s", string(explicitStartRaw))
	}
	_, _ = client.Call("thread/unsubscribe", map[string]any{"threadId": explicitStart.Thread.ID})
	if explicitStart.ApprovalsReviewer != "user" {
		t.Fatalf("expected explicit approvalsReviewer=user to be preserved, got %q", explicitStart.ApprovalsReviewer)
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
				UsageQuery: func(_ context.Context, home string) (accounts.Snapshot, error) {
					return accounts.Snapshot{Subscription: "codex", Plan: home, Windows: []accounts.Window{}}, nil
				},
			},
			CodexBin: fakeBin,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	writeIn := func(body bridgeproto.Body) {
		raw, err := bridgeproto.EncodeFrame(bridgeproto.Header{
			Harness:   bridgeproto.HarnessCodex,
			Direction: bridgeproto.DirIn,
		}, body)
		if err != nil {
			t.Fatalf("encode frame: %v", err)
		}
		_, _ = inW.Write(append(raw, '\n'))
	}
	writeIn(bridgeproto.ControlRequestBody{RequestID: "i1", Action: bridgeproto.ControlInitialize})
	writeIn(bridgeproto.ControlRequestBody{RequestID: "u1", Action: bridgeproto.ControlGetUsage})

	sc := bufio.NewScanner(outR)
	gotInit, gotUsage := false, false
	for !(gotInit && gotUsage) && sc.Scan() {
		f, body, err := bridgeproto.Decode(sc.Bytes())
		if err != nil {
			t.Fatalf("invalid output bus frame: %v (%s)", err, sc.Text())
		}
		if f.Harness != bridgeproto.HarnessCodex || f.BusProtocol != bridgeproto.ProtocolVersion {
			t.Fatalf("unexpected header: %+v", f.Header)
		}
		resp, ok := body.(bridgeproto.ControlResponseBody)
		if !ok {
			continue
		}
		if resp.RequestID == "i1" && resp.OK {
			gotInit = true
		}
		if resp.RequestID == "u1" && resp.OK && strings.Contains(string(resp.Result), tmp) {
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

	h.sendBus(bridgeproto.BashCommandBody{CommandUUID: "sh-1", Command: "echo hi-codex"})
	h.waitBus(func(ev busEvent) bool {
		lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
		return ok && lc.CommandUUID == "sh-1" && lc.State == bridgeproto.LifecycleCompleted
	})

	// 模拟 conv.shellIntoContext：命令作 shouldQuery=false 旁注，输出作普通用户消息触发模型回复
	h.sendBus(bridgeproto.UserPromptBody{
		CommandUUID: "note-1",
		ShouldQuery: boolPtr(false),
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "<bash-input>echo hi-codex</bash-input>"}},
	})
	h.sendUserText("ask-1", "<bash-stdout>hi-codex\n</bash-stdout><bash-stderr></bash-stderr>")

	h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && !res.ContextNote && res.StopReason == bridgeproto.StopReasonEndTurn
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

	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "init-1", Action: bridgeproto.ControlInitialize})
	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "cu-1", Action: bridgeproto.ControlGetContextUsage})
	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "gs-1", Action: bridgeproto.ControlGetSettings})

	var initRes bridgeproto.InitializeResult
	h.decodeControlResult(h.waitControlResp("init-1"), &initRes)
	if initRes.CurrentModel != "gpt-5.4" {
		t.Fatalf("initialize current_model = %q, want gpt-5.4", initRes.CurrentModel)
	}
	var cuRes bridgeproto.ContextUsageResult
	h.decodeControlResult(h.waitControlResp("cu-1"), &cuRes)
	if cuRes.Model != "gpt-5.4" {
		t.Fatalf("get_context_usage model = %q, want gpt-5.4", cuRes.Model)
	}
	var gs1 bridgeproto.SettingsResult
	h.decodeControlResult(h.waitControlResp("gs-1"), &gs1)
	if gs1.Effort != "medium" {
		t.Fatalf("initial get_settings effort = %q, want medium", gs1.Effort)
	}

	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "af-high", Action: bridgeproto.ControlApplyFlagSettings, EffortLevel: strPtr("high")})
	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "gs-2", Action: bridgeproto.ControlGetSettings})
	if r := h.waitControlResp("af-high"); !r.OK {
		t.Fatalf("af-high failed: %+v", r)
	}
	var gs2 bridgeproto.SettingsResult
	h.decodeControlResult(h.waitControlResp("gs-2"), &gs2)
	if gs2.Effort != "high" {
		t.Fatalf("overridden get_settings effort = %q, want high", gs2.Effort)
	}
	h.sendUserText("u-1", "turn 1")
	h.waitBus(func(ev busEvent) bool {
		if _, ok := ev.Body.(bridgeproto.TurnResultBody); !ok {
			return false
		}
		turnMu.Lock()
		defer turnMu.Unlock()
		return len(turnParams) == 1
	})

	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "af-null", Action: bridgeproto.ControlApplyFlagSettings, EffortLevel: strPtr("")})
	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "gs-3", Action: bridgeproto.ControlGetSettings})
	if r := h.waitControlResp("af-null"); !r.OK {
		t.Fatalf("af-null failed: %+v", r)
	}
	var gs3 bridgeproto.SettingsResult
	h.decodeControlResult(h.waitControlResp("gs-3"), &gs3)
	if gs3.Effort != "medium" {
		t.Fatalf("reset get_settings effort = %q, want medium", gs3.Effort)
	}
	h.sendUserText("u-2", "turn 2")
	h.waitBus(func(ev busEvent) bool {
		if _, ok := ev.Body.(bridgeproto.TurnResultBody); !ok {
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

	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "init-fail", Action: bridgeproto.ControlInitialize})
	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "gs-after-fail", Action: bridgeproto.ControlGetSettings})

	initResp := h.waitControlResp("init-fail")
	if initResp.OK {
		t.Fatalf("initialize should fail, got %+v", initResp)
	}
	h.waitControlResp("gs-after-fail")

	mu.Lock()
	gotCalls := startCalls
	mu.Unlock()
	if gotCalls != 1 {
		t.Fatalf("thread/start calls = %d, want 1 (get_settings must not retry ensureThread)", gotCalls)
	}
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

	h.sendUserText("u-cmp-1", "/compact 保留关键结论")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.CompactBoundaryBody)
		return ok && ev.Frame.SessionID == "thr-1"
	})
	resOKEv := h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && res.Outcome == bridgeproto.OutcomeCompleted && ev.Frame.SessionID == "thr-1"
	})
	resOK := resOKEv.Body.(bridgeproto.TurnResultBody)
	if resOK.IsError || resOK.DurationMs != 42 {
		t.Fatalf("compact success result should not be error: %+v", resOK)
	}
	meter := ctxusage.New()
	for _, ev := range h.outBuf.Events(t) {
		meter.Observe(ev.Raw)
	}
	if got := meter.Snapshot(nil); got.Compactions != 1 || len(got.Turns) != 1 || got.Total.Input != 200 {
		t.Fatalf("压缩用量 = %+v", got)
	}

	h.sendUserText("u-cmp-2", "/compact")
	resErrEv := h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && res.Outcome == bridgeproto.OutcomeFailed
	})
	resErr := resErrEv.Body.(bridgeproto.TurnResultBody)
	if !resErr.IsError || !strings.Contains(resErr.ErrorMessage, "compact failed") {
		t.Fatalf("unexpected compact error result: %+v", resErr)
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

	h.sendUserText("u-1", "first")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.UsageUpdateBody)
		return ok
	})

	permCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		permCh <- h.srv.request("clr-perm", "item/commandExecution/requestApproval", map[string]any{
			"threadId": "thr-1", "turnId": "turn-thr-1", "itemId": "item-clr-1", "command": "ls",
		})
	}()
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok
	})

	h.sendBus(bridgeproto.UserPromptBody{
		CommandUUID: "u-note",
		ShouldQuery: boolPtr(false),
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "stale note"}},
	})
	h.sendUserText("u-queued", "queued")
	h.sendUserText("u-clear", "/clear")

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

	h.waitBus(func(ev busEvent) bool {
		lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
		return ok && lc.CommandUUID == "u-queued" && lc.State == bridgeproto.LifecycleCancelled
	})
	h.waitBus(func(ev busEvent) bool {
		rst, ok := ev.Body.(bridgeproto.ConversationResetBody)
		return ok && rst.NewSessionID == "thr-2"
	})
	h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && res.Outcome == bridgeproto.OutcomeCompleted && ev.Frame.SessionID == "thr-2"
	})

	var cuRes bridgeproto.ContextUsageResult
	h.decodeControlResult(h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "cu-after",
		Action:    bridgeproto.ControlGetContextUsage,
	}), &cuRes)
	if cuRes.TotalTokens != 0 {
		t.Fatalf("totalTokens after /clear = %d, want 0", cuRes.TotalTokens)
	}

	h.sendUserText("u-2", "after clear")
	h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && ev.Frame.SessionID == "thr-2" && res.StopReason == bridgeproto.StopReasonEndTurn
	})

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(turnTIDs, []string{"thr-1", "thr-2"}) {
		t.Fatalf("turn/start threadIds = %v, want [thr-1 thr-2]", turnTIDs)
	}
}

func (h *testHarness) waitOutTitle(want string) {
	h.t.Helper()
	h.waitBus(func(ev busEvent) bool {
		tc, ok := ev.Body.(bridgeproto.SessionTitleChangedBody)
		return ok && tc.Title == want
	})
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

		resp := h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init-res", Action: bridgeproto.ControlInitialize})
		if !resp.OK || h.b.SessionID() != "thr-old" {
			t.Fatalf("resume failed: resp=%+v sid=%q", resp, h.b.SessionID())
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
		h.sendControl(bridgeproto.ControlRequestBody{RequestID: "init-native", Action: bridgeproto.ControlInitialize})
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

		resp := h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init-fork", Action: bridgeproto.ControlInitialize})
		if !resp.OK || h.b.SessionID() != "thr-forked" {
			t.Fatalf("fork failed: resp=%+v sid=%q", resp, h.b.SessionID())
		}
		if forkParams["threadId"] != "thr-src" || forkParams["approvalPolicy"] != "never" {
			t.Fatalf("unexpected thread/fork params: %v", forkParams)
		}

		h.sendUserText("u-clr", "/clear")
		h.waitBus(func(ev busEvent) bool {
			rst, ok := ev.Body.(bridgeproto.ConversationResetBody)
			return ok && rst.NewSessionID == "thr-new"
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
	resp      bridgeproto.PermissionResponseBody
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
	ev := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok && req.ToolCallID == tc.itemID
	})
	reqBody := ev.Body.(bridgeproto.PermissionRequestBody)
	if reqBody.ToolName != "exec_command" || reqBody.DecisionReason != "need write" || len(reqBody.Options) != 0 {
		t.Fatalf("unexpected permissions request: %+v", reqBody)
	}
	resp := tc.resp
	resp.RequestID = reqBody.RequestID
	h.sendPermissionResp(resp)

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
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	permCases := []permApprovalCase{
		{
			name:      "allow_turn",
			itemID:    "p-1",
			perms:     map[string]any{"fileSystem": map[string]any{"write": []string{"/tmp"}}},
			resp:      bridgeproto.PermissionResponseBody{Outcome: "selected", Behavior: "allow"},
			wantScope: "turn",
		},
		{
			name:      "allow_session",
			itemID:    "p-2",
			perms:     map[string]any{"network": true},
			resp:      bridgeproto.PermissionResponseBody{Outcome: "selected", Behavior: "allow", Scope: "session"},
			wantScope: "session",
		},
		{
			name:      "allow_empty_permissions",
			itemID:    "p-3",
			perms:     nil,
			resp:      bridgeproto.PermissionResponseBody{Outcome: "selected", Behavior: "allow"},
			wantScope: "turn",
			emptyPerm: true,
		},
		{
			name:      "deny",
			itemID:    "p-4",
			perms:     map[string]any{"network": true},
			resp:      bridgeproto.PermissionResponseBody{Outcome: "selected", Behavior: "deny"},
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
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})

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
	elEv1 := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.ElicitationRequestBody)
		return ok
	})
	body1 := elEv1.Body.(bridgeproto.ElicitationRequestBody)
	if body1.ServerName != "github" || body1.Message != "请输入凭据" || len(body1.RequestedSchema) == 0 {
		t.Fatalf("unexpected elicitation request: %+v", body1)
	}
	h.sendElicitationResp(bridgeproto.ElicitationResponseBody{
		RequestID: body1.RequestID,
		Action:    "accept",
		Content:   json.RawMessage(`{"token":"sec"}`),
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
	elEv2 := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.ElicitationRequestBody)
		return ok && req.RequestID != body1.RequestID
	})
	body2 := elEv2.Body.(bridgeproto.ElicitationRequestBody)
	if body2.ServerName != "Codex" {
		t.Fatalf("empty serverName should fallback to Codex, got %+v", body2)
	}
	h.sendElicitationResp(bridgeproto.ElicitationResponseBody{RequestID: body2.RequestID})
	var r2 struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal((<-elReply2).Result, &r2); err != nil || r2.Action != "cancel" {
		t.Fatalf("empty elicitation response should default to cancel, got %+v (%v)", r2, err)
	}
}

func TestDeniedToolsRulesAndAutoDecline(t *testing.T) {
	denied := bridgekit.ParsePermRules([]string{"exec_command(rm *)", "file_change"})
	if bridgekit.MatchToolRule("exec_command", nil, denied) {
		t.Fatal("带参数规则 exec_command(rm *) 不应误匹配无参数的 exec_command")
	}
	if !bridgekit.MatchToolRule("exec_command", map[string]any{"command": "rm -rf /tmp/x"}, denied) {
		t.Fatal("exec_command(rm *) 应命中 rm 命令")
	}
	if !bridgekit.MatchToolRule("file_change", nil, denied) {
		t.Fatal("file_change 应精确命中")
	}
	if bridgekit.MatchToolRule("exec_command_extra", nil, denied) || bridgekit.MatchToolRule("web_search", nil, denied) {
		t.Fatal("MatchToolRule matched unrelated tool")
	}

	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "deny-set",
		Action:    bridgeproto.ControlApplyFlagSettings,
		DenyRules: []string{" exec_command(rm *) ", "file_change"},
	})

	cmdReply := h.srv.request("deny-cmd", "item/commandExecution/requestApproval", map[string]any{
		"threadId": "thr-1", "turnId": "t-1", "itemId": "i-cmd", "command": "rm -rf /tmp/x",
	})
	fcReply := h.srv.request("deny-fc", "item/fileChange/requestApproval", map[string]any{
		"threadId": "thr-1", "turnId": "t-1", "itemId": "i-fc", "grantRoot": "/repo",
	})
	if !strings.Contains(string(cmdReply.Result), `"decline"`) || !strings.Contains(string(fcReply.Result), `"decline"`) {
		t.Fatalf("denied tools should auto-decline: cmd=%s fc=%s", string(cmdReply.Result), string(fcReply.Result))
	}
	for _, ev := range h.outBuf.Events(t) {
		if _, ok := ev.Body.(bridgeproto.PermissionRequestBody); ok {
			t.Fatalf("denied tools must not emit permission_request: %+v", ev.Body)
		}
	}

	h.controlReq(bridgeproto.ControlRequestBody{
		RequestID:   "deny-clear",
		Action:      bridgeproto.ControlApplyFlagSettings,
		RawSettings: json.RawMessage(`{"permissions":{"deny":[]}}`),
	})

	allowCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		allowCh <- h.srv.request("allow-cmd", "item/commandExecution/requestApproval", map[string]any{
			"threadId": "thr-1", "turnId": "t-1", "itemId": "i-cmd-2", "command": "ls",
		})
	}()
	permEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok
	})
	permReq := permEv.Body.(bridgeproto.PermissionRequestBody)
	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID: permReq.RequestID,
		Outcome:   "selected",
		Behavior:  "allow",
	})
	if reply := <-allowCh; !strings.Contains(string(reply.Result), `"accept"`) {
		t.Fatalf("cleared deny list should prompt and accept, got %s", string(reply.Result))
	}
}

func TestControlEndSessionCancelsPromptsAndInterruptsTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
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

	h.sendUserText("u-end", "working")
	<-turnReady
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.SessionInitBody)
		return ok
	})

	elReplyCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		elReplyCh <- h.srv.request("el-end", "mcpServer/elicitation/request", map[string]any{"serverName": "s", "message": "wait"})
	}()
	elEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.ElicitationRequestBody)
		return ok
	})
	elReq := elEv.Body.(bridgeproto.ElicitationRequestBody)

	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "end-1", Action: bridgeproto.ControlEndSession})

	h.waitBus(func(ev busEvent) bool {
		c, ok := ev.Body.(bridgeproto.PromptCancelBody)
		return ok && c.RequestID == elReq.RequestID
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
	if !endResp.OK || !h.b.Closing.Load() {
		t.Fatalf("end_session response=%+v closing=%v", endResp, h.b.Closing.Load())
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
		if slices.Contains(m.SupportedEffortLevels, "none") {
			t.Errorf("%v 的档位不该含 none：%v", m.Value, m.SupportedEffortLevels)
		}
		if slices.Equal(m.SupportedEffortLevels, sessionproto.FallbackEffortLevels) {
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
			h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "m-pre", "delta": "running..."})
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

		h.sendUserText("u-1", "run tool")
		part1Ev := h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.MessageStartBody)
			return ok
		})
		part1MsgID := part1Ev.Body.(bridgeproto.MessageStartBody).MessageID
		h.waitBus(func(ev busEvent) bool {
			tc, ok := ev.Body.(bridgeproto.ToolCallBody)
			return ok && tc.ToolCallID == "cmd-1"
		})

		h.sendBus(bridgeproto.UserPromptBody{
			CommandUUID: "u-note",
			ShouldQuery: boolPtr(false),
			Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "note context"}},
		})
		h.sendUserText("u-steer", "check edge")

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
		for _, ev := range h.outBuf.Events(t) {
			if lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody); ok && lc.CommandUUID == "u-steer" {
				t.Fatalf("turn/steer 应答后尚未收到 item/started(userMessage)，不应提前发出 started：%v", lc)
			}
		}

		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "turn-1",
			"item": map[string]any{"id": "cmd-1", "type": "commandExecution", "command": "sleep 1", "status": "completed", "exitCode": 0, "aggregatedOutput": "ok"},
		})
		h.waitBus(func(ev busEvent) bool {
			tr, ok := ev.Body.(bridgeproto.ToolResultBody)
			return ok && tr.ToolCallID == "cmd-1"
		})
		h.b.RunOnLoop(func() {})
		for _, ev := range h.outBuf.Events(t) {
			if lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody); ok && lc.CommandUUID == "u-steer" {
				t.Fatalf("tool 刚完成、item/started(userMessage) 未到前不应发出 started：%v", lc)
			}
		}

		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "um-steer", "type": "userMessage"}})
		h.waitBus(func(ev busEvent) bool {
			lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
			return ok && lc.CommandUUID == "u-steer" && lc.State == bridgeproto.LifecycleStarted
		})

		h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "itemId": "m-after", "delta": "got steer"})
		h.srv.notify("item/completed", map[string]any{"threadId": "thr-1", "turnId": "turn-1", "item": map[string]any{"id": "m-after", "type": "agentMessage", "text": "got steer"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1", "status": "completed", "durationMs": 20}})
		h.waitBus(func(ev busEvent) bool {
			res, ok := ev.Body.(bridgeproto.TurnResultBody)
			return ok && !res.ContextNote
		})

		events := h.outBuf.Events(t)
		idxToolResult, idxSteerStarted, idxSecondMsgStart := -1, -1, -1
		var part2MsgID string
		for i, ev := range events {
			switch b := ev.Body.(type) {
			case bridgeproto.ToolResultBody:
				if b.ToolCallID == "cmd-1" {
					idxToolResult = i
				}
			case bridgeproto.CommandLifecycleBody:
				if b.CommandUUID == "u-steer" && b.State == bridgeproto.LifecycleStarted {
					idxSteerStarted = i
				}
			case bridgeproto.MessageStartBody:
				if idxSteerStarted >= 0 && i > idxSteerStarted && idxSecondMsgStart < 0 {
					idxSecondMsgStart = i
					part2MsgID = b.MessageID
				}
			}
		}
		if idxToolResult < 0 || idxSteerStarted <= idxToolResult || idxSecondMsgStart <= idxSteerStarted {
			t.Fatalf("事件顺序不对：toolResult=%d steerStarted=%d secondMsgStart=%d", idxToolResult, idxSteerStarted, idxSecondMsgStart)
		}
		if part1MsgID == "" || part2MsgID == "" || part1MsgID == part2MsgID || !strings.HasSuffix(part1MsgID, "-0") || !strings.HasSuffix(part2MsgID, "-1") {
			t.Fatalf("msgPart 未按预期从 -0 推进到 -1：part1=%q part2=%q", part1MsgID, part2MsgID)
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

		h.sendUserText("u-0", "start")
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.ContentDeltaBody)
			return ok
		})

		h.sendUserText("u-s1", "steer-one")
		var id1 json.RawMessage
		select {
		case id1 = <-steer1Called:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for first turn/steer")
		}
		h.sendUserText("u-s2", "steer-two")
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

		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "item": map[string]any{"id": "um-1", "type": "userMessage"}})
		h.waitBus(func(ev busEvent) bool {
			lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
			return ok && lc.CommandUUID == "u-s1" && lc.State == bridgeproto.LifecycleStarted
		})
		h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "itemId": "m-2", "delta": "part2"})
		h.srv.notify("item/started", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "item": map[string]any{"id": "um-2", "type": "userMessage"}})
		h.waitBus(func(ev busEvent) bool {
			lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
			return ok && lc.CommandUUID == "u-s2" && lc.State == bridgeproto.LifecycleStarted
		})
		h.srv.notify("item/agentMessage/delta", map[string]any{"threadId": "thr-1", "turnId": "turn-seq", "itemId": "m-3", "delta": "part3"})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-seq", "status": "completed"}})
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.TurnResultBody)
			return ok
		})

		var msgIDs []string
		for _, ev := range h.outBuf.Events(t) {
			if ms, ok := ev.Body.(bridgeproto.MessageStartBody); ok && ms.MessageID != "" {
				msgIDs = append(msgIDs, ms.MessageID)
			}
		}
		if len(msgIDs) != 3 || !strings.HasSuffix(msgIDs[0], "-0") || !strings.HasSuffix(msgIDs[1], "-1") || !strings.HasSuffix(msgIDs[2], "-2") {
			t.Fatalf("expected 3 assistant parts (-0, -1, -2), got %v", msgIDs)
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
		steer2IDCh <- id
	})
	h.srv.on("turn/interrupt", func(id, params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		intrCh <- m
		h.srv.reply(id, map[string]any{})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1", "status": "interrupted"}})
	})

	h.sendUserText("u-1", "start tool")
	h.waitBus(func(ev busEvent) bool {
		tc, ok := ev.Body.(bridgeproto.ToolCallBody)
		return ok && tc.ToolCallID == "cmd-1"
	})

	h.sendUserText("u-s1", "steer accepted")
	<-steer1Done
	<-steerAcked

	h.sendUserText("u-s2", "steer inflight")
	var inflightID json.RawMessage
	select {
	case inflightID = <-steer2IDCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for second turn/steer")
	}
	h.sendUserText("u-cmp", "/compact")
	h.b.RunOnLoop(func() {})

	h.sendControl(bridgeproto.ControlRequestBody{
		RequestID:    "int-cq",
		Action:       bridgeproto.ControlInterrupt,
		CancelQueued: true,
	})
	for _, uuid := range []string{"u-s1", "u-s2", "u-cmp"} {
		want := uuid
		h.waitBus(func(ev busEvent) bool {
			lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
			return ok && lc.CommandUUID == want && lc.State == bridgeproto.LifecycleCancelled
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

	h.srv.reply(inflightID, map[string]any{"turnId": "turn-1"})
	<-steerAcked

	h.waitControlResp("int-cq")
	h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && res.StopReason == bridgeproto.StopReasonCancelled
	})

	h.sendUserText("u-next", "fresh turn")
	select {
	case p := <-turn2Started:
		inp := p["input"].([]any)
		if len(inp) != 1 || inp[0].(map[string]any)["text"] != "fresh turn" {
			t.Fatalf("unexpected turn 2 input: %v", inp)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn 2")
	}
	h.waitBus(func(ev busEvent) bool {
		lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
		return ok && lc.CommandUUID == "u-next" && lc.State == bridgeproto.LifecycleStarted
	})
	h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && res.StopReason == bridgeproto.StopReasonEndTurn
	})

	for _, ev := range h.outBuf.Events(t) {
		if lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody); ok && lc.State == bridgeproto.LifecycleStarted {
			if lc.CommandUUID == "u-s1" || lc.CommandUUID == "u-s2" || lc.CommandUUID == "u-cmp" {
				t.Fatalf("cancelled message must not emit started: %+v", lc)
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

	h.sendUserText("u-1", "initial")
	var startRPCID json.RawMessage
	select {
	case startRPCID = <-turnStartIDCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for turn/start")
	}

	// turnID 尚未填入前发新消息，必须先挂在 pendingSteers，暂不发 turn/steer。
	h.sendUserText("u-early", "early steer")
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
	h.waitBus(func(ev busEvent) bool {
		lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
		return ok && lc.CommandUUID == "u-early" && lc.State == bridgeproto.LifecycleStarted
	})
	h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-early-1", "status": "completed"}})
	h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && res.StopReason == bridgeproto.StopReasonEndTurn
	})
	want := []string{"started u-1", "u-1=turn-early-1", "started u-early", "u-early=turn-early-1"}
	if got := boundTurns(h.outBuf.Events(t)); !slices.Equal(got, want) {
		t.Fatalf("轮次标识 = %v，要 %v", got, want)
	}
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

		h.sendUserText("u-1", "turn1")
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.SessionInitBody)
			return ok
		})

		h.sendUserText("u-fb-1", "fallback-1")
		var steerID json.RawMessage
		select {
		case steerID = <-steer1Hold:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for turn/steer")
		}
		h.sendUserText("u-fb-2", "fallback-2")
		h.b.RunOnLoop(func() {})

		h.srv.send(map[string]any{"id": steerID, "error": map[string]any{"code": -32000, "message": "steer rejected"}})
		<-steerAcked

		h.b.RunOnLoop(func() {
			if h.b.queue.Len() != 2 {
				t.Errorf("expected 2 fallback items in b.queue, got %d", h.b.queue.Len())
			}
		})
		for _, ev := range h.outBuf.Events(t) {
			if lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody); ok && (lc.CommandUUID == "u-fb-1" || lc.CommandUUID == "u-fb-2") {
				t.Fatalf("fallback steers must not emit command_lifecycle before next turn starts: %+v", lc)
			}
		}

		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-fb-1", "status": "completed"}})
		h.waitBus(func(ev busEvent) bool {
			lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
			return ok && lc.CommandUUID == "u-fb-1" && lc.State == bridgeproto.LifecycleStarted
		})
		h.waitBus(func(ev busEvent) bool {
			lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
			return ok && lc.CommandUUID == "u-fb-2" && lc.State == bridgeproto.LifecycleStarted
		})
		h.waitBus(func(_ busEvent) bool {
			resCount := 0
			for _, ev := range h.outBuf.Events(t) {
				if _, ok := ev.Body.(bridgeproto.TurnResultBody); ok {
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

		h.sendUserText("u-1", "first")
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.SessionInitBody)
			return ok
		})

		h.sendUserText("u-uc", "unconsumed-steer")
		<-steerAcked

		// 不发 item/started(userMessage) 直接结束第 1 轮，未消费的 steer 必须兜底进入第 2 轮。
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-uc-1", "status": "completed"}})
		h.waitBus(func(ev busEvent) bool {
			lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
			return ok && lc.CommandUUID == "u-uc" && lc.State == bridgeproto.LifecycleStarted
		})
		h.waitBus(func(_ busEvent) bool {
			resCount := 0
			for _, ev := range h.outBuf.Events(t) {
				if _, ok := ev.Body.(bridgeproto.TurnResultBody); ok {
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
	h.sendUserText("", "start")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.UsageUpdateBody)
		return ok
	})
	h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "switch",
		Action:    bridgeproto.ControlSetModel,
		Model:     "gpt-6.3-astra",
	})
	notify(200)
	h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "a", "status": "completed"}})
	resEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	res := resEv.Body.(bridgeproto.TurnResultBody)
	if _, ok := res.ModelUsage["gpt-5.4"]; !ok {
		t.Fatalf("结算模型不对：%+v", res.ModelUsage)
	}
	meter := ctxusage.New()
	for _, ev := range h.outBuf.Events(t) {
		meter.Observe(ev.Raw)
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

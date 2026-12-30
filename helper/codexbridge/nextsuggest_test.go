package codexbridge

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
)

func completeMainTurn(t *testing.T, h *testHarness, model, turnID string) {
	t.Helper()
	h.srv.on("thread/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"model": model, "thread": map[string]any{"id": "thr-1"}})
	})
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": turnID, "status": "inProgress"}})
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"`+turnID+`","item":{"type":"agentMessage","id":"m-1","text":"主回复"}}`)
		h.notifyRaw("turn/completed", `{"threadId":"thr-1","turn":{"id":"`+turnID+`","status":"completed"}}`)
	})
	h.sendUserText("u-1", "帮我检查代码")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
}

func TestGenerateNextSuggestionUsesThreadSample(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	var (
		mu             sync.Mutex
		sampleParams   map[string]any
		extraThreadReq atomic.Int32
	)
	h.srv.on("thread/start", func(id, raw json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if eph, _ := p["ephemeral"].(bool); eph {
			extraThreadReq.Add(1)
		}
		h.srv.reply(id, map[string]any{"model": "gpt-6.3-astra", "thread": map[string]any{"id": "thr-1"}})
	})
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"agentMessage","id":"m-1","text":"已检查完成"}}`)
		h.notifyRaw("turn/completed", `{"threadId":"thr-1","turn":{"id":"t-1","status":"completed"}}`)
	})
	h.srv.on("thread/sample", func(id, raw json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		sampleParams = p
		mu.Unlock()
		h.srv.reply(id, map[string]any{
			"sourceTurnId":      "t-1",
			"responseId":        "resp-1",
			"text":              `"运行全量单元测试"`,
			"inputTokens":       100,
			"cachedInputTokens": 90,
			"outputTokens":      8,
		})
	})

	h.b.RunOnLoop(func() {
		h.b.efforts = map[string]modelEffort{
			"gpt-6.3-astra": {fallback: "medium", levels: []string{"low", "medium", "high", "persistent"}},
		}
	})
	h.sendUserText("u-1", "帮我检查代码")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	beforeEvents := len(h.outBuf.Events(t))
	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "ns-1",
		Action:    bridgeproto.ControlGenerateNextSuggestion,
		TurnID:    "t-1",
	})
	var res bridgeproto.NextSuggestionResult
	h.decodeControlResult(resp, &res)
	if res.Suggestion != "运行全量单元测试" {
		t.Fatalf("Suggestion = %q, want %q", res.Suggestion, "运行全量单元测试")
	}

	mu.Lock()
	p := sampleParams
	mu.Unlock()
	if p == nil {
		t.Fatal("thread/sample was not called")
	}
	if _, hasModel := p["model"]; hasModel {
		t.Fatalf("thread/sample must omit model to preserve KV cache: %v", p)
	}
	checks := map[string]any{
		"threadId":          "thr-1",
		"expectedTurnId":    "t-1",
		"prompt":            nextsuggest.SamplePrompt(),
		"effort":            "low",
		"stream":            false,
		"disableMcp":        true,
		"interruptOnCancel": true,
		"threadSource":      "next_suggestion",
	}
	for k, want := range checks {
		if p[k] != want {
			t.Errorf("param[%q] = %#v, want %#v", k, p[k], want)
		}
	}
	if extraThreadReq.Load() != 0 {
		t.Fatalf("must not spawn ephemeral thread/start, got %d", extraThreadReq.Load())
	}
	for _, ev := range h.outBuf.Events(t)[beforeEvents:] {
		if ev.Frame.Kind != bridgeproto.KindControlResponse {
			t.Fatalf("unexpected non-control frame emitted during sample: %+v", ev.Frame)
		}
	}
}

func TestNextSuggestionEffortSelection(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	cases := []struct {
		name   string
		model  string
		levels []string
		want   string
	}{
		{"prefers_none", "m-none", []string{"none", "low", "high"}, "none"},
		{"prefers_minimal", "m-min", []string{"minimal", "low", "high"}, "minimal"},
		{"prefers_low", "m-low", []string{"low", "medium", "high"}, "low"},
		{"falls_back_first", "m-first", []string{"medium", "high"}, "medium"},
		{"non_reasoning_empty", "m-empty", []string{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			h.b.RunOnLoop(func() {
				h.b.efforts = map[string]modelEffort{
					tc.model: {levels: tc.levels},
				}
				got = h.b.sampleEffortLocked(tc.model)
			})
			if got != tc.want {
				t.Fatalf("sampleEffortLocked(%q) = %q, want %q", tc.model, got, tc.want)
			}
		})
	}
	var sampleParams map[string]any
	h.srv.on("thread/sample", func(id, raw json.RawMessage) {
		_ = json.Unmarshal(raw, &sampleParams)
		h.srv.reply(id, map[string]any{"text": "继续"})
	})
	h.b.RunOnLoop(func() {
		h.b.efforts = map[string]modelEffort{"non-reason": {levels: nil}}
	})
	completeMainTurn(t, h, "non-reason", "t-nr")
	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "ns-nr",
		Action:    bridgeproto.ControlGenerateNextSuggestion,
	})
	var res bridgeproto.NextSuggestionResult
	h.decodeControlResult(resp, &res)
	if res.Suggestion != "继续" {
		t.Fatalf("Suggestion = %q, want 继续", res.Suggestion)
	}
	if _, hasEffort := sampleParams["effort"]; hasEffort {
		t.Fatalf("non-reasoning model must omit effort param: %v", sampleParams)
	}
}

func TestNextSuggestionNullNoneAndErrorReturnEmpty(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	completeMainTurn(t, h, "gpt-5.4", "t-1")

	cases := []struct {
		name  string
		reply func(id json.RawMessage)
	}{
		{"null_text_tool_attempt", func(id json.RawMessage) {
			h.srv.reply(id, map[string]any{"sourceTurnId": "t-1", "text": nil})
		}},
		{"none_text", func(id json.RawMessage) {
			h.srv.reply(id, map[string]any{"sourceTurnId": "t-1", "text": "NONE"})
		}},
		{"rpc_error", func(id json.RawMessage) {
			h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "sample failed"}})
		}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h.srv.on("thread/sample", func(id, _ json.RawMessage) { tc.reply(id) })
			resp := h.controlReq(bridgeproto.ControlRequestBody{
				RequestID: "ns-empty-" + strconv.Itoa(i),
				Action:    bridgeproto.ControlGenerateNextSuggestion,
				TurnID:    "t-1",
			})
			var res bridgeproto.NextSuggestionResult
			h.decodeControlResult(resp, &res)
			if res.Suggestion != "" {
				t.Fatalf("got %q, want empty suggestion", res.Suggestion)
			}
		})
	}
}

func TestNextSuggestionCancellationsSendExactRequestID(t *testing.T) {
	scenarios := []struct {
		name    string
		trigger func(t *testing.T, h *testHarness)
	}{
		{"control_cancel", func(t *testing.T, h *testHarness) {
			if r := h.controlReq(bridgeproto.ControlRequestBody{
				RequestID: "cancel-req",
				Action:    bridgeproto.ControlCancelNextSuggestion,
			}); !r.OK {
				t.Fatalf("cancel control failed: %+v", r)
			}
		}},
		{"new_user_prompt", func(t *testing.T, h *testHarness) {
			h.sendUserText("u-2", "继续下一步")
		}},
		{"clear_command", func(t *testing.T, h *testHarness) {
			h.sendUserText("u-clear", "/clear")
		}},
		{"control_interrupt", func(t *testing.T, h *testHarness) {
			if r := h.controlReq(bridgeproto.ControlRequestBody{
				RequestID: "int-1",
				Action:    bridgeproto.ControlInterrupt,
			}); !r.OK {
				t.Fatalf("interrupt failed: %+v", r)
			}
		}},
		{"superseding_generate", func(t *testing.T, h *testHarness) {
			h.sendControl(bridgeproto.ControlRequestBody{
				RequestID: "ns-2",
				Action:    bridgeproto.ControlGenerateNextSuggestion,
				TurnID:    "t-1",
			})
		}},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
			var (
				sampleIDCh = make(chan int64, 4)
				cancelIDCh = make(chan int64, 4)
				sampleNum  atomic.Int32
			)
			h.srv.on("thread/sample", func(id, _ json.RawMessage) {
				n, _ := strconv.ParseInt(strings.TrimSpace(string(id)), 10, 64)
				if sampleNum.Add(1) == 1 {
					sampleIDCh <- n
					return
				}
				h.srv.reply(id, map[string]any{"text": "新建议"})
			})
			h.srv.on("thread/sample/cancel", func(id, raw json.RawMessage) {
				var p struct {
					RequestID int64 `json:"requestId"`
				}
				_ = json.Unmarshal(raw, &p)
				cancelIDCh <- p.RequestID
				h.srv.reply(id, map[string]any{})
			})
			completeMainTurn(t, h, "gpt-5.4", "t-1")

			h.sendControl(bridgeproto.ControlRequestBody{
				RequestID: "ns-1",
				Action:    bridgeproto.ControlGenerateNextSuggestion,
				TurnID:    "t-1",
			})
			firstID := <-sampleIDCh

			sc.trigger(t, h)

			select {
			case gotCancel := <-cancelIDCh:
				if gotCancel != firstID {
					t.Fatalf("thread/sample/cancel requestId = %d, want %d", gotCancel, firstID)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for thread/sample/cancel")
			}

			var res bridgeproto.NextSuggestionResult
			h.decodeControlResult(h.waitControlResp("ns-1"), &res)
			if res.Suggestion != "" {
				t.Fatalf("canceled sample returned %q, want empty", res.Suggestion)
			}
			if sc.name == "superseding_generate" {
				var res2 bridgeproto.NextSuggestionResult
				h.decodeControlResult(h.waitControlResp("ns-2"), &res2)
				if res2.Suggestion != "新建议" {
					t.Fatalf("superseding sample = %q, want 新建议", res2.Suggestion)
				}
			}
		})
	}
}

func TestNextSuggestionGuardsAndClearResetsLastTurnID(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	var sampleCalls atomic.Int32
	h.srv.on("thread/sample", func(id, _ json.RawMessage) {
		sampleCalls.Add(1)
		h.srv.reply(id, map[string]any{"text": "不应调用"})
	})
	completeMainTurn(t, h, "gpt-5.4", "t-1")

	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "ns-stale",
		Action:    bridgeproto.ControlGenerateNextSuggestion,
		TurnID:    "t-old",
	})
	var res bridgeproto.NextSuggestionResult
	h.decodeControlResult(resp, &res)
	if res.Suggestion != "" || sampleCalls.Load() != 0 {
		t.Fatalf("stale turn should skip sample: res=%+v calls=%d", res, sampleCalls.Load())
	}

	h.b.RunOnLoop(func() {
		h.b.activeTurn = &turnState{turnID: "t-busy"}
	})
	resp = h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "ns-busy",
		Action:    bridgeproto.ControlGenerateNextSuggestion,
		TurnID:    "t-1",
	})
	h.decodeControlResult(resp, &res)
	if res.Suggestion != "" || sampleCalls.Load() != 0 {
		t.Fatalf("active turn should skip sample: res=%+v calls=%d", res, sampleCalls.Load())
	}
	h.b.RunOnLoop(func() {
		h.b.activeTurn = nil
	})

	var startCount atomic.Int32
	h.srv.on("thread/start", func(id, _ json.RawMessage) {
		n := startCount.Add(1)
		h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-new-" + strconv.Itoa(int(n))}})
	})
	h.sendUserText("u-clear", "/clear")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.ConversationResetBody)
		return ok
	})
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	resp = h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "ns-after-clear",
		Action:    bridgeproto.ControlGenerateNextSuggestion,
	})
	h.decodeControlResult(resp, &res)
	if res.Suggestion != "" || sampleCalls.Load() != 0 {
		t.Fatalf("post-clear request should skip sample: res=%+v calls=%d", res, sampleCalls.Load())
	}

	for _, status := range []string{"interrupted", "failed"} {
		turnID := "t-" + status
		h.srv.on("turn/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": turnID, "status": "inProgress"}})
			h.notifyRaw("turn/completed", `{"threadId":"thr-new-1","turn":{"id":"`+turnID+`","status":"`+status+`"}}`)
		})
		h.sendUserText("u-"+status, "run")
		h.waitBus(func(ev busEvent) bool {
			tr, ok := ev.Body.(bridgeproto.TurnResultBody)
			return ok && ev.Frame.TurnID == turnID && (tr.Outcome == bridgeproto.OutcomeCancelled || tr.Outcome == bridgeproto.OutcomeFailed)
		})
		resp = h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: "ns-" + status,
			Action:    bridgeproto.ControlGenerateNextSuggestion,
			TurnID:    turnID,
		})
		h.decodeControlResult(resp, &res)
		if res.Suggestion != "" || sampleCalls.Load() != 0 {
			t.Fatalf("%s turn should skip sample: res=%+v calls=%d", status, res, sampleCalls.Load())
		}
	}
}

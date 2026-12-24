package codexbridge

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestMCPToolCallProgressUpdatesInPlaceAndClearsOnCompletion(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"mcpToolCall","id":"mcp-1","server":"warehouse","tool":"query","status":"inProgress","arguments":{"sql":"SELECT 1"}}}`)
		// 重复消息去重、空消息忽略、错误轮次/未知条目/子线程忽略
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"thr-1","turnId":"t-1","itemId":"mcp-1","message":"Queued"}`)
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"thr-1","turnId":"t-1","itemId":"mcp-1","message":"Queued"}`)
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"thr-1","turnId":"t-1","itemId":"mcp-1","message":"   "}`)
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"thr-1","turnId":"t-other","itemId":"mcp-1","message":"Wrong turn"}`)
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"child-1","turnId":"t-1","itemId":"mcp-1","message":"Other thread"}`)
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"thr-1","turnId":"t-1","itemId":"unknown","message":"Ghost"}`)
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"thr-1","turnId":"t-1","itemId":"mcp-1","message":"Scanning 12 of 30 partitions"}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"mcpToolCall","id":"mcp-1","server":"warehouse","tool":"query","status":"completed","arguments":{"sql":"SELECT 1"},"result":{"content":[]}}}`)
		// 完成后迟到的 progress 不得再发更新
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"thr-1","turnId":"t-1","itemId":"mcp-1","message":"Late progress"}`)
		h.notifyRaw("turn/completed", turnDone)
	})

	var progressTexts []string
	var finalResult *bridgeproto.ToolResultBody
	for _, ev := range events {
		switch b := ev.Body.(type) {
		case bridgeproto.ToolUpdateBody:
			if b.ToolCallID == "mcp-1" {
				if len(b.Terminals) != 0 {
					t.Fatalf("MCP progress 不应写入终端流: %+v", b)
				}
				if len(b.Content) == 1 && b.Content[0].Type == "text" {
					progressTexts = append(progressTexts, b.Content[0].Text)
				}
			}
		case bridgeproto.ToolResultBody:
			if b.ToolCallID == "mcp-1" {
				cp := b
				finalResult = &cp
			}
		}
	}
	wantProgress := []string{"Queued", "Scanning 12 of 30 partitions"}
	if !slices.Equal(progressTexts, wantProgress) {
		t.Fatalf("progress updates = %q, want %q", progressTexts, wantProgress)
	}
	if finalResult == nil {
		t.Fatal("missing final ToolResultBody for mcp-1")
	}
	if finalResult.Text != "" || len(finalResult.Terminals) != 0 {
		t.Fatalf("空结果完成后必须清空瞬时进度，实际 finalResult = %+v", finalResult)
	}

	// 验证 transcript.Reducer 过程态就地更新且完成后清空瞬时进度。
	r := transcript.New("")
	var midResult string
	for _, ev := range events {
		r.ApplyBusFrame(ev.Frame, ev.Body, ev.Frame.TimestampMs)
		if b, ok := ev.Body.(bridgeproto.ToolUpdateBody); ok && b.ToolCallID == "mcp-1" {
			step := findStep(r, "mcp-1")
			if step == nil {
				t.Fatal("missing step mcp-1 in reducer")
			}
			midResult = step.Result
		}
	}
	if midResult != "Scanning 12 of 30 partitions" {
		t.Fatalf("reducer in-progress Result = %q, want %q", midResult, "Scanning 12 of 30 partitions")
	}
	if step := findStep(r, "mcp-1"); step == nil || step.Status != transcript.ToolSuccess || step.Result != "" {
		t.Fatalf("reducer final step = %+v, want success with cleared progress", step)
	}
}

func TestMCPToolCallProgressClearsWhenTurnInterruptedBeforeCompletion(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"mcpToolCall","id":"mcp-2","server":"warehouse","tool":"long_scan","status":"inProgress","arguments":{}}}`)
		h.notifyRaw("item/mcpToolCall/progress", `{"threadId":"thr-1","turnId":"t-1","itemId":"mcp-2","message":"Running 50%"}`)
		// 轮次在 item/completed 前被打断
		h.notifyRaw("turn/completed", `{"threadId":"thr-1","turn":{"id":"t-1","status":"interrupted"}}`)
	})

	r := transcript.New("")
	var cleared *bridgeproto.ToolResultBody
	for _, ev := range events {
		r.ApplyBusFrame(ev.Frame, ev.Body, ev.Frame.TimestampMs)
		if b, ok := ev.Body.(bridgeproto.ToolResultBody); ok && b.ToolCallID == "mcp-2" {
			cp := b
			cleared = &cp
		}
	}
	if cleared == nil {
		t.Fatal("打断轮次时未清理残留的 MCP progress")
	}
	if cleared.Status != bridgeproto.ToolCancelled || !cleared.IsError || cleared.Text != "" {
		t.Fatalf("cleared ToolResultBody = %+v, want cancelled/error/empty text", cleared)
	}
	if step := findStep(r, "mcp-2"); step == nil || step.Status != transcript.ToolFailed || step.Result != "" {
		t.Fatalf("reducer step after interrupted turn = %+v, want failed with cleared progress", step)
	}
}

func findStep(r *transcript.Reducer, callID string) *transcript.Step {
	for _, it := range r.Items {
		for _, s := range it.Steps {
			if s.ID == callID {
				return s
			}
		}
	}
	return nil
}

func TestConfigReadSetsExcludeOrigins(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	excludeCh := make(chan bool, 2)
	h.srv.on("config/read", func(id, params json.RawMessage) {
		var p struct {
			ExcludeOrigins bool `json:"excludeOrigins"`
		}
		_ = json.Unmarshal(params, &p)
		excludeCh <- p.ExcludeOrigins
		h.srv.reply(id, map[string]any{"config": map[string]any{}, "origins": map[string]any{}})
	})
	h.b.loadConfig()
	if !<-excludeCh {
		t.Fatal("config/read 应携带 excludeOrigins=true")
	}
	if _, err := h.b.readDisabledMCPServers("/repo"); err != nil {
		t.Fatalf("readDisabledMCPServers: %v", err)
	}
	if !<-excludeCh {
		t.Fatal("标题线程 config/read 应携带 excludeOrigins=true")
	}
}

func TestWorkspaceWriteDefaultsToAutoReviewWhenEligible(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "")

	t.Run("eligible omits reviewer on thread/start and honors server auto_review", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, map[string]any{
			"approval_policy": "on-request",
			"sandbox_mode":    "workspace-write",
		})
		startRawCh := make(chan map[string]any, 1)
		h.srv.on("thread/start", func(id, params json.RawMessage) {
			var p map[string]any
			_ = json.Unmarshal(params, &p)
			startRawCh <- p
			h.srv.reply(id, map[string]any{
				"model":             "gpt-6.3-astra",
				"approvalsReviewer": "auto_review",
				"thread":            map[string]any{"id": "thr-1"},
			})
		})
		resp := h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: "init",
			Action:    bridgeproto.ControlInitialize,
		})
		var initRes bridgeproto.InitializeResult
		h.decodeControlResult(resp, &initRes)
		startParams := <-startRawCh
		if _, hasReviewer := startParams["approvalsReviewer"]; hasReviewer {
			t.Fatalf("未显式指定 approvals_reviewer 的合规 workspace-write 会话在 thread/start 不应硬写 approvalsReviewer，实际 = %v", startParams["approvalsReviewer"])
		}
		if initRes.Mode.ConfigPermissions["approvals_reviewer"] != "auto_review" {
			t.Fatalf("initRes.Mode.ConfigPermissions = %v, want approvals_reviewer=auto_review", initRes.Mode.ConfigPermissions)
		}
		// 切回只读沙箱后应显式下发 approvalsReviewer=user，再切回 config（workspace-write）时须显式恢复 auto_review。
		turn := h.turns()
		h.setMode("sandbox_mode=read-only")
		if got := turn(); got.ApprovalsReviewer != "user" {
			t.Fatalf("切到 read-only 后 approvalsReviewer = %q, want user", got.ApprovalsReviewer)
		}
		h.setMode("config")
		if got := turn(); got.ApprovalsReviewer != "auto_review" {
			t.Fatalf("切回 workspace-write 后 approvalsReviewer = %q, want auto_review", got.ApprovalsReviewer)
		}
	})

	t.Run("older server omitting approvalsReviewer falls back to user", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, map[string]any{
			"approval_policy": "on-request",
			"sandbox_mode":    "workspace-write",
		})
		h.srv.on("thread/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{
				"model":  "gpt-6.3-astra",
				"thread": map[string]any{"id": "thr-1"},
			})
		})
		turn := h.turns()
		resp := h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: "init",
			Action:    bridgeproto.ControlInitialize,
		})
		var initRes bridgeproto.InitializeResult
		h.decodeControlResult(resp, &initRes)
		if initRes.Mode.ConfigPermissions["approvals_reviewer"] != "user" {
			t.Fatalf("旧版服务端省略 approvalsReviewer 后 Mode.Fields = %v", initRes.Mode.ConfigPermissions)
		}
		if got := turn(); got.ApprovalsReviewer != "user" {
			t.Fatalf("旧版服务端省略 approvalsReviewer 后 turn/start approvalsReviewer = %q, want user", got.ApprovalsReviewer)
		}
	})

	t.Run("managed policy returning user blocks implicit auto_review", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, map[string]any{
			"approval_policy": "on-request",
			"sandbox_mode":    "workspace-write",
		})
		h.srv.on("thread/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{
				"model":             "gpt-6.3-astra",
				"approvalsReviewer": "user",
				"thread":            map[string]any{"id": "thr-1"},
			})
		})
		turn := h.turns()
		resp := h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: "init",
			Action:    bridgeproto.ControlInitialize,
		})
		var initRes bridgeproto.InitializeResult
		h.decodeControlResult(resp, &initRes)
		if initRes.Mode.ConfigPermissions["approvals_reviewer"] != "user" {
			t.Fatalf("受管策略回落 user 后 Mode.Fields = %v", initRes.Mode.ConfigPermissions)
		}
		if got := turn(); got.ApprovalsReviewer != "user" {
			t.Fatalf("受管策略回落 user 后 turn/start approvalsReviewer = %q, want user", got.ApprovalsReviewer)
		}
	})

	t.Run("explicit user reviewer is always respected", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, map[string]any{
			"approval_policy":    "on-request",
			"approvals_reviewer": "user",
			"sandbox_mode":       "workspace-write",
		})
		open, initRes := h.initialize("thread/start", "gpt-6.3-astra")
		if open.ApprovalsReviewer != "user" || initRes.Mode.ConfigPermissions["approvals_reviewer"] != "user" {
			t.Fatalf("显式 user 应原样下发并上报: open=%+v fields=%v", open, initRes.Mode.ConfigPermissions)
		}
	})

	t.Run("guardian_approval disabled or non-openai endpoint keeps user", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			cfg  map[string]any
		}{
			{"guardian_disabled", map[string]any{
				"approval_policy": "on-request",
				"sandbox_mode":    "workspace-write",
				"features":        map[string]any{"guardian_approval": false},
			}},
			{"custom_provider", map[string]any{
				"approval_policy": "on-request",
				"sandbox_mode":    "workspace-write",
				"model_provider":  "azure",
			}},
			{"relay_base_url", map[string]any{
				"approval_policy": "on-request",
				"sandbox_mode":    "workspace-write",
				"openai_base_url": "https://relay.example.com/v1",
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, tc.cfg)
				open, initRes := h.initialize("thread/start", "gpt-6.3-astra")
				if open.ApprovalsReviewer != "user" || initRes.Mode.ConfigPermissions["approvals_reviewer"] != "user" {
					t.Fatalf("%s 应保持 user: open=%+v fields=%v", tc.name, open, initRes.Mode.ConfigPermissions)
				}
			})
		}
	})
}

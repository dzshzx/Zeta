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

	t.Run("failed turn/start does not commit threadReviewer prematurely", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, map[string]any{
			"approval_policy": "on-request",
			"sandbox_mode":    "workspace-write",
		})
		h.srv.on("thread/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{
				"model":             "gpt-6.3-astra",
				"approvalsReviewer": "auto_review",
				"thread":            map[string]any{"id": "thr-1"},
			})
		})
		resp := h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init", Action: bridgeproto.ControlInitialize})
		var initRes bridgeproto.InitializeResult
		h.decodeControlResult(resp, &initRes)
		if initRes.Mode.ConfigPermissionsMeta == nil || initRes.Mode.ConfigPermissionsMeta.ReviewerExplicit || !initRes.Mode.ConfigPermissionsMeta.AutoReviewEligible {
			t.Fatalf("ConfigPermissionsMeta = %+v, want explicit=false eligible=true", initRes.Mode.ConfigPermissionsMeta)
		}

		// 第 1 轮切到 read-only 成功，服务端与 threadReviewer 均变为 user
		turnCalls := make(chan sentTurn, 4)
		attempt := 0
		h.srv.on("turn/start", func(id, params json.RawMessage) {
			var p sentTurn
			_ = json.Unmarshal(params, &p)
			turnCalls <- p
			attempt++
			if attempt == 2 {
				// 第 2 轮切回 workspace-write 时模拟瞬时 RPC 失败
				h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "temporary error"}})
				return
			}
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn", "status": "completed"}})
		})

		h.setMode("sandbox_mode=read-only")
		h.sendUserText("u1", "step1")
		if got := <-turnCalls; got.ApprovalsReviewer != "user" {
			t.Fatalf("read-only turn approvalsReviewer = %q, want user", got.ApprovalsReviewer)
		}

		// 第 2 轮切回 config 失败，不得提前把 threadReviewer 写成 auto_review
		h.setMode("config")
		h.sendUserText("u2", "step2")
		if got := <-turnCalls; got.ApprovalsReviewer != "auto_review" {
			t.Fatalf("failed retry-eligible turn approvalsReviewer = %q, want auto_review", got.ApprovalsReviewer)
		}

		// 第 3 轮再以 config 发送时仍须显式下发 auto_review
		h.sendUserText("u3", "step3")
		if got := <-turnCalls; got.ApprovalsReviewer != "auto_review" {
			t.Fatalf("turn after failed switch must still send auto_review, got %q", got.ApprovalsReviewer)
		}
	})

	t.Run("thread/resume persisted user does not lock implicit auto_review", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Resume: "thr-old"}}, map[string]any{
			"approval_policy": "on-request",
			"sandbox_mode":    "workspace-write",
		})
		h.srv.on("thread/resume", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{
				"model":             "gpt-6.3-astra",
				"approvalsReviewer": "user",
				"thread":            map[string]any{"id": "thr-old"},
			})
		})
		turn := h.turns()
		resp := h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init", Action: bridgeproto.ControlInitialize})
		var initRes bridgeproto.InitializeResult
		h.decodeControlResult(resp, &initRes)
		if initRes.Mode.ConfigPermissions["approvals_reviewer"] != "auto_review" {
			t.Fatalf("thread/resume 沿用历史 user 不得锁死 ConfigPermissions: %v", initRes.Mode.ConfigPermissions)
		}
		if got := turn(); got.ApprovalsReviewer != "auto_review" {
			t.Fatalf("resume 后下一轮应显式升级为 auto_review, got %q", got.ApprovalsReviewer)
		}
	})

	t.Run("unprobed read-only start falls back to user when switch to workspace-write is rejected", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "sandbox_mode=read-only"}}, map[string]any{
			"approval_policy": "on-request",
			"sandbox_mode":    "workspace-write",
		})
		h.srv.on("thread/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{
				"model":             "gpt-6.3-astra",
				"approvalsReviewer": "user",
				"thread":            map[string]any{"id": "thr-ro"},
			})
		})
		var sentReviewers []string
		doneCh := make(chan struct{}, 1)
		h.srv.on("turn/start", func(id, params json.RawMessage) {
			var p sentTurn
			_ = json.Unmarshal(params, &p)
			sentReviewers = append(sentReviewers, p.ApprovalsReviewer)
			if p.ApprovalsReviewer == "auto_review" {
				// 模拟受管策略（requirements.toml）或旧版服务端拒绝 auto_review
				h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32602, "message": "approvalsReviewer auto_review disallowed"}})
				return
			}
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-ok", "status": "completed"}})
			select {
			case doneCh <- struct{}{}:
			default:
			}
		})

		_ = h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init", Action: bridgeproto.ControlInitialize})
		h.setMode("config")
		h.sendUserText("u-switch", "hi")
		<-doneCh
		h.waitBus(func(ev busEvent) bool {
			st, ok := ev.Body.(bridgeproto.StatusUpdateBody)
			return ok && st.Mode != nil && st.Mode.ConfigPermissions["approvals_reviewer"] == "user"
		})
		if !slices.Equal(sentReviewers, []string{"auto_review", "user"}) {
			t.Fatalf("expected auto_review rejected then retried with user, got %v", sentReviewers)
		}
		if !h.b.implicitAutoReviewBlocked.Load() {
			t.Fatal("降级重试成功后应锁定 implicitAutoReviewBlocked")
		}
	})
}

func TestLiveFunctionCallOutputDeliveredPrompt(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
		// 正常委派条目应实时发出 UserReplayBody（IsReplay=false）
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"functionCallOutput","id":"f-del","name":"send_message_to_thread","namespace":"codex_app","kind":"delegation","isSteer":true,"output":"<codex_delegation><source_thread_id>t0</source_thread_id><input>检查线上告警</input></codex_delegation>"}}`)
		// 普通 toolResult 必须忽略
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"functionCallOutput","id":"f-tool","name":"create_thread","namespace":"codex_app","kind":"toolResult","output":"ignored"}}`)
		// reviewMode 期间的 functionCallOutput 须与历史回放一致抑制
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"enteredReviewMode","id":"rev-1","review":"review diff"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"functionCallOutput","id":"f-in-rev","name":"send_message_to_thread","namespace":"codex_app","kind":"delegation","output":"审查中不展示"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"exitedReviewMode","id":"rev-2","review":"done"}}`)
		// 退出 reviewMode 后恢复展示
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"functionCallOutput","id":"f-after","name":"send_message_to_thread","namespace":"codex_app","kind":"delegation","output":"退出审查后展示"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})

	var got []bridgeproto.UserReplayBody
	for _, ev := range events {
		if b, ok := ev.Body.(bridgeproto.UserReplayBody); ok {
			got = append(got, b)
		}
	}
	if len(got) != 2 || got[0].Content != "检查线上告警" || got[0].IsReplay || got[1].Content != "退出审查后展示" || got[1].IsReplay {
		t.Fatalf("live functionCallOutput UserReplayBody = %+v, want 2 non-replay items", got)
	}
}

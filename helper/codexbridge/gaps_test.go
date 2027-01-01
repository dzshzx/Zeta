package codexbridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	codexacct "github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestInProcessUsageNormalization(t *testing.T) {
	home := t.TempDir()
	authDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(authDir, "auth.json"),
		[]byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-bridge-1","access_token":"tok"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Home: home}})
	h.srv.on("account/read", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{
			"account": map[string]any{"type": "chatgpt", "email": "u@example.com", "planType": "pro"},
		})
	})
	h.srv.on("account/rateLimits/read", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{
			"accountId": "acct-bridge-1",
			"rateLimits": map[string]any{
				"primary":   map[string]any{"usedPercent": 15.0, "windowDurationMins": 300},
				"secondary": map[string]any{"usedPercent": 30.0, "windowDurationMins": 10080},
				"planType":  "pro",
			},
		})
	})
	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "usage-1",
		Action:    bridgeproto.ControlGetUsage,
	})
	var snap accounts.Snapshot
	h.decodeControlResult(resp, &snap)
	if snap.Subscription != "codex" || snap.Plan != "ChatGPT Pro 200" || len(snap.Windows) != 2 {
		t.Fatalf("unexpected normalized usage snapshot: %+v", snap)
	}
	host := codexacct.NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	st, err := host.List(context.Background())
	if err != nil || st.Current == nil || st.Current.Email != "u@example.com" || st.Current.Plan != "ChatGPT Pro 200" {
		t.Fatalf("对话内查额度未回写邮箱与套餐：%+v (%v)", st.Current, err)
	}
}

func TestInProcessUsageRefreshesOn401(t *testing.T) {
	home := t.TempDir()
	authDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(authDir, "auth.json")
	if err := os.WriteFile(authPath,
		[]byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-bridge-r","access_token":"tok-old"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	host := codexacct.NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	slot, err := host.Save(context.Background())
	if err != nil || slot == "" {
		t.Fatalf("Save slot: %q %v", slot, err)
	}

	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Home: home}})
	refreshed := false
	refreshCalls := 0
	limitsCalls := 0
	h.srv.on("account/read", func(id, params json.RawMessage) {
		var p struct {
			RefreshToken bool `json:"refreshToken"`
		}
		_ = json.Unmarshal(params, &p)
		if p.RefreshToken {
			refreshCalls++
			refreshed = true
			_ = os.WriteFile(authPath,
				[]byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-bridge-r","access_token":"tok-new"}}`), 0o600)
		}
		h.srv.reply(id, map[string]any{
			"account": map[string]any{"type": "chatgpt", "email": "r@example.com", "planType": "plus"},
		})
	})
	h.srv.on("account/rateLimits/read", func(id, params json.RawMessage) {
		limitsCalls++
		if !refreshed {
			h.srv.send(map[string]any{
				"id": id,
				"error": map[string]any{
					"code":    -32603,
					"message": `failed to fetch codex rate limits: GET https://chatgpt.com/backend-api/wham/usage failed: 401 Unauthorized; body={"error":{"code":"token_expired"}}`,
				},
			})
			return
		}
		h.srv.reply(id, map[string]any{
			"accountId": "acct-bridge-r",
			"rateLimits": map[string]any{
				"primary":  map[string]any{"usedPercent": 22.0, "windowDurationMins": 300},
				"planType": "plus",
			},
		})
	})
	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "usage-refresh-1",
		Action:    bridgeproto.ControlGetUsage,
	})
	var snap accounts.Snapshot
	h.decodeControlResult(resp, &snap)
	if refreshCalls != 1 || limitsCalls != 2 {
		t.Fatalf("refreshCalls=%d limitsCalls=%d, want 1 and 2", refreshCalls, limitsCalls)
	}
	if snap.Plan != "ChatGPT Plus" || len(snap.Windows) != 1 {
		t.Fatalf("unexpected refreshed snapshot: %+v", snap)
	}
	slotBytes, err := os.ReadFile(filepath.Join(home, codexacct.StateRelDir, "auths", slot+".json"))
	if err != nil || string(slotBytes) != `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-bridge-r","access_token":"tok-new"}}` {
		t.Fatalf("槽位未同步刷新后的凭据：%q (%v)", string(slotBytes), err)
	}
	if codexacct.NewQuotaStore(home).IsLoginEnded() {
		t.Fatal("原地续期成功后不应标为 LoginEnded")
	}
}

func TestInitialTitleAndReviewCommand(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Title: "My Codex Task"}})
	h.b.title = "My Codex Task"

	namedCh := make(chan string, 1)
	reviewCh := make(chan map[string]any, 1)
	h.srv.on("thread/name/set", func(id, params json.RawMessage) {
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(params, &p)
		namedCh <- p.Name
		h.srv.reply(id, map[string]any{})
	})
	h.srv.on("review/start", func(id, params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		reviewCh <- m
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "rev-1", "status": "completed"}})
	})

	h.sendUserText("u-rev", "/review")

	select {
	case got := <-namedCh:
		if got != "My Codex Task" {
			t.Fatalf("thread/name/set name=%q, want My Codex Task", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for thread/name/set")
	}
	select {
	case rev := <-reviewCh:
		if rev["threadId"] != "thr-1" {
			t.Fatalf("unexpected review/start params: %v", rev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for review/start")
	}
	resEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	res := resEv.Body.(bridgeproto.TurnResultBody)
	if res.Outcome != bridgeproto.OutcomeCompleted {
		t.Fatalf("review turn failed: %+v", res)
	}
}

func TestFileChangePatchSubagentTasksAndImagePreview(t *testing.T) {
	imgPath := filepath.Join(t.TempDir(), "gen.png")
	if err := os.WriteFile(imgPath, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 0o600); err != nil {
		t.Fatal(err)
	}

	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-rich", "status": "inProgress"}})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-rich",
			"item": map[string]any{
				"id": "fc-1", "type": "fileChange", "status": "completed",
				"changes": []any{
					map[string]any{
						"path": "a.go", "kind": map[string]any{"type": "update", "move_path": nil},
						"diff": "@@ -1,2 +1,2 @@\n-old\n+new\n ctx\n",
					},
				},
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-rich",
			"item": map[string]any{
				"id": "sub-1", "type": "collabAgentToolCall", "tool": "spawnAgent",
				"prompt": "check tests", "receiverThreadIds": []string{"child-42"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-rich",
			"item": map[string]any{
				"id": "act-1", "type": "subAgentActivity", "kind": "completed", "agentThreadId": "child-42",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-rich",
			"item": map[string]any{
				"id": "img-1", "type": "imageGeneration", "savedPath": imgPath, "revisedPrompt": "a cat", "status": "completed",
			},
		})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-rich", "status": "completed"}})
	})

	h.sendUserText("u-rich", "rich items")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	assertRichItemEvents(t, h.outBuf.Events(t))
}

func assertRichItemEvents(t *testing.T, events []busEvent) {
	t.Helper()
	var sawPatch, sawTaskStart, sawTaskDone, sawAgentID, sawImage bool
	for _, ev := range events {
		switch b := ev.Body.(type) {
		case bridgeproto.TaskStartedBody:
			sawTaskStart = sawTaskStart || b.TaskID == "child-42"
		case bridgeproto.TaskCompletedBody:
			sawTaskDone = sawTaskDone || (b.TaskID == "child-42" && b.Status == "completed")
		case bridgeproto.ToolResultBody:
			if len(b.Diffs) > 0 && len(b.Diffs[0].Hunks) > 0 {
				sawPatch = true
			} else if len(b.Meta) > 0 {
				var tur map[string]any
				if json.Unmarshal(b.Meta, &tur) == nil {
					if _, hasP := tur["structuredPatch"]; hasP {
						sawPatch = true
					}
				}
			}
			sawAgentID = sawAgentID || b.SubagentID == "child-42"
			if b.ToolCallID == "img-1" {
				for _, blk := range b.Content {
					if blk.Type == "image" && blk.Data != "" {
						sawImage = true
					}
				}
			}
		}
	}
	if !sawPatch || !sawTaskStart || !sawTaskDone || !sawAgentID || !sawImage {
		t.Fatalf("missing rich events: patch=%v taskStart=%v taskDone=%v agentID=%v image=%v",
			sawPatch, sawTaskStart, sawTaskDone, sawAgentID, sawImage)
	}
}

func TestCollabToolsActivityFailuresAndClearTasks(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	threadSeq := 0
	h.srv.on("thread/start", func(id, params json.RawMessage) {
		threadSeq++
		tid := "thr-1"
		if threadSeq > 1 {
			tid = "thr-2"
		}
		h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": tid}})
	})

	h.srv.on("turn/start", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-collab", "status": "inProgress"}})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "sp-fail", "type": "collabAgentToolCall", "tool": "spawn_agent",
				"prompt": "fail spawn", "receiverThreadIds": []string{"child-err"}, "status": "failed",
			},
		})
		// 2. 正常 spawn_agent（与空 tool 旧协议）应发 task_started
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "sp-ok", "type": "collabAgentToolCall", "tool": "spawn_agent",
				"prompt": "run ok", "receiverThreadIds": []string{"child-ok"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "sp-legacy", "type": "collabAgentToolCall", "tool": "",
				"prompt": "legacy", "receiverThreadIds": []string{"child-legacy"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "wait-1", "type": "collabAgentToolCall", "tool": "wait_agent",
				"receiverThreadIds": []string{"child-wait"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "send-1", "type": "collabAgentToolCall", "tool": "send_input",
				"prompt": "hi", "receiverThreadIds": []string{"child-send"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "close-unknown", "type": "collabAgentToolCall", "tool": "close_agent",
				"receiverThreadIds": []string{"child-unknown"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "close-ok", "type": "collabAgentToolCall", "tool": "close_agent",
				"receiverThreadIds": []string{"child-ok"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "sp-act-done", "type": "collabAgentToolCall", "tool": "spawnAgent",
				"prompt": "will finish", "receiverThreadIds": []string{"child-act-done"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "act-done", "type": "subAgentActivity", "kind": "completed", "agentThreadId": "child-act-done",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "sp-act-intr", "type": "collabAgentToolCall", "tool": "spawnAgent",
				"prompt": "will stop", "receiverThreadIds": []string{"child-act-intr"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "act-intr", "type": "subAgentActivity", "kind": "interrupted", "agentThreadId": "child-act-intr",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "sp-intr", "type": "collabAgentToolCall", "tool": "spawnAgent",
				"prompt": "to interrupt", "receiverThreadIds": []string{"child-intr"}, "status": "completed",
			},
		})
		h.srv.notify("item/completed", map[string]any{
			"threadId": "thr-1", "turnId": "t-collab",
			"item": map[string]any{
				"id": "intr-1", "type": "collabAgentToolCall", "tool": "interrupt_agent",
				"receiverThreadIds": []string{"child-intr"}, "status": "completed",
			},
		})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-collab", "status": "completed"}})
	})

	h.sendUserText("u-collab", "collab")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	h.sendUserText("u-clear", "/clear")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.ConversationResetBody)
		return ok
	})
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && ev.Frame.SessionID == "thr-2"
	})

	started := map[string]bool{}
	notified := map[string]string{}
	for _, ev := range h.outBuf.Events(t) {
		switch b := ev.Body.(type) {
		case bridgeproto.TaskStartedBody:
			if b.TaskID != "" {
				started[b.TaskID] = true
			}
		case bridgeproto.TaskCompletedBody:
			if b.TaskID != "" {
				notified[b.TaskID] = b.Status
			}
		}
	}

	for _, forbidden := range []string{"child-err", "child-wait", "child-send", "child-unknown"} {
		if started[forbidden] {
			t.Fatalf("不应为 %s 发送 task_started", forbidden)
		}
	}
	for _, wantStart := range []string{"child-ok", "child-legacy", "child-act-done", "child-act-intr", "child-intr"} {
		if !started[wantStart] {
			t.Fatalf("应为 %s 发送 task_started，实际 started=%v", wantStart, started)
		}
	}
	if notified["child-ok"] != "stopped" || notified["child-intr"] != "stopped" {
		t.Fatalf("close_agent/interrupt_agent 后通知状态 = (%q, %q), want stopped", notified["child-ok"], notified["child-intr"])
	}
	if notified["child-act-done"] != "completed" || notified["child-act-intr"] != "stopped" {
		t.Fatalf("subAgentActivity(completed/interrupted) 后通知状态 = (%q, %q), want completed、stopped", notified["child-act-done"], notified["child-act-intr"])
	}
	if notified["child-legacy"] != "stopped" {
		t.Fatalf("/clear 后残留任务 child-legacy 通知状态 = %q, want stopped", notified["child-legacy"])
	}
	h.b.RunOnLoop(func() {
		if len(h.b.activeTasks) != 0 {
			t.Errorf("/clear 后 activeTasks 应清空，实得 %+v", h.b.activeTasks)
		}
	})
}

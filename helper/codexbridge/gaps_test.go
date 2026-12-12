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
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "usage-1",
		"request":    map[string]any{"subtype": "get_usage"},
	})
	ev := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_response" {
			return false
		}
		r, _ := m["response"].(map[string]any)
		return r["request_id"] == "usage-1"
	})
	r := ev["response"].(map[string]any)
	if r["subtype"] != "success" {
		t.Fatalf("get_usage failed: %v", r)
	}
	payload := r["response"].(map[string]any)
	if payload["rate_limits_available"] != true || payload["plan_name"] != "ChatGPT Pro 200" {
		t.Fatalf("unexpected normalized usage payload: %v", payload)
	}
	// 验证对话内额度查询同步回写了邮箱与规范化套餐名（即使单账号未建槽位）。
	host := codexacct.NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	st, err := host.List(context.Background())
	if err != nil || st.Current == nil || st.Current.Email != "u@example.com" || st.Current.Plan != "ChatGPT Pro 200" {
		t.Fatalf("对话内查额度未回写邮箱与套餐：%+v (%v)", st.Current, err)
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

	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-rev",
		"message": map[string]any{"content": "/review"},
	})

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
	res := h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	if res["subtype"] != "success" {
		t.Fatalf("review turn failed: %v", res)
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

	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-rich",
		"message": map[string]any{"content": "rich items"},
	})
	_ = h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })

	assertRichItemEvents(t, h.outBuf.Lines())
}

func assertRichItemEvents(t *testing.T, lines []map[string]any) {
	t.Helper()
	var sawPatch, sawTaskStart, sawTaskDone, sawAgentID, sawImage bool
	for _, m := range lines {
		switch m["type"] {
		case "system":
			sawTaskStart = sawTaskStart || (m["subtype"] == "task_started" && m["task_id"] == "child-42")
			sawTaskDone = sawTaskDone || (m["subtype"] == "task_notification" && m["task_id"] == "child-42" && m["status"] == "completed")
		case "user":
			if tur, ok := m["tool_use_result"].(map[string]any); ok {
				_, hasP := tur["structuredPatch"]
				sawPatch = sawPatch || hasP
				sawAgentID = sawAgentID || tur["agentId"] == "child-42"
			}
			sawImage = sawImage || hasToolResultImage(m, "img-1")
		}
	}
	if !sawPatch || !sawTaskStart || !sawTaskDone || !sawAgentID || !sawImage {
		t.Fatalf("missing rich events: patch=%v taskStart=%v taskDone=%v agentID=%v image=%v",
			sawPatch, sawTaskStart, sawTaskDone, sawAgentID, sawImage)
	}
}

func hasToolResultImage(m map[string]any, toolUseID string) bool {
	msg, _ := m["message"].(map[string]any)
	content, _ := msg["content"].([]any)
	for _, rawBlk := range content {
		blk, _ := rawBlk.(map[string]any)
		if blk["tool_use_id"] != toolUseID {
			continue
		}
		arr, _ := blk["content"].([]any)
		for _, item := range arr {
			if im, ok := item.(map[string]any); ok && im["type"] == "image" {
				return true
			}
		}
	}
	return false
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
		// 1. 失败的 spawn_agent 不应发 task_started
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
		// 3. wait_agent / send_input 不应发 task_started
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
		// 4. close_agent 对未注册 id 不发 task_started，对已注册 child-ok 发 stopped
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
		// 5. subAgentActivity completed 报 completed、interrupted 报 stopped；interrupt_agent 报 stopped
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

	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-collab",
		"message": map[string]any{"content": "collab"},
	})
	_ = h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })

	// 此时 child-legacy 仍在 activeTasks 中，执行 /clear 应清理并通知 stopped
	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-clear",
		"message": map[string]any{"content": "/clear"},
	})
	_ = h.waitEvent(func(m map[string]any) bool { return m["type"] == "conversation_reset" })
	_ = h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "result" && m["session_id"] == "thr-2"
	})

	started := map[string]bool{}
	notified := map[string]string{}
	for _, m := range h.outBuf.Lines() {
		if m["type"] != "system" {
			continue
		}
		switch m["subtype"] {
		case "task_started":
			if tid, _ := m["task_id"].(string); tid != "" {
				started[tid] = true
			}
		case "task_notification":
			tid, _ := m["task_id"].(string)
			st, _ := m["status"].(string)
			if tid != "" {
				notified[tid] = st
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

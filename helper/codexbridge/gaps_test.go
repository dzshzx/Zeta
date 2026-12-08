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
	if payload["rate_limits_available"] != true || payload["plan_name"] != "ChatGPT Pro" {
		t.Fatalf("unexpected normalized usage payload: %v", payload)
	}
	// 验证对话内额度查询同步回写了邮箱与规范化套餐名（即使单账号未建槽位）。
	host := codexacct.NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	st, err := host.List(context.Background())
	if err != nil || st.Current == nil || st.Current.Email != "u@example.com" || st.Current.Plan != "ChatGPT Pro" {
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
						"path": "a.go", "kind": "update",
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

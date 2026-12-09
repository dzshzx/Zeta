package codexbridge

import (
	"encoding/json"
	"testing"
)

// reviewerParams 是打开会话与每轮开始时发给 Codex 的审批人相关参数。
type reviewerParams struct {
	Cwd               string `json:"cwd"`
	ApprovalsReviewer string `json:"approvalsReviewer"`
}

// runOneTurn 发一条用户消息，等这一轮结束，返回 thread/start 与 turn/start 的参数。
func runOneTurn(t *testing.T, h *testHarness) (thread, turn reviewerParams) {
	t.Helper()
	threadCh := make(chan reviewerParams, 1)
	turnCh := make(chan reviewerParams, 1)
	h.srv.on("thread/start", func(id, params json.RawMessage) {
		var p reviewerParams
		_ = json.Unmarshal(params, &p)
		threadCh <- p
		h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-1"}})
	})
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p reviewerParams
		_ = json.Unmarshal(params, &p)
		turnCh <- p
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-1", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "turn-1", "status": "completed"}})
	})
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "hi"}})
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	return <-threadCh, <-turnCh
}

func TestApprovalsReviewerDefaultsToUser(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	thread, turn := runOneTurn(t, h)
	if thread.ApprovalsReviewer != "user" || turn.ApprovalsReviewer != "user" {
		t.Fatalf("配置没设审批人时应按 user 发，thread/start=%q turn/start=%q", thread.ApprovalsReviewer, turn.ApprovalsReviewer)
	}
}

func TestApprovalsReviewerFollowsConfig(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	cwdCh := make(chan string, 1)
	h.srv.on("config/read", func(id, params json.RawMessage) {
		var p reviewerParams
		_ = json.Unmarshal(params, &p)
		cwdCh <- p.Cwd
		h.srv.reply(id, map[string]any{"config": map[string]any{"approvals_reviewer": "auto_review"}, "origins": map[string]any{}, "layers": nil})
	})
	h.b.opts.Cwd = "/repo"
	h.b.loadApprovalsReviewer()
	if cwd := <-cwdCh; cwd != "/repo" {
		t.Fatalf("config/read 应带会话目录以取项目层配置，实际 cwd=%q", cwd)
	}
	thread, turn := runOneTurn(t, h)
	if thread.ApprovalsReviewer != "auto_review" || turn.ApprovalsReviewer != "auto_review" {
		t.Fatalf("应沿用配置里的审批人，thread/start=%q turn/start=%q", thread.ApprovalsReviewer, turn.ApprovalsReviewer)
	}
}

func TestApprovalsReviewerConfigReadErrorFallsBackToUser(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.srv.on("config/read", func(id, params json.RawMessage) {
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "method not found"}})
	})
	h.b.loadApprovalsReviewer()
	if got := h.b.threadApprovalsReviewer(); got != "user" {
		t.Fatalf("config/read 失败时应按 user 发，实际 %q", got)
	}
}

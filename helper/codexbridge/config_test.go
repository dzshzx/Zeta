package codexbridge

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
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
	h.b.loadConfig()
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
	h.b.loadConfig()
	if got := h.b.threadApprovalsReviewer(); got != "user" {
		t.Fatalf("config/read 失败时应按 user 发，实际 %q", got)
	}
}

// openParams 是打开会话时发给 Codex 的权限与模型参数。
type openParams struct {
	ApprovalPolicy string `json:"approvalPolicy"`
	Sandbox        string `json:"sandbox"`
	Model          string `json:"model"`
}

// initialize 打开会话，返回 method 收到的参数与 initialize 应答；Codex 报会话在用 threadModel。
func (h *testHarness) initialize(method, threadModel string) (openParams, map[string]any) {
	h.t.Helper()
	ch := make(chan openParams, 1)
	h.srv.on(method, func(id, params json.RawMessage) {
		var p openParams
		_ = json.Unmarshal(params, &p)
		ch <- p
		h.srv.reply(id, map[string]any{"model": threadModel, "thread": map[string]any{"id": "thr-1"}})
	})
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "init", "request": map[string]any{"subtype": "initialize"}})
	resp := h.waitControlResp("init")
	if resp["subtype"] != "success" {
		h.t.Fatalf("initialize 失败：%v", resp)
	}
	body, _ := resp["response"].(map[string]any)
	return <-ch, body
}

func TestPermissionModeFollowsConfigUnlessSpecified(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		mode                  string
		config                map[string]any
		wantMode              string
		wantApproval, wantBox string
		wantTurnBox           string
	}{
		{
			"配置是完全放行", "", map[string]any{"approval_policy": "never", "sandbox_mode": "danger-full-access"},
			"danger-full-access", "never", "danger-full-access", "dangerFullAccess",
		},
		{
			"配置没设", "", map[string]any{"approval_policy": nil, "sandbox_mode": nil},
			"on-request", "on-request", "workspace-write", "workspaceWrite",
		},
		{
			"配置要询问、沙箱全开时仍要询问", "", map[string]any{"approval_policy": "on-request", "sandbox_mode": "danger-full-access"},
			"on-request", "on-request", "workspace-write", "workspaceWrite",
		},
		{
			"审批策略按类别细分时当没设", "", map[string]any{"approval_policy": map[string]any{"granular": map[string]any{}}, "sandbox_mode": "read-only"},
			"read-only", "on-request", "read-only", "readOnly",
		},
		{
			"对话里指定的优先于配置", "on-request", map[string]any{"approval_policy": "never", "sandbox_mode": "danger-full-access"},
			"on-request", "on-request", "workspace-write", "workspaceWrite",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: tc.mode}}, tc.config)
			turnCh := make(chan map[string]any, 1)
			h.srv.on("turn/start", func(id, params json.RawMessage) {
				var p map[string]any
				_ = json.Unmarshal(params, &p)
				turnCh <- p
				h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-1", "status": "completed"}})
			})
			open, resp := h.initialize("thread/start", "gpt-5.4")
			if open.ApprovalPolicy != tc.wantApproval || open.Sandbox != tc.wantBox {
				t.Fatalf("thread/start 权限 = (%q, %q)，应为 (%q, %q)", open.ApprovalPolicy, open.Sandbox, tc.wantApproval, tc.wantBox)
			}
			if resp["current_permission_mode"] != tc.wantMode {
				t.Fatalf("报给对话的权限档 = %v，应为 %q", resp["current_permission_mode"], tc.wantMode)
			}
			h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "hi"}})
			turn := <-turnCh
			box, _ := turn["sandboxPolicy"].(map[string]any)
			if turn["approvalPolicy"] != tc.wantApproval || box["type"] != tc.wantTurnBox {
				t.Fatalf("turn/start 权限 = (%v, %v)，应为 (%q, %q)", turn["approvalPolicy"], box["type"], tc.wantApproval, tc.wantTurnBox)
			}
		})
	}
}

// 清单里的内置默认是 gpt-5.4（newTestHarness），配置的默认是 gpt-5.5，续接的会话记录里是 gpt-5.3。
func TestModelLeftToCodexUnlessSpecified(t *testing.T) {
	config := map[string]any{"model": "gpt-5.5"}
	for _, tc := range []struct {
		name         string
		opts         bridgekit.Options
		method       string
		threadModel  string
		wantSent     string
		wantReported string
	}{
		{"新会话没指定", bridgekit.Options{}, "thread/start", "gpt-5.5", "", "gpt-5.5"},
		{"续接没指定", bridgekit.Options{Resume: "thr-1"}, "thread/resume", "gpt-5.3", "", "gpt-5.3"},
		{"指定了", bridgekit.Options{Model: "gpt-5.2"}, "thread/start", "gpt-5.2", "gpt-5.2", "gpt-5.2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfiguredHarness(t, RunOptions{Options: tc.opts}, config)
			open, resp := h.initialize(tc.method, tc.threadModel)
			if open.Model != tc.wantSent || resp["current_model"] != tc.wantReported {
				t.Fatalf("发出的模型 = %q，报给对话的 = %v，应为 %q、%q", open.Model, resp["current_model"], tc.wantSent, tc.wantReported)
			}
			h.sendInbound(map[string]any{"type": "control_request", "request_id": "m", "request": map[string]any{"subtype": "set_model", "model": "default"}})
			h.waitControlResp("m")
			var got string
			h.b.RunOnLoop(func() { got = h.b.currentModel })
			if got != "gpt-5.5" {
				t.Fatalf("切回默认模型后是 %q，应为配置里的 gpt-5.5", got)
			}
		})
	}
}

func TestResumeWithDefaultModelUsesConfigModel(t *testing.T) {
	h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Resume: "thr-1", Model: "default"}}, map[string]any{"model": "gpt-5.5"})
	open, _ := h.initialize("thread/resume", "gpt-5.5")
	if open.Model != "gpt-5.5" {
		t.Fatalf("续接时明说用默认模型，应带上配置里的默认，实际 %q", open.Model)
	}
}

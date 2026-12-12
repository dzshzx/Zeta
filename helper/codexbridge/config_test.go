package codexbridge

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
)

func TestConfigReadUsesSessionDir(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	cwdCh := make(chan string, 1)
	h.srv.on("config/read", func(id, params json.RawMessage) {
		var p struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(params, &p)
		cwdCh <- p.Cwd
		h.srv.reply(id, map[string]any{"config": map[string]any{}, "origins": map[string]any{}, "layers": nil})
	})
	h.b.opts.Cwd = "/repo"
	h.b.loadConfig()
	if cwd := <-cwdCh; cwd != "/repo" {
		t.Fatalf("config/read 应带会话目录以取项目层配置，实际 cwd=%q", cwd)
	}
}

func TestConfigReadErrorAsksUser(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.srv.on("config/read", func(id, _ json.RawMessage) {
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "method not found"}})
	})
	h.b.loadConfig()
	want := permissions{"on-request", "user", "workspace-write"}
	if got := h.b.permissionsFor(h.b.userMode); got != want {
		t.Fatalf("config/read 失败时的权限 = %+v，应为 %+v", got, want)
	}
}

// openParams 是打开会话时发给 Codex 的权限与模型参数。
type openParams struct {
	ApprovalPolicy    any    `json:"approvalPolicy"`
	ApprovalsReviewer string `json:"approvalsReviewer"`
	Sandbox           string `json:"sandbox"`
	Model             string `json:"model"`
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

// sentPermissions 是一次 turn/start 里的权限参数。
type sentPermissions struct {
	ApprovalPolicy    any            `json:"approvalPolicy"`
	ApprovalsReviewer string         `json:"approvalsReviewer"`
	SandboxPolicy     map[string]any `json:"sandboxPolicy"`
}

// turns 让 turn/start 立即完成，返回一个发一条消息、取这一轮权限参数的函数。
func (h *testHarness) turns() func() sentPermissions {
	ch := make(chan sentPermissions, 1)
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p sentPermissions
		_ = json.Unmarshal(params, &p)
		ch <- p
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn", "status": "completed"}})
	})
	return func() sentPermissions {
		h.t.Helper()
		h.sendInbound(map[string]any{"type": "user", "uuid": "u", "message": map[string]any{"content": "hi"}})
		return <-ch
	}
}

func (h *testHarness) setMode(mode string) {
	h.t.Helper()
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "mode-" + mode, "request": map[string]any{"subtype": "set_permission_mode", "mode": mode}})
	if resp := h.waitControlResp("mode-" + mode); resp["subtype"] != "success" {
		h.t.Fatalf("切到 %q 失败：%v", mode, resp)
	}
}

// 审批方式只定审批策略和审批人，沙箱一直照配置；没指定审批方式时三项都照配置。
func TestModeChangesApprovalOnly(t *testing.T) {
	granular := map[string]any{"granular": map[string]any{"rules": true}}
	for _, tc := range []struct {
		name     string
		mode     string
		config   map[string]any
		wantMode string
		approval any
		reviewer string
		sandbox  string
		turnBox  string
	}{
		{"配置没设", "", map[string]any{}, "on-request", "on-request", "user", "workspace-write", "workspaceWrite"},
		{
			"照配置：从不询问加完全访问", "", map[string]any{"approval_policy": "never", "sandbox_mode": "danger-full-access"},
			"never", "never", "user", "danger-full-access", "dangerFullAccess",
		},
		{
			"照配置：按需询问加完全访问", "", map[string]any{"approval_policy": "on-request", "approvals_reviewer": "user", "sandbox_mode": "danger-full-access"},
			"on-request", "on-request", "user", "danger-full-access", "dangerFullAccess",
		},
		{
			"照配置：自动审批加完全访问", "", map[string]any{"approval_policy": "on-request", "approvals_reviewer": "auto_review", "sandbox_mode": "danger-full-access"},
			"auto-review", "on-request", "auto_review", "danger-full-access", "dangerFullAccess",
		},
		{
			"照配置：只读", "", map[string]any{"approval_policy": "never", "sandbox_mode": "read-only"},
			"never", "never", "user", "read-only", "readOnly",
		},
		{
			"照配置：审批按类别细分", "", map[string]any{"approval_policy": granular},
			"on-request", granular, "user", "workspace-write", "workspaceWrite",
		},
		{
			"指定的审批方式盖过配置，沙箱不动", "on-request", map[string]any{"approval_policy": "never", "sandbox_mode": "danger-full-access"},
			"on-request", "on-request", "user", "danger-full-access", "dangerFullAccess",
		},
		{
			"指定从不询问不会放开沙箱", "never", map[string]any{"sandbox_mode": "read-only"},
			"never", "never", "user", "read-only", "readOnly",
		},
		{
			"旧档名不会放开沙箱", "danger-full-access", map[string]any{},
			"never", "never", "user", "workspace-write", "workspaceWrite",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: tc.mode}}, tc.config)
			turn := h.turns()
			open, resp := h.initialize("thread/start", "gpt-5.4")
			if !reflect.DeepEqual(open.ApprovalPolicy, tc.approval) || open.ApprovalsReviewer != tc.reviewer || open.Sandbox != tc.sandbox {
				t.Fatalf("thread/start 权限 = %+v，应为 (%v, %q, %q)", open, tc.approval, tc.reviewer, tc.sandbox)
			}
			if resp["current_permission_mode"] != tc.wantMode {
				t.Fatalf("报给对话的审批方式 = %v，应为 %q", resp["current_permission_mode"], tc.wantMode)
			}
			if got := turn(); !reflect.DeepEqual(got.ApprovalPolicy, tc.approval) || got.ApprovalsReviewer != tc.reviewer || got.SandboxPolicy["type"] != tc.turnBox {
				t.Fatalf("turn/start 权限 = %+v，应为 (%v, %q, %q)", got, tc.approval, tc.reviewer, tc.turnBox)
			}
		})
	}
}

// 后台运行切走再切回用户的默认：沙箱始终不变，切回后审批照配置原值。
func TestSwitchBackRestoresConfig(t *testing.T) {
	granular := map[string]any{"granular": map[string]any{"rules": true}}
	h := newConfiguredHarness(t, RunOptions{}, map[string]any{"approval_policy": granular, "approvals_reviewer": "auto_review", "sandbox_mode": "danger-full-access"})
	turn := h.turns()
	_, resp := h.initialize("thread/start", "gpt-5.4")
	config := turn()
	h.setMode("never")
	if got := turn(); got.ApprovalPolicy != "never" || got.SandboxPolicy["type"] != "dangerFullAccess" {
		t.Fatalf("切到从不询问后的权限 = %+v", got)
	}
	h.setMode(resp["current_permission_mode"].(string))
	if got := turn(); !reflect.DeepEqual(got, config) || !reflect.DeepEqual(got.ApprovalPolicy, any(granular)) || got.ApprovalsReviewer != "auto_review" {
		t.Fatalf("切回后的权限 = %+v，应和配置的 %+v 一样", got, config)
	}
}

// --sandbox 只把完全访问收到工作区可写；可写目录是会话目录、配置里的和 --add-dir 的，配置的网络与临时目录设置照用。
func TestWorkspaceSandbox(t *testing.T) {
	for _, tc := range []struct {
		name   string
		opts   bridgekit.Options
		config map[string]any
		want   map[string]any
	}{
		{
			"--sandbox 收紧完全访问", bridgekit.Options{Cwd: "/repo", Sandbox: true}, map[string]any{"approval_policy": "never", "sandbox_mode": "danger-full-access"},
			map[string]any{"type": "workspaceWrite", "writableRoots": []any{"/repo"}, "networkAccess": true, "excludeTmpdirEnvVar": false, "excludeSlashTmp": false},
		},
		{"--sandbox 不放宽只读", bridgekit.Options{Cwd: "/repo", Sandbox: true}, map[string]any{"sandbox_mode": "read-only"}, map[string]any{"type": "readOnly", "networkAccess": false}},
		{
			"合并可写目录并照配置的细项", bridgekit.Options{Cwd: "/repo", ExtraDirs: []string{"/extra", "/opt"}},
			map[string]any{"sandbox_mode": "workspace-write", "sandbox_workspace_write": map[string]any{"writable_roots": []string{"/opt"}, "network_access": false, "exclude_slash_tmp": true}},
			map[string]any{"type": "workspaceWrite", "writableRoots": []any{"/repo", "/opt", "/extra"}, "networkAccess": false, "excludeTmpdirEnvVar": false, "excludeSlashTmp": true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfiguredHarness(t, RunOptions{Options: tc.opts}, tc.config)
			turn := h.turns()
			h.initialize("thread/start", "gpt-5.4")
			if got := turn().SandboxPolicy; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("沙箱 = %v，应为 %v", got, tc.want)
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

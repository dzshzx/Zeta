package codexbridge

import (
	"encoding/json"
	"reflect"
	"slices"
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

func TestConfigReadErrorUsesDefaultMode(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.srv.on("config/read", func(id, _ json.RawMessage) {
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "method not found"}})
	})
	h.b.loadConfig()
	if h.b.userMode != "full-access" {
		t.Fatalf("config/read 失败时的权限模式 = %q", h.b.userMode)
	}
}

// openParams 是打开会话时发给 Codex 的权限与模型参数。
type openParams struct {
	ApprovalPolicy    any      `json:"approvalPolicy"`
	ApprovalsReviewer string   `json:"approvalsReviewer"`
	Sandbox           string   `json:"sandbox"`
	Model             string   `json:"model"`
	WorkspaceRoots    []string `json:"runtimeWorkspaceRoots"`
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

// 权限模式只定审批人：不管配置和模式是什么，都不开沙箱、都让 Codex 来问（never 会不问就拒绝高危命令）。没指定时照配置。
func TestPermissionModes(t *testing.T) {
	granular := map[string]any{"granular": map[string]any{"rules": true}}
	for _, tc := range []struct {
		name         string
		mode         string
		config       map[string]any
		want, review string
	}{
		{"配置没设", "", map[string]any{}, "full-access", "user"},
		{"配置是从不审批加完全访问", "", map[string]any{"approval_policy": "never", "sandbox_mode": "danger-full-access"}, "full-access", "user"},
		{"配置开了沙箱也不开", "", map[string]any{"approval_policy": "on-request", "sandbox_mode": "read-only"}, "full-access", "user"},
		{"配置是自动审核", "", map[string]any{"approval_policy": "on-request", "approvals_reviewer": "auto_review"}, "auto-review", "auto_review"},
		{"审批按类别细分时看审批人", "", map[string]any{"approval_policy": granular, "approvals_reviewer": "auto_review"}, "auto-review", "auto_review"},
		{"指定的盖过配置", "full-access", map[string]any{"approvals_reviewer": "auto_review"}, "full-access", "user"},
		{"旧档名", "read-only", map[string]any{}, "auto-review", "auto_review"},
		{"不认识的不放宽", "bogus", map[string]any{}, "auto-review", "auto_review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: tc.mode}}, tc.config)
			turn := h.turns()
			open, resp := h.initialize("thread/start", "gpt-5.4")
			if open.ApprovalPolicy != "on-request" || open.ApprovalsReviewer != tc.review || open.Sandbox != "danger-full-access" || open.WorkspaceRoots != nil {
				t.Fatalf("thread/start 权限 = %+v，审批人应为 %q", open, tc.review)
			}
			if resp["current_permission_mode"] != tc.want {
				t.Fatalf("报给对话的权限模式 = %v，应为 %q", resp["current_permission_mode"], tc.want)
			}
			if got := turn(); got.ApprovalPolicy != "on-request" || got.ApprovalsReviewer != tc.review || got.SandboxPolicy["type"] != "dangerFullAccess" {
				t.Fatalf("turn/start 权限 = %+v，审批人应为 %q", got, tc.review)
			}
		})
	}
}

func TestSwitchModeChangesReviewer(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	turn := h.turns()
	h.initialize("thread/start", "gpt-5.4")
	for _, step := range []struct{ mode, reviewer string }{{"auto-review", "auto_review"}, {"full-access", "user"}} {
		h.setMode(step.mode)
		if got := turn(); got.ApprovalsReviewer != step.reviewer || got.SandboxPolicy["type"] != "dangerFullAccess" {
			t.Fatalf("切到 %s 后的权限 = %+v", step.mode, got)
		}
	}
}

// 附加目录没有沙箱可放开，作为工作区根目录告诉 Codex；要绝对路径。
func TestExtraDirsBecomeWorkspaceRoots(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Home: "/home/u", ExtraDirs: []string{"/extra", "~/lib", "sub", "/repo/", "/repo/../extra"}}})
	open, _ := h.initialize("thread/start", "gpt-5.4")
	if want := []string{"/repo", "/extra", "/home/u/lib", "/repo/sub"}; !slices.Equal(open.WorkspaceRoots, want) {
		t.Fatalf("工作区根目录 = %v，应为 %v", open.WorkspaceRoots, want)
	}
}

// 完全放行：高危命令、MCP 服务器要填的表单和提问留给用户，别的确认当场替用户同意；自动审批时落到用户这里的一律由用户答。
func TestFullAccessAutoAccepts(t *testing.T) {
	perms := map[string]any{"network": map[string]any{"enabled": true}}
	for _, tc := range []struct {
		name   string
		method string
		params map[string]any
		reply  map[string]any // 空是留给用户
	}{
		{"高危命令", "item/commandExecution/requestApproval", map[string]any{"itemId": "i", "command": "rm -rf ./x"}, nil},
		{"改文件", "item/fileChange/requestApproval", map[string]any{"itemId": "i"}, map[string]any{"decision": "accept"}},
		{"申请权限", "item/permissions/requestApproval", map[string]any{"itemId": "i", "permissions": perms}, map[string]any{"permissions": perms, "scope": "turn"}},
		{
			"调 MCP 工具", "mcpServer/elicitation/request",
			map[string]any{"serverName": "toy", "mode": "form", "_meta": map[string]any{"codex_approval_kind": "mcp_tool_call"}},
			map[string]any{"action": "accept", "content": map[string]any{}},
		},
		{"MCP 服务器的表单", "mcpServer/elicitation/request", map[string]any{"serverName": "toy", "mode": "form", "_meta": nil}, nil},
		{"提问", "item/tool/requestUserInput", map[string]any{"itemId": "i", "questions": []any{}}, nil},
	} {
		for _, mode := range []string{"full-access", "auto-review"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				h := newTestHarness(t, RunOptions{Options: bridgekit.Options{PermissionMode: mode}})
				if mode == "full-access" && tc.reply != nil {
					var got map[string]any
					_ = json.Unmarshal(h.srv.request("ask", tc.method, tc.params).Result, &got)
					if !reflect.DeepEqual(got, tc.reply) {
						t.Fatalf("答复 = %v，应为 %v", got, tc.reply)
					}
					return
				}
				h.srv.send(map[string]any{"id": "ask", "method": tc.method, "params": tc.params})
				h.waitEvent(func(m map[string]any) bool { return m["type"] == "control_request" })
			})
		}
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

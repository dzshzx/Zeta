package codexbridge

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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

// openParams 是打开会话时发给 Codex 的权限与模型参数。
type openParams struct {
	ApprovalPolicy    any      `json:"approvalPolicy"`
	ApprovalsReviewer string   `json:"approvalsReviewer"`
	Sandbox           string   `json:"sandbox"`
	Permissions       string   `json:"permissions"`
	Model             string   `json:"model"`
	WorkspaceRoots    []string `json:"runtimeWorkspaceRoots"`
}

// initialize 打开会话，返回 method 收到的参数与 initialize 应答；Codex 报会话在用 threadModel。
func (h *testHarness) initialize(method, threadModel string) (openParams, bridgeproto.InitializeResult) {
	h.t.Helper()
	ch := make(chan openParams, 1)
	h.srv.on(method, func(id, params json.RawMessage) {
		var p openParams
		_ = json.Unmarshal(params, &p)
		ch <- p
		h.srv.reply(id, map[string]any{"model": threadModel, "thread": map[string]any{"id": "thr-1"}})
	})
	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "init",
		Action:    bridgeproto.ControlInitialize,
	})
	var res bridgeproto.InitializeResult
	h.decodeControlResult(resp, &res)
	return <-ch, res
}

type sentTurn struct {
	ApprovalPolicy    any            `json:"approvalPolicy"`
	ApprovalsReviewer string         `json:"approvalsReviewer"`
	SandboxPolicy     map[string]any `json:"sandboxPolicy"`
	Permissions       string         `json:"permissions"`
	ServiceTier       any            `json:"serviceTier"`
}

func (h *testHarness) turns() func() sentTurn {
	ch := make(chan sentTurn, 1)
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p sentTurn
		_ = json.Unmarshal(params, &p)
		ch <- p
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn", "status": "completed"}})
	})
	return func() sentTurn {
		h.t.Helper()
		h.sendUserText("u", "hi")
		return <-ch
	}
}

func (h *testHarness) setMode(mode string) {
	h.t.Helper()
	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "mode-" + mode,
		Action:    bridgeproto.ControlSetPermissionMode,
		Mode:      mode,
	})
	if !resp.OK {
		h.t.Fatalf("切到 %q 失败：%+v", mode, resp)
	}
}

// 权限照 config.toml 的三项，没设的是从不询问加完全访问；改了配置下一轮就生效。
func TestPermissionsFollowConfig(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		config                              map[string]any
		approval, reviewer, sandbox, policy string
	}{
		{"没设", map[string]any{}, "never", "user", "danger-full-access", "dangerFullAccess"},
		{"自动审核", map[string]any{"approval_policy": "on-request", "approvals_reviewer": "auto_review"}, "on-request", "auto_review", "danger-full-access", "dangerFullAccess"},
		{"只读", map[string]any{"approval_policy": "on-request", "sandbox_mode": "read-only"}, "on-request", "user", "read-only", "readOnly"},
		{"可写工作区", map[string]any{"sandbox_mode": "workspace-write"}, "never", "user", "workspace-write", "workspaceWrite"},
		{"内置权限档优先", map[string]any{"sandbox_mode": "danger-full-access", "default_permissions": ":workspace"}, "never", "user", "workspace-write", "workspaceWrite"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, tc.config)
			turn := h.turns()
			open, resp := h.initialize("thread/start", "gpt-5.4")
			if open.ApprovalPolicy != tc.approval || open.ApprovalsReviewer != tc.reviewer || open.Sandbox != tc.sandbox {
				t.Fatalf("thread/start 权限 = %+v", open)
			}
			if resp.Mode.Canonical != "config" {
				t.Fatalf("报给对话的权限模式 = %+v", resp.Mode)
			}
			if got := turn(); got.ApprovalPolicy != tc.approval || got.ApprovalsReviewer != tc.reviewer || got.SandboxPolicy["type"] != tc.policy {
				t.Fatalf("turn/start 权限 = %+v", got)
			}
			h.srv.on("config/read", func(id, _ json.RawMessage) {
				h.srv.reply(id, map[string]any{"config": map[string]any{"approval_policy": "on-request", "sandbox_mode": "workspace-write", "sandbox_workspace_write": map[string]any{"network_access": true}}})
			})
			if got := turn(); got.ApprovalPolicy != "on-request" || got.SandboxPolicy["type"] != "workspaceWrite" || got.SandboxPolicy["networkAccess"] != true {
				t.Fatalf("改配置后的 turn/start 权限 = %+v", got)
			}
		})
	}
}

func TestPermissionPicksOverrideConfig(t *testing.T) {
	const mode = "approval_policy=never,sandbox_mode=read-only"
	h := newConfiguredHarness(t, RunOptions{}, map[string]any{"approval_policy": "on-request", "approvals_reviewer": "auto_review"})
	turn := h.turns()
	h.setMode(mode)
	open, resp := h.initialize("thread/start", "gpt-5.4")
	if open.ApprovalPolicy != "never" || open.ApprovalsReviewer != "auto_review" || open.Sandbox != "read-only" || resp.Mode.Canonical != mode {
		t.Fatalf("thread/start 权限 = %+v，应答 = %+v", open, resp)
	}
	h.setMode("sandbox_mode=workspace-write")
	if got := turn(); got.ApprovalPolicy != "on-request" || got.ApprovalsReviewer != "auto_review" || got.SandboxPolicy["type"] != "workspaceWrite" {
		t.Fatalf("turn/start 权限 = %+v", got)
	}
}

// 选了内置权限档时 Codex 不看 sandbox_workspace_write（codex-cli 0.178.0 实测），不能把那里的联网和可写目录带上。
func TestBuiltinProfileIgnoresWorkspaceTable(t *testing.T) {
	h := newConfiguredHarness(t, RunOptions{}, map[string]any{
		"default_permissions":     ":workspace",
		"sandbox_workspace_write": map[string]any{"network_access": true, "writable_roots": []string{"/extra"}},
	})
	turn := h.turns()
	h.initialize("thread/start", "gpt-5.4")
	got := turn()
	if got.SandboxPolicy["type"] != "workspaceWrite" ||
		got.SandboxPolicy["networkAccess"] != false {
		t.Fatalf("turn/start 沙箱 = %+v", got.SandboxPolicy)
	}
	if roots, ok := got.SandboxPolicy["writableRoots"].([]any); !ok || len(roots) != 0 {
		t.Fatalf("空 writableRoots 必须序列化为空数组 [] 而非 null：%#v", got.SandboxPolicy)
	}
}

// 用户自己定义的权限档按名字转给 Codex，不能同时传沙箱；对话里另选了沙箱就照选的。
func TestCustomPermissionProfileIsPassedOn(t *testing.T) {
	h := newConfiguredHarness(t, RunOptions{}, map[string]any{"sandbox_mode": "danger-full-access", "default_permissions": "mine"})
	turn := h.turns()
	if open, _ := h.initialize("thread/start", "gpt-5.4"); open.Permissions != "mine" || open.Sandbox != "" {
		t.Fatalf("thread/start 权限 = %+v", open)
	}
	if got := turn(); got.Permissions != "mine" || got.SandboxPolicy != nil {
		t.Fatalf("turn/start 权限 = %+v", got)
	}
	h.setMode("sandbox_mode=read-only")
	if got := turn(); got.Permissions != "" || got.SandboxPolicy["type"] != "readOnly" {
		t.Fatalf("另选沙箱后的 turn/start 权限 = %+v", got)
	}
}

// review/start 自己带不了权限：切了模式后先写进会话设置，不能沿用上一轮的沙箱。
func TestReviewTurnTakesChosenPermissions(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.initialize("thread/start", "gpt-5.4")
	updates := make(chan sentTurn, 1)
	h.srv.on("thread/settings/update", func(id, params json.RawMessage) {
		var p sentTurn
		_ = json.Unmarshal(params, &p)
		updates <- p
		h.srv.reply(id, map[string]any{})
	})
	h.setMode("approval_policy=on-request,sandbox_mode=read-only")
	h.sendUserText("u-review", "/review")
	if got := <-updates; got.ApprovalPolicy != "on-request" || got.SandboxPolicy["type"] != "readOnly" {
		t.Fatalf("审查前写的会话设置 = %+v", got)
	}
}

func TestUnknownStartModeAsks(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{PermissionMode: "bogus"}})
	if open, _ := h.initialize("thread/start", "gpt-5.4"); open.ApprovalPolicy != "on-request" || open.ApprovalsReviewer != "user" {
		t.Fatalf("不认识的模式打开会话的参数 = %+v", open)
	}
}

func TestUnreadableConfigDoesNotLoosen(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.srv.on("config/read", func(id, _ json.RawMessage) {
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32603, "message": "bad config"}})
	})
	if open, _ := h.initialize("thread/start", "gpt-5.4"); open.ApprovalPolicy != "on-request" || open.ApprovalsReviewer != "user" || open.Sandbox != "workspace-write" {
		t.Fatalf("读不到配置时打开会话的参数 = %+v", open)
	}
}

func TestSetModeRenamesOldAndRejectsUnknown(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.setMode("read-only")
	if resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "bad",
		Action:    bridgeproto.ControlSetPermissionMode,
		Mode:      "bogus",
	}); resp.OK {
		t.Fatalf("不认识的模式应报错：%+v", resp)
	}
	if _, body := h.initialize("thread/start", "gpt-5.4"); body.Mode.Canonical != "approval_policy=on-request,approvals_reviewer=auto_review" {
		t.Fatalf("权限模式 = %+v", body.Mode)
	}
}

func TestClearTakesNewThreadEffort(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Resume: "thr-old"}})
	open := func(id, effort string) func(json.RawMessage, json.RawMessage) {
		return func(rpcID, _ json.RawMessage) {
			h.srv.reply(rpcID, map[string]any{"model": "gpt-5.4", "reasoningEffort": effort, "thread": map[string]any{"id": id}})
		}
	}
	h.srv.on("thread/resume", open("thr-old", "high"))
	h.srv.on("thread/start", open("thr-new", "low"))
	effort := func(reqID string) string {
		t.Helper()
		var res bridgeproto.SettingsResult
		h.decodeControlResult(h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: reqID,
			Action:    bridgeproto.ControlGetSettings,
		}), &res)
		return res.Effort
	}
	h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init", Action: bridgeproto.ControlInitialize})
	if got := effort("s1"); got != "high" {
		t.Fatalf("续接后的思考强度 = %q", got)
	}
	h.sendUserText("u-clear", "/clear")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.ConversationResetBody)
		return ok
	})
	if got := effort("s2"); got != "low" {
		t.Fatalf("清空后的思考强度 = %q", got)
	}
}

func TestClearReloadsConfigDefaults(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	var (
		mu          sync.Mutex
		cfgModel    = "gpt-5.3"
		cfgEffort   = "medium"
		cfgTier     = "standard"
		configReads int
		startParams []map[string]any
		startSeq    int
	)
	h.srv.on("config/read", func(rpcID, _ json.RawMessage) {
		mu.Lock()
		configReads++
		m, e, tier := cfgModel, cfgEffort, cfgTier
		mu.Unlock()
		h.srv.reply(rpcID, map[string]any{
			"config": map[string]any{
				"model":                  m,
				"model_reasoning_effort": e,
				"service_tier":           tier,
			},
		})
	})
	h.srv.on("model/list", func(rpcID, _ json.RawMessage) {
		h.srv.reply(rpcID, map[string]any{
			"data": []map[string]any{
				{
					"id": "gpt-5.3", "model": "gpt-5.3", "displayName": "GPT-5.3", "isDefault": true,
					"defaultReasoningEffort": "medium",
					"supportedReasoningEfforts": []map[string]any{
						{"reasoningEffort": "medium"}, {"reasoningEffort": "xhigh"},
					},
					"serviceTiers": []map[string]any{{"id": "priority", "name": "Fast"}},
				},
				{
					"id": "gpt-5.4", "model": "gpt-5.4", "displayName": "GPT-5.4",
					"defaultReasoningEffort": "high",
					"supportedReasoningEfforts": []map[string]any{
						{"reasoningEffort": "medium"}, {"reasoningEffort": "high"}, {"reasoningEffort": "xhigh"},
					},
					"serviceTiers": []map[string]any{{"id": "priority", "name": "Fast"}},
				},
			},
			"nextCursor": nil,
		})
	})
	h.srv.on("thread/start", func(rpcID, params json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(params, &p)
		mu.Lock()
		startSeq++
		seq := startSeq
		startParams = append(startParams, p)
		m, e, tier := cfgModel, cfgEffort, cfgTier
		mu.Unlock()
		h.srv.reply(rpcID, map[string]any{
			"model":           m,
			"reasoningEffort": e,
			"serviceTier":     tier,
			"thread":          map[string]any{"id": fmt.Sprintf("thr-%d", seq)},
		})
	})

	settings := func(reqID string) bridgeproto.SettingsResult {
		t.Helper()
		var res bridgeproto.SettingsResult
		h.decodeControlResult(h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: reqID,
			Action:    bridgeproto.ControlGetSettings,
		}), &res)
		return res
	}

	h.b.loadModels()
	h.b.loadConfig()
	h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init", Action: bridgeproto.ControlInitialize})
	if s := settings("s1"); s.Model != "gpt-5.3" || s.Effort != "medium" || s.ServiceTier != sessionproto.SpeedStandard {
		t.Fatalf("首轮默认设置不对：%+v", s)
	}

	mu.Lock()
	cfgModel = "gpt-5.4"
	cfgEffort = "xhigh"
	cfgTier = "fast"
	beforeReads := configReads
	mu.Unlock()

	h.sendUserText("u-clear", "/clear")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.ConversationResetBody)
		return ok
	})

	mu.Lock()
	afterReads := configReads
	secondStart := startParams[len(startParams)-1]
	mu.Unlock()
	if afterReads <= beforeReads {
		t.Fatalf("/clear 应重读 config/read：before=%d after=%d", beforeReads, afterReads)
	}
	if _, hasModel := secondStart["model"]; hasModel {
		t.Fatalf("未显式指定模型时 /clear 的 thread/start 不应带旧模型：%v", secondStart)
	}
	if s := settings("s2"); s.Model != "gpt-5.4" || s.Effort != "xhigh" || s.ServiceTier != "priority" {
		t.Fatalf("/clear 后应采用新的 config.toml 默认设置：%+v", s)
	}
	// /clear 后切换到另一模型应恢复新 config.toml 的 xhigh，而不是旧的 medium
	h.controlReq(bridgeproto.ControlRequestBody{RequestID: "m2", Action: bridgeproto.ControlSetModel, Model: "gpt-5.3"})
	if s := settings("s3"); s.Effort != "xhigh" {
		t.Fatalf("/clear 后切模型应沿用新 configEffort=xhigh，实际 %+v", s)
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

func TestOnlyMCPToolCallsAutoAccepted(t *testing.T) {
	perms := map[string]any{"network": map[string]any{"enabled": true}}
	for _, tc := range []struct {
		name   string
		method string
		params map[string]any
		reply  map[string]any
	}{
		{"高危命令", "item/commandExecution/requestApproval", map[string]any{"itemId": "i", "command": "rm -rf ./x"}, nil},
		{"改文件", "item/fileChange/requestApproval", map[string]any{"itemId": "i"}, nil},
		{"申请权限", "item/permissions/requestApproval", map[string]any{"itemId": "i", "permissions": perms}, nil},
		{
			"调 MCP 工具", "mcpServer/elicitation/request",
			map[string]any{"serverName": "toy", "mode": "form", "_meta": map[string]any{"codex_approval_kind": "mcp_tool_call"}},
			map[string]any{"action": "accept", "content": map[string]any{}},
		},
		{"MCP 服务器的表单", "mcpServer/elicitation/request", map[string]any{"serverName": "toy", "mode": "form", "_meta": nil}, nil},
		{"提问", "item/tool/requestUserInput", map[string]any{"itemId": "i", "questions": []any{}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness(t, RunOptions{})
			h.initialize("thread/start", "gpt-5.4")
			if tc.reply != nil {
				var got map[string]any
				_ = json.Unmarshal(h.srv.request("ask", tc.method, tc.params).Result, &got)
				if !reflect.DeepEqual(got, tc.reply) {
					t.Fatalf("答复 = %v，应为 %v", got, tc.reply)
				}
				return
			}
			h.srv.send(map[string]any{"id": "ask", "method": tc.method, "params": tc.params})
			h.waitBus(func(ev busEvent) bool {
				return ev.Frame.IsPromptRequest()
			})
		})
	}
}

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
			if open.Model != tc.wantSent || resp.CurrentModel != tc.wantReported {
				t.Fatalf("发出的模型 = %q，报给对话的 = %q，应为 %q、%q", open.Model, resp.CurrentModel, tc.wantSent, tc.wantReported)
			}
			h.controlReq(bridgeproto.ControlRequestBody{
				RequestID: "m",
				Action:    bridgeproto.ControlSetModel,
				Model:     "default",
			})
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

func TestDangerFullAccessAutoAcceptsMCPToolCallsOnly(t *testing.T) {
	t.Run("v0.8.29 完全放行配置自动同意 mcp_tool_call", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, map[string]any{
			"approval_policy":    "on-request",
			"approvals_reviewer": "user",
			"sandbox_mode":       "danger-full-access",
		})
		h.initialize("thread/start", "gpt-5.4")

		var got map[string]any
		_ = json.Unmarshal(h.srv.request("ask-mcp", "mcpServer/elicitation/request", map[string]any{
			"serverName": "toy",
			"mode":       "form",
			"_meta":      map[string]any{"codex_approval_kind": "mcp_tool_call"},
		}).Result, &got)
		if want := map[string]any{"action": "accept", "content": map[string]any{}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("danger-full-access 下 mcp_tool_call 答复 = %v，应为 %v", got, want)
		}

		// MCP 表单与命令确认仍转发给用户
		h.srv.send(map[string]any{"id": "ask-form", "method": "mcpServer/elicitation/request", "params": map[string]any{"serverName": "toy", "mode": "form"}})
		ev := h.waitBus(func(ev busEvent) bool {
			return ev.Frame.IsPromptRequest()
		})
		if _, ok := ev.Body.(bridgeproto.ElicitationRequestBody); !ok {
			t.Fatalf("MCP 表单应转发为 elicitation_request，实际 %T", ev.Body)
		}
	})

	t.Run("workspace-write 下 mcp_tool_call 转发给用户确认", func(t *testing.T) {
		h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, map[string]any{
			"approval_policy": "on-request",
			"sandbox_mode":    "workspace-write",
		})
		h.initialize("thread/start", "gpt-5.4")
		h.srv.send(map[string]any{
			"id":     "ask-mcp-ws",
			"method": "mcpServer/elicitation/request",
			"params": map[string]any{"serverName": "toy", "mode": "form", "_meta": map[string]any{"codex_approval_kind": "mcp_tool_call"}},
		})
		ev := h.waitBus(func(ev busEvent) bool {
			return ev.Frame.IsPromptRequest()
		})
		if _, ok := ev.Body.(bridgeproto.ElicitationRequestBody); !ok {
			t.Fatalf("workspace-write 下 mcp_tool_call 应转发为 elicitation_request，实际 %T", ev.Body)
		}
	})
}

func TestInitializeAndStatusReportConfigPermissions(t *testing.T) {
	granular := map[string]any{"granular": map[string]any{"rules": true}}
	for _, tc := range []struct {
		name   string
		config map[string]any
		want   map[string]string
	}{
		{
			"项目层限制写工作区",
			map[string]any{"approval_policy": "on-request", "approvals_reviewer": "user", "sandbox_mode": "workspace-write"},
			map[string]string{"approval_policy": "on-request", "approvals_reviewer": "user", "sandbox_mode": "workspace-write"},
		},
		{
			"custom 审批表与自定义权限档",
			map[string]any{"approval_policy": granular, "approvals_reviewer": "auto_review", "default_permissions": "mine"},
			map[string]string{"approval_policy": "custom", "approvals_reviewer": "auto_review", "sandbox_mode": "mine"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, tc.config)
			_, resp := h.initialize("thread/start", "gpt-5.4")
			if !maps.Equal(resp.Mode.ConfigPermissions, tc.want) {
				t.Fatalf("initialize config_permissions = %v，应为 %v", resp.Mode.ConfigPermissions, tc.want)
			}
		})
	}

	// 会话已初始化后配置改变，开轮读取配置时应通过 status_update 推送最新 config_permissions
	h := newConfiguredHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}}, map[string]any{
		"approval_policy": "never", "sandbox_mode": "danger-full-access",
	})
	turn := h.turns()
	h.initialize("thread/start", "gpt-5.4")
	h.srv.on("config/read", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"config": map[string]any{
			"approval_policy": "on-request", "approvals_reviewer": "user", "sandbox_mode": "workspace-write",
		}})
	})
	turn()
	ev := h.waitBus(func(ev busEvent) bool {
		st, ok := ev.Body.(bridgeproto.StatusUpdateBody)
		return ok && st.Mode != nil && len(st.Mode.ConfigPermissions) > 0
	})
	st := ev.Body.(bridgeproto.StatusUpdateBody)
	want := map[string]string{"approval_policy": "on-request", "approvals_reviewer": "user", "sandbox_mode": "workspace-write"}
	if !maps.Equal(st.Mode.ConfigPermissions, want) {
		t.Fatalf("status_update config_permissions = %v，应为 %v", st.Mode.ConfigPermissions, want)
	}
}

func TestResetEffortOnResumedAndUnsupportedConfig(t *testing.T) {
	setup := func(t *testing.T, opts bridgekit.Options, cfg map[string]any, models []any, resumeEffort string) (*testHarness, func() []map[string]any) {
		t.Helper()
		h := newConfiguredHarness(t, RunOptions{Options: opts}, cfg)
		h.srv.on("model/list", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"data": models})
		})
		h.b.loadModels()
		openMethod := "thread/start"
		if opts.Resume != "" {
			openMethod = "thread/resume"
		}
		h.srv.on(openMethod, func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{
				"model":           "gpt-5.4",
				"reasoningEffort": resumeEffort,
				"thread":          map[string]any{"id": "thr-eff"},
			})
		})
		var (
			mu    sync.Mutex
			turns []map[string]any
		)
		h.srv.on("turn/start", func(id, params json.RawMessage) {
			var p map[string]any
			_ = json.Unmarshal(params, &p)
			mu.Lock()
			turns = append(turns, p)
			idx := len(turns)
			mu.Unlock()
			tid := "turn-" + string(rune('0'+idx))
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": tid, "status": "inProgress"}})
			h.srv.notify("turn/completed", map[string]any{"threadId": "thr-eff", "turn": map[string]any{"id": tid, "status": "completed"}})
		})
		if resp := h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init", Action: bridgeproto.ControlInitialize}); !resp.OK {
			t.Fatalf("initialize 失败：%+v", resp)
		}
		return h, func() []map[string]any {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(turns)
		}
	}

	modelsWithDefault := []any{map[string]any{
		"id":                     "gpt-5.4",
		"model":                  "gpt-5.4",
		"displayName":            "GPT-5.4",
		"isDefault":              true,
		"defaultReasoningEffort": "medium",
		"supportedReasoningEfforts": []any{
			map[string]any{"reasoningEffort": "low"},
			map[string]any{"reasoningEffort": "medium"},
			map[string]any{"reasoningEffort": "high"},
		},
	}}

	resetAndTurn := func(t *testing.T, h *testHarness, turns func() []map[string]any, wantTurnCount int) bridgeproto.SettingsResult {
		t.Helper()
		resetID := fmt.Sprintf("reset-%d", wantTurnCount)
		gsID := fmt.Sprintf("gs-%d", wantTurnCount)
		userID := fmt.Sprintf("u-next-%d", wantTurnCount)
		if resp := h.controlReq(bridgeproto.ControlRequestBody{
			RequestID:   resetID,
			Action:      bridgeproto.ControlApplyFlagSettings,
			EffortLevel: strPtr(""),
		}); !resp.OK {
			t.Fatalf("reset failed: %+v", resp)
		}
		var gs bridgeproto.SettingsResult
		h.decodeControlResult(h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: gsID,
			Action:    bridgeproto.ControlGetSettings,
		}), &gs)

		h.sendUserText(userID, "hi")
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.TurnResultBody)
			return ok && len(turns()) == wantTurnCount
		})
		return gs
	}

	t.Run("续接原强度 high，配置默认 low", func(t *testing.T) {
		h, turns := setup(t, bridgekit.Options{Resume: "thr-eff"}, map[string]any{"model_reasoning_effort": "low"}, modelsWithDefault, "high")
		applied := resetAndTurn(t, h, turns, 1)
		if applied.Effort != "low" {
			t.Fatalf("恢复默认后 get_settings.effort = %q，应为 low", applied.Effort)
		}
		if got := turns()[0]["effort"]; got != "low" {
			t.Fatalf("恢复默认后下一轮 turn/start effort = %v，应为 low", got)
		}
		// 第 1 轮后 rememberEffort 会复位 effortReset，第 2 轮不得回弹回续接线程旧强度 high。
		var gs2 bridgeproto.SettingsResult
		h.decodeControlResult(h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: "gs-after-turn1",
			Action:    bridgeproto.ControlGetSettings,
		}), &gs2)
		if gs2.Effort != "low" {
			t.Fatalf("第 1 轮后 get_settings.effort 回弹为 %q，应保持 low", gs2.Effort)
		}
		h.sendUserText("u-turn2", "second")
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.TurnResultBody)
			return ok && len(turns()) == 2
		})
		if got := turns()[1]["effort"]; got != nil && got != "low" {
			t.Fatalf("第 2 轮 turn/start effort 回弹为 %v，不应回退到 high", got)
		}
	})

	t.Run("续接原强度 high，配置未设且模型默认 medium", func(t *testing.T) {
		h, turns := setup(t, bridgekit.Options{Resume: "thr-eff"}, map[string]any{}, modelsWithDefault, "high")
		applied := resetAndTurn(t, h, turns, 1)
		if applied.Effort != "medium" {
			t.Fatalf("恢复默认后 get_settings.effort = %q，应为 medium", applied.Effort)
		}
		if got := turns()[0]["effort"]; got != "medium" {
			t.Fatalf("恢复默认后下一轮 turn/start effort = %v，应为 medium", got)
		}
	})

	t.Run("配置默认 xhigh 但模型只支持 low/medium/high（默认 medium）", func(t *testing.T) {
		h, turns := setup(t, bridgekit.Options{}, map[string]any{"model_reasoning_effort": "xhigh"}, modelsWithDefault, "high")
		applied := resetAndTurn(t, h, turns, 1)
		if applied.Effort != "medium" {
			t.Fatalf("恢复默认后 get_settings.effort = %q，应为 medium", applied.Effort)
		}
		if got := turns()[0]["effort"]; got != "medium" {
			t.Fatalf("恢复默认后下一轮 turn/start effort = %v，应为 medium", got)
		}
		// 配置在盘上改为 low 后再次恢复默认，应刷新 config/read 并显式带上 low
		h.srv.on("config/read", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"config": map[string]any{"model_reasoning_effort": "low"}})
		})
		applied2 := resetAndTurn(t, h, turns, 2)
		if applied2.Effort != "low" {
			t.Fatalf("刷新配置后 get_settings.effort = %q，应为 low", applied2.Effort)
		}
		if got := turns()[1]["effort"]; got != "low" {
			t.Fatalf("刷新配置并恢复默认后下一轮 turn/start effort = %v，应为 low", got)
		}
	})

	t.Run("续接原强度 high，配置与模型默认均为空时恢复默认不回退到旧会话 high", func(t *testing.T) {
		modelsNoDefault := []any{map[string]any{
			"id":          "gpt-5.4",
			"model":       "gpt-5.4",
			"displayName": "GPT-5.4",
			"isDefault":   true,
			"supportedReasoningEfforts": []any{
				map[string]any{"reasoningEffort": "low"},
				map[string]any{"reasoningEffort": "high"},
			},
		}}
		h, turns := setup(t, bridgekit.Options{Resume: "thr-eff"}, map[string]any{}, modelsNoDefault, "high")
		applied := resetAndTurn(t, h, turns, 1)
		if applied.Effort != "" {
			t.Fatalf("恢复默认后不应再把续接旧强度 high 当成默认，实际 %q", applied.Effort)
		}
		if _, hasEffort := turns()[0]["effort"]; hasEffort {
			t.Fatalf("配置与模型默认均为空时不该显式带旧强度，实际 %v", turns()[0]["effort"])
		}
	})
}

func TestCodexSwitchModelInheritsConfigEffortAndModelDefault(t *testing.T) {
	models := []any{
		map[string]any{
			"id":                     "gpt-5.4-mini",
			"model":                  "gpt-5.4-mini",
			"displayName":            "GPT-5.4 Mini",
			"defaultReasoningEffort": "medium",
			"supportedReasoningEfforts": []any{
				map[string]any{"reasoningEffort": "low"},
				map[string]any{"reasoningEffort": "medium"},
				map[string]any{"reasoningEffort": "high"},
			},
		},
		map[string]any{
			"id":                     "gpt-5.4",
			"model":                  "gpt-5.4",
			"displayName":            "GPT-5.4",
			"isDefault":              true,
			"defaultReasoningEffort": "medium",
			"supportedReasoningEfforts": []any{
				map[string]any{"reasoningEffort": "low"},
				map[string]any{"reasoningEffort": "medium"},
				map[string]any{"reasoningEffort": "high"},
				map[string]any{"reasoningEffort": "xhigh"},
			},
		},
		map[string]any{
			"id":                     "gpt-5.3",
			"model":                  "gpt-5.3",
			"displayName":            "GPT-5.3",
			"defaultReasoningEffort": "high",
			"supportedReasoningEfforts": []any{
				map[string]any{"reasoningEffort": "low"},
				map[string]any{"reasoningEffort": "medium"},
				map[string]any{"reasoningEffort": "high"},
			},
		},
	}

	setup := func(t *testing.T, cfg map[string]any, startModel, startEffort string) (*testHarness, func() []map[string]any) {
		t.Helper()
		h := newConfiguredHarness(t, RunOptions{}, cfg)
		h.srv.on("model/list", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"data": models})
		})
		h.b.loadModels()
		h.srv.on("thread/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{
				"model":           startModel,
				"reasoningEffort": startEffort,
				"thread":          map[string]any{"id": "thr-sw"},
			})
		})
		var (
			mu    sync.Mutex
			turns []map[string]any
		)
		h.srv.on("turn/start", func(id, params json.RawMessage) {
			var p map[string]any
			_ = json.Unmarshal(params, &p)
			mu.Lock()
			turns = append(turns, p)
			n := len(turns)
			mu.Unlock()
			tid := fmt.Sprintf("turn-%d", n)
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": tid, "status": "inProgress"}})
			h.srv.notify("turn/completed", map[string]any{"threadId": "thr-sw", "turn": map[string]any{"id": tid, "status": "completed"}})
		})
		if resp := h.controlReq(bridgeproto.ControlRequestBody{RequestID: "init", Action: bridgeproto.ControlInitialize}); !resp.OK {
			t.Fatalf("initialize failed: %+v", resp)
		}
		return h, func() []map[string]any {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(turns)
		}
	}

	getEffort := func(t *testing.T, h *testHarness, reqID string) string {
		t.Helper()
		var gs bridgeproto.SettingsResult
		h.decodeControlResult(h.controlReq(bridgeproto.ControlRequestBody{RequestID: reqID, Action: bridgeproto.ControlGetSettings}), &gs)
		return gs.Effort
	}

	t.Run("首模型降档为 medium 后切到支持 xhigh 的模型应恢复 config.toml 的 xhigh", func(t *testing.T) {
		h, turns := setup(t, map[string]any{"model": "gpt-5.4-mini", "model_reasoning_effort": "xhigh"}, "gpt-5.4-mini", "medium")
		if got := getEffort(t, h, "gs-mini"); got != "medium" {
			t.Fatalf("mini 初始 effort = %q，应为 medium", got)
		}
		h.controlReq(bridgeproto.ControlRequestBody{RequestID: "m-54", Action: bridgeproto.ControlSetModel, Model: "gpt-5.4"})
		if got := getEffort(t, h, "gs-54"); got != "xhigh" {
			t.Fatalf("切到 gpt-5.4 后 effort = %q，应继承 config.toml 的 xhigh", got)
		}
		h.sendUserText("u-1", "hi")
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.TurnResultBody)
			return ok && len(turns()) == 1
		})
		if got := turns()[0]["effort"]; got != "xhigh" {
			t.Fatalf("turn/start effort = %v，应为 xhigh", got)
		}
	})

	t.Run("未配默认思考强度时切到不同默认档模型不泄露旧模型默认", func(t *testing.T) {
		h, turns := setup(t, map[string]any{}, "gpt-5.4", "medium")
		h.controlReq(bridgeproto.ControlRequestBody{RequestID: "m-53", Action: bridgeproto.ControlSetModel, Model: "gpt-5.3"})
		if got := getEffort(t, h, "gs-53"); got != "high" {
			t.Fatalf("切到默认 high 的 gpt-5.3 后 effort = %q，应为 high", got)
		}
		h.sendUserText("u-1", "hi")
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.TurnResultBody)
			return ok && len(turns()) == 1
		})
		if got := turns()[0]["effort"]; got != "high" {
			t.Fatalf("turn/start effort = %v，应为 high", got)
		}
	})
}

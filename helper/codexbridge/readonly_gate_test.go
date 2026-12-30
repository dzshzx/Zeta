package codexbridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestReadOnlySandboxPolicyAndDeniedToolGates(t *testing.T) {
	p := permissions{
		approval: harnessdef.CodexApprovalOnRequest,
		reviewer: harnessdef.CodexReviewerUser,
		sandbox:  harnessdef.CodexSandboxReadOnly,
	}
	pol := p.sandboxPolicy(nil)
	if pol["type"] != "readOnly" || pol["networkAccess"] != false {
		t.Fatalf("read-only sandboxPolicy 应返回 readOnly + networkAccess=false，实际=%+v", pol)
	}

	denied := bridgekit.ParsePermRules([]string{"file_change", "permissions", "mcp__zeta-peers", "mcp__zeta-peers__*"})
	for _, tool := range []string{"file_change", "permissions", "mcp__zeta-peers", "mcp__zeta-peers__delegate_task"} {
		if !bridgekit.MatchToolRule(tool, nil, denied) {
			t.Fatalf("MatchToolRule 应命中 %q", tool)
		}
	}
	if bridgekit.MatchToolRule("read_file", nil, denied) {
		t.Fatal("不应误伤 read_file")
	}

	h := newTestHarness(t, RunOptions{})
	h.b.RunOnLoop(func() {
		h.b.readOnly.Store(true)
		h.b.autoAccept.Store(true)
		h.b.deniedTools = denied
	})

	// 1. file_change 在 readOnly 模式下必须直接 decline
	msg := h.srv.request("ro-1", "item/fileChange/requestApproval", map[string]any{"itemId": "fc-1"})
	var fcResp map[string]any
	if err := json.Unmarshal(msg.Result, &fcResp); err != nil || fcResp["decision"] != "decline" {
		t.Fatalf("readOnly 下 fileChange 必须 decline，got=%s err=%v", msg.Result, err)
	}

	// 2. permissions 提权在 readOnly 模式下必须返回空 permissions（拒绝提权）
	msg = h.srv.request("ro-2", "item/permissions/requestApproval", map[string]any{"itemId": "p-1", "permissions": map[string]any{"network": true}})
	var permResp struct {
		Permissions map[string]any `json:"permissions"`
	}
	if err := json.Unmarshal(msg.Result, &permResp); err != nil || len(permResp.Permissions) != 0 {
		t.Fatalf("readOnly 下 permissions 必须拒绝授权，got=%s err=%v", msg.Result, err)
	}

	// 3. elicitation 命中 deniedTools（mcp__zeta-peers）时即使 autoAccept 也必须 decline
	msg = h.srv.request("ro-3", "mcpServer/elicitation/request", map[string]any{
		"serverName": "zeta-peers",
		"message":    "delegate_task",
		"_meta":      map[string]any{"codex_approval_kind": "mcp_tool_call", "tool_name": "delegate_task"},
	})
	var elResp map[string]any
	if err := json.Unmarshal(msg.Result, &elResp); err != nil || elResp["action"] != "decline" {
		t.Fatalf("deniedTools 命中的 MCP elicitation 必须 decline，got=%s err=%v", msg.Result, err)
	}
}

func TestWorktreeRootSandboxPolicyAndApprovalGuards(t *testing.T) {
	base := t.TempDir()
	wt := filepath.Join(base, "wt")
	outside := filepath.Join(base, "main")
	for _, d := range []string{wt, outside} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	escapeLink := filepath.Join(wt, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Fatal(err)
	}

	// 1. workspace-write 下 writableRoots 严格收敛为 [wt]，不继承 config.toml 与 extra roots
	wsPerms := permissions{
		sandbox:      harnessdef.CodexSandboxWorkspace,
		workspace:    workspaceWrite{WritableRoots: []string{outside}},
		worktreeRoot: wt,
	}
	pol := wsPerms.sandboxPolicy([]string{outside, wt})
	roots, ok := pol["writableRoots"].([]string)
	if !ok || !slices.Equal(roots, []string{wt}) {
		t.Fatalf("WorktreeRoot 下 workspaceWrite.writableRoots 应收敛为 [%s]，got=%#v", wt, pol["writableRoots"])
	}

	// 2. 本机配置 danger-full-access 时仍遵循本机默认模式
	fullPerms := permissions{
		sandbox:      harnessdef.CodexSandboxOff,
		worktreeRoot: wt,
	}
	if fullPol := fullPerms.sandboxPolicy([]string{outside}); fullPol["type"] != "dangerFullAccess" {
		t.Fatalf("danger-full-access 应保留本机模式，got=%+v", fullPol)
	}

	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: wt, WorktreeRoot: wt}})

	// 3. file_change GrantRoot 越界（直接路径与软链逃逸）直接 decline
	for _, tc := range []struct {
		id, root string
	}{
		{"wt-fc-out", outside},
		{"wt-fc-link", filepath.Join(escapeLink, "sub")},
	} {
		msg := h.srv.request(tc.id, "item/fileChange/requestApproval", map[string]any{
			"itemId": tc.id, "grantRoot": tc.root,
		})
		var resp map[string]any
		if err := json.Unmarshal(msg.Result, &resp); err != nil || resp["decision"] != "decline" {
			t.Fatalf("%s 越界 GrantRoot=%q 必须 decline，got=%s err=%v", tc.id, tc.root, msg.Result, err)
		}
	}

	// 4. permissions 请求越界 fileSystem.write 直接返回空 permissions
	for _, tc := range []struct {
		id    string
		perms map[string]any
	}{
		{"wt-perm-out", map[string]any{"fileSystem": map[string]any{"write": []string{outside}}}},
		{"wt-perm-mixed", map[string]any{"fileSystem": map[string]any{"write": []string{wt, filepath.Join(escapeLink, "new.go")}}}},
	} {
		msg := h.srv.request(tc.id, "item/permissions/requestApproval", map[string]any{
			"itemId": tc.id, "cwd": wt, "permissions": tc.perms,
		})
		var resp struct {
			Permissions map[string]any `json:"permissions"`
		}
		if err := json.Unmarshal(msg.Result, &resp); err != nil || len(resp.Permissions) != 0 {
			t.Fatalf("%s 越界写权限请求必须拒绝，got=%s err=%v", tc.id, msg.Result, err)
		}
	}

	// 5. 合法 worktree 内路径照常进入用户审批
	okCh := make(chan bridgekit.RPCMessage, 1)
	go func() {
		okCh <- h.srv.request("wt-fc-ok", "item/fileChange/requestApproval", map[string]any{
			"itemId": "wt-fc-ok", "grantRoot": filepath.Join(wt, "pkg"),
		})
	}()
	ev := h.waitBus(func(ev busEvent) bool {
		req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok && req.ToolCallID == "wt-fc-ok"
	})
	req := ev.Body.(bridgeproto.PermissionRequestBody)
	h.sendPermissionResp(bridgeproto.PermissionResponseBody{
		RequestID: req.RequestID, Outcome: "selected", OptionID: "accept", Behavior: "allow",
	})
	if msg := <-okCh; !json.Valid(msg.Result) {
		t.Fatalf("合法 worktree 路径审批回复异常：%s", msg.Result)
	}

	// 6. mcp(<server>:<tool>) 与 mcp(<server>__<tool>) 及 file_change(/foo/*) 精确拦截
	h.b.RunOnLoop(func() {
		h.b.autoAccept.Store(true)
		h.b.deniedTools = bridgekit.ParsePermRules([]string{
			"file_change(" + filepath.Join(wt, "locked") + "/*)",
			"mcp(zeta-peers:delegate_task)",
			"mcp(linear__create_issue)",
		})
	})
	msg := h.srv.request("rule-fc-hit", "item/fileChange/requestApproval", map[string]any{
		"itemId": "rule-fc-hit", "grantRoot": filepath.Join(wt, "locked", "a.go"),
	})
	if string(msg.Result) == "" || !slices.Contains([]string{`{"decision":"decline"}`}, string(msg.Result)) {
		var r map[string]any
		if json.Unmarshal(msg.Result, &r) != nil || r["decision"] != "decline" {
			t.Fatalf("file_change 参数规则未精准拦截：%s", msg.Result)
		}
	}
	for _, tc := range []struct {
		id, srv, tool string
	}{
		{"rule-el-colon", "zeta-peers", "delegate_task"},
		{"rule-el-dunder", "linear", "create_issue"},
	} {
		msg = h.srv.request(tc.id, "mcpServer/elicitation/request", map[string]any{
			"serverName": tc.srv,
			"message":    tc.tool,
			"_meta":      map[string]any{"codex_approval_kind": "mcp_tool_call", "tool_name": tc.tool},
		})
		var elResp map[string]any
		if err := json.Unmarshal(msg.Result, &elResp); err != nil || elResp["action"] != "decline" {
			t.Fatalf("%s 应被 mcp 规则拒绝，got=%s err=%v", tc.id, msg.Result, err)
		}
	}
}

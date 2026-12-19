package codexbridge

import (
	"encoding/json"
	"testing"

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

	denied := []string{"file_change", "permissions", "mcp__zeta-peers", "mcp__zeta-peers__*"}
	for _, tool := range []string{"file_change", "permissions", "mcp__zeta-peers", "mcp__zeta-peers__delegate_task"} {
		if !isToolDenied(tool, denied) {
			t.Fatalf("isToolDenied 应命中 %q", tool)
		}
	}
	if isToolDenied("read_file", denied) {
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

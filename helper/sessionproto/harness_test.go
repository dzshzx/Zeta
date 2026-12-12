package sessionproto

import (
	"encoding/json"
	"testing"
)

// 客户端连着比自己新的核心：不认识的字段忽略，认识的照常解；不认识的工具名查不到。
func TestHarnessInfoFromNewerCore(t *testing.T) {
	raw := `{"harnesses":[
		{"name":"claude","names":{"title":"Claude Code","shiny":"x"},"caps":{"mcp_panel":true,"teleport":true},
		 "files":{"instructions":"CLAUDE.md"},"later":{"a":1},
		 "tools":[{"name":"Read","label":"读取文件","label_code":"harnessToolRead","common":true,"icon":"doc"}]},
		{"name":"nova","names":{"title":"Nova"}}]}`
	var r HarnessesReply
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Harnesses) != 2 {
		t.Fatalf("工具数：%d", len(r.Harnesses))
	}
	c, ok := FindHarness(r.Harnesses, "")
	if !ok || c.Names.Title != "Claude Code" || !c.Caps.MCPPanel || c.Files.Instructions != "CLAUDE.md" {
		t.Errorf("默认工具：%+v", c)
	}
	if tool := c.Tools[0]; tool.Name != "Read" || !tool.Common {
		t.Errorf("Read：%+v", tool)
	}
	if _, ok := FindHarness(r.Harnesses, "agy"); ok {
		t.Error("没下发的工具不该查到")
	}
}

// 叫法按语言说：认识的种类码换成那句话，不认识的（比自己新的核心加的）和没有码的照原文。
func TestHarnessInfoIn(t *testing.T) {
	h := HarnessInfo{
		SubagentModels: []HarnessOption{{Value: "", Label: "默认", LabelCode: "harnessModelDefault"}, {Value: "opus", Label: "Opus"}},
		Tools: []HarnessTool{
			{Name: "Read", Label: "读取文件", LabelCode: "harnessToolRead"},
			{Name: "warp", Label: "跃迁", LabelCode: "harnessToolWarpFromTheFuture"},
		},
	}
	en := h.In("en")
	if got := en.SubagentModels[0].Label; got != "Default" {
		t.Errorf("默认：%q", got)
	}
	if got := en.SubagentModels[1].Label; got != "Opus" {
		t.Errorf("模型名：%q", got)
	}
	if got := en.Tools[0].Label; got != "Read files" {
		t.Errorf("Read：%q", got)
	}
	if got := en.Tools[1].Label; got != "跃迁" {
		t.Errorf("不认识的种类码：%q", got)
	}
	if h.Tools[0].Label != "读取文件" {
		t.Error("In 改了原来的那份")
	}
}

// 按名字找：空串是默认工具，不分大小写和首尾空白，新核心下发的新工具也找得到。
func TestFindHarness(t *testing.T) {
	list := []HarnessInfo{{Name: HarnessClaude}, {Name: "nova"}}
	for name, want := range map[string]string{"": HarnessClaude, " ": HarnessClaude, "claude": HarnessClaude, " Claude ": HarnessClaude, "nova": "nova"} {
		if got, ok := FindHarness(list, name); !ok || got.Name != want {
			t.Errorf("FindHarness(%q) = %q %v", name, got.Name, ok)
		}
	}
	if _, ok := FindHarness(list, HarnessAgy); ok {
		t.Error("没下发的工具不该查到")
	}
}

func TestHarnessInfoPermissionModeOptionsAndOrthogonal(t *testing.T) {
	h := HarnessInfo{
		Name: HarnessCodex,
		PermissionModeOptions: []HarnessOption{
			{Value: "auto-review", Label: "自动审批", LabelCode: "harnessModeCodexAutoReview", Description: "只读", DescriptionCode: "harnessCodexSandboxReadOnly", Risk: RiskAuto},
			{Value: "never", Label: "从不询问", LabelCode: "harnessModeCodexNever", Risk: RiskDanger},
		},
		ApprovalPolicies:   []HarnessOption{{Value: "on-request", Label: "按需询问", LabelCode: "harnessCodexApprovalOnRequest"}},
		ApprovalsReviewers: []HarnessOption{{Value: "user", Label: "你本人", LabelCode: "harnessCodexReviewerUser"}},
		SandboxModes:       []HarnessOption{{Value: "workspace-write", Label: "工作区可写", LabelCode: "harnessCodexSandboxWorkspaceWrite"}},
	}
	if !h.HasOrthogonalPermissions() {
		t.Fatal("应识别为正交权限模型")
	}
	if got := h.PermissionModeRisk("auto-review"); got != RiskAuto {
		t.Fatalf("PermissionModeRisk(auto-review) = %q, want %q", got, RiskAuto)
	}
	if got := h.PermissionModeRisk("missing"); got != "" {
		t.Fatalf("PermissionModeRisk(missing) = %q, want empty", got)
	}
	en := h.In("en")
	if en.PermissionModeOptions[0].Label != "Auto review" {
		t.Fatalf("英文模式标签 = %q", en.PermissionModeOptions[0].Label)
	}
	if en.PermissionModeOptions[0].Description != "Read-only" {
		t.Fatalf("英文模式说明 = %q", en.PermissionModeOptions[0].Description)
	}
	if en.ApprovalPolicies[0].Label != "Ask on request" || en.ApprovalsReviewers[0].Label != "You" || en.SandboxModes[0].Label != "Workspace write" {
		t.Fatalf("英文正交选项 = %+v / %+v / %+v", en.ApprovalPolicies, en.ApprovalsReviewers, en.SandboxModes)
	}
	// 原对象未被 In 修改
	if h.PermissionModeOptions[0].Label != "自动审批" {
		t.Fatal("In 改了原对象")
	}
}

func TestHarnessInfoToolPermissionAndCompactScopeOptions(t *testing.T) {
	h := HarnessInfo{
		Name:            HarnessAgy,
		ToolPermissions: []string{"request-review", "strict"},
		ToolPermissionOptions: []HarnessOption{
			{Value: "request-review", Label: "逐项审核", LabelCode: "harnessAgyToolPermRequestReview"},
			{Value: "strict", Label: "严格", LabelCode: "harnessAgyToolPermStrict"},
		},
		AutoCompactLimitScopes: []HarnessOption{
			{Value: "total", Label: "全量上下文", LabelCode: "harnessCodexCompactScopeTotal"},
			{Value: "body_after_prefix", Label: "前缀后正文", LabelCode: "harnessCodexCompactScopeBodyAfterPrefix"},
		},
	}
	en := h.In("en")
	if en.ToolPermissionOptions[0].Label != "Review each" || en.ToolPermissionOptions[1].Label != "Strict" {
		t.Fatalf("英文工具放行选项 = %+v", en.ToolPermissionOptions)
	}
	if en.AutoCompactLimitScopes[0].Label != "Total context" || en.AutoCompactLimitScopes[1].Label != "Body after prefix" {
		t.Fatalf("英文压缩计数范围 = %+v", en.AutoCompactLimitScopes)
	}
	if h.ToolPermissionOptions[0].Label != "逐项审核" || h.AutoCompactLimitScopes[0].Label != "全量上下文" {
		t.Fatal("In 改了原对象")
	}
	legacy := HarnessInfo{ToolPermissions: []string{"request-review", "strict"}}
	if got := legacy.ResolvedToolPermissionOptions(); len(got) != 2 || got[0].Value != "request-review" || got[0].Label != "request-review" {
		t.Fatalf("旧版兜底选项 = %+v", got)
	}
}

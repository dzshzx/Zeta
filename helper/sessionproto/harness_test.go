package sessionproto

import (
	"encoding/json"
	"testing"
)

func TestValidHarnessRequiresCanonicalName(t *testing.T) {
	for _, name := range []string{HarnessCodex, HarnessAgy} {
		if !ValidHarness(name) {
			t.Errorf("拒绝了正式工具名 %q", name)
		}
	}
	for _, name := range []string{"", "claude", "unknown", "AGY", " agy", "codex "} {
		if ValidHarness(name) {
			t.Errorf("接受了非正式工具名 %q", name)
		}
	}
	if DefaultNewHarness() != HarnessAgy {
		t.Fatalf("DefaultNewHarness() = %q, want %q", DefaultNewHarness(), HarnessAgy)
	}
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"agy", HarnessAgy},
		{" Agy ", HarnessAgy},
		{"codex", HarnessCodex},
		{" CODEX ", HarnessCodex},
	} {
		got, err := ParseHarness(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ParseHarness(%q) = (%q, %v), want %q", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", " ", "claude", "claude-code", "antigravity", "nova"} {
		if got, err := ParseHarness(bad); err == nil || got != "" {
			t.Errorf("ParseHarness(%q) 应报错，实得 (%q, %v)", bad, got, err)
		}
	}
}

func TestHarnessInfoFromNewerCore(t *testing.T) {
	raw := `{"harnesses":[
		{"name":"agy","names":{"title":"Antigravity","shiny":"x"},"caps":{"allow_all":true,"teleport":true},
		 "files":{"instructions":"AGENTS.md"},"later":{"a":1},
		 "tools":[{"name":"read_file","label":"读取文件","label_code":"harnessToolRead","common":true,"icon":"doc"}]},
		{"name":"nova","names":{"title":"Nova"}}]}`
	var r HarnessesReply
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Harnesses) != 2 {
		t.Fatalf("工具数：%d", len(r.Harnesses))
	}
	if _, ok := FindHarness(r.Harnesses, ""); ok {
		t.Error("空工具名不应隐式回退匹配")
	}
	a, ok := FindHarness(r.Harnesses, "agy")
	if !ok || a.Names.Title != "Antigravity" || !a.Caps.AllowAll || a.Files.Instructions != "AGENTS.md" {
		t.Errorf("agy：%+v", a)
	}
	if tool := a.Tools[0]; tool.Name != "read_file" || !tool.Common {
		t.Errorf("read_file：%+v", tool)
	}
	if _, ok := FindHarness(r.Harnesses, "codex"); ok {
		t.Error("没下发的工具不该查到")
	}
}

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

func TestFindHarness(t *testing.T) {
	list := []HarnessInfo{{Name: HarnessAgy}, {Name: "nova"}}
	for name, want := range map[string]string{"agy": HarnessAgy, " Agy ": HarnessAgy, "nova": "nova"} {
		if got, ok := FindHarness(list, name); !ok || got.Name != want {
			t.Errorf("FindHarness(%q) = %q %v", name, got.Name, ok)
		}
	}
	for _, miss := range []string{"", " ", HarnessCodex, "claude"} {
		if _, ok := FindHarness(list, miss); ok {
			t.Errorf("FindHarness(%q) 不应查到", miss)
		}
	}
}

func TestHarnessInfoPermissionModeOptions(t *testing.T) {
	h := HarnessInfo{
		Name: HarnessCodex,
		PermissionModeOptions: []HarnessOption{
			{Value: "auto", Label: "跳过权限", LabelCode: "harnessModeBypass", Description: "完全放行", DescriptionCode: "harnessCodexSandboxOff", Risk: RiskAuto},
			{Value: "danger-full-access", Label: "完全放行", LabelCode: "harnessCodexSandboxOff", Risk: RiskDanger},
		},
	}
	if got := h.PermissionModeRisk("auto"); got != RiskAuto {
		t.Fatalf("PermissionModeRisk(auto) = %q, want %q", got, RiskAuto)
	}
	if got := h.PermissionModeRisk("missing"); got != "" {
		t.Fatalf("PermissionModeRisk(missing) = %q, want empty", got)
	}
	en := h.In("en")
	if en.PermissionModeOptions[0].Label != "Bypass permissions" {
		t.Fatalf("英文模式标签 = %q", en.PermissionModeOptions[0].Label)
	}
	if en.PermissionModeOptions[0].Description != "Full access" {
		t.Fatalf("英文模式说明 = %q", en.PermissionModeOptions[0].Description)
	}
	if h.PermissionModeOptions[0].Label != "跳过权限" {
		t.Fatal("In 改了原对象")
	}
}

func TestHarnessInfoToolPermissionAndCompactScopeOptions(t *testing.T) {
	h := HarnessInfo{
		Name: HarnessAgy,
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
}

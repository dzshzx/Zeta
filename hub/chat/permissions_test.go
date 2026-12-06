package chat

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestPermissionModesForAllHarnesses(t *testing.T) {
	claudeModes := PermissionModesFor("claude")
	var claudeVals []string
	for _, m := range claudeModes {
		claudeVals = append(claudeVals, m.Value)
		if m.Label() == "" || m.Risk == "" {
			t.Errorf("Claude 权限模式 %s 缺少显示名称或风险等级", m.Value)
		}
	}
	if !slices.Contains(claudeVals, "dontAsk") {
		t.Fatalf("Claude 权限模式列表缺少 dontAsk：%v", claudeVals)
	}

	codexModes := PermissionModesFor("codex")
	wantCodex := []string{"read-only", "on-request", "full-auto", "danger-full-access"}
	var gotCodex []string
	for _, m := range codexModes {
		gotCodex = append(gotCodex, m.Value)
		if m.Label() == "" || m.Risk == "" {
			t.Errorf("Codex 权限模式 %s 缺少显示名称或风险等级", m.Value)
		}
	}
	if !slices.Equal(gotCodex, wantCodex) {
		t.Fatalf("Codex 权限模式 = %v，期望 %v", gotCodex, wantCodex)
	}

	// 旧版本核心仅下发 PermissionModes 字符串列表时回退可用
	legacy := PermissionModesForInfo(sessionproto.HarnessInfo{PermissionModes: []string{"default", "plan"}})
	if len(legacy) != 2 || legacy[0].Value != "default" || legacy[0].Label() != "default" {
		t.Fatalf("旧格式回退异常：%+v", legacy)
	}
}

func TestSettingsCommandsGatedByPermissionRules(t *testing.T) {
	if cmds := SettingsCommandsFor("claude"); len(cmds) != 2 || cmds[1].Name != PermissionsCommand {
		t.Fatalf("Claude 应提供 /permissions：%+v", cmds)
	}
	if cmds := SettingsCommandsFor("codex"); len(cmds) != 1 || cmds[0].Name != ConfigCommand {
		t.Fatalf("Codex 不应提供 /permissions：%+v", cmds)
	}
	if got := SettingsCommandFor("claude", "/permissions"); got != PermissionsCommand {
		t.Fatalf("Claude /permissions = %q", got)
	}
	if got := SettingsCommandFor("codex", "/permissions"); got != "" {
		t.Fatalf("Codex /permissions 不应被拦截，实际 %q", got)
	}
	if got := SettingsCommandFor("codex", "/config"); got != ConfigCommand {
		t.Fatalf("Codex /config = %q", got)
	}
}

func TestNormalizePermissionMode(t *testing.T) {
	if got := NormalizePermissionMode("manual"); got != "default" {
		t.Fatalf("NormalizePermissionMode(manual) = %q，期望 default", got)
	}
	for _, m := range []string{"default", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"} {
		if got := NormalizePermissionMode(m); got != m {
			t.Fatalf("NormalizePermissionMode(%q) = %q", m, got)
		}
	}
}

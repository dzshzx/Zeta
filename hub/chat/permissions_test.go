package chat

import (
	"slices"
	"testing"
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
	wantCodex := []string{"full-auto", "danger-full-access"}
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

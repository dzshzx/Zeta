package chat

import "testing"

func TestSettingsCommandsGatedByPermissionRules(t *testing.T) {
	if cmds := SettingsCommandsFor("agy"); len(cmds) != 2 || cmds[1].Name != PermissionsCommand {
		t.Fatalf("Antigravity 应提供 /permissions：%+v", cmds)
	}
	if cmds := SettingsCommandsFor("codex"); len(cmds) != 1 || cmds[0].Name != ConfigCommand {
		t.Fatalf("Codex 不应提供 /permissions：%+v", cmds)
	}
	if got := SettingsCommandFor("agy", "/permissions"); got != PermissionsCommand {
		t.Fatalf("Antigravity /permissions = %q", got)
	}
	if got := SettingsCommandFor("codex", "/permissions"); got != "" {
		t.Fatalf("Codex /permissions 不应被拦截，实际 %q", got)
	}
	if got := SettingsCommandFor("codex", "/config"); got != ConfigCommand {
		t.Fatalf("Codex /config = %q", got)
	}
}

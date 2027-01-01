package chat

import "testing"

func TestSettingsCommandsGatedByPermissionRules(t *testing.T) {
	if cmds := SettingsCommandsFor("agy"); len(cmds) != 3 || cmds[0].Name != ConfigCommand || cmds[1].Name != McpCommand || cmds[2].Name != PermissionsCommand {
		t.Fatalf("Antigravity 应提供 /config、/mcp、/permissions：%+v", cmds)
	}
	if cmds := SettingsCommandsFor("codex"); len(cmds) != 2 || cmds[0].Name != ConfigCommand || cmds[1].Name != McpCommand {
		t.Fatalf("Codex 应仅提供 /config 与 /mcp：%+v", cmds)
	}
	if got := SettingsCommandFor("agy", "/permissions"); got != PermissionsCommand {
		t.Fatalf("Antigravity /permissions = %q", got)
	}
	if got := SettingsCommandFor("agy", " /mcp "); got != McpCommand {
		t.Fatalf("Antigravity /mcp = %q", got)
	}
	if got := SettingsCommandFor("codex", "/permissions"); got != "" {
		t.Fatalf("Codex /permissions 不应被拦截，实际 %q", got)
	}
	if got := SettingsCommandFor("codex", "/mcp"); got != McpCommand {
		t.Fatalf("Codex /mcp = %q", got)
	}
	if got := SettingsCommandFor("codex", "/config"); got != ConfigCommand {
		t.Fatalf("Codex /config = %q", got)
	}
}

package claudecfg

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/testfs"
)

func TestClaudeHooksIsolationAndCRUD(t *testing.T) {
	home, c := newHost(t)
	project := filepath.Join(home, "proj")
	testfs.PinProjectRoot(t, project)
	agyHooks := filepath.Join(agyConfigDir(home), "hooks.json")
	write(t, agyHooks, `{"agy-only":{"SessionStart":[{"type":"command","command":"echo agy"}]}}`)
	write(t, filepath.Join(home, ".claude", "settings.json"), "{\n  \"theme\": \"dark\"\n}\n")

	view, err := c.ReadHooks(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Hooks) != 0 || view.UserPath != settingsPath(home) || view.ProjectPath != filepath.Join(project, ".claude", "settings.json") {
		t.Fatalf("claude ReadHooks should be isolated from agy: %+v", view)
	}

	// 新建 user 与 project 钩子（含 2.1.337 新增事件 WorktreeCreate）。
	view, err = c.SaveHook(project, AgyHookDraft{
		Scope:   "user",
		Event:   "PreToolUse",
		Matcher: "Bash",
		Command: "echo guard",
		Timeout: 15,
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err = c.SaveHook(project, AgyHookDraft{
		Scope:   "project",
		Event:   "WorktreeCreate",
		Command: "echo wt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Hooks) != 2 {
		t.Fatalf("want 2 hooks, got %+v", view.Hooks)
	}
	if view.Hooks[0].Name != "PreToolUse#1" || view.Hooks[0].Matcher != "Bash" || view.Hooks[0].Timeout != 15 || !view.Hooks[0].Enabled {
		t.Errorf("user hook: %+v", view.Hooks[0])
	}
	if view.Hooks[1].Scope != "project" || view.Hooks[1].Event != "WorktreeCreate" || view.Hooks[1].Name != "WorktreeCreate#1" {
		t.Errorf("project hook: %+v", view.Hooks[1])
	}

	view, err = c.SaveHook(project, AgyHookDraft{
		OriginalName: "PreToolUse#1",
		OriginalRev:  hookRevOf(view, "PreToolUse#1"),
		Scope:        "user",
		Event:        "PostToolUseFailure",
		Matcher:      "Edit",
		Command:      "echo fail",
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.Hooks[0].Name != "PostToolUseFailure#1" || view.Hooks[0].Command != "echo fail" {
		t.Fatalf("moved hook: %+v", view.Hooks[0])
	}

	if _, err := c.SetHookEnabled(project, "user", "PostToolUseFailure#1", false); err == nil {
		t.Error("per-hook toggle should fail for claude")
	}
	view, err = c.SetHookEnabled(project, "user", "*", false)
	if err != nil {
		t.Fatal(err)
	}
	if view.Hooks[0].Enabled {
		t.Errorf("expected user hook disabled via disableAllHooks: %+v", view.Hooks[0])
	}
	view, err = c.SetHookEnabled(project, "user", "*", true)
	if err != nil || !view.Hooks[0].Enabled {
		t.Fatalf("re-enable hooks: %+v err=%v", view.Hooks, err)
	}

	view, err = c.DeleteHook(project, "user", "PostToolUseFailure#1", hookRevOf(view, "PostToolUseFailure#1"))
	if err != nil || len(view.Hooks) != 1 {
		t.Fatalf("delete user hook: %+v err=%v", view.Hooks, err)
	}
	rawSettings := read(t, settingsPath(home))
	if !strings.Contains(rawSettings, `"theme": "dark"`) || strings.Contains(rawSettings, `"hooks"`) {
		t.Errorf("unexpected settings.json: %s", rawSettings)
	}
	if !strings.Contains(read(t, agyHooks), "agy-only") {
		t.Error("agy hooks.json was modified")
	}
	agyView, err := c.ForHarness("agy").ReadHooks(project)
	if err != nil || len(agyView.Hooks) != 1 || agyView.Hooks[0].Name != "agy-only" {
		t.Fatalf("agy ReadHooks: %+v err=%v", agyView, err)
	}
}

func TestClaudePluginIsolationAndCommands(t *testing.T) {
	dir := t.TempDir()
	claudeLog := filepath.Join(dir, "claude.log")
	agyLog := filepath.Join(dir, "agy.log")
	claudeBin := filepath.Join(dir, "claude")
	agyBin := filepath.Join(dir, "agy")
	write(t, claudeBin, `#!/bin/sh
printf '%s|%s\n' "$HOME" "$*" >> '`+claudeLog+`'
case "$2" in
list) echo '[{"id":"cc-plugin-diff@builtin","version":"1.0.0","scope":"user","enabled":true,"summary":"/diff command"}]' ;;
esac
if [ "$3" = bad ]; then echo 'plugin not found' >&2; exit 2; fi
`)
	write(t, agyBin, `#!/bin/sh
printf '%s|%s\n' "$HOME" "$*" >> '`+agyLog+`'
echo 'should not call agy' >&2
exit 9
`)
	if err := os.Chmod(claudeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(agyBin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_CLAUDE_BIN", claudeBin)
	t.Setenv("ZETA_AGY_BIN", agyBin)

	home := t.TempDir()
	s := New(home)
	ctx := context.Background()

	list, err := s.ListPlugins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []AgyPlugin{{Name: "cc-plugin-diff@builtin", Version: "1.0.0", Description: "/diff command", Enabled: true, Source: "builtin"}}
	if !slices.Equal(list, want) {
		t.Fatalf("ListPlugins = %+v, want %+v", list, want)
	}
	if _, err := s.SetPluginEnabled(ctx, "cc-plugin-diff@builtin", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InstallPlugin(ctx, "demo@market"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdatePlugin(ctx, "demo@market"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdatePlugin(ctx, "plain-plug"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UninstallPlugin(ctx, "demo@market"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UninstallPlugin(ctx, "bad"); err == nil || err.Error() != "plugin not found" {
		t.Fatalf("expected stderr error, got %v", err)
	}
	if exists(agyLog) {
		t.Fatalf("claude plugin operation leaked into agy CLI: %s", read(t, agyLog))
	}
	logText := read(t, claudeLog)
	for _, cmd := range []string{
		"plugin list --json",
		"plugin disable cc-plugin-diff@builtin",
		"plugin install demo@market",
		"plugin marketplace update market",
		"plugin update demo@market",
		"plugin update plain-plug",
		"plugin uninstall demo@market",
	} {
		if !strings.Contains(logText, home+"|"+cmd) {
			t.Errorf("missing call %q in:\n%s", cmd, logText)
		}
	}
}

func TestClaudePluginUpdateBuiltinOfflineAndArgGuard(t *testing.T) {
	orig := runClaudePluginCmd
	t.Cleanup(func() { runClaudePluginCmd = orig })

	var calls [][]string
	runClaudePluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, slices.Clone(args))
		if len(args) >= 3 && args[0] == "marketplace" && args[1] == "update" && args[2] == "offline" {
			return nil, rawError("network unreachable")
		}
		if len(args) > 0 && args[0] == "list" {
			return []byte(`[]`), nil
		}
		return []byte(`{}`), nil
	}
	s := New(t.TempDir())
	ctx := context.Background()

	if _, err := s.UpdatePlugin(ctx, "cc-plugin-diff@builtin"); err != nil {
		t.Fatalf("builtin 插件更新失败：%v", err)
	}
	for _, c := range calls {
		if len(c) > 0 && c[0] == "marketplace" {
			t.Fatalf("@builtin 不应调用 marketplace update，实际 %v", calls)
		}
	}

	calls = nil
	if _, err := s.UpdatePlugin(ctx, "demo@offline"); err != nil {
		t.Fatalf("marketplace update 失败时不应阻断 plugin update：%v", err)
	}
	if len(calls) < 2 || strings.Join(calls[0], " ") != "marketplace update offline" || strings.Join(calls[1], " ") != "update demo@offline" {
		t.Fatalf("离线市场回落调用序列不对：%v", calls)
	}

	for _, bad := range []string{"--help", "demo@-bad", "demo@", "demo@ bad"} {
		if _, err := s.UpdatePlugin(ctx, bad); err == nil {
			t.Fatalf("非法参数 %q 应被拒绝", bad)
		}
	}
}

func TestClaudeAutoModeAndExtraPermissions(t *testing.T) {
	home, c := newHost(t)
	path := settingsPath(home)
	write(t, path, "{\n  \"autoMode\": {\n    \"customKey\": true\n  },\n  \"permissions\": {\n    \"defaultMode\": \"auto\",\n    \"allow\": [\"Read\"]\n  }\n}\n")

	view, err := c.SetAutoModeView(PermissionsQuery{}, &AutoModeConfig{
		Allow:       []string{"allow git status", " allow git status "},
		Environment: []string{"trusted dev box"},
		HardDeny:    []string{"no rm -rf"},
		SoftDeny:    []string{"ask before push"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.AutoMode == nil ||
		!slices.Equal(view.AutoMode.Allow, []string{"allow git status"}) ||
		!slices.Equal(view.AutoMode.Environment, []string{"trusted dev box"}) ||
		!slices.Equal(view.AutoMode.HardDeny, []string{"no rm -rf"}) ||
		!slices.Equal(view.AutoMode.SoftDeny, []string{"ask before push"}) {
		t.Fatalf("autoMode = %+v", view.AutoMode)
	}

	if _, err := c.SetAdditionalDirectoriesView(PermissionsQuery{ExpectedVersion: "stale"}, []string{"/tmp/bad"}); err == nil {
		t.Error("stale ExpectedVersion accepted on SetAdditionalDirectoriesView")
	}
	view, err = c.SetAdditionalDirectoriesView(PermissionsQuery{ExpectedVersion: view.Version}, []string{"/opt/shared", " /opt/shared ", "/tmp/data"})
	if err != nil || !slices.Equal(view.AdditionalDirectories, []string{"/opt/shared", "/tmp/data"}) {
		t.Fatalf("additionalDirectories = %v, err=%v", view.AdditionalDirectories, err)
	}
	if view, err = c.SetDisableBypassPermissionsModeView(PermissionsQuery{ExpectedVersion: view.Version}, "disable"); err != nil || view.DisableBypassPermissionsMode != "disable" {
		t.Fatalf("disableBypassPermissionsMode = %q, err=%v", view.DisableBypassPermissionsMode, err)
	}
	if _, err := c.SetDisableBypassPermissionsModeView(PermissionsQuery{}, "invalid"); err == nil {
		t.Error("invalid disableBypassPermissionsMode accepted")
	}

	readView, err := c.ReadPermissionsView(PermissionsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if readView.Version != view.Version || readView.AutoMode == nil || len(readView.AutoMode.HardDeny) != 1 ||
		!slices.Equal(readView.AdditionalDirectories, []string{"/opt/shared", "/tmp/data"}) ||
		readView.DisableBypassPermissionsMode != "disable" {
		t.Fatalf("ReadPermissionsView = %+v", readView)
	}

	if view, err = c.SetAutoModeView(PermissionsQuery{ExpectedVersion: readView.Version}, nil); err != nil {
		t.Fatal(err)
	}
	if view, err = c.SetAdditionalDirectoriesView(PermissionsQuery{ExpectedVersion: view.Version}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = c.SetDisableBypassPermissionsModeView(PermissionsQuery{ExpectedVersion: view.Version}, ""); err != nil {
		t.Fatal(err)
	}
	raw := read(t, path)
	if !strings.Contains(raw, `"customKey": true`) || !strings.Contains(raw, `"defaultMode": "auto"`) {
		t.Errorf("lost existing keys:\n%s", raw)
	}
	if strings.Contains(raw, "additionalDirectories") || strings.Contains(raw, "disableBypassPermissionsMode") || strings.Contains(raw, "hard_deny") {
		t.Errorf("cleared keys still present:\n%s", raw)
	}
}

func TestMcpNotCheckedAndProjectDisabled(t *testing.T) {
	home, c := newHost(t)
	project := filepath.Join(home, "proj")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeJSON := map[string]any{
		"mcpServers": map[string]any{
			"user-disabled": map[string]any{"command": "echo", "args": []any{"hi"}},
			"user-active":   map[string]any{"command": "echo", "args": []any{"ok"}},
		},
		"projects": map[string]any{
			project: map[string]any{
				"disabledMcpServers":     []any{"user-disabled"},
				"disabledMcpjsonServers": []any{"proj-off", "proj-both"},
				"enabledMcpjsonServers":  []any{"proj-both"},
			},
		},
	}
	data, _ := json.Marshal(claudeJSON)
	write(t, filepath.Join(home, ".claude.json"), string(data))
	write(t, filepath.Join(project, ".mcp.json"), `{"mcpServers":{"proj-off":{"command":"echo","args":["1"]},"proj-both":{"command":"echo","args":["2"]}}}`)

	servers, err := c.McpServers(project)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]McpServer{}
	for _, s := range servers {
		byName[s.Name] = s
	}
	if !byName["user-disabled"].Disabled {
		t.Errorf("user-disabled should be disabled: %+v", byName["user-disabled"])
	}
	if byName["user-active"].Disabled {
		t.Errorf("user-active should be enabled: %+v", byName["user-active"])
	}
	if !byName["proj-off"].Disabled {
		t.Errorf("proj-off should be disabled: %+v", byName["proj-off"])
	}
	if byName["proj-both"].Disabled {
		t.Errorf("proj-both in enabledMcpjsonServers should not be disabled: %+v", byName["proj-both"])
	}

	// 解析 2.1.337 的 Not checked 状态行。
	entries := c.mcpEntries(project)
	out := "user-active: echo ok - - Not checked (folder not trusted; run `claude` here)\n"
	st := parseMcpStatus(out, entries)
	got := st.Servers[McpStatusKey("user", "user-active")]
	if got.State != "unchecked" {
		t.Fatalf("want state=unchecked, got %+v", got)
	}
}

func TestClaudeMemoryHierarchyRulesAndAutoDream(t *testing.T) {
	home, c := newHost(t)
	project := filepath.Join(home, "work", "demo")
	testfs.PinProjectRoot(t, project)
	write(t, filepath.Join(home, ".claude", "settings.json"), "{\n  \"autoDreamEnabled\": true\n}\n")
	write(t, filepath.Join(home, ".claude", "rules", "style.md"), "---\nname: 风格\n---\n")
	write(t, filepath.Join(project, "CLAUDE.md"), "# 项目指令\n")
	write(t, filepath.Join(project, ".claude", "CLAUDE.md"), "# 内部指令\n")
	write(t, filepath.Join(project, "CLAUDE.local.md"), "# 本地指令\n")
	write(t, filepath.Join(project, ".claude", "rules", "arch.md"), "---\nname: 架构\n---\n")

	m := c.Memory(project, "")
	if !m.AutoDream {
		t.Errorf("expected AutoDream=true: %+v", m)
	}
	if len(m.ProjectInstructions) != 3 {
		t.Fatalf("ProjectInstructions = %+v", m.ProjectInstructions)
	}
	for _, pi := range m.ProjectInstructions {
		if !pi.Exists {
			t.Errorf("expected project instruction to exist: %+v", pi)
		}
		doc, err := c.ReadDocument(pi.Path)
		if err != nil || !doc.Exists {
			t.Errorf("ReadDocument(%s): %v", pi.Path, err)
		}
		if err := c.DeleteMemory(pi.Path); err == nil {
			t.Errorf("project instruction %s should be protected from DeleteMemory", pi.Path)
		}
	}
	if len(m.UserRules) != 1 || m.UserRules[0].FileName != "style.md" {
		t.Fatalf("UserRules = %+v", m.UserRules)
	}
	if len(m.ProjectRules) != 1 || m.ProjectRules[0].FileName != "arch.md" {
		t.Fatalf("ProjectRules = %+v", m.ProjectRules)
	}
	newRule := filepath.Join(project, ".claude", "rules", "extra.md")
	if _, err := c.WriteDocument(newRule, "新规则\n", "", false); err != nil {
		t.Fatalf("WriteDocument project rule: %v", err)
	}
	if err := c.DeleteMemory(newRule); err != nil {
		t.Fatalf("DeleteMemory project rule: %v", err)
	}
	if err := c.SetAutoDream(false); err != nil {
		t.Fatal(err)
	}
	if c.Memory(project, "").AutoDream {
		t.Error("expected AutoDream=false after SetAutoDream(false)")
	}
	if err := c.ForHarness("agy").SetAutoDream(true); err == nil {
		t.Error("agy SetAutoDream should fail")
	}
}

func TestClaudeProjectSkillsAgentsAndCommands(t *testing.T) {
	home, c := newHost(t)
	project := filepath.Join(home, "repo")
	testfs.PinProjectRoot(t, project)
	write(t, filepath.Join(home, ".claude", "commands", "review.md"), "---\ndescription: 代码审查\n---\n检查改动\n")
	write(t, filepath.Join(project, ".claude", "commands", "ops", "deploy.md"), "---\ndescription: 部署\n---\n执行部署\n")
	write(t, filepath.Join(project, ".claude", "skills", "local-skill", "SKILL.md"), "---\nname: Local Skill\ndescription: 项目技能\n---\n")
	write(t, filepath.Join(home, ".claude", "agents", "shared.md"), "---\nname: shared\ndescription: 用户级\n---\n")
	write(t, filepath.Join(project, ".claude", "agents", "shared.md"), "---\nname: shared\ndescription: 项目级同名\n---\n")
	write(t, filepath.Join(project, ".claude", "agents", "proj-agent.md"), "---\nname: proj-agent\ndescription: 项目代理\n---\n")

	sk := c.SkillsIn(project)
	if len(sk.Project) != 1 || sk.Project[0].Name != "local-skill" || sk.Project[0].Title != "Local Skill" {
		t.Fatalf("project skills = %+v", sk.Project)
	}
	if len(sk.Commands) != 2 {
		t.Fatalf("commands = %+v", sk.Commands)
	}
	if sk.Commands[0].Name != "ops:deploy" || sk.Commands[0].Scope != "project" || sk.Commands[1].Name != "review" || sk.Commands[1].Scope != "user" {
		t.Errorf("commands = %+v", sk.Commands)
	}

	agents := c.AgentsIn(project)
	if len(agents) != 2 {
		t.Fatalf("agents = %+v", agents)
	}
	if agents[0].Name != "shared" || agents[0].Scope != "user" || agents[0].ReadOnly {
		t.Errorf("user agent = %+v", agents[0])
	}
	if agents[1].Name != "proj-agent" || agents[1].Scope != "project" || !agents[1].ReadOnly || agents[1].File != ".claude/agents/proj-agent.md" {
		t.Errorf("project agent = %+v", agents[1])
	}
}

func TestDefaultsAutoCompactEnabled(t *testing.T) {
	home, c := newHost(t)
	ctx := context.Background()
	d, err := c.Defaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d.AutoCompactEnabled != nil {
		t.Fatalf("expected nil AutoCompactEnabled when unset, got %v", *d.AutoCompactEnabled)
	}
	d, err = c.SetAutoCompactEnabled(ctx, false)
	if err != nil || d.AutoCompactEnabled == nil || *d.AutoCompactEnabled {
		t.Fatalf("SetAutoCompactEnabled(false) = %+v, err=%v", d, err)
	}
	if !strings.Contains(read(t, settingsPath(home)), `"autoCompactEnabled": false`) {
		t.Errorf("settings.json missing autoCompactEnabled: %s", read(t, settingsPath(home)))
	}
	d, err = c.SetAutoCompactEnabled(ctx, true)
	if err != nil || d.AutoCompactEnabled == nil || !*d.AutoCompactEnabled {
		t.Fatalf("SetAutoCompactEnabled(true) = %+v, err=%v", d, err)
	}
	if _, err := c.ForHarness("agy").SetAutoCompactEnabled(ctx, false); err == nil {
		t.Error("agy SetAutoCompactEnabled should fail")
	}
}

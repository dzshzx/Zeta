package claudecfg

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	toml "github.com/pelletier/go-toml/v2"
)

func TestCodexDefaultsAndPreserveUnknownFields(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	initial := `model = "gpt-5.3-codex"
model_reasoning_effort = "high"
approval_policy = "on-request"
sandbox_mode = "workspace-write"
service_tier = "fast"
project_doc_fallback_filenames = ["CLAUDE.md"]

[projects."/work/demo"]
trust_level = "trusted"

[plugins."my-plugin@market"]
enabled = true

[[hooks.SessionStart]]
command = "echo hi"
`
	write(t, cfgPath, initial)

	st := New(home).ForHarness("codex")
	ctx := context.Background()

	got, err := st.Defaults(ctx)
	if err != nil {
		t.Fatalf("Defaults: %v", err)
	}
	if got.Model != "gpt-5.3-codex" || got.Effort != "high" ||
		got.ApprovalPolicy != "on-request" || got.SandboxMode != "workspace-write" || got.PermissionMode != "on-request" {
		t.Fatalf("Defaults mismatch: %+v", got)
	}

	got, err = st.SetDefaultModel(ctx, "gpt-5.4")
	if err != nil {
		t.Fatalf("SetDefaultModel: %v", err)
	}
	if got.Model != "gpt-5.4" {
		t.Fatalf("Model=%q, want gpt-5.4", got.Model)
	}

	got, err = st.SetDefaultEffort(ctx, "", "xhigh")
	if err != nil {
		t.Fatalf("SetDefaultEffort: %v", err)
	}
	if got.Effort != "xhigh" {
		t.Fatalf("Effort=%q, want xhigh", got.Effort)
	}

	assertCodexOrthogonalDefaults(t, ctx, st)

	for _, tc := range []struct {
		mode     string
		wantMode string
		approval string
		sandbox  string
	}{
		{"read-only", "read-only", "on-request", "read-only"},
		{"on-request", "on-request", "on-request", "workspace-write"},
		{"full-auto", "full-auto", "never", "workspace-write"},
		{"danger-full-access", "danger-full-access", "never", "danger-full-access"},
		// 旧别名向后兼容
		{"default", "on-request", "on-request", "workspace-write"},
		{"plan", "read-only", "on-request", "read-only"},
		{"auto", "full-auto", "never", "workspace-write"},
		{"bypassPermissions", "danger-full-access", "never", "danger-full-access"},
		{"", "", "", ""},
	} {
		d, err := st.SetDefaultPermissionMode(ctx, tc.mode)
		if err != nil {
			t.Fatalf("SetDefaultPermissionMode(%q): %v", tc.mode, err)
		}
		if d.PermissionMode != tc.wantMode || d.ApprovalPolicy != tc.approval || d.SandboxMode != tc.sandbox {
			t.Fatalf("mode %q -> %+v, want (%q, %q, %q)", tc.mode, d, tc.wantMode, tc.approval, tc.sandbox)
		}
		rawBytes, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if gotFromHelper := CodexDefaultModeFromConfig(rawBytes); gotFromHelper != tc.wantMode {
			t.Fatalf("CodexDefaultModeFromConfig(%q) = %q, want %q", tc.mode, gotFromHelper, tc.wantMode)
		}
		var doc map[string]any
		if err := toml.Unmarshal(rawBytes, &doc); err != nil {
			t.Fatalf("config.toml invalid after mode %q: %v", tc.mode, err)
		}
		gotApproval, _ := doc["approval_policy"].(string)
		gotSandbox, _ := doc["sandbox_mode"].(string)
		if gotApproval != tc.approval || gotSandbox != tc.sandbox {
			t.Fatalf("mode %q wrote (%q, %q), want (%q, %q)", tc.mode, gotApproval, gotSandbox, tc.approval, tc.sandbox)
		}
		assertCodexUnknownFieldsPreserved(t, doc)
	}

	// 清除 model 和 effort
	if _, err := st.SetDefaultModel(ctx, ""); err != nil {
		t.Fatalf("clear model: %v", err)
	}
	if _, err := st.SetDefaultEffort(ctx, "", ""); err != nil {
		t.Fatalf("clear effort: %v", err)
	}
	d, err := st.Defaults(ctx)
	if err != nil {
		t.Fatalf("Defaults after clear: %v", err)
	}
	if d.Model != "" || d.Effort != "" || d.PermissionMode != "" {
		t.Fatalf("expected cleared defaults, got %+v", d)
	}
}

func TestCodexCompactWindow(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, "model = \"gpt-5.4\"\nmodel_context_window = 50000\nmodel_auto_compact_token_limit = 360000\n")

	st := New(home).ForHarness("codex")
	ctx := context.Background()

	// 小于 MinCompactWindow 的值视为未设
	d, err := st.Defaults(ctx)
	if err != nil {
		t.Fatalf("Defaults: %v", err)
	}
	if d.CompactWindow != 0 {
		t.Fatalf("CompactWindow = %d, want 0", d.CompactWindow)
	}

	// 小于下限时拒绝写入
	if _, err := st.SetCompactWindow(ctx, MinCompactWindow-1); err == nil {
		t.Fatal("SetCompactWindow(<MinCompactWindow) 应失败")
	}

	// 写入后以 TOML 整数存进 model_context_window，不写 Claude 的 autoCompactWindow，并保留其他字段
	d, err = st.SetCompactWindow(ctx, 400_000)
	if err != nil || d.CompactWindow != 400_000 {
		t.Fatalf("SetCompactWindow(400000) = %+v, err=%v", d, err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := toml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("config.toml invalid: %v\n%s", err, raw)
	}
	if got, ok := doc["model_context_window"].(int64); !ok || got != 400_000 {
		t.Fatalf("model_context_window = %#v, want int64(400000)", doc["model_context_window"])
	}
	if _, exists := doc["autoCompactWindow"]; exists {
		t.Fatalf("不应向 config.toml 写入 autoCompactWindow：%s", raw)
	}
	if got, ok := doc["model_auto_compact_token_limit"].(int64); !ok || got != 360_000 {
		t.Fatalf("model_auto_compact_token_limit 丢失：%#v", doc["model_auto_compact_token_limit"])
	}

	// 设为 0 删除 model_context_window，恢复模型默认窗口
	d, err = st.SetCompactWindow(ctx, 0)
	if err != nil || d.CompactWindow != 0 {
		t.Fatalf("SetCompactWindow(0) = %+v, err=%v", d, err)
	}
	raw, err = os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	doc = nil
	if err := toml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("config.toml invalid after clear: %v", err)
	}
	if _, exists := doc["model_context_window"]; exists {
		t.Fatalf("清除后不应残留 model_context_window：%s", raw)
	}
	if doc["model"] != "gpt-5.4" {
		t.Fatalf("清除后 model 丢失：%#v", doc)
	}
}

func assertCodexOrthogonalDefaults(t *testing.T, ctx context.Context, st *Store) {
	t.Helper()
	got, err := st.SetDefaultApprovalPolicy(ctx, "untrusted")
	if err != nil || got.ApprovalPolicy != "untrusted" || got.SandboxMode != "workspace-write" {
		t.Fatalf("SetDefaultApprovalPolicy(untrusted) = %+v, err=%v", got, err)
	}
	got, err = st.SetDefaultSandboxMode(ctx, "read-only")
	if err != nil || got.ApprovalPolicy != "untrusted" || got.SandboxMode != "read-only" || got.PermissionMode != "read-only" {
		t.Fatalf("SetDefaultSandboxMode(read-only) = %+v, err=%v", got, err)
	}
	if _, err := st.SetDefaultApprovalPolicy(ctx, "bogus"); err == nil {
		t.Fatal("SetDefaultApprovalPolicy(bogus) 应失败")
	}
	if _, err := st.SetDefaultSandboxMode(ctx, "bogus"); err == nil {
		t.Fatal("SetDefaultSandboxMode(bogus) 应失败")
	}
	for _, h := range []string{"claude", "agy"} {
		other := New(t.TempDir()).ForHarness(h)
		if _, err := other.SetDefaultApprovalPolicy(ctx, "on-request"); err == nil {
			t.Fatalf("%s SetDefaultApprovalPolicy 应失败", h)
		}
		if _, err := other.SetDefaultSandboxMode(ctx, "workspace-write"); err == nil {
			t.Fatalf("%s SetDefaultSandboxMode 应失败", h)
		}
	}
}

func assertCodexUnknownFieldsPreserved(t *testing.T, doc map[string]any) {
	t.Helper()
	if doc["service_tier"] != "fast" {
		t.Fatalf("lost unknown field service_tier: %#v", doc)
	}
	projects, _ := doc["projects"].(map[string]any)
	demo, _ := projects["/work/demo"].(map[string]any)
	if demo["trust_level"] != "trusted" {
		t.Fatalf("lost unknown table [projects.\"/work/demo\"]: %#v", doc)
	}
	plugins, _ := doc["plugins"].(map[string]any)
	pl, _ := plugins["my-plugin@market"].(map[string]any)
	if pl["enabled"] != true {
		t.Fatalf("lost unknown table [plugins]: %#v", doc)
	}
	hooks, _ := doc["hooks"].(map[string]any)
	ss, _ := hooks["SessionStart"].([]any)
	if len(ss) != 1 {
		t.Fatalf("lost unknown array table [[hooks.SessionStart]]: %#v", doc)
	}
}

func TestCodexMcpLifecycle(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, `model = "gpt-5.4"

[mcp_servers.local_tool]
command = "/usr/bin/tool"
args = ["--flag", "val"]
enabled = true

[mcp_servers.local_tool.env]
FOO = "bar"

[mcp_servers.remote_api]
url = "https://mcp.example.com/sse"

[mcp_servers.remote_api.http_headers]
Authorization = "Bearer initial-secret-token"
X-Custom = "1"
`)

	st := New(home).ForHarness("codex")
	ctx := context.Background()

	list, err := st.McpServers(home)
	if err != nil {
		t.Fatalf("McpServers: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("McpServers len=%d, want 2: %+v", len(list), list)
	}
	var foundLocal, foundRemote *McpServer
	for i := range list {
		switch list[i].Name {
		case "local_tool":
			foundLocal = &list[i]
		case "remote_api":
			foundRemote = &list[i]
		}
	}
	if foundLocal == nil || foundLocal.Type != "stdio" || foundLocal.Command != "/usr/bin/tool" {
		t.Fatalf("local_tool mismatch: %+v", foundLocal)
	}
	if foundRemote == nil || foundRemote.Type != "http" || !foundRemote.Bearer {
		t.Fatalf("remote_api mismatch: %+v", foundRemote)
	}

	// 新增一个 http MCP 和一个 stdio MCP
	if err := st.AddHTTPServer(ctx, "docs", "http", "https://docs.example.com/mcp", "tok-1234567890"); err != nil {
		t.Fatalf("AddHTTPServer: %v", err)
	}
	if err := st.AddStdioServer(ctx, "helper_cmd", "/usr/bin/env", []string{"foo"}, map[string]string{"A": "1"}); err != nil {
		t.Fatalf("AddStdioServer: %v", err)
	}

	// 更新 token
	if err := st.SetMcpToken(ctx, "user", "docs", home, "tok-updated-9999"); err != nil {
		t.Fatalf("SetMcpToken: %v", err)
	}
	// stdio 不允许设 token
	if err := st.SetMcpToken(ctx, "user", "local_tool", home, "nope"); err == nil {
		t.Fatalf("expected error setting token on stdio server")
	}

	// 核对写入的 TOML 使用了 http_headers 且保留了 model
	raw := read(t, cfgPath)
	if !strings.Contains(raw, `model = 'gpt-5.4'`) && !strings.Contains(raw, `model = "gpt-5.4"`) {
		t.Fatalf("model lost after MCP edits:\n%s", raw)
	}
	if !strings.Contains(raw, "http_headers") || !strings.Contains(raw, "Bearer tok-updated-9999") {
		t.Fatalf("expected http_headers with updated token:\n%s", raw)
	}

	// 删除
	if err := st.RemoveMcp(ctx, "user", "docs", home); err != nil {
		t.Fatalf("RemoveMcp docs: %v", err)
	}
	if err := st.RemoveMcp(ctx, "user", "helper_cmd", home); err != nil {
		t.Fatalf("RemoveMcp helper_cmd: %v", err)
	}
	afterList, err := st.McpServers(home)
	if err != nil {
		t.Fatalf("McpServers after remove: %v", err)
	}
	if len(afterList) != 2 {
		t.Fatalf("expected 2 servers after remove, got %d", len(afterList))
	}

	// 状态解析
	entries, err := st.scanCodexMcp(home)
	if err != nil {
		t.Fatalf("scanCodexMcp: %v", err)
	}
	parsed := parseCodexMcpList("Name  Command  Status\nlocal_tool /usr/bin/tool enabled\nremote_api https://... auth_required\n", entries)
	if parsed.Servers[McpStatusKey("user", "local_tool")].State != "connected" {
		t.Fatalf("local_tool state=%+v", parsed.Servers)
	}
	if parsed.Servers[McpStatusKey("user", "remote_api")].State != "auth" {
		t.Fatalf("remote_api state=%+v", parsed.Servers)
	}
}

func TestCodexMemoryRulesAndSkills(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(home, "repo")
	if err := os.MkdirAll(filepath.Join(ws, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".codex", "AGENTS.md"), "# Global Codex Rules\n")
	write(t, filepath.Join(home, ".codex", "rules", "default.rules"), "allow(git status)\n")
	write(t, filepath.Join(home, ".codex", "rules", "notes.md"), "# Extra Rule\n")
	write(t, filepath.Join(ws, "AGENTS.md"), "# Repo Rules\n")

	st := New(home).ForHarness("codex")
	mem := st.Memory(ws, "global")
	if !mem.Instructions.Exists || mem.Instructions.Path != filepath.Join(home, ".codex", "AGENTS.md") {
		t.Fatalf("Instructions=%+v", mem.Instructions)
	}
	if len(mem.Files) != 2 {
		t.Fatalf("expected 2 global rule files (.rules + .md), got %+v", mem.Files)
	}

	wsMem := st.Memory(ws, ws)
	if wsMem.Index == nil || !wsMem.Index.Exists || wsMem.Index.Path != filepath.Join(ws, "AGENTS.md") {
		t.Fatalf("workspace Index=%+v", wsMem.Index)
	}

	// 校验可编辑路径
	for _, okPath := range []string{
		filepath.Join(home, ".codex", "AGENTS.md"),
		filepath.Join(home, ".codex", "rules", "default.rules"),
		filepath.Join(home, ".codex", "rules", "extra.md"),
		filepath.Join(ws, "AGENTS.md"),
	} {
		if err := st.checkCodexEditable(okPath); err != nil {
			t.Errorf("expected editable %s, got %v", okPath, err)
		}
	}
	for _, badPath := range []string{
		filepath.Join(home, ".codex", "auth.json"),
		filepath.Join(home, ".codex", "config.toml"),
		filepath.Join(home, "random.txt"),
	} {
		if err := st.checkCodexEditable(badPath); err == nil {
			t.Errorf("expected non-editable %s", badPath)
		}
	}

	// Skills
	write(t, filepath.Join(home, ".codex", "skills", "my-skill", "SKILL.md"), "---\nname: my-skill\ndescription: user skill\n---\nbody\n")
	write(t, filepath.Join(home, ".codex", "skills", ".system", "sys-skill", "SKILL.md"), "---\nname: sys-skill\ndescription: builtin\n---\nbody\n")
	write(t, filepath.Join(ws, ".agents", "skills", "ws-skill", "SKILL.md"), "---\nname: ws-skill\ndescription: workspace\n---\nbody\n")

	skills := st.SkillsIn(ws)
	if len(skills.User) != 1 || skills.User[0].Name != "my-skill" {
		t.Fatalf("User skills=%+v", skills.User)
	}
	if len(skills.Synced) != 2 {
		t.Fatalf("Synced skills=%+v", skills.Synced)
	}
}

func TestCodexModelsCacheCatalog(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".codex", "models_cache.json"), `{
  "models": [
    {
      "slug": "gpt-6.2-sol",
      "display_name": "GPT-6.2-Sol",
      "visibility": "list",
      "supported_reasoning_levels": [{"effort": "low"}, {"effort": "medium"}, {"effort": "high"}, {"effort": "xhigh"}]
    },
    {
      "slug": "gpt-reserve",
      "display_name": "GPT-Reserve",
      "visibility": "hide",
      "supported_reasoning_levels": ["medium", "high"]
    },
    {
      "slug": "gpt-5.3-codex",
      "display_name": "GPT-5.3 Codex",
      "supported_reasoning_levels": ["medium", "high"]
    },
    {
      "slug": "codex-auto-review",
      "display_name": "Codex Auto Review",
      "visibility": "hide",
      "supported_reasoning_levels": ["high"]
    },
    {
      "slug": "gpt-internal-none",
      "display_name": "GPT Internal",
      "visibility": "none",
      "supported_reasoning_levels": ["high"]
    }
  ]
}`)
	st := New(home).ForHarness("codex")
	cat, err := st.ModelCatalog(context.Background())
	if err != nil {
		t.Fatalf("ModelCatalog: %v", err)
	}
	if len(cat.Models) != 2 || cat.Models[0].ID != "gpt-6.2-sol" || len(cat.Models[0].SupportedEffortLevels) != 4 || cat.Models[1].ID != "gpt-5.3-codex" {
		t.Fatalf("ModelCatalog=%+v", cat)
	}
}

func TestCodexRefusesToolPermissionTableAndUsesCodexErrorWording(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	initial := "model = \"gpt-5.4\"\napproval_policy = \"on-request\"\nsandbox_mode = \"workspace-write\"\n"
	write(t, cfgPath, initial)

	st := New(home).ForHarness("codex")
	ctx := context.Background()

	assertCodexUnsupported := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s 应拒绝执行", what)
		}
		if !strings.Contains(err.Error(), "Codex") || strings.Contains(err.Error(), "Antigravity") {
			t.Fatalf("%s 报错应指明 Codex 且不含 Antigravity，实际为：%v", what, err)
		}
	}

	_, err := st.Permissions()
	assertCodexUnsupported("Permissions", err)
	_, err = st.SetToolPermission("exec_command", Allow)
	assertCodexUnsupported("SetToolPermission", err)
	_, err = st.AddPermissionRule(Rule{Allow, "exec_command(git status)"})
	assertCodexUnsupported("AddPermissionRule", err)
	_, err = st.RemovePermissionRule(Rule{Allow, "exec_command(git status)"})
	assertCodexUnsupported("RemovePermissionRule", err)
	_, err = st.ReplacePermissionRule(Rule{Allow, "a"}, Rule{Deny, "b"})
	assertCodexUnsupported("ReplacePermissionRule", err)
	_, err = st.SetGroupPermission(PermissionGroup{Tools: []string{"exec_command"}}, true)
	assertCodexUnsupported("SetGroupPermission", err)
	_, err = st.AutoMode()
	assertCodexUnsupported("AutoMode", err)
	_, err = st.SetAutoMode(&AutoModeConfig{Allow: []string{"ok"}})
	assertCodexUnsupported("SetAutoMode", err)
	_, err = st.AdditionalDirectories()
	assertCodexUnsupported("AdditionalDirectories", err)
	_, err = st.SetAdditionalDirectories([]string{"/tmp"})
	assertCodexUnsupported("SetAdditionalDirectories", err)
	_, err = st.DisableBypassPermissionsMode()
	assertCodexUnsupported("DisableBypassPermissionsMode", err)
	_, err = st.SetDisableBypassPermissionsMode("disable")
	assertCodexUnsupported("SetDisableBypassPermissionsMode", err)
	_, err = st.SetDefaultPermissionMode(ctx, "unknown-mode")
	assertCodexUnsupported("SetDefaultPermissionMode(unknown)", err)

	view := st.PermissionsView(nil, home, "gh", []string{"list"})
	if len(view.Builtin) != 0 || len(view.Rules) != 0 || len(view.Servers) != 0 || view.Focus != nil {
		t.Fatalf("Codex PermissionsView 应为空视图：%+v", view)
	}

	got := read(t, cfgPath)
	if got != initial || strings.Contains(got, "[permissions]") || strings.Contains(got, "[autoMode]") {
		t.Fatalf("Codex config.toml 不应被写入非原生权限表：\n%s", got)
	}
}

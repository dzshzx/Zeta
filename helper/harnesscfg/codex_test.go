package harnesscfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/testfs"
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

	st := mustHarness(New(home), "codex")
	ctx := context.Background()

	got, err := st.Defaults(ctx)
	if err != nil {
		t.Fatalf("Defaults: %v", err)
	}
	// 早先设置页的「按需询问」开着沙箱，不能读成完全放行
	if got.Model != "gpt-5.3-codex" || got.Effort != "high" || got.PermissionMode != "config" {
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

	assertCodexPermissionFields(t, ctx, st, cfgPath)

	var doc map[string]any
	rawBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := toml.Unmarshal(rawBytes, &doc); err != nil {
		t.Fatalf("config.toml invalid: %v", err)
	}
	assertCodexUnknownFieldsPreserved(t, doc)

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
	if d.Model != "" || d.Effort != "" || d.PermissionMode != "config" {
		t.Fatalf("expected cleared defaults, got %+v", d)
	}
}

func TestCodexCompactWindow(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, "model = \"gpt-5.4\"\nmodel_context_window = 50000\nmodel_auto_compact_token_limit = 360000\n")

	st := mustHarness(New(home), "codex")
	ctx := context.Background()

	d, err := st.Defaults(ctx)
	if err != nil {
		t.Fatalf("Defaults: %v", err)
	}
	if d.CompactWindow != 0 {
		t.Fatalf("CompactWindow = %d, want 0", d.CompactWindow)
	}

	if _, err := st.SetCompactWindow(ctx, MinCompactWindow-1); err == nil {
		t.Fatal("SetCompactWindow(<MinCompactWindow) 应失败")
	}

	// 写入后以 TOML 整数存进 model_context_window，不写 autoCompactWindow，并保留其他字段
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

// assertCodexPermissionFields：审批策略、审批方、沙箱逐项写进 config.toml，有 default_permissions 时跟着沙箱改。
func assertCodexPermissionFields(t *testing.T, ctx context.Context, st *Store, cfgPath string) {
	t.Helper()
	for _, tc := range []struct{ key, value string }{
		{"approval_policy", "never"},
		{"approval_policy", "on-request"},
		{"approvals_reviewer", "auto_review"},
		{"sandbox_mode", "workspace-write"},
		{"sandbox_mode", "danger-full-access"},
	} {
		d, err := st.SetPermissionField(ctx, tc.key, tc.value)
		if err != nil || d.PermissionFields[tc.key] != tc.value {
			t.Fatalf("SetPermissionField(%q, %q) = %+v, err=%v", tc.key, tc.value, d, err)
		}
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := toml.Unmarshal(raw, &doc); err != nil || doc[tc.key] != tc.value {
			t.Fatalf("写完的配置 = %v, err=%v", doc, err)
		}
	}
	for _, bad := range [][2]string{{"approval_policy", "bogus"}, {"model", "x"}} {
		if _, err := st.SetPermissionField(ctx, bad[0], bad[1]); err == nil {
			t.Fatalf("SetPermissionField(%v) 应失败", bad)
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

	st := mustHarness(New(home), "codex")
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

	if err := st.AddHTTPServer(ctx, "docs", "http", "https://docs.example.com/mcp", "tok-1234567890"); err != nil {
		t.Fatalf("AddHTTPServer: %v", err)
	}
	if err := st.AddStdioServer(ctx, "helper_cmd", "/usr/bin/env", []string{"foo"}, map[string]string{"A": "1"}); err != nil {
		t.Fatalf("AddStdioServer: %v", err)
	}

	if err := st.SetMcpToken(ctx, "user", "docs", home, "tok-updated-9999"); err != nil {
		t.Fatalf("SetMcpToken: %v", err)
	}
	if err := st.SetMcpToken(ctx, "user", "local_tool", home, "nope"); err == nil {
		t.Fatalf("expected error setting token on stdio server")
	}

	raw := read(t, cfgPath)
	if !strings.Contains(raw, `model = 'gpt-5.4'`) && !strings.Contains(raw, `model = "gpt-5.4"`) {
		t.Fatalf("model lost after MCP edits:\n%s", raw)
	}
	if !strings.Contains(raw, "http_headers") || !strings.Contains(raw, "Bearer tok-updated-9999") {
		t.Fatalf("expected http_headers with updated token:\n%s", raw)
	}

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
	testfs.PinProjectRoot(t, ws)
	write(t, filepath.Join(home, ".codex", "AGENTS.md"), "# Global Codex Rules\n")
	write(t, filepath.Join(home, ".codex", "rules", "default.rules"), "allow(git status)\n")
	write(t, filepath.Join(home, ".codex", "rules", "notes.md"), "# Extra Rule\n")
	write(t, filepath.Join(ws, "AGENTS.md"), "# Repo Rules\n")

	st := mustHarness(New(home), "codex")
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

// 默认速度写 config.toml 的 service_tier：Codex 的旧写法 fast 读作 priority；选标准时明写 default，不靠删键。
func TestCodexDefaultSpeed(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, "model = \"gpt-6.2-sol\"\nservice_tier = \"fast\"\n")
	st := mustHarness(New(home), "codex")
	ctx := context.Background()
	d, err := st.Defaults(ctx)
	if err != nil || d.Speed != "priority" {
		t.Fatalf("Speed=%q err=%v", d.Speed, err)
	}
	for _, v := range []string{"ultrafast", "default", "priority"} {
		d, err := st.SetDefaultSpeed(ctx, v)
		if err != nil || d.Speed != v || d.Model != "gpt-6.2-sol" {
			t.Fatalf("设成 %s：%+v err=%v", v, d, err)
		}
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if got := CodexDefaultSpeedFromConfig(raw); got != v || !strings.Contains(string(raw), "service_tier") {
			t.Fatalf("设成 %s 后读出 %q，文件：%s", v, got, raw)
		}
	}
	if _, err := st.SetDefaultSpeed(ctx, "warp"); err == nil {
		t.Fatal("认不出的速度档应报错")
	}
	if _, err := mustHarness(New(home), "agy").SetDefaultSpeed(ctx, "priority"); err == nil {
		t.Fatal("Antigravity 没有默认速度，应报错")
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
      "service_tiers": [{"id": "ultrafast", "name": "Ultrafast"}, {"id": "priority", "name": "Fast"}],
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
	st := mustHarness(New(home), "codex")
	cat, err := st.ModelCatalog(context.Background())
	if err != nil {
		t.Fatalf("ModelCatalog: %v", err)
	}
	if len(cat.Models) != 2 || cat.Models[0].ID != "gpt-6.2-sol" || len(cat.Models[0].SupportedEffortLevels) != 4 || cat.Models[1].ID != "gpt-5.3-codex" {
		t.Fatalf("ModelCatalog=%+v", cat)
	}
	if got := cat.Models[0].SpeedTiers; !slices.Equal(got, []string{"priority", "ultrafast"}) || len(cat.Models[1].SpeedTiers) != 0 {
		t.Fatalf("速度档：%v、%v", got, cat.Models[1].SpeedTiers)
	}
}

func TestCodexModelsCachePrefersIsDefault(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{
			name: "snake_case_is_default",
			body: `{"models":[
				{"slug":"gpt-hidden","visibility":"hide","priority":0,"is_default":true},
				{"slug":"gpt-first","visibility":"list","priority":1},
				{"slug":"gpt-second","visibility":"list","priority":2,"is_default":true}
			]}`,
			want: "gpt-second",
		},
		{
			name: "camel_case_isDefault",
			body: `{"models":[
				{"slug":"gpt-first","visibility":"list","priority":1},
				{"slug":"gpt-camel","visibility":"list","priority":2,"isDefault":true}
			]}`,
			want: "gpt-camel",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			write(t, filepath.Join(home, ".codex", "models_cache.json"), tc.body)
			st := mustHarness(New(home), "codex")
			cat, err := st.ModelCatalog(context.Background())
			if err != nil {
				t.Fatalf("ModelCatalog: %v", err)
			}
			if cat.Model != tc.want {
				t.Fatalf("cat.Model = %q, want %q", cat.Model, tc.want)
			}
		})
	}
}

func TestCodexRefusesToolPermissionTableAndUsesCodexErrorWording(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	initial := "model = \"gpt-5.4\"\napproval_policy = \"on-request\"\nsandbox_mode = \"workspace-write\"\n"
	write(t, cfgPath, initial)

	st := mustHarness(New(home), "codex")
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
	view, err := st.ReadPermissionsView(PermissionsQuery{Cwd: home, Server: "gh", Tools: []string{"list"}})
	assertCodexUnsupported("ReadPermissionsView", err)
	if len(view.Builtin) != 0 || len(view.Rules) != 0 || len(view.Servers) != 0 || view.Focus != nil {
		t.Fatalf("Codex ReadPermissionsView 拒绝时应返回空视图：%+v", view)
	}
	_, err = st.SetToolPermissionView(PermissionsQuery{}, "exec_command", Allow)
	assertCodexUnsupported("SetToolPermissionView", err)
	_, err = st.AddPermissionRuleView(PermissionsQuery{}, Rule{Allow, "exec_command(git status)"})
	assertCodexUnsupported("AddPermissionRuleView", err)
	_, err = st.RemovePermissionRuleView(PermissionsQuery{}, Rule{Allow, "exec_command(git status)"})
	assertCodexUnsupported("RemovePermissionRuleView", err)
	_, err = st.ReplacePermissionRuleView(PermissionsQuery{}, Rule{Allow, "a"}, Rule{Deny, "b"})
	assertCodexUnsupported("ReplacePermissionRuleView", err)
	_, err = st.SetGroupPermissionView(PermissionsQuery{}, PermissionGroup{Tools: []string{"exec_command"}}, true)
	assertCodexUnsupported("SetGroupPermissionView", err)
	_, err = st.SetDefaultPermissionMode(ctx, "unknown-mode")
	assertCodexUnsupported("SetDefaultPermissionMode(unknown)", err)

	got := read(t, cfgPath)
	if got != initial || strings.Contains(got, "[permissions]") || strings.Contains(got, "[autoMode]") {
		t.Fatalf("Codex config.toml 不应被写入非原生权限表：\n%s", got)
	}
}

func TestCodexAutoCompactLimit(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, "model = \"gpt-5.4\"\n\n[mcp_servers.demo]\ncommand = \"npx\"\n")

	st := mustHarness(New(home), "codex")
	ctx := context.Background()

	write(t, cfgPath, "model_auto_compact_token_limit = 180000\n"+read(t, cfgPath))
	d, err := st.SetAutoCompactLimit(ctx, nil, new("body_after_prefix"))
	if err != nil {
		t.Fatalf("SetAutoCompactLimit: %v", err)
	}
	if d.AutoCompactTokenLimit != 180_000 || d.AutoCompactTokenLimitScope != "body_after_prefix" {
		t.Fatalf("Defaults = %+v", d)
	}
	raw := read(t, cfgPath)
	if !strings.Contains(raw, "model_auto_compact_token_limit = 180000") ||
		!strings.Contains(raw, "body_after_prefix") ||
		!strings.Contains(raw, "[mcp_servers.demo]") {
		t.Fatalf("config.toml 写回异常：\n%s", raw)
	}

	if _, err := st.SetAutoCompactLimit(ctx, nil, new("invalid_scope")); err == nil {
		t.Fatal("非法 scope 应报错")
	}

	d, err = st.SetAutoCompactLimit(ctx, new(0), nil)
	if err != nil {
		t.Fatalf("clear SetAutoCompactLimit: %v", err)
	}
	if d.AutoCompactTokenLimit != 0 || d.AutoCompactTokenLimitScope != "" {
		t.Fatalf("清除后 Defaults = %+v", d)
	}
	raw = read(t, cfgPath)
	if strings.Contains(raw, "model_auto_compact_token_limit") || !strings.Contains(raw, "[mcp_servers.demo]") {
		t.Fatalf("清除后应保留其他节且删掉自动压缩键：\n%s", raw)
	}
}

func TestCodexSkillToggleAndDelete(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, "model = \"gpt-5.4\"\n\n[projects.\"/repo\"]\ntrust_level = \"trusted\"\n")
	write(t, filepath.Join(home, ".codex", "skills", "demo", "SKILL.md"), "---\nname: demo\ndescription: Demo\n---\nbody\n")
	write(t, filepath.Join(home, ".codex", "skills", "other", "SKILL.md"), "---\nname: other\ndescription: Other\n---\nbody\n")

	st := mustHarness(New(home), "codex")
	sk := st.Skills()
	if len(sk.User) != 2 || !sk.User[0].Enabled || !sk.User[1].Enabled {
		t.Fatalf("初始技能状态不对：%+v", sk.User)
	}

	if err := st.SetSkillEnabled(sk.User[0], false); err != nil {
		t.Fatalf("disable skill: %v", err)
	}
	sk = st.Skills()
	if sk.User[0].Enabled || !sk.User[1].Enabled {
		t.Fatalf("禁用后状态不对：%+v", sk.User)
	}
	raw := read(t, cfgPath)
	if !strings.Contains(raw, "[[skills.config]]") || !strings.Contains(raw, "enabled = false") || !strings.Contains(raw, "trust_level") {
		t.Fatalf("禁用后 config.toml 异常：\n%s", raw)
	}

	if err := st.SetSkillEnabled(sk.User[0], true); err != nil {
		t.Fatalf("re-enable skill: %v", err)
	}
	sk = st.Skills()
	if !sk.User[0].Enabled {
		t.Fatalf("重新启用后状态不对：%+v", sk.User)
	}
	raw = read(t, cfgPath)
	if strings.Contains(raw, "skills.config") || !strings.Contains(raw, "trust_level") {
		t.Fatalf("启用后应清理空 skills.config 并保留其余节：\n%s", raw)
	}

	if err := st.SetSkillEnabled(sk.User[0], false); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteSkill("demo"); err != nil {
		t.Fatalf("DeleteSkill: %v", err)
	}
	raw = read(t, cfgPath)
	if strings.Contains(raw, "demo") {
		t.Fatalf("删除 skill 后仍残留配置：\n%s", raw)
	}
}

func TestCodexHooksCRUDAndGlobalToggle(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(home, "repo")
	testfs.PinProjectRoot(t, ws)
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, "model = \"gpt-5.4\"\n")
	write(t, filepath.Join(home, ".codex", "hooks.json"), `{"description":"keep me","hooks":{}}`)

	st := mustHarness(New(home), "codex")
	// 添加用户级与项目级钩子（覆盖 Codex 14 种事件里的特色事件如 PreModelRequest / Interrupt）
	view, err := st.SaveHook(ws, HookDraft{
		Scope: "user", Event: "PreModelRequest", Command: "echo pre", Timeout: 15,
	})
	if err != nil {
		t.Fatalf("SaveHook user: %v", err)
	}
	if view.Disabled || len(view.Hooks) != 1 || view.Hooks[0].Event != "PreModelRequest" || !view.Hooks[0].Enabled {
		t.Fatalf("user hook view = %+v", view)
	}
	view, err = st.SaveHook(ws, HookDraft{
		Scope: "project", Event: "Interrupt", Command: "echo stop",
	})
	if err != nil || len(view.Hooks) != 2 {
		t.Fatalf("SaveHook project: %+v (%v)", view, err)
	}
	if raw := read(t, filepath.Join(home, ".codex", "hooks.json")); !strings.Contains(raw, `"description"`) {
		t.Fatalf("hooks.json 丢失 description:\n%s", raw)
	}
	// 非 Codex 事件报错
	if _, err := st.SaveHook(ws, HookDraft{Scope: "user", Event: "PreInvocation", Command: "echo bad"}); err == nil {
		t.Fatal("不支持的事件应报错")
	}
	// 单条启停拒绝，全局 "*" 正常写 config.toml 的 [features] hooks = false
	if _, err := st.SetHookEnabled(ws, "user", "PreModelRequest#1", false); err == nil {
		t.Fatal("单条开关应报错")
	}
	view, err = st.SetHookEnabled(ws, "user", "*", false)
	if err != nil || !view.Disabled || view.Hooks[0].Enabled || view.Hooks[1].Enabled {
		t.Fatalf("全局关闭失败：%+v (%v)", view, err)
	}
	rawCfg := read(t, cfgPath)
	if !strings.Contains(rawCfg, "hooks = false") || !strings.Contains(rawCfg, "gpt-5.4") {
		t.Fatalf("config.toml 写回异常：\n%s", rawCfg)
	}
	view, err = st.SetHookEnabled(ws, "user", "*", true)
	if err != nil || view.Disabled || !view.Hooks[0].Enabled {
		t.Fatalf("全局开启失败：%+v (%v)", view, err)
	}
	view, err = st.DeleteHook(ws, "project", "Interrupt#1", hookRevOf(view, "Interrupt#1"))
	if err != nil || len(view.Hooks) != 1 {
		t.Fatalf("DeleteHook: %+v (%v)", view, err)
	}
}

func TestCodexPluginsCRUDAndToggle(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, "model = \"gpt-5.4\"\n\n[plugins.\"demo@local\"]\nenabled = true\n")
	write(t, filepath.Join(home, ".codex", "plugins", "cache", "local", "demo", "1.0.0", ".codex-plugin", "plugin.json"),
		`{"version":"1.0.0","description":"Demo plugin"}`)

	orig := runCodexPluginCmd
	t.Cleanup(func() { runCodexPluginCmd = orig })

	var calls [][]string
	runCodexPluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, slices.Clone(args))
		switch args[0] {
		case "add", "remove", "marketplace":
			return []byte(`{}`), nil
		default:
			return nil, rawError("unexpected cmd: " + args[0])
		}
	}

	st := mustHarness(New(home), "codex")
	ctx := context.Background()

	list, err := st.ListPlugins(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "demo@local" || !list[0].Enabled || list[0].Source != "local" || list[0].Version != "1.0.0" || list[0].Description != "Demo plugin" {
		t.Fatalf("ListPlugins = %+v (%v)", list, err)
	}
	if len(calls) != 0 {
		t.Fatalf("codexListPlugins 不应起子进程，实际调用：%v", calls)
	}

	list, err = st.SetPluginEnabled(ctx, "demo@local", false)
	if err != nil || len(list) != 1 || list[0].Enabled {
		t.Fatalf("SetPluginEnabled(false) = %+v (%v)", list, err)
	}
	if len(calls) != 0 {
		t.Fatalf("SetPluginEnabled 不应起子进程，实际调用：%v", calls)
	}
	rawCfg := read(t, cfgPath)
	if !strings.Contains(rawCfg, "enabled = false") || !strings.Contains(rawCfg, "gpt-5.4") {
		t.Fatalf("SetPluginEnabled 破坏了 config.toml：\n%s", rawCfg)
	}

	if _, err := st.InstallPlugin(ctx, "foo@local"); err != nil {
		t.Fatalf("InstallPlugin: %v", err)
	}
	if _, err := st.UninstallPlugin(ctx, "foo@local"); err != nil {
		t.Fatalf("UninstallPlugin: %v", err)
	}
	var verbs []string
	for _, c := range calls {
		verbs = append(verbs, strings.Join(c, " "))
	}
	joined := strings.Join(verbs, "\n")
	for _, want := range []string{"add foo@local --json", "remove foo@local --json"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺少预期命令 %q，实际调用：\n%s", want, joined)
		}
	}
}

func TestCodexListPluginsLocalCacheAndSort(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, `
[plugins."zeta@mp"]
enabled = false

[plugins."alpha@mp"]
enabled = true

[plugins."nocache@other"]
enabled = true

[plugins."local-no-mp"]
`)
	cacheRoot := filepath.Join(home, ".codex", "plugins", "cache")
	oldManifest := filepath.Join(cacheRoot, "mp", "alpha", "0.9.0", ".codex-plugin", "plugin.json")
	newManifest := filepath.Join(cacheRoot, "mp", "alpha", "1.2.0", ".codex-plugin", "plugin.json")
	badManifest := filepath.Join(cacheRoot, "mp", "alpha", "9.9.9", ".codex-plugin", "plugin.json")
	write(t, oldManifest, `{"version":"0.9.0","description":"Old desc"}`)
	write(t, newManifest, `{"version":"1.2.0","description":"Long fallback","interface":{"shortDescription":"Short UI desc"}}`)
	write(t, badManifest, `{invalid json`)

	now := time.Now()
	_ = os.Chtimes(filepath.Dir(filepath.Dir(oldManifest)), now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	_ = os.Chtimes(oldManifest, now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	_ = os.Chtimes(filepath.Dir(filepath.Dir(newManifest)), now.Add(-time.Hour), now.Add(-time.Hour))
	_ = os.Chtimes(newManifest, now.Add(-time.Hour), now.Add(-time.Hour))
	_ = os.Chtimes(filepath.Dir(filepath.Dir(badManifest)), now, now)
	_ = os.Chtimes(badManifest, now, now)

	write(t, filepath.Join(cacheRoot, "mp", "zeta", "local", ".codex-plugin", "plugin.json"),
		`{"version":"0.1.0","description":"Fallback only"}`)

	orig := runCodexPluginCmd
	t.Cleanup(func() { runCodexPluginCmd = orig })
	runCodexPluginCmd = func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("codexListPlugins 不应调用 codex 子进程")
		return nil, nil
	}

	got, err := mustHarness(New(home), "codex").ListPlugins(context.Background())
	if err != nil {
		t.Fatalf("ListPlugins: %v", err)
	}
	want := []Plugin{
		{Name: "alpha@mp", Version: "1.2.0", Description: "Short UI desc", Enabled: true, Source: "mp", Updatable: true},
		{Name: "local-no-mp", Enabled: true, Updatable: false},
		{Name: "nocache@other", Enabled: true, Source: "other", Updatable: true},
		{Name: "zeta@mp", Version: "0.1.0", Description: "Fallback only", Enabled: false, Source: "mp", Updatable: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ListPlugins = %+v, want %+v", got, want)
	}
}

func TestCodexUpdatePluginMarketplacesAndDisabledState(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	write(t, cfgPath, `model = "gpt-5.4"

[marketplaces.gitmp]
source_type = "git"

[marketplaces.localmp]
source_type = "local"

[plugins."plugA@gitmp"]
enabled = false

[plugins."plugB@localmp"]
enabled = true
`)
	cacheRoot := filepath.Join(home, ".codex", "plugins", "cache")
	write(t, filepath.Join(cacheRoot, "gitmp", "plugA", "1.0.0", ".codex-plugin", "plugin.json"), `{"version":"1.0.0"}`)
	write(t, filepath.Join(cacheRoot, "localmp", "plugB", "1.0.0", ".codex-plugin", "plugin.json"), `{"version":"1.0.0"}`)

	orig := runCodexPluginCmd
	t.Cleanup(func() { runCodexPluginCmd = orig })

	var calls []string
	runCodexPluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "add" {
			id := args[1]
			pName, mp, _ := splitCodexPluginID(id)
			_, _ = mustHarness(New(home), "codex").updateSettings(func(cfg *object) error {
				plugins, err := childObject(cfg, "plugins", rawError("bad"))
				if err != nil {
					return err
				}
				entry, err := childObject(plugins, id, rawError("bad"))
				if err != nil {
					return err
				}
				entry.set("enabled", true)
				return nil
			})
			v2 := filepath.Join(cacheRoot, mp, pName, "2.0.0", ".codex-plugin", "plugin.json")
			write(t, v2, `{"version":"2.0.0","interface":{"shortDescription":"Updated"}}`)
		}
		return []byte(`{}`), nil
	}

	st := mustHarness(New(home), "codex")
	ctx := context.Background()

	if _, err := st.UpdatePlugin(ctx, "missing-marketplace"); err == nil {
		t.Fatal("缺少 @市场名 应报错")
	}
	if len(calls) != 0 {
		t.Fatalf("格式校验失败不应调 CLI：%v", calls)
	}

	// 1. Git 市场 + 原先禁用：执行 marketplace upgrade -> add，并恢复 enabled = false
	list, err := st.UpdatePlugin(ctx, "plugA@gitmp")
	if err != nil {
		t.Fatalf("UpdatePlugin gitmp: %v", err)
	}
	wantCalls := []string{
		"marketplace upgrade gitmp",
		"add plugA@gitmp --json",
	}
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("git 市场更新命令序列 = %v, want %v", calls, wantCalls)
	}
	var gotA Plugin
	for _, p := range list {
		if p.Name == "plugA@gitmp" {
			gotA = p
		}
	}
	if gotA.Version != "2.0.0" || gotA.Enabled || gotA.Description != "Updated" {
		t.Fatalf("更新后 plugA@gitmp 状态不对（应保持禁用且刷新版本）：%+v", gotA)
	}

	// add 失败：报错，停用状态照样写回
	ok := runCodexPluginCmd
	runCodexPluginCmd = func(ctx context.Context, home string, args ...string) ([]byte, error) {
		out, err := ok(ctx, home, args...)
		if args[0] == "add" {
			return nil, rawError("plugin not found in marketplace")
		}
		return out, err
	}
	if _, err := st.UpdatePlugin(ctx, "plugA@gitmp"); err == nil {
		t.Fatal("add 失败应报错")
	}
	runCodexPluginCmd = ok
	after, err := st.ListPlugins(ctx)
	if err != nil || !slices.ContainsFunc(after, func(p Plugin) bool { return p.Name == "plugA@gitmp" && !p.Enabled }) {
		t.Fatalf("add 失败后插件应还在且保持停用：%+v %v", after, err)
	}

	// 2. Local 市场：跳过 marketplace upgrade，只执行 add
	calls = nil
	list, err = st.UpdatePlugin(ctx, "plugB@localmp")
	if err != nil {
		t.Fatalf("UpdatePlugin localmp: %v", err)
	}
	wantLocalCalls := []string{
		"add plugB@localmp --json",
	}
	if !slices.Equal(calls, wantLocalCalls) {
		t.Fatalf("local 市场不应调 marketplace upgrade，实际 %v", calls)
	}
	var gotB Plugin
	for _, p := range list {
		if p.Name == "plugB@localmp" {
			gotB = p
		}
	}
	if gotB.Version != "2.0.0" || !gotB.Enabled {
		t.Fatalf("更新后 plugB@localmp 状态不对：%+v", gotB)
	}
}

func TestCodexCompareVersionDirNamesStrictWeakOrderAndArgGuard(t *testing.T) {
	items := []string{"1.0", "main", "v0.5", "2.0", "alpha"}
	for _, a := range items {
		for _, b := range items {
			for _, c := range items {
				ab := compareVersionDirNames(a, b)
				bc := compareVersionDirNames(b, c)
				ac := compareVersionDirNames(a, c)
				if ab < 0 && bc < 0 && !(ac < 0) {
					t.Fatalf("违反传递性：%q < %q < %q 但 compare(%q,%q)=%d", a, b, c, a, c, ac)
				}
				if ab > 0 && bc > 0 && !(ac > 0) {
					t.Fatalf("违反传递性：%q > %q > %q 但 compare(%q,%q)=%d", a, b, c, a, c, ac)
				}
			}
		}
	}
	if compareVersionDirNames("v0.5", "main") <= 0 || compareVersionDirNames("1.0", "v0.5") <= 0 {
		t.Fatalf("版本号应统一排在非版本号之后并按数字比较")
	}

	st := mustHarness(New(t.TempDir()), "codex")
	ctx := context.Background()
	for _, bad := range []string{"--help", "-v", "plug@-evil", "plug @ market"} {
		if _, err := st.UpdatePlugin(ctx, bad); err == nil {
			t.Fatalf("UpdatePlugin(%q) 应被拒绝", bad)
		}
	}
	if _, err := st.InstallPlugin(ctx, "--flag"); err == nil {
		t.Fatal("InstallPlugin 前导 '-' 应被拒绝")
	}
}

// 早先设置页写过的 untrusted 现在会让 Codex 起不来：设置页照原文显示，选一个就写回能用的值。
func TestCodexUnsupportedApprovalPolicy(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("approval_policy = \"untrusted\"\ndefault_permissions = \":workspace\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := mustHarness(New(home), "codex")
	if d, err := st.Defaults(ctx); err != nil || d.PermissionFields["approval_policy"] != "untrusted" || d.PermissionFields["sandbox_mode"] != "workspace-write" {
		t.Fatalf("Defaults = %+v, err=%v", d, err)
	}
	if d, err := st.SetPermissionField(ctx, "approval_policy", "never"); err != nil || d.PermissionFields["approval_policy"] != "never" {
		t.Fatalf("SetPermissionField = %+v, err=%v", d, err)
	}
	if _, err := st.SetPermissionField(ctx, "sandbox_mode", "read-only"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cfgPath); !strings.Contains(got, ":read-only") {
		t.Fatalf("default_permissions 没跟着沙箱改：%s", got)
	}
}

// 按类别细分的审批策略报成「自定义」，不说成没设时的默认；用户自己定义的权限档给出档名。
func TestCodexCustomPermissionsShown(t *testing.T) {
	home := t.TempDir()
	write(t, codexSettingsPath(home), "default_permissions = 'mine'\nsandbox_mode = 'danger-full-access'\n[approval_policy.granular]\nrules = true\n")
	d, err := mustHarness(New(home), "codex").Defaults(t.Context())
	if err != nil || d.PermissionFields["approval_policy"] != "custom" || d.PermissionFields["sandbox_mode"] != "mine" {
		t.Fatalf("Defaults = %+v, err=%v", d, err)
	}
}

func TestCodexPercentFollowsWindowAndModel(t *testing.T) {
	home := t.TempDir()
	ctx := t.Context()
	st := mustHarness(New(home), "codex")
	path := codexSettingsPath(home)
	write(t, path, "model = 'large'\nmodel_context_window = 800000\n")
	write(t, codexModelsCachePath(home), `{"models":[{"slug":"large","context_window":272000,"max_context_window":872000},{"slug":"small","context_window":200000,"max_context_window":400000}]}`)
	check := func(tokens int64) {
		t.Helper()
		d, err := mustHarness(New(home), "codex").Defaults(ctx)
		if err != nil || d.AutoCompactPercent != 80 || d.AutoCompactTokenLimit != tokens || d.AutoCompactTokenLimitScope != "total" || len(d.AutoCompactChoices) != 6 {
			t.Fatalf("期望阈值 %d，读到 %+v, %v", tokens, d, err)
		}
	}
	if _, err := st.SetAutoCompactLimit(ctx, nil, new("total")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetAutoCompactLimit(ctx, new(80), nil); err != nil {
		t.Fatal(err)
	}
	check(640000)
	if _, err := st.SetCompactWindow(ctx, 1000000); err != nil {
		t.Fatal(err)
	}
	check(697600)
	if _, err := st.SetDefaultModel(ctx, "small"); err != nil {
		t.Fatal(err)
	}
	check(320000)
	if _, err := st.SetCompactWindow(ctx, 0); err != nil {
		t.Fatal(err)
	}
	check(160000)
	if _, err := st.SetDefaultModel(ctx, "large"); err != nil {
		t.Fatal(err)
	}
	check(217600)
	d, err := st.SetDefaultModel(ctx, "unknown")
	if err != nil || d.AutoCompactTokenLimit != 0 || d.AutoCompactPercent != 0 || len(d.AutoCompactChoices) != 0 || d.AutoCompactTokenLimitScope != "" {
		t.Fatalf("未知窗口应恢复默认 %+v %v", d, err)
	}
	if _, err := st.SetAutoCompactLimit(ctx, new(80), nil); err == nil {
		t.Fatal("缺少窗口")
	}
}

func TestCodexPercentExternalEdits(t *testing.T) {
	home := t.TempDir()
	st := mustHarness(New(home), "codex")
	path := codexSettingsPath(home)
	ctx := t.Context()
	write(t, path, "model_context_window = 800000\nmodel_auto_compact_token_limit = 640000\n")
	d, err := st.Defaults(ctx)
	if err != nil || d.AutoCompactPercent != 0 {
		t.Fatalf("固定值被当成比例 %+v %v", d, err)
	}
	for _, p := range []int{-1, 91, 100} {
		if _, err := st.SetAutoCompactLimit(ctx, new(p), nil); err == nil {
			t.Fatalf("接受非法比例 %d", p)
		}
	}
	if _, err := st.SetAutoCompactLimit(ctx, new(80), nil); err != nil {
		t.Fatal(err)
	}
	raw := read(t, path)
	write(t, path, strings.Replace(raw, "800000", "400000", 1))
	d, err = st.Defaults(ctx)
	if err != nil || d.AutoCompactPercent != 0 || d.AutoCompactTokenLimit != 640000 {
		t.Fatalf("外部修改窗口后显示错误 %+v %v", d, err)
	}
	d, err = st.SetCompactWindow(ctx, 600000)
	if err != nil || d.AutoCompactTokenLimit != 640000 || d.AutoCompactPercent != 0 || strings.Contains(read(t, path), "# Zeta auto-compact") {
		t.Fatalf("旧注释覆盖固定值 %+v %v", d, err)
	}
	write(t, path, strings.Replace(raw, "model_auto_compact_token_limit = 640000", "model_auto_compact_token_limit = 123456", 1))
	d, err = st.SetCompactWindow(ctx, 400000)
	if err != nil || d.AutoCompactPercent != 0 || d.AutoCompactTokenLimit != 123456 {
		t.Fatalf("覆盖了外部修改 %+v %v", d, err)
	}
	if _, err := st.SetAutoCompactLimit(ctx, new(90), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetAutoCompactLimit(ctx, new(0), nil); err != nil {
		t.Fatal(err)
	}
	if raw := read(t, path); strings.Contains(raw, "auto-compact") || strings.Contains(raw, codexLimitKey) {
		t.Fatalf("残留阈值 %s", raw)
	}
}

func TestCodexWindowMinimumAndRelay(t *testing.T) {
	home := t.TempDir()
	ctx := t.Context()
	path := codexSettingsPath(home)
	write(t, path, "model = 'local'\n")
	write(t, codexModelsCachePath(home), `{"models":[{"slug":"local","context_window":800000},{"slug":"relay","context_window":400000},{"slug":"bad","context_window":"272000","max_context_window":false}]}`)
	if got := CodexCachedModels(home); len(got) != 3 {
		t.Fatalf("异常窗口不应影响模型目录 %+v", got)
	}
	relay := "relay"
	st := mustHarness(NewWithOptions(home, Options{Relay: func(harnessdef.Harness, string) RelayOps {
		return RelayOps{WithModelLock: func(fn func() error) error { return fn() }, DefaultModel: func(context.Context) (string, error) { return relay, nil }, SetDefaultModel: func(_ context.Context, m string) (bool, error) {
			return true, WithCodexRelayModel(home, relay, m, func() error { relay = m; return nil })
		}}
	}}), "codex")
	d, err := st.Defaults(ctx)
	if err != nil || d.CompactWindowMin != 400000 || d.Model != "relay" {
		t.Fatalf("中转模型 %+v %v", d, err)
	}
	before := read(t, path)
	if _, err := st.SetCompactWindow(ctx, 399999); err == nil || read(t, path) != before {
		t.Fatal("允许设置低于中转模型默认值的窗口")
	}
	if _, err := st.SetCompactWindow(ctx, 400000); err != nil {
		t.Fatal(err)
	}
	d, err = st.SetAutoCompactLimit(ctx, new(80), nil)
	if err != nil || d.AutoCompactTokenLimit != 320000 {
		t.Fatalf("按中转模型换算 %+v %v", d, err)
	}
	write(t, path, "\n# 用户注释\n"+read(t, path))
	d, err = st.SetDefaultModel(ctx, "")
	if err != nil || d.CompactWindowMin != 800000 || d.CompactWindow != 0 || d.AutoCompactTokenLimit != 640000 || d.AutoCompactPercent != 80 || d.Model != "local" {
		t.Fatalf("清除中转恢复本地模型 %+v %v", d, err)
	}
	if _, err := st.SetCompactWindow(ctx, 600000); err == nil {
		t.Fatal("允许设置低于本地模型默认值的窗口")
	}
	d, err = st.SetDefaultModel(ctx, "bad")
	if err != nil || d.CompactWindowMin != fallbackCodexWindow || d.Model != "bad" {
		t.Fatalf("缺少模型窗口时应使用回退下限 %+v %v", d, err)
	}
	if _, err := st.SetCompactWindow(ctx, 200000); err == nil {
		t.Fatal("允许设置低于回退下限的窗口")
	}
}

func TestCodexRelayRollbackAndSmallWindow(t *testing.T) {
	home := t.TempDir()
	path := codexSettingsPath(home)
	write(t, codexModelsCachePath(home), `{"models":[{"slug":"small","context_window":64000},{"slug":"large","context_window":400000}]}`)
	original := "# Zeta auto-compact: 80% = 51200\nmodel='small'\nmodel_auto_compact_token_limit=51200\n"
	write(t, path, original)
	st := mustHarness(New(home), "codex")
	d, err := st.Defaults(t.Context())
	if err != nil || d.CompactWindowMin != MinCompactWindow || d.AutoCompactPercent != 80 {
		t.Fatalf("小窗口下限 %+v %v", d, err)
	}
	failed := os.ErrPermission
	err = WithCodexRelayModel(home, "", "large", func() error {
		if !strings.Contains(read(t, path), "model_auto_compact_token_limit = 320000") {
			t.Fatal("中转提交前未同步阈值")
		}
		return failed
	})
	if !errors.Is(err, failed) || read(t, path) != original {
		t.Fatalf("中转失败后未恢复原配置 %v", err)
	}
}

func TestCodexWorkspaceWriteDefaultAutoReview(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name         string
		toml         string
		wantReviewer string
	}{
		{"eligible_workspace_write", "approval_policy = 'on-request'\nsandbox_mode = 'workspace-write'\n", "auto_review"},
		{"eligible_builtin_workspace_profile", "approval_policy = 'on-request'\ndefault_permissions = ':workspace'\n", "auto_review"},
		{"explicit_user", "approval_policy = 'on-request'\napprovals_reviewer = 'user'\nsandbox_mode = 'workspace-write'\n", "user"},
		{"guardian_disabled", "approval_policy = 'on-request'\nsandbox_mode = 'workspace-write'\n[features]\nguardian_approval = false\n", "user"},
		{"custom_provider", "approval_policy = 'on-request'\nsandbox_mode = 'workspace-write'\nmodel_provider = 'azure'\n", "user"},
		{"custom_base_url", "approval_policy = 'on-request'\nsandbox_mode = 'workspace-write'\nopenai_base_url = 'https://relay.example.com/v1'\n", "user"},
		{"provider_openai_base_url", "approval_policy = 'on-request'\nsandbox_mode = 'workspace-write'\n[model_providers.openai]\nbase_url = 'https://relay.example.com/v1'\n", "user"},
		{"read_only_stays_user", "approval_policy = 'on-request'\nsandbox_mode = 'read-only'\n", "user"},
		{"never_stays_user", "approval_policy = 'never'\nsandbox_mode = 'workspace-write'\n", "user"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			write(t, codexSettingsPath(home), tc.toml)
			d, err := mustHarness(New(home), "codex").Defaults(ctx)
			if err != nil {
				t.Fatalf("Defaults: %v", err)
			}
			if got := d.PermissionFields["approvals_reviewer"]; got != tc.wantReviewer {
				t.Fatalf("approvals_reviewer = %q, want %q (all=%v)", got, tc.wantReviewer, d.PermissionFields)
			}
		})
	}

	// 启用中转但默认模型留空时，仍须按非官方端点回落 user，不可误报 auto_review。
	t.Run("active_relay_without_default_model", func(t *testing.T) {
		home := t.TempDir()
		write(t, codexSettingsPath(home), "approval_policy = 'on-request'\nsandbox_mode = 'workspace-write'\n")
		st := NewWithOptions(home, Options{
			Relay: func(harnessdef.Harness, string) RelayOps {
				return RelayOps{
					Active:       func() bool { return true },
					DefaultModel: func(context.Context) (string, error) { return "", nil },
				}
			},
		})
		d, err := mustHarness(st, "codex").Defaults(ctx)
		if err != nil {
			t.Fatalf("Defaults: %v", err)
		}
		if got := d.PermissionFields["approvals_reviewer"]; got != "user" {
			t.Fatalf("active relay with empty default model: approvals_reviewer = %q, want user (all=%v)", got, d.PermissionFields)
		}
	})
}

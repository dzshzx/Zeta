package agyparse

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/testfs"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPathHelpers(t *testing.T) {
	if got := SettingsLockPath(""); got != filepath.Join("/", ".local", "state", "zeta-agy-accounts", "settings.lock") {
		t.Fatalf("SettingsLockPath(\"\") = %q", got)
	}
	if got := SettingsLockPath("/home/demo"); got != filepath.Join("/home/demo", ".local", "state", "zeta-agy-accounts", "settings.lock") {
		t.Fatalf("SettingsLockPath(/home/demo) = %q", got)
	}
	if got := Dir("/home/demo"); got != filepath.Join("/home/demo", ".gemini", "antigravity-cli") {
		t.Fatalf("Dir = %q", got)
	}
	if got := SettingsPath("/home/demo"); got != filepath.Join("/home/demo", ".gemini", "antigravity-cli", "settings.json") {
		t.Fatalf("SettingsPath = %q", got)
	}
	if got := ConfigDir("/home/demo"); got != filepath.Join("/home/demo", ".gemini", "config") {
		t.Fatalf("ConfigDir = %q", got)
	}
	if got := MCPConfigPath("/home/demo"); got != filepath.Join("/home/demo", ".gemini", "config", "mcp_config.json") {
		t.Fatalf("MCPConfigPath = %q", got)
	}
	if got := Resolve("/a/b", "../c/./d"); got != "/a/c/d" {
		t.Fatalf("Resolve = %q, want /a/c/d", got)
	}
	if got := ParentDir("/a/b"); got != "/a" {
		t.Fatalf("ParentDir = %q, want /a", got)
	}
	if got := ParentDir("/a"); got != "/" {
		t.Fatalf("ParentDir(/a) = %q, want /", got)
	}
	if got := BaseName("/a/b"); got != "b" {
		t.Fatalf("BaseName = %q, want b", got)
	}
}

func TestEditSettingsSerializesConcurrentReadModifyWrite(t *testing.T) {
	home := t.TempDir()
	path := SettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	const workers = 16
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			key := "k" + strconv.Itoa(idx)
			err := EditSettings(home, func(raw []byte, _ bool) ([]byte, error) {
				m := map[string]any{}
				if err := json.Unmarshal(raw, &m); err != nil {
					return nil, err
				}
				m[key] = idx
				return json.MarshalIndent(m, "", "  ")
			})
			if err != nil {
				t.Errorf("worker %d: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != workers {
		t.Fatalf("并发写入丢失字段：got %d keys (%v), want %d", len(m), m, workers)
	}
}

func TestEnsureReadOnlySettingsFiltersFieldsAndForcesAsk(t *testing.T) {
	home := t.TempDir()
	writeFile(t, SettingsPath(home), `{
		"toolPermission": "always-proceed",
		"agentMode": "auto",
		"model": "Gemini 4 Neon (High)",
		"modelProvider": "custom",
		"baseUrl": "https://example.invalid",
		"trustedWorkspaces": ["/tmp/ws"]
	}`)

	if err := EnsureReadOnlySettings(home, "ro-cli"); err != nil {
		t.Fatal(err)
	}
	roPath := filepath.Join(Dir(home), "ro-cli", "settings.json")
	raw, err := os.ReadFile(roPath)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["toolPermission"] != "ask" {
		t.Fatalf("toolPermission = %v, want ask", got["toolPermission"])
	}
	if agentMode, ok := got["agentMode"]; !ok || agentMode != "" {
		t.Fatalf("agentMode 应显式固定为空串（default），避免继承全局宽松模式：%v (ok=%v)", agentMode, ok)
	}
	if got["model"] != "Gemini 4 Neon (High)" || got["modelProvider"] != "custom" || got["baseUrl"] != "https://example.invalid" {
		t.Fatalf("missing preserved fields: %+v", got)
	}
	if _, leaked := got["trustedWorkspaces"]; leaked {
		t.Fatalf("unexpected field leaked into read-only settings: %+v", got)
	}

	// 再次调用应幂等成功。
	if err := EnsureReadOnlySettings(home, "ro-cli"); err != nil {
		t.Fatal(err)
	}
}

func TestMCPConfigFilesAndServerNamesScopes(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(t.TempDir(), "repo")
	sub := filepath.Join(ws, "pkg", "sub")
	testfs.PinProjectRoot(t, ws)
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	writeFile(t, MCPConfigPath(home), `{"mcpServers":{"github":{}}}`)
	writeFile(t, filepath.Join(ConfigDir(home), "config.json"), `{
		"plugins":{
			"disabled_plug":{"enabled":false},
			"enabled_plug":{"enabled":true}
		}
	}`)
	writeFile(t, filepath.Join(ConfigDir(home), "plugins", "enabled_plug", "mcp_config.json"),
		`{"mcpServers":{"plug_ok":{},"phone_notes":{}}}`)
	writeFile(t, filepath.Join(ConfigDir(home), "plugins", "disabled_plug", "mcp_config.json"),
		`{"mcpServers":{"plug_off":{}}}`)
	writeFile(t, filepath.Join(ws, ".agents", "plugins", "disabled_plug", "mcp_config.json"),
		`{"mcpServers":{"ws_srv":{}}}`)

	files := MCPConfigFiles(home, sub)
	if len(files) != 3 {
		t.Fatalf("MCPConfigFiles len = %d (%+v), want 3", len(files), files)
	}
	if files[0].Scope != "user" || files[1].Scope != "plugin" || files[2].Scope != "plugin" {
		t.Fatalf("unexpected scopes: %+v", files)
	}

	got := MCPServerNames(home, sub)
	want := []string{"github", "phone_notes", "plug_ok", "ws_srv"}
	if !slices.Equal(got, want) {
		t.Fatalf("MCPServerNames = %v, want %v", got, want)
	}

	writeFile(t, filepath.Join(ConfigDir(home), "config.json"), `{"plugins":{}}`)
	gotAfterEnable := MCPServerNames(home, sub)
	wantAfterEnable := []string{"github", "phone_notes", "plug_off", "plug_ok", "ws_srv"}
	if !slices.Equal(gotAfterEnable, wantAfterEnable) {
		t.Fatalf("MCPServerNames after config change = %v, want %v", gotAfterEnable, wantAfterEnable)
	}

	if err := os.Remove(filepath.Join(ws, ".agents", "plugins", "disabled_plug", "mcp_config.json")); err != nil {
		t.Fatal(err)
	}
	gotAfterRemove := MCPServerNames(home, sub)
	wantAfterRemove := []string{"github", "phone_notes", "plug_off", "plug_ok"}
	if !slices.Equal(gotAfterRemove, wantAfterRemove) {
		t.Fatalf("MCPServerNames after workspace plugin remove = %v, want %v", gotAfterRemove, wantAfterRemove)
	}
}

func TestWorkspaceRootWorktreeResolvesMainRepo(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	mainRepo := filepath.Join(root, "main")
	wtDir := filepath.Join(root, "wt")
	wtGitDir := filepath.Join(mainRepo, ".git", "worktrees", "wt1")
	if err := os.MkdirAll(wtGitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(wtGitDir, "commondir"), "../..\n")
	writeFile(t, filepath.Join(wtGitDir, "gitdir"), filepath.Join(wtDir, ".git")+"\n")
	writeFile(t, filepath.Join(wtDir, ".git"), "gitdir: "+wtGitDir+"\n")
	writeFile(t, filepath.Join(mainRepo, ".agents", "plugins", "team", "mcp_config.json"),
		`{"mcpServers":{"team_ci":{}}}`)

	if got := WorkspaceRoot(wtDir, home); got != mainRepo {
		t.Fatalf("WorkspaceRoot(worktree) = %q, want %q", got, mainRepo)
	}
	got := MCPServerNames(home, wtDir)
	want := []string{"team_ci"}
	if !slices.Equal(got, want) {
		t.Fatalf("MCPServerNames(worktree) = %v, want %v", got, want)
	}
}

func TestNormalizeJSONCAndStripUTF8BOM(t *testing.T) {
	input := "\xEF\xBB\xBF{\n" +
		"  // 顶层行注释\n" +
		"  \"url\": \"https://example.com/a/*not-comment*/?x=1,}\",\n" +
		"  \"escaped\": \"C:\\\\\",\n" +
		"  /* 跨行\n" +
		"     块注释 */\n" +
		"  \"arr\": [\"//keep\", \"/*keep*/\", ],\n" +
		"}\n"
	norm := NormalizeJSONC([]byte(input))
	var parsed map[string]any
	if err := json.Unmarshal(norm, &parsed); err != nil {
		t.Fatalf("NormalizeJSONC 输出无法解析：%v\n%s", err, norm)
	}
	if parsed["url"] != "https://example.com/a/*not-comment*/?x=1,}" {
		t.Fatalf("字符串内注释/符号被破坏：%q", parsed["url"])
	}
	if parsed["escaped"] != `C:\` {
		t.Fatalf("尾部反斜杠转义解析出错：%q", parsed["escaped"])
	}
	arr, _ := parsed["arr"].([]any)
	if len(arr) != 2 || arr[0] != "//keep" || arr[1] != "/*keep*/" {
		t.Fatalf("数组内容异常：%#v", arr)
	}

	// 标准 JSON（含字符串内的 // 与 /*）零分配直接返回原切片。
	plain := []byte(`{"url":"https://example.com/a/*b*/","ok":true}`)
	normPlain := NormalizeJSONC(plain)
	if len(normPlain) != len(plain) || &normPlain[0] != &plain[0] {
		t.Fatalf("标准 JSON 应零分配原样返回：%q", normPlain)
	}

	// 畸形/边界输入不得 panic，且必须保持非法 JSON（不能被静默洗白）。
	for _, raw := range []string{
		"",
		"\xEF\xBB\xBF",
		"{,}",
		"[,]",
		"[1,,]",
		"{ /* c */ , }",
		`{"a": 1} /* unclosed`,
		"// lead\n{\"a\": 1} /* unclosed",
		`{"a": /* unclosed`,
		`{"a": "unclosed\`,
		"/*/",
	} {
		out := NormalizeJSONC([]byte(raw))
		var v any
		if json.Unmarshal(out, &v) == nil {
			t.Fatalf("畸形 JSONC %q 不应被洗成合法 JSON：%s", raw, out)
		}
	}
}

func TestMCPServerNamesJSONCAndDisabledForReview(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(t.TempDir(), "repo")
	testfs.PinProjectRoot(t, ws)

	writeFile(t, MCPConfigPath(home), "\xEF\xBB\xBF{\n"+
		"  // 用户 MCP 注释\n"+
		"  \"mcpServers\": {\n"+
		"    \"demo\": {\"url\": \"https://demo.example/mcp//v1\",},\n"+
		"    /* 块注释 */\n"+
		"    \"local\": {\"command\": \"echo\", \"args\": [\"hi\",],},\n"+
		"  },\n"+
		"}\n")
	writeFile(t, filepath.Join(ConfigDir(home), "config.json"), "\xEF\xBB\xBF{\n"+
		"  \"plugins\": {\n"+
		"    \"user_off\": {\"enabled\": false},\n"+
		"    \"review_only\": {\"disabledForReview\": true},\n"+
		"    \"review_and_off\": {\"enabled\": false, \"disabledForReview\": true},\n"+
		"    \"active_plug\": {\"enabled\": true}\n"+
		"  }\n"+
		"}\n")
	writeFile(t, filepath.Join(ConfigDir(home), "plugins", "user_off", "mcp_config.json"),
		`{"mcpServers":{"user_off_srv":{}}}`)
	writeFile(t, filepath.Join(ConfigDir(home), "plugins", "review_only", "mcp_config.json"),
		`{"mcpServers":{"review_srv":{}}}`)
	writeFile(t, filepath.Join(ConfigDir(home), "plugins", "review_and_off", "mcp_config.json"),
		`{"mcpServers":{"review_off_srv":{}}}`)
	writeFile(t, filepath.Join(ConfigDir(home), "plugins", "active_plug", "mcp_config.json"),
		"\xEF\xBB\xBF{\"mcpServers\":{\"plug_jsonc\":{/* c */ \"command\":\"cat\",},},}")

	disabled := DisabledPlugins(home)
	if !disabled["user_off"] || !disabled["review_only"] || !disabled["review_and_off"] || disabled["active_plug"] {
		t.Fatalf("DisabledPlugins = %+v", disabled)
	}
	explicit := ExplicitlyDisabledPlugins(home)
	if !explicit["user_off"] || explicit["review_only"] || explicit["review_and_off"] || explicit["active_plug"] {
		t.Fatalf("ExplicitlyDisabledPlugins = %+v", explicit)
	}
	got := MCPServerNames(home, ws)
	want := []string{"demo", "local", "plug_jsonc"}
	if !slices.Equal(got, want) {
		t.Fatalf("MCPServerNames = %v, want %v", got, want)
	}
}

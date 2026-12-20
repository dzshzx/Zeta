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

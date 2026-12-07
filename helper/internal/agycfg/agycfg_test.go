package agycfg

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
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

func TestMCPConfigFilesAndServerNamesScopes(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(t.TempDir(), "repo")
	sub := filepath.Join(ws, "pkg", "sub")
	if err := os.MkdirAll(filepath.Join(ws, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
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
	// 工作区同名插件目录不受用户级 disabledPlugins 过滤。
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

	// 验证停用配置修改或插件变化时缓存即时失效。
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

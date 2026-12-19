package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readSessionStartCommands(t *testing.T, path string) (map[string]any, [][]string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `\u0026`) {
		t.Fatalf("settings.json 不应把 && 转义成 \\u0026：\n%s", data)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	hooks, _ := root["hooks"].(map[string]any)
	rawList, _ := hooks["SessionStart"].([]any)
	var groups [][]string
	for _, entry := range rawList {
		group, _ := entry.(map[string]any)
		items, _ := group["hooks"].([]any)
		var cmds []string
		for _, item := range items {
			m, _ := item.(map[string]any)
			cmd, _ := m["command"].(string)
			cmds = append(cmds, cmd)
		}
		groups = append(groups, cmds)
	}
	return root, groups
}

func TestEnsureAgySessionStartHookFreshAndIdempotent(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")

	if err := ensureAgySessionStartHook(home); err != nil {
		t.Fatal(err)
	}
	if err := ensureAgySessionStartHook(home); err != nil {
		t.Fatal(err)
	}

	_, groups := readSessionStartCommands(t, path)
	if len(groups) != 1 || len(groups[0]) != 1 || groups[0][0] != agySessionStartHookCmd {
		t.Fatalf("SessionStart groups = %#v", groups)
	}
}

func TestEnsureAgySessionStartHookPreservesExistingAndDeduplicates(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{
  "model": "Gemini 4 Neon",
  "count": 42,
  "hooks": {
    "PreToolUse": [{"hooks": [{"type": "command", "command": "custom-guard"}]}],
    "SessionStart": [
      {"hooks": [{"type": "command", "command": "other-start"}]},
      {"hooks": [{"type": "command", "command": "third-party session-start"}]},
      {"hooks": [{"type": "command", "command": "~/.cache/zeta/bin/zeta-helper session-start"}]},
      {"hooks": [{"type": "command", "command": "keep-me"}, {"type": "command", "command": "~/.cache/zeta-dev/bin/zeta-helper session-start"}]}
    ]
  }
}
`
	if err := os.WriteFile(path, []byte(initial), 0o640); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := ensureAgySessionStartHook(home); err != nil {
			t.Fatal(err)
		}
	}

	root, groups := readSessionStartCommands(t, path)
	if root["model"] != "Gemini 4 Neon" {
		t.Fatalf("model = %v", root["model"])
	}
	hooks, _ := root["hooks"].(map[string]any)
	if pre, _ := hooks["PreToolUse"].([]any); len(pre) != 1 {
		t.Fatalf("PreToolUse 未保留：%#v", hooks["PreToolUse"])
	}
	want := [][]string{
		{"other-start"},
		{"third-party session-start"},
		{"keep-me"},
		{agySessionStartHookCmd},
	}
	if len(groups) != len(want) {
		t.Fatalf("SessionStart groups = %#v, want %#v", groups, want)
	}
	for i := range want {
		if len(groups[i]) != len(want[i]) || groups[i][0] != want[i][0] {
			t.Fatalf("SessionStart[%d] = %#v, want %#v", i, groups[i], want[i])
		}
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %o, want 600", fi.Mode().Perm())
	}
}

func TestEnsureAgySessionStartHookPreservesSymlink(t *testing.T) {
	home := t.TempDir()
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "settings.json")
	if err := os.WriteFile(target, []byte(`{"model":"Gemini 4 Neon"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, linkPath); err != nil {
		t.Fatal(err)
	}

	if err := ensureAgySessionStartHook(home); err != nil {
		t.Fatal(err)
	}

	if fi, err := os.Lstat(linkPath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("符号链接不应被替换为普通文件：%v, err=%v", fi, err)
	}
	root, groups := readSessionStartCommands(t, target)
	if root["model"] != "Gemini 4 Neon" || len(groups) != 1 || groups[0][0] != agySessionStartHookCmd {
		t.Fatalf("目标文件内容不对：root=%#v groups=%#v", root, groups)
	}
}

func TestEnsureAgySessionStartHookInvalidJSONDoesNotOverwrite(t *testing.T) {
	for _, raw := range []string{"{broken", "[]", `{"a":1} trailing`} {
		home := t.TempDir()
		path := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := ensureAgySessionStartHook(home); err == nil {
			t.Fatalf("无效内容 %q 应报错", raw)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != raw {
			t.Fatalf("报错时不应覆写原文件：got %q, want %q", got, raw)
		}
	}
}

package claudecfg

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/testfs"
)

// 各处对同一个配置文件的读改写都拿按路径的文件锁：不同的 Store（各自一份，像几个进程）同时改，谁的改动都不丢。
func TestConfigWritesKeepConcurrentEdits(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()
	write(t, settingsPath(home), `{"theme":"dark"}`)
	write(t, codexSettingsPath(home), "model = \"gpt-5.4\"\n")

	const n = 6
	var wg sync.WaitGroup
	run := func(name string, do func() error) {
		wg.Go(func() {
			if err := do(); err != nil {
				t.Errorf("%s：%v", name, err)
			}
		})
	}
	for i := range n {
		id := strconv.Itoa(i)
		run("claude 钩子", func() error {
			_, err := New(home).SaveHook("", AgyHookDraft{Scope: "user", Event: "Stop", Command: "echo " + id})
			return err
		})
		run("codex 钩子", func() error {
			_, err := New(home).ForHarness("codex").SaveHook("", AgyHookDraft{Scope: "user", Event: "Stop", Command: "echo " + id})
			return err
		})
		run("codex MCP", func() error {
			cfg := newObject()
			cfg.set("command", "srv-"+id)
			return New(home).ForHarness("codex").addCodexMcpJSON("user", "srv"+id, cfg)
		})
		run("agy MCP", func() error {
			cfg := newObject()
			cfg.set("command", "srv-"+id)
			return New(home).ForHarness("agy").addAgyJSON("user", "srv"+id, cfg)
		})
		run("agy 钩子", func() error {
			_, err := New(home).ForHarness("agy").SaveHook("", AgyHookDraft{Name: "h" + id, Scope: "user", Event: "Stop", Command: "echo " + id})
			return err
		})
	}
	run("claude 自动记忆", func() error { return New(home).SetAutoMemory(false) })
	run("codex 默认模型", func() error {
		_, err := New(home).ForHarness("codex").SetDefaultModel(ctx, "gpt-6.3-astra")
		return err
	})
	wg.Wait()

	count := func(path, part string) int { return strings.Count(read(t, path), part) }
	if got := count(settingsPath(home), `"command": "echo `); got != n {
		t.Errorf("settings.json 留下 %d 条钩子", got)
	}
	if raw := read(t, settingsPath(home)); !strings.Contains(raw, `"theme": "dark"`) || !strings.Contains(raw, `"autoMemoryEnabled": false`) {
		t.Errorf("settings.json：%s", raw)
	}
	if got := count(codexUserHooksPath(home), `"command": "echo `); got != n {
		t.Errorf("Codex hooks.json 留下 %d 条钩子", got)
	}
	if raw := read(t, codexSettingsPath(home)); strings.Count(raw, "[mcp_servers.srv") != n || !strings.Contains(raw, "gpt-6.3-astra") {
		t.Errorf("config.toml：%s", raw)
	}
	if got := count(agyMcpConfigPath(home), `"command": "srv-`); got != n {
		t.Errorf("mcp_config.json 留下 %d 个服务器", got)
	}
	if got := count(agyUserHooksPath(home), `"command": "echo `); got != n {
		t.Errorf("Antigravity hooks.json 留下 %d 条钩子", got)
	}
}

// 锁文件集中放在状态目录，经符号链接和直接改真实文件拿的是同一把，配置目录和项目里不留别的文件。
func TestConfigLockPathFollowsLinksAndStaysOutOfConfigDirs(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(t.TempDir(), "proj")
	testfs.PinProjectRoot(t, project)
	real := filepath.Join(t.TempDir(), "dotfiles", "settings.json")
	write(t, real, "{}")
	if err := os.MkdirAll(claudeDir(home), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, settingsPath(home)); err != nil {
		t.Fatal(err)
	}
	if a, b := configLockPath(home, settingsPath(home)), configLockPath(home, real); a != b {
		t.Fatalf("锁路径不一样：%s、%s", a, b)
	}

	unlock, err := fsutil.LockFile(configLockPath(home, real))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- New(home).SetAutoMemory(false) }()
	select {
	case err := <-done:
		t.Fatalf("锁被占着时已经写了：%v", err)
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, real), "autoMemoryEnabled") {
		t.Fatal("没写进链接指的文件")
	}

	if _, err := New(home).SaveHook(project, AgyHookDraft{Scope: "project", Event: "Stop", Command: "echo hi"}); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{claudeDir(home), filepath.Join(project, ".claude"), filepath.Dir(real)} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Errorf("%s 里有 %v（%v）", dir, entries, err)
		}
	}
}

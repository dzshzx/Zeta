package claudecfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/testfs"
	"github.com/dzshzx/Zeta/helper/locales"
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

// 外部先占住对应工具 skillsRoot 的配置锁时，ImportSkill 和 DeleteSkill 都会等待锁释放后再执行。
func TestSkillOpsWaitForConfigLock(t *testing.T) {
	home := t.TempDir()
	data := makeZip(t, zipItem{name: "demo/SKILL.md", body: "---\nname: demo\ndescription: 示例技能\n---\n内容\n"})
	seenLocks := map[string]string{}

	for _, harness := range []string{"claude", "agy", "codex"} {
		t.Run(harness, func(t *testing.T) {
			store := New(home).ForHarness(harness)
			root := store.skillsRoot()
			lockPath := configLockPath(home, root)
			if prev, dup := seenLocks[lockPath]; dup {
				t.Fatalf("%s 与 %s 共用了同一个锁路径：%s", prev, harness, lockPath)
			}
			seenLocks[lockPath] = harness

			// 验证 ImportSkill 等待配置锁。
			unlock, err := fsutil.LockFile(lockPath)
			if err != nil {
				t.Fatal(err)
			}
			importDone := make(chan error, 1)
			go func() {
				res, err := store.ImportSkill("demo.zip", data, false)
				if err == nil && (res.Name != "demo" || res.Exists || res.Replaced || !res.Enabled) {
					t.Errorf("%s import 结果异常：%+v", harness, res)
				}
				importDone <- err
			}()
			select {
			case err := <-importDone:
				t.Fatalf("%s 锁被占着时 ImportSkill 已返回：%v", harness, err)
			case <-time.After(50 * time.Millisecond):
			}
			unlock()
			if err := <-importDone; err != nil {
				t.Fatalf("%s ImportSkill 失败：%v", harness, err)
			}

			// 验证 DeleteSkill 等待配置锁（Claude 同步验证释放目录锁后清理 settings.json）。
			if harness == "claude" {
				write(t, settingsPath(home), `{"skillOverrides":{"demo":"off"}}`)
			}
			unlock, err = fsutil.LockFile(lockPath)
			if err != nil {
				t.Fatal(err)
			}
			deleteDone := make(chan error, 1)
			go func() { deleteDone <- store.DeleteSkill("demo") }()
			select {
			case err := <-deleteDone:
				t.Fatalf("%s 锁被占着时 DeleteSkill 已返回：%v", harness, err)
			case <-time.After(50 * time.Millisecond):
			}
			unlock()
			if err := <-deleteDone; err != nil {
				t.Fatalf("%s DeleteSkill 失败：%v", harness, err)
			}
			if exists(filepath.Join(root, "demo")) {
				t.Fatalf("%s 技能目录未被删除", harness)
			}
			if harness == "claude" && strings.Contains(read(t, settingsPath(home)), "demo") {
				t.Fatalf("settings.json 未清理 skillOverrides：%s", read(t, settingsPath(home)))
			}
			assertNoSkillTempFiles(t, root)
		})
	}
}

// 多 goroutine 并发调用 ImportSkill（含 replace=true/false）与 DeleteSkill 时，无竞争且不遗留临时目录。
func TestSkillOpsConcurrentNoRaceOrLeftovers(t *testing.T) {
	home := t.TempDir()
	write(t, settingsPath(home), `{}`)
	data := makeZip(t, zipItem{name: "race-skill/SKILL.md", body: "---\nname: race-skill\ndescription: 并发技能\n---\n内容\n"})
	root := New(home).skillsRoot()

	var wg sync.WaitGroup
	for i := range 8 {
		replace := i%2 == 0
		wg.Go(func() {
			for range 6 {
				if _, err := New(home).ImportSkill("race-skill.zip", data, replace); err != nil {
					t.Errorf("ImportSkill(replace=%v) 失败：%v", replace, err)
				}
			}
		})
	}
	for range 4 {
		wg.Go(func() {
			for range 6 {
				err := New(home).DeleteSkill("race-skill")
				if err == nil {
					continue
				}
				if le, ok := errors.AsType[*locales.Error](err); !ok || le.Key != "cfgSkillNotFound" {
					t.Errorf("DeleteSkill 返回非预期错误：%v", err)
				}
			}
		})
	}
	wg.Wait()
	assertNoSkillTempFiles(t, root)
}

func assertNoSkillTempFiles(t *testing.T, root string) {
	t.Helper()
	for _, dir := range []string{filepath.Dir(root), root} {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("读取 %s 失败：%v", dir, err)
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".zeta-skill-") || strings.HasSuffix(name, ".old") {
				t.Errorf("%s 残留临时文件：%s", dir, name)
			}
		}
	}
}

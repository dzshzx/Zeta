package harnesscfg

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/locales"
)

func TestAgySettingsRoundTripAndProxyPasswordRedaction(t *testing.T) {
	home := t.TempDir()
	path := agyparse.SettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{
  "toolPermission": "proceed-in-sandbox",
  "unknownKey": "keep-me",
  "sandboxProxy": {
    "http": "http://127.0.0.1:7890",
    "username": "alice",
    "password": "super-secret-value"
  }
}`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := mustHarness(New(home), "agy")
	got, err := s.ReadAgySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.ToolPermission != "proceed-in-sandbox" || !got.SandboxProxy.HasPassword {
		t.Fatalf("unexpected settings: %+v", got)
	}
	encoded, _ := json.Marshal(got)
	if strings.Contains(string(encoded), "super-secret-value") {
		t.Fatal("ReadAgySettings leaked raw proxy password")
	}

	// 更新无关字段时，password 与 unknownKey 必须保持原样。
	sandbox := true
	policy := "agent-decides"
	httpURL := "http://127.0.0.1:8080"
	updated, err := s.UpdateAgySettings(ctx, AgySettingsPatch{
		EnableTerminalSandbox: &sandbox,
		ArtifactReviewPolicy:  &policy,
		SandboxProxy:          &AgySandboxProxyPatch{HTTP: &httpURL},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.EnableTerminalSandbox || updated.ArtifactReviewPolicy != "agent-decides" || !updated.SandboxProxy.HasPassword {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}
	raw, err := readJSONMap(path)
	if err != nil {
		t.Fatal(err)
	}
	if raw["unknownKey"] != "keep-me" {
		t.Fatalf("unknownKey lost: %v", raw["unknownKey"])
	}
	if subMap(raw, "sandboxProxy")["password"] != "super-secret-value" {
		t.Fatalf("existing password should be preserved when not clearing")
	}

	cleared, err := s.UpdateAgySettings(ctx, AgySettingsPatch{
		SandboxProxy: &AgySandboxProxyPatch{ClearPassword: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cleared.SandboxProxy.HasPassword {
		t.Fatal("expected HasPassword=false after ClearPassword")
	}

	ws := []string{"/w/a", " /w/b ", "/w/a"}
	withWS, err := s.UpdateAgySettings(ctx, AgySettingsPatch{TrustedWorkspaces: &ws})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(withWS.TrustedWorkspaces, []string{"/w/a", "/w/b"}) {
		t.Fatalf("expected updated TrustedWorkspaces returned immediately, got %+v", withWS.TrustedWorkspaces)
	}
	g1 := true
	keptWS, err := s.UpdateAgySettings(ctx, AgySettingsPatch{UseG1Credits: &g1})
	if err != nil {
		t.Fatal(err)
	}
	if !keptWS.UseG1Credits || !slices.Equal(keptWS.TrustedWorkspaces, []string{"/w/a", "/w/b"}) {
		t.Fatalf("expected TrustedWorkspaces preserved when nil, got %+v", keptWS)
	}
	emptyWS := []string{}
	clearedWS, err := s.UpdateAgySettings(ctx, AgySettingsPatch{TrustedWorkspaces: &emptyWS})
	if err != nil {
		t.Fatal(err)
	}
	if len(clearedWS.TrustedWorkspaces) != 0 {
		t.Fatalf("expected TrustedWorkspaces cleared on empty slice, got %+v", clearedWS.TrustedWorkspaces)
	}
}

func TestAgyPluginCommands(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	agy := filepath.Join(dir, "agy")
	script := `#!/bin/sh
printf '%s|%s\n' "$HOME" "$*" >> '` + log + `'
case "$2" in
list) echo '{"plugins":[{"name":"demo","version":"1.0.0","enabled":false,"source":"market"}]}' ;;
esac
if [ "$3" = bad ]; then echo '找不到插件 bad' >&2; exit 3; fi
`
	if err := os.WriteFile(agy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_AGY_BIN", agy)
	calls := func() []string {
		b, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		_ = os.Remove(log)
		if len(b) == 0 {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}

	home := t.TempDir()
	s := mustHarness(New(home), "agy")
	ctx := context.Background()
	want := []Plugin{{Name: "demo", Version: "1.0.0", Enabled: false, Source: "market"}}
	for _, tc := range []struct {
		name string
		op   func() ([]Plugin, error)
		cmd  string
	}{
		{"停用", func() ([]Plugin, error) { return s.SetPluginEnabled(ctx, " demo ", false) }, "plugin disable demo"},
		{"启用", func() ([]Plugin, error) { return s.SetPluginEnabled(ctx, "demo", true) }, "plugin enable demo"},
		{"停用带市场名", func() ([]Plugin, error) { return s.SetPluginEnabled(ctx, "demo@corp", false) }, "plugin disable demo@corp"},
		{"启用带市场名", func() ([]Plugin, error) { return s.SetPluginEnabled(ctx, "demo@corp", true) }, "plugin enable demo@corp"},
		{"安装", func() ([]Plugin, error) { return s.InstallPlugin(ctx, "extra@market") }, "plugin install extra@market"},
		{"卸载", func() ([]Plugin, error) { return s.UninstallPlugin(ctx, "extra") }, "plugin uninstall extra"},
		{"卸载带市场名", func() ([]Plugin, error) { return s.UninstallPlugin(ctx, "extra@market") }, "plugin uninstall extra@market"},
	} {
		got, err := tc.op()
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%s：返回 %+v，err=%v", tc.name, got, err)
		}
		if c := calls(); !slices.Equal(c, []string{home + "|" + tc.cmd, home + "|plugin list --json"}) {
			t.Fatalf("%s：传给 agy 的是 %v", tc.name, c)
		}
	}

	if _, err := s.UninstallPlugin(ctx, "bad"); err == nil || err.Error() != "找不到插件 bad" {
		t.Fatalf("agy 报错时应带回它的 stderr：%v", err)
	}
	if c := calls(); !slices.Equal(c, []string{home + "|plugin uninstall bad"}) {
		t.Fatalf("agy 报错后不该再取清单：%v", c)
	}
	if _, err := s.InstallPlugin(ctx, "  "); err == nil {
		t.Fatal("名字为空时应报错")
	}
	if c := calls(); len(c) != 0 {
		t.Fatalf("名字为空时不该调 agy：%v", c)
	}
}

func TestAgyPluginUpdateWithRemoteAndDisabledState(t *testing.T) {
	home := t.TempDir()
	customPath := filepath.Join(home, "custom-plugins", "demo")
	write(t, filepath.Join(customPath, ".git", "config"), "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = https://github.com/org/demo.git\n")

	// gitfile 形式与相对路径，以及无远端的纯本地插件
	gitfilePlugin := filepath.Join(agyConfigDir(home), "plugins", "gitfile-plug")
	write(t, filepath.Join(gitfilePlugin, ".git"), "gitdir: ../../.git/modules/gitfile-plug\n")
	write(t, filepath.Join(agyConfigDir(home), ".git", "modules", "gitfile-plug", "config"),
		"[remote \"upstream\"]\n\turl = https://example.com/up.git\n[remote \"origin\"]\n\turl = \"git@github.com:org/plug.git\" # comment\n")

	localOnly := filepath.Join(agyConfigDir(home), "plugins", "local-only")
	if err := os.MkdirAll(localOnly, 0o755); err != nil {
		t.Fatal(err)
	}

	orig := runAgyPluginCmd
	origCheck := checkAgyPluginRemote
	t.Cleanup(func() {
		runAgyPluginCmd = orig
		checkAgyPluginRemote = origCheck
	})

	var calls []string
	listJSON := `{"plugins":[` +
		`{"name":"demo","version":"1.0.0","enabled":false,"path":` + `"` + filepath.ToSlash(customPath) + `"` + `},` +
		`{"name":"gitfile-plug","version":"1.0.0","enabled":true},` +
		`{"name":"local-only","version":"0.1.0","enabled":true}` +
		`]}`
	runAgyPluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "list" {
			return []byte(listJSON), nil
		}
		return []byte(`{}`), nil
	}
	checkAgyPluginRemote = func(_ context.Context, _ string, remoteURL string) error {
		calls = append(calls, "check "+remoteURL)
		return nil
	}

	s := mustHarness(New(home), "agy")
	ctx := context.Background()

	// 0. ListPlugins 按 Git origin 是否存在填充 Updatable 能力标志。
	listed, err := s.ListPlugins(ctx)
	if err != nil {
		t.Fatalf("ListPlugins: %v", err)
	}
	updatableByName := map[string]bool{}
	for _, it := range listed {
		updatableByName[it.Name] = it.Updatable
	}
	if !updatableByName["demo"] || !updatableByName["gitfile-plug"] || updatableByName["local-only"] {
		t.Fatalf("Updatable 判定异常：%v", updatableByName)
	}

	// 1. 禁用中的带远端插件：list -> check -> install remoteURL -> disable -> list
	calls = nil
	if _, err := s.UpdatePlugin(ctx, "demo"); err != nil {
		t.Fatalf("UpdatePlugin(demo): %v", err)
	}
	wantDemo := []string{
		"list --json",
		"check https://github.com/org/demo.git",
		"install https://github.com/org/demo.git",
		"disable demo",
		"list --json",
	}
	if !slices.Equal(calls, wantDemo) {
		t.Fatalf("demo 更新命令序列 = %v, want %v", calls, wantDemo)
	}

	// 2. 启用中的 gitfile 插件（走默认目录回退）：list -> check -> install remoteURL -> list（不调 disable）
	calls = nil
	if _, err := s.UpdatePlugin(ctx, "gitfile-plug"); err != nil {
		t.Fatalf("UpdatePlugin(gitfile-plug): %v", err)
	}
	wantGitfile := []string{
		"list --json",
		"check https://github.com/org/plug.git",
		"install https://github.com/org/plug.git",
		"list --json",
	}
	if !slices.Equal(calls, wantGitfile) {
		t.Fatalf("gitfile-plug 更新命令序列 = %v, want %v", calls, wantGitfile)
	}

	// 3. 本地无远端插件：直接报错且绝对不能调用 check 或 uninstall
	calls = nil
	err = func() error {
		_, err := s.UpdatePlugin(ctx, "local-only")
		return err
	}()
	if err == nil || !strings.Contains(err.Error(), "local-only") {
		t.Fatalf("本地无远端插件应返回清晰错误，得到 %v", err)
	}
	if !slices.Equal(calls, []string{"list --json"}) {
		t.Fatalf("本地无远端插件不得执行 check/uninstall/install：%v", calls)
	}
}

func TestAgyPluginUpdateSkipsDisableForReviewPending(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"review-only", "review-and-off", "explicit-off"} {
		plugDir := filepath.Join(agyConfigDir(home), "plugins", name)
		write(t, filepath.Join(plugDir, ".git", "config"),
			"[remote \"origin\"]\n\turl = https://github.com/org/"+name+".git\n")
	}
	write(t, agyGlobalConfigPath(home), `{
  "plugins": {
    "review-only": {"disabledForReview": true},
    "review-and-off": {"enabled": false, "disabledForReview": true},
    "explicit-off": {"enabled": false}
  }
}`)

	origCmd := runAgyPluginCmd
	origCheck := checkAgyPluginRemote
	t.Cleanup(func() {
		runAgyPluginCmd = origCmd
		checkAgyPluginRemote = origCheck
	})
	checkAgyPluginRemote = func(context.Context, string, string) error { return nil }

	var calls []string
	listJSON := `{"plugins":[` +
		`{"name":"review-only","enabled":false},` +
		`{"name":"review-and-off","enabled":false},` +
		`{"name":"explicit-off","enabled":false}` +
		`]}`
	runAgyPluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "list" {
			return []byte(listJSON), nil
		}
		return []byte(`{}`), nil
	}

	s := mustHarness(New(home), "agy")
	ctx := context.Background()

	// 1. 仅 disabledForReview 或同时带 enabled=false + disabledForReview：更新后不得补跑 disable。
	for _, name := range []string{"review-only", "review-and-off"} {
		calls = nil
		if _, err := s.UpdatePlugin(ctx, name); err != nil {
			t.Fatalf("UpdatePlugin(%s): %v", name, err)
		}
		want := []string{"list --json", "install https://github.com/org/" + name + ".git", "list --json"}
		if !slices.Equal(calls, want) {
			t.Fatalf("待审查插件 %s 更新命令序列 = %v, want %v", name, calls, want)
		}
	}

	// 2. 用户显式禁用（非 disabledForReview）：更新后仍应恢复 disable。
	calls = nil
	if _, err := s.UpdatePlugin(ctx, "explicit-off"); err != nil {
		t.Fatalf("UpdatePlugin(explicit-off): %v", err)
	}
	wantExplicit := []string{"list --json", "install https://github.com/org/explicit-off.git", "disable explicit-off", "list --json"}
	if !slices.Equal(calls, wantExplicit) {
		t.Fatalf("显式禁用插件更新命令序列 = %v, want %v", calls, wantExplicit)
	}

	// 3. list 未返回该插件时的回退路径同样只对显式禁用插件恢复 disable。
	listJSON = `{"plugins":[]}`
	calls = nil
	if _, err := s.UpdatePlugin(ctx, "review-only"); err != nil {
		t.Fatalf("UpdatePlugin(review-only fallback): %v", err)
	}
	if !slices.Equal(calls, []string{"list --json", "install https://github.com/org/review-only.git", "list --json"}) {
		t.Fatalf("回退路径下待审查插件不应调 disable：%v", calls)
	}
	calls = nil
	if _, err := s.UpdatePlugin(ctx, "explicit-off"); err != nil {
		t.Fatalf("UpdatePlugin(explicit-off fallback): %v", err)
	}
	if !slices.Equal(calls, wantExplicit) {
		t.Fatalf("回退路径下显式禁用插件应调 disable：%v", calls)
	}
}

func TestAgyPluginUpdateRemotePrecheckFailsBeforeUninstall(t *testing.T) {
	home := t.TempDir()
	emptyCfg := filepath.Join(t.TempDir(), "gitconfig")
	write(t, emptyCfg, "")
	t.Setenv("GIT_CONFIG_GLOBAL", emptyCfg)
	t.Setenv("GIT_CONFIG_SYSTEM", emptyCfg)

	// 1. 远端不可达：真实 git ls-remote 失败后不得卸载，原插件目录保持原样。
	missingRemote := filepath.Join(t.TempDir(), "does-not-exist.git")
	plugDir := filepath.Join(agyConfigDir(home), "plugins", "net-plug")
	write(t, filepath.Join(plugDir, ".git", "config"), "[remote \"origin\"]\n\turl = "+missingRemote+"\n")
	write(t, filepath.Join(plugDir, "plugin.json"), `{"name":"net-plug"}`)

	origCmd := runAgyPluginCmd
	t.Cleanup(func() { runAgyPluginCmd = origCmd })

	var calls []string
	runAgyPluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "list" {
			return []byte(`{"plugins":[{"name":"net-plug","enabled":true}]}`), nil
		}
		return []byte(`{}`), nil
	}

	s := mustHarness(New(home), "agy")
	if _, err := s.UpdatePlugin(context.Background(), "net-plug"); err == nil {
		t.Fatal("远端不可达时 UpdatePlugin 应返回错误")
	}
	if !slices.Equal(calls, []string{"list --json"}) {
		t.Fatalf("远端预检失败后不得调用 uninstall/install：%v", calls)
	}
	if _, err := os.Stat(filepath.Join(plugDir, "plugin.json")); err != nil {
		t.Fatalf("远端预检失败后原插件文件应完好：%v", err)
	}

	// 2. 远端为真实本地 bare Git 仓库：真实 defaultCheckAgyPluginRemote 应通过并继续更新流程。
	bareRepo := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", bareRepo).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v (%s)", err, out)
	}
	write(t, filepath.Join(plugDir, ".git", "config"), "[remote \"origin\"]\n\turl = "+bareRepo+"\n")
	calls = nil
	if _, err := s.UpdatePlugin(context.Background(), "net-plug"); err != nil {
		t.Fatalf("真实可达远端应通过预检并完成更新：%v", err)
	}
	want := []string{"list --json", "install " + bareRepo, "list --json"}
	if !slices.Equal(calls, want) {
		t.Fatalf("可达远端更新序列 = %v, want %v", calls, want)
	}
}

func TestAgyPluginUpdateRollsBackOnInstallFailure(t *testing.T) {
	home := t.TempDir()
	plugDir := filepath.Join(agyConfigDir(home), "plugins", "demo")
	write(t, filepath.Join(plugDir, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/org/demo.git\n")
	roObj := filepath.Join(plugDir, ".git", "objects", "aa", "bbcc")
	write(t, roObj, "git-object-bytes")
	if err := os.Chmod(roObj, 0o444); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(plugDir, "sub", "data.txt"), "keep-me")
	if err := os.Symlink("sub/data.txt", filepath.Join(plugDir, "link.txt")); err != nil {
		t.Fatal(err)
	}

	origCmd := runAgyPluginCmd
	origCheck := checkAgyPluginRemote
	t.Cleanup(func() {
		runAgyPluginCmd = origCmd
		checkAgyPluginRemote = origCheck
	})
	checkAgyPluginRemote = func(context.Context, string, string) error { return nil }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls []string
	var disableCtxErr error
	runAgyPluginCmd = func(callCtx context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		switch args[0] {
		case "list":
			return []byte(`{"plugins":[{"name":"demo","enabled":false}]}`), nil
		case "install":
			if err := os.RemoveAll(plugDir); err != nil {
				return nil, err
			}
			// 模拟安装中途残留只读子目录半成品并遭遇断网 + 客户端取消上下文
			write(t, filepath.Join(plugDir, "ro-dir", "partial.tmp"), "broken")
			if err := os.Chmod(filepath.Join(plugDir, "ro-dir"), 0o555); err != nil {
				t.Fatal(err)
			}
			cancel()
			return nil, rawError("network dropped mid-install")
		case "disable":
			disableCtxErr = callCtx.Err()
			return []byte(`{}`), nil
		}
		return []byte(`{}`), nil
	}

	s := mustHarness(New(home), "agy")
	_, err := s.UpdatePlugin(ctx, "demo")
	if err == nil || !strings.Contains(err.Error(), "network dropped mid-install") {
		t.Fatalf("安装失败应返回原始错误，实得：%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(plugDir, "ro-dir", "partial.tmp")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("回滚后不应残留只读半成品文件 partial.tmp：%v", statErr)
	}
	if got, readErr := os.ReadFile(filepath.Join(plugDir, "sub", "data.txt")); readErr != nil || string(got) != "keep-me" {
		t.Fatalf("回滚后原文件内容丢失：got=%q err=%v", got, readErr)
	}
	if got, readErr := os.ReadFile(roObj); readErr != nil || string(got) != "git-object-bytes" {
		t.Fatalf("回滚后只读 Git 对象丢失：got=%q err=%v", got, readErr)
	}
	if target, linkErr := os.Readlink(filepath.Join(plugDir, "link.txt")); linkErr != nil || target != "sub/data.txt" {
		t.Fatalf("回滚后符号链接未恢复：target=%q err=%v", target, linkErr)
	}
	wantCalls := []string{
		"list --json",
		"install https://github.com/org/demo.git",
		"disable demo",
	}
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("回滚命令序列 = %v, want %v", calls, wantCalls)
	}
	if disableCtxErr != nil {
		t.Fatalf("恢复禁用状态应使用独立于请求取消的上下文，实得 ctx.Err=%v", disableCtxErr)
	}

	// 符号链接形态的插件目录：卸载删掉链接、安装失败后应恢复原符号链接。
	targetReal := filepath.Join(home, "external-plugin")
	write(t, filepath.Join(targetReal, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/org/sym.git\n")
	symPlug := filepath.Join(agyConfigDir(home), "plugins", "sym")
	if err := os.Symlink(targetReal, symPlug); err != nil {
		t.Fatal(err)
	}
	runAgyPluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "list":
			return []byte(`{"plugins":[{"name":"sym","enabled":true}]}`), nil
		case "install":
			_ = os.Remove(symPlug)
			return nil, rawError("install failed")
		}
		return []byte(`{}`), nil
	}
	if _, err := s.UpdatePlugin(context.Background(), "sym"); err == nil {
		t.Fatal("符号链接插件安装失败应返回错误")
	}
	if gotTarget, err := os.Readlink(symPlug); err != nil || gotTarget != targetReal {
		t.Fatalf("符号链接插件回滚失败：target=%q err=%v", gotTarget, err)
	}

	// 回滚同时失败（恢复禁用状态失败）时应返回本地化 *locales.Error 且不丢失回滚失败原因。
	runAgyPluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "list":
			return []byte(`{"plugins":[{"name":"demo","enabled":false,"path":"rel-plugins/demo"}]}`), nil
		case "install":
			return nil, locales.Err("cfgTimeout")
		case "disable":
			return nil, rawError("config locked")
		}
		return []byte(`{}`), nil
	}
	relPlug := filepath.Join(home, "rel-plugins", "demo")
	write(t, filepath.Join(relPlug, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/org/rel.git\n")
	_, err = s.UpdatePlugin(context.Background(), "demo")
	locErr, ok := errors.AsType[*locales.Error](err)
	if !ok {
		t.Fatalf("回滚失败应返回 *locales.Error，实得 %T: %v", err, err)
	}
	if zh := locErr.In("zh-Hans"); !strings.Contains(zh, "回滚原插件失败") || !strings.Contains(zh, "config locked") {
		t.Fatalf("中文回滚报错缺少原因：%q", zh)
	}
	if en := locErr.In("en"); !strings.Contains(en, "failed to roll back original plugin") || !strings.Contains(en, "config locked") {
		t.Fatalf("英文回滚报错缺少原因：%q", en)
	}
}

func TestAgyPluginLocalBinPathFallback(t *testing.T) {
	home := t.TempDir()
	localBin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(localBin, 0o755); err != nil {
		t.Fatal(err)
	}
	envLog := filepath.Join(home, "env.log")
	agy := filepath.Join(localBin, "agy")
	script := `#!/bin/sh
printf '%s|%s|%s\n' "$HOME" "$BROWSER" "$*" > '` + envLog + `'
echo '{"plugins":[{"name":"local-bin-plug","enabled":true}]}'
`
	if err := os.WriteFile(agy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_AGY_BIN", "")
	t.Setenv("PATH", "/usr/bin:/bin")

	s := mustHarness(New(home), "agy")
	got, err := s.ListPlugins(context.Background())
	if err != nil {
		t.Fatalf("PATH 不含 ~/.local/bin 时应自动补齐并找到 agy：%v", err)
	}
	want := []Plugin{{Name: "local-bin-plug", Enabled: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("ListPlugins = %+v, want %+v", got, want)
	}
	b, err := os.ReadFile(envLog)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(b)) != home+"|true|plugin list --json" {
		t.Fatalf("agy 进程环境不符：%q", string(b))
	}
}

func TestAgyHooksCRUDAndScopes(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	pluginHooks := filepath.Join(agyConfigDir(home), "plugins", "myplug", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(pluginHooks), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pluginHooks, []byte(`{"plug-hook":{"SessionStart":[{"type":"command","command":"echo hi"}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	s := mustHarness(New(home), "agy")
	view, err := s.SaveHook(cwd, HookDraft{
		Name:    "guard",
		Scope:   "user",
		Enabled: true,
		Event:   "PreToolUse",
		Matcher: "run_command",
		Command: "echo check",
		Timeout: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Hooks) != 2 {
		t.Fatalf("expected user + plugin hooks, got %+v", view.Hooks)
	}
	view, err = s.SetHookEnabled(cwd, "user", "guard", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range view.Hooks {
		if h.Name == "guard" && h.Enabled {
			t.Fatal("expected guard to be disabled")
		}
	}
	if _, err := s.SetHookEnabled(cwd, "plugin", "plug-hook", false); err == nil {
		t.Fatal("expected plugin hook toggle to fail")
	}
	if _, err := s.DeleteHook(cwd, "user", "guard", ""); err == nil {
		t.Fatal("没带 rev 也删了")
	}
	view, err = s.DeleteHook(cwd, "user", "guard", hookRevOf(view, "guard"))
	if err != nil || len(view.Hooks) != 1 || view.Hooks[0].Scope != "plugin" {
		t.Fatalf("DeleteHook: %+v err=%v", view.Hooks, err)
	}
}

func TestAgyHooksWorkspaceRootAndPluginFiltering(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	subDir := filepath.Join(repo, "pkg", "sub")
	for _, d := range []string{
		filepath.Join(repo, ".git"),
		subDir,
		filepath.Join(repo, ".agents"),
		filepath.Join(repo, ".agents", "plugins", "ws-plug"),
		filepath.Join(agyConfigDir(home), "plugins", "enabled-plug"),
		filepath.Join(agyConfigDir(home), "plugins", "disabled-plug"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(repo, ".agents", "hooks.json"),
		`{"proj-hook":{"SessionStart":[{"type":"command","command":"echo proj"}]}}`)
	write(t, filepath.Join(repo, ".agents", "plugins", "ws-plug", "hooks.json"),
		`{"ws-plug-hook":{"Stop":[{"type":"command","command":"echo ws-plug"}]}}`)
	write(t, filepath.Join(agyConfigDir(home), "plugins", "enabled-plug", "hooks.json"),
		`{"enabled-hook":{"SessionStart":[{"type":"command","command":"echo enabled"}]}}`)
	write(t, filepath.Join(agyConfigDir(home), "plugins", "disabled-plug", "hooks.json"),
		`{"disabled-hook":{"SessionStart":[{"type":"command","command":"echo disabled"}]}}`)
	write(t, agyGlobalConfigPath(home), `{"plugins":{"disabled-plug":{"enabled":false}}}`)

	s := mustHarness(New(home), "agy")
	view, err := s.ReadHooks(subDir)
	if err != nil {
		t.Fatal(err)
	}
	wantProjectPath := filepath.Join(repo, ".agents", "hooks.json")
	if view.ProjectPath != wantProjectPath {
		t.Fatalf("ProjectPath = %q, want %q", view.ProjectPath, wantProjectPath)
	}
	var names []string
	for _, h := range view.Hooks {
		names = append(names, h.Scope+":"+h.Plugin+":"+h.Name)
	}
	for _, want := range []string{"project::proj-hook", "plugin:enabled-plug:enabled-hook", "plugin:ws-plug:ws-plug-hook"} {
		if !slices.Contains(names, want) {
			t.Errorf("缺少预期 hook %q，实际：%v", want, names)
		}
	}
	if slices.Contains(names, "plugin:disabled-plug:disabled-hook") {
		t.Errorf("已停用插件的 hook 不应出现：%v", names)
	}

	// 从子目录保存 project hook 必须落到工作区根目录的 hooks.json。
	if _, err := s.SaveHook(subDir, HookDraft{
		Name:    "added-from-sub",
		Scope:   "project",
		Enabled: true,
		Event:   "Stop",
		Command: "echo sub",
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := readJSONMap(wantProjectPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["added-from-sub"]; !ok {
		t.Fatalf("从子目录保存的 project hook 未写入工作区根目录：%v", raw)
	}
}

func TestAgyHooksAgentPlugins11AndBOMAndDisabledForReview(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/master\n")

	// 1. 根目录 Agent Plugins 1.1 hooks.json（含 UTF-8 BOM、args、timeout_seconds、UserPromptSubmit、未知事件与空命令 handler）
	write(t, filepath.Join(agyConfigDir(home), "plugins", "spec-root", "hooks.json"), "\xEF\xBB\xBF"+`{
  "$schema": "https://agent-plugins.org/schemas/1.1.0/hooks.schema.json",
  "hooks": {
    "PreToolUse": [
      {"command": "", "matcher": "Ignored"},
      {"command": "./check.sh", "args": ["--strict", "a b"], "matcher": "Bash", "timeout_seconds": 15}
    ],
    "UserPromptSubmit": [
      {
        "hooks": [
          {"command": "./prompt.sh", "args": ["--check"]},
          {"command": "./prompt2.sh", "timeout_seconds": 1e20}
        ]
      }
    ],
    "Stop": [
      {"command": "echo", "args": ["done"]}
    ],
    "BogusEvent": [
      {"command": "echo", "args": ["ignored"]}
    ]
  }
}`)

	// 2. 子目录 hooks/hooks.json（嵌套 matcher 组 + UTF-8 BOM）
	write(t, filepath.Join(agyConfigDir(home), "plugins", "spec-subdir", "hooks", "hooks.json"), "\xEF\xBB\xBF"+`{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Edit",
        "hooks": [
          {"type": "command", "command": "echo edit-guard", "timeout": 12}
        ]
      }
    ]
  }
}`)

	// 3. 同时存在 hooks.json 与 hooks/hooks.json 时按 agy 1.6.2 优先读取根目录 hooks.json
	write(t, filepath.Join(agyConfigDir(home), "plugins", "prefer-root", "hooks.json"),
		`{"root-wins":{"Stop":[{"type":"command","command":"echo root"}]}}`)
	write(t, filepath.Join(agyConfigDir(home), "plugins", "prefer-root", "hooks", "hooks.json"),
		`{"$schema":"https://agent-plugins.org/schemas/1.1.0/hooks.schema.json","hooks":{"Stop":[{"command":"echo sub"}]}}`)

	// 4. disabledForReview: true（未写 enabled）插件必须被过滤
	write(t, filepath.Join(agyConfigDir(home), "plugins", "pending-review", "hooks.json"),
		`{"$schema":"https://agent-plugins.org/schemas/1.1.0/hooks.schema.json","hooks":{"Stop":[{"command":"echo blocked"}]}}`)
	write(t, agyGlobalConfigPath(home), `{"plugins":{"pending-review":{"disabledForReview":true}}}`)

	// 5. 工作区插件 hooks/hooks.json
	write(t, filepath.Join(repo, ".agents", "plugins", "ws-spec", "hooks", "hooks.json"),
		`{"$schema":"https://agent-plugins.org/schemas/1.1.0/hooks.schema.json","hooks":{"SessionStart":[{"command":"./init.sh"}]}}`)

	s := mustHarness(New(home), "agy")
	view, err := s.ReadHooks(repo)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]HookEntry{}
	for _, h := range view.Hooks {
		key := h.Plugin + ":" + h.Name
		if h.Name == "hooks" {
			t.Fatalf("不应把 Agent Plugins 1.1 的顶层 hooks 误解析为条目名 \"hooks\"：%+v", h)
		}
		if h.Plugin == "pending-review" {
			t.Fatalf("disabledForReview 插件的 hook 不应暴露：%+v", h)
		}
		if !h.ReadOnly || h.Scope != "plugin" {
			t.Fatalf("插件 hook 必须为只读 plugin 作用域：%+v", h)
		}
		byKey[key] = h
	}

	pre, ok := byKey["spec-root:PreToolUse#1"]
	if !ok || pre.Matcher != "Bash" || pre.Timeout != 15 || pre.Command != `./check.sh --strict "a b"` || pre.CommandCount != 1 {
		t.Fatalf("spec-root PreToolUse 解析异常：ok=%v %+v", ok, pre)
	}
	if prompt, ok := byKey["spec-root:UserPromptSubmit#1"]; !ok || prompt.Event != "UserPromptSubmit" || prompt.Command != "./prompt.sh --check" ||
		prompt.CommandCount != 2 || len(prompt.UserPromptSubmit) != 2 ||
		prompt.UserPromptSubmit[1].Command != "./prompt2.sh" || prompt.UserPromptSubmit[1].Timeout != 0 {
		t.Fatalf("spec-root UserPromptSubmit 多命令及超大超时保护解析异常：ok=%v %+v", ok, prompt)
	}
	if stop, ok := byKey["spec-root:Stop#1"]; !ok || stop.Command != "echo done" {
		t.Fatalf("spec-root Stop 解析异常：ok=%v %+v", ok, stop)
	}
	if _, bogus := byKey["spec-root:BogusEvent#1"]; bogus {
		t.Fatalf("未知 Agent Plugins 事件应被忽略：%+v", byKey["spec-root:BogusEvent#1"])
	}
	if sub, ok := byKey["spec-subdir:PreToolUse#1"]; !ok || sub.Matcher != "Edit" || sub.Command != "echo edit-guard" || sub.Timeout != 12 {
		t.Fatalf("spec-subdir hooks/hooks.json 解析异常：ok=%v %+v", ok, sub)
	}
	if rootWin, ok := byKey["prefer-root:root-wins"]; !ok || rootWin.Command != "echo root" {
		t.Fatalf("根目录 hooks.json 应优先于 hooks/hooks.json：%+v", byKey)
	}
	if _, dup := byKey["prefer-root:Stop#1"]; dup {
		t.Fatalf("根目录 hooks.json 存在时不应重复加载 hooks/hooks.json：%+v", byKey)
	}
	if ws, ok := byKey["ws-spec:SessionStart#1"]; !ok || ws.Command != "./init.sh" {
		t.Fatalf("工作区插件 hooks/hooks.json 未加载：ok=%v %+v", ok, ws)
	}
}

func TestAgyHooksSavePartialMergePreservesExtraEventsAndMatchers(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	userHooks := agyUserHooksPath(home)
	write(t, userHooks, `{
  "multi": {
    "enabled": true,
    "note": "keep-meta",
    "PreToolUse": [
      {
        "matcher": "run_command",
        "hooks": [
          {"type": "command", "command": "echo first", "timeout": 15, "custom": "keep-cmd"},
          {"type": "command", "command": "echo second", "timeout": 5}
        ]
      },
      {
        "matcher": "write_file",
        "hooks": [
          {"type": "command", "command": "echo write-guard"}
        ]
      }
    ],
    "Stop": [
      {"type": "command", "command": "echo stop-1"},
      {"type": "command", "command": "echo stop-2"}
    ]
  }
}`)

	s := mustHarness(New(home), "agy")
	// 1. 修改 PreToolUse 的首条命令与 matcher，保留多余 matcher/command、Stop 事件与未知字段。
	if _, err := s.SaveHook(cwd, HookDraft{
		OriginalName: "multi",
		OriginalRev:  listedHookRev(t, s, cwd, "multi"),
		Name:         "multi",
		Scope:        "user",
		Enabled:      false,
		Event:        "PreToolUse",
		Matcher:      "read_file",
		Command:      "echo updated-first",
		Timeout:      0,
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := readJSONMap(userHooks)
	if err != nil {
		t.Fatal(err)
	}
	entry := subMap(raw, "multi")
	if entry == nil || entry["enabled"] != false || entry["note"] != "keep-meta" {
		t.Fatalf("顶层字段异常：%v", entry)
	}
	pre, _ := entry["PreToolUse"].([]any)
	if len(pre) != 2 {
		t.Fatalf("PreToolUse matcher 数量应保留 2 条，得到 %d", len(pre))
	}
	m0, _ := pre[0].(map[string]any)
	if m0["matcher"] != "read_file" {
		t.Fatalf("第一个 matcher 未更新：%v", m0)
	}
	hooks0, _ := m0["hooks"].([]any)
	if len(hooks0) != 2 {
		t.Fatalf("第一个 matcher 的 hooks 数量应保留 2 条，得到 %d", len(hooks0))
	}
	h0, _ := hooks0[0].(map[string]any)
	if h0["command"] != "echo updated-first" || h0["custom"] != "keep-cmd" {
		t.Fatalf("第一条 command 合并异常：%v", h0)
	}
	if _, hasTimeout := h0["timeout"]; hasTimeout {
		t.Fatalf("timeout=0 时应移除旧 timeout：%v", h0)
	}
	h1, _ := hooks0[1].(map[string]any)
	if h1["command"] != "echo second" {
		t.Fatalf("第二条 command 应原样保留：%v", h1)
	}
	m1, _ := pre[1].(map[string]any)
	if m1["matcher"] != "write_file" {
		t.Fatalf("第二个 matcher 应原样保留：%v", m1)
	}
	stops, _ := entry["Stop"].([]any)
	if len(stops) != 2 {
		t.Fatalf("Stop 事件应原样保留 2 条，得到 %v", stops)
	}

	// 2. 重命名并修改 Stop 首条命令，PreToolUse 与 Stop 第二条仍须保留。
	if _, err := s.SaveHook(cwd, HookDraft{
		OriginalName: "multi",
		OriginalRev:  listedHookRev(t, s, cwd, "multi"),
		Name:         "multi-renamed",
		Scope:        "user",
		Enabled:      true,
		Event:        "Stop",
		Command:      "echo stop-updated",
		Timeout:      20,
	}); err != nil {
		t.Fatal(err)
	}
	raw, err = readJSONMap(userHooks)
	if err != nil {
		t.Fatal(err)
	}
	if _, oldExists := raw["multi"]; oldExists {
		t.Fatal("重命名后旧键 multi 应已删除")
	}
	renamed := subMap(raw, "multi-renamed")
	if renamed == nil || renamed["note"] != "keep-meta" {
		t.Fatalf("重命名后元数据丢失：%v", renamed)
	}
	if preAfter, _ := renamed["PreToolUse"].([]any); len(preAfter) != 2 {
		t.Fatalf("重命名后 PreToolUse 应保留 2 条，得到 %v", preAfter)
	}
	stopsAfter, _ := renamed["Stop"].([]any)
	if len(stopsAfter) != 2 {
		t.Fatalf("重命名后 Stop 应保留 2 条，得到 %v", stopsAfter)
	}
	s0, _ := stopsAfter[0].(map[string]any)
	s1, _ := stopsAfter[1].(map[string]any)
	if s0["command"] != "echo stop-updated" || s1["command"] != "echo stop-2" {
		t.Fatalf("Stop 合并结果不符：%v", stopsAfter)
	}
}

func TestAgySidecarsDiscoverAndToggle(t *testing.T) {
	home := t.TempDir()
	userSC := filepath.Join(agyConfigDir(home), "sidecars", "indexer", "sidecar.json")
	plugSC := filepath.Join(agyConfigDir(home), "plugins", "ext", "sidecars", "watcher", "sidecar.json")
	for _, p := range []string{userSC, plugSC} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(userSC, []byte(`{"display_name":"Indexer","command":"idx","restart_policy":"on-failure"}`), 0o644)
	_ = os.WriteFile(plugSC, []byte(`{"display_name":"Watcher","builtin":"watch"}`), 0o644)
	_ = os.WriteFile(agyGlobalConfigPath(home), []byte(`{"keepOther":true}`), 0o644)

	s := mustHarness(New(home), "agy")
	list, err := s.ListSidecars()
	if err != nil || len(list) != 2 {
		t.Fatalf("ListSidecars: %+v err=%v", list, err)
	}
	proj := "proj-1"
	list, err = s.SetSidecarEnabled("ext/watcher", true, &proj)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, sc := range list {
		if sc.ID == "ext/watcher" && sc.Enabled && sc.ProjectID == "proj-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected ext/watcher enabled with proj-1, got %+v", list)
	}
	raw, _ := readJSONMap(agyGlobalConfigPath(home))
	if raw["keepOther"] != true {
		t.Fatal("config.json unknown key was lost")
	}
}

func testOrchestratorCatalog() agyparse.ModelCatalog {
	return agyparse.ModelCatalog{
		Models: []agyparse.BaseModel{
			{
				ID:                    "gemini-4-neon",
				DisplayName:           "Gemini 4 Neon",
				DefaultEffort:         "high",
				SupportedEffortLevels: []string{"low", "medium", "high", "xhigh"},
				Variants: []agyparse.ModelVariant{
					{ID: "gemini-4-neon-low", DisplayName: "Gemini 4 Neon (Low)"},
					{ID: "gemini-4-neon-medium", DisplayName: "Gemini 4 Neon (Medium)"},
					{ID: "gemini-4-neon-high", DisplayName: "Gemini 4 Neon (High)"},
					{ID: "gemini-4-neon-xhigh", DisplayName: "Gemini 4 Neon (Extra High)"},
				},
			},
			{
				ID:                    "gemini-4-carbon",
				DisplayName:           "Gemini 4 Carbon",
				DefaultEffort:         "medium",
				SupportedEffortLevels: []string{"low", "medium", "high"},
				Variants: []agyparse.ModelVariant{
					{ID: "gemini-4-carbon-low", DisplayName: "Gemini 4 Carbon (Low)"},
					{ID: "gemini-4-carbon-medium", DisplayName: "Gemini 4 Carbon (Medium)"},
					{ID: "gemini-4-carbon-high", DisplayName: "Gemini 4 Carbon (High)"},
				},
			},
			{
				ID:                    "gemini-4-flash",
				DisplayName:           "Gemini 4 Flash",
				DefaultEffort:         "medium",
				SupportedEffortLevels: []string{"low", "medium"},
				Variants: []agyparse.ModelVariant{
					{ID: "gemini-4-flash-low", DisplayName: "Gemini 4 Flash (Low)"},
					{ID: "gemini-4-flash-medium", DisplayName: "Gemini 4 Flash (Medium)"},
				},
			},
			{
				ID:          "gemini-pro-orchestrator-neon",
				DisplayName: "Orchestrator (Neon)",
			},
		},
	}
}

func strPtr(s string) *string { return &s }

func TestAgySettingsOrchestratorStructuredPatch(t *testing.T) {
	home := t.TempDir()
	path := agyparse.SettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{"orchestrator":{"planner":"Gemini 4 Neon (Medium)","executor":"My Custom Executor"}}`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) { return testOrchestratorCatalog(), nil },
	}), "agy")
	got, err := s.ReadAgySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Orchestrator.Planner != "Gemini 4 Neon (Medium)" ||
		got.Orchestrator.PlannerModel != "gemini-4-neon" ||
		got.Orchestrator.PlannerEffort != "medium" {
		t.Fatalf("planner read mismatch: %+v", got.Orchestrator)
	}
	if got.Orchestrator.Executor != "My Custom Executor" || got.Orchestrator.ExecutorModel != "" {
		t.Fatalf("custom executor should preserve raw string with empty resolved model: %+v", got.Orchestrator)
	}

	updated, err := s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{ExecutorModel: strPtr("gemini-4-carbon")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.Planner != "Gemini 4 Neon (Medium)" ||
		updated.Orchestrator.Executor != "Gemini 4 Carbon (High)" ||
		updated.Orchestrator.ExecutorModel != "gemini-4-carbon" ||
		updated.Orchestrator.ExecutorEffort != "high" {
		t.Fatalf("after executorModel update: %+v", updated.Orchestrator)
	}

	updated, err = s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("gemini-4-carbon")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.Planner != "Gemini 4 Carbon (Medium)" || updated.Orchestrator.PlannerEffort != "medium" {
		t.Fatalf("expected compatible effort preserved: %+v", updated.Orchestrator)
	}

	updated, err = s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerEffort: strPtr("low")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.Planner != "Gemini 4 Carbon (Low)" || updated.Orchestrator.PlannerEffort != "low" {
		t.Fatalf("after plannerEffort update: %+v", updated.Orchestrator)
	}

	if _, err := s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("gemini-pro-orchestrator-neon")},
	}); err == nil {
		t.Fatal("expected orchestrator preset to be rejected as plannerModel")
	}

	updated, err = s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.Planner != "" || updated.Orchestrator.Executor != "Gemini 4 Carbon (High)" {
		t.Fatalf("after clearing planner: %+v", updated.Orchestrator)
	}
	updated, err = s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{ExecutorModel: strPtr("")},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := readJSONMap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := raw["orchestrator"]; exists {
		t.Fatalf("expected orchestrator key deleted when both empty, got %v", raw["orchestrator"])
	}

	updated, err = s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{
			PlannerModel:  strPtr("gemini-4-neon"),
			PlannerEffort: strPtr("xhigh"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, err = s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("gemini-4-flash")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.Planner != "Gemini 4 Flash (Low)" || updated.Orchestrator.PlannerEffort != "low" {
		t.Fatalf("expected fallback to first supported effort when high is unsupported: %+v", updated.Orchestrator)
	}

	updated, err = s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{Planner: strPtr("Gemini 4 Neon (High)")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.PlannerModel != "gemini-4-neon" || updated.Orchestrator.PlannerEffort != "high" {
		t.Fatalf("legacy raw planner patch mismatch: %+v", updated.Orchestrator)
	}
}

func TestAgySettingsCatalogLoadedLazily(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()
	calls := 0
	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) {
			calls++
			return testOrchestratorCatalog(), nil
		},
	}), "agy")
	if _, err := s.ReadAgySettings(ctx); err != nil {
		t.Fatal(err)
	}
	sandbox := true
	if _, err := s.UpdateAgySettings(ctx, AgySettingsPatch{EnableTerminalSandbox: &sandbox}); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("expected 0 catalog loads when orchestrator untouched/empty, got %d", calls)
	}
	if _, err := s.UpdateAgySettings(ctx, AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("gemini-4-carbon")},
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 memoized catalog load for orchestrator update, got %d", calls)
	}
}

func TestAgyParseGitOriginURLAndArgGuard(t *testing.T) {
	cfg := []byte(`[remote "origin"]
	url = "https://github.com/"org/repo.git # comment
`)
	if got := parseGitOriginURL(cfg); got != "https://github.com/org/repo.git" {
		t.Fatalf("混合引号解析失败：%q", got)
	}
	for _, bad := range []string{
		"[remote \"origin\"]\n\turl = --help\n",
		"[remote \"origin\"]\n\turl = \"https://example.com/a\\nb\"\n",
		"[remote \"origin\"]\n\turl = \"unclosed\n",
	} {
		if got := parseGitOriginURL([]byte(bad)); got != "" {
			t.Fatalf("畸形/危险 URL %q 不应通过，got=%q", bad, got)
		}
	}
	st := mustHarness(New(t.TempDir()), "agy")
	if _, err := st.UpdatePlugin(context.Background(), "--help"); err == nil {
		t.Fatal("前导 '-' 插件名应被拒绝")
	}
	if _, err := st.InstallPlugin(context.Background(), "-x"); err == nil {
		t.Fatal("前导 '-' 安装目标应被拒绝")
	}
}

func TestAgyInstallSource(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/org/p.git":   "https://github.com/org/p.git",
		"git@github.com:org/p.git":       "https://github.com/org/p.git",
		"ssh://git@github.com/org/p.git": "https://github.com/org/p.git",
		"/srv/plugins/p":                 "/srv/plugins/p",
		"https://gitlab.com/org/p.git":   "",
		"git@example.com:org/p.git":      "",
		"":                               "",
	} {
		if got := agyInstallSource(remote); got != want {
			t.Errorf("%q → %q, want %q", remote, got, want)
		}
	}
}

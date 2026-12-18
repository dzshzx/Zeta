package claudecfg

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
)

func TestAgySettingsRoundTripAndProxyPasswordRedaction(t *testing.T) {
	home := t.TempDir()
	path := agySettingsPath(home)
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
	s := New(home).ForHarness("agy")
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
	s := New(home).ForHarness("agy")
	ctx := context.Background()
	want := []AgyPlugin{{Name: "demo", Version: "1.0.0", Enabled: false, Source: "market"}}
	for _, tc := range []struct {
		name string
		op   func() ([]AgyPlugin, error)
		cmd  string
	}{
		{"停用", func() ([]AgyPlugin, error) { return s.SetPluginEnabled(ctx, " demo ", false) }, "plugin disable demo"},
		{"启用", func() ([]AgyPlugin, error) { return s.SetPluginEnabled(ctx, "demo", true) }, "plugin enable demo"},
		{"安装", func() ([]AgyPlugin, error) { return s.InstallPlugin(ctx, "extra@market") }, "plugin install extra@market"},
		{"卸载", func() ([]AgyPlugin, error) { return s.UninstallPlugin(ctx, "extra") }, "plugin uninstall extra"},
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
	write(t, filepath.Join(customPath, ".git", "config"), "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = https://example.com/org/demo.git\n")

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
	t.Cleanup(func() { runAgyPluginCmd = orig })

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

	s := New(home).ForHarness("agy")
	ctx := context.Background()

	// 1. 禁用中的带远端插件：list -> uninstall -> install remoteURL -> disable -> list
	if _, err := s.UpdatePlugin(ctx, "demo"); err != nil {
		t.Fatalf("UpdatePlugin(demo): %v", err)
	}
	wantDemo := []string{
		"list --json",
		"uninstall demo",
		"install https://example.com/org/demo.git",
		"disable demo",
		"list --json",
	}
	if !slices.Equal(calls, wantDemo) {
		t.Fatalf("demo 更新命令序列 = %v, want %v", calls, wantDemo)
	}

	// 2. 启用中的 gitfile 插件（走默认目录回退）：list -> uninstall -> install remoteURL -> list（不调 disable）
	calls = nil
	if _, err := s.UpdatePlugin(ctx, "gitfile-plug"); err != nil {
		t.Fatalf("UpdatePlugin(gitfile-plug): %v", err)
	}
	wantGitfile := []string{
		"list --json",
		"uninstall gitfile-plug",
		"install git@github.com:org/plug.git",
		"list --json",
	}
	if !slices.Equal(calls, wantGitfile) {
		t.Fatalf("gitfile-plug 更新命令序列 = %v, want %v", calls, wantGitfile)
	}

	// 3. 本地无远端插件：直接报错且绝对不能调用 uninstall
	calls = nil
	err := func() error {
		_, err := s.UpdatePlugin(ctx, "local-only")
		return err
	}()
	if err == nil || !strings.Contains(err.Error(), "local-only") {
		t.Fatalf("本地无远端插件应返回清晰错误，得到 %v", err)
	}
	if !slices.Equal(calls, []string{"list --json"}) {
		t.Fatalf("本地无远端插件不得执行 uninstall 或 install：%v", calls)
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

	s := New(home).ForHarness("agy")
	got, err := s.ListPlugins(context.Background())
	if err != nil {
		t.Fatalf("PATH 不含 ~/.local/bin 时应自动补齐并找到 agy：%v", err)
	}
	want := []AgyPlugin{{Name: "local-bin-plug", Enabled: true}}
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

	s := New(home).ForHarness("agy")
	view, err := s.SaveHook(cwd, AgyHookDraft{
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
	view, err = s.DeleteHook(cwd, "user", "guard")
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

	s := New(home).ForHarness("agy")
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
	if _, err := s.SaveHook(subDir, AgyHookDraft{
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

	s := New(home).ForHarness("agy")
	// 1. 修改 PreToolUse 的首条命令与 matcher，保留多余 matcher/command、Stop 事件与未知字段。
	if _, err := s.SaveHook(cwd, AgyHookDraft{
		OriginalName: "multi",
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
	if _, err := s.SaveHook(cwd, AgyHookDraft{
		OriginalName: "multi",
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

	s := New(home).ForHarness("agy")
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

func testOrchestratorCatalog() agystore.ModelCatalog {
	return agystore.ModelCatalog{
		Models: []agystore.BaseModel{
			{
				ID:                    "gemini-4-neon",
				DisplayName:           "Gemini 4 Neon",
				DefaultEffort:         "high",
				SupportedEffortLevels: []string{"low", "medium", "high", "xhigh"},
				Variants: []agystore.ModelVariant{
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
				Variants: []agystore.ModelVariant{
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
				Variants: []agystore.ModelVariant{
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
	path := agySettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{"orchestrator":{"planner":"Gemini 4 Neon (Medium)","executor":"My Custom Executor"}}`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	s := NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agystore.ModelCatalog, error) { return testOrchestratorCatalog(), nil },
	}).ForHarness("agy")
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
	s := NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agystore.ModelCatalog, error) {
			calls++
			return testOrchestratorCatalog(), nil
		},
	}).ForHarness("agy")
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

func TestAgyRejectsClaudeExclusivePermissionExtras(t *testing.T) {
	home := t.TempDir()
	s := New(home).ForHarness("agy")
	if _, err := s.SetAutoModeView(PermissionsQuery{}, &AutoModeConfig{Allow: []string{"Bash"}}); err == nil {
		t.Fatal("agy 不应允许写入 autoMode")
	}
	if _, err := s.SetAdditionalDirectoriesView(PermissionsQuery{}, []string{"/tmp"}); err == nil {
		t.Fatal("agy 不应允许写入 additionalDirectories")
	}
	if _, err := s.SetDisableBypassPermissionsModeView(PermissionsQuery{}, "disable"); err == nil {
		t.Fatal("agy 不应允许写入 disableBypassPermissionsMode")
	}
	if _, err := os.Stat(agySettingsPath(home)); !os.IsNotExist(err) {
		t.Fatalf("被拒后不应写出 agy settings.json，err=%v", err)
	}
}

func TestAgyParseGitOriginURLAndArgGuard(t *testing.T) {
	cfg := []byte(`[remote "origin"]
	url = "https://example.com/"org/repo.git # comment
`)
	if got := parseGitOriginURL(cfg); got != "https://example.com/org/repo.git" {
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
	st := New(t.TempDir()).ForHarness("agy")
	if _, err := st.UpdatePlugin(context.Background(), "--help"); err == nil {
		t.Fatal("前导 '-' 插件名应被拒绝")
	}
	if _, err := st.InstallPlugin(context.Background(), "-x"); err == nil {
		t.Fatal("前导 '-' 安装目标应被拒绝")
	}
}

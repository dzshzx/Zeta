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
	s := New(home).ForHarness("agy")
	got, err := s.ReadAgySettings()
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
	updated, err := s.UpdateAgySettings(AgySettingsPatch{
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

	// 显式清除密码。
	cleared, err := s.UpdateAgySettings(AgySettingsPatch{
		SandboxProxy: &AgySandboxProxyPatch{ClearPassword: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cleared.SandboxProxy.HasPassword {
		t.Fatal("expected HasPassword=false after ClearPassword")
	}

	// 可信工作区更新后返回值必须立刻反映新列表；未传时保留原列表；传空切片时清空。
	ws := []string{"/w/a", " /w/b ", "/w/a"}
	withWS, err := s.UpdateAgySettings(AgySettingsPatch{TrustedWorkspaces: &ws})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(withWS.TrustedWorkspaces, []string{"/w/a", "/w/b"}) {
		t.Fatalf("expected updated TrustedWorkspaces returned immediately, got %+v", withWS.TrustedWorkspaces)
	}
	g1 := true
	keptWS, err := s.UpdateAgySettings(AgySettingsPatch{UseG1Credits: &g1})
	if err != nil {
		t.Fatal(err)
	}
	if !keptWS.UseG1Credits || !slices.Equal(keptWS.TrustedWorkspaces, []string{"/w/a", "/w/b"}) {
		t.Fatalf("expected TrustedWorkspaces preserved when nil, got %+v", keptWS)
	}
	emptyWS := []string{}
	clearedWS, err := s.UpdateAgySettings(AgySettingsPatch{TrustedWorkspaces: &emptyWS})
	if err != nil {
		t.Fatal(err)
	}
	if len(clearedWS.TrustedWorkspaces) != 0 {
		t.Fatalf("expected TrustedWorkspaces cleared on empty slice, got %+v", clearedWS.TrustedWorkspaces)
	}
}

func TestAgyPluginsRunnerMock(t *testing.T) {
	orig := runAgyPluginCmd
	t.Cleanup(func() { runAgyPluginCmd = orig })

	var calls [][]string
	plugins := []AgyPlugin{{Name: "demo", Version: "1.0.0", Enabled: true}}
	runAgyPluginCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, slices.Clone(args))
		switch args[0] {
		case "disable":
			plugins[0].Enabled = false
			return nil, nil
		case "install":
			plugins = append(plugins, AgyPlugin{Name: args[1], Enabled: true})
			return nil, nil
		case "uninstall":
			plugins = plugins[:1]
			return nil, nil
		default:
			return json.Marshal(plugins)
		}
	}

	s := New(t.TempDir()).ForHarness("agy")
	got, err := s.SetPluginEnabled(context.Background(), "demo", false)
	if err != nil || len(got) != 1 || got[0].Enabled {
		t.Fatalf("SetPluginEnabled: %+v err=%v", got, err)
	}
	got, err = s.InstallPlugin(context.Background(), "extra")
	if err != nil || len(got) != 2 {
		t.Fatalf("InstallPlugin: %+v err=%v", got, err)
	}
	got, err = s.UninstallPlugin(context.Background(), "extra")
	if err != nil || len(got) != 1 {
		t.Fatalf("UninstallPlugin: %+v err=%v", got, err)
	}
	if len(calls) < 6 {
		t.Fatalf("expected plugin CLI calls, got %v", calls)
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

	s := New(home).ForHarness("agy").WithAgyCatalog(testOrchestratorCatalog)
	got, err := s.ReadAgySettings()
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

	// 单改 executorModel 不覆盖 planner；从未解析状态选 carbon 默认走 high。
	updated, err := s.UpdateAgySettings(AgySettingsPatch{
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

	// 改 plannerModel 为 carbon，沿用原兼容 effort (medium)。
	updated, err = s.UpdateAgySettings(AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("gemini-4-carbon")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.Planner != "Gemini 4 Carbon (Medium)" || updated.Orchestrator.PlannerEffort != "medium" {
		t.Fatalf("expected compatible effort preserved: %+v", updated.Orchestrator)
	}

	// 单改 plannerEffort 为 low。
	updated, err = s.UpdateAgySettings(AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerEffort: strPtr("low")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.Planner != "Gemini 4 Carbon (Low)" || updated.Orchestrator.PlannerEffort != "low" {
		t.Fatalf("after plannerEffort update: %+v", updated.Orchestrator)
	}

	// 拒绝把 Orchestrator 预设设为 plannerModel。
	if _, err := s.UpdateAgySettings(AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("gemini-pro-orchestrator-neon")},
	}); err == nil {
		t.Fatal("expected orchestrator preset to be rejected as plannerModel")
	}

	// 置空 plannerModel 删除 planner，executor 保留；再置空 executorModel 删除顶层 orchestrator 键。
	updated, err = s.UpdateAgySettings(AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Orchestrator.Planner != "" || updated.Orchestrator.Executor != "Gemini 4 Carbon (High)" {
		t.Fatalf("after clearing planner: %+v", updated.Orchestrator)
	}
	updated, err = s.UpdateAgySettings(AgySettingsPatch{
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

	// 兼容旧式原始 planner/executor 字符串 patch。
	updated, err = s.UpdateAgySettings(AgySettingsPatch{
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
	calls := 0
	s := New(home).ForHarness("agy").WithAgyCatalog(func() agystore.ModelCatalog {
		calls++
		return testOrchestratorCatalog()
	})
	if _, err := s.ReadAgySettings(); err != nil {
		t.Fatal(err)
	}
	sandbox := true
	if _, err := s.UpdateAgySettings(AgySettingsPatch{EnableTerminalSandbox: &sandbox}); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("expected 0 catalog loads when orchestrator untouched/empty, got %d", calls)
	}
	if _, err := s.UpdateAgySettings(AgySettingsPatch{
		Orchestrator: &AgyOrchestratorPatch{PlannerModel: strPtr("gemini-4-carbon")},
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 memoized catalog load for orchestrator update, got %d", calls)
	}
}

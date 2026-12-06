package configrpc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
)

func testAgyCatalog() agystore.ModelCatalog {
	return agystore.ModelCatalog{Models: []agystore.BaseModel{{
		ID:                    "gemini-4-neon",
		DisplayName:           "Gemini 4 Neon",
		DefaultEffort:         "high",
		SupportedEffortLevels: []string{"low", "medium", "high"},
		Variants: []agystore.ModelVariant{
			{ID: "gemini-4-neon-low", DisplayName: "Gemini 4 Neon (Low)"},
			{ID: "gemini-4-neon-medium", DisplayName: "Gemini 4 Neon (Medium)"},
			{ID: "gemini-4-neon-high", DisplayName: "Gemini 4 Neon (High)"},
		},
	}}}
}

// 设置页打开后，别处（如终端里）改了 settings.json：加了一个信任工作区、改了代理。
// 用户在页面上只改了规划模型的思考强度，带着打开时读到的设置（base）和整页草稿（draft）保存：
// 只写改过的规划思考强度，别处的修改保留，按 ID 写的执行模型不被改写成展示名。
func TestAgySettingsUpdateWithBaseKeepsExternalEdits(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"orchestrator":{"planner":"Gemini 4 Neon (Medium)","executor":"gemini-4-neon-low"},` +
		`"trustedWorkspaces":["/w/a"],"sandboxProxy":{"http":"http://old:1","password":"secret"}}`)

	s := claudecfg.NewWithOptions(home, claudecfg.Options{
		ProbeAgyModels: func(context.Context, string) (agystore.ModelCatalog, error) { return testAgyCatalog(), nil },
	})
	ctx := context.Background()
	call := func(method string, params any) claudecfg.AgySettings {
		t.Helper()
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		res, err := Handle(ctx, s, method, raw)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return res.(claudecfg.AgySettings)
	}
	base := call("config.agy.settings.read", map[string]any{"harness": "agy"})

	// 页面上的整页草稿：照打开时读到的填，只把规划思考强度改成 high。
	draft := claudecfg.AgySettingsDraft{
		Orchestrator: claudecfg.AgyOrchestratorDraft{
			PlannerModel: base.Orchestrator.PlannerModel, PlannerEffort: "high",
			ExecutorModel: base.Orchestrator.ExecutorModel, ExecutorEffort: base.Orchestrator.ExecutorEffort,
		},
		SandboxProxy:      claudecfg.AgySandboxProxyDraft{HTTP: base.SandboxProxy.HTTP},
		TrustedWorkspaces: base.TrustedWorkspaces,
	}

	write(`{"orchestrator":{"planner":"Gemini 4 Neon (Medium)","executor":"gemini-4-neon-low"},` +
		`"trustedWorkspaces":["/w/a","/w/b"],"sandboxProxy":{"http":"http://new:2","password":"secret"}}`)

	got := call("config.agy.settings.update", map[string]any{"harness": "agy", "base": base, "draft": draft})
	if got.Orchestrator.Planner != "Gemini 4 Neon (High)" {
		t.Fatalf("规划思考强度没写进去：%+v", got.Orchestrator)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Orchestrator      map[string]string `json:"orchestrator"`
		TrustedWorkspaces []string          `json:"trustedWorkspaces"`
		SandboxProxy      map[string]string `json:"sandboxProxy"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if file.Orchestrator["executor"] != "gemini-4-neon-low" {
		t.Errorf("没改的执行模型被改写了：%q", file.Orchestrator["executor"])
	}
	if len(file.TrustedWorkspaces) != 2 || file.TrustedWorkspaces[1] != "/w/b" {
		t.Errorf("别处新加的信任工作区被盖掉了：%v", file.TrustedWorkspaces)
	}
	if file.SandboxProxy["http"] != "http://new:2" || file.SandboxProxy["password"] != "secret" {
		t.Errorf("别处改的代理被盖掉了：%v", file.SandboxProxy)
	}
}

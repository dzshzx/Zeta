package agystore

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"
)

func loadTestCatalog(t *testing.T) ModelCatalog {
	t.Helper()
	raw, err := os.ReadFile("testdata/acp_models.json")
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Models struct {
			CurrentModelID  string `json:"currentModelId"`
			AvailableModels []struct {
				ModelID string `json:"modelId"`
				Name    string `json:"name"`
			} `json:"availableModels"`
		} `json:"models"`
		ConfigOptions []struct {
			ID           string           `json:"id"`
			CurrentValue string           `json:"currentValue"`
			Options      []BaseModelInput `json:"options"`
		} `json:"configOptions"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	var baseOpts []BaseModelInput
	var curBase, curEffort string
	for _, opt := range snap.ConfigOptions {
		switch opt.ID {
		case "model":
			baseOpts = opt.Options
			curBase = opt.CurrentValue
		case "thought_level":
			curEffort = opt.CurrentValue
		}
	}
	avail := make([]ModelVariant, 0, len(snap.Models.AvailableModels))
	for _, m := range snap.Models.AvailableModels {
		avail = append(avail, ModelVariant{ID: m.ModelID, DisplayName: m.Name})
	}
	return BuildModelCatalog(baseOpts, avail, curBase, curEffort)
}

func TestBuildModelCatalogFromRealACPSnapshot(t *testing.T) {
	cat := loadTestCatalog(t)
	if len(cat.Models) != 11 {
		t.Fatalf("len(Models) = %d, want 11", len(cat.Models))
	}

	wantLevels := map[string][]string{
		"gemini-4-neon":                 {"low", "medium", "high", "xhigh"},
		"gemini-4-carbon":               {"low", "medium", "high"},
		"gemini-4-argon":                {"low", "medium", "high"},
		"gemini-4-hydrogen":             {"low", "medium", "high", "xhigh"},
		"gemini-pro-orchestrator-neon":  {},
		"gemini-pro-orchestrator":       {},
		"gemini-pro-orchestrator-argon": {},
		"gemini-3.8-flash":              {"low", "medium", "high"},
		"claude-opus-5-5":               {"low", "medium", "high"},
		"claude-sonnet-5-5":             {"low", "medium", "high"},
		"gpt-oss-120b-medium":           {},
	}
	for id, want := range wantLevels {
		m, ok := cat.FindBase(id)
		if !ok {
			t.Fatalf("missing base model %q", id)
		}
		if !slices.Equal(m.SupportedEffortLevels, want) {
			t.Errorf("%s efforts = %v, want %v", id, m.SupportedEffortLevels, want)
		}
		if m.SupportedEffortLevels == nil {
			t.Errorf("%s SupportedEffortLevels must be non-nil slice", id)
		}
	}

	neon, _ := cat.FindBase("gemini-4-neon")
	if neon.DefaultEffort != "high" {
		t.Errorf("neon DefaultEffort = %q, want high (from ACP current)", neon.DefaultEffort)
	}
	opus, _ := cat.FindBase("claude-opus-5-5")
	if opus.DefaultEffort != "medium" {
		t.Errorf("opus DefaultEffort = %q, want medium", opus.DefaultEffort)
	}
}

func TestResolveSettingAndSettingLabelRoundTrip(t *testing.T) {
	cat := loadTestCatalog(t)

	resolveCases := []struct {
		raw        string
		wantBase   string
		wantEffort string
		wantKnown  bool
	}{
		{"", "", "", true},
		{"Gemini 4 Neon (XHigh)", "gemini-4-neon", "xhigh", true},
		{"Orchestrator (Neon)", "gemini-pro-orchestrator-neon", "", true},
		{"GPT-OSS 120B (Medium)", "gpt-oss-120b-medium", "", true},
		{"Claude Opus 5.5 (Low)", "claude-opus-5-5", "low", true},
		// Legacy IDs written by older Zeta versions
		{"gemini-4-neon-xhigh", "gemini-4-neon", "xhigh", true},
		{"claude-opus-5-5-low", "claude-opus-5-5", "low", true},
		{"gemini-pro-orchestrator-neon", "gemini-pro-orchestrator-neon", "", true},
		{"gemini-4-neon", "gemini-4-neon", "high", true},
		// Retired / unknown model
		{"Legacy Unknown (High)", "Legacy Unknown (High)", "", false},
	}
	for _, tc := range resolveCases {
		base, eff, known := cat.ResolveSetting(tc.raw)
		if base != tc.wantBase || eff != tc.wantEffort || known != tc.wantKnown {
			t.Errorf("ResolveSetting(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.raw, base, eff, known, tc.wantBase, tc.wantEffort, tc.wantKnown)
		}
	}

	labelCases := []struct {
		base       string
		effort     string
		wantLabel  string
		wantEffort string
		wantOK     bool
	}{
		{"", "", "", "", true},
		{"gemini-4-neon", "xhigh", "Gemini 4 Neon (XHigh)", "xhigh", true},
		{"gemini-4-neon", "", "Gemini 4 Neon (High)", "high", true},
		// Switching from xhigh to claude-opus-5-5 (only low/medium/high) falls back to medium
		{"claude-opus-5-5", "xhigh", "Claude Opus 5.5 (Medium)", "medium", true},
		{"claude-opus-5-5", "low", "Claude Opus 5.5 (Low)", "low", true},
		{"gemini-pro-orchestrator-neon", "high", "Orchestrator (Neon)", "", true},
		{"gpt-oss-120b-medium", "medium", "GPT-OSS 120B (Medium)", "", true},
		{"unknown-model", "high", "", "", false},
	}
	for _, tc := range labelCases {
		label, eff, ok := cat.SettingLabel(tc.base, tc.effort)
		if label != tc.wantLabel || eff != tc.wantEffort || ok != tc.wantOK {
			t.Errorf("SettingLabel(%q, %q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.base, tc.effort, label, eff, ok, tc.wantLabel, tc.wantEffort, tc.wantOK)
		}
	}

	if levels, ok := cat.EffortLevels("gemini-4-neon"); !ok || !slices.Equal(levels, []string{"low", "medium", "high", "xhigh"}) {
		t.Errorf("EffortLevels(neon) = (%v, %v)", levels, ok)
	}
	if levels, ok := cat.EffortLevels("gemini-pro-orchestrator-neon"); !ok || levels == nil || len(levels) != 0 {
		t.Errorf("EffortLevels(orchestrator) = (%#v, %v)", levels, ok)
	}
	if _, ok := cat.EffortLevels("unknown-model"); ok {
		t.Error("EffortLevels(unknown) should be false")
	}
	if _, ok := (ModelCatalog{}).EffortLevels("gemini-4-neon"); ok {
		t.Error("EffortLevels on empty catalog should be false")
	}
}

func TestModelCatalogDiskCache(t *testing.T) {
	home := t.TempDir()
	cat := loadTestCatalog(t)
	if _, ok := LoadModelCatalog(home, time.Hour); ok {
		t.Fatal("expected cache miss on empty home")
	}
	if err := SaveModelCatalog(home, cat); err != nil {
		t.Fatal(err)
	}
	loaded, ok := LoadModelCatalog(home, time.Hour)
	if !ok || len(loaded.Models) != 11 {
		t.Fatalf("LoadModelCatalog = (%d models, %v)", len(loaded.Models), ok)
	}

	// Expired TTL check
	cat.UpdatedAt = time.Now().Add(-2 * time.Hour).Unix()
	if err := SaveModelCatalog(home, cat); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadModelCatalog(home, time.Hour); ok {
		t.Fatal("expected expired cache miss")
	}
	if _, ok := LoadModelCatalog(home, 0); !ok {
		t.Fatal("expected cache hit when maxAge == 0")
	}

	InvalidateModelCatalog(home)
	if _, ok := LoadModelCatalog(home, 0); ok {
		t.Fatal("expected cache miss after invalidate")
	}
}

func TestOrchestratorHelpersAndSettingLabel(t *testing.T) {
	if !IsOrchestratorModel("gemini-pro-orchestrator") || !IsOrchestratorModel("gemini-pro-orchestrator-neon") {
		t.Fatal("expected gemini-pro-orchestrator* to be recognized")
	}
	if IsOrchestratorModel("gemini-4-neon") || IsOrchestratorModel("") {
		t.Fatal("non-orchestrator model should not match")
	}
	if got := OrchestratorPresetLabel("Orchestrator (Neon)", "gemini-pro-orchestrator-neon"); got != "Neon" {
		t.Fatalf("OrchestratorPresetLabel = %q, want Neon", got)
	}
	if got := OrchestratorPresetLabel("Orchestrator (Carbon)", "gemini-pro-orchestrator"); got != "Carbon" {
		t.Fatalf("OrchestratorPresetLabel = %q, want Carbon", got)
	}
	if got := OrchestratorPresetLabel("Custom Label", "gemini-pro-orchestrator-x"); got != "Custom Label" {
		t.Fatalf("OrchestratorPresetLabel fallback = %q", got)
	}
	if got := OrchestratorPresetLabel("", "gemini-pro-orchestrator-x"); got != "gemini-pro-orchestrator-x" {
		t.Fatalf("OrchestratorPresetLabel id fallback = %q", got)
	}

	cat := loadTestCatalog(t)
	// Carbon 默认是 medium，但在 Orchestrator 角色未指定 effort 时优先 high（对齐 agy 1.5.15+）。
	label, eff, ok := cat.OrchestratorSettingLabel("gemini-4-carbon", "")
	if !ok || eff != "high" || label != "Gemini 4 Carbon (High)" {
		t.Fatalf("OrchestratorSettingLabel(carbon, '') = (%q, %q, %v)", label, eff, ok)
	}
	// 显式指定 low 时保持 low。
	label, eff, ok = cat.OrchestratorSettingLabel("gemini-4-neon", "low")
	if !ok || eff != "low" || label != "Gemini 4 Neon (Low)" {
		t.Fatalf("OrchestratorSettingLabel(neon, low) = (%q, %q, %v)", label, eff, ok)
	}
}

package chat

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func reportedModels() []ModelOption {
	out := []ModelOption{
		{Value: "default", DisplayName: "Default (recommended)", ResolvedModel: "claude-opus-5-5"},
		{Value: "opus", ResolvedModel: "claude-opus-5-5"},
		{Value: "fable", ResolvedModel: "claude-fable-5-2"},
		{Value: "sonnet", ResolvedModel: "claude-sonnet-5-5"},
		{Value: "haiku", ResolvedModel: "claude-haiku-5-5"},
	}
	for _, id := range []string{"claude-fable-5-1", "claude-haiku-4-5-20251001", "claude-sonnet-5", "claude-opus-5", "claude-fable-5",
		"claude-opus-4-8", "claude-opus-4-7", "claude-opus-4-6", "claude-sonnet-4-6"} {
		out = append(out, ModelOption{Value: id, ResolvedModel: id})
	}
	return out
}

func values(list []ModelOption) []string {
	var out []string
	for _, m := range list {
		out = append(out, m.Value)
	}
	return out
}

func TestSplitModelsAliasesOnTopOlderByFamilyNewestFirst(t *testing.T) {
	latest, older := SplitModels(reportedModels())
	if want := []string{"default", "opus", "fable", "sonnet", "haiku"}; !slices.Equal(values(latest), want) {
		t.Errorf("上层：%q，要 %q", values(latest), want)
	}
	want := []string{"claude-opus-5", "claude-opus-4-8", "claude-opus-4-7", "claude-opus-4-6", "claude-fable-5-1", "claude-fable-5",
		"claude-sonnet-5", "claude-sonnet-4-6", "claude-haiku-4-5-20251001"}
	if !slices.Equal(values(older), want) {
		t.Errorf("更多模型：%q，要 %q", values(older), want)
	}
}

func TestSplitModelsSeriesWithoutAliasAndDuplicates(t *testing.T) {
	full := func(id string) ModelOption { return ModelOption{Value: id, ResolvedModel: id} }
	latest, older := SplitModels([]ModelOption{
		{Value: "default", ResolvedModel: "claude-opus-5-5"},
		{Value: "opus"},
		full("claude-opus-5-5"),
		full("claude-opus-5"),
		full("claude-lyric-1"),
		full("claude-lyric-1-2"),
		full("claude-opus-5-5[1m]"),
	})
	if want := []string{"default", "opus", "claude-lyric-1-2", "claude-opus-5-5[1m]"}; !slices.Equal(values(latest), want) {
		t.Errorf("上层：%q，要 %q", values(latest), want)
	}
	if want := []string{"claude-opus-5", "claude-lyric-1"}; !slices.Equal(values(older), want) {
		t.Errorf("更多模型：%q，要 %q", values(older), want)
	}
}

func TestSplitModelsAliasesOnly(t *testing.T) {
	aliases := []ModelOption{{Value: "opus"}, {Value: "sonnet"}, {Value: "haiku"}, {Value: "fable"}}
	latest, older := SplitModels(aliases)
	if !slices.Equal(values(latest), values(aliases)) || len(older) != 0 {
		t.Errorf("%q %q", values(latest), values(older))
	}
}

func TestSplitModelsOlderFirstInList(t *testing.T) {
	latest, older := SplitModels([]ModelOption{
		{Value: "claude-opus-4-6", ResolvedModel: "claude-opus-4-6"},
		{Value: "opus", ResolvedModel: "claude-opus-5-5"},
	})
	if !slices.Equal(values(latest), []string{"opus"}) || !slices.Equal(values(older), []string{"claude-opus-4-6"}) {
		t.Fatalf("%q %q", values(latest), values(older))
	}
}

func TestSplitModelsCodexSeries(t *testing.T) {
	opt := func(id, name string) ModelOption {
		return ModelOption{Value: id, DisplayName: name, ResolvedModel: id}
	}
	latest, older := SplitModels([]ModelOption{
		opt("gpt-6.2-sol", "GPT-6.2-Sol"),
		opt("gpt-6.2-astra", "GPT-6.2-Astra"),
		opt("gpt-6.1-terra", "GPT-6.1 Terra"),
		opt("gpt-6.1-sol", "GPT-6.1-Sol"),
		opt("gpt-6-astra", "GPT-6-Astra"),
		opt("gpt-6-sol", "GPT-6-Sol"),
		opt("gpt-6-luna", "GPT-6-Luna"),
		opt("gpt-5.6-luna", "GPT-5.6-Luna"),
		opt("gpt-5.4", "GPT-5.4"),
		opt("gpt-5.4-20260305", "GPT-5.4 (20260305)"),
		opt("gpt-5.2", "GPT-5.2"),
	})
	wantLatest := []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6-luna", "gpt-5.4"}
	if !slices.Equal(values(latest), wantLatest) {
		t.Errorf("Codex 上层：%q，要 %q", values(latest), wantLatest)
	}
	wantOlder := []string{"gpt-6.1-sol", "gpt-6-sol", "gpt-6-astra", "gpt-5.6-luna", "gpt-5.4-20260305", "gpt-5.2"}
	if !slices.Equal(values(older), wantOlder) {
		t.Errorf("Codex 更多模型：%q，要 %q", values(older), wantOlder)
	}
}

func TestReadableModel(t *testing.T) {
	cases := map[string]string{
		"claude-opus-5-5":                   "Opus 5.5",
		"claude-haiku-4-5-20251001":         "Haiku 4.5",
		"claude-opus-5-5[1m]":               "Opus 5.5 (1M)",
		"claude-opus-4-6-thinking":          "Opus 4.6 (Thinking)",
		"claude-3-5-sonnet-20241022":        "Sonnet 3.5",
		"claude-3-7-sonnet-20250219":        "Sonnet 3.7",
		"claude-3-opus-20240229":            "Opus 3",
		"opus":                              "Opus",
		"sonnet":                            "Sonnet",
		"haiku":                             "Haiku",
		"fable":                             "Fable",
		"flash_lite":                        "Flash Lite",
		"flash":                             "Flash",
		"pro":                               "Pro",
		"gemini-4-neon":                     "Neon",
		"gemini-4-neon-high":                "Neon",
		"gemini-helium":                     "Helium",
		"gemini-helium-tiered-xhigh":        "Helium",
		"gemini-helium-tiered-20261201":     "Helium",
		"gemini-4-hydrogen-tiered-high":     "Hydrogen",
		"gemini-4-hydrogen-tiered-20261201": "Hydrogen",
		"gemini-helium-tiered-tiered":       "gemini-helium-tiered-tiered",
		"gemini-4-carbon":                   "Carbon",
		"gemini-4-argon":                    "Argon",
		"gemini-3.5-flash-lite":             "gemini-3.5-flash-lite",
		"gemini-4-pro":                      "gemini-4-pro",
		"Gemini 4 Neon":                     "Neon",
		"Gemini Helium":                     "Helium",
		"Gemini 4 Neon (High)":              "Neon (High)",
		"Gemini 4 Hydrogen Tiered (High)":   "Hydrogen (High)",
		"Gemini Helium Tiered":              "Helium",
		"Gemini 3.5 Flash Lite":             "Gemini 3.5 Flash Lite",
		"inherit":                           "inherit",
		"gpt":                               "gpt",
	}
	for id, want := range cases {
		if got := ReadableModel(id); got != want {
			t.Errorf("%s：%s，要 %s", id, got, want)
		}
	}
}

func TestModelNameVariantsAndCatalog(t *testing.T) {
	variantOpts := []ModelOption{
		{Value: "gemini-4-neon-low", DisplayName: "Gemini 4 Neon (Low)"},
		{Value: "gemini-4-neon-high", DisplayName: "Gemini 4 Neon (High)"},
		{Value: "gemini-helium-xhigh", DisplayName: "Gemini Helium (XHigh)"},
		{Value: "gemini-4-hydrogen-tiered-high", DisplayName: "Gemini 4 Hydrogen Tiered (High)"},
		{Value: "gemini-4-flash-lite", DisplayName: "Gemini 4 Flash Lite (Medium)"},
		{Value: "gemini-3.5-flash-lite", DisplayName: "Gemini 3.5 Flash Lite"},
	}
	if got := ModelName("gemini-4-neon-high", variantOpts); got != "Neon" {
		t.Fatalf("变体条目解析失败：%q", got)
	}
	if got := ModelName("gemini-helium-xhigh", variantOpts); got != "Helium" {
		t.Fatalf("Helium 变体条目解析失败：%q", got)
	}
	if got := ModelName("gemini-4-hydrogen-tiered-high", variantOpts); got != "Hydrogen" {
		t.Fatalf("带 Tiered 展示名变体解析失败：%q", got)
	}
	if got := ModelName("gemini-4-flash-lite", variantOpts); got != "Gemini 4 Flash Lite" {
		t.Fatalf("非元素带档位后缀显示名应保留前缀：%q", got)
	}
	if got := ModelName("gemini-3.5-flash-lite", variantOpts); got != "Gemini 3.5 Flash Lite" {
		t.Fatalf("非元素模型应保留原名：%q", got)
	}
	baseOnly := []ModelOption{
		{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
		{Value: "gemini-helium", DisplayName: "Gemini Helium"},
	}
	if got := ModelName("gemini-4-neon-high", baseOnly); got != "Neon" {
		t.Fatalf("按基础模型回退解析变体失败：%q", got)
	}
	if got := ModelName("gemini-helium-tiered-xhigh"); got != "Helium" {
		t.Fatalf("无清单时 Helium 分档变体解析失败：%q", got)
	}
	if got := ModelName("claude-opus-4-6-high"); got != "Opus 4.6" {
		t.Fatalf("Claude 带档位后缀解析失败：%q", got)
	}
	if got := ModelName("unknown-custom-model", baseOnly); got != "unknown-custom-model" {
		t.Fatalf("未知模型应回退原 ID：%q", got)
	}
}

func TestModelFullID(t *testing.T) {
	for _, c := range []struct {
		m    ModelOption
		want string
	}{
		{ModelOption{Value: "opus", ResolvedModel: "claude-opus-5-5"}, "claude-opus-5-5"},
		{ModelOption{Value: "claude-opus-4-6"}, "claude-opus-4-6"},
		{ModelOption{Value: "claude-opus-5-5[1m]", ResolvedModel: "claude-opus-5-5"}, "claude-opus-5-5[1m]"},
		{ModelOption{Value: "haiku"}, ""},
		{ModelOption{Value: "claude-foo"}, ""},
		{ModelOption{Value: "gemini-4-neon-high"}, "gemini-4-neon-high"},
		{ModelOption{Value: "claude-opus-4-6-thinking"}, "claude-opus-4-6-thinking"},
	} {
		if got := c.m.FullID(); got != c.want {
			t.Errorf("%+v.FullID() = %q，要 %q", c.m, got, c.want)
		}
	}
}

func TestSplitModelsAndEffortForAgy(t *testing.T) {
	if got := FallbackModels(sessionproto.HarnessAgy); len(got) != 0 {
		t.Fatalf("FallbackModels(agy) 应为空，实际 %+v", got)
	}
	if got := values(FallbackModels("")); !slices.Equal(got, []string{"fable", "opus", "sonnet", "haiku"}) {
		t.Fatalf("默认工具的后备清单 %q", got)
	}
	catalog := coreapi.ModelCatalog{Models: []coreapi.RelayModel{{ID: "gemini-4-neon"}}}
	if got := values(CatalogModels(sessionproto.HarnessAgy, catalog)); !slices.Equal(got, []string{"gemini-4-neon"}) {
		t.Fatalf("agy 的目录当清单 %q", got)
	}
	if got := CatalogModels("", catalog); got != nil {
		t.Fatalf("默认工具的目录不是清单：%+v", got)
	}
	f, tr := false, true
	agyModels := []ModelOption{
		{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon", ResolvedModel: "gemini-4-neon", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "medium", "high", "xhigh"}},
		{Value: "gemini-helium", DisplayName: "Gemini Helium", ResolvedModel: "gemini-helium", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "medium", "high", "xhigh"}},
		{Value: "claude-opus-5-5", DisplayName: "Claude Opus 5.5", ResolvedModel: "claude-opus-5-5", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "medium", "high"}},
		{Value: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)", ResolvedModel: "gemini-pro-orchestrator-neon", SupportsEffort: &f},
		{Value: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)", ResolvedModel: "gpt-oss-120b-medium", SupportsEffort: &f},
	}
	latest, older := SplitModels(agyModels)
	want := []string{"gemini-4-neon", "gemini-helium", "claude-opus-5-5", "gemini-pro-orchestrator-neon", "gpt-oss-120b-medium"}
	if !slices.Equal(values(latest), want) || len(older) != 0 {
		t.Fatalf("agy split: latest=%q older=%q", values(latest), values(older))
	}
	if ModelName("gemini-4-neon", latest) != "Neon" {
		t.Errorf("display name: %q", ModelName("gemini-4-neon", latest))
	}
	if ModelName("gemini-helium", latest) != "Helium" {
		t.Errorf("helium display name: %q", ModelName("gemini-helium", latest))
	}
	if got := effortLevelsIn(harnessInfo(sessionproto.HarnessAgy), "gemini-4-neon", agyModels); !slices.Equal(got, []string{"low", "medium", "high", "xhigh"}) {
		t.Errorf("neon effort levels = %v", got)
	}
	if got := effortLevelsIn(harnessInfo(sessionproto.HarnessAgy), "claude-opus-5-5", agyModels); !slices.Equal(got, []string{"low", "medium", "high"}) {
		t.Errorf("claude effort levels = %v", got)
	}
	if got := effortLevelsIn(harnessInfo(sessionproto.HarnessAgy), "gemini-pro-orchestrator-neon", agyModels); got == nil || len(got) != 0 {
		t.Errorf("unadjustable model should return non-nil empty slice, got %#v", got)
	}
	claudeHas := func(model, level string) bool { return slices.Contains(harnessInfo("").EffortLevelsFor(model), level) }
	if !claudeHas("gemini-4-neon-high", "xhigh") || !claudeHas("claude-opus-4-6-thinking", "xhigh") {
		t.Error("xhigh should be supported on non-haiku models")
	}
	if !claudeHas("claude-haiku-5-5", "xhigh") || !claudeHas("haiku", "max") {
		t.Error("haiku should support xhigh and max")
	}
	if claudeHas("opus", "unknown") {
		t.Error("unexpected effort support")
	}
	if got := NormalizeEffortLevels([]string{"high", "none", "low"}); !slices.Equal(got, []string{"none", "low", "high"}) {
		t.Errorf("NormalizeEffortLevels with none = %v", got)
	}
	noneModels := []ModelOption{{Value: "gemini-4-neon", SupportedEffortLevels: []string{"low", "none"}}}
	if got := effortLevelsIn(harnessInfo(sessionproto.HarnessAgy), "gemini-4-neon-none", noneModels); !slices.Equal(got, []string{"none", "low"}) {
		t.Errorf("none variant effort levels = %v", got)
	}
	if got := harnessInfo(sessionproto.HarnessCodex).EffortLevelsFor("gpt-6-future"); slices.Contains(got, "none") {
		t.Errorf("fallback should not offer none: %v", got)
	}
}

func TestOrchestratorModelHelpers(t *testing.T) {
	if !IsOrchestratorModel("gemini-pro-orchestrator-neon") || !IsOrchestratorModel("gemini-pro-orchestrator") {
		t.Fatal("expected orchestrator prefix match")
	}
	if IsOrchestratorModel("gemini-4-neon") {
		t.Fatal("unexpected orchestrator match")
	}
	if got := OrchestratorPresetLabel("Orchestrator (Neon)", "gemini-pro-orchestrator-neon"); got != "Neon" {
		t.Fatalf("OrchestratorPresetLabel = %q, want Neon", got)
	}
	if got := OrchestratorPresetLabel("Custom", "gemini-pro-orchestrator-x"); got != "Custom" {
		t.Fatalf("OrchestratorPresetLabel fallback = %q", got)
	}
	opts := []ModelOption{
		{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
		{Value: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
		{Value: "gemini-pro-orchestrator", DisplayName: "Orchestrator (Carbon)"},
	}
	idOf := func(o ModelOption) string { return o.Value }
	sub, flat := SplitOrchestrators(opts, idOf)
	if len(sub) != 2 || len(flat) != 1 || flat[0].Value != "gemini-4-neon" {
		t.Fatalf("SplitOrchestrators(2) = (%v, %v)", sub, flat)
	}
	sub1, flat1 := SplitOrchestrators(opts[:2], idOf)
	if len(sub1) != 0 || len(flat1) != 2 || flat1[0].Value != "gemini-pro-orchestrator-neon" {
		t.Fatalf("SplitOrchestrators(1) = (%v, %v)", sub1, flat1)
	}
	sub0, flat0 := SplitOrchestrators(opts[:1], idOf)
	if len(sub0) != 0 || len(flat0) != 1 || flat0[0].Value != "gemini-4-neon" {
		t.Fatalf("SplitOrchestrators(0) = (%v, %v)", sub0, flat0)
	}
	if got := ModelName("gemini-pro-orchestrator-neon", opts); got != "Orchestrator (Neon)" {
		t.Fatalf("ModelName = %q, want Orchestrator (Neon)", got)
	}
}

func TestEffortMappingVariantsAndGaugeScaling(t *testing.T) {
	f, tr := false, true
	agyModels := []ModelOption{
		{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon", ResolvedModel: "gemini-4-neon", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "medium", "high", "xhigh"}},
		{Value: "claude-opus-5-5", DisplayName: "Claude Opus 5.5", ResolvedModel: "claude-opus-5-5", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "medium", "high"}},
		{Value: "gpt-oss-120b", DisplayName: "GPT-OSS 120B", ResolvedModel: "gpt-oss-120b", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "high"}},
		{Value: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)", ResolvedModel: "gpt-oss-120b-medium", SupportsEffort: &f},
	}

	xhigh := "xhigh"
	specNeon := BuildEffortSpec(State{Harness: sessionproto.HarnessAgy, ReportedModel: "gemini-4-neon-xhigh", Effort: &xhigh, Models: agyModels}, "", "")
	if !slices.Equal(specNeon.Levels, []string{"low", "medium", "high", "xhigh"}) || specNeon.ActiveIndex != 4 {
		t.Fatalf("neon xhigh spec = %+v", specNeon)
	}

	high := "high"
	specOpus := BuildEffortSpec(State{Harness: sessionproto.HarnessAgy, ReportedModel: "claude-opus-5-5-high", Effort: &high, Models: agyModels}, "", "")
	if !slices.Equal(specOpus.Levels, []string{"low", "medium", "high"}) || specOpus.ActiveIndex != 3 {
		t.Fatalf("opus 3-level spec = %+v", specOpus)
	}

	specOSS := BuildEffortSpec(State{Harness: sessionproto.HarnessAgy, ReportedModel: "gpt-oss-120b-medium", Models: agyModels}, "", "")
	if specOSS.Visible || len(specOSS.Levels) != 0 {
		t.Fatalf("gpt-oss-120b-medium should not strip to gpt-oss-120b: %+v", specOSS)
	}

	retiredAgy := State{Harness: sessionproto.HarnessAgy, ReportedModel: "gemini-2-retired", Models: agyModels}.EffortLevels("")
	if want := []string{"low", "medium", "high", "xhigh"}; !slices.Equal(retiredAgy, want) {
		t.Fatalf("retired agy fallback = %v, want %v", retiredAgy, want)
	}
	unknownCodex := State{Harness: sessionproto.HarnessCodex, ReportedModel: "gpt-6-future"}.EffortLevels("")
	if !slices.Equal(unknownCodex, sessionproto.FallbackEffortLevels) {
		t.Fatalf("codex fallback = %v, want %v", unknownCodex, sessionproto.FallbackEffortLevels)
	}

	undeclaredState := State{
		Harness:       sessionproto.HarnessAgy,
		ReportedModel: "gemini-4-neon-xhigh",
		Models:        []ModelOption{{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}},
	}
	if got := undeclaredState.EffortLevels("", agyModels); !slices.Equal(got, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("fallbackLists should provide declared levels when State.Models omits them: %v", got)
	}
	explicitDisableState := State{
		Harness:       sessionproto.HarnessAgy,
		ReportedModel: "gemini-4-neon",
		Models:        []ModelOption{{Value: "gemini-4-neon", SupportsEffort: &f}},
	}
	if got := explicitDisableState.EffortLevels("", agyModels); got == nil || len(got) != 0 {
		t.Fatalf("State.Models explicit SupportsEffort=false must win over fallbackLists: %#v", got)
	}

	for _, tc := range []struct {
		name   string
		levels []string
		active string
		want   int
	}{
		{"3-level full", []string{"low", "medium", "high"}, "high", 3},
		{"4-level full", []string{"low", "medium", "high", "xhigh"}, "xhigh", 4},
		{"5-level full", []string{"low", "medium", "high", "xhigh", "max"}, "max", 5},
		{"6-level full", []string{"low", "medium", "high", "xhigh", "max", "ultra"}, "ultra", 6},
		{"empty active", []string{"low", "medium", "high"}, "", 0},
		{"out of range", []string{"low", "medium", "high"}, "ultra", 0},
	} {
		if got := EffortLevelIndex(tc.active, tc.levels); got != tc.want {
			t.Errorf("%s: EffortLevelIndex(%q, %v) = %d, want %d", tc.name, tc.active, tc.levels, got, tc.want)
		}
	}
	maxLv := "max"
	spec5 := BuildEffortSpec(State{
		Harness:       sessionproto.HarnessAgy,
		ReportedModel: "m5",
		Effort:        &maxLv,
		Models:        []ModelOption{{Value: "m5", SupportedEffortLevels: []string{"low", "medium", "high", "xhigh", "max"}}},
	}, "", "")
	if spec5.ActiveIndex != 5 {
		t.Fatalf("5-level model ActiveIndex = %d, want 5", spec5.ActiveIndex)
	}
	ultraLv := "ultra"
	spec6 := BuildEffortSpec(State{
		Harness:       sessionproto.HarnessCodex,
		ReportedModel: "m6",
		Effort:        &ultraLv,
		Models:        []ModelOption{{Value: "m6", SupportedEffortLevels: []string{"low", "medium", "high", "xhigh", "max", "ultra"}}},
	}, "", "")
	if spec6.ActiveIndex != 0 || len(spec6.Levels) != 5 || len(spec6.Modes) != 1 || spec6.Active != "ultra" {
		t.Fatalf("Ultra 不应占刻度：%+v", spec6)
	}

	unsorted := ModelOption{Value: "codex-x", SupportedEffortLevels: []string{"none", "high", "minimal", "low", "xhigh"}}
	if got := unsorted.DeclaredEffortLevels(); !slices.Equal(got, []string{"none", "low", "high", "xhigh"}) {
		t.Fatalf("DeclaredEffortLevels should normalize and filter non-standard levels, got %v", got)
	}
	unknownOnly := ModelOption{Value: "codex-min", SupportedEffortLevels: []string{"minimal"}}
	if got := unknownOnly.DeclaredEffortLevels(); got == nil || len(got) != 0 {
		t.Fatalf("DeclaredEffortLevels with only unknown levels should return non-nil empty slice, got %#v", got)
	}

	undeclaredExact := []ModelOption{
		{Value: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)"},
		{Value: "gpt-oss-120b", DisplayName: "GPT-OSS 120B", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "high"}},
	}
	if levels, ok := declaredEffortLevelsIn("gpt-oss-120b-medium", undeclaredExact); ok || levels != nil {
		t.Fatalf("exact match without declared effort should not strip suffix to base model: (%v, %v)", levels, ok)
	}
}

func TestEffortSpecUltracodeToggle(t *testing.T) {
	f := false
	noEffort := []ModelOption{{Value: "plain", DisplayName: "Plain", ResolvedModel: "plain", SupportsEffort: &f}}
	claude := sessionproto.HarnessClaude
	cases := []struct {
		name      string
		harness   string
		ultracode *Ultracode
		models    []ModelOption
		want      *bool
		visible   bool
	}{
		{"别的工具不推", claude, nil, nil, nil, true},
		{"用不了不给", claude, &Ultracode{On: false, Available: false}, nil, nil, true},
		{"关着", claude, &Ultracode{On: false, Available: true}, nil, &f, true},
		{"开着", claude, &Ultracode{On: true, Available: true}, nil, new(true), true},
		{"模型不支持思考强度也给", claude, &Ultracode{On: true, Available: true}, noEffort, new(true), true},
		{"模型不支持思考强度且用不了时菜单藏起来", claude, &Ultracode{Available: false}, noEffort, nil, false},
	}
	for _, c := range cases {
		s := State{Harness: c.harness, ReportedModel: "plain", Ultracode: c.ultracode, Models: c.models}
		if c.models == nil {
			s.ReportedModel = "claude-opus-5-5"
		}
		spec := BuildEffortSpec(s, "", "")
		if (spec.Ultracode == nil) != (c.want == nil) || (spec.Ultracode != nil && *spec.Ultracode != *c.want) || spec.Visible != c.visible {
			t.Errorf("%s：Ultracode=%v Visible=%v，应为 %v %v", c.name, spec.Ultracode, spec.Visible, c.want, c.visible)
		}
	}
}

func TestStateDeltaFieldsClassifiedForComposer(t *testing.T) {
	composer := []string{
		"usage", "queued", "models", "effort", "ultracode", "speed", "speed_inherited", "agent", "extra_dirs", "sandbox", "allow_all", "steering",
		"process", "agent_control", "model", "reported_model", "mode", "harness", "session", "busy", "loading_history", "earlier",
	}
	other := []string{
		"title", "preview", "cwd", "status", "status_code", "status_args", "blocked", "earlier_loading", "recalled", "artifacts",
		"swarm", "agent_tree", "prompts", "delegated_prompts", "tasks", "commands", "todos", "occupant", "key", "can_rewind", "rewinding",
		"last_activity", "turn_started_at",
	}
	for key := range stateFields {
		if !slices.Contains(composer, key) && !slices.Contains(other, key) {
			t.Errorf("状态字段 %q 没归类：输入栏读它就放进 composer，不读放进 other", key)
		}
	}
	_, client, conv, _ := opened(t)
	for _, key := range composer {
		before, _, _ := conv.Versions()
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"` + key + `":null}`))
		if after, _, _ := conv.Versions(); after.Composer <= before.Composer {
			t.Errorf("只变 %q 时输入栏版本号没推进", key)
		}
	}
}

func TestSubagentModelDisplayAndEffort(t *testing.T) {
	opts := []ModelOption{
		{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
		{Value: "gemini-4-hydrogen-tiered-high", DisplayName: "Gemini 4 Hydrogen Tiered (High)"},
		{Value: "gemini-helium", DisplayName: "Gemini Helium"},
		{Value: "claude-haiku-4-5", DisplayName: "Haiku 4.5"},
	}
	if !ModelShowsEffort("gemini-4-hydrogen-tiered-high") || !ModelShowsEffort("Gemini 4 Neon (High)") {
		t.Fatal("ModelShowsEffort 应识别带思考强度后缀的模型 ID 与展示名")
	}
	if ModelShowsEffort("gemini-4-neon") || ModelShowsEffort("claude-haiku-4-5") {
		t.Fatal("ModelShowsEffort 不应误判无思考强度后缀的模型")
	}
	// Antigravity 子代理保留远程完整模型名，模型名已带思考强度时不重复拼思考强度。
	if got := SubagentModelText(sessionproto.HarnessAgy, "gemini-4-hydrogen-tiered-high", "", "zh-Hans", opts); got != "gemini-4-hydrogen-tiered-high" {
		t.Fatalf("agy 分档变体应保留完整模型名，got %q", got)
	}
	if got := SubagentModelText(sessionproto.HarnessAgy, "gemini-4-hydrogen-tiered-high", "high", "zh-Hans", opts); got != "gemini-4-hydrogen-tiered-high" {
		t.Fatalf("agy 模型名已含思考强度时不应重复拼接，got %q", got)
	}
	if got := SubagentModelText(sessionproto.HarnessAgy, "gemini-helium-tiered-xhigh", "", "en", opts); got != "gemini-helium-tiered-xhigh" {
		t.Fatalf("agy helium 分档变体应保留完整模型名，got %q", got)
	}
	if got := SubagentModelText(sessionproto.HarnessAgy, "gemini-4-neon", "high", "zh-Hans", opts); got != "gemini-4-neon · 高" {
		t.Fatalf("agy 模型名不含思考强度时应追加本地化思考强度，got %q", got)
	}
	if got := SubagentModelText(sessionproto.HarnessAgy, "gemini-4-neon", "xhigh", "en", opts); got != "gemini-4-neon · Extra high" {
		t.Fatalf("agy 英文思考强度拼接不对，got %q", got)
	}
	if name, eff := SubagentModelParts(sessionproto.HarnessAgy, "gemini-4-neon-high", "high", opts); name != "gemini-4-neon-high" || eff != "" {
		t.Fatalf("SubagentModelParts 应省去重复思考强度：name=%q eff=%q", name, eff)
	}
	if name, eff := SubagentModelParts(sessionproto.HarnessAgy, "gemini-4-neon", "medium", opts); name != "gemini-4-neon" || eff != "medium" {
		t.Fatalf("SubagentModelParts 应保留未体现在模型名里的思考强度：name=%q eff=%q", name, eff)
	}
	if got := SubagentModelText(sessionproto.HarnessAgy, "qwen-max", "high", "zh-Hans", opts); got != "qwen-max · 高" {
		t.Fatalf("模型名后缀与实际思考强度不同时不应吞掉真实思考强度，got %q", got)
	}
	if got := SubagentModelText(sessionproto.HarnessAgy, "gemini-4-hydrogen-tiered-high", "low", "zh-Hans", opts); got != "gemini-4-hydrogen-tiered-high · 低" {
		t.Fatalf("模型名档位与实际思考强度不一致时应保留实际思考强度，got %q", got)
	}
	if got := SubagentModelText(sessionproto.HarnessAgy, "Gemini 4 Neon (Extra high)", "xhigh", "zh-Hans", opts); got != "Gemini 4 Neon (Extra high)" {
		t.Fatalf("英文 Extra high 展示后缀匹配 xhigh 时不应重复拼接，got %q", got)
	}
	// Claude Code 与 Codex 保持原有可读名规则，并在有 effort 时补拼。
	if got := SubagentModelText(sessionproto.HarnessClaude, "claude-haiku-4-5", "high", "zh-Hans", opts); got != "Haiku 4.5 · 高" {
		t.Fatalf("claude 子代理模型名+思考强度不对，got %q", got)
	}
	if got := SubagentModelText(sessionproto.HarnessCodex, "gpt-5.4", "medium", "zh-Hans", opts); got != "GPT-5.4 · 中" {
		t.Fatalf("codex 子代理模型名+思考强度不对，got %q", got)
	}
}

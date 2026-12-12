package chat

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// reportedModels 是 Claude Code 2.1.329 的 initialize 实际报的模型清单（顺序照原样，同手机版 ModelMenuTest 的 ReportedModels）。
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

// 没有别名的系列，最新的完整 ID 放上层；和别名指向同一个模型的完整 ID 不重复列；没报完整 ID 的别名按名字认系列。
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

// 只有几个别名时全在上层，没有「更多模型」。
func TestSplitModelsAliasesOnly(t *testing.T) {
	aliases := []ModelOption{{Value: "opus"}, {Value: "sonnet"}, {Value: "haiku"}, {Value: "fable"}}
	latest, older := SplitModels(aliases)
	if !slices.Equal(values(latest), values(aliases)) || len(older) != 0 {
		t.Errorf("%q %q", values(latest), values(older))
	}
}

// 排在最前面的旧版本完整 ID 照样收进「更多模型」（不因为它在第一个就当成最新的）。
func TestSplitModelsOlderFirstInList(t *testing.T) {
	latest, older := SplitModels([]ModelOption{
		{Value: "claude-opus-4-6", ResolvedModel: "claude-opus-4-6"},
		{Value: "opus", ResolvedModel: "claude-opus-5-5"},
	})
	if !slices.Equal(values(latest), []string{"opus"}) || !slices.Equal(values(older), []string{"claude-opus-4-6"}) {
		t.Fatalf("%q %q", values(latest), values(older))
	}
}

// Codex / GPT 系列按 sol、astra、terra、luna 等后缀（以及无后缀 gpt）分系列：各系列最新版本留上层，旧版本按系列从新到旧收进「更多模型」。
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
		"claude-opus-5-5":            "Opus 5.5",
		"claude-haiku-4-5-20251001":  "Haiku 4.5",
		"claude-opus-5-5[1m]":        "Opus 5.5 (1M)",
		"claude-opus-4-6-thinking":   "Opus 4.6 (Thinking)",
		"claude-3-5-sonnet-20241022": "Sonnet 3.5",
		"claude-3-7-sonnet-20250219": "Sonnet 3.7",
		"claude-3-opus-20240229":     "Opus 3",
		"opus":                       "Opus",
		"sonnet":                     "Sonnet",
		"haiku":                      "Haiku",
		"fable":                      "Fable",
		"flash_lite":                 "Flash Lite",
		"flash":                      "Flash",
		"pro":                        "Pro",
		"inherit":                    "inherit",
		"gpt":                        "gpt",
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
		{Value: "gemini-4-flash-lite", DisplayName: "Gemini 4 Flash Lite (Medium)"},
	}
	if got := ModelName("gemini-4-neon-high", variantOpts); got != "Gemini 4 Neon" {
		t.Fatalf("变体条目解析失败：%q", got)
	}
	if got := ModelName("gemini-4-flash-lite", variantOpts); got != "Gemini 4 Flash Lite" {
		t.Fatalf("带档位后缀显示名解析失败：%q", got)
	}
	// 仅传入基础模型清单时，也应能剥离 -<effort> 后缀解析到基础模型显示名
	baseOnly := []ModelOption{{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}}
	if got := ModelName("gemini-4-neon-high", baseOnly); got != "Gemini 4 Neon" {
		t.Fatalf("按基础模型回退解析变体失败：%q", got)
	}
	if got := ModelName("claude-opus-4-6-high"); got != "Opus 4.6" {
		t.Fatalf("Claude 带档位后缀解析失败：%q", got)
	}
	if got := ModelName("unknown-custom-model", baseOnly); got != "unknown-custom-model" {
		t.Fatalf("未知模型应回退原 ID：%q", got)
	}
}

// FullID：完整 ID 就是它自己，别名看 Claude Code 报的 resolvedModel，都没有时为空。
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
	// 后备清单和「模型目录就是清单」都照工具描述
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
		{Value: "claude-opus-5-5", DisplayName: "Claude Opus 5.5", ResolvedModel: "claude-opus-5-5", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "medium", "high"}},
		{Value: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)", ResolvedModel: "gemini-pro-orchestrator-neon", SupportsEffort: &f},
		{Value: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)", ResolvedModel: "gpt-oss-120b-medium", SupportsEffort: &f},
	}
	latest, older := SplitModels(agyModels)
	want := []string{"gemini-4-neon", "claude-opus-5-5", "gemini-pro-orchestrator-neon", "gpt-oss-120b-medium"}
	if !slices.Equal(values(latest), want) || len(older) != 0 {
		t.Fatalf("agy split: latest=%q older=%q", values(latest), values(older))
	}
	if ModelName("gemini-4-neon", latest) != "Gemini 4 Neon" {
		t.Errorf("display name: %q", ModelName("gemini-4-neon", latest))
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
	// 模型声明的 none 认得，排在 low 前；没声明档位的兜底不给 none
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
	specNeon := BuildEffortSpec(State{Harness: sessionproto.HarnessAgy, ReportedModel: "gemini-4-neon-xhigh", Effort: &xhigh, Models: agyModels}, "")
	if !slices.Equal(specNeon.Levels, []string{"low", "medium", "high", "xhigh"}) || specNeon.ActiveIndex != 4 {
		t.Fatalf("neon xhigh spec = %+v", specNeon)
	}

	high := "high"
	specOpus := BuildEffortSpec(State{Harness: sessionproto.HarnessAgy, ReportedModel: "claude-opus-5-5-high", Effort: &high, Models: agyModels}, "")
	if !slices.Equal(specOpus.Levels, []string{"low", "medium", "high"}) || specOpus.ActiveIndex != 3 {
		t.Fatalf("opus 3-level spec = %+v", specOpus)
	}

	// 单变体模型 gpt-oss-120b-medium 必须精确匹配自身，不能被剥离成 gpt-oss-120b
	specOSS := BuildEffortSpec(State{Harness: sessionproto.HarnessAgy, ReportedModel: "gpt-oss-120b-medium", Models: agyModels}, "")
	if specOSS.Visible || len(specOSS.Levels) != 0 {
		t.Fatalf("gpt-oss-120b-medium should not strip to gpt-oss-120b: %+v", specOSS)
	}

	// agy 未知/下线模型回退只允许 low..xhigh（不含 max/ultra），Codex 未知模型给没声明档位时的全部 6 档（不含 none）
	retiredAgy := State{Harness: sessionproto.HarnessAgy, ReportedModel: "gemini-2-retired", Models: agyModels}.EffortLevels("")
	if want := []string{"low", "medium", "high", "xhigh"}; !slices.Equal(retiredAgy, want) {
		t.Fatalf("retired agy fallback = %v, want %v", retiredAgy, want)
	}
	unknownCodex := State{Harness: sessionproto.HarnessCodex, ReportedModel: "gpt-6-future"}.EffortLevels("")
	if !slices.Equal(unknownCodex, sessionproto.FallbackEffortLevels) {
		t.Fatalf("codex fallback = %v, want %v", unknownCodex, sessionproto.FallbackEffortLevels)
	}

	// s.Models 中某模型未声明思考强度时应继续查找 fallbackLists；若 s.Models 显式声明则以 s.Models 为准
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

	// EffortLevelIndex 与 BuildEffortSpec 按当前模型档位数缩放（3/4/5/6 档及越界/空值）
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
	}, "")
	if spec5.ActiveIndex != 5 {
		t.Fatalf("5-level model ActiveIndex = %d, want 5", spec5.ActiveIndex)
	}
	ultraLv := "ultra"
	spec6 := BuildEffortSpec(State{
		Harness:       sessionproto.HarnessCodex,
		ReportedModel: "m6",
		Effort:        &ultraLv,
		Models:        []ModelOption{{Value: "m6", SupportedEffortLevels: []string{"low", "medium", "high", "xhigh", "max", "ultra"}}},
	}, "")
	if spec6.ActiveIndex != 6 {
		t.Fatalf("6-level model ActiveIndex = %d, want 6", spec6.ActiveIndex)
	}

	// IsDefaultTarget 支持变体后缀匹配
	withDefault := []ModelOption{{Value: DefaultModel, DisplayName: "Default", ResolvedModel: "gemini-4-neon"}}
	if !IsDefaultTarget("gemini-4-neon-xhigh", withDefault) {
		t.Fatal("IsDefaultTarget should match variant suffix against DefaultModel.ResolvedModel")
	}
	if IsDefaultTarget("claude-opus-5-5-high", withDefault) {
		t.Fatal("IsDefaultTarget should not match unrelated model variant")
	}

	// DeclaredEffortLevels 按认得的档位表过滤并规范排序：模型声明的 none 认得、排在最前，不认得的（Codex 的 minimal）过滤掉，避免表盘与菜单错位
	unsorted := ModelOption{Value: "codex-x", SupportedEffortLevels: []string{"none", "high", "minimal", "low", "xhigh"}}
	if got := unsorted.DeclaredEffortLevels(); !slices.Equal(got, []string{"none", "low", "high", "xhigh"}) {
		t.Fatalf("DeclaredEffortLevels should normalize and filter non-standard levels, got %v", got)
	}
	unknownOnly := ModelOption{Value: "codex-min", SupportedEffortLevels: []string{"minimal"}}
	if got := unknownOnly.DeclaredEffortLevels(); got == nil || len(got) != 0 {
		t.Fatalf("DeclaredEffortLevels with only unknown levels should return non-nil empty slice, got %#v", got)
	}

	// 精确命中未声明档位的条目时直接停止，不再剥离 -medium 误匹配到同名基础模型
	undeclaredExact := []ModelOption{
		{Value: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)"},
		{Value: "gpt-oss-120b", DisplayName: "GPT-OSS 120B", SupportsEffort: &tr, SupportedEffortLevels: []string{"low", "high"}},
	}
	if levels, ok := declaredEffortLevelsIn("gpt-oss-120b-medium", undeclaredExact); ok || levels != nil {
		t.Fatalf("exact match without declared effort should not strip suffix to base model: (%v, %v)", levels, ok)
	}
}

// Ultracode 开关跟着思考强度菜单：核心报了且这个进程用得了才给；模型不支持思考强度时菜单也照样露出来放开关。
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
		spec := BuildEffortSpec(s, "")
		if (spec.Ultracode == nil) != (c.want == nil) || (spec.Ultracode != nil && *spec.Ultracode != *c.want) || spec.Visible != c.visible {
			t.Errorf("%s：Ultracode=%v Visible=%v，应为 %v %v", c.name, spec.Ultracode, spec.Visible, c.want, c.visible)
		}
	}
}

// 核心推来的增量里每个状态字段都得分好类：输入栏（手机端 Composer、桌面输入栏）读到的字段要推进输入栏版本号，
// 不然只变这个字段时手机端增量里不带输入栏、一直显示旧值（Ultracode 开关就漏过）。新加字段时在这里归一类。
func TestStateDeltaFieldsClassifiedForComposer(t *testing.T) {
	composer := []string{
		"usage", "queued", "models", "effort", "ultracode", "speed", "agent", "extra_dirs", "sandbox", "allow_all", "steering",
		"process", "model", "reported_model", "mode", "harness", "session", "busy", "loading_history", "earlier",
	}
	other := []string{
		"title", "cwd", "status", "status_code", "status_args", "blocked", "earlier_loading", "recalled", "artifacts",
		"swarm", "agent_tree", "prompts", "tasks", "commands", "todos", "occupant", "key", "can_rewind", "rewinding",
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

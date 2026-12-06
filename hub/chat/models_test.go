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
	if !supportsEffort(harnessInfo(""), "gemini-4-neon-high", "xhigh") || !supportsEffort(harnessInfo(""), "claude-opus-4-6-thinking", "xhigh") {
		t.Error("xhigh should be supported on non-haiku models")
	}
	if !supportsEffort(harnessInfo(""), "claude-haiku-5-5", "xhigh") || !supportsEffort(harnessInfo(""), "haiku", "max") {
		t.Error("haiku should support xhigh and max")
	}
	if supportsEffort(harnessInfo(""), "opus", "unknown") {
		t.Error("unexpected effort support")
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

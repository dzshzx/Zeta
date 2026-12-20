package harnesscfg_test

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/harnesscfg"
)

func TestAgentModelsRespectExactIDsAndCustomLevels(t *testing.T) {
	got := harnesscfg.AgentModels(harnessdef.Codex.Info(), []chat.ModelChoice{
		{Value: "org/Model", SupportedEffortLevels: []string{"focused"}, DefaultEffort: "absent"},
		{Value: "org/model", SupportedEffortLevels: []string{"low", "medium"}, DefaultEffort: "medium"},
		{Value: "org/Model"},
	})
	if len(got) != 2 || got[0].Value != "org/Model" || got[0].DefaultEffort != "focused" ||
		got[1].Value != "org/model" || got[1].DefaultEffort != "medium" {
		t.Fatalf("目录原值和默认强度未保留：%+v", got)
	}
}

func TestBuildEffortConfigPerModel(t *testing.T) {
	agyInfo := harnessdef.Agy.Info()
	models := []chat.ModelChoice{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "gemini-4-neon", EffortLevels: []string{"xhigh", "low", "medium", "high", "bogus"}},
		{Value: "gpt-alias", Label: "GPT-5.4", ID: "gpt-5.4", EffortLevels: []string{"low", "medium", "high"}},
		{Value: "gpt-oss-120b-medium", Label: "GPT-OSS 120B (Medium)", ID: "gpt-oss-120b-medium", EffortLevels: nil},
		{Value: "gpt-oss-120b", Label: "GPT-OSS 120B", ID: "gpt-oss-120b", EffortLevels: []string{"low", "high"}},
		{Value: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)", ID: "gemini-pro-orchestrator-neon", EffortLevels: []string{}, Orchestrator: true},
	}

	got := harnesscfg.BuildEffortConfig(agyInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gemini-4-neon", Effort: "xhigh"})
	if got.InlineValue != "xhigh" || !slices.Equal(got.InlineLevels, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("精确命中异常：%+v", got)
	}

	none := harnesscfg.BuildEffortConfig(agyInfo, harnesscfg.ModelSourceHarness, []chat.ModelChoice{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "gemini-4-neon", EffortLevels: []string{"high", "low", "none"}},
	}, coreapi.Defaults{Model: "gemini-4-neon", Effort: "none"})
	if none.InlineValue != "none" || !slices.Equal(none.InlineLevels, []string{"none", "low", "high"}) {
		t.Fatalf("声明了 none 的模型档位异常：%+v", none)
	}

	byID := harnesscfg.BuildEffortConfig(agyInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-5.4", Effort: "ultra"})
	if byID.InlineValue != "ultra" || !slices.Equal(byID.InlineLevels, []string{"low", "medium", "high"}) {
		t.Fatalf("按 ID 命中异常：%+v", byID)
	}

	variant := harnesscfg.BuildEffortConfig(agyInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gemini-4-neon-xhigh", Effort: "xhigh"})
	if !slices.Equal(variant.InlineLevels, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("变体后缀回落匹配异常：%+v", variant)
	}

	exactUndeclared := harnesscfg.BuildEffortConfig(agyInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-oss-120b-medium", Effort: "low"})
	if len(exactUndeclared.InlineLevels) != 0 {
		t.Fatalf("精确命中未声明档位条目不应回落剥离后缀：%+v", exactUndeclared)
	}

	for _, tc := range []struct {
		name   string
		source string
		model  string
	}{
		{"relay", harnesscfg.ModelSourceRelay, "gemini-4-neon"},
		{"unknown", harnesscfg.ModelSourceUnknown, "gemini-4-neon"},
		{"empty", harnesscfg.ModelSourceHarness, ""},
		{"default", harnesscfg.ModelSourceHarness, "default"},
		{"orchestrator", harnesscfg.ModelSourceHarness, "gemini-pro-orchestrator-neon"},
	} {
		res := harnesscfg.BuildEffortConfig(agyInfo, tc.source, models, coreapi.Defaults{Model: tc.model, Effort: "high"})
		if len(res.InlineLevels) != 0 || res.InlineClearable {
			t.Errorf("%s 不应展示内联思考强度：%+v", tc.name, res)
		}
	}
}

func TestBuildEffortConfigCodexStandalone(t *testing.T) {
	codexInfo := harnessdef.Codex.Info()
	allKnown := sessionproto.FallbackEffortLevels
	models := []chat.ModelChoice{
		{Value: "gpt-5.4", Label: "GPT-5.4", ID: "gpt-5.4", EffortLevels: []string{"low", "medium", "high", "xhigh"}},
		{Value: "gpt-5.3-codex", Label: "GPT-5.3 Codex", ID: "gpt-5.3-codex", EffortLevels: nil},
		{Value: "gpt-5.4-mini", Label: "GPT-5.4 Mini", ID: "gpt-5.4-mini", EffortLevels: nil},
		{Value: "gpt-no-effort", Label: "No Effort", ID: "gpt-no-effort", EffortLevels: []string{}},
	}

	for _, m := range []string{"", "default"} {
		got := harnesscfg.BuildEffortConfig(codexInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: m, Effort: "high"})
		if !got.InlineClearable || got.InlineValue != "high" || !slices.Equal(got.InlineLevels, allKnown) {
			t.Fatalf("model=%q 应展示可清回默认的全部档位：%+v", m, got)
		}
	}

	narrow := harnesscfg.BuildEffortConfig(codexInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-5.4", Effort: ""})
	if !narrow.InlineClearable || narrow.InlineValue != "" || !slices.Equal(narrow.InlineLevels, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("gpt-5.4 应收窄为 4 档且可清空：%+v", narrow)
	}

	mini := harnesscfg.BuildEffortConfig(codexInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-5.4-mini", Effort: "medium"})
	if !mini.InlineClearable || !slices.Equal(mini.InlineLevels, []string{"low", "medium", "high"}) {
		t.Fatalf("mini 回退档位异常：%+v", mini)
	}
	relay := harnesscfg.BuildEffortConfig(codexInfo, harnesscfg.ModelSourceRelay, []chat.ModelChoice{
		{Value: "custom-codex", Label: "Custom Codex", ID: "custom-codex"},
	}, coreapi.Defaults{Model: "custom-codex", Effort: "xhigh"})
	if !relay.InlineClearable || relay.InlineValue != "xhigh" || !slices.Equal(relay.InlineLevels, allKnown) {
		t.Fatalf("Codex 中转应支持独立默认思考强度：%+v", relay)
	}
	unknownSrc := harnesscfg.BuildEffortConfig(codexInfo, harnesscfg.ModelSourceUnknown, nil, coreapi.Defaults{Model: "", Effort: "low"})
	if !unknownSrc.InlineClearable || unknownSrc.InlineValue != "low" || !slices.Equal(unknownSrc.InlineLevels, allKnown) {
		t.Fatalf("Codex 清单未就绪时仍应展示独立思考强度：%+v", unknownSrc)
	}

	denyEmpty := harnesscfg.BuildEffortConfig(codexInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-no-effort", Effort: ""})
	if len(denyEmpty.InlineLevels) != 0 || denyEmpty.InlineClearable {
		t.Fatalf("显式不支持且未配置应隐藏：%+v", denyEmpty)
	}
	denyLegacy := harnesscfg.BuildEffortConfig(codexInfo, harnesscfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-no-effort", Effort: "high"})
	if !denyLegacy.InlineClearable || denyLegacy.InlineValue != "high" || !slices.Equal(denyLegacy.InlineLevels, []string{"high"}) {
		t.Fatalf("显式不支持但已配置遗留值应允许清回默认：%+v", denyLegacy)
	}
}

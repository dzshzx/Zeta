package claudecfg_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/claudecfg"
)

func TestAgentModelsKeepClaudeAliasesAndOfferDistinctIDs(t *testing.T) {
	info := harnessdef.Claude.Info()
	models := []chat.ModelChoice{
		{Value: "opus", Label: "Opus", ID: "claude-opus-5-5", IDName: "Opus 5.5", SupportedEffortLevels: []string{"low", "high"}},
		{Value: "opus[1m]", ID: "claude-opus-5-5"},
		{Value: "sonnet", Label: "Sonnet"},
		{Value: "claude-opus-4-7", Label: "Opus 4.7", Older: true, EffortLevels: []string{}},
	}
	want := []claudecfg.AgentModel{
		{Value: "opus", Fixed: true, EffortLevels: []string{"low", "high"}},
		{Value: "claude-opus-5-5", Label: "Opus 5.5", EffortLevels: []string{"low", "high"}},
		{Value: "claude-opus-4-7", Label: "Opus 4.7", EffortLevels: []string{}},
	}
	if got := claudecfg.AgentModels(info, models); !reflect.DeepEqual(got, want) {
		t.Fatalf("子代理固定选项之外的模型 = %+v", got)
	}
}

func TestAgentModelsRespectExactIDsAndCustomLevels(t *testing.T) {
	got := claudecfg.AgentModels(harnessdef.Codex.Info(), []chat.ModelChoice{
		{Value: "org/Model", SupportedEffortLevels: []string{"focused"}, DefaultEffort: "absent"},
		{Value: "org/model", SupportedEffortLevels: []string{"low", "medium"}, DefaultEffort: "medium"},
		{Value: "org/Model"},
	})
	if len(got) != 2 || got[0].Value != "org/Model" || got[0].DefaultEffort != "focused" ||
		got[1].Value != "org/model" || got[1].DefaultEffort != "medium" {
		t.Fatalf("目录原值和默认强度未保留：%+v", got)
	}
}

func TestBuildEffortConfigFixed(t *testing.T) {
	claudeInfo := harnessdef.For(sessionproto.HarnessClaude).Info()
	claudeDefault := []string{"low", "medium", "high", "xhigh", "max"}

	models := []chat.ModelChoice{
		// 同 ID 多条目（opus 与 opus[1m]）：只列一次，优先取显式声明的档位，且非 Older 覆盖 Older
		{Value: "opus", Label: "Opus 5.5", ID: "claude-opus-5-5", IDName: "Opus 5.5", EffortLevels: nil},
		{Value: "opus[1m]", Label: "Opus 5.5 (1M)", ID: "claude-opus-5-5", IDName: "Opus 5.5", Older: true, EffortLevels: []string{"high", "low", "ultra", "xhigh"}},
		// 显式部分档位
		{Value: "fable", Label: "Fable 5.2", ID: "claude-fable-5-2", IDName: "Fable 5.2", EffortLevels: []string{"low", "high"}},
		// 显式不支持思考强度且未配置：应过滤掉
		{Value: "lite", Label: "Lite", ID: "claude-lite-1", EffortLevels: []string{}},
		// 显式不支持思考强度但已有遗留配置：保留展示且 Levels 为空切片 []，不回退到默认全档位
		{Value: "legacy-off", Label: "Legacy Off", ID: "claude-legacy-off-1", EffortLevels: []string{}},
		// 缺完整 ID（仅别名占位）：不列
		{Value: "alias-only", Label: "Alias", ID: ""},
		// 旧版模型：已配置时保留展示以便修改/清除，未配置时不单独列出（归入「其他模型」全局默认）
		{Value: "claude-opus-4-6", Label: "Opus 4.6", ID: "claude-opus-4-6", IDName: "Opus 4.6", Older: true},
		{Value: "claude-sonnet-4-6", Label: "Sonnet 4.6", ID: "claude-sonnet-4-6", IDName: "Sonnet 4.6", Older: true},
	}
	defaults := coreapi.Defaults{
		Effort: "medium",
		Efforts: []coreapi.ModelEffort{
			{Model: "claude-opus-5-5", Level: "xhigh"},
			{Model: "claude-legacy-off-1", Level: "high"},
			{Model: "claude-opus-4-6", Level: "high"},
			{Model: "claude-fable-5-1", Level: "low"}, // 已下线不在清单里的模型
		},
	}

	got := claudecfg.BuildEffortConfig(claudeInfo, claudecfg.ModelSourceHarness, models, defaults)
	if got.Mode != sessionproto.EffortFixed || len(got.InlineLevels) != 0 {
		t.Fatalf("mode=%q inlineLevels=%v", got.Mode, got.InlineLevels)
	}

	wantRows := []claudecfg.EffortRow{
		{Model: "claude-opus-5-5", Title: "Opus 5.5", Value: "xhigh", Levels: []string{"low", "high", "xhigh"}},
		{Model: "claude-fable-5-2", Title: "Fable 5.2", Value: "", Levels: []string{"low", "high"}},
		{Model: "claude-legacy-off-1", Title: "Legacy Off", Value: "high", Levels: []string{}},
		{Model: "claude-opus-4-6", Title: "Opus 4.6", Value: "high", Levels: claudeDefault},
		{Model: "claude-fable-5-1", Title: "Fable 5.1", Value: "low", Levels: claudeDefault},
		{Model: "", Title: "", Value: "medium", Levels: claudeDefault},
	}
	if !reflect.DeepEqual(got.Rows, wantRows) {
		t.Fatalf("Rows mismatch:\ngot  = %#v\nwant = %#v", got.Rows, wantRows)
	}
}

func TestBuildEffortConfigFixedRelayTitlesAndUnknownSource(t *testing.T) {
	claudeInfo := harnessdef.For(sessionproto.HarnessClaude).Info()
	claudeDefault := []string{"low", "medium", "high", "xhigh", "max"}

	relayModels := []chat.ModelChoice{
		{Value: "claude-opus-5-5", Label: "Relay Custom Opus", ID: "claude-opus-5-5", IDName: "Opus 5.5"},
	}
	relayGot := claudecfg.BuildEffortConfig(claudeInfo, claudecfg.ModelSourceRelay, relayModels, coreapi.Defaults{})
	if len(relayGot.Rows) != 2 || relayGot.Rows[0].Title != "Relay Custom Opus" || relayGot.Rows[1].Model != "" {
		t.Fatalf("中转应优先保留中转展示名且末尾附其他模型：%#v", relayGot.Rows)
	}

	// 模型清单尚未就绪时（unknown）仍列出已配置项与「其他模型」
	unknownGot := claudecfg.BuildEffortConfig(claudeInfo, claudecfg.ModelSourceUnknown, nil, coreapi.Defaults{
		Efforts: []coreapi.ModelEffort{{Model: "claude-opus-5-5", Level: "high"}},
	})
	wantUnknown := []claudecfg.EffortRow{
		{Model: "claude-opus-5-5", Title: "Opus 5.5", Value: "high", Levels: claudeDefault},
		{Model: "", Title: "", Value: "", Levels: claudeDefault},
	}
	if !reflect.DeepEqual(unknownGot.Rows, wantUnknown) {
		t.Fatalf("unknown 来源行不对：\ngot  = %#v\nwant = %#v", unknownGot.Rows, wantUnknown)
	}
}

// 固定分档却没下发档位时「其他模型」一行用 sessionproto.FallbackEffortLevels，不冒出 none。
func TestBuildEffortConfigFixedWithoutLevelsFallsBackWithoutNone(t *testing.T) {
	info := sessionproto.HarnessInfo{Caps: sessionproto.HarnessCaps{Effort: sessionproto.EffortFixed}}
	got := claudecfg.BuildEffortConfig(info, claudecfg.ModelSourceUnknown, nil, coreapi.Defaults{})
	if len(got.Rows) != 1 || got.Rows[0].Model != "" || !slices.Equal(got.Rows[0].Levels, sessionproto.FallbackEffortLevels) {
		t.Fatalf("回退档位不对：%#v", got.Rows)
	}
	if slices.Contains(got.Rows[0].Levels, "none") {
		t.Fatalf("回退档位不该含 none：%v", got.Rows[0].Levels)
	}
}

func TestBuildEffortConfigPerModel(t *testing.T) {
	agyInfo := harnessdef.For(sessionproto.HarnessAgy).Info()
	models := []chat.ModelChoice{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "gemini-4-neon", EffortLevels: []string{"xhigh", "low", "medium", "high", "bogus"}},
		{Value: "gpt-alias", Label: "GPT-5.4", ID: "gpt-5.4", EffortLevels: []string{"low", "medium", "high"}},
		{Value: "gpt-oss-120b-medium", Label: "GPT-OSS 120B (Medium)", ID: "gpt-oss-120b-medium", EffortLevels: nil},
		{Value: "gpt-oss-120b", Label: "GPT-OSS 120B", ID: "gpt-oss-120b", EffortLevels: []string{"low", "high"}},
		{Value: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)", ID: "gemini-pro-orchestrator-neon", EffortLevels: []string{}, Orchestrator: true},
	}

	// 1) 精确命中并过滤非法档位、按标准顺序排序
	got := claudecfg.BuildEffortConfig(agyInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gemini-4-neon", Effort: "xhigh"})
	if got.InlineValue != "xhigh" || !slices.Equal(got.InlineLevels, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("精确命中异常：%+v", got)
	}

	// 模型声明了 none（Antigravity CLI 的不思考）时认得它，排在 low 前
	none := claudecfg.BuildEffortConfig(agyInfo, claudecfg.ModelSourceHarness, []chat.ModelChoice{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "gemini-4-neon", EffortLevels: []string{"high", "low", "none"}},
	}, coreapi.Defaults{Model: "gemini-4-neon", Effort: "none"})
	if none.InlineValue != "none" || !slices.Equal(none.InlineLevels, []string{"none", "low", "high"}) {
		t.Fatalf("声明了 none 的模型档位异常：%+v", none)
	}

	// 2) 按 ID 命中并保留超出可选档位的当前值由前端展示
	byID := claudecfg.BuildEffortConfig(agyInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-5.4", Effort: "ultra"})
	if byID.InlineValue != "ultra" || !slices.Equal(byID.InlineLevels, []string{"low", "medium", "high"}) {
		t.Fatalf("按 ID 命中异常：%+v", byID)
	}

	// 3) 变体后缀回落匹配基础模型
	variant := claudecfg.BuildEffortConfig(agyInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gemini-4-neon-xhigh", Effort: "xhigh"})
	if !slices.Equal(variant.InlineLevels, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("变体后缀回落匹配异常：%+v", variant)
	}

	// 4) 精确命中未声明档位的条目时不再误剥离后缀匹配基础模型
	exactUndeclared := claudecfg.BuildEffortConfig(agyInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-oss-120b-medium", Effort: "low"})
	if len(exactUndeclared.InlineLevels) != 0 {
		t.Fatalf("精确命中未声明档位条目不应回落剥离后缀：%+v", exactUndeclared)
	}

	// 5) 中转、未设模型、default、Orchestrator 均隐藏
	for _, tc := range []struct {
		name   string
		source string
		model  string
	}{
		{"relay", claudecfg.ModelSourceRelay, "gemini-4-neon"},
		{"unknown", claudecfg.ModelSourceUnknown, "gemini-4-neon"},
		{"empty", claudecfg.ModelSourceHarness, ""},
		{"default", claudecfg.ModelSourceHarness, "default"},
		{"orchestrator", claudecfg.ModelSourceHarness, "gemini-pro-orchestrator-neon"},
	} {
		res := claudecfg.BuildEffortConfig(agyInfo, tc.source, models, coreapi.Defaults{Model: tc.model, Effort: "high"})
		if len(res.InlineLevels) != 0 || res.InlineClearable {
			t.Errorf("%s 不应展示内联思考强度：%+v", tc.name, res)
		}
	}
}

func TestBuildEffortConfigCodexStandalone(t *testing.T) {
	codexInfo := harnessdef.For(sessionproto.HarnessCodex).Info()
	allKnown := sessionproto.FallbackEffortLevels
	models := []chat.ModelChoice{
		{Value: "gpt-5.4", Label: "GPT-5.4", ID: "gpt-5.4", EffortLevels: []string{"low", "medium", "high", "xhigh"}},
		{Value: "gpt-5.3-codex", Label: "GPT-5.3 Codex", ID: "gpt-5.3-codex", EffortLevels: nil},
		{Value: "gpt-5.4-mini", Label: "GPT-5.4 Mini", ID: "gpt-5.4-mini", EffortLevels: nil},
		{Value: "gpt-no-effort", Label: "No Effort", ID: "gpt-no-effort", EffortLevels: []string{}},
	}

	// 1) 未指定默认模型或 default 时仍可配置并支持清回默认
	for _, m := range []string{"", "default"} {
		got := claudecfg.BuildEffortConfig(codexInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: m, Effort: "high"})
		if !got.InlineClearable || got.InlineValue != "high" || !slices.Equal(got.InlineLevels, allKnown) {
			t.Fatalf("model=%q 应展示可清回默认的全部档位：%+v", m, got)
		}
	}

	// 2) 选中已声明档位的模型时收窄为该模型档位
	narrow := claudecfg.BuildEffortConfig(codexInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-5.4", Effort: ""})
	if !narrow.InlineClearable || narrow.InlineValue != "" || !slices.Equal(narrow.InlineLevels, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("gpt-5.4 应收窄为 4 档且可清空：%+v", narrow)
	}

	// 3) 仅回退清单（EffortLevels == nil）或中转模式时按 ModelEfforts / FallbackEffortLevels 兜底展示
	mini := claudecfg.BuildEffortConfig(codexInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-5.4-mini", Effort: "medium"})
	if !mini.InlineClearable || !slices.Equal(mini.InlineLevels, []string{"low", "medium", "high"}) {
		t.Fatalf("mini 回退档位异常：%+v", mini)
	}
	relay := claudecfg.BuildEffortConfig(codexInfo, claudecfg.ModelSourceRelay, []chat.ModelChoice{
		{Value: "custom-codex", Label: "Custom Codex", ID: "custom-codex"},
	}, coreapi.Defaults{Model: "custom-codex", Effort: "xhigh"})
	if !relay.InlineClearable || relay.InlineValue != "xhigh" || !slices.Equal(relay.InlineLevels, allKnown) {
		t.Fatalf("Codex 中转应支持独立默认思考强度：%+v", relay)
	}
	unknownSrc := claudecfg.BuildEffortConfig(codexInfo, claudecfg.ModelSourceUnknown, nil, coreapi.Defaults{Model: "", Effort: "low"})
	if !unknownSrc.InlineClearable || unknownSrc.InlineValue != "low" || !slices.Equal(unknownSrc.InlineLevels, allKnown) {
		t.Fatalf("Codex 清单未就绪时仍应展示独立思考强度：%+v", unknownSrc)
	}

	// 4) 明确不支持思考强度的模型：未配置时隐藏，已配置遗留值时保留该值以便清回默认
	denyEmpty := claudecfg.BuildEffortConfig(codexInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-no-effort", Effort: ""})
	if len(denyEmpty.InlineLevels) != 0 || denyEmpty.InlineClearable {
		t.Fatalf("显式不支持且未配置应隐藏：%+v", denyEmpty)
	}
	denyLegacy := claudecfg.BuildEffortConfig(codexInfo, claudecfg.ModelSourceHarness, models, coreapi.Defaults{Model: "gpt-no-effort", Effort: "high"})
	if !denyLegacy.InlineClearable || denyLegacy.InlineValue != "high" || !slices.Equal(denyLegacy.InlineLevels, []string{"high"}) {
		t.Fatalf("显式不支持但已配置遗留值应允许清回默认：%+v", denyLegacy)
	}
}

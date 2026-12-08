package chat

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestBuildModelMenuAndEffortSpec(t *testing.T) {
	noEffort := false
	models := []ModelOption{
		{Value: DefaultModel, DisplayName: "Default"},
		{Value: "opus", DisplayName: "Opus 4.6", ResolvedModel: "claude-opus-4-6"},
		{Value: "claude-opus-4-5", DisplayName: "Opus 4.5"},
		{Value: "haiku", DisplayName: "Haiku 4.5", ResolvedModel: "claude-haiku-4-5", SupportsEffort: &noEffort},
	}
	chosen := "opus"
	spec := BuildModelMenu(ModelMenuInput{
		State:         State{Model: &chosen, ReportedModel: "claude-opus-4-6", Process: true},
		Catalog:       coreapi.ModelCatalog{Model: "sonnet"},
		HarnessModels: models,
		Tool:          sessionproto.HarnessClaude,
		Ready:         true,
	})
	if !spec.Available || !spec.Harness || !spec.CanOpen {
		t.Fatalf("unexpected availability: %+v", spec)
	}
	if spec.Chosen != "opus" || spec.ChosenName != "Opus 4.6" || spec.InUse != "Opus 4.6" {
		t.Fatalf("unexpected model labels: %+v", spec)
	}
	if len(spec.Latest) != 2 || len(spec.Older) != 1 || spec.Older[0].Value != "claude-opus-4-5" {
		t.Fatalf("unexpected split choices: latest=%+v older=%+v", spec.Latest, spec.Older)
	}

	// 中转模式回退 catalog.Model，不允许 harness 默认项
	relaySpec := BuildModelMenu(ModelMenuInput{
		State:   State{Process: false},
		Catalog: coreapi.ModelCatalog{Relay: "my-relay", Model: "gpt-5", Models: []coreapi.RelayModel{{ID: "gpt-5", DisplayName: "GPT-5"}}},
		Tool:    sessionproto.HarnessClaude,
		Ready:   true,
	})
	if !relaySpec.Available || relaySpec.Harness || !relaySpec.CanOpen || relaySpec.InUse != "GPT-5" {
		t.Fatalf("unexpected relay spec: %+v", relaySpec)
	}

	// 思考强度可见性
	haiku := "haiku"
	eff := BuildEffortSpec(State{Model: &haiku, Models: models}, "")
	if eff.Visible || len(eff.Levels) != 0 {
		t.Fatalf("haiku with supportsEffort=false should hide effort: %+v", eff)
	}
	high := "high"
	effOpus := BuildEffortSpec(State{Model: &chosen, Effort: &high, Models: models}, "")
	if !effOpus.Visible || effOpus.Active != "high" || effOpus.ActiveIndex != 3 {
		t.Fatalf("unexpected opus effort spec: %+v", effOpus)
	}

	// 配置页默认模型列表构建
	choices := BuildModelChoices(spec.LatestOptions, spec.OlderOptions)
	if len(choices) != 3 || choices[2].Older != true || choices[2].Value != "claude-opus-4-5" {
		t.Fatalf("unexpected BuildModelChoices: %+v", choices)
	}
	// 完整 ID 的可读名由中枢给（按模型存的思考强度照它说是哪个模型）
	if choices[2].IDName != "Opus 4.5" || choices[1].IDName != "Haiku 4.5" {
		t.Fatalf("完整 ID 的名字：%q %q", choices[2].IDName, choices[1].IDName)
	}
	if !slices.Equal(choices[1].EffortLevels, []string{}) {
		t.Fatalf("expected empty non-nil effortLevels for haiku: %#v", choices[1].EffortLevels)
	}
}

// 没选模型的两个对话：一个用的就是「默认」现在指向的，一个照会话记录接着别的模型，后者不能也写成默认。
func TestBuildModelMenuInUseIsDefault(t *testing.T) {
	models := []ModelOption{
		{Value: DefaultModel, DisplayName: "Default (recommended)", ResolvedModel: "claude-opus-5-5"},
		{Value: "claude-opus-5-5", DisplayName: "Opus 5.5"},
		{Value: "claude-fable-5-2", DisplayName: "Fable 5.2"},
	}
	for _, tc := range []struct {
		name     string
		reported string
		models   []ModelOption
		want     bool
	}{
		{"用的是默认指向的", "claude-opus-5-5", models, true},
		{"接着别的模型", "claude-fable-5-2", models, false},
		{"清单没报默认指向谁", "claude-fable-5-2", []ModelOption{{Value: DefaultModel, DisplayName: "Default"}}, true},
	} {
		spec := BuildModelMenu(ModelMenuInput{
			State:         State{ReportedModel: tc.reported, Process: true},
			HarnessModels: tc.models,
			Tool:          sessionproto.HarnessClaude,
			Ready:         true,
		})
		if spec.InUseIsDefault != tc.want || spec.InUse == "" {
			t.Errorf("%s：InUse=%q InUseIsDefault=%v，要 %v", tc.name, spec.InUse, spec.InUseIsDefault, tc.want)
		}
	}
}

func TestBuildModelMenuResolvesDisplayNameBeforeReady(t *testing.T) {
	chosen := "gemini-4-neon"
	// 重开 Antigravity 对话首帧：ModelCatalog 尚未就绪（Ready=false），但初始快照已带 State.Models
	spec := BuildModelMenu(ModelMenuInput{
		State: State{
			Model:         &chosen,
			ReportedModel: "gemini-4-neon-high",
			Models: []ModelOption{
				{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
			},
		},
		Tool:  sessionproto.HarnessAgy,
		Ready: false,
	})
	if spec.InUse != "Gemini 4 Neon" {
		t.Fatalf("Ready=false 时 InUse = %q，期望 Gemini 4 Neon", spec.InUse)
	}
	if spec.ChosenName != "Gemini 4 Neon" {
		t.Fatalf("Ready=false 时 ChosenName = %q，期望 Gemini 4 Neon", spec.ChosenName)
	}

	// Ready=false 且 State.Models 为空，但中枢已有缓存的 Catalog.Models
	specFromCatalog := BuildModelMenu(ModelMenuInput{
		State: State{ReportedModel: "gemini-4-neon-high"},
		Catalog: coreapi.ModelCatalog{
			Models: []coreapi.RelayModel{{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}},
		},
		Tool:  sessionproto.HarnessAgy,
		Ready: false,
	})
	if specFromCatalog.InUse != "Gemini 4 Neon" {
		t.Fatalf("从缓存 Catalog 解析 InUse = %q，期望 Gemini 4 Neon", specFromCatalog.InUse)
	}
}

func TestBuildModelMenuDefaultVariantAndEffortFallbackLists(t *testing.T) {
	catalogModels := []ModelOption{
		{Value: DefaultModel, DisplayName: "Default", ResolvedModel: "gemini-4-neon"},
		{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon", SupportedEffortLevels: []string{"low", "medium", "high", "xhigh"}},
	}
	spec := BuildModelMenu(ModelMenuInput{
		State: State{
			Harness:       sessionproto.HarnessAgy,
			ReportedModel: "gemini-4-neon-xhigh",
			Process:       true,
			Models:        []ModelOption{{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}},
		},
		HarnessModels: catalogModels,
		Tool:          sessionproto.HarnessAgy,
		Ready:         true,
	})
	if !spec.InUseIsDefault || spec.InUse != "Gemini 4 Neon" {
		t.Fatalf("expected InUseIsDefault=true and InUse=Gemini 4 Neon, got %+v", spec)
	}
	xhigh := "xhigh"
	eff := BuildEffortSpec(State{
		Harness:       sessionproto.HarnessAgy,
		ReportedModel: "gemini-4-neon-xhigh",
		Effort:        &xhigh,
		Models:        []ModelOption{{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}},
	}, spec.FallbackModel, spec.LatestOptions, spec.OlderOptions)
	if !slices.Equal(eff.Levels, []string{"low", "medium", "high", "xhigh"}) || eff.ActiveIndex != 4 {
		t.Fatalf("BuildEffortSpec across State.Models and menu fallback = %+v", eff)
	}
}

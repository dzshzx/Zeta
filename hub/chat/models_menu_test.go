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
	if !slices.Equal(choices[1].EffortLevels, []string{}) {
		t.Fatalf("expected empty non-nil effortLevels for haiku: %#v", choices[1].EffortLevels)
	}
}

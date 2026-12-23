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
		State:         State{Harness: sessionproto.HarnessAgy, Model: &chosen, ReportedModel: "claude-opus-4-6", Process: true},
		Catalog:       coreapi.ModelCatalog{Model: "sonnet"},
		HarnessModels: models,
		Tool:          sessionproto.HarnessAgy,
		Ready:         true,
	})
	if !spec.Available || !spec.Harness || !spec.CanOpen {
		t.Fatalf("unexpected availability: %+v", spec)
	}
	if spec.Chosen != "opus" || spec.ChosenName != "Opus 4.6" {
		t.Fatalf("unexpected model labels: %+v", spec)
	}
	if len(spec.Latest) != 2 || len(spec.Older) != 1 || spec.Older[0].Value != "claude-opus-4-5" {
		t.Fatalf("unexpected split choices: latest=%+v older=%+v", spec.Latest, spec.Older)
	}

	relaySpec := BuildModelMenu(ModelMenuInput{
		State:   State{Harness: sessionproto.HarnessAgy, Process: false},
		Catalog: coreapi.ModelCatalog{Relay: "my-relay", Model: "gpt-5", Models: []coreapi.RelayModel{{ID: "gpt-5", DisplayName: "GPT-5"}}},
		Tool:    sessionproto.HarnessAgy,
		Ready:   true,
	})
	if !relaySpec.Available || relaySpec.Harness || !relaySpec.CanOpen || relaySpec.ChosenName != "GPT-5" {
		t.Fatalf("unexpected relay spec: %+v", relaySpec)
	}

	haiku := "haiku"
	eff := BuildEffortSpec(State{Harness: sessionproto.HarnessAgy, Model: &haiku, Models: models}, "", "")
	if eff.Visible || len(eff.Levels) != 0 {
		t.Fatalf("haiku with supportsEffort=false should hide effort: %+v", eff)
	}
	high := "high"
	effOpus := BuildEffortSpec(State{Harness: sessionproto.HarnessAgy, Model: &chosen, Effort: &high, Models: models}, "", "")
	if !effOpus.Visible || effOpus.Active != "high" || effOpus.ActiveIndex != 3 {
		t.Fatalf("unexpected opus effort spec: %+v", effOpus)
	}

	choices := BuildModelChoices(spec.LatestOptions, spec.OlderOptions)
	if len(choices) != 3 || choices[2].Older != true || choices[2].Value != "claude-opus-4-5" {
		t.Fatalf("unexpected BuildModelChoices: %+v", choices)
	}
	if choices[2].IDName != "Opus 4.5" || choices[1].IDName != "Haiku 4.5" {
		t.Fatalf("完整 ID 的名字：%q %q", choices[2].IDName, choices[1].IDName)
	}
	if !slices.Equal(choices[1].EffortLevels, []string{}) {
		t.Fatalf("expected empty non-nil effortLevels for haiku: %#v", choices[1].EffortLevels)
	}
}

func TestBuildModelMenuCheckedAlias(t *testing.T) {
	models := []ModelOption{{Value: DefaultModel, ResolvedModel: "claude-opus-5-5"}, {Value: "opus", ResolvedModel: "claude-opus-5-5"}, {Value: "sonnet", ResolvedModel: "claude-sonnet-5-5"}}
	for reported, want := range map[string]string{"": "opus", "claude-sonnet-5-5": "sonnet"} {
		spec := BuildModelMenu(ModelMenuInput{State: State{Harness: sessionproto.HarnessAgy, ReportedModel: reported}, HarnessModels: models, Tool: sessionproto.HarnessAgy, Ready: true})
		if spec.Chosen != want || len(spec.Latest) != 2 {
			t.Fatalf("实际模型 %s：%+v", reported, spec)
		}
	}
}

func TestBuildModelMenuResolvesDisplayNameBeforeReady(t *testing.T) {
	chosen := "gemini-4-neon"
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
	if spec.ChosenName != "Neon" {
		t.Fatalf("Ready=false 时 ChosenName = %q，期望 Neon", spec.ChosenName)
	}

	specFromCatalog := BuildModelMenu(ModelMenuInput{
		State: State{ReportedModel: "gemini-4-neon-high"},
		Catalog: coreapi.ModelCatalog{
			Models: []coreapi.RelayModel{{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}},
		},
		Tool:  sessionproto.HarnessAgy,
		Ready: false,
	})
	if specFromCatalog.ChosenName != "Neon" {
		t.Fatalf("从缓存 Catalog 解析 InUse = %q，期望 Neon", specFromCatalog.ChosenName)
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
	if spec.Chosen != "gemini-4-neon" || spec.ChosenName != "Neon" {
		t.Fatalf("应选中 Neon, got %+v", spec)
	}
	xhigh := "xhigh"
	eff := BuildEffortSpec(State{
		Harness:       sessionproto.HarnessAgy,
		ReportedModel: "gemini-4-neon-xhigh",
		Effort:        &xhigh,
		Models:        []ModelOption{{Value: "gemini-4-neon", DisplayName: "Gemini 4 Neon"}},
	}, spec.FallbackModel, "", spec.LatestOptions, spec.OlderOptions)
	if !slices.Equal(eff.Levels, []string{"low", "medium", "high", "xhigh"}) || eff.ActiveIndex != 4 {
		t.Fatalf("BuildEffortSpec across State.Models and menu fallback = %+v", eff)
	}
}

func TestEffortMenuFollowsRelayWhenRestoringHistory(t *testing.T) {
	s := State{Harness: sessionproto.HarnessCodex, ReportedModel: "old", Models: []ModelOption{
		{Value: "old", SupportedEffortLevels: []string{"low", "ultra"}},
		{Value: "new", SupportedEffortLevels: []string{"medium", "ultra"}},
	}}
	s.Usage.AppliedEffort = "low"
	catalog := coreapi.ModelCatalog{Relay: "relay", Model: "new", Effort: "high", Models: []coreapi.RelayModel{
		{ID: "new", SupportedEffortLevels: []string{"low", "high", "persistent"}},
		{ID: "old", SupportedEffortLevels: []string{"medium"}},
	}}
	menu := func() ModelMenuSpec {
		return BuildModelMenu(ModelMenuInput{Tool: s.Harness, State: s, Ready: true, Catalog: catalog})
	}
	m := menu()
	eff := m.EffortMenu(s)
	if m.Chosen != "new" || !slices.Equal(eff.Levels, []string{"low", "high"}) || eff.Active != "high" || !slices.Equal(eff.Modes, []MenuChoice{{"persistent", "Persistent"}}) {
		t.Fatalf("错误地沿用了历史模型或强度 %+v", eff)
	}
	s.Process = true
	m = menu()
	if got := m.EffortMenu(s); m.Chosen != "old" || !slices.Equal(got.Levels, []string{"medium"}) || len(got.Modes) != 0 {
		t.Fatalf("进程已上报模型，应使用中转里该模型的档位 %+v", got)
	}
}

func TestCodexEffortModes(t *testing.T) {
	for _, tool := range []string{sessionproto.HarnessCodex, sessionproto.HarnessAgy} {
		o := ModelOption{Value: "astra", DefaultEffort: "medium", SupportedEffortLevels: []string{"persistent", "low", "medium", "high", "xhigh", "max", "ultra", "ultra"}}
		s := State{Harness: tool, Models: []ModelOption{o}}
		spec := BuildModelMenu(ModelMenuInput{Tool: tool, State: s, Ready: true, Catalog: coreapi.ModelCatalog{Model: "astra", Effort: "persistent"}})
		e := spec.EffortMenu(s)
		if !slices.Equal(e.Levels, sessionproto.EffortLevels) || spec.Chosen != "astra" || s.Model != nil || s.Effort != nil {
			t.Fatalf("%s：%+v / %+v", tool, spec, e)
		}
		if tool != sessionproto.HarnessCodex {
			if len(e.Modes) != 0 || e.Active != "medium" {
				t.Fatal(tool, e)
			}
			continue
		}
		if !slices.Equal(e.Modes, []MenuChoice{{"ultra", "Ultra"}, {"persistent", "Persistent"}}) || e.Active != "persistent" || e.ActiveIndex != 0 {
			t.Fatal(e)
		}
		s.Usage.AppliedEffort = "ultra"
		if got := spec.EffortMenu(s); got.Active != "ultra" {
			t.Fatal(got)
		}
		s.Models[0].SupportedEffortLevels = []string{"medium", "persistent"}
		if got := spec.EffortMenu(s); len(got.Modes) != 1 || got.Modes[0].Value != "persistent" {
			t.Fatal(got)
		}
		s.Models[0].SupportedEffortLevels = []string{"medium"}
		if got := spec.EffortMenu(s); len(got.Modes) != 0 || got.Active != "medium" || got.ActiveIndex != 1 {
			t.Fatal(got)
		}
	}
}

func TestAgyNewChatModelSwitchInheritsDefaultEffort(t *testing.T) {
	yes, no := true, false
	cat := coreapi.ModelCatalog{
		Model:  "gemini-4-neon",
		Effort: "xhigh",
		ModelEfforts: map[string]string{
			"gemini-4-neon": "xhigh",
		},
		Models: []coreapi.RelayModel{
			{ID: "gemini-4-neon", DisplayName: "Gemini Neon", DefaultEffort: "high", SupportsEffort: &yes, SupportedEffortLevels: []string{"low", "medium", "high", "xhigh"}},
			{ID: "gemini-helium", DisplayName: "Gemini Helium", DefaultEffort: "medium", SupportsEffort: &yes, SupportedEffortLevels: []string{"low", "medium", "high", "xhigh"}},
			{ID: "gemini-4-carbon", DisplayName: "Gemini Carbon", DefaultEffort: "medium", SupportsEffort: &yes, SupportedEffortLevels: []string{"low", "medium", "high"}},
			{ID: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)", SupportsEffort: &no, SupportedEffortLevels: []string{}},
		},
	}
	check := func(model *string, wantVisible bool, wantActive string) {
		t.Helper()
		s := State{Harness: sessionproto.HarnessAgy, Model: model}
		spec := BuildModelMenu(ModelMenuInput{Tool: sessionproto.HarnessAgy, State: s, Ready: true, Catalog: cat})
		eff := spec.EffortMenu(s)
		if eff.Visible != wantVisible || eff.Active != wantActive {
			t.Fatalf("model=%v: got visible=%v active=%q, want visible=%v active=%q", model, eff.Visible, eff.Active, wantVisible, wantActive)
		}
	}
	helium := "gemini-helium"
	carbon := "gemini-4-carbon"
	orch := "gemini-pro-orchestrator-neon"
	check(nil, true, "xhigh")
	check(&helium, true, "xhigh")
	check(&carbon, true, "medium")
	check(&orch, false, "")
}

func TestConfigOptionsFallbackForModelsAndEffort(t *testing.T) {
	opts := []ConfigOption{
		{
			ID:           "model",
			Category:     "model",
			CurrentValue: "dyn-model-a",
			Options: []ConfigOptionChoice{
				{Value: "dyn-model-a", Name: "Dynamic A"},
				{Value: "dyn-model-b", Name: "Dynamic B"},
			},
		},
		{
			ID:           "thought_level",
			Category:     "reasoning",
			CurrentValue: "high",
			Options: []ConfigOptionChoice{
				{Value: "low", Name: "Low"},
				{Value: "high", Name: "High"},
			},
		},
	}
	var spec ModelMenuSpec
	ApplyConfigOptionModels(&spec, opts)
	if !spec.CanOpen || spec.Chosen != "dyn-model-a" || spec.ChosenName != "Dynamic A" || len(spec.Latest) != 2 {
		t.Fatalf("ApplyConfigOptionModels = %+v", spec)
	}
	workingSpec := BuildModelMenu(ModelMenuInput{Tool: sessionproto.HarnessAgy, Ready: true, AccountWorking: true})
	ApplyConfigOptionModels(&workingSpec, opts)
	if workingSpec.Available || workingSpec.CanOpen {
		t.Fatalf("切号期间 ApplyConfigOptionModels 不应强行开启模型菜单：%+v", workingSpec)
	}
	var eff EffortSpec
	dyn := ApplyConfigOptionEffort(&eff, opts)
	if !eff.Visible || eff.Active != "high" || eff.ActiveIndex != 2 || !slices.Equal(eff.Levels, []string{"low", "high"}) || len(dyn) != 2 {
		t.Fatalf("ApplyConfigOptionEffort = %+v dyn=%+v", eff, dyn)
	}
}

package chat

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestModelIconKey(t *testing.T) {
	cases := map[string]string{
		"":                                    ModelIconDefault,
		"default":                             ModelIconDefault,
		"opus":                                "claude.opus",
		"opus[1m]":                            "claude.opus",
		"fable":                               ModelIconGeneric,
		"claude-opus-5-5":                     "claude.opus",
		"claude-opus-5-5[1m]":                 "claude.opus",
		"claude-haiku-4-5-20251001":           ModelIconGeneric,
		"claude-sonnet-5-5-thinking":          "claude.sonnet",
		"claude-3-5-sonnet-20241022":          "claude.sonnet",
		"claude-mythos-1":                     ModelIconGeneric,
		"claude-instant-1":                    ModelIconGeneric,
		"gemini-4-neon":                       "agy.neon",
		"gemini-4-neon-high":                  "agy.neon",
		"gemini-helium":                       "agy.helium",
		"gemini-helium-xhigh":                 "agy.helium",
		"gemini-helium-tiered-xhigh":          "agy.helium",
		"gemini-helium-20261201":              "agy.helium",
		"gemini-helium-tiered-20261201":       "agy.helium",
		"gemini-helium-tiered-tiered":         ModelIconGeneric,
		"gemini-4-helium":                     "agy.helium",
		"gemini-4-hydrogen-tiered-high":       "agy.hydrogen",
		"gemini-4-hydrogen-tiered-20261201":   "agy.hydrogen",
		"gemini-4-hydrogen-tiered-2026-12-01": "agy.hydrogen",
		"gemini-4-hydrogen-low":               "agy.hydrogen",
		"gemini-4-carbon":                     "agy.carbon",
		"gemini-4-argon":                      "agy.argon",
		"gemini-4-pro":                        ModelIconGeneric,
		"claude-opus-5-5-tiered":              ModelIconGeneric,
		"gpt-6.2-astra-tiered":                "codex.gpt",
		"gemini-pro-orchestrator-neon":        "agy.orch.neon",
		"gemini-pro-orchestrator-helium":      "agy.orch.helium",
		"gemini-pro-orchestrator-argon":       "agy.orch.argon",
		"gemini-pro-orchestrator-carbon":      "agy.orch.carbon",
		"gemini-pro-orchestrator":             "agy.orch.carbon",
		"gemini-pro-orchestrator-xenon":       ModelIconGeneric,
		"gpt-6.2-astra":                       "codex.astra",
		"gpt-6-sol":                           "codex.sol",
		"gpt-6.1-terra":                       "codex.terra",
		"gpt-6-luna":                          "codex.luna",
		"gpt-5.4":                             "codex.gpt",
		"gpt-5.3-codex":                       "codex.gpt",
		"deepseek-v3":                         ModelIconGeneric,
		"some-relay-model":                    ModelIconGeneric,
		"Q":                                   ModelIconGeneric,
	}
	for id, want := range cases {
		if got := ModelIconKey(id); got != want {
			t.Errorf("ModelIconKey(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestBuildModelMenuIconKey(t *testing.T) {
	models := []ModelOption{
		{Value: DefaultModel, ResolvedModel: "claude-opus-5-5"},
		{Value: "sonnet", ResolvedModel: "claude-sonnet-5-5"},
	}
	chosen := "sonnet"
	cases := []struct {
		name  string
		state State
		want  string
	}{
		{"没选没报看默认指向", State{Models: models}, "claude.opus"},
		{"在用的优先于默认", State{Models: models, ReportedModel: "claude-sonnet-5-5", Process: true}, "claude.sonnet"},
		{"选的优先于在用的", State{Models: models, ReportedModel: "claude-opus-5-5", Model: &chosen}, "claude.sonnet"},
		{"什么都说不出", State{}, ModelIconDefault},
	}
	for _, c := range cases {
		spec := BuildModelMenu(ModelMenuInput{State: c.state, Tool: "claude", Ready: true})
		if spec.IconKey != c.want {
			t.Errorf("%s: IconKey = %q, want %q", c.name, spec.IconKey, c.want)
		}
	}

	orchModels := []ModelOption{
		{Value: "gemini-pro-orchestrator", DisplayName: "Orchestrator (Carbon)"},
		{Value: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
	}
	orchChosen := "gemini-pro-orchestrator"
	spec := BuildModelMenu(ModelMenuInput{
		State: State{Models: orchModels, Model: &orchChosen},
		Tool:  "antigravity",
		Ready: true,
	})
	if spec.IconKey != "agy.orch.carbon" || spec.IconSymbol != "C" {
		t.Errorf("Orchestrator (Carbon) Icon = (%q, %q), want (agy.orch.carbon, C)", spec.IconKey, spec.IconSymbol)
	}
	hydrogenModels := []ModelOption{
		{Value: "gemini-pro-orchestrator", DisplayName: "Orchestrator (Hydrogen)"},
	}
	specH := BuildModelMenu(ModelMenuInput{
		State: State{Models: hydrogenModels, Model: &orchChosen},
		Tool:  "antigravity",
		Ready: true,
	})
	if specH.IconKey != "agy.orch.hydrogen" || specH.IconSymbol != "H" {
		t.Errorf("Orchestrator (Hydrogen) Icon = (%q, %q), want (agy.orch.hydrogen, H)", specH.IconKey, specH.IconSymbol)
	}
	heliumModels := []ModelOption{
		{Value: "gemini-pro-orchestrator", DisplayName: "Orchestrator (Helium)"},
	}
	specHe := BuildModelMenu(ModelMenuInput{
		State: State{Models: heliumModels, Model: &orchChosen},
		Tool:  "antigravity",
		Ready: true,
	})
	if specHe.IconKey != "agy.orch.helium" || specHe.IconSymbol != "He" {
		t.Errorf("Orchestrator (Helium) Icon = (%q, %q), want (agy.orch.helium, He)", specHe.IconKey, specHe.IconSymbol)
	}
	if got := ModelIconSymbol("agy.helium"); got != "He" {
		t.Errorf("ModelIconSymbol(agy.helium) = %q, want He", got)
	}
	if got := ModelIconSymbol("claude.opus"); got != "" {
		t.Errorf("ModelIconSymbol(claude.opus) = %q, want empty", got)
	}
	xenonModels := []ModelOption{
		{Value: "gemini-pro-orchestrator", DisplayName: "Orchestrator (Xenon)"},
	}
	specXe := BuildModelMenu(ModelMenuInput{
		State: State{Models: xenonModels, Model: &orchChosen},
		Tool:  "antigravity",
		Ready: true,
	})
	if specXe.IconKey != ModelIconGeneric || specXe.IconSymbol != "" {
		t.Errorf("Orchestrator (Xenon) Icon = (%q, %q), want (generic, \"\")", specXe.IconKey, specXe.IconSymbol)
	}
	for _, el := range sessionproto.AgyElements() {
		if k := ModelIconKey("gemini-" + el.Key); k != "agy."+el.Key {
			t.Errorf("ModelIconKey(gemini-%s) = %q, want agy.%s", el.Key, k, el.Key)
		}
		if k := ModelIconKey("gemini-pro-orchestrator-" + el.Key); k != "agy.orch."+el.Key {
			t.Errorf("ModelIconKey(gemini-pro-orchestrator-%s) = %q, want agy.orch.%s", el.Key, k, el.Key)
		}
		if s := ModelIconSymbol("agy." + el.Key); s != el.Symbol {
			t.Errorf("ModelIconSymbol(agy.%s) = %q, want %q", el.Key, s, el.Symbol)
		}
		if s := ModelIconSymbol("agy.orch." + el.Key); s != el.Symbol {
			t.Errorf("ModelIconSymbol(agy.orch.%s) = %q, want %q", el.Key, s, el.Symbol)
		}
	}
}

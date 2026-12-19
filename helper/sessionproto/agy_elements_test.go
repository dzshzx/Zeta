package sessionproto

import "testing"

func TestAgyElementLookupAndTokens(t *testing.T) {
	want := map[string]AgyElement{
		"neon":     {Key: "neon", Name: "Neon", Symbol: "Ne"},
		"Helium":   {Key: "helium", Name: "Helium", Symbol: "He"},
		"HYDROGEN": {Key: "hydrogen", Name: "Hydrogen", Symbol: "H"},
		" carbon ": {Key: "carbon", Name: "Carbon", Symbol: "C"},
		"argon":    {Key: "argon", Name: "Argon", Symbol: "Ar"},
	}
	for in, w := range want {
		got, ok := LookupAgyElement(in)
		if !ok || got != w {
			t.Errorf("LookupAgyElement(%q) = (%+v, %v), want (%+v, true)", in, got, ok, w)
		}
	}
	if _, ok := LookupAgyElement("xenon"); ok {
		t.Error("LookupAgyElement(xenon) should be false")
	}

	for _, s := range []string{"Neon", "Neon (High)", "Neon\n", "\r\nHelium", "\u00a0Carbon", "hydrogen-tiered", "hydrogen.tiered", "helium:latest", "Carbon", "Argon"} {
		if !HasAgyElementToken(s) {
			t.Errorf("HasAgyElementToken(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "gpt-5.4", "jargon-1", "hydrocarbon", "claude-opus-5-5"} {
		if HasAgyElementToken(s) {
			t.Errorf("HasAgyElementToken(%q) = true, want false", s)
		}
	}

	parseCases := []struct {
		id         string
		wantKey    string
		wantVer    string
		wantTiered bool
		wantOK     bool
	}{
		{"gemini-helium", "helium", "", false, true},
		{"gemini-helium-tiered", "helium", "", true, true},
		{"Gemini-4-Helium", "helium", "4", false, true},
		{"gemini-4-helium-tiered", "helium", "4", true, true},
		{"gemini-4.5-hydrogen-tiered", "hydrogen", "4.5", true, true},
		{"gemini-4-neon", "neon", "4", false, true},
		{"gemini-3.8-flash", "", "", false, false},
		{"gemini-4-pro", "", "", false, false},
		{"gemini-pro-orchestrator-neon", "", "", false, false},
		{"gemini-", "", "", false, false},
		{"gemini--tiered", "", "", false, false},
		{"gemini--helium", "", "", false, false},
		{"gemini-.4-helium", "", "", false, false},
		{"gemini-4.-helium", "", "", false, false},
		{"gemini-4..1-helium", "", "", false, false},
		{"gemini-helium-tiered-tiered", "", "", false, false},
		{"gemini-4-helium-tiered-tiered", "", "", false, false},
		{"gemini-tiered", "", "", false, false},
	}
	for _, tc := range parseCases {
		el, ver, tiered, ok := ParseGeminiElement(tc.id)
		if ok != tc.wantOK || ver != tc.wantVer || tiered != tc.wantTiered || el.Key != tc.wantKey {
			t.Errorf("ParseGeminiElement(%q) = (%q, %q, %v, %v), want (%q, %q, %v, %v)", tc.id, el.Key, ver, tiered, ok, tc.wantKey, tc.wantVer, tc.wantTiered, tc.wantOK)
		}
	}
}

func TestOrchestratorPresetHelpers(t *testing.T) {
	if got := OrchestratorPresetLabel("Orchestrator (Neon)", "gemini-pro-orchestrator-neon"); got != "Neon" {
		t.Errorf("OrchestratorPresetLabel = %q, want Neon", got)
	}
	if got := OrchestratorPresetLabel("orchestrator (Helium)", "gemini-pro-orchestrator"); got != "Helium" {
		t.Errorf("OrchestratorPresetLabel case-insensitive = %q, want Helium", got)
	}
	if got := OrchestratorPresetLabel("Custom", "gemini-pro-orchestrator-x"); got != "Custom" {
		t.Errorf("OrchestratorPresetLabel fallback = %q, want Custom", got)
	}
	if got := OrchestratorPresetLabel("Orchestrator (Neon) (High)", "gemini-pro-orchestrator-neon"); got != "Orchestrator (Neon) (High)" {
		t.Errorf("OrchestratorPresetLabel unbalanced parens = %q", got)
	}

	elCases := []struct {
		id, display string
		wantKey     string
		wantOK      bool
	}{
		{"gemini-pro-orchestrator", "", "carbon", true},
		{"gemini-pro-orchestrator-neon", "", "neon", true},
		{"gemini-pro-orchestrator-helium", "", "helium", true},
		{"gemini-pro-orchestrator", "Orchestrator (Hydrogen)", "hydrogen", true},
		{"gemini-pro-orchestrator", "Orchestrator (Xenon)", "", false},
		{"orchestrator-argon", "", "argon", true},
		{"Orchestrator (Carbon)", "", "carbon", true},
		{"gemini-pro-orchestrator-xenon", "", "", false},
	}
	for _, tc := range elCases {
		got, ok := OrchestratorPresetElement(tc.id, tc.display)
		if ok != tc.wantOK || got.Key != tc.wantKey {
			t.Errorf("OrchestratorPresetElement(%q, %q) = (%q, %v), want (%q, %v)", tc.id, tc.display, got.Key, ok, tc.wantKey, tc.wantOK)
		}
	}

	normCases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"Orchestrator (Carbon)", "gemini-pro-orchestrator", true},
		{"orchestrator (neon)", "gemini-pro-orchestrator-neon", true},
		{"Orchestrator (Argon)", "gemini-pro-orchestrator-argon", true},
		{"Orchestrator (Helium)", "gemini-pro-orchestrator-helium", true},
		{"orchestrator-carbon", "gemini-pro-orchestrator", true},
		{"orchestrator-neon", "gemini-pro-orchestrator-neon", true},
		{"orchestrator-helium", "gemini-pro-orchestrator-helium", true},
		{"gemini-pro-orchestrator-carbon", "gemini-pro-orchestrator", true},
		{"Orchestrator (Xenon)", "", false},
		{"gemini-4-neon", "", false},
	}
	for _, tc := range normCases {
		got, ok := NormalizeOrchestratorModel(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeOrchestratorModel(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

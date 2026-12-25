package sessionproto

import (
	"encoding/json"
	"testing"
)

func TestCoreSettingsThinkingTranslateReadyAndJSON(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		cs   CoreSettings
		want bool
	}{
		{
			name: "default disabled",
			cs:   DefaultCoreSettings(""),
			want: false,
		},
		{
			name: "enabled without url or model",
			cs:   CoreSettings{ThinkingTranslateEnabled: true},
			want: false,
		},
		{
			name: "enabled without model",
			cs:   CoreSettings{ThinkingTranslateEnabled: true, ThinkingTranslateBaseURL: "https://api.example.com/v1"},
			want: false,
		},
		{
			name: "enabled with whitespace url",
			cs:   CoreSettings{ThinkingTranslateEnabled: true, ThinkingTranslateBaseURL: "   ", ThinkingTranslateModel: "gpt-4o-mini"},
			want: false,
		},
		{
			name: "enabled with url and model without key (local ollama)",
			cs: CoreSettings{
				ThinkingTranslateEnabled: true,
				ThinkingTranslateBaseURL: "http://127.0.0.1:11434/v1",
				ThinkingTranslateModel:   "qwen2.5:7b",
				ThinkingTranslateHasKey:  false,
			},
			want: true,
		},
		{
			name: "disabled even with url, model, and key",
			cs: CoreSettings{
				ThinkingTranslateEnabled: false,
				ThinkingTranslateBaseURL: "https://api.example.com/v1",
				ThinkingTranslateModel:   "gpt-4o-mini",
				ThinkingTranslateHasKey:  true,
				ThinkingTranslateKeyRev:  2,
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cs.ThinkingTranslateReady(); got != tc.want {
				t.Fatalf("ThinkingTranslateReady() = %v, want %v", got, tc.want)
			}
		})
	}

	// 验证可比较值语义与精确 JSON 字段名。
	orig := CoreSettings{
		DefaultHarness:           HarnessAgy,
		AutoTitle:                true,
		IdleMinutes:              DefaultIdleMinutes,
		ThinkingTranslateEnabled: true,
		ThinkingTranslateBaseURL: "https://api.example.com/v1",
		ThinkingTranslateModel:   "gpt-4o-mini",
		ThinkingTranslateHasKey:  true,
		ThinkingTranslateKeyRev:  3,
	}
	same := orig
	if orig != same {
		t.Fatal("identical CoreSettings should compare equal")
	}
	diffRev := orig
	diffRev.ThinkingTranslateKeyRev++
	if orig == diffRev {
		t.Fatal("CoreSettings with different ThinkingTranslateKeyRev should not compare equal")
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"thinking_translate_enabled",
		"thinking_translate_base_url",
		"thinking_translate_model",
		"thinking_translate_has_key",
		"thinking_translate_key_rev",
	} {
		if _, ok := m[key]; !ok {
			t.Errorf("CoreSettings JSON missing expected key %q: %s", key, raw)
		}
	}

	// 验证 ParseCoreSettings 完整还原新字段。
	pushBytes, err := json.Marshal(CoreSettingsPush{Type: "system.settings", Settings: orig})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseCoreSettings(pushBytes)
	if err != nil {
		t.Fatal(err)
	}
	if parsed != orig {
		t.Fatalf("ParseCoreSettings round-trip mismatch:\ngot:  %#v\nwant: %#v", parsed, orig)
	}

	// 验证 CoreSettingsPatch JSON 解码（含只写 thinking_translate_api_key 三态）。
	var patch CoreSettingsPatch
	if err := json.Unmarshal([]byte(`{"thinking_translate_enabled":true,"thinking_translate_base_url":"https://api.example.com/v1","thinking_translate_model":"gpt-4o-mini","thinking_translate_api_key":""}`), &patch); err != nil {
		t.Fatal(err)
	}
	if patch.ThinkingTranslateEnabled == nil || !*patch.ThinkingTranslateEnabled {
		t.Fatalf("unexpected ThinkingTranslateEnabled: %v", patch.ThinkingTranslateEnabled)
	}
	if patch.ThinkingTranslateBaseURL == nil || *patch.ThinkingTranslateBaseURL != "https://api.example.com/v1" {
		t.Fatalf("unexpected ThinkingTranslateBaseURL: %v", patch.ThinkingTranslateBaseURL)
	}
	if patch.ThinkingTranslateModel == nil || *patch.ThinkingTranslateModel != "gpt-4o-mini" {
		t.Fatalf("unexpected ThinkingTranslateModel: %v", patch.ThinkingTranslateModel)
	}
	if patch.ThinkingTranslateAPIKey == nil || *patch.ThinkingTranslateAPIKey != "" {
		t.Fatalf("unexpected ThinkingTranslateAPIKey: %v", patch.ThinkingTranslateAPIKey)
	}
}

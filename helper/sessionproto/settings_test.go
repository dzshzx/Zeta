package sessionproto

import (
	"encoding/json"
	"testing"
	"time"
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

	// 验证 Equal/Clone 语义与精确 JSON 字段名。
	orig := CoreSettings{
		DefaultHarness:                   HarnessAgy,
		AutoTitle:                        true,
		IdleMinutes:                      DefaultIdleMinutes,
		ThinkingTranslateEnabled:         true,
		ThinkingTranslateBaseURL:         "https://api.example.com/v1",
		ThinkingTranslateModel:           "gpt-4o-mini",
		ThinkingTranslateReasoningEffort: "none",
		ThinkingTranslateHasKey:          true,
		ThinkingTranslateKeyRev:          3,
	}
	same := orig.Clone()
	if !orig.Equal(same) {
		t.Fatal("identical CoreSettings should compare equal")
	}
	diffEffort := orig.Clone()
	diffEffort.ThinkingTranslateReasoningEffort = "low"
	if orig.Equal(diffEffort) {
		t.Fatal("CoreSettings with different ThinkingTranslateReasoningEffort should not compare equal")
	}
	diffRev := orig.Clone()
	diffRev.ThinkingTranslateKeyRev++
	if orig.Equal(diffRev) {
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
		"thinking_translate_reasoning_effort",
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
	if !parsed.Equal(orig) {
		t.Fatalf("ParseCoreSettings round-trip mismatch:\ngot:  %#v\nwant: %#v", parsed, orig)
	}

	// 验证 CoreSettingsPatch JSON 解码（含只写 thinking_translate_api_key 三态与思考强度）。
	var patch CoreSettingsPatch
	if err := json.Unmarshal([]byte(`{"thinking_translate_enabled":true,"thinking_translate_base_url":"https://api.example.com/v1","thinking_translate_model":"gpt-4o-mini","thinking_translate_reasoning_effort":"none","thinking_translate_api_key":""}`), &patch); err != nil {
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
	if patch.ThinkingTranslateReasoningEffort == nil || *patch.ThinkingTranslateReasoningEffort != "none" {
		t.Fatalf("unexpected ThinkingTranslateReasoningEffort: %v", patch.ThinkingTranslateReasoningEffort)
	}
	if patch.ThinkingTranslateAPIKey == nil || *patch.ThinkingTranslateAPIKey != "" {
		t.Fatalf("unexpected ThinkingTranslateAPIKey: %v", patch.ThinkingTranslateAPIKey)
	}
	for _, effort := range []string{"", "none", "low", "medium", "high", "xhigh"} {
		if !ValidOpenAIReasoningEffort(effort) {
			t.Errorf("ValidOpenAIReasoningEffort(%q) = false, want true", effort)
		}
	}
	if ValidOpenAIReasoningEffort("max") {
		t.Error("ValidOpenAIReasoningEffort(\"max\") = true, want false")
	}
	if ThinkingTranslateTimeout != 45*time.Second {
		t.Fatalf("ThinkingTranslateTimeout = %v, want 45s", ThinkingTranslateTimeout)
	}
}

func TestCoreSettingsFastGUIContract(t *testing.T) {
	t.Parallel()

	// 1. 校验辅助函数
	for _, id := range []string{"a", "0", "fg-1a2b3c", "ep_01-prod", "a" + string(make([]byte, 0))} {
		if !ValidFastGUIEndpointID(id) {
			t.Errorf("ValidFastGUIEndpointID(%q) = false, want true", id)
		}
	}
	maxID := "a" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcde" // 64 bytes
	if len(maxID) != 64 || !ValidFastGUIEndpointID(maxID) {
		t.Fatalf("64-char endpoint id should be valid")
	}
	for _, badID := range []string{"", "-abc", "_abc", "Upper", "a/b", "a..b", "a b", maxID + "x"} {
		if ValidFastGUIEndpointID(badID) {
			t.Errorf("ValidFastGUIEndpointID(%q) = true, want false", badID)
		}
	}

	for _, effort := range []string{"", "none", "low", "medium", "high", "xhigh"} {
		if !ValidFastGUIReasoningEffort(effort) {
			t.Errorf("ValidFastGUIReasoningEffort(%q) = false, want true", effort)
		}
	}
	for _, badEffort := range []string{"max", "MAX", "Low", "minimal", "ultra"} {
		if ValidFastGUIReasoningEffort(badEffort) {
			t.Errorf("ValidFastGUIReasoningEffort(%q) = true, want false", badEffort)
		}
	}

	for _, turns := range []int{0, 1, 45, 200} {
		if !ValidFastGUIMaxTurns(turns) {
			t.Errorf("ValidFastGUIMaxTurns(%d) = false, want true", turns)
		}
	}
	for _, badTurns := range []int{-1, -100, 201, 1000} {
		if ValidFastGUIMaxTurns(badTurns) {
			t.Errorf("ValidFastGUIMaxTurns(%d) = true, want false", badTurns)
		}
	}

	if !ValidFastGUIEndpointName("阿里云 Token Plan") || ValidFastGUIEndpointName("") || ValidFastGUIEndpointName("   ") ||
		ValidFastGUIEndpointName("line1\nline2") || ValidFastGUIEndpointName(string(make([]rune, 81))) {
		t.Fatal("ValidFastGUIEndpointName failed basic boundary checks")
	}

	// 2. Equal / Clone / nil vs empty slice 等价
	ep1 := FastGUIEndpoint{
		ID:              "ep-primary",
		Name:            "Primary",
		BaseURL:         "https://primary.example.com/v1",
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "low",
		HasKey:          true,
		KeyRev:          2,
	}
	ep2 := FastGUIEndpoint{
		ID:      "ep-backup",
		Name:    "Backup",
		BaseURL: "http://127.0.0.1:11434/v1",
		Model:   "vision-local",
	}

	nilCS := DefaultCoreSettings(HarnessAgy)
	emptyCS := nilCS
	emptyCS.FastGUIEndpoints = []FastGUIEndpoint{}
	if !nilCS.Equal(emptyCS) || !emptyCS.Equal(nilCS) {
		t.Fatal("nil and empty FastGUIEndpoints must compare Equal")
	}

	cs := CoreSettings{
		DefaultHarness:   HarnessAgy,
		AutoTitle:        true,
		NextSuggestion:   true,
		IdleMinutes:      DefaultIdleMinutes,
		FastGUIEnabled:   true,
		FastGUIActiveID:  "ep-primary",
		FastGUIEndpoints: []FastGUIEndpoint{ep1, ep2},
		FastGUIMaxTurns:  60,
	}
	cloned := cs.Clone()
	if !cs.Equal(cloned) {
		t.Fatal("Clone should Equal original")
	}
	cloned.FastGUIEndpoints[0].Name = "Mutated"
	if cs.FastGUIEndpoints[0].Name != "Primary" {
		t.Fatal("mutating cloned FastGUIEndpoints leaked back to original")
	}
	if cs.Equal(cloned) {
		t.Fatal("Equal should detect endpoint field change")
	}

	swapped := cs.Clone()
	swapped.FastGUIEndpoints[0], swapped.FastGUIEndpoints[1] = swapped.FastGUIEndpoints[1], swapped.FastGUIEndpoints[0]
	if cs.Equal(swapped) {
		t.Fatal("Equal should detect endpoint order change")
	}

	// 3. ActiveFastGUIEndpoint / FastGUIReady / FastGUIStandbyCount / EffectiveFastGUIMaxTurns
	active, ok := cs.ActiveFastGUIEndpoint()
	if !ok || active != ep1 {
		t.Fatalf("ActiveFastGUIEndpoint = (%+v, %v), want (%+v, true)", active, ok, ep1)
	}
	if !cs.FastGUIReady() {
		t.Fatal("expected FastGUIReady() == true")
	}
	if got := cs.FastGUIStandbyCount(); got != 1 {
		t.Fatalf("FastGUIStandbyCount() = %d, want 1", got)
	}
	if got := cs.EffectiveFastGUIMaxTurns(); got != 60 {
		t.Fatalf("EffectiveFastGUIMaxTurns() = %d, want 60", got)
	}

	disabled := cs.Clone()
	disabled.FastGUIEnabled = false
	if disabled.FastGUIReady() {
		t.Fatal("disabled FastGUI must not be ready")
	}

	noActive := cs.Clone()
	noActive.FastGUIActiveID = ""
	noActive.FastGUIMaxTurns = 0
	if _, ok := noActive.ActiveFastGUIEndpoint(); ok || noActive.FastGUIReady() {
		t.Fatal("empty FastGUIActiveID must not be active or ready")
	}
	if got := noActive.FastGUIStandbyCount(); got != 2 {
		t.Fatalf("FastGUIStandbyCount() with empty active = %d, want 2", got)
	}
	if got := noActive.EffectiveFastGUIMaxTurns(); got != DefaultFastGUIMaxTurns {
		t.Fatalf("EffectiveFastGUIMaxTurns(0) = %d, want %d", got, DefaultFastGUIMaxTurns)
	}

	// 4. JSON 键名精确核对与 ParseCoreSettings 往返
	raw, err := json.Marshal(cs)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"fastgui_enabled", "fastgui_active_id", "fastgui_endpoints", "fastgui_max_turns"} {
		if _, exists := m[key]; !exists {
			t.Errorf("CoreSettings JSON missing key %q: %s", key, raw)
		}
	}
	eps, ok := m["fastgui_endpoints"].([]any)
	if !ok || len(eps) != 2 {
		t.Fatalf("unexpected fastgui_endpoints in JSON: %s", raw)
	}
	firstEp := eps[0].(map[string]any)
	for _, key := range []string{"id", "name", "base_url", "model", "reasoning_effort", "has_key", "key_rev"} {
		if _, exists := firstEp[key]; !exists {
			t.Errorf("FastGUIEndpoint JSON missing key %q: %v", key, firstEp)
		}
	}

	pushBytes, err := json.Marshal(CoreSettingsPush{Type: "system.settings", Settings: cs})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseCoreSettings(pushBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.Equal(cs) {
		t.Fatalf("ParseCoreSettings round-trip mismatch:\ngot:  %#v\nwant: %#v", parsed, cs)
	}

	// 5. CoreSettingsPatch 新增 FastGUI 字段 JSON 解码
	var patch CoreSettingsPatch
	if err := json.Unmarshal([]byte(`{"fastgui_enabled":true,"fastgui_active_id":"ep-primary","fastgui_max_turns":80}`), &patch); err != nil {
		t.Fatal(err)
	}
	if patch.FastGUIEnabled == nil || !*patch.FastGUIEnabled {
		t.Fatalf("unexpected FastGUIEnabled: %v", patch.FastGUIEnabled)
	}
	if patch.FastGUIActiveID == nil || *patch.FastGUIActiveID != "ep-primary" {
		t.Fatalf("unexpected FastGUIActiveID: %v", patch.FastGUIActiveID)
	}
	if patch.FastGUIMaxTurns == nil || *patch.FastGUIMaxTurns != 80 {
		t.Fatalf("unexpected FastGUIMaxTurns: %v", patch.FastGUIMaxTurns)
	}
}

func TestFastGUIAllowFailoverAndFailoverEndpoints(t *testing.T) {
	t.Parallel()

	epActive := FastGUIEndpoint{ID: "ep-a", Name: "A", BaseURL: "https://a.example.com/v1", Model: "m1", AllowFailover: true}
	epBackup1 := FastGUIEndpoint{ID: "ep-b1", Name: "B1", BaseURL: "https://b1.example.com/v1", Model: "m2", AllowFailover: true}
	epNoOptIn := FastGUIEndpoint{ID: "ep-no", Name: "No", BaseURL: "https://no.example.com/v1", Model: "m3", AllowFailover: false}
	epMissingURL := FastGUIEndpoint{ID: "ep-nourl", Name: "NoURL", BaseURL: "  ", Model: "m4", AllowFailover: true}
	epMissingModel := FastGUIEndpoint{ID: "ep-nomodel", Name: "NoModel", BaseURL: "https://m.example.com/v1", Model: "", AllowFailover: true}
	epBackup2 := FastGUIEndpoint{ID: "ep-b2", Name: "B2", BaseURL: "https://b2.example.com/v1", Model: "m5", AllowFailover: true}

	cs := CoreSettings{
		DefaultHarness:   HarnessAgy,
		FastGUIEnabled:   true,
		FastGUIActiveID:  "ep-a",
		FastGUIEndpoints: []FastGUIEndpoint{epActive, epBackup1, epNoOptIn, epMissingURL, epMissingModel, epBackup2},
	}

	// Equal 必须比较 AllowFailover 字段
	changed := cs.Clone()
	changed.FastGUIEndpoints[2].AllowFailover = true
	if cs.Equal(changed) {
		t.Fatal("Equal should detect AllowFailover change")
	}

	// FastGUIFailoverEndpoints 按用户顺序返回除主用外、AllowFailover==true 且 BaseURL/Model 均非空的端点
	got := cs.FastGUIFailoverEndpoints()
	if len(got) != 2 || got[0].ID != "ep-b1" || got[1].ID != "ep-b2" {
		t.Fatalf("FastGUIFailoverEndpoints() = %+v, want [ep-b1 ep-b2]", got)
	}

	// JSON omitempty：默认 false 不序列化 allow_failover，true 时序列化
	rawFalse, err := json.Marshal(epNoOptIn)
	if err != nil {
		t.Fatal(err)
	}
	if string(rawFalse) != `{"id":"ep-no","name":"No","base_url":"https://no.example.com/v1","model":"m3"}` {
		t.Fatalf("false AllowFailover should be omitted: %s", rawFalse)
	}
	rawTrue, err := json.Marshal(epBackup1)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(rawTrue, &m); err != nil {
		t.Fatal(err)
	}
	if m["allow_failover"] != true {
		t.Fatalf("expected allow_failover=true in JSON: %s", rawTrue)
	}
}

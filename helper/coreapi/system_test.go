package coreapi

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestSystemMethods(t *testing.T) {
	busy := 37
	agy := sessionproto.HarnessAgy
	idle := 30
	autoTitle := false
	nextSuggestion := false
	cwd := "/workspace/app"
	ttEnabled := true
	ttBaseURL := "https://api.example.com/v1"
	ttModel := "gpt-4o-mini"
	ttKey := "sk-draft"
	ttEmptyKey := ""
	runCases(t, []apiCase{
		{"CPU", func(cl *Client) (any, error) { return cl.CPU(ctx) },
			"system.cpu", `{}`, `{"percent":37,"cores":8}`, CPU{Percent: &busy, Cores: 8}},
		{"CPU unknown", func(cl *Client) (any, error) { return cl.CPU(ctx) },
			"system.cpu", `{}`, `{"percent":null,"cores":4}`, CPU{Cores: 4}},
		{"Settings", func(cl *Client) (any, error) { return cl.Settings(ctx) },
			"system.settings", `{}`, `{"default_harness":"agy","auto_title":true,"next_suggestion":true,"idle_minutes":10,"thinking_translate_enabled":true,"thinking_translate_base_url":"https://api.example.com/v1","thinking_translate_model":"gpt-4o-mini","thinking_translate_has_key":true,"thinking_translate_key_rev":3}`,
			sessionproto.CoreSettings{
				DefaultHarness:           "agy",
				AutoTitle:                true,
				NextSuggestion:           true,
				IdleMinutes:              10,
				ThinkingTranslateEnabled: true,
				ThinkingTranslateBaseURL: "https://api.example.com/v1",
				ThinkingTranslateModel:   "gpt-4o-mini",
				ThinkingTranslateHasKey:  true,
				ThinkingTranslateKeyRev:  3,
			}},
		{"SetSettings", func(cl *Client) (any, error) {
			return cl.SetSettings(ctx, sessionproto.CoreSettingsPatch{
				DefaultHarness:           &agy,
				AutoTitle:                &autoTitle,
				NextSuggestion:           &nextSuggestion,
				DefaultCwd:               &cwd,
				IdleMinutes:              &idle,
				ThinkingTranslateEnabled: &ttEnabled,
				ThinkingTranslateBaseURL: &ttBaseURL,
				ThinkingTranslateModel:   &ttModel,
				ThinkingTranslateAPIKey:  &ttKey,
				IfUnset:                  true,
			})
		},
			"system.set_settings",
			`{"auto_title":false,"default_cwd":"/workspace/app","default_harness":"agy","idle_minutes":30,"if_unset":true,"next_suggestion":false,"thinking_translate_api_key":"sk-draft","thinking_translate_base_url":"https://api.example.com/v1","thinking_translate_enabled":true,"thinking_translate_model":"gpt-4o-mini"}`,
			`{"default_harness":"agy","default_harness_set":true,"auto_title":false,"auto_title_set":true,"next_suggestion":false,"next_suggestion_set":true,"default_cwd":"/workspace/app","idle_minutes":30,"idle_minutes_set":true,"thinking_translate_enabled":true,"thinking_translate_base_url":"https://api.example.com/v1","thinking_translate_model":"gpt-4o-mini","thinking_translate_has_key":true,"thinking_translate_key_rev":1}`,
			sessionproto.CoreSettings{
				DefaultHarness:           "agy",
				DefaultHarnessSet:        true,
				AutoTitle:                false,
				AutoTitleSet:             true,
				NextSuggestion:           false,
				NextSuggestionSet:        true,
				DefaultCwd:               "/workspace/app",
				IdleMinutes:              30,
				IdleMinutesSet:           true,
				ThinkingTranslateEnabled: true,
				ThinkingTranslateBaseURL: "https://api.example.com/v1",
				ThinkingTranslateModel:   "gpt-4o-mini",
				ThinkingTranslateHasKey:  true,
				ThinkingTranslateKeyRev:  1,
			}},
		{"SetSettings clear thinking key", func(cl *Client) (any, error) {
			return cl.SetSettings(ctx, sessionproto.CoreSettingsPatch{
				ThinkingTranslateAPIKey: &ttEmptyKey,
			})
		},
			"system.set_settings",
			`{"thinking_translate_api_key":""}`,
			`{"default_harness":"agy","auto_title":true,"idle_minutes":10,"thinking_translate_has_key":false,"thinking_translate_key_rev":2}`,
			sessionproto.CoreSettings{
				DefaultHarness:          "agy",
				AutoTitle:               true,
				IdleMinutes:             10,
				ThinkingTranslateHasKey: false,
				ThinkingTranslateKeyRev: 2,
			}},
		{"TranslateThinking auto", func(cl *Client) (any, error) {
			return cl.TranslateThinking(ctx, ThinkingTranslateRequest{Text: "Let us inspect the diff."})
		},
			"system.translate_thinking",
			`{"text":"Let us inspect the diff."}`,
			`{"status":"translated","translation":"让我们检查差异。"}`,
			ThinkingTranslateResult{Status: "translated", Translation: "让我们检查差异。"}},
		{"TranslateThinking manual with lang", func(cl *Client) (any, error) {
			return cl.TranslateThinking(ctx, ThinkingTranslateRequest{Text: "short", Lang: "zh-Hans", Manual: true})
		},
			"system.translate_thinking",
			`{"lang":"zh-Hans","manual":true,"text":"short"}`,
			`{"status":"error","reason":"upstream timeout"}`,
			ThinkingTranslateResult{Status: "error", Reason: "upstream timeout"}},
		{"TestThinkingTranslate stored", func(cl *Client) (any, error) {
			return cl.TestThinkingTranslate(ctx, ThinkingTranslateTestRequest{})
		},
			"system.test_thinking_translate",
			`{}`,
			`{"ok":true}`,
			ThinkingTranslateTestResult{OK: true}},
		{"TestThinkingTranslate draft empty key", func(cl *Client) (any, error) {
			return cl.TestThinkingTranslate(ctx, ThinkingTranslateTestRequest{
				BaseURL: &ttBaseURL,
				APIKey:  &ttEmptyKey,
				Model:   &ttModel,
			})
		},
			"system.test_thinking_translate",
			`{"api_key":"","base_url":"https://api.example.com/v1","model":"gpt-4o-mini"}`,
			`{"ok":false,"error":"HTTP 401"}`,
			ThinkingTranslateTestResult{OK: false, Error: "HTTP 401"}},
		{"WatchSettings", func(cl *Client) (any, error) { return nil, cl.WatchSettings(ctx, true) },
			"system.settings_watch", `{"watch":true}`, `{}`, nil},
		{"CLIVersion agy", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessAgy).CLIVersion(ctx) },
			"system.cli", `{"harness":"agy"}`, `{"version":"1.5.7"}`, "1.5.7"},
		{"CLIVersion missing", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessAgy).CLIVersion(ctx) },
			"system.cli", `{"harness":"agy"}`, `{"version":null}`, ""},
		{"CLIVersion codex", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessCodex).CLIVersion(ctx) },
			"system.cli", `{"harness":"codex"}`, `{"version":"0.174.0"}`, "0.174.0"},
		{"UpdateCLI agy", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessAgy).UpdateCLI(ctx) },
			"system.cli_update", `{"harness":"agy"}`, `{"ok":true,"before":"1.5.6","version":"1.5.7","output":"Updated"}`,
			CLIUpdate{OK: true, Before: "1.5.6", Version: "1.5.7", Output: "Updated"}},
		{"UpdateCLI codex", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessCodex).UpdateCLI(ctx) },
			"system.cli_update", `{"harness":"codex"}`, `{"ok":true,"before":"0.173.0","version":"0.174.0","output":"Updated"}`,
			CLIUpdate{OK: true, Before: "0.173.0", Version: "0.174.0", Output: "Updated"}},
		{"InstallCLI codex", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessCodex).InstallCLI(ctx) },
			"system.cli_install", `{"harness":"codex"}`, `{"ok":true,"before":null,"version":"0.174.0","output":"Installed"}`,
			CLIUpdate{OK: true, Version: "0.174.0", Output: "Installed"}},
		{"UpdateCLI not installed", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessAgy).UpdateCLI(ctx) },
			"system.cli_update", `{"harness":"agy"}`, `{"ok":false,"before":null,"version":null,"output":"agy: not found"}`,
			CLIUpdate{Output: "agy: not found"}},
	})
	if _, err := New(&fakeCaller{}).WithHarness("claude").CLIVersion(ctx); err == nil {
		t.Fatal("WithHarness(claude) 应 fail-closed 报错")
	}
	if _, err := New(&fakeCaller{}).WithHarness("").CLIVersion(ctx); err == nil {
		t.Fatal("WithHarness(\"\") 应 fail-closed 报错")
	}
}

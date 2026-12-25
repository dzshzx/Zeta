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
	runCases(t, []apiCase{
		{"CPU", func(cl *Client) (any, error) { return cl.CPU(ctx) },
			"system.cpu", `{}`, `{"percent":37,"cores":8}`, CPU{Percent: &busy, Cores: 8}},
		{"CPU unknown", func(cl *Client) (any, error) { return cl.CPU(ctx) },
			"system.cpu", `{}`, `{"percent":null,"cores":4}`, CPU{Cores: 4}},
		{"Settings", func(cl *Client) (any, error) { return cl.Settings(ctx) },
			"system.settings", `{}`, `{"default_harness":"agy","auto_title":true,"next_suggestion":true,"idle_minutes":10}`,
			sessionproto.CoreSettings{DefaultHarness: "agy", AutoTitle: true, NextSuggestion: true, IdleMinutes: 10}},
		{"SetSettings", func(cl *Client) (any, error) {
			return cl.SetSettings(ctx, sessionproto.CoreSettingsPatch{
				DefaultHarness: &agy,
				AutoTitle:      &autoTitle,
				NextSuggestion: &nextSuggestion,
				DefaultCwd:     &cwd,
				IdleMinutes:    &idle,
				IfUnset:        true,
			})
		},
			"system.set_settings",
			`{"auto_title":false,"default_cwd":"/workspace/app","default_harness":"agy","idle_minutes":30,"if_unset":true,"next_suggestion":false}`,
			`{"default_harness":"agy","default_harness_set":true,"auto_title":false,"auto_title_set":true,"next_suggestion":false,"next_suggestion_set":true,"default_cwd":"/workspace/app","idle_minutes":30,"idle_minutes_set":true}`,
			sessionproto.CoreSettings{
				DefaultHarness:    "agy",
				DefaultHarnessSet: true,
				AutoTitle:         false,
				AutoTitleSet:      true,
				NextSuggestion:    false,
				NextSuggestionSet: true,
				DefaultCwd:        "/workspace/app",
				IdleMinutes:       30,
				IdleMinutesSet:    true,
			}},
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

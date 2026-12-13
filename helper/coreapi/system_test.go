package coreapi

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestSystemMethods(t *testing.T) {
	busy := 37
	agy := sessionproto.HarnessAgy
	idle := 30
	pct := 70
	autoTitle := false
	cwd := "/workspace/app"
	runCases(t, []apiCase{
		{"CPU", func(cl *Client) (any, error) { return cl.CPU(ctx) },
			"system.cpu", `{}`, `{"percent":37,"cores":8}`, CPU{Percent: &busy, Cores: 8}},
		{"CPU unknown", func(cl *Client) (any, error) { return cl.CPU(ctx) },
			"system.cpu", `{}`, `{"percent":null,"cores":4}`, CPU{Cores: 4}},
		{"Settings", func(cl *Client) (any, error) { return cl.Settings(ctx) },
			"system.settings", `{}`, `{"default_harness":"claude","auto_title":true,"auto_compact_percent":0,"idle_minutes":10}`,
			sessionproto.CoreSettings{DefaultHarness: "claude", AutoTitle: true, IdleMinutes: 10}},
		{"SetSettings", func(cl *Client) (any, error) {
			return cl.SetSettings(ctx, sessionproto.CoreSettingsPatch{
				DefaultHarness:     &agy,
				AutoTitle:          &autoTitle,
				AutoCompactPercent: &pct,
				DefaultCwd:         &cwd,
				IdleMinutes:        &idle,
				IfUnset:            true,
			})
		},
			"system.set_settings",
			`{"auto_compact_percent":70,"auto_title":false,"default_cwd":"/workspace/app","default_harness":"agy","idle_minutes":30,"if_unset":true}`,
			`{"default_harness":"agy","default_harness_set":true,"auto_title":false,"auto_title_set":true,"auto_compact_percent":70,"auto_compact_percent_set":true,"default_cwd":"/workspace/app","idle_minutes":30,"idle_minutes_set":true}`,
			sessionproto.CoreSettings{
				DefaultHarness:        "agy",
				DefaultHarnessSet:     true,
				AutoTitle:             false,
				AutoTitleSet:          true,
				AutoCompactPercent:    70,
				AutoCompactPercentSet: true,
				DefaultCwd:            "/workspace/app",
				IdleMinutes:           30,
				IdleMinutesSet:        true,
			}},
		{"WatchSettings", func(cl *Client) (any, error) { return nil, cl.WatchSettings(ctx, true) },
			"system.settings_watch", `{"watch":true}`, `{}`, nil},
		{"CLIVersion", func(cl *Client) (any, error) { return cl.CLIVersion(ctx) },
			"system.cli", `{}`, `{"version":"2.1.330"}`, "2.1.330"},
		{"CLIVersion missing", func(cl *Client) (any, error) { return cl.CLIVersion(ctx) },
			"system.cli", `{}`, `{"version":null}`, ""},
		{"CLIVersion codex", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessCodex).CLIVersion(ctx) },
			"system.cli", `{"harness":"codex"}`, `{"version":"0.174.0"}`, "0.174.0"},
		{"UpdateCLI", func(cl *Client) (any, error) { return cl.UpdateCLI(ctx) },
			"system.cli_update", `{}`, `{"ok":true,"before":"2.1.329","version":"2.1.330","output":"Updated"}`,
			ClaudeUpdate{OK: true, Before: "2.1.329", Version: "2.1.330", Output: "Updated"}},
		{"UpdateCLI codex", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessCodex).UpdateCLI(ctx) },
			"system.cli_update", `{"harness":"codex"}`, `{"ok":true,"before":"0.173.0","version":"0.174.0","output":"Updated"}`,
			ClaudeUpdate{OK: true, Before: "0.173.0", Version: "0.174.0", Output: "Updated"}},
		{"InstallCLI codex", func(cl *Client) (any, error) { return cl.WithHarness(sessionproto.HarnessCodex).InstallCLI(ctx) },
			"system.cli_install", `{"harness":"codex"}`, `{"ok":true,"before":null,"version":"0.174.0","output":"Installed"}`,
			ClaudeUpdate{OK: true, Version: "0.174.0", Output: "Installed"}},
		{"UpdateCLI not installed", func(cl *Client) (any, error) { return cl.UpdateCLI(ctx) },
			"system.cli_update", `{}`, `{"ok":false,"before":null,"version":null,"output":"claude: not found"}`,
			ClaudeUpdate{Output: "claude: not found"}},
	})
}

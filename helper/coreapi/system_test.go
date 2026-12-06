package coreapi

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// system.* 的每个函数发对方法和参数，结果解得出来（null 的版本、负载是没有）。
func TestSystemMethods(t *testing.T) {
	busy := 37
	runCases(t, []apiCase{
		{"CPU", func(cl *Client) (any, error) { return cl.CPU(ctx) },
			"system.cpu", `{}`, `{"percent":37,"cores":8}`, CPU{Percent: &busy, Cores: 8}},
		{"CPU unknown", func(cl *Client) (any, error) { return cl.CPU(ctx) },
			"system.cpu", `{}`, `{"percent":null,"cores":4}`, CPU{Cores: 4}},
		{"IdleMinutes", func(cl *Client) (any, error) { return cl.IdleMinutes(ctx) },
			"system.idle", `{}`, `{"minutes":10}`, 10},
		{"SetIdleMinutes", func(cl *Client) (any, error) { return cl.SetIdleMinutes(ctx, 0) },
			"system.set_idle", `{"minutes":0}`, `{"minutes":0}`, 0},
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

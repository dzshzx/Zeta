package agybridge

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
)

func TestParseArgsAndBuildACPArgs(t *testing.T) {
	opts := bridgekit.ParseFlags([]string{
		"--cwd", "/work/app",
		"--resume", "src-sid",
		"--fork-session",
		"--agent", "reviewer",
		"--add-dir", "/extra/one",
		"--add-dir", "/extra/two with space",
		"--sandbox",
	})
	got := buildACPArgs(acpStartConfig{
		ExtraDirs:         opts.ExtraDirs,
		Agent:             opts.Agent,
		Sandbox:           opts.Sandbox,
		CloudCodeEndpoint: "http://127.0.0.1:43210",
	})
	want := []string{
		"acp", "--process-per-session", "--disable-telemetry",
		"--cloud_code_endpoint=http://127.0.0.1:43210",
		"--add-dir", "/extra/one",
		"--add-dir", "/extra/two with space",
		"--agent", "reviewer",
		"--sandbox",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("buildACPArgs(with endpoint) = %v, want %v", got, want)
	}

	gotNoEndpoint := buildACPArgs(acpStartConfig{})
	wantNoEndpoint := []string{"acp", "--process-per-session", "--disable-telemetry"}
	if !slices.Equal(gotNoEndpoint, wantNoEndpoint) {
		t.Fatalf("buildACPArgs(empty endpoint) = %v, want %v", gotNoEndpoint, wantNoEndpoint)
	}
}

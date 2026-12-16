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
	got := buildACPArgs(opts)
	want := []string{
		"acp", "--process-per-session", "--disable-telemetry",
		"--add-dir", "/extra/one",
		"--add-dir", "/extra/two with space",
		"--agent", "reviewer",
		"--sandbox",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("buildACPArgs = %v, want %v", got, want)
	}

	gotDefault := buildACPArgs(bridgekit.Options{})
	wantDefault := []string{"acp", "--process-per-session", "--disable-telemetry"}
	if !slices.Equal(gotDefault, wantDefault) {
		t.Fatalf("buildACPArgs(default) = %v, want %v", gotDefault, wantDefault)
	}
}

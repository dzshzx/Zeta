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
	got := buildACPArgs(opts.ExtraDirs, opts.Agent, opts.Sandbox)
	want := []string{
		"acp", "--process-per-session",
		"--add-dir", "/extra/one",
		"--add-dir", "/extra/two with space",
		"--agent", "reviewer",
		"--sandbox",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("buildACPArgs = %v, want %v", got, want)
	}
}

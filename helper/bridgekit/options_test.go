package bridgekit

import (
	"slices"
	"testing"
)

func TestParseFlagsAndDefaults(t *testing.T) {
	t.Setenv("ZETA_HELPER_BIN", "/opt/bin/zeta-helper")
	t.Setenv("HOME", "/tmp/test-home")

	opts := ParseFlags([]string{
		"--cwd", "/work/app",
		"--resume", "src-sid",
		"--fork-session",
		"--model", "m1",
		"--permission-mode", "plan",
		"--effort", "high",
		"--append-system-prompt", "extra",
		"--title", "my chat",
		"--agent", "reviewer",
		"--add-dir", "/extra/one",
		"--add-dir", "/extra/two with space",
		"--sandbox",
		"--allow-all",
		"--phone-mcp",
		"--mcp-config", "ignored.json",
		"--settings", "ignored-settings",
		"--name", "ignored-name",
	})

	if opts.Cwd != "/work/app" || opts.Resume != "src-sid" || !opts.ForkSession ||
		opts.Model != "m1" || opts.PermissionMode != "plan" || opts.Effort != "high" ||
		opts.SystemPrompt != "extra" || opts.Title != "my chat" || opts.Agent != "reviewer" ||
		!opts.Sandbox || !opts.AllowAll || !opts.PhoneMCP {
		t.Fatalf("unexpected opts: %+v", opts)
	}
	wantDirs := []string{"/extra/one", "/extra/two with space"}
	if !slices.Equal(opts.ExtraDirs, wantDirs) {
		t.Fatalf("ExtraDirs = %v, want %v", opts.ExtraDirs, wantDirs)
	}
	if opts.HelperBin != "/opt/bin/zeta-helper" || opts.Home != "/tmp/test-home" || opts.ClientVersion != "dev" {
		t.Fatalf("unexpected defaults: helper=%q home=%q ver=%q", opts.HelperBin, opts.Home, opts.ClientVersion)
	}
}

func TestReplaceEnvHome(t *testing.T) {
	got := ReplaceEnvHome([]string{"PATH=/usr/bin", "HOME=/old", "LANG=C"}, "/new")
	want := []string{"PATH=/usr/bin", "LANG=C", "HOME=/new"}
	if !slices.Equal(got, want) {
		t.Fatalf("ReplaceEnvHome = %v, want %v", got, want)
	}
}

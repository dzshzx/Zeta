package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
)

func TestThinShellVersionAndStatusJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("ANTHROPIC_BASE_URL", "")
	t.Setenv("AGENT_USAGE_DATA_DIR", filepath.Join(home, "usage-data"))

	old := version
	t.Cleanup(func() { version = old })
	version = "v0.9.1"

	var stdout, stderr bytes.Buffer
	if code := run([]string{"version"}, &stdout, &stderr); code != 0 || stdout.String() != "claude-switch v0.9.1\n" {
		t.Fatalf("version: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--json: code=%d stderr=%q", code, stderr.String())
	}
	var st struct {
		Current string `json:"current"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &st); err != nil {
		t.Fatalf("输出不是 JSON: %v\n%s", err, stdout.String())
	}
	if st.Current != account.Default {
		t.Errorf("current = %q, want %q", st.Current, account.Default)
	}
}

func TestThinShellSwitchTargetAndSettings(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "usage-data")
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("ANTHROPIC_BASE_URL", "")
	t.Setenv("AGENT_USAGE_DATA_DIR", dataDir)

	targetFile := filepath.Join(home, account.TargetsDir, "gw.json")
	if err := os.MkdirAll(filepath.Dir(targetFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(targetFile, []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://gw.example"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"gw"}, &stdout, &stderr); code != 0 {
		t.Fatalf("switch gw: code=%d stderr=%q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"settings"}, &stdout, &stderr); code != 0 || strings.TrimSpace(stdout.String()) != targetFile {
		t.Fatalf("settings: code=%d stdout=%q want=%q", code, stdout.String(), targetFile)
	}

	switches, bad, err := acctlog.ReadSwitches(dataDir, acctlog.ToolClaude)
	if err != nil || bad != 0 || len(switches) != 1 || switches[0].Account != "gw" || !switches[0].Target {
		t.Fatalf("ReadSwitches = %+v (bad=%d, err=%v)", switches, bad, err)
	}
}

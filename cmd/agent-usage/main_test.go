package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

func TestThinShellVersionAndHookSessionStart(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "data")
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("AGENT_USAGE_DATA_DIR", dataDir)

	old := version
	t.Cleanup(func() { version = old })
	version = "v0.9.1"

	var stdout, stderr bytes.Buffer
	if code := run([]string{"version"}, nil, &stdout, &stderr); code != 0 || stdout.String() != "agent-usage v0.9.1\n" {
		t.Fatalf("version: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	in := strings.NewReader(`{"session_id":"sess-thin","source":"startup"}`)
	if code := run([]string{"hook", "session-start"}, in, &stdout, &stderr); code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("hook session-start: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	entries, bad, err := acctlog.ReadSessions(dataDir, acctlog.ToolClaude)
	if err != nil || bad != 0 || len(entries) != 1 || entries[0].SessionID != "sess-thin" || entries[0].Account != "claude" {
		t.Fatalf("ReadSessions = %+v (bad=%d, err=%v)", entries, bad, err)
	}
}

func TestThinShellRemoteCommandAndOfflinePrices(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "data")
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", dataDir)
	t.Setenv("AGENT_USAGE_REMOTE_COMMAND", "/custom/remote/agent-usage")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"prices", "--offline", "--no-sync"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("prices: code=%d stderr=%q", code, stderr.String())
	}
	var out struct {
		Sources map[string]any `json:"sources"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("输出不是 JSON: %v\n%s", err, stdout.String())
	}
	if _, ok := out.Sources["claude"]; !ok {
		t.Fatalf("sources 缺少 claude: %v", out.Sources)
	}

	// 验证 AGENT_USAGE_REMOTE_COMMAND 在过渡薄壳下仍有效（sync 调用 ssh 失败但可确认未因参数报错）
	bin := t.TempDir()
	sshPath := filepath.Join(bin, "ssh")
	logPath := filepath.Join(home, "ssh-args.txt")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > " + logPath + "\nexit 1\n"
	if err := os.WriteFile(sshPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	stdout.Reset()
	stderr.Reset()
	_ = run([]string{"sync", "peer-host"}, nil, &stdout, &stderr)
	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("未调用 ssh: %v", err)
	}
	if !strings.Contains(string(logged), "/custom/remote/agent-usage") {
		t.Errorf("ssh 参数未透传 AGENT_USAGE_REMOTE_COMMAND: %q", string(logged))
	}
}

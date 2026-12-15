package sessions

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

func TestCmdSessionStartRegistersThreeToolsAndErrorsSilently(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "usage-data")
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", dataDir)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "")

	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".claude.json", `{"oauthAccount":{"accountUuid":"uuid-c1","emailAddress":"c1@example.com"}}`)
	write(".local/state/claude-switch/current", "work\n")
	write(".codex/auth.json", `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-codex-1","access_token":"tok-1"}}`)
	write(".gemini/antigravity-cli/antigravity-oauth-token", `{"id_token_email":"u@agy.example","access_token":"tok-2"}`)

	e := harness.NewEnvAt(home, "zeta-test")

	const (
		sClaude = "11111111-1111-4111-8111-111111111111"
		sCodex  = "22222222-2222-4222-8222-222222222222"
		sAgy    = "33333333-3333-4333-8333-333333333333"
	)

	inputs := []string{
		`{"session_id":"` + sClaude + `","source":"startup"}`,
		`{"session_id":"` + sClaude + `","source":"clear"}`,
		`{"session_id":"` + sClaude + `","source":"compact"}`,
		`{"session_id":"` + sClaude + `","source":"resume"}`,
		`{"thread_id":"` + sCodex + `","source":"startup"}`,
		`{"thread_id":"` + sCodex + `","source":"resume"}`,
		`{"conversationId":"` + sAgy + `","source":"startup"}`,
		`{"conversationId":"` + sAgy + `","source":"compact"}`,
	}
	for _, in := range inputs {
		var stdout, stderr bytes.Buffer
		o := fsutil.NewEmitter(&stdout)
		if err := CmdSessionStartWithStderr(e, o, strings.NewReader(in), &stderr); err != nil {
			t.Fatalf("CmdSessionStartWithStderr(%s) err=%v", in, err)
		}
		o.Flush()
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("CmdSessionStartWithStderr(%s) stdout=%q stderr=%q, want empty", in, stdout.String(), stderr.String())
		}
	}

	entries, bad, err := acctlog.ReadSessions(dataDir, "")
	if err != nil || bad != 0 || len(entries) != len(inputs) {
		t.Fatalf("ReadSessions = %d entries (bad=%d err=%v): %+v", len(entries), bad, err, entries)
	}
	if entries[0].EffectiveTool() != acctlog.ToolClaude || entries[0].Account != "work" || entries[0].AccountID != "uuid-c1" || entries[0].Source != "startup" {
		t.Fatalf("claude entry mismatch: %+v", entries[0])
	}
	if entries[4].Tool != acctlog.ToolCodex || entries[4].Account != "codex-a" || entries[4].AccountID == "" || entries[4].Source != "startup" {
		t.Fatalf("codex entry mismatch: %+v", entries[4])
	}
	if entries[6].Tool != acctlog.ToolAgy || entries[6].Account != "agy-a" || entries[6].AccountID == "" || entries[6].Source != "startup" {
		t.Fatalf("agy entry mismatch: %+v", entries[6])
	}

	blockerFile := filepath.Join(home, "not-a-dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENT_USAGE_DATA_DIR", blockerFile)
	var stdout, stderr bytes.Buffer
	o := fsutil.NewEmitter(&stdout)
	if err := CmdSessionStartWithStderr(e, o, strings.NewReader(`{"session_id":"`+sClaude+`","source":"startup"}`), &stderr); err != nil {
		t.Fatalf("登记失败不应返回非 nil 错误：%v", err)
	}
	o.Flush()
	if stdout.Len() != 0 {
		t.Fatalf("登记失败不得污染 stdout：%q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "zeta-helper session-start:") {
		t.Fatalf("登记失败应写 stderr：%q", stderr.String())
	}
}

func TestCmdSessionStartUsesConfigDirAccountID(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "usage-data")
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", dataDir)

	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount":{"accountUuid":"uuid-main"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	batchDir := filepath.Join(home, ".claude-batch")
	if err := os.MkdirAll(batchDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(batchDir, ".claude.json"), []byte(`{"oauthAccount":{"accountUuid":"uuid-batch"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyDir := filepath.Join(home, ".claude-empty")
	if err := os.MkdirAll(emptyDir, 0o700); err != nil {
		t.Fatal(err)
	}

	e := &harness.Env{Home: home, Name: "zeta-test"}
	s1 := "33333333-3333-3333-3333-333333333331"
	s2 := "33333333-3333-3333-3333-333333333332"

	t.Setenv("CLAUDE_CONFIG_DIR", batchDir)
	var out, errBuf bytes.Buffer
	o := fsutil.NewEmitter(&out)
	if err := CmdSessionStartWithStderr(e, o, strings.NewReader(`{"session_id":"`+s1+`","source":"startup"}`), &errBuf); err != nil {
		t.Fatalf("batch session-start err=%v", err)
	}

	t.Setenv("CLAUDE_CONFIG_DIR", emptyDir)
	if err := CmdSessionStartWithStderr(e, o, strings.NewReader(`{"session_id":"`+s2+`","source":"startup"}`), &errBuf); err != nil {
		t.Fatalf("empty session-start err=%v", err)
	}

	entries, bad, err := acctlog.ReadSessions(dataDir, acctlog.ToolClaude)
	if err != nil || bad != 0 || len(entries) != 2 {
		t.Fatalf("ReadSessions = %d (bad=%d err=%v): %+v", len(entries), bad, err, entries)
	}
	if entries[0].Account != "claude-batch" || entries[0].AccountID != "uuid-batch" {
		t.Fatalf("独立目录应读自身 accountUuid：%+v", entries[0])
	}
	if entries[1].Account != "claude-empty" || entries[1].AccountID != "" {
		t.Fatalf("未登录独立目录不得串用主号 accountUuid：%+v", entries[1])
	}
}

func TestCmdSessionStartCodexHonorsRelayEnvAndAPIKey(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "usage-data")
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", dataDir)
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-sub","access_token":"tok"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e := harness.NewEnvAt(home, "zeta-test")

	const (
		sEnvRelay = "44444444-4444-4444-8444-444444444441"
		sEnvAPI   = "44444444-4444-4444-8444-444444444442"
	)

	// 即使磁盘上仍有 ChatGPT auth.json，进程带第三方 OPENAI_BASE_URL 时也应登记为非订阅中转目标
	t.Setenv("OPENAI_BASE_URL", "https://cpa.example.com/v1")
	t.Setenv("OPENAI_API_KEY", "sk-cpa")
	var out, errBuf bytes.Buffer
	o := fsutil.NewEmitter(&out)
	if err := CmdSessionStartWithStderr(e, o, strings.NewReader(`{"thread_id":"`+sEnvRelay+`","source":"startup"}`), &errBuf); err != nil {
		t.Fatal(err)
	}

	// 无 auth.json 且仅通过环境变量设置官方 OPENAI_API_KEY 时登记为 apikey:* 目标
	if err := os.Remove(filepath.Join(home, ".codex", "auth.json")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "sk-official-env")
	if err := CmdSessionStartWithStderr(e, o, strings.NewReader(`{"thread_id":"`+sEnvAPI+`","source":"startup"}`), &errBuf); err != nil {
		t.Fatal(err)
	}

	entries, bad, err := acctlog.ReadSessions(dataDir, acctlog.ToolCodex)
	if err != nil || bad != 0 || len(entries) != 2 {
		t.Fatalf("ReadSessions = %d (bad=%d err=%v): %+v", len(entries), bad, err, entries)
	}
	if !entries[0].Target || entries[0].AccountID != "" {
		t.Fatalf("env relay session should be target with empty AccountID: %+v", entries[0])
	}
	if !entries[1].Target || !strings.HasPrefix(entries[1].AccountID, "apikey:") || strings.Contains(entries[1].AccountID, "sk-official-env") {
		t.Fatalf("env official API key session should be target with hashed apikey: ID: %+v", entries[1])
	}
}

package switchcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

const fakeProcEnv = "ZETA_SWITCHCLI_TEST_FAKE_PROC"

func TestMain(m *testing.M) {
	if os.Getenv(fakeProcEnv) == "1" {
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func writeFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
}

func writeClaudeLogin(t *testing.T, home, uuid, email, refresh string) {
	t.Helper()
	writeFile(t, filepath.Join(home, ".claude.json"),
		fmt.Sprintf(`{"oauthAccount":{"accountUuid":%q,"emailAddress":%q,"displayName":%q}}`, uuid, email, email), 0o600)
	writeFile(t, filepath.Join(home, ".claude", ".credentials.json"),
		fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"tok-%s","refreshToken":%q,"subscriptionType":"pro"}}`, uuid, refresh), 0o600)
}

func runCLI(t *testing.T, r *Runner, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := r.Run(context.Background(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func mustRunCLI(t *testing.T, r *Runner, args ...string) string {
	t.Helper()
	code, out, errOut := runCLI(t, r, args...)
	if code != 0 {
		t.Fatalf("%v failed (%d): stdout=%s stderr=%s", args, code, out, errOut)
	}
	return out
}

func TestSwitchCLIMultiToolLifecycleRelaysJSONAndLogs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", filepath.Join(home, "usage-data"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	fixedNow := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	r := New(home)
	r.Now = func() time.Time { return fixedNow }

	writeClaudeLogin(t, home, "uuid-claude-a", "a@claude.example", "ref-a")
	writeFile(t, filepath.Join(home, ".codex", "auth.json"),
		`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-codex-a","access_token":"tok-codex-a"}}`, 0o600)
	writeFile(t, filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token"),
		`{"id_token_email":"a@agy.example","access_token":"tok-agy-a"}`, 0o600)

	for _, tool := range Tools {
		out := mustRunCLI(t, r, tool, "save", "--json")
		var res ActionResult
		if err := json.Unmarshal([]byte(out), &res); err != nil || res.Action != "save" || res.Name != tool+"-a" {
			t.Fatalf("%s save json = %q (%v)", tool, out, err)
		}
	}

	var all AllStatus
	if err := json.Unmarshal([]byte(mustRunCLI(t, r, "--json")), &all); err != nil {
		t.Fatalf("AllStatus unmarshal: %v", err)
	}
	if all.Claude.Current == nil || all.Claude.Current.Name != "claude-a" ||
		all.Codex.Current == nil || all.Codex.Current.Name != "codex-a" ||
		all.Agy.Current == nil || all.Agy.Current.Name != "agy-a" {
		t.Fatalf("AllStatus mismatch: %+v", all)
	}

	const relaySecret = "sk-relay-secret-never-echo-999"
	verifyCodexSwitchFlow(t, r, home, relaySecret)
	verifyAgySwitchFlow(t, r, relaySecret)
	verifyClaudeSwitchFlow(t, r, relaySecret)
	verifySwitchLogCoversAllTools(t, home)
}

func verifyCodexSwitchFlow(t *testing.T, r *Runner, home, relaySecret string) {
	t.Helper()
	var addRes ActionResult
	if err := json.Unmarshal([]byte(mustRunCLI(t, r, "codex", "add", "--json")), &addRes); err != nil || addRes.Name != "codex-b" {
		t.Fatalf("codex add res = %+v (%v)", addRes, err)
	}
	writeFile(t, filepath.Join(home, ".codex", "auth.json"),
		`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-codex-b","access_token":"tok-codex-b"}}`, 0o600)
	if out := mustRunCLI(t, r, "codex", "save", "--json"); !strings.Contains(out, `"codex-b"`) {
		t.Fatalf("codex save b = %s", out)
	}

	var swRes ActionResult
	if err := json.Unmarshal([]byte(mustRunCLI(t, r, "codex", "codex-a", "--json")), &swRes); err != nil || swRes.Target != "codex-a" || swRes.Relay || swRes.AccountID == "" {
		t.Fatalf("codex switch res = %+v (%v)", swRes, err)
	}
	code, out, errOut := runCLI(t, r, "codex", "relay", "add", "gw", "--url", "https://relay.example.com", "--key", relaySecret, "--model", "gpt-5.4", "--json")
	if code != 0 || strings.Contains(out+errOut, relaySecret) {
		t.Fatalf("codex relay add failed (%d): out=%s err=%s", code, out, errOut)
	}
	if err := json.Unmarshal([]byte(mustRunCLI(t, r, "codex", "use", "gw", "--json")), &swRes); err != nil || swRes.Target != "gw" || !swRes.Relay {
		t.Fatalf("codex switch relay res = %+v (%v)", swRes, err)
	}
	mustRunCLI(t, r, "codex", "remove", "codex-b", "--json")
}

func verifyAgySwitchFlow(t *testing.T, r *Runner, relaySecret string) {
	t.Helper()
	mustRunCLI(t, r, "agy", "relay", "add", "gem-gw", "--url", "https://gemini.example.com", "--key", relaySecret)
	mustRunCLI(t, r, "agy", "relay", "set", "gem-gw", "--model", "gemini-2.5-pro", "--json")
	if out := mustRunCLI(t, r, "agy", "gem-gw"); !strings.Contains(out, "中转 gem-gw") {
		t.Fatalf("agy switch relay out=%s", out)
	}
	mustRunCLI(t, r, "agy", "agy-a")
	mustRunCLI(t, r, "agy", "relay", "remove", "gem-gw", "--json")
	if out := mustRunCLI(t, r, "agy", "logout", "--json"); !strings.Contains(out, `"logout"`) {
		t.Fatalf("agy logout out=%s", out)
	}
}

func verifyClaudeSwitchFlow(t *testing.T, r *Runner, relaySecret string) {
	t.Helper()
	mustRunCLI(t, r, "claude", "relay", "add", "cpa", "--url", "https://cpa.example.com", "--key", relaySecret)
	mustRunCLI(t, r, "claude", "cpa")
	if out := mustRunCLI(t, r, "claude", "settings"); !strings.Contains(out, "cpa.json") {
		t.Fatalf("claude settings out=%q", out)
	}
	mustRunCLI(t, r, "claude", "claude-a")
}

func verifySwitchLogCoversAllTools(t *testing.T, home string) {
	t.Helper()
	switches, bad, err := acctlog.ReadSwitches(acctlog.DataDir(home), "")
	if err != nil || bad != 0 {
		t.Fatalf("ReadSwitches err=%v bad=%d", err, bad)
	}
	seenTools := map[string]bool{}
	seenRelay := map[string]bool{}
	for _, s := range switches {
		seenTools[s.Tool] = true
		if s.Target {
			seenRelay[s.Tool] = true
		}
	}
	for _, tool := range Tools {
		if !seenTools[tool] || !seenRelay[tool] {
			t.Fatalf("缺少 %s 切换或中转日志：seenTools=%v seenRelay=%v switches=%+v", tool, seenTools, seenRelay, switches)
		}
	}
}

func TestSwitchCLIParityWithAcctRPC(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", filepath.Join(home, "usage-data"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	writeFile(t, filepath.Join(home, ".codex", "auth.json"),
		`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-1","access_token":"tok-1"}}`, 0o600)
	writeFile(t, filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token"),
		`{"id_token_email":"u1@agy.example","access_token":"agy-1"}`, 0o600)

	e := harness.NewEnvAt(home, "zeta-test")
	resolver := harness.AccountsResolver(e)
	r := New(home)

	if code, _, errOut := runCLI(t, r, "codex", "save"); code != 0 {
		t.Fatalf("codex save: %s", errOut)
	}
	if code, _, errOut := runCLI(t, r, "codex", "relay", "add", "r1", "--key", "sk-dummy-1"); code != 0 {
		t.Fatalf("codex relay add: %s", errOut)
	}

	if _, err := acctrpc.Handle(context.Background(), resolver, "accounts.switch", "zh-Hans", json.RawMessage(`{"harness":"codex","name":"r1"}`)); err != nil {
		t.Fatalf("acctrpc switch: %v", err)
	}

	rpcListRaw, err := acctrpc.Handle(context.Background(), resolver, "accounts.list", "zh-Hans", json.RawMessage(`{"harness":"codex"}`))
	if err != nil {
		t.Fatalf("acctrpc list: %v", err)
	}
	rpcBytes, _ := json.Marshal(rpcListRaw)

	code, cliJSON, errOut := runCLI(t, r, "codex", "--json")
	if code != 0 {
		t.Fatalf("cli list failed (%d): %s", code, errOut)
	}
	var rpcSt, cliSt accounts.State
	if err := json.Unmarshal(rpcBytes, &rpcSt); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(cliJSON), &cliSt); err != nil {
		t.Fatal(err)
	}
	if (rpcSt.Current == nil) != (cliSt.Current == nil) || len(rpcSt.Accounts) != len(cliSt.Accounts) || len(rpcSt.Relays) != len(cliSt.Relays) || !cliSt.Relays[0].Current || !rpcSt.Relays[0].Current {
		t.Fatalf("CLI 与 acctrpc 状态不一致：\nrpc=%+v\ncli=%+v", rpcSt, cliSt)
	}

	switches, bad, err := acctlog.ReadSwitches(acctlog.DataDir(home), acctlog.ToolCodex)
	if err != nil || bad != 0 || len(switches) < 2 {
		t.Fatalf("ReadSwitches(codex) = %+v (bad=%d err=%v)", switches, bad, err)
	}
	last := switches[len(switches)-1]
	if last.Account != "r1" || !last.Target || last.Action != "switch" || last.Before != "codex-a" {
		t.Fatalf("acctrpc 切换日志不符：%+v", last)
	}
}

func spawnFakeToolProc(t *testing.T, home, binName string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), binName)
	if err := fsutil.LinkExecutable(bin); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), fakeProcEnv + "=1"}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	buf := make([]byte, len("ready\n"))
	if _, err := io.ReadFull(stdout, buf); err != nil || string(buf) != "ready\n" {
		t.Fatalf("假进程 %s 未就绪：%q (%v)", binName, buf, err)
	}
}

func TestSwitchCLIRejectsWhenActiveSessionRunning(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", filepath.Join(home, "usage-data"))

	writeFile(t, filepath.Join(home, ".codex", "auth.json"),
		`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-busy","access_token":"tok-busy"}}`, 0o600)
	r := New(home)
	if code, _, errOut := runCLI(t, r, "codex", "save"); code != 0 {
		t.Fatalf("save: %s", errOut)
	}
	if code, _, errOut := runCLI(t, r, "codex", "relay", "add", "r1", "--key", "sk-dummy-busy"); code != 0 {
		t.Fatalf("relay add: %s", errOut)
	}

	spawnFakeToolProc(t, home, "codex")

	start := time.Now()
	code, _, errOut := runCLI(t, r, "codex", "r1")
	elapsed := time.Since(start)
	if code != 1 || strings.TrimSpace(errOut) == "" {
		t.Fatalf("存在活跃 codex 进程时应拒绝切号：code=%d stderr=%q", code, errOut)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("冷切换拒绝不应空等：%v", elapsed)
	}

	writeFile(t, filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token"),
		`{"id_token_email":"busy@agy.example","access_token":"tok-busy"}`, 0o600)
	if code, _, errOut := runCLI(t, r, "agy", "save"); code != 0 {
		t.Fatalf("agy save: %s", errOut)
	}
	if code, _, errOut := runCLI(t, r, "agy", "relay", "add", "r1", "--key", "sk-dummy-agy"); code != 0 {
		t.Fatalf("agy relay add: %s", errOut)
	}
	spawnFakeToolProc(t, home, "agy")
	start = time.Now()
	code, _, errOut = runCLI(t, r, "agy", "r1")
	elapsed = time.Since(start)
	if code != 1 || strings.TrimSpace(errOut) == "" {
		t.Fatalf("存在活跃 agy 进程时应拒绝切号：code=%d stderr=%q", code, errOut)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("agy 冷切换拒绝不应空等：%v", elapsed)
	}
}

func TestSwitchCLIBadUsageReturns2(t *testing.T) {
	r := New(t.TempDir())
	for _, args := range [][]string{
		{"unknown-tool"},
		{"codex", "remove"},
		{"codex", "settings"},
		{"codex", "relay", "add", "r1", "--unknown", "x"},
		{"claude", "save", "extra"},
	} {
		code, _, errOut := runCLI(t, r, args...)
		if code != 2 || !strings.Contains(errOut, "用法:") {
			t.Fatalf("%v: code=%d stderr=%q, want 2 with usage", args, code, errOut)
		}
	}
}

func TestSwitchClaudeSettingsHonorsEnvOverrides(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ANTHROPIC_BASE_URL", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	r := New(home)

	targetFile := filepath.Join(home, ".config", "claude-switch", "targets", "cpa.json")
	writeFile(t, targetFile, `{"env":{"ANTHROPIC_BASE_URL":"https://cpa.example"}}`, 0o600)
	writeFile(t, filepath.Join(home, ".local", "state", "claude-switch", "current"), "cpa\n", 0o600)

	code, out, errOut := runCLI(t, r, "claude", "settings")
	if code != 0 || strings.TrimSpace(out) != targetFile {
		t.Fatalf("默认应输出目标路径：code=%d out=%q err=%q", code, out, errOut)
	}

	// 进程已设 ANTHROPIC_BASE_URL 时必须抑制输出。
	t.Setenv("ANTHROPIC_BASE_URL", "https://custom.example")
	code, out, errOut = runCLI(t, r, "claude", "settings")
	if code != 0 || strings.TrimSpace(out) != "" {
		t.Fatalf("设置 ANTHROPIC_BASE_URL 后应抑制输出：code=%d out=%q err=%q", code, out, errOut)
	}
	t.Setenv("ANTHROPIC_BASE_URL", "")

	// CLAUDE_CONFIG_DIR 指向带 env.ANTHROPIC_BASE_URL 的目录时也应抑制输出。
	otherDir := filepath.Join(home, ".claude-other")
	writeFile(t, filepath.Join(otherDir, "settings.json"), `{"env":{"ANTHROPIC_BASE_URL":"https://other.example"}}`, 0o600)
	t.Setenv("CLAUDE_CONFIG_DIR", otherDir)
	code, out, errOut = runCLI(t, r, "claude", "settings")
	if code != 0 || strings.TrimSpace(out) != "" {
		t.Fatalf("自定义 CLAUDE_CONFIG_DIR 含 base url 时应抑制输出：code=%d out=%q err=%q", code, out, errOut)
	}

	dataDir := filepath.Join(home, "usage-data")
	t.Setenv("AGENT_USAGE_DATA_DIR", dataDir)
	writeFile(t, filepath.Join(home, ".claude", ".credentials.json"), `{"claudeAiOauth":{"accessToken":"tok-a","refreshToken":"ref-a"}}`, 0o600)
	writeFile(t, filepath.Join(home, ".claude.json"), `{"oauthAccount":{"accountUuid":"uuid-a","emailAddress":"a@example.com"}}`, 0o600)
	writeFile(t, filepath.Join(home, ".local", "state", "claude-switch", "current"), "claude-a\n", 0o600)
	if code, _, errOut := runCLI(t, r, "claude", "cpa"); code != 0 {
		t.Fatalf("claude switch cpa: %s", errOut)
	}
	switches, bad, err := acctlog.ReadSwitches(dataDir, acctlog.ToolClaude)
	if err != nil || bad != 0 || len(switches) != 1 {
		t.Fatalf("ReadSwitches = %d (bad=%d err=%v): %+v", len(switches), bad, err, switches)
	}
	if switches[0].Account != "cpa" || switches[0].Before != "claude-a" || !switches[0].Target {
		t.Fatalf("切号日志不应受 CLAUDE_CONFIG_DIR 污染：%+v", switches[0])
	}
}

func TestAccountSummaryPlanUnknown(t *testing.T) {
	cases := map[string]accounts.Account{
		"a@example.com · 套餐未知":            {Name: "agy-b", Email: "a@example.com", Subscription: "antigravity", Plan: "Antigravity", PlanCode: accounts.PlanUnknown},
		"a@example.com · Google AI Ultra": {Name: "agy-b", Email: "a@example.com", Subscription: "antigravity", Plan: "Google AI Ultra"},
	}
	for want, a := range cases {
		if got := accountSummary(a); got != want {
			t.Errorf("accountSummary(%+v) = %q, want %q", a, got, want)
		}
	}
}

func TestSwitchCodexAPIKeySlotReportsAccountWhileLoggingTarget(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "usage-data")
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", dataDir)

	writeFile(t, filepath.Join(home, ".codex", "auth.json"), `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-sub","access_token":"tok"}}`, 0o600)
	r := New(home)
	if code, _, errOut := runCLI(t, r, "codex", "save"); code != 0 {
		t.Fatalf("save codex-a: %s", errOut)
	}
	writeFile(t, filepath.Join(home, ".codex", "auth.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-slot-dummy"}`, 0o600)
	if code, _, errOut := runCLI(t, r, "codex", "save"); code != 0 {
		t.Fatalf("save codex-b: %s", errOut)
	}
	if code, _, errOut := runCLI(t, r, "codex", "codex-a"); code != 0 {
		t.Fatalf("switch codex-a: %s", errOut)
	}
	code, out, errOut := runCLI(t, r, "codex", "codex-b")
	if code != 0 || !strings.Contains(out, "已切换到 codex 账号 codex-b") {
		t.Fatalf("switch codex-b text = (code=%d, out=%q, err=%q)", code, out, errOut)
	}
	switches, bad, err := acctlog.ReadSwitches(dataDir, acctlog.ToolCodex)
	if err != nil || bad != 0 || len(switches) == 0 {
		t.Fatalf("ReadSwitches = %+v (bad=%d, err=%v)", switches, bad, err)
	}
	last := switches[len(switches)-1]
	if last.Account != "codex-b" || !last.Target || !strings.HasPrefix(last.AccountID, "apikey:") {
		t.Fatalf("switch log entry for API key slot = %+v", last)
	}
}

package acctlog

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDataDirUsesEnvOrHome(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	home := t.TempDir()
	if got, want := DataDir(home), filepath.Join(home, ".local/share/agent-usage"); got != want {
		t.Fatalf("DataDir = %q, want %q", got, want)
	}
	custom := filepath.Join(home, "custom")
	t.Setenv("AGENT_USAGE_DATA_DIR", custom)
	if got := DataDir(home); got != custom {
		t.Fatalf("DataDir with env = %q, want %q", got, custom)
	}
}

func TestSessionLogRoundTripAndRejectsMissingTool(t *testing.T) {
	dir := t.TempDir()
	// 缺 tool 的未迁移行与坏行均视为坏行跳过（零运行时回退）
	raw := "{\"ts\":1795300000.5,\"session_id\":\"s-no-tool\",\"account\":\"agy-b\"}\n" +
		"{not json\n" +
		"{\"ts\":1795300001,\"tool\":\"codex\",\"session_id\":\"\"}\n"
	if err := os.WriteFile(SessionLogPath(dir), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1795300010, 250_000_000)
	if err := AppendSession(dir, SessionEntry{Tool: "", SessionID: "s-empty", Account: "agy-a"}, now); err == nil {
		t.Fatal("AppendSession 缺少 tool 应报错")
	}
	if err := AppendSession(dir, SessionEntry{
		Tool:      ToolCodex,
		SessionID: "s-codex",
		Account:   "codex-b",
		AccountID: "0123456789abcdef",
		Source:    "startup",
	}, now); err != nil {
		t.Fatal(err)
	}
	if err := AppendSession(dir, SessionEntry{
		Tool:      ToolAgy,
		SessionID: "s-agy",
		Account:   "gw",
		Target:    true,
		Source:    "resume",
	}, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	all, bad, err := ReadSessions(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if bad != 3 || len(all) != 2 {
		t.Fatalf("ReadSessions('') = len %d, bad %d; want 2, 3", len(all), bad)
	}
	if all[0].EffectiveTool() != ToolCodex || all[0].AccountID != "0123456789abcdef" || all[0].TS != 1795300010.25 {
		t.Errorf("Codex 行解析不符: %+v", all[0])
	}
	if all[1].EffectiveTool() != ToolAgy || !all[1].Target || all[1].Source != "resume" {
		t.Errorf("Agy 行解析不符: %+v", all[1])
	}

	agyOnly, bad, err := ReadSessions(dir, ToolAgy)
	if err != nil || bad != 3 || len(agyOnly) != 1 || agyOnly[0].SessionID != "s-agy" {
		t.Fatalf("ReadSessions(agy) = %+v (bad=%d, err=%v)", agyOnly, bad, err)
	}
	codexOnly, _, err := ReadSessions(dir, ToolCodex)
	if err != nil || len(codexOnly) != 1 || codexOnly[0].SessionID != "s-codex" {
		t.Fatalf("ReadSessions(codex) = %+v (err=%v)", codexOnly, err)
	}
}

func TestSwitchLogRoundTripAndValidation(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1795300100, 0)
	if err := AppendSwitch(dir, SwitchEntry{Tool: "", Account: "agy-a"}, now); err == nil {
		t.Error("缺少 tool 应报错")
	}
	if err := AppendSwitch(dir, SwitchEntry{Tool: ToolAgy, Account: ""}, now); err == nil {
		t.Error("缺少 account 应报错")
	}
	if err := AppendSwitch(dir, SwitchEntry{
		Tool:      ToolAgy,
		Account:   "agy-b",
		AccountID: "uuid-b",
		Before:    "agy-a",
		Action:    "switch",
	}, now); err != nil {
		t.Fatal(err)
	}
	if err := AppendSwitch(dir, SwitchEntry{
		Tool:    ToolCodex,
		Account: "relay-1",
		Target:  true,
		Before:  "codex-a",
		Action:  "switch",
	}, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	got, bad, err := ReadSwitches(dir, ToolAgy)
	if err != nil || bad != 0 || len(got) != 1 {
		t.Fatalf("ReadSwitches(agy) = %+v (bad=%d, err=%v)", got, bad, err)
	}
	if got[0].Account != "agy-b" || got[0].AccountID != "uuid-b" || got[0].Before != "agy-a" {
		t.Errorf("Agy 切换行不符: %+v", got[0])
	}

	all, bad, err := ReadSwitches(dir, "")
	if err != nil || bad != 0 || len(all) != 2 || !all[1].Target {
		t.Fatalf("ReadSwitches('') = %+v (bad=%d, err=%v)", all, bad, err)
	}
}

func TestReadMissingLogsReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	if s, bad, err := ReadSessions(dir, ""); err != nil || bad != 0 || len(s) != 0 {
		t.Fatalf("missing session log: %+v, %d, %v", s, bad, err)
	}
	if w, bad, err := ReadSwitches(dir, ""); err != nil || bad != 0 || len(w) != 0 {
		t.Fatalf("missing switch log: %+v, %d, %v", w, bad, err)
	}
}

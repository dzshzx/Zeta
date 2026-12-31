package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestAgy167VersionAccepted(t *testing.T) {
	if !agyVersionAtLeast("1.6.7", minAgyVersion) {
		t.Fatalf("agy 1.6.7 should satisfy minAgyVersion %v", minAgyVersion)
	}
}

func TestSessionInfoUpdateAndPermissionStripTerminalControl(t *testing.T) {
	const sid = "11111111-1111-4111-8111-111111111111"
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir = agystore.Dir(t.TempDir())
	b.SetSessionID(sid)
	if err := os.MkdirAll(filepath.Join(b.agyDir, "brain", sid), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 仅含 ANSI 与 BiDi 控制字符的标题应被忽略。
	b.onSessionInfoUpdate(json.RawMessage(`{"title":"\u001b[31m\u001b[0m\u202e\t"}`))
	if out.Len() != 0 || b.title != "" {
		t.Fatalf("control-only title should be ignored: out=%q title=%q", out.String(), b.title)
	}

	// 2. 合法文本中混入 ANSI CSI、OSC、BiDi 格式字符时清洗为单行并保留 emoji ZWJ。
	b.onSessionInfoUpdate(json.RawMessage(`{"title":"\u001b[32m发布\u001b[0m\u001b]0;spoof\u0007\t检查\u202e 👨‍👩‍👧\n完成"}`))
	wantTitle := "发布 检查 👨‍👩‍👧 完成"
	if b.title != wantTitle {
		t.Fatalf("b.title = %q, want %q", b.title, wantTitle)
	}
	if got := agystore.ReadZetaMeta(b.agyDir, sid).Title; got != wantTitle {
		t.Fatalf("ZetaMeta.Title = %q, want %q", got, wantTitle)
	}

	// 3. 权限请求标题与自动审阅原因清洗 ANSI 与格式字符。
	out.Reset()
	b.onPermissionRequest(json.RawMessage(`1`), json.RawMessage(`{
		"sessionId":"`+sid+`",
		"toolCall":{
			"toolCallId":"tc-ctrl-1",
			"name":"run_command",
			"title":"\u001b[31mRun\u001b[0m\tcmd\u202e\nnow",
			"rawInput":{"CommandLine":"echo hi"}
		},
		"options":[
			{"optionId":"allow-1","name":"Allow once","kind":"allow_once"},
			{"optionId":"deny-1","name":"Reject","kind":"reject_once"}
		],
		"_meta":{
			"antigravity":{
				"autoReview":{
					"mode":"auto",
					"reason":"\u001b[33mescalated\u001b[0m\u202e\tneeds review"
				}
			}
		}
	}`))
	var env map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &env); err != nil {
		t.Fatalf("unmarshal permission bus frame: %v (raw=%q)", err, out.String())
	}
	payload, _ := env["payload"].(map[string]any)
	if got := payload["title"]; got != "Run cmd now" {
		t.Fatalf("permission title = %q, want %q", got, "Run cmd now")
	}
	if got := payload["decision_reason"]; got != "auto: escalated needs review" {
		t.Fatalf("permission decision_reason = %q, want %q", got, "auto: escalated needs review")
	}
}

func TestNamespacedSwarmToolRecognizedInStream(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.curStream = b.newTurnStream()

	b.onToolUpdate(json.RawMessage(`{
		"toolCallId":"tc-ns-swarm",
		"name":"default_api:swarm_wait",
		"status":"completed",
		"rawInput":{"since":1}
	}`))
	if !b.curStream.usedSwarm {
		t.Fatal("expected default_api:swarm_wait to set usedSwarm=true")
	}
	if !b.curStream.waitingAfterSwarmWait {
		t.Fatal("expected default_api:swarm_wait completion to set waitingAfterSwarmWait=true")
	}
	if tr := b.curStream.tools["tc-ns-swarm"]; tr == nil || tr.name != "swarm_wait" {
		t.Fatalf("tracked tool = %+v, want normalized name swarm_wait", tr)
	}
	if !bytes.Contains(out.Bytes(), []byte(bridgeproto.KindToolResult)) {
		t.Fatalf("expected tool_result frame emitted, got %s", out.String())
	}
}

func TestReadAgySettingsWithLeadingUTF8BOM(t *testing.T) {
	home := t.TempDir()
	agyDir := agystore.Dir(home)
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := agystore.SettingsPath(agyDir)
	bom := "\xEF\xBB\xBF"
	raw := bom + `{"model":"Gemini Neon (High)","agentMode":"accept-edits","toolPermission":"always-proceed","permissions":{"deny":["command(rm -rf *)"]}}`
	if err := os.WriteFile(settingsPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	b := &bridge{home: home, agyDir: agyDir}
	got := b.readAgySettings()
	if got.model != "Gemini Neon (High)" || got.mode != "acceptEdits" || got.toolPermission != "always-proceed" {
		t.Fatalf("readAgySettings(single BOM) = %+v", got)
	}
	if deny := b.readLocalDenyRules(); len(deny) != 1 {
		t.Fatalf("readLocalDenyRules(single BOM) len = %d, want 1", len(deny))
	}

	// 双前导 BOM 仍拒绝解析。
	if err := os.WriteFile(settingsPath, []byte(bom+raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if bad := b.readAgySettings(); bad.model != "" || bad.mode != "" {
		t.Fatalf("readAgySettings(double BOM) should fail closed, got %+v", bad)
	}
}

package agybridge

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
)

type nopWriteCloser struct{ *bytes.Buffer }

func (nopWriteCloser) Close() error { return nil }

func newTestBridge(out, acpOut *bytes.Buffer) *bridge {
	b := &bridge{
		Runtime: bridgekit.NewRuntime(context.Background(), out),
		acp:     bridgekit.NewClient(nopWriteCloser{acpOut}, nil, acpClientConfig(nil, nil)),
	}
	b.SetSessionID("11111111-1111-1111-1111-111111111111")
	return b
}

func decodeLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("parse line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func TestEmitInjectsSessionID(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)

	b.Emit(map[string]any{"type": "system", "subtype": "status"})
	b.Emit(map[string]any{"type": "system", "session_id": "explicit-id"})

	lines := decodeLines(t, &out)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	if lines[0]["session_id"] != b.SessionID() {
		t.Errorf("first event session_id = %v, want %q", lines[0]["session_id"], b.SessionID())
	}
	if lines[1]["session_id"] != "explicit-id" {
		t.Errorf("second event session_id = %v, want explicit-id", lines[1]["session_id"])
	}
}

func TestCanUseToolResponseSetModeUpdatedInputAndDenyMessage(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	opts := []acpPermOpt{
		{OptionID: "opt-allow", Kind: "allow_once"},
		{OptionID: "opt-reject", Kind: "reject_once"},
	}

	b.registerPrompt("req-allow", "permission", json.RawMessage(`1`), opts, nil)
	b.handlePromptResponse("req-allow", json.RawMessage(`{
		"behavior": "allow",
		"updatedPermissions": [{"type": "setMode", "mode": "acceptEdits"}],
		"updatedInput": {"cmd": "ls -la"}
	}`))

	if got := b.effectiveMode(); got != "acceptEdits" {
		t.Fatalf("effectiveMode = %q, want acceptEdits", got)
	}
	acpLines := decodeLines(t, &acpOut)
	if len(acpLines) != 1 {
		t.Fatalf("got %d acp replies, want 1", len(acpLines))
	}
	res, _ := acpLines[0]["result"].(map[string]any)
	meta, _ := res["_meta"].(map[string]any)
	if _, ok := meta["updatedInput"]; !ok {
		t.Errorf("expected _meta.updatedInput in allow reply, got %v", res)
	}

	acpOut.Reset()
	b.registerPrompt("req-deny", "permission", json.RawMessage(`2`), opts, nil)
	b.handlePromptResponse("req-deny", json.RawMessage(`{
		"behavior": "deny",
		"message": "不要删文件"
	}`))

	denyLines := decodeLines(t, &acpOut)
	if len(denyLines) != 1 {
		t.Fatalf("got %d deny replies, want 1", len(denyLines))
	}
	denyRes, _ := denyLines[0]["result"].(map[string]any)
	denyMeta, _ := denyRes["_meta"].(map[string]any)
	if denyMeta["message"] != "不要删文件" {
		t.Errorf("deny _meta.message = %v, want 不要删文件", denyMeta["message"])
	}
}

func TestHandleBashCommand(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.opts.Cwd = t.TempDir()

	b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": "u1", "state": "started"})
	b.RunBash(b.opts.Cwd, "u1", "echo hello-zeta")

	lines := decodeLines(t, &out)
	if len(lines) < 3 {
		t.Fatalf("expected at least 3 events, got %d: %v", len(lines), out.String())
	}
	if !strings.Contains(out.String(), "hello-zeta") {
		t.Errorf("expected bash output to contain hello-zeta, got %s", out.String())
	}
	last := lines[len(lines)-1]
	if last["type"] != "command_lifecycle" || last["state"] != "completed" {
		t.Errorf("last event = %v, want command_lifecycle/completed", last)
	}
	for _, l := range lines {
		if l["type"] == "result" {
			t.Errorf("bash command must not emit result event: %v", lines)
		}
	}
	if notes := b.TakeContextNotes(); len(notes) != 0 {
		t.Errorf("RunBash should not duplicate contextNotes, got %v", notes)
	}
}

func TestReadAgySettingsDefaultModeAndCompactPrompt(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir = t.TempDir()
	if err := os.WriteFile(b.agyDir+"/settings.json", []byte(`{"model":"Gemini 4 Hydrogen (Low)","agentMode":"auto","toolPermission":"always-proceed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := b.readAgySettings()
	want := agySettings{model: "Gemini 4 Hydrogen (Low)", mode: "auto", toolPermission: "always-proceed"}
	if got != want {
		t.Fatalf("readAgySettings() = %+v, want %+v", got, want)
	}
	if !isCompactPrompt("/compact") || !isCompactPrompt(" /compact keep plan ") || isCompactPrompt("/compactify") {
		t.Fatal("isCompactPrompt mismatch")
	}
}

func TestEmitPromptResultStopReason(t *testing.T) {
	cases := []struct {
		stopReason  string
		wantSubtype string
		wantErr     bool
	}{
		{"end_turn", "success", false},
		{"max_tokens", "error_max_turns", false},
		{"refusal", "error_during_execution", true},
	}
	for _, tc := range cases {
		var out, acpOut bytes.Buffer
		b := newTestBridge(&out, &acpOut)
		b.emitPromptResult(b.SessionID(), acpPromptResult{StopReason: tc.stopReason}, 42)
		lines := decodeLines(t, &out)
		if len(lines) != 1 {
			t.Fatalf("%s: got %d lines, want 1", tc.stopReason, len(lines))
		}
		if lines[0]["subtype"] != tc.wantSubtype || lines[0]["is_error"] != tc.wantErr || lines[0]["stop_reason"] != tc.stopReason {
			t.Errorf("%s: got %v", tc.stopReason, lines[0])
		}
	}
}

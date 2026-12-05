package agystore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestToolIDPairingInTimeline(t *testing.T) {
	agyDir := t.TempDir()
	id := "11111111-2222-3333-4444-555555555555"
	path := writeTestTranscript(t, agyDir, id,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-4-pro","tool_calls":[{"id":"call-1","name":"run_command","args":{"CommandLine":"echo 1"}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-28T07:00:02Z","tool_call_id":"call-1","output":"1"}`,
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Events) < 3 {
		t.Fatalf("got %d events, want >= 3", len(tl.Events))
	}
	asstMsg := tl.Events[1]["message"].(map[string]any)
	asstBlocks := asstMsg["content"].([]any)
	useID := asstBlocks[0].(map[string]any)["id"]

	resMsg := tl.Events[2]["message"].(map[string]any)
	resBlocks := resMsg["content"].([]any)
	resID := resBlocks[0].(map[string]any)["tool_use_id"]

	if useID != "call-1" || resID != "call-1" {
		t.Errorf("paired ids mismatch: use=%v res=%v", useID, resID)
	}
}

func TestDeleteSessionCascade(t *testing.T) {
	agyDir := t.TempDir()
	id := "22222222-2222-2222-2222-222222222222"
	paths := []string{
		filepath.Join(agyDir, "conversations", id+".pb"),
		filepath.Join(agyDir, "annotations", id+".pbtxt"),
		filepath.Join(agyDir, "brain", id, "notes.md"),
	}
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if hadBrain, err := Delete(agyDir, id); err != nil || !hadBrain {
		t.Fatalf("Delete: hadBrain=%v err=%v", hadBrain, err)
	}
	for _, p := range paths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted", p)
		}
	}
}

func TestIsAgySessionCmdline(t *testing.T) {
	cases := []struct {
		argv []string
		want bool
	}{
		{[]string{"/usr/local/bin/agy"}, true},
		{[]string{"agy", "acp", "--process-per-session"}, true},
		{[]string{"zeta-helper", "host-run", "--harness", "agy", "--"}, true},
		{[]string{"zeta-helper", "host-run", "--harness=agy"}, true},
		{[]string{"zeta-helper", "host-run", "--harness", "codex"}, false},
		{[]string{"agy", "usage", "--json"}, false},
		{[]string{"agy", "usage"}, false},
		{[]string{"agy", "models"}, false},
		{[]string{"agy", "mcp", "list"}, false},
		{[]string{"agy", "acp", "--login"}, false},
	}
	for _, tc := range cases {
		if got := IsAgySessionCmdline(tc.argv); got != tc.want {
			t.Errorf("IsAgySessionCmdline(%q) = %v, want %v", tc.argv, got, tc.want)
		}
	}
}

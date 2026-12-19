package agystore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFullToolResultCallQueueContract(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "12345678-1234-4234-8234-123456789ac0"
	path := TranscriptPath(agyDir, sid)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	// Write a compact transcript.jsonl and a richer transcript_full.jsonl.
	// Cases covered:
	// 1. Non-MODEL GENERIC is ignored and must not consume a queued call.
	// 2. Out-of-order tool_call_id matches the correct call instead of FIFO head.
	// 3. USER_INPUT resets pending calls so a stale call from turn 1 never pairs with turn 2's GENERIC.
	fullLines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"turn 1"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"c1","name":"run_command","args":{}},{"id":"c2","name":"run_command","args":{}}]}`,
		`{"step_index":2,"source":"SYSTEM","type":"GENERIC","status":"DONE","content":"system noise must be ignored"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"c2","content":"FULL-C2"}`,
		`{"step_index":4,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"turn 2"}`,
		`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":"orphan after user input"}`,
		`{"step_index":6,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"c3","name":"run_command","args":{}}]}`,
		`{"step_index":7,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"c3","content":"FULL-C3"}`,
	}
	if err := os.WriteFile(path, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"turn 1"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fullPath := filepath.Join(filepath.Dir(path), "transcript_full.jsonl")
	if err := os.WriteFile(fullPath, []byte(strings.Join(fullLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotC2, lines, bytesCount, trunc, found, err := ReadFullToolResult(path, "c2", 256<<10, 2000)
	if err != nil || !found || trunc || gotC2 != "FULL-C2" || lines != 1 || bytesCount != len("FULL-C2") {
		t.Fatalf("c2 = (%q, %d, %d, %v, %v, %v)", gotC2, lines, bytesCount, trunc, found, err)
	}

	// c1 never received a result before USER_INPUT reset, so it must NOT match step 5's orphan GENERIC.
	gotC1, _, _, _, foundC1, err := ReadFullToolResult(path, "c1", 256<<10, 2000)
	if err != nil || foundC1 || gotC1 != "" {
		t.Fatalf("c1 should not match orphan GENERIC after USER_INPUT reset: (%q, found=%v, err=%v)", gotC1, foundC1, err)
	}

	gotC3, _, _, _, foundC3, err := ReadFullToolResult(path, "c3", 256<<10, 2000)
	if err != nil || !foundC3 || gotC3 != "FULL-C3" {
		t.Fatalf("c3 = (%q, found=%v, err=%v)", gotC3, foundC3, err)
	}
}

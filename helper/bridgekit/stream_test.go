package bridgekit

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestEmitterAndControlReplies(t *testing.T) {
	var buf bytes.Buffer
	em := NewEmitter(&buf)

	em.Emit("sid-1", map[string]any{"type": "system", "subtype": "status"})
	em.Emit("sid-1", map[string]any{"type": "system", "session_id": "keep-me"})
	em.ReplyControlSuccess("sid-1", "req-1", map[string]any{"ok": true})
	em.ReplyControlError("sid-1", "req-2", "boom")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("emitted %d lines, want 4: %q", len(lines), buf.String())
	}

	var f0, f1, f2, f3 map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &f0)
	_ = json.Unmarshal([]byte(lines[1]), &f1)
	_ = json.Unmarshal([]byte(lines[2]), &f2)
	_ = json.Unmarshal([]byte(lines[3]), &f3)

	if f0["session_id"] != "sid-1" {
		t.Fatalf("f0 session_id = %v, want sid-1", f0["session_id"])
	}
	if f1["session_id"] != "keep-me" {
		t.Fatalf("f1 session_id = %v, want keep-me", f1["session_id"])
	}
	resp2, _ := f2["response"].(map[string]any)
	if f2["type"] != "control_response" || resp2["subtype"] != "success" || resp2["request_id"] != "req-1" {
		t.Fatalf("unexpected success reply: %v", f2)
	}
	resp3, _ := f3["response"].(map[string]any)
	if f3["type"] != "control_response" || resp3["subtype"] != "error" || resp3["error"] != "boom" {
		t.Fatalf("unexpected error reply: %v", f3)
	}
}

func TestReadLinesAndParsers(t *testing.T) {
	input := "\n  {\"type\":\"control_request\",\"request_id\":\"r1\",\"request\":{\"subtype\":\"ping\"}} \n\n{\"type\":\"control_response\",\"response\":{\"request_id\":\"r2\",\"response\":{\"ok\":true}}}\n"
	var lines []string
	eofCalled := false
	ReadLines(strings.NewReader(input), func(line []byte) {
		lines = append(lines, string(line))
	}, func() {
		eofCalled = true
	})

	if !eofCalled || len(lines) != 2 {
		t.Fatalf("eof=%v lines=%d", eofCalled, len(lines))
	}

	f0, ok := ParseInboundFrame([]byte(lines[0]))
	if !ok || f0.Type != "control_request" || f0.RequestID != "r1" {
		t.Fatalf("ParseInboundFrame(0) = %+v, %v", f0, ok)
	}

	f1, ok := ParseInboundFrame([]byte(lines[1]))
	if !ok || f1.Type != "control_response" {
		t.Fatalf("ParseInboundFrame(1) = %+v, %v", f1, ok)
	}
	reqID, resp, ok := ParseControlResponse(f1.Response)
	if !ok || reqID != "r2" || string(resp) != `{"ok":true}` {
		t.Fatalf("ParseControlResponse = (%q, %s, %v)", reqID, string(resp), ok)
	}
}

func TestRunBashCommand(t *testing.T) {
	inText, outText := RunBashCommand(context.Background(), t.TempDir(), "echo hi; echo err >&2; exit 7")
	if inText != "<bash-input>echo hi; echo err >&2; exit 7</bash-input>" {
		t.Fatalf("unexpected inText: %q", inText)
	}
	wantParts := []string{
		"<bash-stdout>hi\n</bash-stdout>",
		"<bash-stderr>err\n</bash-stderr>",
		"<bash-exit-code>7</bash-exit-code>",
	}
	for _, part := range wantParts {
		if !strings.Contains(outText, part) {
			t.Fatalf("outText %q missing %q", outText, part)
		}
	}

	_, okOut := RunBashCommand(context.Background(), t.TempDir(), "printf ok")
	if strings.Contains(okOut, "<bash-exit-code>") || !slices.Contains([]string{okOut}, "<bash-stdout>ok</bash-stdout><bash-stderr></bash-stderr>") {
		t.Fatalf("unexpected okOut: %q", okOut)
	}
}

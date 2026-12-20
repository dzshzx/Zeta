package bridgekit

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestEmitterAndReadLines(t *testing.T) {
	var buf bytes.Buffer
	em := NewEmitter(&buf)

	em.Emit("sid-1", map[string]any{"kind": "status_update"})
	em.Emit("sid-1", map[string]any{"kind": "status_update", "session_id": "keep-me"})

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("emitted %d lines, want 2: %q", len(lines), buf.String())
	}

	var f0, f1 map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &f0)
	_ = json.Unmarshal([]byte(lines[1]), &f1)
	if f0["session_id"] != "sid-1" || f1["session_id"] != "keep-me" {
		t.Fatalf("unexpected session_id injection: %v / %v", f0, f1)
	}

	input := "\n  {\"bus_protocol\":2,\"harness\":\"agy\",\"kind\":\"status_update\"} \n\n{\"bus_protocol\":2,\"harness\":\"codex\",\"kind\":\"turn_result\"}\n"
	var read []string
	eofCalled := false
	ReadLines(strings.NewReader(input), func(line []byte) {
		read = append(read, string(line))
	}, func() {
		eofCalled = true
	})

	if !eofCalled || len(read) != 2 {
		t.Fatalf("eof=%v lines=%d", eofCalled, len(read))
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

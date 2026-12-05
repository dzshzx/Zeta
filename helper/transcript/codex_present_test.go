package transcript

import (
	"strings"
	"testing"
)

func TestPresentCodexTools(t *testing.T) {
	cases := []struct {
		name    string
		input   map[string]any
		wantSub string
	}{
		{"exec", map[string]any{"command": "git status"}, "git status"},
		{"exec_command", map[string]any{"cmd": "go test", "justification": "Run unit tests"}, "Run unit tests"},
		{"apply_patch", map[string]any{"path": "helper/harness.go", "patch": "*** Update File: helper/harness.go"}, "harness.go"},
		{"spawn_agent", map[string]any{"task_name": "audit-codex", "message": "check"}, "audit-codex"},
		{"followup_task", map[string]any{"target": "worker-1", "message": "continue"}, "continue"},
		{"send_message", map[string]any{"target": "peer-2", "message": "hi"}, "hi"},
		{"write_stdin", map[string]any{"session_id": "42", "chars": "y"}, "y"},
		{"sleep", map[string]any{"duration_ms": "3000ms"}, "3000ms"},
		{"_fetch", map[string]any{"url": "https://openai.com"}, "openai.com"},
		{"image_generation", map[string]any{"savedPath": "/tmp/out.png"}, "out.png"},
		{"review_mode", map[string]any{"review": "Check diff"}, "Check diff"},
	}
	for _, tc := range cases {
		p := PresentToolMap(tc.name, tc.input, "en")
		if p.Title == "" {
			t.Errorf("PresentToolMap(%q) returned empty title", tc.name)
		}
		combined := p.Title + " " + p.Detail
		if tc.wantSub != "" && !strings.Contains(combined, tc.wantSub) {
			t.Errorf("PresentToolMap(%q) = {Title:%q, Detail:%q}, want substring %q", tc.name, p.Title, p.Detail, tc.wantSub)
		}
	}
}

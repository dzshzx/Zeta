package codexitem

import (
	"encoding/json"
	"testing"
)

func TestFunctionCallOutputDeliveredPrompt(t *testing.T) {
	cronBody := "Automation: Daily audit\nAutomation ID: auto-1\nAutomation memory: /secret/mem.md\nLast run: 2026-12-22\n\nCheck open PRs and summarize."
	heartbeatBody := "<heartbeat>\n<automation_id>auto-2</automation_id>\n<current_time_iso>2026-12-23T00:00:00Z</current_time_iso>\n<instructions>\nRun nightly checks.\n</instructions>\n</heartbeat>"
	delegationBody := "<codex_delegation><source_thread_id>thr-src</source_thread_id><input>Inspect a &lt; b &amp; c &gt; d</input></codex_delegation>"
	unknownAuto := "Automation memory: /secret/mem.md\nUnrecognized body"

	cases := []struct {
		name     string
		raw      map[string]any
		wantText string
		wantStr  bool
	}{
		{
			name: "automation cron with explicit kind",
			raw: map[string]any{
				"type": "functionCallOutput", "id": "f1", "name": "automation_run",
				"namespace": "agent", "kind": "automation", "output": cronBody,
			},
			wantText: "Check open PRs and summarize.",
		},
		{
			name: "automation heartbeat legacy without kind",
			raw: map[string]any{
				"type": "FunctionCallOutput", "id": "f2", "name": "automation_update",
				"namespace": "codex_app", "output": heartbeatBody,
			},
			wantText: "Run nightly checks.",
		},
		{
			name: "automation unrecognized format stays hidden",
			raw: map[string]any{
				"type": "functionCallOutput", "id": "f3", "name": "automation_run",
				"namespace": "agent", "kind": "automation", "output": unknownAuto,
			},
			wantText: "",
		},
		{
			name: "delegation envelope decodes entities",
			raw: map[string]any{
				"type": "functionCallOutput", "id": "f4", "name": "create_thread",
				"namespace": "codex_app", "kind": "delegation", "output": delegationBody,
			},
			wantText: "Inspect a < b & c > d",
		},
		{
			name: "delegation steer preserves IsSteer flag",
			raw: map[string]any{
				"type": "functionCallOutput", "id": "f5", "name": "send_message_to_thread",
				"namespace": "codex_app", "kind": "delegation", "isSteer": true, "output": "Follow up now",
			},
			wantText: "Follow up now",
			wantStr:  true,
		},
		{
			name: "plain toolResult ignored",
			raw: map[string]any{
				"type": "functionCallOutput", "id": "f6", "name": "create_thread",
				"namespace": "codex_app", "kind": "toolResult", "output": delegationBody,
			},
			wantText: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			it, ok := Parse(b)
			if !ok {
				t.Fatalf("Parse failed for %s", b)
			}
			if got := it.DeliveredPromptText(); got != tc.wantText {
				t.Fatalf("DeliveredPromptText() = %q, want %q", got, tc.wantText)
			}
			if it.IsSteer != tc.wantStr {
				t.Fatalf("IsSteer = %v, want %v", it.IsSteer, tc.wantStr)
			}
		})
	}
}

package agystore

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/usage"
)

func TestPlannerErrorStatusSuppressesTextAndThinking(t *testing.T) {
	home := t.TempDir()
	agyDir := Dir(home)

	t.Run("error_and_invalid_keep_tool_use_and_usage", func(t *testing.T) {
		id := "11111111-1111-4111-8111-111111111101"
		path := writeTestTranscript(t, agyDir, id,
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T10:00:00Z","content":"<USER_REQUEST>run</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"ERROR","created_at":"2026-12-29T10:00:01Z","model":"gemini-4-pro","thinking":"partial err thought","content":"partial err text","input_tokens":100,"output_tokens":40,"tool_calls":[{"id":"c1","name":"read_file","args":{"Path":"\"/tmp/a\""}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T10:00:02Z","tool_call_id":"c1","content":"ok"}`,
			`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"INVALID","created_at":"2026-12-29T10:00:03Z","model":"gemini-4-pro","thinking":"partial invalid thought","content":"partial invalid text","input_tokens":200,"output_tokens":60,"tool_calls":[{"id":"c2","name":"read_file","args":{"Path":"\"/tmp/b\""}}]}`,
			`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T10:00:04Z","tool_call_id":"c2","content":"ok2"}`,
		)

		tl, err := ReadTimeline(path)
		if err != nil {
			t.Fatalf("ReadTimeline: %v", err)
		}
		tr := usage.New()
		var toolIDs []string
		for _, ev := range tl.Events {
			if ev.Usage != nil {
				tr.RecordHistoryStep(*ev.Usage)
			}
			if ev.Type == "assistant" && ev.Message != nil {
				for _, blk := range ev.Message.Content.Blocks {
					if blk.Type == "thinking" || blk.Type == "text" {
						t.Fatalf("unexpected %s block in error/invalid planner step: %+v", blk.Type, blk)
					}
					if blk.Type == "tool_use" {
						toolIDs = append(toolIDs, blk.ID)
					}
				}
			}
		}
		tr.FinishHistory()
		if len(toolIDs) != 2 || toolIDs[0] != "c1" || toolIDs[1] != "c2" {
			t.Fatalf("toolIDs = %v, want [c1 c2]", toolIDs)
		}
		gotTotal := tr.Snapshot(nil).Total
		wantTotal := usage.Tokens{Input: 300, Output: 100}
		if gotTotal != wantTotal {
			t.Fatalf("usage = %+v, want %+v", gotTotal, wantTotal)
		}
	})

	t.Run("error_without_tools_preserves_usage_only", func(t *testing.T) {
		id := "11111111-1111-4111-8111-111111111102"
		path := writeTestTranscript(t, agyDir, id,
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T10:00:00Z","content":"<USER_REQUEST>hi</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"ERROR","created_at":"2026-12-29T10:00:01Z","model":"gemini-4-pro","thinking":"discard thought","content":"discard text","input_tokens":120,"output_tokens":35,"cache_read_tokens":50}`,
		)

		tl, err := ReadTimeline(path)
		if err != nil {
			t.Fatalf("ReadTimeline: %v", err)
		}
		tr := usage.New()
		sawAssistant := false
		for _, ev := range tl.Events {
			if ev.Type == "assistant" {
				sawAssistant = true
				if ev.Message != nil && len(ev.Message.Content.Blocks) != 0 {
					t.Fatalf("expected zero content blocks, got %+v", ev.Message.Content.Blocks)
				}
				if ev.Usage != nil {
					tr.RecordHistoryStep(*ev.Usage)
				}
			}
		}
		tr.FinishHistory()
		if !sawAssistant {
			t.Fatal("expected usage-bearing assistant event")
		}
		gotTotal := tr.Snapshot(nil).Total
		wantTotal := usage.Tokens{Input: 120, Output: 35, CacheRead: 50}
		if gotTotal != wantTotal {
			t.Fatalf("RecordHistoryStep usage = %+v, want %+v", gotTotal, wantTotal)
		}
		_, hist := tl.ConversationUsage(agyDir, path)
		if wantMain := [3]int64{120, 35, 50}; hist.MainTotal != wantMain {
			t.Fatalf("ConversationUsage hist.MainTotal = %v, want %v", hist.MainTotal, wantMain)
		}
	})

	t.Run("canceled_preserves_thinking_and_text", func(t *testing.T) {
		id := "11111111-1111-4111-8111-111111111103"
		path := writeTestTranscript(t, agyDir, id,
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T10:00:00Z","content":"<USER_REQUEST>stop</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"CANCELED","created_at":"2026-12-29T10:00:01Z","model":"gemini-4-pro","thinking":"kept thought","content":"kept text"}`,
		)

		tl, err := ReadTimeline(path)
		if err != nil {
			t.Fatalf("ReadTimeline: %v", err)
		}
		var sawThinking, sawText bool
		for _, ev := range tl.Events {
			if ev.Type == "assistant" && ev.Message != nil {
				for _, blk := range ev.Message.Content.Blocks {
					if blk.Type == "thinking" && blk.Thinking == "kept thought" {
						sawThinking = true
					}
					if blk.Type == "text" && blk.Text == "kept text" {
						sawText = true
					}
				}
			}
		}
		if !sawThinking || !sawText {
			t.Fatalf("canceled step lost content: thinking=%v text=%v", sawThinking, sawText)
		}
	})

	t.Run("assistant_text_summary_and_search_skip_error_and_invalid", func(t *testing.T) {
		id := "11111111-1111-4111-8111-111111111104"
		path := writeTestTranscript(t, agyDir, id,
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T10:00:00Z","content":"<USER_REQUEST>prompt</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"ERROR","created_at":"2026-12-29T10:00:05Z","model":"gemini-4-pro","content":"baderrneedle"}`,
			`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"INVALID","created_at":"2026-12-29T10:00:06Z","model":"gemini-4-pro","content":"badinvneedle"}`,
			`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"CANCELED","created_at":"2026-12-29T10:00:07Z","model":"gemini-4-pro","content":"goodcancelneedle"}`,
			`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T10:00:08Z","model":"gemini-4-pro","content":"gooddoneneedle"}`,
		)

		txt, err := ReadAssistantText(path)
		if err != nil {
			t.Fatalf("ReadAssistantText: %v", err)
		}
		if txt != "goodcancelneedle\n\ngooddoneneedle" {
			t.Fatalf("ReadAssistantText = %q", txt)
		}

		if _, _, hit := SearchTranscript(context.Background(), path, "baderrneedle"); hit {
			t.Fatal("SearchTranscript matched ERROR step")
		}
		if _, _, hit := SearchTranscript(context.Background(), path, "badinvneedle"); hit {
			t.Fatal("SearchTranscript matched INVALID step")
		}
		if role, matched, hit := SearchTranscript(context.Background(), path, "goodcancelneedle"); !hit || role != "assistant" || matched != "goodcancelneedle" {
			t.Fatalf("SearchTranscript CANCELED = (%q, %q, %v)", role, matched, hit)
		}
		if role, matched, hit := SearchTranscript(context.Background(), path, "gooddoneneedle"); !hit || role != "assistant" || matched != "gooddoneneedle" {
			t.Fatalf("SearchTranscript DONE = (%q, %q, %v)", role, matched, hit)
		}

		onlyErrID := "11111111-1111-4111-8111-111111111105"
		onlyErrPath := writeTestTranscript(t, agyDir, onlyErrID,
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T10:00:00Z","content":"<USER_REQUEST>prompt</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"ERROR","created_at":"2026-12-29T10:00:05Z","model":"gemini-4-pro","content":"discarded"}`,
			`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"INVALID","created_at":"2026-12-29T10:00:06Z","model":"gemini-4-pro","content":"discarded2"}`,
		)
		sum, ok, err := Summarize(agyDir, onlyErrPath)
		if err != nil || !ok {
			t.Fatalf("Summarize(onlyErr) ok=%v err=%v", ok, err)
		}
		if sum.Replied != 0 {
			t.Fatalf("Summarize(onlyErr).Replied = %d, want 0", sum.Replied)
		}
	})

	t.Run("summary_tail_window_skips_error_and_invalid", func(t *testing.T) {
		bigID := "11111111-1111-4111-8111-111111111106"
		bigPath := TranscriptPath(agyDir, bigID)
		if err := os.MkdirAll(filepath.Dir(bigPath), 0o755); err != nil {
			t.Fatal(err)
		}
		padLine, _ := json.Marshal(map[string]any{
			"step_index": 2,
			"source":     "MODEL",
			"type":       "GENERIC",
			"status":     "DONE",
			"created_at": "2026-12-29T10:00:02Z",
			"content":    strings.Repeat("x", summarizeWindowBytes+4096),
		})
		bigLines := []string{
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T10:00:00Z","content":"<USER_REQUEST>prompt</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T10:00:01Z","model":"gemini-4-pro","content":"first"}`,
			string(padLine),
			`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"ERROR","created_at":"2026-12-29T10:00:09Z","model":"gemini-4-pro","content":"errtail"}`,
			`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"INVALID","created_at":"2026-12-29T10:00:10Z","model":"gemini-4-pro","content":"invtail"}`,
		}
		if err := os.WriteFile(bigPath, []byte(strings.Join(bigLines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		bigSum, ok, err := Summarize(agyDir, bigPath)
		if err != nil || !ok {
			t.Fatalf("Summarize(big) ok=%v err=%v", ok, err)
		}
		wantReplied := parseISOMillis("2026-12-29T10:00:01Z")
		if bigSum.Replied != wantReplied {
			t.Fatalf("Summarize(big).Replied = %d, want %d", bigSum.Replied, wantReplied)
		}
	})
}

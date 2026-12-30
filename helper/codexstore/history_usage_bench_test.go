package codexstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildBenchCodexRollout(tb testing.TB, turns int) (string, string) {
	tb.Helper()
	home := tb.TempDir()
	codexDir := Dir(home)
	sid := "019b1234-5678-7abc-def0-999999999999"
	path := filepath.Join(codexDir, "sessions", "2026", "12", "20", "rollout-2026-12-20T10-00-00-"+sid+".jsonl")
	var lines []string
	ord := 1
	lines = append(lines, fmt.Sprintf(
		`{"ordinal":%d,"timestamp":"2026-12-20T10:00:00.000Z","type":"session_meta","payload":{"id":%q,"session_id":%q,"cwd":"/work/repo","timestamp":"2026-12-20T10:00:00.000Z"}}`,
		ord, sid, sid))
	ord++
	var totalIn, totalCached, totalOut, totalReason int64
	for i := 0; i < turns; i++ {
		turnID := fmt.Sprintf("turn-%d", i+1)
		min := i % 60
		lines = append(lines, fmt.Sprintf(
			`{"ordinal":%d,"timestamp":"2026-12-20T10:%02d:01.000Z","type":"turn_context","payload":{"turn_id":%q,"cwd":"/work/repo","model":"gpt-5.4","effort":"high"}}`,
			ord, min, turnID))
		ord++
		lines = append(lines, fmt.Sprintf(
			`{"ordinal":%d,"timestamp":"2026-12-20T10:%02d:02.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"turn %d"}]}}`,
			ord, min, i+1))
		ord++
		lastIn := int64(25000 + i*1000)
		lastCached := int64(22000 + i*900)
		lastOut := int64(300)
		lastReason := int64(80)
		totalIn += lastIn
		totalCached += lastCached
		totalOut += lastOut
		totalReason += lastReason
		lines = append(lines, fmt.Sprintf(
			`{"ordinal":%d,"timestamp":"2026-12-20T10:%02d:03.000Z","type":"event_msg","payload":{"type":"token_count","turn_id":%q,"info":{"model_context_window":272000,"last_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d,"reasoning_output_tokens":%d,"total_tokens":%d},"total_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d,"reasoning_output_tokens":%d,"total_tokens":%d}}}}`,
			ord, min, turnID, lastIn, lastCached, lastOut, lastReason, lastIn+lastOut, totalIn, totalCached, totalOut, totalReason, totalIn+totalOut))
		ord++
		lines = append(lines, fmt.Sprintf(
			`{"ordinal":%d,"timestamp":"2026-12-20T10:%02d:04.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"reply %d"}]}}`,
			ord, min, i+1))
		ord++
		if i%4 == 3 {
			lines = append(lines, fmt.Sprintf(
				`{"ordinal":%d,"timestamp":"2026-12-20T10:%02d:05.000Z","type":"compacted","payload":{"message":"summary %d"}}`,
				ord, min, i+1))
			ord++
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		tb.Fatal(err)
	}
	return codexDir, path
}

// wantCodexSnapshotJSON 锁定改造前 master 基线的完整 usage.Usage 输出快照，确保去掉伪 JSON 通道后读数逐字节等价。
const wantCodexSnapshotJSON = `{"context_tokens":30000,"context_window":272000,"model":"gpt-5.4","turns":[{"turn_id":"turn-1","tokens":{"input":3000,"output":300,"cache_read":22000,"cache_write":0,"total":25300},"thought_tokens":80,"cost_usd":0.017499999999999998,"cost_estimated":true,"model":"gpt-5.4","effort":"high","started_at_ms":1797760803000,"ended_at_ms":1797760803000},{"turn_id":"turn-2","tokens":{"input":3100,"output":300,"cache_read":22900,"cache_write":0,"total":26300},"thought_tokens":80,"cost_usd":0.017975,"cost_estimated":true,"model":"gpt-5.4","effort":"high","started_at_ms":1797760863000,"ended_at_ms":1797760863000},{"turn_id":"turn-3","tokens":{"input":3200,"output":300,"cache_read":23800,"cache_write":0,"total":27300},"thought_tokens":80,"cost_usd":0.01845,"cost_estimated":true,"model":"gpt-5.4","effort":"high","started_at_ms":1797760923000,"ended_at_ms":1797760923000},{"turn_id":"turn-4","tokens":{"input":3300,"output":300,"cache_read":24700,"cache_write":0,"total":28300},"thought_tokens":80,"cost_usd":0.018925,"cost_estimated":true,"model":"gpt-5.4","effort":"high","started_at_ms":1797760983000,"ended_at_ms":1797760983000},{"turn_id":"turn-5","tokens":{"input":3400,"output":300,"cache_read":25600,"cache_write":0,"total":29300},"thought_tokens":80,"cost_usd":0.0194,"cost_estimated":true,"model":"gpt-5.4","effort":"high","started_at_ms":1797761043000,"ended_at_ms":1797761043000,"compacted_before":true},{"turn_id":"turn-6","in_flight":true,"tokens":{"input":3500,"output":300,"cache_read":26500,"cache_write":0,"total":30300},"thought_tokens":80,"cost_usd":0.019875,"cost_estimated":true,"model":"gpt-5.4","effort":"high","started_at_ms":1797761103000,"ended_at_ms":1797761103000}],"compactions":1,"total":{"input":19500,"output":1800,"cache_read":145500,"cache_write":0,"total":166800},"total_thought_tokens":480,"total_cost":0.112125,"cost_estimated":true,"fraction":0.11029412,"level":"normal"}`

func TestCodexHistoryUsageSnapshotLock(t *testing.T) {
	codexDir, path := buildBenchCodexRollout(t, 6)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	tr, _ := tl.ConversationUsage(codexDir)
	snap := tr.Snapshot(nil)
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal usage: %v", err)
	}
	if string(raw) != wantCodexSnapshotJSON {
		t.Fatalf("usage snapshot drifted from master baseline:\ngot:  %s\nwant: %s", string(raw), wantCodexSnapshotJSON)
	}
}

func BenchmarkCodexHistoryTimelineAndUsage(b *testing.B) {
	codexDir, path := buildBenchCodexRollout(b, 20)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tl, err := ReadTimeline(path)
		if err != nil {
			b.Fatal(err)
		}
		tr, _ := tl.ConversationUsage(codexDir)
		_ = tr.Snapshot(nil)
	}
}

func BenchmarkCodexFullUsage(b *testing.B) {
	codexDir, path := buildBenchCodexRollout(b, 20)
	tl, err := ReadTimeline(path)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr := tl.fullUsage(codexDir, nil, nil)
		_ = tr.Snapshot(nil)
	}
}

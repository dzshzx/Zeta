package agystore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/usage"
)

func buildBenchAgyTranscript(tb testing.TB, turns int) (string, string) {
	tb.Helper()
	agyDir := tb.TempDir()
	sid := "12345678-1234-4123-8123-123456789abc"
	var lines []string
	stepIdx := 0
	for i := 0; i < turns; i++ {
		min := i % 60
		lines = append(lines, fmt.Sprintf(
			`{"step_index":%d,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-20T10:%02d:00Z","content":"<USER_REQUEST>turn %d</USER_REQUEST>"}`,
			stepIdx, min, i+1))
		stepIdx++
		callID := fmt.Sprintf("call-%d", i)
		lines = append(lines, fmt.Sprintf(
			`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-20T10:%02d:01Z","model":"gemini-4-neon","effort":"high","thinking":"think %d","input_tokens":%d,"cache_read_tokens":%d,"cache_write_5m_tokens":150,"output_tokens":320,"thought_tokens":90,"tool_calls":[{"id":%q,"name":"read_file","args":{"Path":"\"/tmp/a.go\""}}]}`,
			stepIdx, min, i, 2000+i*100, 40000+i*500, callID))
		stepIdx++
		lines = append(lines, fmt.Sprintf(
			`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-20T10:%02d:02Z","tool_call_id":%q,"content":"ok"}`,
			stepIdx, min, callID))
		stepIdx++
		lines = append(lines, fmt.Sprintf(
			`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-20T10:%02d:03Z","model":"gemini-4-neon","effort":"high","content":"done %d","input_tokens":%d,"cache_read_tokens":%d,"output_tokens":240,"thought_tokens":40}`,
			stepIdx, min, i, 1500+i*50, 45000+i*500))
		stepIdx++
		if i == turns/2 {
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","created_at":"2026-12-20T10:%02d:04Z"}`,
				stepIdx, min))
			stepIdx++
		}
	}
	p := TranscriptPath(agyDir, sid)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		tb.Fatal(err)
	}
	return agyDir, p
}

func replayAgyTimelineUsage(tl *Timeline) usage.Usage {
	tr := usage.New()
	for _, ev := range tl.Events {
		conv.ApplyHistoryEventUsage(tr, ev)
	}
	tr.FinishHistory()
	return tr.Snapshot(nil)
}

// wantAgySnapshotJSON 锁定改造前 master 基线的完整 usage.Usage 输出快照，确保去掉伪 JSON 通道后读数逐字节等价。
const wantAgySnapshotJSON = `{"context_tokens":48390,"model":"gemini-4-neon","turns":[{"turn_id":"step-0","tokens":{"input":3500,"output":560,"cache_read":85000,"cache_write":150,"total":89210},"thought_tokens":130,"cost_usd":0.0322125,"cost_estimated":true,"model":"gemini-4-neon","effort":"high","started_at_ms":1797760801000,"ended_at_ms":1797760803000},{"turn_id":"step-4","tokens":{"input":3650,"output":560,"cache_read":86000,"cache_write":150,"total":90360},"thought_tokens":130,"cost_usd":0.0328125,"cost_estimated":true,"model":"gemini-4-neon","effort":"high","started_at_ms":1797760861000,"ended_at_ms":1797760863000},{"turn_id":"step-8","tokens":{"input":3800,"output":560,"cache_read":87000,"cache_write":150,"total":91510},"thought_tokens":130,"cost_usd":0.0334125,"cost_estimated":true,"model":"gemini-4-neon","effort":"high","started_at_ms":1797760921000,"ended_at_ms":1797760923000},{"turn_id":"step-13","tokens":{"input":3950,"output":560,"cache_read":88000,"cache_write":150,"total":92660},"thought_tokens":130,"cost_usd":0.0340125,"cost_estimated":true,"model":"gemini-4-neon","effort":"high","started_at_ms":1797760981000,"ended_at_ms":1797760983000,"compacted_before":true}],"total":{"input":14900,"output":2240,"cache_read":346000,"cache_write":600,"total":363740},"total_thought_tokens":520,"total_cost":0.13245,"cost_estimated":true,"level":"normal"}`

func TestAgyHistoryUsageSnapshotLock(t *testing.T) {
	_, path := buildBenchAgyTranscript(t, 4)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	snap := replayAgyTimelineUsage(tl)
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal usage: %v", err)
	}
	if string(raw) != wantAgySnapshotJSON {
		t.Fatalf("usage snapshot drifted from master baseline:\ngot:  %s\nwant: %s", string(raw), wantAgySnapshotJSON)
	}
}

func BenchmarkAgyHistoryTimelineAndUsage(b *testing.B) {
	_, path := buildBenchAgyTranscript(b, 20)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tl, err := ReadTimeline(path)
		if err != nil {
			b.Fatal(err)
		}
		_ = replayAgyTimelineUsage(tl)
	}
}

func BenchmarkAgyHistoryUsageReplayOnly(b *testing.B) {
	_, path := buildBenchAgyTranscript(b, 20)
	tl, err := ReadTimeline(path)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = replayAgyTimelineUsage(tl)
	}
}

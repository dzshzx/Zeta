package codexstore

import (
	"strings"
	"testing"
)

func TestCodexCompactionPlaintextVsEncryptedAndTokenCount(t *testing.T) {
	dir := Dir(t.TempDir())
	encrypted := "gAAAAABp" + strings.Repeat("AbCdEf0123456789", 12)
	opaque := strings.Repeat("Z9xY8wV7uT6sR5qP", 10)
	path := rollout(t, dir, testSID1, 0,
		[2]string{"session_meta", `{"id":"` + testSID1 + `"}`},
		[2]string{"response_item", `{"type":"message","role":"user","content":"第一个问题"}`},
		[2]string{"event_msg", `{"type":"token_count","info":{"last_token_usage":{"input_tokens":42000,"output_tokens":3000}}}`},
		[2]string{"compacted", `{"message":"## Summary\nKept key architecture decisions."}`},
		[2]string{"response_item", `{"type":"message","role":"user","content":"第二个问题"}`},
		[2]string{"event_msg", `{"type":"token_count","info":{"last_token_usage":{"input_tokens":80000,"output_tokens":5000}}}`},
		[2]string{"compacted", `{"message":"` + encrypted + `"}`},
		[2]string{"compacted", `{"message":"` + opaque + `"}`},
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	var boundaries []int
	for i, ev := range tl.Events {
		if ev.Type == "system" && ev.Subtype == "compact_boundary" {
			boundaries = append(boundaries, i)
		}
	}
	if len(boundaries) != 3 {
		t.Fatalf("expected 3 compact boundaries, got %d", len(boundaries))
	}
	c1 := tl.Events[boundaries[0]].Compaction
	if c1 == nil || !c1.HasSummary || c1.CoveredTurns != 1 || c1.PreTokens == nil || *c1.PreTokens != 45000 {
		t.Fatalf("boundary #1 unexpected: %+v", c1)
	}
	sum1, ok, trunc, err := ReadCompactionSummary(path, c1.Anchor, 64<<10)
	if err != nil || !ok || trunc || !strings.Contains(sum1, "Kept key architecture decisions.") {
		t.Fatalf("ReadCompactionSummary #1 = (%q, %v, %v, %v)", sum1, ok, trunc, err)
	}

	c2 := tl.Events[boundaries[1]].Compaction
	if c2 == nil || c2.HasSummary || c2.PreTokens == nil || *c2.PreTokens != 85000 {
		t.Fatalf("boundary #2 (encrypted) unexpected: %+v", c2)
	}
	if sum, ok, _, err := ReadCompactionSummary(path, c2.Anchor, 64<<10); err != nil || ok || sum != "" {
		t.Fatalf("encrypted compaction must not be readable: (%q, %v, %v)", sum, ok, err)
	}

	c3 := tl.Events[boundaries[2]].Compaction
	if c3 == nil || c3.HasSummary {
		t.Fatalf("boundary #3 (opaque blob) should filter summary: %+v", c3)
	}
	if sum, ok, _, err := ReadCompactionSummary(path, c3.Anchor, 64<<10); err != nil || ok || sum != "" {
		t.Fatalf("opaque blob must not be readable: (%q, %v, %v)", sum, ok, err)
	}
}

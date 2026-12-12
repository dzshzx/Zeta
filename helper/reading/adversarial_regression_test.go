package reading

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAdversarial_LegacyStatePathFallbackForFirstSlot(t *testing.T) {
	dir := t.TempDir()
	const resets = 1_790_442_000
	legacy := filepath.Join(dir, "rate-limits.state")
	if err := os.WriteFile(legacy, []byte(`{"ts":100,"window":"seven_day","used_percentage":50,"resets_at":1790442000}`), 0o644); err != nil {
		t.Fatal(err)
	}

	written, err := Append(dir, Entry{
		Tool:          ToolClaude,
		Account:       "claude-a",
		LimitID:       Window,
		WindowMinutes: WeeklyMinutes,
		Used:          50,
		ResetsAt:      resets,
		Step:          1,
	}, time.Unix(200, 0))
	if err != nil {
		t.Fatalf("Append(claude-a): %v", err)
	}
	if written {
		t.Fatalf("claude-a 应回退读取历史 rate-limits.state 去重，不应重复写入")
	}
}

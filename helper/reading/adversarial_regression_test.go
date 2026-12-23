package reading

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

func TestAdversarial_IgnoresLegacyUnscopedStateFile(t *testing.T) {
	dir := t.TempDir()
	const resets = 1_790_442_000
	legacy := filepath.Join(dir, "rate-limits.state")
	if err := os.WriteFile(legacy, []byte(`{"ts":100,"window":"seven_day","used_percentage":50,"resets_at":1790442000}`), 0o644); err != nil {
		t.Fatal(err)
	}

	written, err := Append(dir, Entry{
		Tool:          acctlog.ToolAgy,
		Account:       "agy-a",
		LimitID:       "gemini",
		WindowMinutes: WeeklyMinutes,
		Used:          50,
		ResetsAt:      resets,
		Step:          0,
	}, time.Unix(200, 0))
	if err != nil {
		t.Fatalf("Append(agy-a): %v", err)
	}
	if !written {
		t.Fatalf("agy-a 不应受遗留无工具前缀 rate-limits.state 影响，首次写入应成功")
	}
}

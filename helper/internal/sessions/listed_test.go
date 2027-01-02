package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/harness"
)

// Codex 的子代理会话和主会话存在一起：它们不列出，也不占列表的名额，搜索不找它们。
func TestSubagentRecordsTakeNoListSlots(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()
	now := time.Now()
	write := func(n int, source, text string, age time.Duration) string {
		id := fmt.Sprintf("019b1234-5678-7abc-def0-%012d", n)
		p := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "12", "rollout-2026-12-12T10-00-00-"+id+".jsonl")
		writeLinesForTest(t, p,
			`{"timestamp":"2026-12-12T02:00:00Z","type":"session_meta","payload":{"id":"`+id+`","cwd":"/r","history_mode":"paginated","source":`+source+`}}`,
			`{"timestamp":"2026-12-12T02:00:01Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u","content":[{"type":"text","text":"`+text+`"}]}}}`)
		_ = os.Chtimes(p, now.Add(-age), now.Add(-age))
		return id
	}
	for i := range harness.ListLimit {
		write(i+1, `{"subagent":{"thread_spawn":{"parent_thread_id":"x"}}}`, "关键词", time.Duration(i)*time.Second)
	}
	mainID := write(900, `"cli"`, "主会话的关键词", time.Hour)

	items := (&SessionWatch{e: e}).snapshotWith(nil)
	if len(items) != 1 || items[0]["id"] != mainID {
		t.Fatalf("列表里有 %d 个，应只有主会话", len(items))
	}
	var found []string
	done, err := SearchSessions(t.Context(), e, NewSummaryCache(), "关键词", "zh", func(m SearchMatch) { found = append(found, m.ID) })
	if err != nil || len(found) != 1 || found[0] != mainID || !done.Complete {
		t.Errorf("搜到 %v（%+v，%v），应只有主会话", found, done, err)
	}
}

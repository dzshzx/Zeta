package sessions

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func codexRolloutPath(e *harness.Env, id string) string {
	return e.Home + "/.codex/sessions/2026/12/01/rollout-2026-12-01T08-00-00-" + id + ".jsonl"
}

func TestThreadOrderOwners(t *testing.T) {
	var p position
	for _, step := range []struct {
		owner      string
		at         int64
		user, bump bool
	}{
		{"1/1", 1, true, false}, {"1/1", 2, false, false}, {"1/1", 3, true, false}, {"1/1", 4, false, false},
		{"", 4, false, false}, {"2/2", 4, false, false}, {"2/2", 5, true, true}, {"2/2", 6, false, false},
		{"2/3", 7, true, true}, {"", 8, false, false}, {"", 9, false, true}, {"", 9, false, false},
	} {
		if got := p.observe(step.owner, sessionproto.ThreadEvent{At: step.at, User: step.user}); got != step.bump {
			t.Fatalf("步骤 %+v，上浮 %t", step, got)
		}
	}
}

func TestFirstReplyKeepsManualPosition(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	const id = "11111111-0000-0000-0000-000000000001"
	path := codexRolloutPath(e, id)
	input := `{"timestamp":"2026-12-01T08:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"第一句"}}`
	reply := `{"timestamp":"2026-12-01T08:01:00Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"已完成"}}`
	writeLinesForTest(t, path, input)
	(&SessionWatch{e: e}).snapshotWith(nil)
	rev, err := OrderSession(e, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	writeLinesForTest(t, path, input, reply)
	if got := (&SessionWatch{e: e}).snapshotWith(nil)[0]; got["rank"] != float64(0) || got["rank_rev"] != rev {
		t.Fatal("首次回答冲掉了手动位置", got)
	}
}

func TestThreadOrderNativeRecords(t *testing.T) {
	const id = "019b1234-5678-7abc-def0-000000000001"
	for _, tc := range []struct{ name, initial, skip, input, reply string }{
		{"agy",
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-10T01:00:01Z","content":"开头"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T01:00:02Z","content":"进度","tool_calls":[{}]}`,
			`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-10T01:00:03Z","content":"<USER_REQUEST>再聊</USER_REQUEST>"}`,
			`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T01:00:04Z","content":"完成"}`},
		{"codex",
			`{"timestamp":"2026-12-10T01:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"开头"}}`,
			`{"timestamp":"2026-12-10T01:00:02Z","type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"进度"}}`,
			`{"timestamp":"2026-12-10T01:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u","content":[{"type":"text","text":"再聊"}]}}}`,
			`{"timestamp":"2026-12-10T01:00:04Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"完成"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := harness.NewEnvAt(t.TempDir(), "zeta")
			path := agystore.TranscriptPath(e.Agy, id)
			if tc.name == "codex" {
				path = e.Home + "/.codex/sessions/2026/12/10/rollout-2026-12-10T01-00-00-" + id + ".jsonl"
			}
			lines := []string{tc.initial}
			check := func(want uint64) {
				t.Helper()
				writeLinesForTest(t, path, lines...)
				rows := (&SessionWatch{e: e}).snapshotWith(nil)
				if len(rows) != 1 || rows[0]["rank_rev"] != want {
					t.Fatalf("记录 %v，列表 %v，期望版本 %d", lines, rows, want)
				}
			}
			check(1)
			lines = append(lines, tc.skip)
			check(1)
			lines = append(lines, tc.input)
			check(2)
			lines = append(lines, tc.reply)
			check(2)
			lines = append(lines, strings.Replace(tc.reply, "01:00:04", "01:00:05", 1))
			check(3)
		})
	}
}

func TestWatchBumpAcrossWindow(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	id := func(i int) string { return fmt.Sprintf("11111111-2222-4444-8888-%012d", i) }
	file := func(i int) string { return codexRolloutPath(e, id(i)) }
	user := func(sec int) string {
		return fmt.Sprintf(`{"timestamp":"%s","type":"event_msg","payload":{"type":"user_message","message":"实际输入"}}`, time.Unix(1700000000+int64(sec), 0).UTC().Format(time.RFC3339))
	}
	for i := 0; i <= ListLimit; i++ {
		writeLinesForTest(t, file(i), user(i))
	}
	var pushes []fsutil.Obj
	w := &SessionWatch{e: e, send: func(v any) error { pushes = append(pushes, v.(fsutil.Obj)); return nil }}
	publish := func() {
		t.Helper()
		if err := w.publish(len(pushes) == 0); err != nil {
			t.Fatal(err)
		}
	}
	publish()
	if len(pushes[0]["upsert"].([]fsutil.Obj)) != ListLimit || slices.Contains(ListedFiles(e), file(0)) {
		t.Fatalf("截断没有按位置选取")
	}
	now := time.Now().Add(time.Hour)
	if err := os.Chtimes(file(0), now, now); err != nil {
		t.Fatal(err)
	}
	publish()
	if len(pushes) != 1 {
		t.Fatal("仅修改文件时间不应进入列表")
	}
	writeLinesForTest(t, file(0), user(0), user(200))
	if err := os.Chtimes(file(0), time.Unix(0, 0), time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	publish()
	if len(pushes) != 2 {
		t.Fatalf("推送次数 %d", len(pushes))
	}
	up := pushes[1]["upsert"].([]fsutil.Obj)
	if len(up) != 1 || up[0]["id"] != id(0) || !slices.Equal(pushes[1]["remove"].([]string), []string{id(1)}) {
		t.Fatalf("进出窗口没有一起推送 %v", pushes[1])
	}
	if _, err := OrderSession(e, id(1), float64(1800000000000)); err != nil {
		t.Fatal(err)
	}
	if got := ListedFiles(e); got[0] != file(1) {
		t.Fatalf("窗口未采用手动位置：%v", got[0])
	}
}

func TestPinAndManualMoveConsumePendingResume(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	const id = "11111111-0000-0000-0000-000000000001"
	path := codexRolloutPath(e, id)
	lines := []string{`{"timestamp":"2026-12-01T08:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"第一句"}}`}
	writeLinesForTest(t, path, lines...)
	if err := PinSessions(e, []string{id}, true); err != nil {
		t.Fatal(err)
	}
	first := (&SessionWatch{e: e}).snapshotWith(nil)[0]
	lines = append(lines, `{"timestamp":"2026-12-01T09:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"置顶期间续聊"}}`)
	writeLinesForTest(t, path, lines...)
	if got := (&SessionWatch{e: e}).snapshotWith(nil)[0]; got["rank"] != first["rank"] || got["rank_rev"] != first["rank_rev"] {
		t.Fatal("置顶续聊改变位置", got)
	}
	if err := PinSessions(e, []string{id}, false); err != nil {
		t.Fatal(err)
	}
	if got := (&SessionWatch{e: e}).snapshotWith(nil)[0]; got["rank"] != first["rank"] {
		t.Fatal("取消置顶补发了旧的上浮", got)
	}
	lines = append(lines, `{"timestamp":"2026-12-01T10:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"拖拽前续聊"}}`)
	writeLinesForTest(t, path, lines...)
	if _, err := OrderSession(e, id, 0); err != nil {
		t.Fatal(err)
	}
	if got := (&SessionWatch{e: e}).snapshotWith(nil)[0]; got["rank"] != float64(0) {
		t.Fatal("迟到扫描冲掉手动位置", got)
	}
	lines = append(lines, `{"timestamp":"2026-12-01T11:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"重新开始"}}`, `{"timestamp":"2026-12-01T11:00:01Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"已完成"}}`)
	writeLinesForTest(t, path, lines...)
	if got := (&SessionWatch{e: e}).snapshotWith(nil)[0]; got["rank"] != float64(time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC).UnixMilli()) {
		t.Fatal("一次扫描读到发送和回答应只按首次发送上浮", got)
	}
}

func TestWatchKeepsMetadataOnlyProgressInMemory(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	const id = "11111111-0000-0000-0000-000000000001"
	path := codexRolloutPath(e, id)
	first := `{"timestamp":"2026-12-01T08:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"第一句"}}`
	writeLinesForTest(t, path, first)
	w := &SessionWatch{e: e}
	w.snapshotWith(nil)
	before := fsutil.ReadText(e.Order)
	old := w.positions[id]
	writeLinesForTest(t, path, first, `{"timestamp":"2026-12-01T08:00:02Z","type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"进度"}}`)
	if err := codexstore.Rename(codexstore.Dir(e.Home), id, "改名"); err != nil {
		t.Fatal(err)
	}
	rows := w.snapshotWith(nil)
	if len(rows) != 1 || rows[0]["title"] != "改名" || w.positions[id].Size <= old.Size {
		t.Fatalf("没有读取新标题和进度：%v", rows)
	}
	if after := fsutil.ReadText(e.Order); before == "" || after != before {
		t.Fatalf("只改标题不应写位置：%s → %s", before, after)
	}
	if got := (&SessionWatch{e: e}).snapshotWith(nil); len(got) != 1 || got[0]["rank_rev"] != old.Rev {
		t.Fatalf("新订阅重复上浮：%v", got)
	}
}

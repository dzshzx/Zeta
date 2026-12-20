package sessions

import (
	"strconv"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestPageEndFollowsAnchorPushedBack(t *testing.T) {
	owners := []string{"a", "b", "new", "c"}
	for _, tc := range []struct {
		end    int
		anchor string
		want   int
	}{{2, "b", 2}, {3, "c", 4}, {3, "a", 0}, {2, "gone", 0}, {5, "c", 0}, {0, "", 0}, {2, "", 2}} {
		if got := pageEnd(owners, tc.end, tc.anchor); got != tc.want {
			t.Errorf("pageEnd(%d, %q) = %d，应为 %d", tc.end, tc.anchor, got, tc.want)
		}
	}
}

func TestPageStartSplitsFewestCalls(t *testing.T) {
	ev := func(typ string, b transcript.Block) conv.HistoryEvent {
		return conv.HistoryEvent{Type: typ, Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{b}}}}
	}
	events := []conv.HistoryEvent{ev("assistant", transcript.Block{Type: "tool_use", ID: "long"})}
	for i := range 60 {
		id := strconv.Itoa(i)
		events = append(events, ev("assistant", transcript.Block{Type: "tool_use", ID: id}), ev("user", transcript.Block{Type: "tool_result", ToolUseID: id}))
	}
	events = append(events, ev("user", transcript.Block{Type: "tool_result", ToolUseID: "long"}))
	for _, size := range []int{40, 41} {
		at := PageStart(PageStarts(events), len(events), size)
		if events[at].Type != "assistant" {
			t.Errorf("每页 %d 条时从第 %d 条切，把调用和结果分开了", size, at)
		}
	}
}

func TestEarlierPagePagingWithAgyHistory(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	const id = "77777777-0000-0000-0001-000000000001"
	path := agystore.TranscriptPath(e.Agy, id)
	writeLinesForTest(t, path,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-01T08:00:00Z","content":"第一问"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-01T08:00:01Z","content":"第一答"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-01T08:00:02Z","content":"第二问"}`)
	res, err := ReadHistory(e, conv.HistoryRequest{File: path, Paging: true, End: 2, Rest: true})
	if err != nil || len(res.Events) != 2 {
		t.Fatalf("读取前页得到 %d 条事件，错误 %v", len(res.Events), err)
	}
}

func TestHistoryRestoresFirstPromptWithoutList(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	const id = "77777777-0000-0000-0001-000000000001"
	path := agystore.TranscriptPath(e.Agy, id)
	writeLinesForTest(t, path,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-01T08:00:00Z","content":"<USER_REQUEST>\n整理数据\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-01T08:00:01Z","content":"是的"}`)
	res, err := ReadHistory(e, conv.HistoryRequest{File: path, NeedTitle: true})
	if err != nil || res.Title != "" || res.Preview != "整理数据" {
		t.Fatalf("标题 %q，预览 %q，错误 %v", res.Title, res.Preview, err)
	}
}

func TestHistoryChecksEncodedConversationLinks(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	const id = "77777777-0000-0000-0001-000000000001"
	file := agystore.TranscriptPath(e.Agy, id)
	writeLinesForTest(t, file,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-01T08:00:00Z","content":"[会话](conversation&#58;//`+id+`)"}`)
	res, err := ReadHistory(e, conv.HistoryRequest{File: file, Cwd: "/w"})
	if err != nil || !res.SessionExists[id] {
		t.Fatalf("未找到引用的会话：%v，%v", res.SessionExists, err)
	}
}

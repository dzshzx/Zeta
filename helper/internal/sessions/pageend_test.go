package sessions

import (
	"strconv"
	"testing"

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

func TestEarlierPageIncludesLaterMCPResult(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	path := e.Root + "/-w/77777777-0000-0000-0001-000000000001.jsonl"
	writeLinesForTest(t, path,
		`{"type":"assistant","uuid":"a","message":{"role":"assistant","id":"msg","content":[{"type":"tool_use","id":"tool","name":"mcp__probe__large","input":{}}]}}`,
		`{"type":"user","uuid":"b","parentUuid":"a","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool","content":"MCP tool \"probe/large\" was moved to the background as task k1"}]}}`,
		`{"type":"user","uuid":"c","parentUuid":"b","turnOrigin":"task_notification","message":{"role":"user","content":"<task-notification><task-id>k1</task-id><status>completed</status><summary>MCP task k1</summary><result>完成</result></task-notification>"}}`)
	res, err := ReadHistory(e, conv.HistoryRequest{File: path, Paging: true, End: 2, Rest: true})
	if err != nil || len(res.Events) != 2 || len(res.LaterMCPNotices) != 1 {
		t.Fatalf("读取前页得到 %d 条事件和 %d 条通知，错误 %v", len(res.Events), len(res.LaterMCPNotices), err)
	}
}

func TestHistoryRestoresFirstPromptWithoutList(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	path := e.Root + "/-w/77777777-0000-0000-0001-000000000001.jsonl"
	writeLinesForTest(t, path, `{"type":"user","uuid":"a","message":{"role":"user","content":"<command-name>/skill</command-name><command-args>整理数据</command-args>"}}`,
		`{"type":"user","uuid":"b","parentUuid":"a","message":{"role":"user","content":"是的"}}`)
	res, err := ReadHistory(e, conv.HistoryRequest{File: path, NeedTitle: true})
	if err != nil || res.Title != "" || res.Preview != "/skill 整理数据" {
		t.Fatalf("标题 %q，预览 %q，错误 %v", res.Title, res.Preview, err)
	}
}

func TestHistoryChecksEncodedConversationLinks(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	const id = "77777777-0000-0000-0001-000000000001"
	file := e.Root + "/-w/" + id + ".jsonl"
	writeLinesForTest(t, file, `{"type":"assistant","uuid":"a","message":{"id":"m1","content":[{"type":"text","text":"[会话](conversation&#58;//`+id+`)"}]}}`)
	res, err := ReadHistory(e, conv.HistoryRequest{File: file, Cwd: "/w"})
	if err != nil || !res.SessionExists[id] {
		t.Fatalf("未找到引用的会话：%v，%v", res.SessionExists, err)
	}
}

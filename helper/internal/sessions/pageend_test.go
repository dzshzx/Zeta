package sessions

import (
	"strconv"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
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

// 一个跑得久的调用跨着整段时，仍不从相邻的调用和结果中间切。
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

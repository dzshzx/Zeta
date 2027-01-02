package chat

import (
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

func TestHasLastTurnChanges(t *testing.T) {
	step := func(id, file string) items.Step {
		return items.Step{ID: id, Kind: items.Tool, Status: items.ToolSuccess, Diff: &items.Diff{Path: file, Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Context}, {Kind: items.Added}, {Kind: items.Removed}}}}}}
	}
	failed, running := step("skip", "failed"), step("skip", "pending")
	failed.Status, running.Status = items.ToolFailed, items.ToolRunning
	list := []items.Item{
		{Kind: items.Work, Steps: []items.Step{step("old", "before")}},
		{Kind: items.User, ID: "start"},
		{Kind: items.Work, Steps: []items.Step{step("a", "z"), failed, step("b", "a")}},
		{Kind: items.Answer, Text: "第一步完成"},
		{Kind: items.Work, Steps: []items.Step{running, {Kind: items.Tool, Status: items.ToolSuccess, ID: "c", DetailVer: "v2", Path: "z", Diff: &items.Diff{Deferred: true, Added: 4, Removed: 2}}}},
	}
	if !HasLastTurnChanges(list) || HasLastTurnChanges(append(list, items.Item{Kind: items.User})) {
		t.Fatal("聊天入口应只看最近一轮")
	}
}

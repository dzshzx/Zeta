package chat

import (
	"github.com/dzshzx/Zeta/helper/coreapi"
	"slices"
	"testing"
)

func TestCrewRecordsFollowHistoryAndPreserveOtherSteps(t *testing.T) {
	c := &Conversation{}
	c.applyItems([]byte(`{"full":true,"items":[{"kind":"work","id":"b","steps":[{"id":"a","swarm":true},{"id":"read"},{"id":"b","swarm":true}]},{"kind":"work","id":"c","steps":[{"id":"w1"},{"id":"w2"}]}]}`))
	if len(c.ReadSince(0, 0, true).CrewRecords) != 0 {
		t.Fatal("没有队伍时不隐藏步骤")
	}
	c.state.Swarm = &coreapi.SwarmState{Members: []coreapi.SwarmMember{{Name: "a"}}}
	c.revs.Swarm++
	c.state.AgentTree = &coreapi.AgentTreeState{Workflows: []coreapi.WorkflowRunSummary{{ID: "2", ToolUseID: "w2"}, {ID: "1", ToolUseID: "w1"}}}
	c.revs.AgentTree++
	first := c.ReadSince(0, 0, true).CrewRecords
	if !first["b"].Swarm || !slices.Equal(first["c"].Workflows, []string{"1", "2"}) {
		t.Fatal(first)
	}
	if got := first["b"].Visible(c.items[0]); len(got.Steps) != 1 || got.Steps[0].ID != "read" || len(c.items[0].Steps) != 3 {
		t.Fatal(got)
	}
	c.applyItems([]byte(`{"at":0,"items":[{"kind":"work","id":"early","steps":[{"id":"start","swarm":true}]}]}`))
	next := c.ReadSince(1, 0, false).CrewRecords
	if !next["early"].Swarm || next["b"].Swarm || !first["b"].Swarm || len(next["early"].Visible(c.items[0]).Steps) != 0 {
		t.Fatal(next)
	}
}

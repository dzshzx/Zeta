package chat

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

func TestSubagentOperationsAreScoped(t *testing.T) {
	s := State{Session: "root", Process: true, AgentControl: sessionproto.SubagentControlThread,
		AgentTree: &coreapi.AgentTreeState{Roots: []coreapi.AgentTreeRootSummary{
			{ID: "done", Status: "completed"}, {ID: "live", Status: "running"}, {ID: "sw", Swarm: true, Status: "running"},
		}},
		Tasks: []tasks.Task{{ID: "live", Kind: tasks.KindAgent, State: tasks.StateRunning}, {ID: "sw", Kind: tasks.KindAgent, State: tasks.StateRunning}, {ID: "other", Kind: tasks.KindAgent, State: tasks.StateRunning}, {ID: "cmd", Kind: tasks.KindCommand, State: tasks.StateRunning}},
	}
	if got := s.SubagentCandidates(); !slices.Equal(got, []string{"live", "done", "other"}) {
		t.Fatalf("候选 %v", got)
	}
	ids := s.StoppableSubagents()
	if !slices.Equal(ids, []string{"live", "other"}) {
		t.Fatalf("可停止 %v", ids)
	}
	s.AgentControl = sessionproto.SubagentControlTask
	if s.CanQuerySubagents() || len(s.SubagentCandidates()) != 0 || len(s.StoppableSubagents()) != 2 {
		t.Fatal("仅停止能力有误")
	}
	s.Process = false
	if len(s.StoppableSubagents()) > 0 {
		t.Fatal("断开后还能停止")
	}
	link, _, conv, _ := opened(t)
	link.results["conv.subagent_control"] = `{"can_send":true,"can_stop":true,"model":"demo","effort":"high"}`
	ctx := context.Background()
	if controls, err := conv.SubagentControls(ctx, "live"); err != nil || !controls.CanSend || !controls.CanStop || controls.Model != "demo" || controls.Effort != "high" {
		t.Fatalf("能力 %v，错误 %v", controls, err)
	}
	if err := conv.SendSubagent(ctx, "live", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := conv.StopSubagents(ctx, append(ids, "other")); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 4 || !strings.Contains(calls[1].params, `"operation":"send"`) || !strings.Contains(calls[3].params, `"subagent_id":"other"`) {
		t.Fatalf("请求 %v", calls)
	}
	for _, c := range calls {
		if c.method != "conv.subagent_control" {
			t.Errorf("不应调用 %s", c.method)
		}
	}
}

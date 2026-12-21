package chat

import (
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func crewState() State {
	return State{Process: true, Session: "s",
		Swarm: &coreapi.SwarmState{Title: "耗电治理", WorkingCount: 1, Members: []coreapi.SwarmMember{
			{Name: "coordinator", Role: "coordinator", Kind: sessionproto.SwarmKindCoordinator, Status: "waiting", ConversationID: "s"},
			{Name: "a-monitor", Role: "monitor", Kind: sessionproto.SwarmKindMonitor, Status: "waiting", ConversationID: "c0"},
			{Name: "bg-power", Role: "worker", Kind: sessionproto.SwarmKindBuild, Identity: "后台耗电作者", Status: "working", ConversationID: "c1"},
			{Name: "old", Role: "worker", Status: "killed", ConversationID: "c2"},
			{Name: "verifier", Role: "worker", Status: "waiting", ConversationID: "c3", AlertKind: "quota"},
		}},
		AgentTree: &coreapi.AgentTreeState{Roots: []coreapi.AgentTreeRootSummary{{ID: "c1", Swarm: true, Status: sessionproto.AgentNodeRunning, Activity: "运行\ngo test"}}},
	}
}

func TestSwarmCrew(t *testing.T) {
	s := crewState()
	s.AgentTree.Roots = append(s.AgentTree.Roots, coreapi.AgentTreeRootSummary{ID: "c1", Activity: "重复记录"})
	want := &SwarmCrew{Title: "耗电治理", Live: true, Record: "进行中", Members: []SwarmCrewMember{
		{Name: "coordinator", Identity: "协调者", Kind: "coordinator"},
		{Name: "bg-power", Identity: "后台耗电作者", Kind: "build", ID: "c1", Working: true, Activity: "运行 go test"},
		{Name: "verifier", Kind: "member", ID: "c3", Alert: "额度用完", AlertSeverity: SwarmAlertSeverityWarning},
		{Name: "a-monitor", Identity: "巡检员", Kind: "monitor", ID: "c0"},
	}}
	if got := s.SwarmCrew("zh-Hans"); !reflect.DeepEqual(got, want) {
		t.Errorf("队伍\n%+v\n要\n%+v", got, want)
	}
	s.Swarm.Members[2].AlertKind = "stuck"
	if m := s.SwarmCrew("zh-Hans").Members[1]; !m.Working || m.Alert != "无进展" || m.AlertSeverity != SwarmAlertSeverityStuck {
		t.Errorf("卡住的成员：%+v", m)
	}
	if bg := s.BackgroundStatus(false); bg.Kind != BackgroundKindSwarm || bg.Running != 1 || bg.Rest != 0 {
		t.Errorf("后台状态：%+v", bg)
	}
	s.Process = false
	if got := s.SwarmCrew("zh-Hans"); got.Live || got.Members[1].Working || got.Record != "3 个成员" {
		t.Errorf("进程没了：%+v", got)
	}
	s = crewState()
	for i := range s.Swarm.Members[2:] {
		s.Swarm.Members[2+i].Status = "killed"
	}
	if got := s.SwarmCrew("zh-Hans"); got.Live {
		t.Error("只剩协调者和巡检，队伍就散了")
	}
	if (State{}).SwarmCrew("zh-Hans") != nil {
		t.Error("没有协同队伍")
	}
}

func TestSwarmLineup(t *testing.T) {
	b := SwarmBoardFromState(crewState().Swarm)
	if len(b.Alerts) != 1 || b.Alerts[0].Kind != "quota" || b.Alerts[0].Member != "verifier" {
		t.Fatalf("回退看板应保留归并后的 Alerts：%+v", b.Alerts)
	}
	if got := b.Subtitle("zh-Hans"); got != "1 工作中 · 2 等待 · 1 额度用完 · 1 已终止" {
		t.Errorf("看板还没推来时也要数出告警：%q", got)
	}
	b.Plan = &coreapi.SwarmPlan{Goal: &coreapi.SwarmPlanGoal{Title: "短", Line: "降后台唤醒"}, Tasks: map[string]string{"BG-Power ": "收窄唤醒锁", "old": "旧的"},
		Threads: []coreapi.SwarmPlanThread{{Title: "空的", Tasks: []string{"没有这个人"}}, {Title: "后台", Tasks: []string{"Bg-Power"}}, {Title: "重复", Tasks: []string{" bg-power "}}}}
	shape := func(l SwarmLineup) (out []string) {
		for _, g := range l.Groups {
			line := g.Title + ":"
			for _, m := range g.Members {
				line += " " + m.Name
			}
			out = append(out, line)
		}
		return out
	}
	l := b.Lineup("zh-Hans")
	if want := []string{"后台: bg-power", "其他成员: verifier a-monitor", "已结束 · 1: old"}; !reflect.DeepEqual(shape(l), want) {
		t.Errorf("分组 %q，要 %q", shape(l), want)
	}
	if l.Coordinator == nil || l.Coordinator.Name != "coordinator" || l.Assigned != "已交办 3 个成员" || l.Goal != "降后台唤醒" || l.Groups[0].Members[0].Task != "收窄唤醒锁" || !l.Groups[2].Collapsed {
		t.Errorf("总览：%+v", l)
	}
	b.Plan = nil
	if want := []string{": bg-power verifier a-monitor", "已结束 · 1: old"}; !reflect.DeepEqual(shape(b.Lineup("zh-Hans")), want) {
		t.Errorf("没有计划就是一份名单：%q", shape(b.Lineup("zh-Hans")))
	}
}

func TestSwarmCrewAndLineupActivityMsgEnglish(t *testing.T) {
	prepMsg := locales.M("subagentPreparingOutput")
	s := State{
		Process: true,
		Session: "s",
		Swarm: &coreapi.SwarmState{
			Title:        "test",
			WorkingCount: 1,
			Members: []coreapi.SwarmMember{
				{Name: "w1", Role: "worker", Status: "working", ConversationID: "c1"},
			},
		},
		AgentTree: &coreapi.AgentTreeState{
			Roots: []coreapi.AgentTreeRootSummary{
				{ID: "c1", Swarm: true, Status: sessionproto.AgentNodeRunning, Activity: prepMsg.String(), ActivityMsg: &prepMsg},
			},
		},
	}
	crew := s.SwarmCrew("en")
	if crew == nil || len(crew.Members) != 1 || crew.Members[0].Activity != "Preparing output" {
		t.Fatalf("SwarmCrew(en) should render Preparing output, got %+v", crew)
	}
	board := SwarmBoard{
		Members: []SwarmBoardMember{
			{SwarmBoardMember: coreapi.SwarmBoardMember{Name: "w1", Role: "worker", Status: "working", ConversationID: "c1", Activity: prepMsg.String(), ActivityMsg: &prepMsg}},
		},
	}
	lineup := board.Lineup("en")
	if len(lineup.Groups) != 1 || len(lineup.Groups[0].Members) != 1 || lineup.Groups[0].Members[0].Activity != "Preparing output" {
		t.Fatalf("SwarmBoard.Lineup(en) should render Preparing output, got %+v", lineup)
	}
}

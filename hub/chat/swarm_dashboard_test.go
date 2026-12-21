package chat

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

func TestBuildSwarmDashboardProjectsProgressBlocksChannelsAndMetadata(t *testing.T) {
	board := SwarmBoard{
		Loaded:       true,
		ID:           "sw-1",
		Title:        "Dashboard Swarm",
		Backend:      "local",
		Head:         12,
		Total:        3,
		WorkingCount: 1,
		AlertCount:   2,
		Plan: &coreapi.SwarmPlan{
			Goal:  &coreapi.SwarmPlanGoal{Title: "Ship v2", Line: "Complete dashboard"},
			Tasks: map[string]string{"alpha": "Build API", "beta": "Write UI"},
			Threads: []coreapi.SwarmPlanThread{
				{ID: "t1", Title: "Core", Goal: "Main path", Tasks: []string{"alpha", "beta"}},
			},
		},
		Channels: []coreapi.SwarmChannel{
			{Name: "main", Topic: "general"},
			{Name: "design", Topic: "old mockups", Archived: true},
		},
		Members: []SwarmBoardMember{
			{
				SwarmBoardMember: coreapi.SwarmBoardMember{
					Name:           "coordinator",
					Role:           "coordinator",
					Kind:           "coordinator",
					Model:          "gemini-pro",
					Status:         "waiting",
					Channels:       []string{"main"},
					Posts:          4,
					ConversationID: "conv-coord",
				},
			},
			{
				SwarmBoardMember: coreapi.SwarmBoardMember{
					Name:           "alpha",
					Role:           "worker",
					Model:          "gemini-neon",
					Status:         "working",
					WorkspaceMode:  "share",
					Workspace:      "/work/alpha",
					Channels:       []string{"main", "design"},
					Posts:          6,
					Steps:          12,
					ConversationID: "conv-alpha",
				},
			},
			{
				SwarmBoardMember: coreapi.SwarmBoardMember{
					Name:           "beta",
					Role:           "worker",
					Model:          "gemini-flash",
					Status:         "waiting",
					WorkspaceMode:  "branch",
					Workspace:      "/work/beta",
					Channels:       []string{"main"},
					Posts:          2,
					Unread:         3,
					LastReadSeq:    9,
					ConversationID: "conv-beta",
				},
			},
			{
				SwarmBoardMember: coreapi.SwarmBoardMember{
					Name:           "gamma",
					Role:           "worker",
					Model:          "gemini-flash",
					Status:         "waiting",
					Failure:        &coreapi.SwarmFailure{Kind: "quota", Text: "Quota exhausted"},
					ConversationID: "conv-gamma",
				},
			},
			{
				SwarmBoardMember: coreapi.SwarmBoardMember{
					Name:           "delta",
					Role:           "worker",
					Status:         "killed",
					Killed:         true,
					ConversationID: "conv-delta",
				},
			},
		},
		Alerts: []SwarmBoardAlert{
			{
				SwarmAlert: coreapi.SwarmAlert{
					ID:             "al-1",
					Kind:           "stuck",
					Member:         "beta",
					ConversationID: "conv-beta",
					Detail:         "idle 8m",
				},
				Severity: "warning",
			},
			{
				SwarmAlert: coreapi.SwarmAlert{
					ID:             "al-2",
					Kind:           "quota",
					Member:         "gamma",
					ConversationID: "conv-gamma",
				},
				Severity: "warning",
			},
		},
		Messages: []SwarmBoardMessage{
			{SwarmMessage: coreapi.SwarmMessage{Seq: 10, Agent: "coordinator", Channel: "main", Text: "@alpha go", Mentions: []string{"alpha"}}},
			{SwarmMessage: coreapi.SwarmMessage{Seq: 11, Agent: "alpha", Channel: "design", Text: "Archived spec #10", SeqRefs: []int{10}}},
			{SwarmMessage: coreapi.SwarmMessage{Seq: 12, Agent: "beta", Channel: "main", Text: "Need review", ViaChannel: []string{"main"}}},
		},
	}

	dash := BuildSwarmDashboard(board, "zh-Hans", time.UTC)

	// coordinator 不计入进度环成员总数：alpha(working) + beta(blocked:stuck) + gamma(blocked:quota) + delta(ended) = 4
	if dash.Progress.Total != 4 || dash.Progress.Working != 1 || dash.Progress.Blocked != 2 || dash.Progress.Ended != 1 {
		t.Fatalf("progress = %+v, want total=4 working=1 blocked=2 ended=1", dash.Progress)
	}
	// (1*100 + 1*50) / 4 = 37
	if dash.Progress.Percent != 37 {
		t.Fatalf("progress.Percent = %d, want 37", dash.Progress.Percent)
	}
	if len(dash.StalledAlerts) != 1 || dash.StalledAlerts[0].Member != "beta" {
		t.Fatalf("stalledAlerts = %+v, want [beta]", dash.StalledAlerts)
	}
	if len(dash.Channels) != 2 || !dash.Channels[1].Archived || dash.Channels[1].MessageCount != 1 {
		t.Fatalf("channels = %+v, want design archived with 1 message", dash.Channels)
	}
	byName := map[string]SwarmDashboardMember{}
	for _, m := range dash.Members {
		byName[m.Name] = m
	}
	if a := byName["alpha"]; a.Model != "gemini-neon" || a.WorkspaceMode != "share" || a.Workspace != "/work/alpha" || a.Posts != 6 || !slices.Equal(a.Channels, []string{"main", "design"}) || a.Task != "Build API" {
		t.Fatalf("alpha metadata = %+v", a)
	}
	if b := byName["beta"]; b.BlockKind != "stuck" || b.BlockReason == "" {
		t.Fatalf("beta block attribution = %+v, want stuck", b)
	}
	if g := byName["gamma"]; g.BlockKind != "quota" || !strings.Contains(g.BlockReason, "Quota exhausted") {
		t.Fatalf("gamma block attribution = %+v, want quota", g)
	}
	if len(dash.Messages) != 3 || !slices.Equal(dash.Messages[2].ViaChannel, []string{"main"}) {
		t.Fatalf("messages = %+v", dash.Messages)
	}

	// 验证英文区域回退与未读/停靠阻塞归因
	enDash := BuildSwarmDashboard(SwarmBoard{
		Loaded: true,
		Members: []SwarmBoardMember{
			{SwarmBoardMember: coreapi.SwarmBoardMember{Name: "p1", Status: "waiting", LastParkBlockedSeq: 42}},
			{SwarmBoardMember: coreapi.SwarmBoardMember{Name: "u1", Status: "waiting", Unread: 2, LastReadSeq: 5}},
			{SwarmBoardMember: coreapi.SwarmBoardMember{Name: "n1", Status: "waiting", LastNudgedSeq: 9, LastReadSeq: 4}},
		},
	}, "en", time.UTC)
	if enDash.Members[0].BlockKind != "park_blocked" || !strings.Contains(enDash.Members[0].BlockReason, "#42") {
		t.Fatalf("park_blocked = %+v", enDash.Members[0])
	}
	if enDash.Members[1].BlockKind != "unread_wait" || !strings.Contains(enDash.Members[1].BlockReason, "#5") {
		t.Fatalf("unread_wait = %+v", enDash.Members[1])
	}
	if enDash.Members[2].BlockKind != "nudge_wait" || !strings.Contains(enDash.Members[2].BlockReason, "#9") {
		t.Fatalf("nudge_wait = %+v", enDash.Members[2])
	}
}

package chat

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

func TestTurnActivityPriorityAndModes(t *testing.T) {
	t.Run("idle", func(t *testing.T) {
		got := (State{Busy: false}).TurnActivity(nil, "zh-Hans")
		if got.Kind != TurnIdle || got.WorkRow != -1 || got.Prominent {
			t.Fatalf("idle = %+v", got)
		}
	})

	t.Run("prompt_wins_over_everything", func(t *testing.T) {
		s := State{
			Busy:    true,
			Prompts: []prompt.Prompt{{RequestID: "p1"}},
		}
		got := s.TurnActivity(nil, "zh-Hans")
		if got.Kind != TurnPrompt || got.Text != "等待你确认" || got.QueueNote != "等待你确认后继续" {
			t.Fatalf("prompt = %+v", got)
		}
	})

	t.Run("running_command_step", func(t *testing.T) {
		list := []items.Item{
			{Kind: items.User, ID: "u1", Text: "hi"},
			{Kind: items.Work, ID: "w1", Steps: []items.Step{
				{Kind: items.Tool, ID: "t1", Name: "read_file", Status: items.ToolSuccess},
				{Kind: items.Tool, ID: "t2", Name: "run_command", Icon: "terminal", Title: "go test ./...", Status: items.ToolRunning, StartedAt: 12_000},
			}},
		}
		got := (State{Busy: true}).TurnActivity(list, "zh-Hans")
		if got.Kind != TurnTool || got.WorkRow != 1 || got.Target != TurnTargetWork || got.StartedAt != 12_000 {
			t.Fatalf("running tool = %+v", got)
		}
		if got.Text != "正在执行第 2 步 · go test ./..." || got.QueueNote != "等待当前命令完成后发送" {
			t.Fatalf("unexpected text/queueNote: %+v", got)
		}
	})

	t.Run("running_thinking_step", func(t *testing.T) {
		list := []items.Item{
			{Kind: items.Work, ID: "w1", Steps: []items.Step{
				{Kind: items.Thinking, ID: "th1", Thinking: true, StartedAt: 34_000},
			}},
		}
		got := (State{Busy: true}).TurnActivity(list, "zh-Hans")
		if got.Kind != TurnThinking || got.WorkRow != 0 || got.StartedAt != 34_000 || got.QueueNote != "等待思考完成后发送" {
			t.Fatalf("thinking = %+v", got)
		}
	})

	t.Run("waiting_subagent_after_answer", func(t *testing.T) {
		list := []items.Item{
			{Kind: items.Answer, ID: "a1", Text: "还在等桌面端调研结果。", Streaming: false},
		}
		s := State{
			Busy: true,
			Tasks: []tasks.Task{
				{ID: "sub-win", Kind: tasks.KindAgent, State: tasks.StateRunning, Description: "Windows Desktop Researcher", StartedAt: 55_000},
			},
			AgentTree: &coreapi.AgentTreeState{
				TotalNodes:   2,
				ActiveCount:  1,
				ActiveLabel:  "Windows Desktop Researcher",
				ActiveAction: "Read hub.go",
				Roots:        []coreapi.AgentTreeRootSummary{{ID: "sub-win", Status: "running"}},
			},
		}
		got := s.TurnActivity(list, "zh-Hans")
		if got.Kind != TurnSubagent || got.Target != TurnTargetAgentTree || got.StartedAt != 55_000 {
			t.Fatalf("subagent = %+v", got)
		}
		if got.Text != "正在等待子代理 · Windows Desktop Researcher · Read hub.go" || got.QueueNote != "等待后台子代理完成后发送" {
			t.Fatalf("unexpected subagent text/queueNote: %+v", got)
		}
	})

	t.Run("waiting_background_command", func(t *testing.T) {
		s := State{
			Busy: true,
			Tasks: []tasks.Task{
				{ID: "b1", Kind: tasks.KindCommand, State: tasks.StateRunning, Description: "npm run build", StartedAt: 70_000},
			},
		}
		got := s.TurnActivity(nil, "zh-Hans")
		if got.Kind != TurnBackground || got.Target != TurnTargetTasks || got.StartedAt != 70_000 {
			t.Fatalf("background command = %+v", got)
		}
		if got.Text != "正在等待后台命令 · npm run build" || got.QueueNote != "等待后台命令完成后发送" {
			t.Fatalf("unexpected background text/queueNote: %+v", got)
		}
	})

	t.Run("streaming_answer", func(t *testing.T) {
		list := []items.Item{
			{Kind: items.Answer, ID: "a1", Text: "已经开始输出", Streaming: true},
		}
		got := (State{Busy: true}).TurnActivity(list, "zh-Hans")
		if got.Kind != TurnStreaming || got.Prominent || got.Text != "正在回复" {
			t.Fatalf("streaming = %+v", got)
		}
	})

	t.Run("waiting_model_fallback", func(t *testing.T) {
		got := (State{Busy: true}).TurnActivity(nil, "zh-Hans")
		if got.Kind != TurnWaiting || got.Prominent || got.Text != "等待模型响应" {
			t.Fatalf("waiting = %+v", got)
		}
	})

	t.Run("swarm_locale_separator", func(t *testing.T) {
		s := State{
			Busy: true,
			Swarm: &coreapi.SwarmState{
				WorkingCount: 2,
				Members: []coreapi.SwarmMember{
					{Name: "alpha", Status: "working"},
					{Name: "beta", Status: "working"},
				},
			},
		}
		zh := s.TurnActivity(nil, "zh-Hans")
		if zh.Text != "正在等待协同成员 · alpha、beta" {
			t.Fatalf("zh swarm text = %q", zh.Text)
		}
		en := s.TurnActivity(nil, "en")
		if en.Text != "Waiting for swarm · alpha, beta" {
			t.Fatalf("en swarm text = %q", en.Text)
		}
	})

	t.Run("after_turn_overrides_queue_note", func(t *testing.T) {
		afterTurn := []coreapi.Message{{UUID: "q1", Text: "next", WaitMode: string(sessionproto.BusySendAfterTurn)}}
		afterStep := []coreapi.Message{{UUID: "q1", Text: "next", WaitMode: string(sessionproto.BusySendAfterStep)}}

		// 运行工具步骤时：after_step 保留步骤说明，after_turn 覆写为整轮等待说明
		toolItems := []items.Item{
			{Kind: items.Work, ID: "w1", Steps: []items.Step{
				{Kind: items.Tool, ID: "t1", Name: "run_command", Icon: "terminal", Title: "go test", Status: items.ToolRunning, StartedAt: 1000},
			}},
		}
		stepAct := (State{Busy: true, Queued: afterStep}).TurnActivity(toolItems, "zh-Hans")
		if stepAct.Kind != TurnTool || stepAct.QueueNote != "等待当前命令完成后发送" {
			t.Fatalf("after_step tool = %+v", stepAct)
		}
		turnActZh := (State{Busy: true, Queued: afterTurn}).TurnActivity(toolItems, "zh-Hans")
		if turnActZh.Kind != TurnTool || turnActZh.WorkRow != 0 || turnActZh.Target != TurnTargetWork || turnActZh.StartedAt != 1000 ||
			!turnActZh.Prominent || turnActZh.QueueNote != "等待整轮回复完成后发送" {
			t.Fatalf("after_turn tool zh = %+v", turnActZh)
		}
		turnActEn := (State{Busy: true, Queued: afterTurn}).TurnActivity(toolItems, "en")
		if turnActEn.QueueNote != "Waiting for full reply to finish" {
			t.Fatalf("after_turn tool en = %+v", turnActEn)
		}

		// 等待模型响应 / 思考 / 确认时同样覆写为整轮等待说明
		waitAct := (State{Busy: true, Queued: afterTurn}).TurnActivity(nil, "zh-Hans")
		if waitAct.Kind != TurnWaiting || waitAct.QueueNote != "等待整轮回复完成后发送" {
			t.Fatalf("after_turn waiting = %+v", waitAct)
		}
		promptAct := (State{Busy: true, Prompts: []prompt.Prompt{{RequestID: "p1"}}, Queued: afterTurn}).TurnActivity(nil, "zh-Hans")
		if promptAct.Kind != TurnPrompt || promptAct.QueueNote != "等待整轮回复完成后发送" {
			t.Fatalf("after_turn prompt = %+v", promptAct)
		}

		// 非 Busy 状态即使带 Queued 仍返回 TurnIdle 且无 QueueNote
		idleAct := (State{Busy: false, Queued: afterTurn}).TurnActivity(nil, "zh-Hans")
		if idleAct.Kind != TurnIdle || idleAct.QueueNote != "" {
			t.Fatalf("idle with queued = %+v", idleAct)
		}
	})
}

func TestReadSinceInTurnRunningWithoutStateBusy(t *testing.T) {
	conv := &Conversation{
		turnRunning: true,
		state:       State{Busy: false},
	}
	u := conv.ReadSinceIn(0, 0, true, "zh-Hans")
	if !u.Busy || u.TurnActivity == nil || u.TurnActivity.Kind != TurnWaiting {
		t.Fatalf("expected atomic TurnActivity when turnRunning=true, got busy=%v act=%+v", u.Busy, u.TurnActivity)
	}
}

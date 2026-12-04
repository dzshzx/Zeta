package tasks

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTaskKindsTitlesAndSummaries(t *testing.T) {
	ended6s := ptr(int64(6_000))
	toolUses := ptr(4)

	cmd := Task{ID: "b1", Type: "local_bash", Kind: KindCommand, Description: "跑测试", Command: "make test", StartedAt: 0, State: StateRunning}
	eq(t, "cmd kind zh", cmd.KindLabelIn("zh-Hans"), "后台命令")
	eq(t, "cmd kind en", cmd.KindLabelIn("en"), "Background command")
	eq(t, "cmd summary zh", cmd.SummaryIn("zh-Hans", 125_000), "后台命令 · 已运行 2 分 05 秒")
	eq(t, "cmd summary en", cmd.SummaryIn("en", 125_000), "Background command · Running for 2 min 05 s")
	eq(t, "cmd stop note", cmd.StopNoteIn("zh-Hans"), "跑测试")

	agent := Task{
		ID: "a1", Type: "local_agent", Kind: KindAgent, AgentType: "general-purpose",
		Description: "审查代码", StartedAt: 0, EndedAt: ended6s, State: StateCompleted,
		Progress: "Reading files", ToolUses: toolUses,
	}
	eq(t, "agent kind zh", agent.KindLabelIn("zh-Hans"), "子代理 · general-purpose")
	eq(t, "agent kind en", agent.KindLabelIn("en"), "Subagent · general-purpose")
	eq(t, "agent page zh", agent.PageTitleIn("zh-Hans"), "子代理")
	eq(t, "agent page en", agent.PageTitleIn("en"), "Subagent")
	eq(t, "agent summary zh", agent.SummaryIn("zh-Hans", 99_000), "子代理 · general-purpose · 已完成 · 用时 6 秒")
	eq(t, "agent summary en", agent.SummaryIn("en", 99_000), "Subagent · general-purpose · Completed · took 6 s")
	eq(t, "agent tool uses zh", agent.ToolUsesLabelIn("zh-Hans"), "4 次")
	eq(t, "agent tool uses en", agent.ToolUsesLabelIn("en"), "4")
	if !strings.Contains(agent.StopNoteIn("zh-Hans"), "子代理停止后") || !strings.Contains(agent.StopNoteIn("en"), "Once the subagent stops") {
		t.Fatalf("unexpected stop notes: %q / %q", agent.StopNoteIn("zh-Hans"), agent.StopNoteIn("en"))
	}

	plainAgent := Task{ID: "a2", Type: "local_agent", Kind: KindAgent, State: StateRunning}
	eq(t, "plain agent kind zh", plainAgent.KindLabelIn("zh-Hans"), "子代理")
	eq(t, "plain agent title fallback", plainAgent.TitleIn("en"), "Subagent")

	monitor := Task{ID: "m1", Type: "local_bash", Kind: KindMonitor, Description: "盯日志", StartedAt: 0, State: StateRunning, Stopping: true}
	eq(t, "monitor summary stopping zh", monitor.SummaryIn("zh-Hans", 1_000), "监视器 · 正在停止 · 已运行 1 秒")
	eq(t, "monitor summary stopping en", monitor.SummaryIn("en", 1_000), "Monitor · Stopping · running for 1 s")

	otherNamed := Task{ID: "o1", Type: "remote_workflow", Kind: KindOther, State: StateEnded, EndedAt: ended6s}
	eq(t, "other named kind", otherNamed.KindLabelIn("zh-Hans"), "remote_workflow")
	otherBlank := Task{ID: "o2", Kind: KindOther, State: StateFailed, EndedAt: ended6s}
	eq(t, "other blank kind zh", otherBlank.KindLabelIn("zh-Hans"), "后台任务")
	eq(t, "other blank kind en", otherBlank.KindLabelIn("en"), "Background task")

	// 标题回退：先第一行非空白命令，再种类名；多行 Description 压成单行
	multiDesc := Task{Kind: KindCommand, Description: "cd /tmp &&\r\n  cat > a.txt <<'EOF'\n  hello\nEOF"}
	eq(t, "multiline description flattened", multiDesc.TitleIn("zh-Hans"), "cd /tmp && cat > a.txt <<'EOF' hello EOF")
	noDesc := Task{Kind: KindCommand, Command: "\r\n  make test  \r\nmake lint"}
	eq(t, "title from command", noDesc.TitleIn("zh-Hans"), "make test")
	noCmd := Task{Kind: KindCommand}
	eq(t, "title from kind", noCmd.TitleIn("zh-Hans"), "后台命令")
}

func TestStatesIncludingKilled(t *testing.T) {
	cases := []struct {
		raw      string
		want     State
		zh, en   string
		stopping bool
	}{
		{"running", StateRunning, "运行中", "Running", false},
		{"pending", StateRunning, "运行中", "Running", false},
		{"paused", StateRunning, "运行中", "Running", false},
		{"running", StateRunning, "正在停止", "Stopping", true},
		{"completed", StateCompleted, "已完成", "Completed", false},
		{"failed", StateFailed, "失败", "Failed", false},
		{"stopped", StateStopped, "已停止", "Stopped", false},
		{"killed", StateStopped, "已停止", "Stopped", false},
		{"ended", StateEnded, "已结束", "Ended", false},
		{"unknown", StateEnded, "已结束", "Ended", false},
	}
	for _, tc := range cases {
		eq(t, "ParseState("+tc.raw+")", ParseState(tc.raw), tc.want)
		eq(t, "StateLabel zh "+tc.raw, StateLabelIn("zh-Hans", State(tc.raw), tc.stopping), tc.zh)
		eq(t, "StateLabel en "+tc.raw, StateLabelIn("en", State(tc.raw), tc.stopping), tc.en)
	}

	killedTask := Task{Kind: KindCommand, StartedAt: 0, EndedAt: ptr(int64(6_000)), State: State("killed")}
	eq(t, "killed task summary zh", killedTask.SummaryIn("zh-Hans", 99_000), "后台命令 · 已停止 · 用时 6 秒")
	eq(t, "killed task summary en", killedTask.SummaryIn("en", 99_000), "Background command · Stopped · took 6 s")
}

func TestLabelsSnapshotJSON(t *testing.T) {
	task := Task{
		ID: "b1", Type: "local_bash", Kind: KindCommand, Description: "run",
		StartedAt: 1000, State: StateRunning,
	}
	labels := task.LabelsIn("zh-Hans", 4_000)
	eq(t, "labels.Elapsed", labels.Elapsed, "3 秒")
	eq(t, "labels.State", labels.State, "运行中")
	b, err := json.Marshal(labels)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "progress") || strings.Contains(string(b), "tool_uses") {
		t.Fatalf("empty optional fields should be omitted: %s", b)
	}
}

func TestConversationAndBackgroundSummaries(t *testing.T) {
	eq(t, "waiting zh", ConversationStatusIn("zh-Hans", true, true, 0, ""), "等待确认")
	eq(t, "waiting en", ConversationStatusIn("en", true, true, 0, ""), "Waiting for you to confirm")
	eq(t, "answering zh", ConversationStatusIn("zh-Hans", true, false, 2, ""), "正在回答")
	eq(t, "answering en", ConversationStatusIn("en", true, false, 2, ""), "Answering")
	eq(t, "tasks zh", ConversationStatusIn("zh-Hans", false, false, 2, ""), "2 个后台任务运行中")
	eq(t, "tasks 1 en", ConversationStatusIn("en", false, false, 1, ""), "1 background task running")
	eq(t, "tasks 2 en", ConversationStatusIn("en", false, false, 2, ""), "2 background tasks running")
	eq(t, "idle zh", ConversationStatusIn("zh-Hans", false, false, 0, ""), "已结束，稍后收起")
	eq(t, "idle en", ConversationStatusIn("en", false, false, 0, ""), "Done, closing soon")
	eq(t, "schedule zh", ConversationStatusIn("zh-Hans", true, false, 0, "早报"), "定时任务「早报」 · 正在回答")
	eq(t, "schedule en", ConversationStatusIn("en", true, false, 0, "Digest"), "Scheduled task “Digest” · Answering")

	eq(t, "bg empty", BackgroundSummaryIn("zh-Hans", 0, 0, 0), "")
	eq(t, "bg conv+running zh", BackgroundSummaryIn("zh-Hans", 2, 3, 1), "2 个对话 · 3 个任务运行中")
	eq(t, "bg conv+running en", BackgroundSummaryIn("en", 1, 1, 2), "1 conversation · 1 task running")
	eq(t, "bg finished only zh", BackgroundSummaryIn("zh-Hans", 0, 0, 2), "2 个任务已结束")
	eq(t, "bg finished only en", BackgroundSummaryIn("en", 0, 0, 1), "1 task finished")
}

func TestFormatBytesAndOutputHeader(t *testing.T) {
	eq(t, "negative", FormatBytes(-5), "0 B")
	eq(t, "bytes", FormatBytes(21), "21 B")
	eq(t, "999 B", FormatBytes(999), "999 B")
	eq(t, "1 KB", FormatBytes(1000), "1 KB")
	eq(t, "1.5 KB", FormatBytes(1500), "1.5 KB")
	eq(t, "999.5 KB carry", FormatBytes(999_500), "1 MB")
	eq(t, "1.5 MB", FormatBytes(1_500_000), "1.5 MB")
	eq(t, "12.3 MB", FormatBytes(12_340_000), "12.3 MB")
	eq(t, "200 MB", FormatBytes(200_000_000), "200 MB")

	eq(t, "out 0 zh", OutputHeaderIn("zh-Hans", 0, false), "输出")
	eq(t, "out 0 en", OutputHeaderIn("en", 0, false), "Output")
	eq(t, "out 21B zh", OutputHeaderIn("zh-Hans", 21, false), "输出 · 21 B")
	eq(t, "out 21B en", OutputHeaderIn("en", 21, false), "Output · 21 B")
	eq(t, "out trunc zh", OutputHeaderIn("zh-Hans", 1_500_000, true), "输出 · 共 1.5 MB，只显示最后 8 KB")
	eq(t, "out trunc en", OutputHeaderIn("en", 1_500_000, true), "Output · 1.5 MB total, showing the last 8 KB")
}

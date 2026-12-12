package tasks

import (
	"testing"
)

func TestTaskKindsAndTitles(t *testing.T) {
	cmd := Task{ID: "b1", Type: "local_bash", Kind: KindCommand, Description: "跑测试", Command: "make test", StartedAt: 0, State: StateRunning}
	eq(t, "cmd kind zh", cmd.KindLabelIn("zh-Hans"), "后台命令")
	eq(t, "cmd kind en", cmd.KindLabelIn("en"), "Background command")
	eq(t, "cmd detail without progress", cmd.DetailLineIn("zh-Hans"), "跑测试")

	agent := Task{
		ID: "a1", Type: "local_agent", Kind: KindAgent, AgentType: "general-purpose",
		Description: "审查代码", Progress: "Reading\n files", State: StateRunning,
	}
	eq(t, "agent kind zh", agent.KindLabelIn("zh-Hans"), "子代理 · general-purpose")
	eq(t, "agent kind en", agent.KindLabelIn("en"), "Subagent · general-purpose")
	eq(t, "agent detail", agent.DetailLineIn("zh-Hans"), "审查代码 · Reading files")
	agent.Progress = "审查代码"
	eq(t, "agent detail same as title", agent.DetailLineIn("zh-Hans"), "审查代码")

	plainAgent := Task{ID: "a2", Type: "local_agent", Kind: KindAgent, State: StateRunning}
	eq(t, "plain agent kind zh", plainAgent.KindLabelIn("zh-Hans"), "子代理")
	eq(t, "plain agent title fallback", plainAgent.TitleIn("en"), "Subagent")

	otherNamed := Task{ID: "o1", Type: "remote_workflow", Kind: KindOther, State: StateEnded}
	eq(t, "other named kind", otherNamed.KindLabelIn("zh-Hans"), "remote_workflow")
	otherBlank := Task{ID: "o2", Kind: KindOther, State: StateFailed}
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

func TestFormatBytes(t *testing.T) {
	eq(t, "negative", FormatBytes(-5), "0 B")
	eq(t, "bytes", FormatBytes(21), "21 B")
	eq(t, "999 B", FormatBytes(999), "999 B")
	eq(t, "1 KB", FormatBytes(1000), "1 KB")
	eq(t, "1.5 KB", FormatBytes(1500), "1.5 KB")
	eq(t, "999.5 KB carry", FormatBytes(999_500), "1 MB")
	eq(t, "1.5 MB", FormatBytes(1_500_000), "1.5 MB")
	eq(t, "12.3 MB", FormatBytes(12_340_000), "12.3 MB")
	eq(t, "200 MB", FormatBytes(200_000_000), "200 MB")
}

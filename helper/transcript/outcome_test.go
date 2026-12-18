package transcript

import (
	"strings"
	"testing"
)

func TestOutcome(t *testing.T) {
	for _, c := range []struct {
		name string
		step Step
		want string
	}{
		{"命令取最后一行", Step{Status: ToolSuccess, Result: "compiling\n\x1b[32mok\x1b[0m  pkg 1.2s\n\n", Look: Look{Act: ActRun}}, "ok  pkg 1.2s"},
		{"分隔线不算", Step{Status: ToolSuccess, Result: "3 passed\n======\n", Look: Look{Act: ActRun}}, "3 passed"},
		{"进度条取最后一次", Step{Status: ToolSuccess, Result: "10%\r100% done\n", Look: Look{Act: ActRun}}, "100% done"},
		{"失败的命令跳过退出码", Step{Status: ToolFailed, Result: "Exit code 1\nls: no such file", Look: Look{Act: ActRun}}, "ls: no such file"},
		{"只有退出码", Step{Status: ToolFailed, Result: "Exit code 1", Look: Look{Act: ActRun}}, "Exit code 1"},
		{"搜索取第一行", Step{Status: ToolSuccess, Result: "Found 3 files\na.go", Look: Look{Act: ActSearch}}, "Found 3 files"},
		{"读文件不说", Step{Status: ToolSuccess, Result: "package main", Look: Look{Act: ActRead}}, ""},
		{"读文件失败说原因", Step{Status: ToolFailed, Result: "<tool_use_error>File does not exist.</tool_use_error>", Look: Look{Act: ActRead}}, "File does not exist."},
		{"整段 JSON 不说", Step{Status: ToolSuccess, Result: "{\"a\":1}"}, ""},
		{"子代理的报告不说", Step{Status: ToolSuccess, Result: "报告", Subagent: true}, ""},
		{"核心自己写的不说", Step{Status: ToolFailed, Result: "已中断", ResultCode: "stepInterrupted"}, ""},
		{"还在跑", Step{Status: ToolRunning, Result: "x", Look: Look{Act: ActRun}}, ""},
	} {
		if got := c.step.outcome(); got != c.want {
			t.Errorf("%s：got %q want %q", c.name, got, c.want)
		}
	}
	long := (&Step{Status: ToolSuccess, Result: strings.Repeat("字", 500), Look: Look{Act: ActRun}}).outcome()
	if n := len([]rune(long)); n > maxOutcomeRunes+1 {
		t.Errorf("没截短：%d", n)
	}
}

// 精简推送去掉了结果原文，这一句要留着。
func TestLeanKeepsOutcome(t *testing.T) {
	s := &Step{Kind: StepTool, ID: "a", Name: "Bash", Input: []byte(`{"command":"make"}`), Status: ToolSuccess, Result: "x\ndone"}
	s.derive()
	lean := LeanStepWith(s, true, true)
	if lean.Result != "" || lean.Outcome != "done" {
		t.Errorf("result=%q outcome=%q", lean.Result, lean.Outcome)
	}
}

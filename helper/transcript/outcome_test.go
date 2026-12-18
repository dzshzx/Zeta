package transcript

import (
	"math"
	"strconv"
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

func TestExitCode(t *testing.T) {
	for _, c := range []struct {
		name string
		step Step
		want int // 0 表示预期为 nil
	}{
		{"Claude 首行退出码", Step{Status: ToolFailed, Result: "Exit code 2\nls: no such file", Look: Look{Act: ActRun}}, 2},
		{"Codex 仅退出码", Step{Status: ToolFailed, Result: "exit code 127", Look: Look{Act: ActRun}}, 127},
		{"带冒号与 ANSI", Step{Status: ToolFailed, Result: "boom\n\x1b[31mExit code: 1\x1b[0m\n", Look: Look{Act: ActRun}}, 1},
		{"后台退出语式", Step{Status: ToolFailed, Result: "failed\nCommand exited with code 3.", Look: Look{Act: ActRun}}, 3},
		{"感叹号命令带输出", Step{Status: ToolFailed, Result: "err\n退出码 4", ResultCode: "stepShellExit", ResultArgs: map[string]any{"code": "4"}, Look: Look{Act: ActRun}}, 4},
		{"感叹号命令无输出", Step{Status: ToolFailed, Result: "（无输出）\n退出码 5", ResultCode: "stepShellNoOutputExit", ResultArgs: map[string]any{"code": 5}, Look: Look{Act: ActRun}}, 5},
		{"零退出码不下发", Step{Status: ToolFailed, Result: "exit code 0", Look: Look{Act: ActRun}}, 0},
		{"成功命令不下发", Step{Status: ToolSuccess, Result: "exit code 2", Look: Look{Act: ActRun}}, 0},
		{"非命令步骤不下发", Step{Status: ToolFailed, Result: "Exit code 2", Look: Look{Act: ActRead}}, 0},
		{"已中断不下发", Step{Status: ToolFailed, Result: "已中断", ResultCode: "stepInterrupted", Look: Look{Act: ActRun}}, 0},
		{"中间日志不误判", Step{Status: ToolFailed, Result: "start\nexit code 9\nend", Look: Look{Act: ActRun}}, 0},
	} {
		_, got := c.step.outcomeAndExitCode()
		if c.want == 0 {
			if got != nil {
				t.Errorf("%s：got %d want nil", c.name, *got)
			}
			continue
		}
		if got == nil || *got != c.want {
			t.Errorf("%s：got %v want %d", c.name, got, c.want)
		}
	}

	s := &Step{Kind: StepTool, ID: "b", Name: "Bash", Input: []byte(`{"command":"false"}`), Status: ToolFailed, Result: "Exit code 2\nnope"}
	s.derive()
	lean := LeanStepWith(s, true, true)
	if lean.Result != "" || lean.ExitCode == nil || *lean.ExitCode != 2 {
		t.Fatalf("精简推送应保留退出码：result=%q exit_code=%v", lean.Result, lean.ExitCode)
	}
	if gotOut, gotCode := (&Step{Status: ToolFailed, Result: "Exit code 2\nExit code 1", Look: Look{Act: ActRun}}).outcomeAndExitCode(); gotOut != "Exit code 2" || gotCode == nil || *gotCode != 2 {
		t.Fatalf("首尾都是退出码行时应取首行：out=%q code=%v", gotOut, gotCode)
	}
	if gotOut, gotCode := (&Step{Status: ToolFailed, Result: "boom\n\x1b[31mExit code: 1\x1b[0m\n", Look: Look{Act: ActRun}}).outcomeAndExitCode(); gotOut != "boom" || gotCode == nil || *gotCode != 1 {
		t.Fatalf("尾行退出码应同时返回摘要与退出码：out=%q code=%v", gotOut, gotCode)
	}
	if gotOut, gotCode := (&Step{Status: ToolFailed, Result: "failed\nCommand exited with code 3.", Look: Look{Act: ActRun}}).outcomeAndExitCode(); gotOut != "failed" || gotCode == nil || *gotCode != 3 {
		t.Fatalf("后台退出语式应被跳过作为摘要且提取退出码：out=%q code=%v", gotOut, gotCode)
	}
	if gotOut, gotCode := (&Step{Status: ToolFailed, Result: "Command exited with code 3.", Look: Look{Act: ActRun}}).outcomeAndExitCode(); gotOut != "Command exited with code 3." || gotCode == nil || *gotCode != 3 {
		t.Fatalf("仅后台退出语式时保留其作摘要并提取退出码：out=%q code=%v", gotOut, gotCode)
	}
	if gotOut, gotCode := (&Step{Status: ToolFailed, Result: "Exit code 0\nExit code 2", Look: Look{Act: ActRun}}).outcomeAndExitCode(); gotOut != "Exit code 0" || gotCode == nil || *gotCode != 2 {
		t.Fatalf("首行 0 不应掩盖尾行非零退出码：out=%q code=%v", gotOut, gotCode)
	}
	if _, gotCode := (&Step{Status: ToolFailed, Result: "Exit code 0\nCommand exited with code 4.", Look: Look{Act: ActRun}}).outcomeAndExitCode(); gotCode == nil || *gotCode != 4 {
		t.Fatalf("首行 0 不应掩盖尾行后台非零退出码：code=%v", gotCode)
	}
	if _, gotCode := (&Step{Status: ToolFailed, Result: "err", ResultCode: "stepShellExit", ResultArgs: map[string]any{"code": int64(math.MaxInt)}, Look: Look{Act: ActRun}}).outcomeAndExitCode(); gotCode == nil || *gotCode != math.MaxInt {
		t.Fatalf("stepShellExit 最大 int 应正常返回：code=%v", gotCode)
	}
	_, overflowCode := (&Step{Status: ToolFailed, Result: "err", ResultCode: "stepShellExit", ResultArgs: map[string]any{"code": int64(math.MaxInt64)}, Look: Look{Act: ActRun}}).outcomeAndExitCode()
	if strconv.IntSize == 32 && overflowCode != nil {
		t.Fatalf("32 位平台超出 int 范围时不应截断返回：code=%v", overflowCode)
	}
	if strconv.IntSize == 64 && (overflowCode == nil || *overflowCode != math.MaxInt64) {
		t.Fatalf("64 位平台 MaxInt64 应正常返回：code=%v", overflowCode)
	}
}

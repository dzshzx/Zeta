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
	s := &Step{Kind: StepTool, ID: "a", Name: "run_command", Input: []byte(`{"command":"make"}`), Status: ToolSuccess, Result: "x\ndone"}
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
		{"首行大写退出码", Step{Status: ToolFailed, Result: "Exit code 2\nls: no such file", Look: Look{Act: ActRun}}, 2},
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

	s := &Step{Kind: StepTool, ID: "b", Name: "run_command", Input: []byte(`{"command":"false"}`), Status: ToolFailed, Result: "Exit code 2\nnope"}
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

func TestStructuredExitCode(t *testing.T) {
	intPtr := func(v int) *int { return &v }

	t.Run("structured exitCode overrides text scraping and survives derive", func(t *testing.T) {
		r := New("")
		r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
			{Type: "tool_use", ID: "c1", Name: "run_command", Input: rawJSON(`{"command":"false"}`)},
			{Type: "tool_use", ID: "c2", Name: "run_command", Input: rawJSON(`{"command":"exit 5"}`)},
		}}}, false)
		callerCode := 3
		r.ApplyUser(Message{Content: Content{Blocks: []Block{
			{Type: "tool_result", ToolUseID: "c1", IsError: true, Content: Content{Text: "exit code 9\nboom\nCommand exited with code 4."}},
		}}}, false, UserOptions{Result: &ToolUseResult{ExitCode: &callerCode}})
		callerCode = 99
		r.ApplyUser(Message{Content: Content{Blocks: []Block{
			{Type: "tool_result", ToolUseID: "c2", IsError: true, Content: Content{Text: ""}},
		}}}, false, UserOptions{Result: &ToolUseResult{ExitCode: intPtr(5)}})

		s1, s2 := r.Items[0].Steps[0], r.Items[0].Steps[1]
		if s1.ExitCode == nil || *s1.ExitCode != 3 || s1.Outcome != "boom" {
			t.Fatalf("有输出失败命令未优先使用结构化退出码：exit_code=%v outcome=%q", s1.ExitCode, s1.Outcome)
		}
		if s2.ExitCode == nil || *s2.ExitCode != 5 || s2.Outcome != "" {
			t.Fatalf("无输出失败命令丢失结构化退出码：exit_code=%v outcome=%q", s2.ExitCode, s2.Outcome)
		}
		s1.derive()
		if s1.ExitCode == nil || *s1.ExitCode != 3 || s1.Outcome != "boom" {
			t.Fatalf("derive() 重建 Look 后丢失结构化退出码：exit_code=%v outcome=%q", s1.ExitCode, s1.Outcome)
		}
		// 后续结果不带 ExitCode 时必须清空旧值，避免沿用前一次退出码
		r.ApplyUser(Message{Content: Content{Blocks: []Block{
			{Type: "tool_result", ToolUseID: "c1", IsError: true, Content: Content{Text: "plain error"}},
		}}}, false, UserOptions{})
		if s1.ExitCode != nil || s1.Outcome != "plain error" {
			t.Fatalf("后续结果未清空旧 exitCode：exit_code=%v outcome=%q", s1.ExitCode, s1.Outcome)
		}
	})

	t.Run("result_code does not swallow structured exitCode", func(t *testing.T) {
		s := Step{Status: ToolFailed, Result: "err", ResultCode: "stepShellExit", exitCode: intPtr(6), Look: Look{Act: ActRun}}
		out, code := s.outcomeAndExitCode()
		if out != "" || code == nil || *code != 6 {
			t.Fatalf("ResultCode 非空时应直接返回结构化退出码：out=%q code=%v", out, code)
		}
	})

	t.Run("structured zero suppresses text scraping", func(t *testing.T) {
		s := Step{Status: ToolFailed, Result: "exit code 9\nboom", exitCode: intPtr(0), Look: Look{Act: ActRun}}
		out, code := s.outcomeAndExitCode()
		if out != "boom" || code != nil {
			t.Fatalf("结构化退出码为 0 时不应从文本反爬：out=%q code=%v", out, code)
		}
	})

	t.Run("multiple results ignore message-level exitCode", func(t *testing.T) {
		r := New("")
		r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
			{Type: "tool_use", ID: "c1", Name: "run_command", Input: rawJSON(`{"command":"a"}`)},
			{Type: "tool_use", ID: "c2", Name: "run_command", Input: rawJSON(`{"command":"b"}`)},
		}}}, false)
		r.ApplyUser(Message{Content: Content{Blocks: []Block{
			{Type: "tool_result", ToolUseID: "c1", IsError: true, Content: Content{Text: "failed a"}},
			{Type: "tool_result", ToolUseID: "c2", IsError: true, Content: Content{Text: "failed b"}},
		}}}, false, UserOptions{Result: &ToolUseResult{ExitCode: intPtr(7)}})
		for _, s := range r.Items[0].Steps {
			if s.ExitCode != nil {
				t.Fatalf("多条 tool_result 不应绑定消息级 ExitCode：%s=%d", s.ID, *s.ExitCode)
			}
		}
	})

	t.Run("non-run actions preserve structured exitCode and first-line outcome", func(t *testing.T) {
		searchEmpty := Step{Status: ToolFailed, Result: "", exitCode: intPtr(1), Look: Look{Act: ActSearch}}
		out, code := searchEmpty.outcomeAndExitCode()
		if out != "" || code == nil || *code != 1 {
			t.Fatalf("ActSearch 空输出失败应保留结构化退出码 1：out=%q code=%v", out, code)
		}

		readWithOutput := Step{Status: ToolFailed, Result: "first line\nsecond line", exitCode: intPtr(2), Look: Look{Act: ActRead}}
		out, code = readWithOutput.outcomeAndExitCode()
		if out != "first line" || code == nil || *code != 2 {
			t.Fatalf("ActRead 有输出失败应保留首行摘要与结构化退出码 2：out=%q code=%v", out, code)
		}
	})
}

func TestRunGUITaskOutcomeFormatting(t *testing.T) {
	cases := []struct {
		name string
		step Step
		want string
	}{
		{
			name: "已完成含轮次耗时端点与回复首行",
			step: Step{
				Status: ToolSuccess,
				Look:   Look{PhoneTool: "run_gui_task"},
				Result: "status: completed\nendpoint: 阿里云 Token Plan\nturns: 7\nwall_ms: 18200\nmodel_ms: 12000\ntool_ms: 6000\nreleased_gui: true\nreply:\n已打开微信并完成设置\n第二行详情\nusage: prompt=100 cached=50 completion=20 reasoning=0",
			},
			want: "已完成 · 7 轮 · 18.2s · 阿里云 Token Plan — 已打开微信并完成设置",
		},
		{
			name: "自动降级标明已降级",
			step: Step{
				Status: ToolSuccess,
				Look:   Look{PhoneTool: "run_gui_task"},
				Result: "status: completed\nendpoint: 备用模型\nfailover_from: 主模型\nturns: 4\nwall_ms: 850\nreleased_gui: true\nreply:\n任务完成",
			},
			want: "已完成 · 已降级 · 4 轮 · 850ms · 备用模型 — 任务完成",
		},
		{
			name: "失败优先展示错误摘要",
			step: Step{
				Status: ToolFailed,
				Look:   Look{PhoneTool: "run_gui_task"},
				Result: "status: error\nendpoint: 主模型\nturns: 2\nwall_ms: 3400\nreleased_gui: true\nerror: HTTP 429（请求过于频繁）\nlast_observation:\n首页",
			},
			want: "执行失败 · 2 轮 · 3.4s · 主模型 — HTTP 429（请求过于频繁）",
		},
		{
			name: "用户补充中止显示中文状态",
			step: Step{
				Status: ToolSuccess,
				Look:   Look{PhoneTool: "run_gui_task"},
				Result: "status: interrupted_by_user\nendpoint: 主模型\nturns: 3\nwall_ms: 5100\nreleased_gui: true\nnote: 用户发送了补充指令，已暂停当前手机快速操作",
			},
			want: "已暂停（用户补充） · 3 轮 · 5.1s · 主模型 — 用户发送了补充指令，已暂停当前手机快速操作",
		},
		{
			name: "需要用户操作",
			step: Step{
				Status: ToolSuccess,
				Look:   Look{PhoneTool: "run_gui_task"},
				Result: "status: needs_user\nturns: 5\nwall_ms: 9000\nreleased_gui: true\nreply:\n请输入验证码",
			},
			want: "需要用户操作 · 5 轮 · 9.0s — 请输入验证码",
		},
		{
			name: "非结构化失败回退首行",
			step: Step{
				Status: ToolFailed,
				Look:   Look{PhoneTool: "run_gui_task"},
				Result: "当前会话已有手机界面操作正在进行，请等待完成后再调用。",
			},
			want: "当前会话已有手机界面操作正在进行，请等待完成后再调用。",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.step.outcome(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRunGUITaskLookFieldsAndLeanPreserve(t *testing.T) {
	t.Run("needs_user sets GuiNeedsUser and survives LeanStepWith", func(t *testing.T) {
		s := &Step{
			Kind:   StepTool,
			ID:     "g1",
			Name:   "mcp__zeta-phone-use__run_gui_task",
			Input:  []byte(`{"task":"登录"}`),
			Status: ToolSuccess,
			Result: "status: needs_user\nturns: 3\nwall_ms: 4200\nreply:\n请输入验证码",
		}
		s.derive()
		if !s.GuiNeedsUser || s.GuiStandbyID != "" || s.GuiStandbyName != "" {
			t.Fatalf("unexpected Look: %+v", s.Look)
		}
		lean := LeanStepWith(s, true, true)
		if lean.Result != "" || !lean.GuiNeedsUser || lean.GuiStandbyID != "" || lean.GuiStandbyName != "" {
			t.Fatalf("LeanStepWith lost GuiNeedsUser: result=%q look=%+v", lean.Result, lean.Look)
		}

		// 结果变更为 completed 时重置 GuiNeedsUser。
		s.Result = "status: completed\nturns: 4\nreply:\n已登录"
		s.deriveResult()
		if s.GuiNeedsUser {
			t.Fatalf("expected GuiNeedsUser reset to false, got %+v", s.Look)
		}
	})

	t.Run("failed with standby populates ID and Name via deriveResult fast path", func(t *testing.T) {
		s := &Step{
			Kind:   StepTool,
			ID:     "g2",
			Name:   "mcp__zeta-phone-use__run_gui_task",
			Input:  []byte(`{"task":"打开设置"}`),
			Status: ToolRunning,
		}
		s.derive()
		s.Status = ToolFailed
		s.Result = "status: error\nendpoint: 主视觉\nstandby_endpoint_id: ep-bak\nstandby_endpoint_name: 备用视觉\nturns: 1\nerror: HTTP 502"
		s.deriveResult()
		if s.GuiStandbyID != "ep-bak" || s.GuiStandbyName != "备用视觉" || s.GuiNeedsUser {
			t.Fatalf("unexpected standby Look: %+v", s.Look)
		}
		lean := LeanStepWith(s, true, true)
		if lean.Result != "" || lean.GuiStandbyID != "ep-bak" || lean.GuiStandbyName != "备用视觉" {
			t.Fatalf("LeanStepWith lost standby fields: result=%q look=%+v", lean.Result, lean.Look)
		}
	})

	t.Run("failed standby missing name falls back to ID", func(t *testing.T) {
		s := &Step{
			Kind:   StepTool,
			ID:     "g3",
			Name:   "mcp__zeta-phone-use__run_gui_task",
			Input:  []byte(`{"task":"t"}`),
			Status: ToolFailed,
			Result: "status: error\nstandby_endpoint_id: ep-only\nerror: timeout",
		}
		s.derive()
		if s.GuiStandbyID != "ep-only" || s.GuiStandbyName != "ep-only" {
			t.Fatalf("expected name fallback to ID, got %+v", s.Look)
		}
	})

	t.Run("success with standby or non-run_gui_task stay zero", func(t *testing.T) {
		okStep := &Step{
			Kind:   StepTool,
			ID:     "g4",
			Name:   "mcp__zeta-phone-use__run_gui_task",
			Input:  []byte(`{"task":"t"}`),
			Status: ToolSuccess,
			Result: "status: completed\nstandby_endpoint_id: ep-ignored\nstandby_endpoint_name: 忽略",
		}
		okStep.derive()
		if okStep.GuiStandbyID != "" || okStep.GuiStandbyName != "" || okStep.GuiNeedsUser {
			t.Fatalf("success step must not set standby fields: %+v", okStep.Look)
		}

		otherStep := &Step{
			Kind:   StepTool,
			ID:     "g5",
			Name:   "exec_command",
			Input:  []byte(`{"command":"cat x"}`),
			Status: ToolFailed,
			Result: "status: needs_user\nstandby_endpoint_id: ep-other\nstandby_endpoint_name: 其他",
		}
		otherStep.derive()
		if otherStep.GuiNeedsUser || otherStep.GuiStandbyID != "" || otherStep.GuiStandbyName != "" {
			t.Fatalf("non-run_gui_task must keep GUI Look fields zero: %+v", otherStep.Look)
		}
	})
}

func TestParseRunGUITaskSummaryIgnoresHeaderKeysInBody(t *testing.T) {
	raw := strings.Join([]string{
		"status: error",
		"endpoint: 主视觉",
		"turns: 2",
		"reply:",
		"standby_endpoint_id: ep-fake-in-reply",
		"standby_endpoint_name: 假备用",
		"note: fake note in reply",
		"error: HTTP 502",
		"last_observation:",
		"standby_endpoint_id: ep-fake-in-obs",
		"note: fake note in obs",
	}, "\n")

	info, ok := parseRunGUITaskSummary(raw)
	if !ok {
		t.Fatal("expected summary parsed")
	}
	if info.standbyID != "" || info.standbyName != "" || info.noteLine != "" {
		t.Fatalf("header keys inside body must not populate header fields: %+v", info)
	}
	if info.replyLine != "standby_endpoint_id: ep-fake-in-reply" {
		t.Fatalf("reply body truncated unexpectedly: replyLine=%q", info.replyLine)
	}
	if info.obsLine != "standby_endpoint_id: ep-fake-in-obs" {
		t.Fatalf("last_observation body truncated unexpectedly: obsLine=%q", info.obsLine)
	}
	if info.errLine != "HTTP 502" {
		t.Fatalf("expected errLine parsed, got %q", info.errLine)
	}

	s := &Step{
		Kind:   StepTool,
		ID:     "g-body",
		Name:   "mcp__zeta-phone-use__run_gui_task",
		Input:  []byte(`{"task":"t"}`),
		Status: ToolFailed,
		Result: raw,
	}
	s.derive()
	if s.GuiStandbyID != "" || s.GuiStandbyName != "" {
		t.Fatalf("body standby line must not populate Look standby fields: %+v", s.Look)
	}
	if id, name, ok := ParseRunGUITaskStandby(raw); ok || id != "" || name != "" {
		t.Fatalf("ParseRunGUITaskStandby must ignore body lines, got (%q, %q, %v)", id, name, ok)
	}

	valid := "status: error\nstandby_endpoint_id: ep-real\nreply:\nstandby_endpoint_id: ep-body\n"
	if id, name, ok := ParseRunGUITaskStandby(valid); !ok || id != "ep-real" || name != "ep-real" {
		t.Fatalf("expected header standby with ID fallback, got (%q, %q, %v)", id, name, ok)
	}
}

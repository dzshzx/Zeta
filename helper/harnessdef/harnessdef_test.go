package harnessdef

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestFor(t *testing.T) {
	for in, want := range map[string]Harness{"": Claude, "claude": Claude, "agy": Agy, " Agy ": Agy, "codex": Codex, " Codex ": Codex, "other": Claude} {
		if got := For(in); got != want {
			t.Errorf("For(%q) = %s，应为 %s", in, got.Name(), want.Name())
		}
	}
}

func TestLaunchArgs(t *testing.T) {
	l := Launch{Cwd: "/w", Title: "标题", Session: "s1", Model: "m", Mode: "plan", Effort: "high", SystemPrompt: " extra ",
		Agent: "rev", ExtraDirs: []string{"/a"}, Sandbox: true, AllowAll: true}
	prompt := func(args []string) string {
		for i, a := range args {
			if a == "--append-system-prompt" {
				return args[i+1]
			}
		}
		return ""
	}

	got := Claude.LaunchArgs(l)
	want := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--permission-prompt-tool", "stdio", "--resume", "s1",
		"--allow-dangerously-skip-permissions", "--model", "m", "--permission-mode", "plan", "--effort", "high",
		"--append-system-prompt", prompt(got), "--agent", "rev", "--add-dir", "/a"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Claude Code 的参数：\n%q\n应为\n%q", got, want)
	}
	if p := prompt(got); !strings.Contains(p, "Read tool") || !strings.HasSuffix(p, " extra") {
		t.Errorf("Claude Code 追加的提示：%q", p)
	}

	fork := l
	fork.Session, fork.ForkSource = "", "src"
	got = Claude.LaunchArgs(fork)
	if s := strings.Join(got, " "); !strings.Contains(s, "--resume src --fork-session --name 标题") {
		t.Errorf("分支的参数：%q", got)
	}

	got = Agy.LaunchArgs(l)
	want = []string{"--cwd", "/w", "--resume", "s1", "--model", "m", "--permission-mode", "plan", "--effort", "high",
		"--append-system-prompt", prompt(got), "--title", "标题", "--agent", "rev", "--add-dir", "/a",
		"--sandbox", "--allow-all"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Antigravity 的参数：\n%q\n应为\n%q", got, want)
	}
	if p := prompt(got); !strings.Contains(p, "read_file") {
		t.Errorf("Antigravity 追加的提示：%q", p)
	}

	got = Agy.LaunchArgs(fork)
	if s := strings.Join(got, " "); !strings.Contains(s, "--resume src --fork-session") || strings.Contains(s, "--fork-message-id") {
		t.Errorf("Antigravity 整段分支的参数：%q", got)
	}
	midFork := fork
	midFork.ForkMessageID = "step-1"
	got = Agy.LaunchArgs(midFork)
	if s := strings.Join(got, " "); !strings.Contains(s, "--resume src --fork-session --fork-message-id step-1") {
		t.Errorf("Antigravity 按点分支的参数：%q", got)
	}
	if !Agy.Caps().Fork || !Agy.Caps().ForkAtTurn || Agy.Caps().Rewind {
		t.Errorf("Antigravity 能力应为 Fork=true ForkAtTurn=true Rewind=false：%+v", Agy.Caps())
	}
	if !Claude.Caps().Fork || !Claude.Caps().Rewind {
		t.Errorf("Claude 能力应为 Fork=true Rewind=true：%+v", Claude.Caps())
	}

	got = Codex.LaunchArgs(l)
	want = []string{"--cwd", "/w", "--resume", "s1", "--model", "m", "--permission-mode", "plan", "--effort", "high",
		"--append-system-prompt", prompt(got), "--title", "标题", "--agent", "rev", "--add-dir", "/a"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Codex 的参数：\n%q\n应为\n%q", got, want)
	}
	if p := prompt(got); !strings.Contains(p, "view_image") {
		t.Errorf("Codex 追加的提示：%q", p)
	}
	got = Codex.LaunchArgs(fork)
	if s := strings.Join(got, " "); !strings.Contains(s, "--resume src --fork-session") {
		t.Errorf("Codex 分支的参数：%q", got)
	}
	if !Codex.Caps().Fork || Codex.Caps().Rewind {
		t.Errorf("Codex 能力应为 Fork=true Rewind=false：%+v", Codex.Caps())
	}
	if !Codex.Caps().DollarSkillTrigger || Claude.Caps().DollarSkillTrigger || Agy.Caps().DollarSkillTrigger {
		t.Errorf("DollarSkillTrigger 仅应由 Codex 启用：claude=%v agy=%v codex=%v",
			Claude.Caps().DollarSkillTrigger, Agy.Caps().DollarSkillTrigger, Codex.Caps().DollarSkillTrigger)
	}
}

func TestInfo(t *testing.T) {
	for _, h := range All {
		info := h.Info()
		if info.Name != h.Name() || info.Names.Title != h.DisplayName() {
			t.Errorf("%s 的名字：%+v", h.Name(), info.Names)
		}
		if info.Login != sessionproto.LoginCodeWithState && info.Login != sessionproto.LoginCodeOrURL {
			t.Errorf("%s 的登录码格式：%q", h.Name(), info.Login)
		}
		checkCaps(t, h, info)
		checkModes(t, info)
		checkTools(t, info)
		checkSubagentModels(t, info)
	}
}

func checkCaps(t *testing.T, h Harness, info sessionproto.HarnessInfo) {
	t.Helper()
	if !reflect.DeepEqual(info.Caps, h.Caps().HarnessCaps) {
		t.Errorf("%s 的能力没照 Caps：%+v", info.Name, info.Caps)
	}
	fixed := info.Caps.Effort == sessionproto.EffortFixed
	if !fixed && info.Caps.Effort != sessionproto.EffortPerModel {
		t.Errorf("%s 的思考强度分档：%q", info.Name, info.Caps.Effort)
	}
	if fixed != (len(info.Caps.EffortLevels) > 0) {
		t.Errorf("%s 的思考强度档位和分档对不上：%+v", info.Name, info.Caps)
	}
	if (info.Files.MemoryIndex != "") != info.Caps.AutoMemory {
		t.Errorf("%s 的记忆索引和自动记忆对不上", info.Name)
	}
	if (info.RuleExample != "") != info.Caps.PermissionRules {
		t.Errorf("%s 的规则举例（%q）和工具权限表能力（%v）对不上", info.Name, info.RuleExample, info.Caps.PermissionRules)
	}
	hasHooksPage := slices.Contains(info.Caps.Pages, sessionproto.PageAgyHooks)
	if hasHooksPage != (len(info.HookEvents) > 0) {
		t.Errorf("%s 的钩子页和 HookEvents 对不上：pages=%v events=%d", info.Name, info.Caps.Pages, len(info.HookEvents))
	}
	if hasHooksPage && info.Caps.HookToggle != sessionproto.HookTogglePerEntry && info.Caps.HookToggle != sessionproto.HookToggleGlobal {
		t.Errorf("%s 的 HookToggle 非法：%q", info.Name, info.Caps.HookToggle)
	}
	if hasHooksPage && (info.Files.Hooks == "" || info.Files.ProjectHooks == "") {
		t.Errorf("%s 启用了钩子页但缺少 Hooks/ProjectHooks 路径：%+v", info.Name, info.Files)
	}
}

func checkModes(t *testing.T, info sessionproto.HarnessInfo) {
	t.Helper()
	if !slices.ContainsFunc(info.PermissionModeOptions, func(o sessionproto.HarnessOption) bool { return o.Value == info.DefaultMode }) {
		t.Errorf("%s 的默认模式 %q 不在模式表里", info.Name, info.DefaultMode)
	}
	for _, opt := range info.PermissionModeOptions {
		checkLabel(t, info.Name+" 的模式 "+opt.Value, opt.Label, opt.LabelCode)
		if opt.Risk == "" {
			t.Errorf("%s 的模式 %q 缺少风险等级", info.Name, opt.Value)
		}
	}
	if (len(info.ToolPermissionOptions) > 0) != info.Caps.ToolPermission {
		t.Errorf("%s 的工具放行档位和能力对不上", info.Name)
	}
	for _, opt := range info.ToolPermissionOptions {
		checkLabel(t, info.Name+" 的工具放行 "+opt.Value, opt.Label, opt.LabelCode)
	}
	if (len(info.AutoCompactLimitScopes) > 0) != info.Caps.AutoCompactLimit {
		t.Errorf("%s 的自动压缩计数范围和能力对不上", info.Name)
	}
	for _, opt := range info.AutoCompactLimitScopes {
		checkLabel(t, info.Name+" 的压缩范围 "+opt.Value, opt.Label, opt.LabelCode)
	}
}

func checkTools(t *testing.T, info sessionproto.HarnessInfo) {
	t.Helper()
	names := map[string]bool{}
	for _, tool := range info.Tools {
		if names[tool.Name] {
			t.Errorf("%s 的工具表里 %s 重复", info.Name, tool.Name)
		}
		names[tool.Name] = true
		checkLabel(t, info.Name+" 的工具 "+tool.Name, tool.Label, tool.LabelCode)
	}
	if !slices.ContainsFunc(info.Tools, func(tool sessionproto.HarnessTool) bool { return tool.Common }) {
		t.Errorf("%s 没有常用工具", info.Name)
	}
}

func checkSubagentModels(t *testing.T, info sessionproto.HarnessInfo) {
	t.Helper()
	models := info.SubagentModels
	if len(models) == 0 || models[0].Value != "" {
		t.Fatalf("%s 的 Subagent 模型表：%+v", info.Name, models)
	}
	if info.Name == sessionproto.HarnessCodex {
		if len(models) != 1 || !info.Caps.SubagentDeviceModels || info.Caps.SubagentTools {
			t.Errorf("Codex 应在默认项之后列设备模型，工具权限沿用主对话")
		}
	} else if len(models) < 2 || models[1].Value != "inherit" || !info.Caps.SubagentTools {
		t.Errorf("%s 应支持显式继承与工具白名单", info.Name)
	}
	for _, m := range models {
		if m.LabelCode != "" {
			checkLabel(t, info.Name+" 的模型 "+m.Value, m.Label, m.LabelCode)
		} else if m.Label == "" {
			t.Errorf("%s 的模型 %q 没有叫法", info.Name, m.Value)
		}
	}
}

func checkLabel(t *testing.T, what, label, code string) {
	t.Helper()
	if _, _, ok := locales.Catalog.Message("", code); !ok {
		t.Errorf("%s 的种类码 %q 不在核心文字表里", what, code)
	}
	if label != (locales.Msg{Key: code}).In("") {
		t.Errorf("%s 的叫法 %q 不是源语言的那句", what, label)
	}
}

func TestToolNamesAreUnique(t *testing.T) {
	seen := map[string]string{}
	for _, h := range All {
		for _, tool := range h.Tools() {
			if prev, ok := seen[tool.Name]; ok {
				t.Fatalf("%s 的 %s 和 %s 的重名", h.Name(), tool.Name, prev)
			}
			seen[tool.Name] = h.Name()
			if tool.Kind == "" {
				t.Fatalf("%s 没有类别", tool.Name)
			}
			if got, ok := ToolNamed(tool.Name); !ok || got.Kind != tool.Kind {
				t.Fatalf("ToolNamed(%s) = %+v", tool.Name, got)
			}
		}
	}
}

func TestClaude21337Capabilities(t *testing.T) {
	info := Claude.Info()
	if !slices.ContainsFunc(info.PermissionModeOptions, func(o sessionproto.HarnessOption) bool { return o.Value == "dontAsk" }) {
		t.Fatalf("Claude 权限模式缺少 dontAsk：%v", info.PermissionModeOptions)
	}
	foundHaiku := false
	for _, e := range info.ModelEfforts {
		if e.Match == "haiku" {
			foundHaiku = true
			want := []string{"low", "medium", "high", "xhigh", "max"}
			if !slices.Equal(e.Levels, want) {
				t.Fatalf("Haiku 思考强度档位 = %v，期望 %v", e.Levels, want)
			}
		}
	}
	if !foundHaiku {
		t.Fatal("ModelEfforts 缺少 haiku 条目")
	}
	newTools := []string{
		"SendMessage", "ToolSearch", "TaskStop", "TaskOutput", "ListAgents",
		"ScheduleWakeup", "Monitor", "Workflow", "EnterPlanMode", "EnterWorktree",
		"ExitWorktree", "LSP", "CronCreate", "CronDelete", "CronList",
		"SendUserMessage", "PowerShell", "RemoteTrigger",
	}
	for _, name := range newTools {
		if _, ok := ToolNamed(name); !ok {
			t.Errorf("claudeTools 缺少内置工具 %s", name)
		}
	}
}

func TestPermissionRulesCapAndTracksTask(t *testing.T) {
	if !Claude.Caps().PermissionRules || !Agy.Caps().PermissionRules || Codex.Caps().PermissionRules {
		t.Fatalf("PermissionRules 能力位异常：claude=%v agy=%v codex=%v",
			Claude.Caps().PermissionRules, Agy.Caps().PermissionRules, Codex.Caps().PermissionRules)
	}
	for _, name := range []string{"Bash", "Monitor", "Agent", "Task", "Workflow", "run_command", "invoke_subagent", "run_workflow", "exec_command", "shell", "spawn_agent"} {
		tool, ok := ToolNamed(name)
		if !ok || !tool.TracksTask() {
			t.Errorf("工具 %s 应标记为可发起后台任务：ok=%v tool=%+v", name, ok, tool)
		}
	}
	for _, name := range []string{"Read", "read_file", "apply_patch", "view_image"} {
		tool, ok := ToolNamed(name)
		if !ok || tool.TracksTask() {
			t.Errorf("工具 %s 不应标记为可发起后台任务：ok=%v tool=%+v", name, ok, tool)
		}
	}
}

func TestCodexModes(t *testing.T) {
	// 空串是没指定，不能变成一种；旧名字换成等价的逐项写法，自动审批不因此变成照设置（没设时是完全访问）
	const review, full = "approval_policy=on-request,approvals_reviewer=auto_review", "approval_policy=never,sandbox_mode=danger-full-access"
	for old, want := range map[string]string{
		"": "", "danger-full-access": full, "bypassPermissions": full,
		"read-only": review, "on-request": review, "full-auto": review,
		"default": review, "plan": review, "auto": review, "bogus": "bogus", "config": "config", review: review,
	} {
		if got := Codex.NormalizeMode(old); got != want {
			t.Fatalf("Codex.NormalizeMode(%q) = %q, want %q", old, got, want)
		}
	}
	if _, ok := NormalizeCodexMode("bogus"); ok {
		t.Fatal("NormalizeCodexMode(bogus) 应失败")
	}
	for old, now := range codexModeAliases {
		if got, ok := NormalizeCodexMode(now); !ok || got != now {
			t.Fatalf("%q 换成的 %q 不是能用的模式", old, now)
		}
	}
	if _, ok := NormalizeCodexMode(CodexModeAsk); !ok {
		t.Fatal("CodexModeAsk 不是能用的模式")
	}
}

func TestCodexPermissions(t *testing.T) {
	granular := map[string]any{"granular": map[string]any{"rules": true}}
	for _, tc := range []struct {
		name                       string
		approval                   any
		reviewer, sandbox, profile string
		want                       [3]string // 审批策略、审批方、沙箱
		auto                       bool
	}{
		{"没设", nil, "", "", "", [3]string{"never", "user", "danger-full-access"}, true},
		{"内置权限档优先于 sandbox_mode", "on-request", "user", "danger-full-access", ":workspace", [3]string{"on-request", "user", "workspace-write"}, false},
		{"用户自己定义的权限档", "on-request", "", "danger-full-access", "mine", [3]string{"on-request", "user", "mine"}, false},
		{"按类别细分的审批策略", granular, "", "read-only", "", [3]string{"custom", "user", "read-only"}, false},
		{"审批方的旧名", "on-request", "guardian_subagent", "workspace-write", "", [3]string{"on-request", "auto_review", "workspace-write"}, true},
		{"从不询问又开着沙箱", "never", "auto_review", "workspace-write", "", [3]string{"never", "auto_review", "workspace-write"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CodexPermissions(tc.approval, tc.reviewer, tc.sandbox, tc.profile)
			if got[CodexKeyApproval] != tc.want[0] || got[CodexKeyReviewer] != tc.want[1] || got[CodexKeySandbox] != tc.want[2] {
				t.Fatalf("CodexPermissions = %v，应为 %v", got, tc.want)
			}
			if CodexAutoApproves(got) != tc.auto {
				t.Fatalf("CodexAutoApproves(%v) = %v", got, !tc.auto)
			}
		})
	}
}

func TestInfosSortedByTitle(t *testing.T) {
	var titles, names []string
	for _, info := range Infos() {
		titles = append(titles, strings.ToLower(info.Names.Title))
	}
	for _, h := range All {
		names = append(names, h.Name())
	}
	if !slices.IsSorted(titles) {
		t.Errorf("Infos 没按界面名排：%v", titles)
	}
	if names[0] != Default.Name() {
		t.Errorf("All 第一个应是默认工具 %s：%v", Default.Name(), names)
	}
}

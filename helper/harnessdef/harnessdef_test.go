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

// 两种工具各自的参数写法：同一份 Launch，只取自己认的项，顺序固定。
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
		"--append-system-prompt", prompt(got), "--title", "标题", "--agent", "rev", "--add-dir", "/a",
		"--sandbox"}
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

// 描述自洽：能力照 Caps，叫法的种类码都在核心文字表里，各张表彼此对得上。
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

// checkCaps：能力照 Caps，思考强度的分档自洽，有记忆索引的才有自动记忆。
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

// checkModes：默认模式在模式表里，结构化选项与模式表顺序一致，有默认工具放行的才有它的档位。
func checkModes(t *testing.T, info sessionproto.HarnessInfo) {
	t.Helper()
	if !slices.Contains(info.PermissionModes, info.DefaultMode) {
		t.Errorf("%s 的默认模式 %q 不在模式表里", info.Name, info.DefaultMode)
	}
	if len(info.PermissionModeOptions) != len(info.PermissionModes) {
		t.Errorf("%s 的 PermissionModeOptions(%d) 与 PermissionModes(%d) 长度不一致",
			info.Name, len(info.PermissionModeOptions), len(info.PermissionModes))
	}
	for i, opt := range info.PermissionModeOptions {
		if i < len(info.PermissionModes) && opt.Value != info.PermissionModes[i] {
			t.Errorf("%s 的模式选项[%d] %q 与 PermissionModes %q 不一致", info.Name, i, opt.Value, info.PermissionModes[i])
		}
		checkLabel(t, info.Name+" 的模式 "+opt.Value, opt.Label, opt.LabelCode)
		if opt.Risk == "" {
			t.Errorf("%s 的模式 %q 缺少风险等级", info.Name, opt.Value)
		}
	}
	for _, opt := range info.ApprovalPolicies {
		checkLabel(t, info.Name+" 的审批策略 "+opt.Value, opt.Label, opt.LabelCode)
	}
	for _, opt := range info.ApprovalsReviewers {
		checkLabel(t, info.Name+" 的审批人 "+opt.Value, opt.Label, opt.LabelCode)
	}
	for _, opt := range info.SandboxModes {
		checkLabel(t, info.Name+" 的沙箱模式 "+opt.Value, opt.Label, opt.LabelCode)
	}
	if (len(info.ToolPermissions) > 0) != info.Caps.ToolPermission {
		t.Errorf("%s 的工具放行档位和能力对不上", info.Name)
	}
	if len(info.ToolPermissionOptions) != len(info.ToolPermissions) {
		t.Errorf("%s 的 ToolPermissionOptions(%d) 与 ToolPermissions(%d) 长度不一致",
			info.Name, len(info.ToolPermissionOptions), len(info.ToolPermissions))
	}
	for i, opt := range info.ToolPermissionOptions {
		if i < len(info.ToolPermissions) && opt.Value != info.ToolPermissions[i] {
			t.Errorf("%s 的工具放行选项[%d] %q 与 ToolPermissions %q 不一致", info.Name, i, opt.Value, info.ToolPermissions[i])
		}
		checkLabel(t, info.Name+" 的工具放行 "+opt.Value, opt.Label, opt.LabelCode)
	}
	if (len(info.AutoCompactLimitScopes) > 0) != info.Caps.AutoCompactLimit {
		t.Errorf("%s 的自动压缩计数范围和能力对不上", info.Name)
	}
	for _, opt := range info.AutoCompactLimitScopes {
		checkLabel(t, info.Name+" 的压缩范围 "+opt.Value, opt.Label, opt.LabelCode)
	}
}

// checkTools：工具名不重复，至少有一个常用工具，叫法都是核心文字表里的源语言。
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

// checkSubagentModels：头两项是不写和跟随主对话，有种类码的照文字表，没有的不能没叫法。
func checkSubagentModels(t *testing.T, info sessionproto.HarnessInfo) {
	t.Helper()
	models := info.SubagentModels
	if len(models) < 2 || models[0].Value != "" || models[1].Value != "inherit" {
		t.Errorf("%s 的 Subagent 模型表：%+v", info.Name, models)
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

// 两种工具的工具调用名不重名（ToolNamed 合起来查），表里每一项都有类别。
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
	if !slices.Contains(info.PermissionModes, "dontAsk") {
		t.Fatalf("Claude 权限模式缺少 dontAsk：%v", info.PermissionModes)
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

func TestCodexModeMappingSymmetry(t *testing.T) {
	info := Codex.Info()
	if !info.HasOrthogonalPermissions() {
		t.Fatal("Codex 应声明正交权限选项")
	}
	if Claude.Info().HasOrthogonalPermissions() || Agy.Info().HasOrthogonalPermissions() {
		t.Fatal("Claude/Agy 不应声明正交权限选项")
	}
	for _, mode := range info.PermissionModes {
		ap, reviewer := CodexModeToPolicy(mode)
		if back := CodexPolicyToMode(ap, reviewer); back != mode {
			t.Fatalf("CodexPolicyToMode(%q, %q) = %q, want %q", ap, reviewer, back, mode)
		}
	}
	for _, tc := range []struct{ approval, reviewer, want string }{
		{"", "", ""},
		{"", CodexReviewerAuto, CodexModeAutoReview},
		{"", CodexReviewerUser, CodexModeOnRequest},
		{CodexApprovalNever, CodexReviewerAuto, CodexModeNever},
	} {
		if got := CodexPolicyToMode(tc.approval, tc.reviewer); got != tc.want {
			t.Fatalf("CodexPolicyToMode(%q, %q) = %q, want %q", tc.approval, tc.reviewer, got, tc.want)
		}
	}
	// 旧档名换成不比原来宽的审批方式；空串是没指定，不能变成一种
	for old, want := range map[string]string{
		"": "", "read-only": CodexModeOnRequest, "full-auto": CodexModeAutoReview, "danger-full-access": CodexModeNever,
		"default": CodexModeOnRequest, "plan": CodexModeOnRequest, "auto": CodexModeAutoReview, "bypassPermissions": CodexModeNever,
		"bogus": "bogus",
	} {
		if got := Codex.NormalizeMode(old); got != want {
			t.Fatalf("Codex.NormalizeMode(%q) = %q, want %q", old, got, want)
		}
	}
	if _, ok := NormalizeCodexMode("bogus"); ok {
		t.Fatal("NormalizeCodexMode(bogus) 应失败")
	}
}

// Infos 按界面名字母序排（各端列工具都照它），All 的先后不跟着变（钩子认领、探测推荐默认靠它）。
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

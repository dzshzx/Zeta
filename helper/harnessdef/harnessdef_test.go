package harnessdef

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestLookupAndDefaultNew(t *testing.T) {
	if DefaultNew() != Agy {
		t.Fatalf("DefaultNew() = %s, want agy", DefaultNew().Name())
	}
	for in, want := range map[string]Harness{"agy": Agy, " Agy ": Agy, "codex": Codex, " Codex ": Codex} {
		got, err := Lookup(in)
		if err != nil || got != want {
			t.Errorf("Lookup(%q) = (%v, %v)，应为 %s", in, got, err, want.Name())
		}
	}
	for _, bad := range []string{"", " ", "claude", "claude-code", "antigravity", "other"} {
		if got, err := Lookup(bad); err == nil || got != nil {
			t.Errorf("Lookup(%q) 应 fail-closed 报错，实得 (%v, %v)", bad, got, err)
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

	fork := l
	fork.Session, fork.ForkSource = "", "src"

	got := Agy.LaunchArgs(l)
	want := []string{"--cwd", "/w", "--resume", "s1", "--model", "m", "--permission-mode", "plan", "--effort", "high",
		"--append-system-prompt", prompt(got), "--title", "标题", "--agent", "rev", "--add-dir", "/a",
		"--sandbox", "--allow-all"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Antigravity 的参数：\n%q\n应为\n%q", got, want)
	}
	if p := prompt(got); !strings.Contains(p, "read_file") || !strings.HasSuffix(p, " extra") {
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
	if !Agy.Caps().Fork || !Agy.Caps().ForkAtTurn {
		t.Errorf("Antigravity 能力应为 Fork=true ForkAtTurn=true：%+v", Agy.Caps())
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

	wt := Launch{Cwd: "/wt", WorktreeRoot: "/wt"}
	if got := Agy.LaunchArgs(wt); !slices.Contains(got, "--worktree-root") || !slices.Contains(got, "/wt") {
		t.Errorf("Antigravity LaunchArgs 应包含 --worktree-root /wt：%q", got)
	}
	if got := Codex.LaunchArgs(wt); !slices.Contains(got, "--worktree-root") || !slices.Contains(got, "/wt") {
		t.Errorf("Codex LaunchArgs 应包含 --worktree-root /wt：%q", got)
	}
	if !Codex.Caps().Fork {
		t.Errorf("Codex 能力应为 Fork=true：%+v", Codex.Caps())
	}
	if !Codex.Caps().DollarSkillTrigger || Agy.Caps().DollarSkillTrigger {
		t.Errorf("DollarSkillTrigger 仅应由 Codex 启用：agy=%v codex=%v",
			Agy.Caps().DollarSkillTrigger, Codex.Caps().DollarSkillTrigger)
	}
	if Agy.Caps().NextSuggestion != NextSuggestionInlinePrompt || Codex.Caps().NextSuggestion != NextSuggestionBridgeSample {
		t.Errorf("NextSuggestion 能力位异常：agy=%v codex=%v",
			Agy.Caps().NextSuggestion, Codex.Caps().NextSuggestion)
	}
}

func TestInfo(t *testing.T) {
	for _, h := range All {
		info := h.Info()
		if info.Name != h.Name() || info.Names.Title != h.DisplayName() {
			t.Errorf("%s 的名字：%+v", h.Name(), info.Names)
		}
		if info.Login != sessionproto.LoginCodeOrURL {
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
	if info.Caps.Effort != sessionproto.EffortPerModel {
		t.Errorf("%s 的思考强度分档：%q", info.Name, info.Caps.Effort)
	}
	if (info.RuleExample != "") != info.Caps.PermissionRules {
		t.Errorf("%s 的规则举例（%q）和工具权限表能力（%v）对不上", info.Name, info.RuleExample, info.Caps.PermissionRules)
	}
	hasHooksPage := slices.Contains(info.Caps.Pages, sessionproto.PageHooks)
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

func TestPermissionRulesCapAndTracksTask(t *testing.T) {
	if !Agy.Caps().PermissionRules || Codex.Caps().PermissionRules {
		t.Fatalf("PermissionRules 能力位异常：agy=%v codex=%v",
			Agy.Caps().PermissionRules, Codex.Caps().PermissionRules)
	}
	for _, name := range []string{"run_command", "invoke_subagent", "run_workflow", "schedule", "exec_command", "shell", "spawn_agent"} {
		tool, ok := ToolNamed(name)
		if !ok || !tool.TracksTask() {
			t.Errorf("工具 %s 应标记为可发起后台任务：ok=%v tool=%+v", name, ok, tool)
		}
	}
	for _, name := range []string{"read_file", "apply_patch", "view_image"} {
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
		"": "", "danger-full-access": full,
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
			got := CodexPermissionsWithDefault(tc.approval, tc.reviewer, tc.sandbox, tc.profile, false)
			if got[CodexKeyApproval] != tc.want[0] || got[CodexKeyReviewer] != tc.want[1] || got[CodexKeySandbox] != tc.want[2] {
				t.Fatalf("CodexPermissionsWithDefault = %v，应为 %v", got, tc.want)
			}
			if CodexAutoApproves(got) != tc.auto {
				t.Fatalf("CodexAutoApproves(%v) = %v", got, !tc.auto)
			}
		})
	}
}

func TestCodexPermissionsWithDefaultAutoReview(t *testing.T) {
	granular := map[string]any{"granular": map[string]any{"rules": true}}
	for _, tc := range []struct {
		name                       string
		approval                   any
		reviewer, sandbox, profile string
		eligible                   bool
		wantReviewer               string
		wantAuto                   bool
	}{
		{"合规 workspace-write 默认 auto_review", "on-request", "", "workspace-write", "", true, "auto_review", true},
		{"合规内置 :workspace 默认 auto_review", "on-request", "", "danger-full-access", ":workspace", true, "auto_review", true},
		{"合规 granular + workspace-write 默认 auto_review", granular, "", "workspace-write", "", true, "auto_review", true},
		{"显式 user 不被默认覆盖", "on-request", "user", "workspace-write", "", true, "user", false},
		{"无资格时回落 user", "on-request", "", "workspace-write", "", false, "user", false},
		{"read-only 不默认 auto_review", "on-request", "", "read-only", "", true, "user", false},
		{"never 不默认 auto_review", "never", "", "workspace-write", "", true, "user", false},
		{"自定义命名权限档不默认 auto_review", "on-request", "", "workspace-write", "mine", true, "user", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CodexPermissionsWithDefault(tc.approval, tc.reviewer, tc.sandbox, tc.profile, tc.eligible)
			if got[CodexKeyReviewer] != tc.wantReviewer {
				t.Fatalf("reviewer = %q, want %q (all=%v)", got[CodexKeyReviewer], tc.wantReviewer, got)
			}
			if CodexAutoApproves(got) != tc.wantAuto {
				t.Fatalf("CodexAutoApproves(%v) = %v, want %v", got, !tc.wantAuto, tc.wantAuto)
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
	if names[0] != DefaultNew().Name() {
		t.Errorf("All 第一个应是默认工具 %s：%v", DefaultNew().Name(), names)
	}
}

func TestSwarmToolNamespaceRecognition(t *testing.T) {
	for _, tc := range []struct {
		in   string
		base string
		want bool
	}{
		{"swarm", "swarm", true},
		{"default_api:swarm", "swarm", true},
		{"default_api:post_message", "post_message", true},
		{"default_api:read_board", "read_board", true},
		{"default_api:swarm_wait", "swarm_wait", true},
		{"remote_ns:swarm", "swarm", true},
		{":swarm", "", false},
		{"bad/ns:swarm", "", false},
		{"default_api:read_file", "", false},
	} {
		gotBase, gotOK := SwarmBaseName(tc.in)
		if gotOK != tc.want || gotBase != tc.base || IsSwarmTool(tc.in) != tc.want {
			t.Errorf("SwarmBaseName(%q) = (%q, %v), want (%q, %v)", tc.in, gotBase, gotOK, tc.base, tc.want)
		}
	}
}

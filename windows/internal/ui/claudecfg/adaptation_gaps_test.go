package claudecfg

import (
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// Claude Code 钩子页：全局开关（disableAllHooks）、隐藏单条开关与名称字段、支持 25 种生命周期事件与任意事件填写 Matcher。
func TestClaudeHooksGlobalToggleAndEvents(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessClaude})
	f.serve.Write(t, ".claude/settings.json", `{
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo pre"}]}
    ]
  }
}`)
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyHooks()))
	f.see("PreToolUse#1", "echo pre", locales.ClaudecfgHooksGlobalEnable())

	// 仅有顶部的全局开关，没有单条钩子的独立开关
	if got := f.switchNames(); !slices.Equal(got, []string{locales.ClaudecfgHooksGlobalEnable()}) {
		t.Fatalf("Claude Code 钩子页应仅有全局开关：%q", got)
	}
	if !f.switchOn(locales.ClaudecfgHooksGlobalEnable()) {
		t.Fatal("初始全局钩子开关应开启")
	}

	f.press(locales.ClaudecfgHooksGlobalEnable())
	if f.switchOn(locales.ClaudecfgHooksGlobalEnable()) {
		t.Fatal("关闭后全局开关仍开着")
	}
	if raw := f.serve.Read(".claude/settings.json"); !strings.Contains(raw, `"disableAllHooks": true`) {
		t.Fatalf("应写入 disableAllHooks=true：%s", raw)
	}

	f.press(locales.ClaudecfgHooksGlobalEnable())
	if !f.switchOn(locales.ClaudecfgHooksGlobalEnable()) {
		t.Fatal("重开后全局开关仍关着")
	}
	if raw := f.serve.Read(".claude/settings.json"); strings.Contains(raw, `"disableAllHooks"`) {
		t.Fatalf("重开后应移除 disableAllHooks：%s", raw)
	}

	// 核对 25 种事件全部可供选择
	if got := hookEvents(f.page.harness()); len(got) != 25 || !slices.Equal(got, sessionproto.ClaudeHookEvents) {
		t.Fatalf("Claude 钩子事件清单异常：len=%d got=%v", len(got), got)
	}

	f.click(locales.ClaudecfgAgyHookAdd())
	if _, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ClaudecfgAgyHookFieldName()); ok {
		t.Fatal("全局开关模式下添加弹窗不应显示名称输入框")
	}
	f.pick(locales.ClaudecfgAgyHookFieldEvent(), "FileChanged")
	f.typeInto(locales.ClaudecfgAgyHookFieldMatcher(), "*.go")
	f.typeInto(locales.ClaudecfgAgyHookFieldCommand(), "echo changed")
	f.click(locales.CommonSave())

	f.see("FileChanged#1", "echo changed")
	raw := f.serve.Read(".claude/settings.json")
	if !strings.Contains(raw, `"FileChanged"`) || !strings.Contains(raw, `"matcher": "*.go"`) || !strings.Contains(raw, `"command": "echo changed"`) {
		t.Fatalf("新增 FileChanged 钩子未正确写入：%s", raw)
	}

	f.press(locales.ClaudecfgEditItem("FileChanged#1"))
	f.page.hooks.draft.Command = "echo changed-v2"
	f.click(locales.CommonSave())
	f.see("echo changed-v2")

	f.press(locales.ClaudecfgDeleteItem("FileChanged#1"))
	f.clickButtonN(locales.CommonDelete(), 0)
	if f.tt.HasText("FileChanged#1") {
		t.Fatalf("删除后 FileChanged#1 仍在列表里：%q", f.tt.Texts())
	}
}

// Codex 钩子页与插件页：跟随 Codex 工具描述（14 种事件 + 全局开关），插件页透传 harness=codex 且文案无 Antigravity 硬编码。
func TestCodexHooksAndPluginsPages(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	f.see(locales.ClaudecfgAgyHooks(), locales.ClaudecfgAgyPlugins())

	if got := hookEvents(f.page.harness()); len(got) != 14 || !slices.Equal(got, sessionproto.CodexHookEvents) {
		t.Fatalf("Codex 钩子事件清单异常：len=%d got=%v", len(got), got)
	}

	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyHooks()))
	if got := f.switchNames(); !slices.Equal(got, []string{locales.ClaudecfgHooksGlobalEnable()}) {
		t.Fatalf("Codex 钩子页应有全局开关：%q", got)
	}
	f.click(locales.ClaudecfgAgyHookAdd())
	f.pick(locales.ClaudecfgAgyHookFieldEvent(), "PreModelRequest")
	f.typeInto(locales.ClaudecfgAgyHookFieldCommand(), "echo codex-hook")
	f.click(locales.CommonSave())
	f.see("PreModelRequest#1", "echo codex-hook")
	if raw := f.serve.Read(".codex/hooks.json"); !strings.Contains(raw, `"PreModelRequest"`) || !strings.Contains(raw, `"echo codex-hook"`) {
		t.Fatalf("Codex hooks.json 未正确写入：%s", raw)
	}

	f.press(locales.ClaudecfgHooksGlobalEnable())
	if f.switchOn(locales.ClaudecfgHooksGlobalEnable()) {
		t.Fatal("Codex 关闭全局钩子后开关应关闭")
	}
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "hooks = false") {
		t.Fatalf("Codex 关闭全局钩子应写入 config.toml：%s", raw)
	}
	f.press(locales.WidgetBack())

	// 插件页：脚本验证 RPC 携带 harness=codex，且界面文案不硬编码 agy/Antigravity
	a := &fakeAgy{plugins: []coreapi.AgyPlugin{{Name: "codex-lint", Version: "0.2.0", Description: "代码检查", Enabled: true}}}
	f.script(a.answer)
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgyPlugins()))
	f.see("codex-lint", "0.2.0 · 代码检查")
	for _, txt := range f.tt.Texts() {
		if strings.Contains(txt, "agy") || strings.Contains(txt, "Antigravity") {
			t.Errorf("插件页文案不应硬编码 Antigravity/agy：%q", txt)
		}
	}
	f.press(locales.ClaudecfgEnableItem("codex-lint"))
	if m, p := a.last(t); m != "config.plugins.setEnabled" || p != `{"enabled":false,"harness":"codex","name":"codex-lint"}` {
		t.Errorf("Codex 停用插件参数异常：%s %s", m, p)
	}
}

// Codex Subagent 编辑页：Caps.Effort 是 per_model、Caps.EffortLevels 为空，思考强度下拉照工具描述里的工具级菜单（EffortMenu，不含 none）。
func TestCodexSubagentEffortMenu(t *testing.T) {
	codex := builtin(t, sessionproto.HarnessCodex)
	if !codex.Caps.SubagentEffort || len(codex.Caps.EffortLevels) != 0 {
		t.Fatalf("前置条件异常：SubagentEffort=%v EffortLevels=%v", codex.Caps.SubagentEffort, codex.Caps.EffortLevels)
	}
	want := []string{"low", "medium", "high", "xhigh", "max"}
	got := agentEfforts(codex.EffortMenu)
	if len(got) != len(want)+1 {
		t.Fatalf("思考强度档位数不对：got=%d want=%d", len(got), len(want)+1)
	}
	for i, lv := range want {
		if got[i+1].Value != lv {
			t.Errorf("第 %d 档不匹配：got=%q want=%q", i+1, got[i+1].Value, lv)
		}
	}

	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgSubagents()))
	f.press(locales.ClaudecfgAgentNew())
	f.see(locales.ClaudecfgAgentEffort())
	f.pick(locales.ClaudecfgAgentEffort(), locales.ClaudecfgEffortHigh())
	if f.page.agents.draft.effort != "high" {
		t.Fatalf("选中思考强度后 draft.effort=%q，期望 high", f.page.agents.draft.effort)
	}
	if f.tt.HasText(locales.ClaudecfgAllTools()) {
		t.Fatal("Codex 不支持在子代理文件里勾选工具")
	}
	f.page.SetModelChoices([]Model{
		{Value: "astra", Label: "Astra", EffortLevels: []string{"high"}, SupportedEffortLevels: []string{"high", "persistent"}},
		{Value: "luna", Label: "Luna", EffortLevels: []string{"low", "medium"}, DefaultEffort: "medium"},
	}, ModelSourceHarness, false)
	f.pick(locales.ClaudecfgAgentModel(), "Astra")
	if f.page.agents.draft.effort != "high" {
		t.Fatal("换模型时应保留仍可用的强度")
	}
	f.pick(locales.ClaudecfgAgentEffort(), EffortLabel("persistent"))
	if f.page.agents.draft.effort != "persistent" {
		t.Fatal("未选中 Persistent")
	}
	f.pick(locales.ClaudecfgAgentModel(), "Luna")
	if f.page.agents.draft.effort != "medium" {
		t.Fatal("切换到不支持 Persistent 的模型时应采用该模型的默认档位")
	}
}

func TestMemoryAutoDreamToggle(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessClaude})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMemory()))
	f.see(locales.ClaudecfgAutoMemoryEnable(), locales.ClaudecfgAutoDreamEnable())
	if f.switchOn(locales.ClaudecfgAutoDreamEnable()) {
		t.Fatal("未设置时自动整理记忆开关应为关闭")
	}

	f.press(locales.ClaudecfgAutoDreamEnable())
	if !f.switchOn(locales.ClaudecfgAutoDreamEnable()) {
		t.Fatal("打开后自动整理记忆开关应为开启")
	}
	if raw := f.serve.Read(".claude/settings.json"); !strings.Contains(raw, `"autoDreamEnabled": true`) {
		t.Fatalf("settings.json 应写入 autoDreamEnabled=true：%s", raw)
	}

	f.press(locales.ClaudecfgAutoDreamEnable())
	if f.switchOn(locales.ClaudecfgAutoDreamEnable()) {
		t.Fatal("关闭后自动整理记忆开关应为关闭")
	}
	if raw := f.serve.Read(".claude/settings.json"); !strings.Contains(raw, `"autoDreamEnabled": false`) {
		t.Fatalf("settings.json 应写入 autoDreamEnabled=false：%s", raw)
	}
}

func TestPermissionsExtrasReadWrite(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessClaude})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermissions()))
	f.see(
		locales.ClaudecfgPermAdvanced(),
		locales.ClaudecfgPermDisableBypass(),
		locales.ClaudecfgPermAdditionalDirs(),
		locales.ClaudecfgPermAutoMode(),
		locales.ClaudecfgPermNotConfigured(),
	)

	// 1. 禁用跳过权限模式开关
	if f.switchOn(locales.ClaudecfgPermDisableBypass()) {
		t.Fatal("初始不应开启禁用跳过权限模式")
	}
	f.press(locales.ClaudecfgPermDisableBypass())
	if !f.switchOn(locales.ClaudecfgPermDisableBypass()) {
		t.Fatal("开启后开关应为打开")
	}
	if raw := f.serve.Read(".claude/settings.json"); !strings.Contains(raw, `"disableBypassPermissionsMode": "disable"`) {
		t.Fatalf("未写入 disableBypassPermissionsMode：%s", raw)
	}
	f.press(locales.ClaudecfgPermDisableBypass())
	if f.switchOn(locales.ClaudecfgPermDisableBypass()) {
		t.Fatal("关闭后开关应为关闭")
	}
	if raw := f.serve.Read(".claude/settings.json"); strings.Contains(raw, `"disableBypassPermissionsMode"`) {
		t.Fatalf("关闭后应移除 disableBypassPermissionsMode：%s", raw)
	}

	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermAdditionalDirs()))
	f.page.perm.dirsEdit.text = "/opt/shared\n/tmp/data\n"
	f.refresh()
	f.click(locales.CommonSave())
	f.see(locales.ClaudecfgPermAdditionalDirsCount(2))
	if raw := f.serve.Read(".claude/settings.json"); !strings.Contains(raw, `"/opt/shared"`) || !strings.Contains(raw, `"/tmp/data"`) {
		t.Fatalf("未写入 additionalDirectories：%s", raw)
	}
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermAdditionalDirs()))
	f.page.perm.dirsEdit.text = ""
	f.refresh()
	f.click(locales.CommonSave())
	if raw := f.serve.Read(".claude/settings.json"); strings.Contains(raw, `"additionalDirectories"`) {
		t.Fatalf("清空后应移除 additionalDirectories：%s", raw)
	}

	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermAutoMode()))
	f.page.perm.autoModeEdit.allow = "Read\nGlob"
	f.page.perm.autoModeEdit.environment = "CI=true"
	f.page.perm.autoModeEdit.hardDeny = "rm -rf /"
	f.page.perm.autoModeEdit.softDeny = "git push"
	f.refresh()
	f.click(locales.CommonSave())
	f.see(locales.ClaudecfgPermAutoModeSummary(2, 1, 1, 1))
	raw := f.serve.Read(".claude/settings.json")
	for _, want := range []string{`"autoMode"`, `"Read"`, `"Glob"`, `"CI=true"`, `"rm -rf /"`, `"git push"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("autoMode 写入缺少 %s：%s", want, raw)
		}
	}

	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermAutoMode()))
	f.page.perm.autoModeEdit.allow = ""
	f.page.perm.autoModeEdit.environment = ""
	f.page.perm.autoModeEdit.hardDeny = ""
	f.page.perm.autoModeEdit.softDeny = ""
	f.refresh()
	f.click(locales.CommonSave())
	if raw := f.serve.Read(".claude/settings.json"); strings.Contains(raw, `"autoMode"`) {
		t.Fatalf("全空保存后应清除 autoMode：%s", raw)
	}

	// Antigravity 无 PermissionExtras，不显示高级权限设置
	agy := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
	agy.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermissions()))
	if agy.tt.HasText(locales.ClaudecfgPermAdvanced()) {
		t.Fatalf("Antigravity 不应显示高级权限设置：%q", agy.tt.Texts())
	}
}

// Codex 新对话默认：自动压缩阈值（含非预设原值展示）与自动压缩计数范围读写及清空。
func TestCodexAutoCompactLimit(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	f.see(locales.ClaudecfgAutoCompactLimit(), locales.ClaudecfgAutoCompactScope())

	f.see(locales.ClaudecfgAutoCompactNeedsWindow())
	f.pick(locales.ClaudecfgContextWindow(), "800K")
	f.pick(locales.ClaudecfgAutoCompactLimit(), locales.ClaudecfgAutoCompactChoice(80, "640K"))
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "model_auto_compact_token_limit = 640000") {
		t.Fatalf("未写入自动压缩阈值：%s", raw)
	}

	f.pick(locales.ClaudecfgAutoCompactScope(), corelocales.HarnessCodexCompactScopeBodyAfterPrefix())
	raw := f.serve.Read(".codex/config.toml")
	if !strings.Contains(raw, "model_auto_compact_token_limit = 640000") ||
		!strings.Contains(raw, "model_auto_compact_token_limit_scope = ") ||
		!strings.Contains(raw, "body_after_prefix") {
		t.Fatalf("未写入自动压缩计数范围或丢失阈值：%s", raw)
	}

	// 修改计数范围后，阈值仍随窗口大小变化。
	f.pick(locales.ClaudecfgContextWindow(), "400K")
	f.see(locales.ClaudecfgAutoCompactChoice(80, "320K"))
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "model_auto_compact_token_limit = 320000") {
		t.Fatalf("窗口变化后没有按比例更新阈值：%s", raw)
	}

	// 非预设阈值（如 275000）也应展示原值 275K
	f.serve.Write(t, ".codex/config.toml", "model_auto_compact_token_limit = 275000\nmodel_auto_compact_token_limit_scope = \"total\"\n")
	f.page.Load()
	f.see("275K", corelocales.HarnessCodexCompactScopeTotal())
	f.pick(locales.ClaudecfgAutoCompactScope(), corelocales.HarnessCodexCompactScopeBodyAfterPrefix())
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "model_auto_compact_token_limit = 275000") {
		t.Fatalf("修改计数范围后丢失固定阈值：%s", raw)
	}

	f.press(locales.ClaudecfgAutoCompactLimit())
	f.press(locales.ClaudecfgAutoCompactLimitDefault())
	if raw := f.serve.Read(".codex/config.toml"); strings.Contains(raw, "model_auto_compact_token_limit") {
		t.Fatalf("恢复默认后应同步清除自动压缩阈值与范围：%s", raw)
	}

	// Claude Code 无 AutoCompactLimit，不显示这两行
	cl := newFixture(t, Options{Harness: sessionproto.HarnessClaude})
	for _, absent := range []string{locales.ClaudecfgAutoCompactLimit(), locales.ClaudecfgAutoCompactScope()} {
		if cl.tt.HasText(absent) {
			t.Errorf("Claude Code 不应显示 %q：%q", absent, cl.tt.Texts())
		}
	}
}

// Codex 的「默认速度」：选项照模型清单里各模型能用的档位，写进 config.toml 的 service_tier；配置里是当前用不了的档位也照样显示。
func TestCodexDefaultSpeed(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	if f.tt.HasText(locales.ClaudecfgDefaultSpeed()) {
		t.Fatal("没有模型能用别的速度时不该有这一行")
	}
	f.page.SetModelChoices([]Model{{Value: "gpt-6.2-sol", Label: "GPT-6.2 Sol", SpeedTiers: []string{sessionproto.SpeedFast}}}, ModelSourceHarness, false)
	f.see(locales.ClaudecfgDefaultSpeed(), "标准")
	f.pick(locales.ClaudecfgDefaultSpeed(), "Fast")
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "service_tier") || !strings.Contains(raw, sessionproto.SpeedFast) {
		t.Fatalf("没写进 config.toml：%s", raw)
	}
	f.see("Fast")

	f.serve.Write(t, ".codex/config.toml", "service_tier = \"ultrafast\"\n")
	f.page.Load()
	f.see("Ultrafast")
}

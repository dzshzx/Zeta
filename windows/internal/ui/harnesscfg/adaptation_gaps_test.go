package harnesscfg

import (
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// Codex 钩子页与插件页：跟随 Codex 工具描述（14 种事件 + 全局开关），插件页透传 harness=codex 且文案无 Antigravity 硬编码。
func TestCodexHooksAndPluginsPages(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	f.see(locales.HarnesscfgHooks(), locales.HarnesscfgPlugins())

	if got := hookEvents(f.page.harness()); len(got) != 14 || !slices.Equal(got, sessionproto.CodexHookEvents) {
		t.Fatalf("Codex 钩子事件清单异常：len=%d got=%v", len(got), got)
	}

	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgHooks()))
	if got := f.switchNames(); !slices.Equal(got, []string{locales.HarnesscfgHooksGlobalEnable()}) {
		t.Fatalf("Codex 钩子页应有全局开关：%q", got)
	}
	f.click(locales.HarnesscfgHookAdd())
	f.pick(locales.HarnesscfgHookFieldEvent(), "PreModelRequest")
	f.typeInto(locales.HarnesscfgHookFieldCommand(), "echo codex-hook")
	f.click(locales.CommonSave())
	f.see("PreModelRequest#1", "echo codex-hook")
	if raw := f.serve.Read(".codex/hooks.json"); !strings.Contains(raw, `"PreModelRequest"`) || !strings.Contains(raw, `"echo codex-hook"`) {
		t.Fatalf("Codex hooks.json 未正确写入：%s", raw)
	}

	f.press(locales.HarnesscfgHooksGlobalEnable())
	if f.switchOn(locales.HarnesscfgHooksGlobalEnable()) {
		t.Fatal("Codex 关闭全局钩子后开关应关闭")
	}
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "hooks = false") {
		t.Fatalf("Codex 关闭全局钩子应写入 config.toml：%s", raw)
	}
	f.press(locales.WidgetBack())

	// 插件页：脚本验证 RPC 携带 harness=codex，且界面文案不硬编码 agy/Antigravity
	a := &fakeAgy{plugins: []coreapi.Plugin{{Name: "codex-lint", Version: "0.2.0", Description: "代码检查", Enabled: true}}}
	f.script(a.answer)
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgPlugins()))
	f.see("codex-lint", "0.2.0 · 代码检查")
	for _, txt := range f.tt.Texts() {
		if strings.Contains(txt, "agy") || strings.Contains(txt, "Antigravity") {
			t.Errorf("插件页文案不应硬编码 Antigravity/agy：%q", txt)
		}
	}
	f.press(locales.HarnesscfgEnableItem("codex-lint"))
	if m, p := a.last(t); m != "config.plugins.setEnabled" || p != `{"enabled":false,"harness":"codex","name":"codex-lint"}` {
		t.Errorf("Codex 停用插件参数异常：%s %s", m, p)
	}
}

// Codex Subagent 编辑页：Caps.Effort 是 per_model，思考强度下拉照工具描述里的工具级菜单（EffortMenu，不含 none）。
func TestCodexSubagentEffortMenu(t *testing.T) {
	codex := builtin(t, sessionproto.HarnessCodex)
	if !codex.Caps.SubagentEffort {
		t.Fatalf("前置条件异常：SubagentEffort=%v", codex.Caps.SubagentEffort)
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
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgSubagents()))
	f.press(locales.HarnesscfgAgentNew())
	f.see(locales.HarnesscfgAgentEffort())
	f.pick(locales.HarnesscfgAgentEffort(), EffortLabel("high"))
	if f.page.agents.draft.effort != "high" {
		t.Fatalf("选中思考强度后 draft.effort=%q，期望 high", f.page.agents.draft.effort)
	}
	if f.tt.HasText(locales.HarnesscfgAllTools()) {
		t.Fatal("Codex 不支持在子代理文件里勾选工具")
	}
	f.page.SetModelChoices([]Model{
		{Value: "astra", Label: "Astra", EffortLevels: []string{"high"}, SupportedEffortLevels: []string{"high", "persistent"}},
		{Value: "luna", Label: "Luna", EffortLevels: []string{"low", "medium"}, DefaultEffort: "medium"},
	}, ModelSourceHarness, false)
	f.pick(locales.HarnesscfgAgentModel(), "Astra")
	if f.page.agents.draft.effort != "high" {
		t.Fatal("换模型时应保留仍可用的强度")
	}
	f.pick(locales.HarnesscfgAgentEffort(), EffortLabel("persistent"))
	if f.page.agents.draft.effort != "persistent" {
		t.Fatal("未选中 Persistent")
	}
	f.pick(locales.HarnesscfgAgentModel(), "Luna")
	if f.page.agents.draft.effort != "medium" {
		t.Fatal("切换到不支持 Persistent 的模型时应采用该模型的默认档位")
	}
}

// Codex 新对话默认：自动压缩阈值（含非预设原值展示）与自动压缩计数范围读写及清空。
func TestCodexAutoCompactLimit(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	f.see(locales.HarnesscfgAutoCompactLimit(), locales.HarnesscfgAutoCompactScope())

	f.see(locales.HarnesscfgAutoCompactNeedsWindow())
	f.pick(locales.HarnesscfgContextWindow(), "800K")
	f.pick(locales.HarnesscfgAutoCompactLimit(), locales.HarnesscfgAutoCompactChoice(80, "640K"))
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "model_auto_compact_token_limit = 640000") {
		t.Fatalf("未写入自动压缩阈值：%s", raw)
	}

	f.pick(locales.HarnesscfgAutoCompactScope(), corelocales.HarnessCodexCompactScopeBodyAfterPrefix())
	raw := f.serve.Read(".codex/config.toml")
	if !strings.Contains(raw, "model_auto_compact_token_limit = 640000") ||
		!strings.Contains(raw, "model_auto_compact_token_limit_scope = ") ||
		!strings.Contains(raw, "body_after_prefix") {
		t.Fatalf("未写入自动压缩计数范围或丢失阈值：%s", raw)
	}

	// 修改计数范围后，阈值仍随窗口大小变化。
	f.pick(locales.HarnesscfgContextWindow(), "400K")
	f.see(locales.HarnesscfgAutoCompactChoice(80, "320K"))
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "model_auto_compact_token_limit = 320000") {
		t.Fatalf("窗口变化后没有按比例更新阈值：%s", raw)
	}

	// 非预设阈值（如 275000）也应展示原值 275K
	f.serve.Write(t, ".codex/config.toml", "model_auto_compact_token_limit = 275000\nmodel_auto_compact_token_limit_scope = \"total\"\n")
	f.page.Load()
	f.see("275K", corelocales.HarnessCodexCompactScopeTotal())
	f.pick(locales.HarnesscfgAutoCompactScope(), corelocales.HarnessCodexCompactScopeBodyAfterPrefix())
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "model_auto_compact_token_limit = 275000") {
		t.Fatalf("修改计数范围后丢失固定阈值：%s", raw)
	}

	f.press(locales.HarnesscfgAutoCompactLimit())
	f.press(locales.HarnesscfgAutoCompactLimitDefault())
	if raw := f.serve.Read(".codex/config.toml"); strings.Contains(raw, "model_auto_compact_token_limit") {
		t.Fatalf("恢复默认后应同步清除自动压缩阈值与范围：%s", raw)
	}

	// Antigravity 无 AutoCompactLimit，不显示这两行
	agy := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
	for _, absent := range []string{locales.HarnesscfgAutoCompactLimit(), locales.HarnesscfgAutoCompactScope()} {
		if agy.tt.HasText(absent) {
			t.Errorf("Antigravity 不应显示 %q：%q", absent, agy.tt.Texts())
		}
	}
}

// Codex 的「默认速度」：选项照模型清单里各模型能用的档位，写进 config.toml 的 service_tier；配置里是当前用不了的档位也照样显示。
func TestCodexDefaultSpeed(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	if f.tt.HasText(locales.HarnesscfgDefaultSpeed()) {
		t.Fatal("没有模型能用别的速度时不该有这一行")
	}
	f.page.SetModelChoices([]Model{{Value: "gpt-6.2-sol", Label: "GPT-6.2 Sol", SpeedTiers: []string{sessionproto.SpeedFast}}}, ModelSourceHarness, false)
	f.see(locales.HarnesscfgDefaultSpeed(), "标准")
	f.pick(locales.HarnesscfgDefaultSpeed(), "Fast")
	if raw := f.serve.Read(".codex/config.toml"); !strings.Contains(raw, "service_tier") || !strings.Contains(raw, sessionproto.SpeedFast) {
		t.Fatalf("没写进 config.toml：%s", raw)
	}
	f.see("Fast")

	f.serve.Write(t, ".codex/config.toml", "service_tier = \"ultrafast\"\n")
	f.page.Load()
	f.see("Ultrafast")
}

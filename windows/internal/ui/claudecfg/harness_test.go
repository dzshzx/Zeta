package claudecfg

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

// futureDescriptor 是比本版新的核心可能下发的描述：叫法、能力都和编进去的不同，还带着本版不认识的字段和配置页。
// 照 JSON 解出来，和从核心收到的一样走一遍解码。
const futureDescriptor = `{
  "name": "claude",
  "names": {"title": "Foo Code", "short": "Foo", "cli": "Foo CLI", "command": "foo", "nickname": "F"},
  "files": {"instructions": "FOO.md", "config_dir": "~/.foo", "agents": "~/.foo/agents", "skills": "~/.foo/skills", "cache": "~/.foo/cache"},
  "login": "code_or_url",
  "relay": {"protocol": "Foo API", "key_hint": "foo-…", "region": "eu"},
  "rule_example": "shell(ls)",
  "caps": {"rule_files": true, "effort": "fixed", "effort_levels": ["low", "high"],
           "pages": ["agy_hooks", "foo_dashboard"], "time_travel": true},
  "permission_modes": ["default", "plan"],
  "default_mode": "plan",
  "effort_menu": ["low", "high"],
  "subagent_models": [{"value": "", "label": "默认", "label_code": "harnessModelDefault"}, {"value": "turbo", "label": "Turbo"}],
  "tools": [{"name": "shell", "label": "跑命令", "label_code": "harnessToolFromTheFuture", "common": true, "danger": 3}],
  "telemetry": {"enabled": false}
}`

func TestSectionsFollowDescriptorNotName(t *testing.T) {
	var info sessionproto.HarnessInfo
	if err := json.Unmarshal([]byte(futureDescriptor), &info); err != nil {
		t.Fatal(err)
	}
	f := newMemFixture(t, Options{Harness: "claude", Describe: func(string) sessionproto.HarnessInfo { return info }})
	f.see(locales.ClaudecfgAccountAndCLI(), locales.ClaudecfgDefaultsTitle(), locales.ClaudecfgConfigTitle("Foo Code"), "Foo CLI", locales.ClaudecfgRules(), locales.ClaudecfgAgyHooks(), locales.ClaudecfgDefaultEffort())
	for _, absent := range []string{
		locales.ClaudecfgContextTitle(),
		locales.ClaudecfgContextWindow(),
		locales.ClaudecfgAutoCompactLimit(),
		locales.ClaudecfgAutoCompact(),
		locales.ClaudecfgMemory(),
		locales.ClaudecfgAgySidecars(),
		"foo_dashboard",
	} {
		if f.tt.HasText(absent) {
			t.Errorf("描述里没有的不该显示 %q；%q", absent, f.tt.Texts())
		}
	}
	onlyTool := tester.New(t, func() {
		ui.ScrollView().Children(func() {
			ui.Column().Children(func() { f.page.Sections(nil, nil) })
		})
	}, 1280, 1200)
	onlyTool.Frame()
	if onlyTool.HasText(locales.ClaudecfgAutoTitle()) {
		t.Errorf("工具页不应再显示设备级开关 %q；%q", locales.ClaudecfgAutoTitle(), onlyTool.Texts())
	}

	// Subagent 的模型和常用工具两张表照描述；叫法的种类码本版不认识时用描述里的原文
	if got := labels(f.page.agentModelList()); len(got) != 2 || got[0] != "默认" || got[1] != "Turbo" {
		t.Errorf("模型选项：%q", got)
	}
	if got := labels(f.page.agentToolList()); len(got) != 1 || got[0] != "跑命令" {
		t.Errorf("常用工具：%q", got)
	}
	if got := agentEfforts(info.EffortMenu); len(got) != 3 || got[1].Value != "low" || got[2].Value != "high" {
		t.Errorf("思考强度选项：%+v", got)
	}
}

func TestAgentModelsFollowDeviceCatalog(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessCodex})
	f.page.SetModelChoices([]Model{
		{Value: "gpt-6.3-astra", Label: "GPT-6.3-Astra"},
		{Value: "gpt-6.2-sol", Label: "GPT-6.2-Sol", Older: true},
	}, ModelSourceHarness, false)
	if got := labels(f.page.agentModelList()); !slices.Equal(got, []string{"默认", "GPT-6.3-Astra", "GPT-6.2-Sol"}) {
		t.Fatalf("子代理模型选项：%q", got)
	}
	f.page.SetModelChoices([]Model{{Value: "relay-id", Label: "Relay"}}, ModelSourceRelay, false)
	models := f.page.agentModelList()
	if len(models) != 2 || models[1].Value != "relay-id" || f.page.agentModel("relay-id").Label != "Relay" {
		t.Fatalf("切换中转后子代理应只列出当前中转的模型：%q", labels(models))
	}
	if got := f.page.agentModel("gpt-6.2-sol").Label; got != "gpt-6.2-sol" {
		t.Fatalf("目录外的模型应保留原值，得到 %q", got)
	}
	f.page.SetModelChoices([]Model{
		{Value: "Org/Model", Label: "First", EffortLevels: []string{"low"}},
		{Value: "org/model", Label: "Second", EffortLevels: []string{"high"}},
	}, ModelSourceRelay, false)
	if m := f.page.agentModel("org/model"); m.Label != "Second" || !slices.Equal(m.EffortLevels, []string{"high"}) {
		t.Fatalf("模型 ID 大小写被混淆：%+v", m)
	}
}

func TestAgentAliasUsesDeviceEfforts(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessClaude})
	f.page.SetModelChoices([]Model{
		{Value: "opus", ID: "claude-opus-5-5", IDName: "Opus 5.5", EffortLevels: []string{"low", "high"}},
	}, ModelSourceHarness, false)
	if m := f.page.agentModel("OPUS"); m.Value != "opus" || m.Label != "Opus" || !slices.Equal(m.EffortLevels, []string{"low", "high"}) {
		t.Fatalf("别名应使用设备声明的档位：%+v", m)
	}
	if got := f.page.agentModelList(); len(got) != len(f.page.harness().SubagentModels)+1 {
		t.Fatalf("别名不应重复列出：%q", labels(got))
	}
}

func labels(list []Option) []string {
	out := make([]string, len(list))
	for i, o := range list {
		out[i] = o.Label()
	}
	return out
}

// 配置页的说明照工具描述里的文件、网站拼，两种工具同一套话；描述里没有的文件或网站，依赖它的那句不显示。
func TestConfigTextsFollowDescriptor(t *testing.T) {
	claude := builtin(t, sessionproto.HarnessClaude)
	agy := builtin(t, sessionproto.HarnessAgy)
	codex := builtin(t, sessionproto.HarnessCodex)
	var future sessionproto.HarnessInfo
	if err := json.Unmarshal([]byte(futureDescriptor), &future); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		h                                    sessionproto.HarnessInfo
		title, instFooter, second, secondFtr string
	}{
		{claude, "记忆", "~/.claude/CLAUDE.md 用于存放给 Claude 的长期指令，所有项目通用。修改后对后续新建的对话生效。",
			"自动记忆", locales.ClaudecfgAutoMemoryFooter("Claude")},
		{agy, "规则与指令", "~/.gemini/config/rules/AGENTS.md 用于存放给 Antigravity 的长期指令，所有项目通用。修改后对后续新建的对话生效。",
			"工作区与规则文件", "所选工作区中 .agents/rules 下的 .md 规则文件，以及 AGENTS.md（或 GEMINI.md）。"},
		{codex, "规则与指令", "~/.codex/AGENTS.md 用于存放给 Codex 的长期指令，所有项目通用。修改后对后续新建的对话生效。",
			"工作区与规则文件", ""},
		{future, "规则与指令", "", "工作区与规则文件", ""},
	} {
		title, inst, second, secondFtr := memoryHeaders(c.h)
		if title != c.title || inst != c.instFooter || second != c.second || secondFtr != c.secondFtr {
			t.Errorf("%s 记忆页：%q %q %q %q", c.h.Names.Title, title, inst, second, secondFtr)
		}
	}

	for _, c := range []struct {
		h                    sessionproto.HarnessInfo
		user, synced, footer string
	}{
		{claude, "安装在 ~/.claude/skills 中，修改对后续新建的对话生效。停用后文件会保留，Claude 不再调用。",
			"账号同步 · 2", "由 claude.ai 管理，此处仅可查看。"},
		{agy, "安装在 ~/.gemini/config/skills 中，修改对后续新建的对话生效。",
			"其他目录 · 2", "来自 .agents/skills、~/.agents/skills 等处，此处仅可查看。"},
		{codex, "安装在 ~/.codex/skills 中，修改对后续新建的对话生效。停用后文件会保留，Codex 不再调用。",
			"其他目录 · 2", "来自 .agents/skills、~/.agents/skills 等处，此处仅可查看。"},
		{future, "安装在 ~/.foo/skills 中，修改对后续新建的对话生效。", "其他目录 · 2", ""},
	} {
		user := userSkillsFooter(c.h)
		synced, footer := readonlySkillsHeader(c.h, 2)
		if user != c.user || synced != c.synced || footer != c.footer {
			t.Errorf("%s Skills 页：%q %q %q", c.h.Names.Title, user, synced, footer)
		}
	}

	if got := hooksFooter(agy.Files); got != "汇总显示用户级（~/.gemini/config/hooks.json）、项目级（.agents/hooks.json）hook 与只读的插件 hook。" {
		t.Errorf("Antigravity 钩子页：%q", got)
	}
	if got := hooksFooter(claude.Files); got != "汇总显示用户级（~/.claude/settings.json）、项目级（.claude/settings.json）hook 与只读的插件 hook。" {
		t.Errorf("Claude 钩子页：%q", got)
	}
	if got := hooksFooter(codex.Files); got != "汇总显示用户级（~/.codex/hooks.json）、项目级（.codex/hooks.json）hook 与只读的插件 hook。" {
		t.Errorf("Codex 钩子页：%q", got)
	}
	if got := hooksFooter(future.Files); got != "" {
		t.Errorf("描述里没有钩子文件时不该说：%q", got)
	}

	if got := effortFooter(claude); got != locales.ClaudecfgEffortFooterWithCommand("/effort") {
		t.Errorf("Claude 思考强度说明：%q", got)
	}
	if got := effortFooter(codex); got != locales.ClaudecfgEffortFooter() {
		t.Errorf("Codex 思考强度说明：%q", got)
	}
	if got := effortFooter(future); got != locales.ClaudecfgEffortFooter() {
		t.Errorf("无终端命令的思考强度说明：%q", got)
	}
}

func builtin(t *testing.T, name string) sessionproto.HarnessInfo {
	t.Helper()
	info, ok := sessionproto.FindHarness(hub.BuiltinHarnesses(), name)
	if !ok {
		t.Fatalf("没有 %s 的描述", name)
	}
	return info
}

// Codex 的权限逐项选：审批策略、审批方、沙箱，没有「默认权限模式」一行；隐藏「工具权限」入口。
func TestCodexPermissionFieldsAndPermissionsHidden(t *testing.T) {
	codex := builtin(t, sessionproto.HarnessCodex)
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessCodex, Describe: func(string) sessionproto.HarnessInfo { return codex }})
	f.see(locales.ClaudecfgAccountAndCLI(), locales.ClaudecfgDefaultsTitle(), locales.ClaudecfgContextTitle(),
		"审批策略", "审批方", "沙箱", locales.ClaudecfgContextWindow(),
		locales.ClaudecfgAutoCompactLimit(), locales.ClaudecfgAutoCompactScope())
	for _, absent := range []string{locales.ClaudecfgDefaultMode(), locales.ClaudecfgPermissions(), locales.ClaudecfgAutoCompact()} {
		if f.tt.HasText(absent) {
			t.Errorf("Codex 不应显示 %q；%q", absent, f.tt.Texts())
		}
	}
}

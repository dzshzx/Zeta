package harnesscfg

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	cfg "github.com/dzshzx/Zeta/hub/harnesscfg"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

func TestAgySettingsDraftAndOrchestratorEffortRules(t *testing.T) {
	p := New(Options{Harness: sessionproto.HarnessAgy, Describe: func(name string) sessionproto.HarnessInfo { return builtin(t, name) }})
	p.SetModelChoices([]Model{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "models/gemini-4-neon", EffortLevels: []string{"low", "medium", "high"}},
		{Value: "claude-sonnet", Label: "Claude Sonnet", ID: "claude-sonnet-4-6", EffortLevels: []string{"low", "medium"}},
		{Value: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)", ID: "gemini-pro-orchestrator-neon"},
	}, ModelSourceHarness, false)

	// 支持原档位则保留（同时兼容 ID 匹配）
	if got := cfg.ResolveOrchestratorEffort(p.orchModels, "models/gemini-4-neon", "medium"); got != "medium" {
		t.Fatalf("期望保留原档位 medium，实际 %q", got)
	}
	// 不支持原档位但支持 high 则选 high
	if got := cfg.ResolveOrchestratorEffort(p.orchModels, "gemini-4-neon", "xhigh"); got != "high" {
		t.Fatalf("期望回退到 high，实际 %q", got)
	}
	// 不支持原档位且不支持 high 则取首个档位
	if got := cfg.ResolveOrchestratorEffort(p.orchModels, "claude-sonnet-4-6", "high"); got != "low" {
		t.Fatalf("期望取首个档位 low，实际 %q", got)
	}
	// 跟随默认或未知模型清空
	if got := cfg.ResolveOrchestratorEffort(p.orchModels, "", "high"); got != "" {
		t.Fatalf("跟随默认应清空思考强度，实际 %q", got)
	}
	if got := cfg.ResolveOrchestratorEffort(p.orchModels, "custom-unknown", "high"); got != "" {
		t.Fatalf("未知模型应清空思考强度，实际 %q", got)
	}

	base := coreapi.AgySettings{
		ArtifactReviewPolicy: "asks-for-review",
		Orchestrator: coreapi.AgyOrchestrator{
			Planner:        "custom-unknown-raw",
			Executor:       "Gemini 4 Neon (Medium)",
			ExecutorModel:  "models/gemini-4-neon",
			ExecutorEffort: "medium",
		},
		SandboxProxy: coreapi.AgySandboxProxy{
			HTTP:        "http://127.0.0.1:7890",
			HasPassword: true,
		},
		TrustedWorkspaces: []string{"/w/a"},
		GCP:               coreapi.AgyGCP{Project: "p1", Location: "us-central1"},
	}

	p.applyAgySettingsData(base)

	// 刚加载完未修改不应为脏，也不能清空已有 effort
	if p.agySettingsDirty() {
		t.Fatal("刚加载完未修改不应为脏")
	}
	if p.agySet.executorEffort != "medium" {
		t.Fatalf("不应清空 executorEffort，实际 %q", p.agySet.executorEffort)
	}

	// 只改 executorEffort：草稿里没动的模型保持读到的原值（按 ID 写的也不换成 Value），核心比对后只写思考强度
	p.agySet.executorEffort = "high"
	if !p.agySettingsDirty() {
		t.Fatal("改了 executorEffort 后应为脏")
	}
	draft := p.agySettingsDraft()
	if draft.ToolPermission != nil {
		t.Fatalf("ToolPermission 应为 nil，实际 %v", *draft.ToolPermission)
	}
	if o := draft.Orchestrator; o.PlannerModel != "custom-unknown-raw" || o.PlannerEffort != "" ||
		o.ExecutorModel != "models/gemini-4-neon" || o.ExecutorEffort != "high" {
		t.Fatalf("orchestrator 草稿不符预期：%+v", o)
	}
	if sp := draft.SandboxProxy; sp.Password != "" || sp.ClearPassword || sp.HTTP != "http://127.0.0.1:7890" {
		t.Fatalf("未改密码时不应清空或带密码：%+v", sp)
	}
	if !slices.Equal(draft.TrustedWorkspaces, []string{"/w/a"}) || draft.GCP != base.GCP {
		t.Fatalf("没改的字段应照读到的填：%+v", draft)
	}

	// 换模型：草稿带选中的模型和对应档位；换成跟随默认是空模型
	p.applyAgySettingsData(base)
	p.agySet.executorModel, p.agySet.executorEffort = "claude-sonnet", "low"
	p.agySet.plannerModel = ""
	if o := p.agySettingsDraft().Orchestrator; o.ExecutorModel != "claude-sonnet" || o.ExecutorEffort != "low" || o.PlannerModel != "" {
		t.Fatalf("换模型草稿不符预期：%+v", o)
	}

	// 仅标记清除密码
	p.applyAgySettingsData(base)
	p.agySet.clearProxyPass = true
	if !p.agySettingsDirty() {
		t.Fatal("标记清除密码后应为脏")
	}
	if sp := p.agySettingsDraft().SandboxProxy; !sp.ClearPassword || sp.Password != "" {
		t.Fatalf("仅清除密码草稿不符预期：%+v", sp)
	}
}

type agySave struct {
	Base  coreapi.AgySettings      `json:"base"`
	Draft coreapi.AgySettingsDraft `json:"draft"`
}

func decodeAgySave(params map[string]any) (agySave, error) {
	var got agySave
	if params["patch"] != nil || params["base"] == nil || params["draft"] == nil {
		return got, errors.New("应带 base 和 draft、不带 patch")
	}
	b, err := json.Marshal(params)
	if err != nil {
		return got, err
	}
	return got, json.Unmarshal(b, &got)
}

func newAgySettingsFixture(t *testing.T, initial coreapi.AgySettings) (*fixture, *[]agySave) {
	t.Helper()
	var saves []agySave
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.agy.settings.read":
			return initial, true, nil
		case "config.agy.settings.update":
			got, err := decodeAgySave(params)
			if err != nil {
				return nil, true, err
			}
			saves = append(saves, got)
			d := got.Draft
			initial.EnableTerminalSandbox = d.EnableTerminalSandbox
			initial.AllowNonWorkspaceAccess = d.AllowNonWorkspaceAccess
			if d.SandboxProxy.ClearPassword {
				initial.SandboxProxy.HasPassword = false
			} else if d.SandboxProxy.Password != "" {
				initial.SandboxProxy.HasPassword = true
			}
			return initial, true, nil
		}
		return nil, false, nil
	})
	return f, &saves
}

func TestAgySettingsLocalizedAndDraftSave(t *testing.T) {
	f, saves := newAgySettingsFixture(t, coreapi.AgySettings{
		ArtifactReviewPolicy: "asks-for-review",
		SandboxProxy:         coreapi.AgySandboxProxy{HTTP: "http://127.0.0.1:7890", HasPassword: true},
		GCP:                  coreapi.AgyGCP{Project: "p1", Location: "us-central1"},
	})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgAgySettings()))
	f.see(
		locales.HarnesscfgAgySandboxSummary(),
		locales.HarnesscfgAgyOrchestratorFooter(),
		corelocales.HarnessAgyReviewAsk(),
		locales.HarnesscfgAgyGCPProject(),
		locales.HarnesscfgAgyGCPLocation(),
		locales.HarnesscfgAgyProxyHTTP(),
		locales.HarnesscfgAgyProxyHTTPS(),
		locales.HarnesscfgAgyProxyBypass(),
		locales.HarnesscfgAgyProxyUser(),
		locales.HarnesscfgAgyProxyPassword(),
	)
	for _, lang := range []string{"zh-Hans", "en"} {
		footer := locales.In(lang).HarnesscfgAgyOrchestratorFooter()
		if !strings.Contains(footer, "Hydrogen") || !strings.Contains(footer, "Helium") {
			t.Fatalf("%s Orchestrator 页脚应包含 Hydrogen 与 Helium：%q", lang, footer)
		}
		if summary := locales.In(lang).HarnesscfgAgySandboxSummary(); !strings.Contains(summary, "Auto") {
			t.Fatalf("%s 终端沙箱副标题应说明 Auto 模式：%q", lang, summary)
		}
	}

	f.press(locales.HarnesscfgSandbox())
	f.clickButtonN(locales.CommonDelete(), 0)
	f.see(locales.HarnesscfgAgyProxyClearPassPending())
	if len(*saves) != 0 {
		t.Fatalf("编辑草稿不应立刻提交，收到 %d 次", len(*saves))
	}
	f.clickButtonN(locales.CommonCancel(), 0)
	if f.tt.HasText(locales.HarnesscfgAgyProxyClearPassPending()) {
		t.Fatal("取消后仍显示待清除提示")
	}
	f.clickButtonN(locales.CommonDelete(), 0)

	f.click(locales.CommonSave())
	if len(*saves) != 1 {
		t.Fatalf("点保存应发送 1 次，实际 %d 次", len(*saves))
	}
	got := (*saves)[0]
	if got.Base.EnableTerminalSandbox || !got.Base.SandboxProxy.HasPassword || got.Base.GCP.Project != "p1" {
		t.Fatalf("base 应是打开时读到的设置：%+v", got.Base)
	}
	d := got.Draft
	if d.ToolPermission != nil || !d.EnableTerminalSandbox {
		t.Fatalf("应包含 enableTerminalSandbox=true 且 toolPermission=nil：%+v", d)
	}
	if !d.SandboxProxy.ClearPassword || d.SandboxProxy.Password != "" || d.SandboxProxy.HTTP != "http://127.0.0.1:7890" {
		t.Fatalf("proxy 草稿不符预期：%+v", d.SandboxProxy)
	}
	if d.GCP.Project != "p1" || d.GCP.Location != "us-central1" || f.page.agySettingsDirty() {
		t.Fatalf("没改的字段应照读到的填，保存后不再为脏：%+v", d)
	}
}

func TestAgySettingsLeaveConfirm(t *testing.T) {
	f, _ := newAgySettingsFixture(t, coreapi.AgySettings{})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgAgySettings()))

	// 无改动时 Back 直接离开
	if !f.page.Back() || f.page.Open() {
		t.Fatal("无改动时 Back 应直接退出子页")
	}

	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgAgySettings()))
	f.press(locales.HarnesscfgSandbox())
	if !f.page.Back() {
		t.Fatal("Back 应拦截并返回 true")
	}
	f.refresh()
	f.see(locales.HarnesscfgDiscardTitle())
	f.click(locales.CommonCancel())
	if !f.page.Open() || !f.page.agySettingsDirty() {
		t.Fatal("点取消后应留在页面并保留草稿")
	}

	f.page.Back()
	f.refresh()
	f.see(locales.HarnesscfgDiscardTitle())
	f.click(locales.HarnesscfgDiscard())
	if f.page.Open() {
		t.Fatal("确认放弃后应离开页面")
	}
}

func TestAgySettingsPasswordInputResetsClearFlag(t *testing.T) {
	initial := coreapi.AgySettings{
		SandboxProxy: coreapi.AgySandboxProxy{HasPassword: true},
	}
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "config.agy.settings.read" {
			return initial, true, nil
		}
		return nil, false, nil
	})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgAgySettings()))
	f.clickButtonN(locales.CommonDelete(), 0)
	if !f.page.agySet.clearProxyPass {
		t.Fatal("应已标记 clearProxyPass")
	}
	// 找到密码输入框并输入新密码
	f.refresh()
	typed := false
	for _, a := range f.tt.AccessAll() {
		if a.Role == ui.RoleTextField && a.Name == locales.HarnesscfgAgyProxyPassword() {
			f.tt.ClickAt(a.Bounds.Center())
			f.tt.Type("new-secret")
			f.refresh()
			typed = true
			break
		}
	}
	if !typed {
		t.Fatal("没找到代理密码输入框")
	}
	if f.page.agySet.clearProxyPass {
		t.Fatal("输入新密码后应自动复位 clearProxyPass")
	}
}

func TestAgySettingsLoadFailureRetry(t *testing.T) {
	attempts := 0
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "config.agy.settings.read" {
			attempts++
			if attempts == 1 {
				return nil, true, errors.New("boom")
			}
			return coreapi.AgySettings{ArtifactReviewPolicy: "asks-for-review"}, true, nil
		}
		return nil, false, nil
	})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgAgySettings()))
	f.see(locales.HarnesscfgAgySettingsLoadFailed(), "boom", locales.CommonRetry())
	if f.page.notice != nil {
		t.Fatalf("初次加载失败不应弹窗：%+v", f.page.notice)
	}
	f.click(locales.CommonRetry())
	f.see(corelocales.HarnessAgyReviewAsk())
	if attempts != 2 {
		t.Fatalf("期望重试后共请求 2 次，实际 %d 次", attempts)
	}
}

func TestAgyArtifactReviewPoliciesFollowDescriptor(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })

	info := builtin(t, sessionproto.HarnessAgy)
	info.ArtifactReviewPolicies = append(slices.Clone(info.ArtifactReviewPolicies), sessionproto.HarnessOption{
		Value: "custom-policy",
		Label: "Custom review",
	})
	f := newMemFixture(t, Options{
		Harness:  sessionproto.HarnessAgy,
		Describe: func(string) sessionproto.HarnessInfo { return info },
	})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "config.agy.settings.read" {
			return coreapi.AgySettings{ArtifactReviewPolicy: "asks-for-review"}, true, nil
		}
		return nil, false, nil
	})
	f.tt.SetLocale("en")
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgAgySettings()))
	f.see(corelocales.In("en").HarnessAgyReviewAsk())
	f.press(locales.HarnesscfgAgyArtifactReview())
	f.see(locales.ComposerDefault(), corelocales.In("en").HarnessAgyReviewAgent(), corelocales.In("en").HarnessAgyReviewProceed(), "Custom review")
	f.click("Custom review")
	if f.page.agySet.artifactReviewPolicy != "custom-policy" {
		t.Fatalf("选择自定义策略后应更新为 custom-policy，实际 %q", f.page.agySet.artifactReviewPolicy)
	}
}

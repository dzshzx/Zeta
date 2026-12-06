package claudecfg

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestAgySettingsDraftAndOrchestratorEffortRules(t *testing.T) {
	p := New(Options{Harness: "agy"})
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
		QueuedMessages:       "queue",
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

	// 只改 executorEffort：只发 executor 的思考强度；未知 planner、按 ID 写的 executor 模型、密码与信任工作区都不发
	p.agySet.executorEffort = "high"
	if !p.agySettingsDirty() {
		t.Fatal("改了 executorEffort 后应为脏")
	}
	patch, ok := p.agySettingsPatch()
	if !ok || patch.ToolPermission != nil || patch.SandboxProxy != nil || patch.TrustedWorkspaces != nil || patch.GCP != nil {
		t.Fatalf("只改思考强度时 patch 不符预期：%+v", patch)
	}
	if o := patch.Orchestrator; o == nil || o.PlannerModel != nil || o.PlannerEffort != nil || o.ExecutorModel != nil || o.ExecutorEffort == nil || *o.ExecutorEffort != "high" {
		t.Fatalf("orchestrator patch 不符预期：%+v", patch.Orchestrator)
	}

	// 换模型：发选中的模型和对应档位；换成跟随默认只发空模型
	p.applyAgySettingsData(base)
	p.agySet.executorModel, p.agySet.executorEffort = "claude-sonnet", "low"
	p.agySet.plannerModel = ""
	patch, _ = p.agySettingsPatch()
	if o := patch.Orchestrator; o == nil || o.ExecutorModel == nil || *o.ExecutorModel != "claude-sonnet" || o.ExecutorEffort == nil || *o.ExecutorEffort != "low" ||
		o.PlannerModel == nil || *o.PlannerModel != "" || o.PlannerEffort != nil {
		t.Fatalf("换模型 patch 不符预期：%+v", patch.Orchestrator)
	}

	// 仅标记清除密码
	p.applyAgySettingsData(base)
	p.agySet.clearProxyPass = true
	if !p.agySettingsDirty() {
		t.Fatal("标记清除密码后应为脏")
	}
	patch, _ = p.agySettingsPatch()
	if sp := patch.SandboxProxy; sp == nil || !sp.ClearPassword || sp.Password != nil || sp.HTTP != nil {
		t.Fatalf("仅清除密码 patch 不符预期：%+v", patch.SandboxProxy)
	}
	if patch.Orchestrator != nil || patch.TrustedWorkspaces != nil {
		t.Fatalf("仅清除密码不应带别的字段：%+v", patch)
	}
}

func newAgySettingsFixture(t *testing.T, initial coreapi.AgySettings) (*fixture, *[]coreapi.AgySettingsPatch) {
	t.Helper()
	var patches []coreapi.AgySettingsPatch
	f := newFixture(t, Options{Harness: "agy"})
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.agy.settings.read":
			return initial, true, nil
		case "config.agy.settings.update":
			if params["draft"] != nil {
				return nil, true, errors.New("不应发整页草稿")
			}
			b, err := json.Marshal(params["patch"])
			if err != nil {
				return nil, true, err
			}
			var got coreapi.AgySettingsPatch
			if err := json.Unmarshal(b, &got); err != nil {
				return nil, true, err
			}
			patches = append(patches, got)
			set := func(dst *bool, v *bool) {
				if v != nil {
					*dst = *v
				}
			}
			set(&initial.EnableTerminalSandbox, got.EnableTerminalSandbox)
			set(&initial.AllowNonWorkspaceAccess, got.AllowNonWorkspaceAccess)
			if sp := got.SandboxProxy; sp != nil {
				if sp.ClearPassword {
					initial.SandboxProxy.HasPassword = false
				} else if sp.Password != nil {
					initial.SandboxProxy.HasPassword = true
				}
			}
			return initial, true, nil
		}
		return nil, false, nil
	})
	return f, &patches
}

func TestAgySettingsLocalizedAndDraftSave(t *testing.T) {
	f, drafts := newAgySettingsFixture(t, coreapi.AgySettings{
		ArtifactReviewPolicy: "asks-for-review",
		QueuedMessages:       "queue",
		SandboxProxy:         coreapi.AgySandboxProxy{HTTP: "http://127.0.0.1:7890", HasPassword: true},
		GCP:                  coreapi.AgyGCP{Project: "p1", Location: "us-central1"},
	})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgySettings()))
	f.see(
		locales.ClaudecfgAgyReviewAsk(),
		locales.ClaudecfgAgyQueueWait(),
		locales.ClaudecfgAgyGCPProject(),
		locales.ClaudecfgAgyGCPLocation(),
		locales.ClaudecfgAgyProxyHTTP(),
		locales.ClaudecfgAgyProxyHTTPS(),
		locales.ClaudecfgAgyProxyBypass(),
		locales.ClaudecfgAgyProxyUser(),
		locales.ClaudecfgAgyProxyPassword(),
	)

	// 切换开关与清除密码都留在草稿，不立刻发请求
	f.press(locales.ClaudecfgSandbox())
	f.clickButtonN(locales.CommonDelete(), 0)
	f.see(locales.ClaudecfgAgyProxyClearPassPending())
	if len(*drafts) != 0 {
		t.Fatalf("编辑草稿不应立刻提交，收到 %d 次", len(*drafts))
	}
	// 可点取消撤销待清除标记，再点一次重新标记
	f.clickButtonN(locales.CommonCancel(), 0)
	if f.tt.HasText(locales.ClaudecfgAgyProxyClearPassPending()) {
		t.Fatal("取消后仍显示待清除提示")
	}
	f.clickButtonN(locales.CommonDelete(), 0)

	// 点击顶部保存：只提交改过的开关与清除密码
	f.click(locales.CommonSave())
	if len(*drafts) != 1 {
		t.Fatalf("点保存应发送 1 次 patch，实际 %d 次", len(*drafts))
	}
	got := (*drafts)[0]
	if got.ToolPermission != nil || got.EnableTerminalSandbox == nil || !*got.EnableTerminalSandbox {
		t.Fatalf("应包含 enableTerminalSandbox=true 且 toolPermission=nil：%+v", got)
	}
	if sp := got.SandboxProxy; sp == nil || !sp.ClearPassword || sp.Password != nil || sp.HTTP != nil {
		t.Fatalf("proxy patch 不符预期：%+v", got.SandboxProxy)
	}
	if got.GCP != nil || got.ArtifactReviewPolicy != nil || got.QueuedMessages != nil || f.page.agySettingsDirty() {
		t.Fatalf("未改动字段不应发送，保存后不再为脏：%+v", got)
	}
}

func TestAgySettingsLeaveConfirm(t *testing.T) {
	f, _ := newAgySettingsFixture(t, coreapi.AgySettings{})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgySettings()))

	// 无改动时 Back 直接离开
	if !f.page.Back() || f.page.Open() {
		t.Fatal("无改动时 Back 应直接退出子页")
	}

	// 有改动时 Back 弹确认框；点取消留在页面，点放弃退出
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgySettings()))
	f.press(locales.ClaudecfgSandbox())
	if !f.page.Back() {
		t.Fatal("Back 应拦截并返回 true")
	}
	f.tt.Frame()
	f.see(locales.ClaudecfgDiscardTitle())
	f.click(locales.CommonCancel())
	if !f.page.Open() || !f.page.agySettingsDirty() {
		t.Fatal("点取消后应留在页面并保留草稿")
	}

	f.page.Back()
	f.tt.Frame()
	f.see(locales.ClaudecfgDiscardTitle())
	f.click(locales.ClaudecfgDiscard())
	if f.page.Open() {
		t.Fatal("确认放弃后应离开页面")
	}
}

// 确认密码框输入新密码时自动复位 clearProxyPass。
func TestAgySettingsPasswordInputResetsClearFlag(t *testing.T) {
	initial := coreapi.AgySettings{
		SandboxProxy: coreapi.AgySandboxProxy{HasPassword: true},
	}
	f := newFixture(t, Options{Harness: "agy"})
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "config.agy.settings.read" {
			return initial, true, nil
		}
		return nil, false, nil
	})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgySettings()))
	f.clickButtonN(locales.CommonDelete(), 0)
	if !f.page.agySet.clearProxyPass {
		t.Fatal("应已标记 clearProxyPass")
	}
	// 找到密码输入框并输入新密码
	f.tt.Frame()
	typed := false
	for _, a := range f.tt.AccessAll() {
		if a.Role == ui.RoleTextField && a.Name == locales.ClaudecfgAgyProxyPassword() {
			f.tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			f.tt.Type("new-secret")
			f.tt.Frame()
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

// 初次加载失败时原地显示错误和重试按钮，点重试后正常加载设置。
func TestAgySettingsLoadFailureRetry(t *testing.T) {
	attempts := 0
	f := newFixture(t, Options{Harness: "agy"})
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
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgySettings()))
	f.see(locales.ClaudecfgAgySettingsLoadFailed(), "boom", locales.CommonRetry())
	if f.page.notice != nil {
		t.Fatalf("初次加载失败不应弹窗：%+v", f.page.notice)
	}
	f.click(locales.CommonRetry())
	f.see(locales.ClaudecfgAgyReviewAsk())
	if attempts != 2 {
		t.Fatalf("期望重试后共请求 2 次，实际 %d 次", attempts)
	}
}

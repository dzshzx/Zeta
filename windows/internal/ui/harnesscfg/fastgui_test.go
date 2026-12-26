package harnesscfg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

func replaceTextField(f *fixture, name, value string) {
	f.t.Helper()
	f.press(name)
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(0, ui.KeyBackspace)
	if value != "" {
		f.tt.Type(value)
	}
	f.tt.Frame()
}

func clickLastEnabledButton(f *fixture, name string) {
	f.t.Helper()
	f.refresh()
	all := f.tt.AccessAll()
	for i := len(all) - 1; i >= 0; i-- {
		a := all[i]
		if a.Name == name && a.Role == ui.RoleButton && !a.Disabled {
			f.tt.ClickAt(a.Bounds.Center())
			f.tt.Frame()
			return
		}
	}
	f.t.Fatalf("没有可点击的按钮 %q；%q", name, f.tt.Texts())
}

func TestHostFastGUIEntryThreeStatesAndOrdering(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		IdleMinutes:    10,
	}
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "system.settings" {
			return stored, true, nil
		}
		return nil, false, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	en := locales.In("en")

	// 1. 入口行紧邻手机控制（zeta-phone-use）之后。
	phoneRect, okPhone := f.tt.Find(zh.HarnesscfgPhoneMcp())
	fgRect, okFG := f.tt.Find(zh.HarnesscfgFastGUI())
	autoTitleRect, okAuto := f.tt.Find(zh.HarnesscfgAutoTitle())
	if !okPhone || !okFG || !okAuto {
		t.Fatalf("缺少主机设置入口行：phone=%v fg=%v autoTitle=%v", okPhone, okFG, okAuto)
	}
	if !(phoneRect.Y < fgRect.Y && fgRect.Y < autoTitleRect.Y) {
		t.Fatalf("FastGUI 应紧邻手机控制之后、自动标题之前：phone=%.1f fg=%.1f autoTitle=%.1f", phoneRect.Y, fgRect.Y, autoTitleRect.Y)
	}

	// 2. 态 1：已关闭（即使有端点也显示「已关闭」）。
	f.see(zh.HarnesscfgFastGUI(), zh.HarnesscfgFastGUIOff())
	stored.FastGUIEndpoints = []sessionproto.FastGUIEndpoint{
		{ID: "ep-1", Name: "主视觉端点", BaseURL: "https://api.example.com/v1", Model: "vision-1", ReasoningEffort: "low"},
	}
	stored.FastGUIActiveID = "ep-1"
	f.host.Load()
	f.see(zh.HarnesscfgFastGUIOff())

	// 3. 态 2：已开启但无激活端点 -> 「未完成配置」。
	stored.FastGUIEnabled = true
	stored.FastGUIActiveID = ""
	f.host.Load()
	f.see(zh.HarnesscfgFastGUIIncomplete())

	// 4. 态 3：已开启且激活端点完整 -> 「已开启 · {activeName}」。
	stored.FastGUIActiveID = "ep-1"
	f.host.Load()
	f.see(zh.HarnesscfgFastGUIOn("主视觉端点"))

	// 5. 仅增改备用端点不改变入口标量摘要，点开主设置弹窗仍能读到最新端点列表。
	stored.FastGUIEndpoints = append(stored.FastGUIEndpoints, sessionproto.FastGUIEndpoint{
		ID: "ep-2", Name: "备用端点", BaseURL: "https://standby.example.org/v1", Model: "vision-2",
	})
	f.host.Load()
	f.see(zh.HarnesscfgFastGUIOn("主视觉端点"))
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.see("主视觉端点", "备用端点")

	// 6. 切换英文语言后弹窗与入口文案同步更新。
	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(en.HarnesscfgFastGUI(), en.HarnesscfgFastGUIEndpoints(), en.HarnesscfgFastGUIAddEndpoint())
}

func TestHostFastGUIToggleAndMaxTurnsValidation(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		FastGUIEnabled:  false,
		FastGUIMaxTurns: 0,
		FastGUIActiveID: "ep-1",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-1", Name: "主端点", BaseURL: "https://api.example.com/v1", Model: "vision-1"},
		},
	}
	var setCalls []map[string]any
	failNextSave := false

	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored, true, nil
		case "system.set_settings":
			if failNextSave {
				failNextSave = false
				return nil, true, errors.New("settings rejected")
			}
			setCalls = append(setCalls, params)
			if v, ok := params["fastgui_enabled"].(bool); ok {
				stored.FastGUIEnabled = v
			}
			if v, ok := params["fastgui_max_turns"].(int); ok {
				stored.FastGUIMaxTurns = v
			} else if v, ok := params["fastgui_max_turns"].(float64); ok {
				stored.FastGUIMaxTurns = int(v)
			}
			return stored, true, nil
		}
		return nil, false, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.see(zh.HarnesscfgFastGUIEnabled(), zh.HarnesscfgFastGUIMaxTurns())
	if got := f.fieldValue(zh.HarnesscfgFastGUIMaxTurns()); got != "" {
		t.Fatalf("MaxTurns=0 打开时输入框应为空，实际 %q", got)
	}

	// 非法值（0 / -1 / 201 / abc / 12.5）均被严格拦截且不发 RPC。
	for _, bad := range []string{"0", "-1", "201", "abc", "12.5"} {
		replaceTextField(f, zh.HarnesscfgFastGUIMaxTurns(), bad)
		f.click(zh.CommonSave())
		f.see(zh.HarnesscfgFastGUIMaxTurnsInvalid(sessionproto.MinFastGUIMaxTurns, sessionproto.MaxFastGUIMaxTurns))
		if len(setCalls) != 0 || !f.host.fastGUI.open {
			t.Fatalf("MaxTurns=%q 应被拦截且保持弹窗打开：calls=%d open=%v", bad, len(setCalls), f.host.fastGUI.open)
		}
	}

	// 总开关切换即时保存（失败回滚，成功直接持久化且不关闭弹窗）。
	failNextSave = true
	f.press(zh.HarnesscfgFastGUIEnabled())
	f.see("settings rejected")
	if cur, _ := f.host.currentCoreSettings(); cur.FastGUIEnabled || stored.FastGUIEnabled {
		t.Fatalf("总开关即时保存失败时应保持关闭：ui=%v stored=%v", cur.FastGUIEnabled, stored.FastGUIEnabled)
	}
	f.press(zh.HarnesscfgFastGUIEnabled())
	f.refresh()
	if !f.host.fastGUI.open || !stored.FastGUIEnabled {
		t.Fatalf("总开关即时保存成功后应保持弹窗打开并立即生效：open=%v stored=%v", f.host.fastGUI.open, stored.FastGUIEnabled)
	}
	if len(setCalls) != 1 || setCalls[0]["fastgui_enabled"] != true {
		t.Fatalf("总开关即时保存应只提交 fastgui_enabled：%+v", setCalls)
	}

	// 边界值 1：校验通过并写入，且保存后留在当前页不强退。
	replaceTextField(f, zh.HarnesscfgFastGUIMaxTurns(), "1")
	f.click(zh.CommonSave())
	f.refresh()
	if !f.host.fastGUI.open || f.host.fastGUI.view != fastGUIViewMain {
		t.Fatal("MaxTurns=1 保存成功后应留在当前主设置页")
	}
	if !stored.FastGUIEnabled || stored.FastGUIMaxTurns != 1 {
		t.Fatalf("保存后状态不对：enabled=%v maxTurns=%d", stored.FastGUIEnabled, stored.FastGUIMaxTurns)
	}
	f.see(zh.HarnesscfgFastGUISaved())

	// 边界值 200：先验保存失败保留草稿，再重试成功（仍留在当前页）。
	replaceTextField(f, zh.HarnesscfgFastGUIMaxTurns(), "200")
	failNextSave = true
	f.click(zh.CommonSave())
	f.see("settings rejected")
	if !f.host.fastGUI.open || f.fieldValue(zh.HarnesscfgFastGUIMaxTurns()) != "200" {
		t.Fatalf("保存失败应保留弹窗与草稿 200：open=%v val=%q", f.host.fastGUI.open, f.fieldValue(zh.HarnesscfgFastGUIMaxTurns()))
	}
	f.click(zh.CommonSave())
	f.refresh()
	if !f.host.fastGUI.open || stored.FastGUIMaxTurns != 200 {
		t.Fatalf("重试保存 200 应成功并留在当前页：open=%v maxTurns=%d", f.host.fastGUI.open, stored.FastGUIMaxTurns)
	}

	// 留空存 0 + 即时关闭总开关。
	replaceTextField(f, zh.HarnesscfgFastGUIMaxTurns(), "")
	f.click(zh.CommonSave())
	f.refresh()
	f.press(zh.HarnesscfgFastGUIEnabled())
	f.refresh()
	if stored.FastGUIEnabled || stored.FastGUIMaxTurns != 0 {
		t.Fatalf("留空保存应存 0 并即时关闭开关：enabled=%v maxTurns=%d", stored.FastGUIEnabled, stored.FastGUIMaxTurns)
	}
	f.click(zh.CommonCancel())
	f.see(zh.HarnesscfgFastGUIOff())
}

func TestHostFastGUIMultiEndpointCRUDAndDeleteActiveClearsState(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		FastGUIEnabled: true,
	}
	nextID := 0
	var lastSaveParams map[string]any
	var lastDeleteParams map[string]any
	var lastSetParams map[string]any

	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored.Clone(), true, nil
		case "system.set_settings":
			lastSetParams = params
			if v, ok := params["fastgui_active_id"].(string); ok {
				stored.FastGUIActiveID = v
			}
			if v, ok := params["fastgui_enabled"].(bool); ok {
				stored.FastGUIEnabled = v
			}
			return stored.Clone(), true, nil
		case "system.save_fastgui_endpoint":
			lastSaveParams = params
			if _, hasTopID := params["id"]; hasTopID {
				t.Errorf("save_fastgui_endpoint 顶层严禁使用 id 字段：%+v", params)
			}
			epID, _ := params["endpoint_id"].(string)
			name, _ := params["name"].(string)
			baseURL, _ := params["base_url"].(string)
			model, _ := params["model"].(string)
			effort, _ := params["reasoning_effort"].(string)
			keyVal, hasKeyParam := params["api_key"].(string)
			if epID == "" {
				nextID++
				epID = fmt.Sprintf("fg-%d", nextID)
				ep := sessionproto.FastGUIEndpoint{
					ID:              epID,
					Name:            name,
					BaseURL:         baseURL,
					Model:           model,
					ReasoningEffort: effort,
				}
				if hasKeyParam && keyVal != "" {
					ep.HasKey = true
					ep.KeyRev = 1
				}
				wasEmpty := len(stored.FastGUIEndpoints) == 0
				stored.FastGUIEndpoints = append(stored.FastGUIEndpoints, ep)
				if wasEmpty {
					stored.FastGUIActiveID = epID
				}
			} else {
				for i := range stored.FastGUIEndpoints {
					if stored.FastGUIEndpoints[i].ID == epID {
						stored.FastGUIEndpoints[i].Name = name
						stored.FastGUIEndpoints[i].BaseURL = baseURL
						stored.FastGUIEndpoints[i].Model = model
						stored.FastGUIEndpoints[i].ReasoningEffort = effort
						if hasKeyParam {
							if keyVal == "" {
								stored.FastGUIEndpoints[i].HasKey = false
								stored.FastGUIEndpoints[i].KeyRev = 0
							} else {
								stored.FastGUIEndpoints[i].HasKey = true
								stored.FastGUIEndpoints[i].KeyRev++
							}
						}
					}
				}
			}
			return stored.Clone(), true, nil
		case "system.delete_fastgui_endpoint":
			lastDeleteParams = params
			if _, hasTopID := params["id"]; hasTopID {
				t.Errorf("delete_fastgui_endpoint 顶层严禁使用 id 字段：%+v", params)
			}
			epID, _ := params["endpoint_id"].(string)
			stored.FastGUIEndpoints = slices.DeleteFunc(stored.FastGUIEndpoints, func(ep sessionproto.FastGUIEndpoint) bool {
				return ep.ID == epID
			})
			if stored.FastGUIActiveID == epID {
				stored.FastGUIActiveID = ""
			}
			return stored.Clone(), true, nil
		}
		return nil, false, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.see(zh.HarnesscfgFastGUIIncomplete())

	// 1. 打开主设置页：列表为空。
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.see(zh.HarnesscfgFastGUIEndpointsEmpty(), zh.HarnesscfgFastGUIAddEndpoint())

	// 2. 添加第 1 套端点（带密钥和思考强度 low），自动激活。
	f.press(zh.HarnesscfgFastGUIAddEndpoint())
	f.typeInto(zh.HarnesscfgName(), "主端点")
	f.typeInto(zh.HarnesscfgThinkingTranslateBaseURL(), "https://primary.example.com/v1")
	f.typeInto(zh.HarnesscfgThinkingTranslateAPIKey(), "sk-primary-secret")
	f.typeInto(zh.HarnesscfgThinkingTranslateModel(), "vision-a")
	f.pick(zh.HarnesscfgAgentEffort(), EffortLabel("low"))
	f.click(zh.CommonSave())
	f.refresh()

	if f.host.fastGUI.view != fastGUIViewMain {
		t.Fatalf("保存端点后应返回主设置视图，实际 view=%v", f.host.fastGUI.view)
	}
	f.see("主端点", zh.HarnesscfgFastGUIEndpointSummary("https://primary.example.com/v1", "vision-a", EffortLabel("low")), zh.AccountsCurrent())

	// 3. 添加第 2 套备用端点（思考强度留空跟随默认），不抢占当前激活项。
	f.press(zh.HarnesscfgFastGUIAddEndpoint())
	f.typeInto(zh.HarnesscfgName(), "备用端点")
	f.typeInto(zh.HarnesscfgThinkingTranslateBaseURL(), "https://standby.example.org/v1")
	f.typeInto(zh.HarnesscfgThinkingTranslateModel(), "vision-b")
	f.click(zh.CommonSave())
	f.refresh()

	f.see("备用端点", zh.HarnesscfgFastGUIEndpointSummary("https://standby.example.org/v1", "vision-b", zh.HarnesscfgFastGUIEffortDefault()))
	if stored.FastGUIActiveID != "fg-1" {
		t.Fatalf("新增第 2 套端点不应静默抢占激活项，实际 active=%q", stored.FastGUIActiveID)
	}

	// 4. 点非当前项一键切换 fastgui_active_id（走 SetSettings）。
	f.press("备用端点")
	f.refresh()
	if got, _ := lastSetParams["fastgui_active_id"].(string); got != "fg-2" || stored.FastGUIActiveID != "fg-2" {
		t.Fatalf("一键切换应写入 fastgui_active_id=fg-2：params=%+v active=%q", lastSetParams, stored.FastGUIActiveID)
	}

	// 5. 编辑主端点：绝不回显密钥，且使用顶层 endpoint_id。
	f.press(zh.HarnesscfgFastGUIEditItem("主端点"))
	if f.tt.HasText("sk-primary-secret") {
		t.Fatal("编辑已有端点时绝不能回显已存 API Key")
	}
	if keyField, ok := f.tt.AccessByRole(ui.RoleTextField, zh.HarnesscfgThinkingTranslateAPIKey()); !ok || keyField.Value != "" {
		t.Fatalf("API Key 输入框应为空，实际 ok=%v val=%q", ok, keyField.Value)
	}
	replaceTextField(f, zh.HarnesscfgName(), "主端点-改")
	f.click(zh.CommonSave())
	f.refresh()
	if got, _ := lastSaveParams["endpoint_id"].(string); got != "fg-1" {
		t.Fatalf("编辑已有端点应传 endpoint_id=fg-1：%+v", lastSaveParams)
	}
	f.see("主端点-改")

	// 6. 删除当前激活端点（fg-2）：先弹二次确认，取消保留，确认后清空激活态、绝不静默切向 fg-1。
	f.press(zh.HarnesscfgFastGUIEditItem("备用端点"))
	f.click(zh.CommonDelete())
	f.see(zh.HarnesscfgFastGUIDeleteTitle("备用端点"), zh.HarnesscfgFastGUIDeleteActiveMessage())
	// 点二次确认的取消：留在编辑页且不发删除请求。
	clickLastEnabledButton(f, zh.CommonCancel())
	if lastDeleteParams != nil || f.host.fastGUI.view != fastGUIViewEdit {
		t.Fatalf("取消删除不应发起请求或离开编辑页：del=%+v view=%v", lastDeleteParams, f.host.fastGUI.view)
	}

	// 再次点删除并确认。
	f.click(zh.CommonDelete())
	clickLastEnabledButton(f, zh.CommonDelete())
	f.refresh()
	if got, _ := lastDeleteParams["endpoint_id"].(string); got != "fg-2" {
		t.Fatalf("删除端点应传 endpoint_id=fg-2：%+v", lastDeleteParams)
	}
	if stored.FastGUIActiveID != "" {
		t.Fatalf("删激活项必须清空激活态而非静默切向其他端点，实际 active=%q", stored.FastGUIActiveID)
	}
	if f.host.fastGUI.view != fastGUIViewMain {
		t.Fatalf("删除后应返回主设置视图，实际 view=%v", f.host.fastGUI.view)
	}
	if slices.Contains(f.tt.Texts(), zh.AccountsCurrent()) {
		t.Fatalf("激活态清空后列表不应再标「当前」：%q", f.tt.Texts())
	}
	// 关闭主弹窗后，入口行摘要应回落为「未完成配置」。
	f.click(zh.CommonCancel())
	f.see(zh.HarnesscfgFastGUIIncomplete())

	// 6b. 仅剩备用端点 fg-1（非激活态）时删除，二次确认应展示常规删除文案且成功后列表变空。
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.press(zh.HarnesscfgFastGUIEditItem("主端点-改"))
	f.click(zh.CommonDelete())
	f.see(zh.HarnesscfgFastGUIDeleteTitle("主端点-改"), zh.HarnesscfgFastGUIDeleteMessage())
	clickLastEnabledButton(f, zh.CommonDelete())
	f.refresh()
	if len(stored.FastGUIEndpoints) != 0 {
		t.Fatalf("删除最后一个端点后列表应为空：%+v", stored.FastGUIEndpoints)
	}
	f.see(zh.HarnesscfgFastGUIEndpointsEmpty())
	f.click(zh.CommonCancel())

	// 7. 达到 16 套端点上限时禁用「添加端点配置」并展示上限提示。
	stored.FastGUIEndpoints = make([]sessionproto.FastGUIEndpoint, sessionproto.MaxFastGUIEndpoints)
	for i := range stored.FastGUIEndpoints {
		stored.FastGUIEndpoints[i] = sessionproto.FastGUIEndpoint{
			ID:      fmt.Sprintf("ep-%d", i+1),
			Name:    fmt.Sprintf("端点 %d", i+1),
			BaseURL: "https://api.example.com/v1",
			Model:   "vision-m",
		}
	}
	f.host.Load()
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.see(zh.HarnesscfgFastGUIEndpointLimitReached(sessionproto.MaxFastGUIEndpoints))
	f.host.openFastGUIEditor(nil)
	if f.host.fastGUI.view != fastGUIViewMain {
		t.Fatal("已达 16 套上限时不得进入新增视图")
	}
}

func TestHostFastGUIKeyRevMissingSelfHealAndOriginChange(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		FastGUIEnabled:  true,
		FastGUIActiveID: "ep-missing",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{
				ID:      "ep-missing",
				Name:    "缺失密钥端点",
				BaseURL: "https://old.example.com/v1",
				Model:   "vision-1",
				HasKey:  false,
				KeyRev:  2, // KeyRev > 0 && !HasKey：远端密钥文件缺失/不可读
			},
			{
				ID:      "ep-keyed",
				Name:    "正常密钥端点",
				BaseURL: "https://keyed.example.com/v1",
				Model:   "vision-2",
				HasKey:  true,
				KeyRev:  1,
			},
			{
				ID:      "ep-keyless",
				Name:    "无密钥本地端点",
				BaseURL: "http://127.0.0.1:8000/v1",
				Model:   "vision-local",
				HasKey:  false,
				KeyRev:  0,
			},
		},
	}
	var saveCalls []map[string]any
	var testCalls []coreapi.FastGUITestRequest

	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored.Clone(), true, nil
		case "system.save_fastgui_endpoint":
			saveCalls = append(saveCalls, params)
			epID, _ := params["endpoint_id"].(string)
			for i := range stored.FastGUIEndpoints {
				if stored.FastGUIEndpoints[i].ID == epID {
					if v, ok := params["base_url"].(string); ok {
						stored.FastGUIEndpoints[i].BaseURL = v
					}
					if v, ok := params["api_key"].(string); ok {
						if v == "" {
							stored.FastGUIEndpoints[i].HasKey = false
							stored.FastGUIEndpoints[i].KeyRev = 0
						} else {
							stored.FastGUIEndpoints[i].HasKey = true
							stored.FastGUIEndpoints[i].KeyRev++
						}
					}
				}
			}
			return stored.Clone(), true, nil
		}
		return nil, false, nil
	})
	f.host.BindFastGUITest(func(_ context.Context, req coreapi.FastGUITestRequest) (coreapi.FastGUITestResult, error) {
		testCalls = append(testCalls, req)
		return coreapi.FastGUITestResult{OK: true}, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))

	// 1. KeyRev > 0 && !HasKey：展示缺失警示 + 清除按钮；换源站未填新密钥且未清除时拦截保存与试连。
	f.press(zh.HarnesscfgFastGUIEditItem("缺失密钥端点"))
	f.see(zh.HarnesscfgFastGUIKeyMissingNote(), zh.HarnesscfgThinkingTranslateClearKey())

	replaceTextField(f, zh.HarnesscfgThinkingTranslateBaseURL(), "https://new-origin.example.org/v1")
	f.see(zh.HarnesscfgThinkingTranslateOriginChangedNote())

	f.click(zh.HarnesscfgThinkingTranslateTest())
	f.see(zh.HarnesscfgThinkingTranslateTestFailed(zh.HarnesscfgThinkingTranslateNeedKeyOnOriginChange()))
	f.click(zh.CommonSave())
	f.see(zh.HarnesscfgThinkingTranslateNeedKeyOnOriginChange())
	if len(testCalls) != 0 || len(saveCalls) != 0 {
		t.Fatalf("KeyRev>0&&!HasKey 换源未清除/未重填时应拦截保存与试连：test=%d save=%d", len(testCalls), len(saveCalls))
	}

	// 点击「清除已存密钥」后可成功保存自愈（显式发送 api_key: ""，重置 KeyRev=0）。
	f.click(zh.HarnesscfgThinkingTranslateClearKey())
	f.see(zh.HarnesscfgFastGUIClearKeyNote())
	f.click(zh.CommonSave())
	f.refresh()
	if len(saveCalls) != 1 {
		t.Fatalf("清除后保存应调用 1 次 save_fastgui_endpoint，实际 %d 次", len(saveCalls))
	}
	rawKey, hasKeyField := saveCalls[0]["api_key"]
	if !hasKeyField || rawKey != "" {
		t.Fatalf("自愈清除应显式发送 api_key=\"\"，实际 %+v", saveCalls[0])
	}
	if stored.FastGUIEndpoints[0].KeyRev != 0 || stored.FastGUIEndpoints[0].HasKey {
		t.Fatalf("自愈后 KeyRev 应归零：%+v", stored.FastGUIEndpoints[0])
	}

	// 2. 正常密钥端点：半截 URL "https://" 不提前误报换源警告；换源填入新密钥后放行。
	f.press(zh.HarnesscfgFastGUIEditItem("正常密钥端点"))
	replaceTextField(f, zh.HarnesscfgThinkingTranslateBaseURL(), "https://")
	if f.tt.HasText(zh.HarnesscfgThinkingTranslateOriginChangedNote()) {
		t.Fatal("半截 URL 不应提前误报源站变更警告")
	}
	replaceTextField(f, zh.HarnesscfgThinkingTranslateBaseURL(), "https://another.example.net/v1")
	f.see(zh.HarnesscfgThinkingTranslateOriginChangedNote())
	f.typeInto(zh.HarnesscfgThinkingTranslateAPIKey(), "sk-new-origin")
	f.click(zh.CommonSave())
	f.refresh()
	if len(saveCalls) != 2 || saveCalls[1]["api_key"] != "sk-new-origin" {
		t.Fatalf("换源重填新密钥后保存失败：%+v", saveCalls)
	}

	// 3. KeyRev == 0 && !HasKey：无「清除已存密钥」按钮、无缺失警示，换源直接放行。
	f.press(zh.HarnesscfgFastGUIEditItem("无密钥本地端点"))
	if f.tt.HasText(zh.HarnesscfgThinkingTranslateClearKey()) || f.tt.HasText(zh.HarnesscfgFastGUIKeyMissingNote()) {
		t.Fatal("合法无密钥端点不应显示清除密钥按钮或密钥缺失警告")
	}
	replaceTextField(f, zh.HarnesscfgThinkingTranslateBaseURL(), "http://127.0.0.1:9000/v1")
	if f.tt.HasText(zh.HarnesscfgThinkingTranslateOriginChangedNote()) {
		t.Fatal("无密钥端点换源不应报源站变更密钥警告")
	}
	f.click(zh.CommonSave())
	f.refresh()
	if len(saveCalls) != 3 {
		t.Fatalf("无密钥端点换源应直接保存成功：calls=%d", len(saveCalls))
	}
}

func TestHostFastGUIFieldValidationAndEffortExcludesMax(t *testing.T) {
	stored := sessionproto.CoreSettings{DefaultHarness: sessionproto.HarnessAgy}
	saveCalls := 0
	testCalls := 0

	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored, true, nil
		case "system.save_fastgui_endpoint":
			saveCalls++
			return stored, true, nil
		}
		return nil, false, nil
	})
	f.host.BindFastGUITest(func(_ context.Context, _ coreapi.FastGUITestRequest) (coreapi.FastGUITestResult, error) {
		testCalls++
		return coreapi.FastGUITestResult{OK: true}, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.press(zh.HarnesscfgFastGUIAddEndpoint())

	// 1. 思考强度下拉不包含 max，包含「跟随默认」与其余合法档位。
	f.press(zh.HarnesscfgAgentEffort())
	f.see(zh.HarnesscfgFastGUIEffortDefault(), EffortLabel("none"), EffortLabel("low"), EffortLabel("medium"), EffortLabel("high"), EffortLabel("xhigh"))
	if f.tt.HasText(EffortLabel("max")) {
		t.Fatalf("FastGUI 思考强度下拉绝不能包含 %q", EffortLabel("max"))
	}
	f.tt.Key(0, ui.KeyEscape)
	f.refresh()

	// 2. 名称校验：空与超 80 runes 均拦截。
	f.typeInto(zh.HarnesscfgThinkingTranslateBaseURL(), "https://api.example.com/v1")
	f.typeInto(zh.HarnesscfgThinkingTranslateModel(), "vision-1")
	f.click(zh.CommonSave())
	f.see(zh.HarnesscfgFastGUINeedName(sessionproto.MaxFastGUIEndpointNameRunes))

	f.host.fastGUI.edit.name = strings.Repeat("端", sessionproto.MaxFastGUIEndpointNameRunes+1)
	f.refresh()
	f.click(zh.CommonSave())
	f.see(zh.HarnesscfgFastGUINeedName(sessionproto.MaxFastGUIEndpointNameRunes))

	// 3. URL 校验：含 ?query、#fragment、userinfo、非 http/https 均拦截保存与试连。
	f.host.fastGUI.edit.name = "有效名称"
	for _, badURL := range []string{
		"https://api.example.com/v1?api_key=1",
		"https://api.example.com/v1#section",
		"https://user:pass@api.example.com/v1",
		"ftp://api.example.com/v1",
	} {
		replaceTextField(f, zh.HarnesscfgThinkingTranslateBaseURL(), badURL)
		f.click(zh.CommonSave())
		f.see(zh.HarnesscfgFastGUIBaseURLInvalid())
		f.click(zh.HarnesscfgThinkingTranslateTest())
		f.see(zh.HarnesscfgThinkingTranslateTestFailed(zh.HarnesscfgFastGUIBaseURLInvalid()))
	}

	// 4. Model 含空白与 API Key 含空白均拦截。
	replaceTextField(f, zh.HarnesscfgThinkingTranslateBaseURL(), "https://api.example.com/v1")
	replaceTextField(f, zh.HarnesscfgThinkingTranslateModel(), "bad model")
	f.click(zh.CommonSave())
	f.see(zh.HarnesscfgFastGUIModelInvalid(200))

	replaceTextField(f, zh.HarnesscfgThinkingTranslateModel(), "vision-1")
	replaceTextField(f, zh.HarnesscfgThinkingTranslateAPIKey(), "sk bad key")
	f.click(zh.CommonSave())
	f.see(zh.HarnesscfgFastGUIAPIKeyInvalid())

	if saveCalls != 0 || testCalls != 0 {
		t.Fatalf("非法输入不应发起任何保存或试连请求：save=%d test=%d", saveCalls, testCalls)
	}
}

func TestHostFastGUITestBusyMutexAndFieldEditDropsLateReply(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		FastGUIActiveID: "ep-1",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{
				ID:              "ep-1",
				Name:            "主端点",
				BaseURL:         "https://api.example.com/v1",
				Model:           "vision-1",
				ReasoningEffort: "low",
				HasKey:          true,
				KeyRev:          1,
			},
		},
	}
	var testReqs []coreapi.FastGUITestRequest
	coreFallbackCalls := 0
	testReply := coreapi.FastGUITestResult{OK: true, LatencyMs: 312}

	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored.Clone(), true, nil
		case "system.test_fastgui":
			coreFallbackCalls++
			if got, _ := params["endpoint_id"].(string); got != "ep-1" {
				t.Errorf("回退 core.TestFastGUI 应传 endpoint_id=ep-1：%+v", params)
			}
			return coreapi.FastGUITestResult{OK: true}, true, nil
		}
		return nil, false, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.press(zh.HarnesscfgFastGUIEditItem("主端点"))

	// 1. 未绑定 FastGUITestCaller 时回退 core.TestFastGUI（无耗时展示通用通过文案）。
	f.click(zh.HarnesscfgThinkingTranslateTest())
	f.see(zh.HarnesscfgFastGUITestOK())
	if coreFallbackCalls != 1 {
		t.Fatalf("未绑定调用器时应回退调用 1 次 system.test_fastgui，实际 %d 次", coreFallbackCalls)
	}

	// 2. 任一字段修改立即清空旧结果条（测 Model、Effort、ClearKey、Name）。
	f.typeInto(zh.HarnesscfgThinkingTranslateModel(), "-v2")
	if f.tt.HasText(zh.HarnesscfgFastGUITestOK()) {
		t.Fatal("修改 Model 后应立即清除旧测试成功提示")
	}

	// 绑定 FastGUITestCaller 并验证 busy 互斥与请求入参。
	f.host.BindFastGUITest(func(_ context.Context, req coreapi.FastGUITestRequest) (coreapi.FastGUITestResult, error) {
		testReqs = append(testReqs, req)
		return testReply, nil
	})

	q := f.queued()
	f.click(zh.HarnesscfgThinkingTranslateTest())
	if !f.host.fastGUI.busy || !f.host.fastGUI.edit.testing {
		t.Fatal("试连进行中应进入表单级 busy 状态")
	}
	f.see(zh.HarnesscfgThinkingTranslateTesting())
	if !f.controlDisabled(zh.CommonSave()) || !f.controlDisabled(zh.CommonDelete()) || !f.controlDisabled(zh.CommonCancel()) {
		t.Fatal("试连期间保存/删除/取消按钮应全部置灰禁用")
	}
	// Esc 与遮罩点击均被阻止关闭。
	f.tt.Key(0, ui.KeyEscape)
	f.refresh()
	if !f.host.fastGUI.open {
		t.Fatal("试连 busy 期间按 Esc 不应关闭弹窗")
	}
	f.tt.ClickAt(ui.Point{X: 4, Y: 4})
	f.refresh()
	if !f.host.fastGUI.open {
		t.Fatal("试连 busy 期间点遮罩不应关闭弹窗")
	}
	// 重入试连与保存均被互斥拦住。
	f.host.runFastGUITest()
	f.host.saveFastGUIEndpoint()
	if len(*q) != 1 {
		t.Fatalf("busy 互斥期间不应排队额外请求，队列长度=%d", len(*q))
	}

	// 放行第 1 次试连，检查请求参数与成功结果（含实测耗时 312 ms）。
	f.drain(q)
	f.see(zh.HarnesscfgFastGUITestOKLatency(312))
	if len(testReqs) != 1 || testReqs[0].EndpointID != "ep-1" ||
		testReqs[0].Model == nil || *testReqs[0].Model != "vision-1-v2" ||
		testReqs[0].APIKey != nil ||
		testReqs[0].ReasoningEffort == nil || *testReqs[0].ReasoningEffort != "low" {
		t.Fatalf("试连请求参数不符：%+v", testReqs)
	}

	// 切换思考强度下拉立即清旧结果。
	f.pick(zh.HarnesscfgAgentEffort(), EffortLabel("high"))
	if f.tt.HasText(zh.HarnesscfgFastGUITestOKLatency(312)) {
		t.Fatal("修改思考强度后应立即清除旧测试结果")
	}

	// 验证修改 Name、BaseURL、APIKey、ClearKey 也均立即清除旧测试结果。
	for _, mutate := range []struct {
		label string
		fn    func()
	}{
		{"Name", func() { f.typeInto(zh.HarnesscfgName(), "2") }},
		{"BaseURL", func() { f.typeInto(zh.HarnesscfgThinkingTranslateBaseURL(), "/extra") }},
		{"APIKey", func() { f.typeInto(zh.HarnesscfgThinkingTranslateAPIKey(), "sk-fresh") }},
		{"ClearKey", func() { f.click(zh.HarnesscfgThinkingTranslateClearKey()) }},
	} {
		f.click(zh.HarnesscfgThinkingTranslateTest())
		f.drain(q)
		f.see(zh.HarnesscfgFastGUITestOKLatency(312))
		mutate.fn()
		if f.tt.HasText(zh.HarnesscfgFastGUITestOKLatency(312)) {
			t.Fatalf("修改 %s 后应立即清除旧测试结果", mutate.label)
		}
	}
	// 恢复 APIKey/ClearKey 状态以便继续测晚到回包。
	f.click(zh.HarnesscfgThinkingTranslateKeepKey())
	replaceTextField(f, zh.HarnesscfgThinkingTranslateBaseURL(), "https://api.example.com/v1")

	// 3. 晚到回包丢弃验证 A：试连发出后触发字段变更回调，再到达的晚回包必须被丢弃。
	testReply = coreapi.FastGUITestResult{OK: true, LatencyMs: 111}
	f.click(zh.HarnesscfgThinkingTranslateTest())
	lateA := take(t, q)
	f.host.fastGUI.edit.model = "vision-changed-a"
	f.host.onFastGUIEditChanged()
	lateA()
	f.refresh()
	if f.host.fastGUI.edit.testing || f.host.fastGUI.busy || f.tt.HasText(zh.HarnesscfgFastGUITestOKLatency(111)) {
		t.Fatalf("改字段后晚到的试连成功回包必须被丢弃：testing=%v busy=%v", f.host.fastGUI.edit.testing, f.host.fastGUI.busy)
	}

	// 4. 晚到回包丢弃验证 B：即使字段在队列未排空前被直接改动，回包到达后也必须清除 busy 并丢弃旧结果。
	testReply = coreapi.FastGUITestResult{OK: false, Error: "HTTP 502 bad gateway"}
	f.click(zh.HarnesscfgThinkingTranslateTest())
	lateB := take(t, q)
	f.host.fastGUI.edit.baseURL = "https://changed-inflight.example.com/v1"
	lateB()
	f.refresh()
	if f.host.fastGUI.edit.testing || f.host.fastGUI.busy {
		t.Fatalf("晚到回包后应退出 busy：testing=%v busy=%v", f.host.fastGUI.edit.testing, f.host.fastGUI.busy)
	}
	if f.tt.HasText("HTTP 502 bad gateway") {
		t.Fatal("字段变更后晚到的失败回包绝不能渲染到界面")
	}
}

func TestHostFastGUIEndToEndPersistenceWithCoreServe(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	zh := locales.In("zh-Hans")
	f.see(zh.HarnesscfgFastGUI(), zh.HarnesscfgFastGUIOff())

	// 打开主设置弹窗 -> 添加端点并保存 -> 开启总开关与 MaxTurns=60 -> 保存。
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.press(zh.HarnesscfgFastGUIAddEndpoint())
	f.typeInto(zh.HarnesscfgName(), "本地视觉端点")
	f.typeInto(zh.HarnesscfgThinkingTranslateBaseURL(), "https://vision.example.com/v1")
	f.typeInto(zh.HarnesscfgThinkingTranslateAPIKey(), "sk-e2e-secret-key")
	f.typeInto(zh.HarnesscfgThinkingTranslateModel(), "vision-e2e")
	f.pick(zh.HarnesscfgAgentEffort(), EffortLabel("medium"))
	f.click(zh.CommonSave())
	f.refresh()

	f.press(zh.HarnesscfgFastGUIEnabled())
	replaceTextField(f, zh.HarnesscfgFastGUIMaxTurns(), "60")
	f.click(zh.CommonSave())
	f.refresh()
	f.click(zh.CommonCancel())
	f.refresh()

	// 验证 settings.json 持久化非敏感字段且绝不包含密钥明文，密钥单独落 0o600 版本文件。
	settingsJSON := f.serve.Read(".config/zeta-dev/settings.json")
	if !strings.Contains(settingsJSON, `"fastgui_enabled": true`) ||
		!strings.Contains(settingsJSON, `"fastgui_max_turns": 60`) ||
		!strings.Contains(settingsJSON, `"vision-e2e"`) {
		t.Fatalf("settings.json 未正确持久化 FastGUI 配置：%s", settingsJSON)
	}
	if strings.Contains(settingsJSON, "sk-e2e-secret-key") {
		t.Fatalf("settings.json 绝不能包含 API Key 明文：%s", settingsJSON)
	}
	keyFiles, err := os.ReadDir(filepath.Join(f.serve.Home, ".config/zeta-dev/fastgui-keys"))
	if err != nil || len(keyFiles) != 1 {
		t.Fatalf("fastgui-keys 应存在 1 个版本化密钥文件：err=%v files=%v", err, keyFiles)
	}

	// 重新 Load 后入口摘要准确恢复。
	f.host.Load()
	f.see(zh.HarnesscfgFastGUIOn("本地视觉端点"))
}

func TestHostFastGUISaveDeleteSwitchFailuresRetainDraft(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		FastGUIEnabled:  false,
		FastGUIActiveID: "ep-1",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-1", Name: "端点一", BaseURL: "https://one.example.com/v1", Model: "vision-1"},
			{ID: "ep-2", Name: "端点二", BaseURL: "https://two.example.com/v1", Model: "vision-2"},
		},
	}
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored.Clone(), true, nil
		case "system.set_settings":
			return nil, true, errors.New("switch rejected")
		case "system.save_fastgui_endpoint":
			return nil, true, errors.New("endpoint save rejected")
		case "system.delete_fastgui_endpoint":
			return nil, true, errors.New("endpoint delete rejected")
		}
		return nil, false, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))

	// 1. 切换端点失败留在主视图并展示错误，同时不丢失 MaxTurns 草稿。
	replaceTextField(f, zh.HarnesscfgFastGUIMaxTurns(), "30")
	f.press("端点二")
	f.see("switch rejected")
	if !f.host.fastGUI.open || f.host.fastGUI.view != fastGUIViewMain || f.host.fastGUI.maxTurnsText != "30" {
		t.Fatalf("切换失败不应关闭弹窗或丢草稿：%+v", f.host.fastGUI)
	}

	// 2. 编辑端点保存失败保留草稿；删除失败留在编辑视图并展示错误。
	f.press(zh.HarnesscfgFastGUIEditItem("端点一"))
	replaceTextField(f, zh.HarnesscfgThinkingTranslateModel(), "vision-draft")
	f.click(zh.CommonSave())
	f.see("endpoint save rejected")
	if f.host.fastGUI.view != fastGUIViewEdit || f.host.fastGUI.edit.model != "vision-draft" {
		t.Fatalf("保存端点失败应保留草稿：view=%v model=%q", f.host.fastGUI.view, f.host.fastGUI.edit.model)
	}

	f.click(zh.CommonDelete())
	clickLastEnabledButton(f, zh.CommonDelete())
	f.see("endpoint delete rejected")
	if f.host.fastGUI.view != fastGUIViewEdit || f.host.fastGUI.deleting || f.host.fastGUI.busy {
		t.Fatalf("删除端点失败应留在编辑视图并清除 busy：view=%v deleting=%v busy=%v", f.host.fastGUI.view, f.host.fastGUI.deleting, f.host.fastGUI.busy)
	}
}

func TestHostFastGUIDeleteDialogStaysOnTopOnSyncGenAndRebuild(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		NextSuggestion:  false,
		FastGUIActiveID: "ep-1",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-1", Name: "端点一", BaseURL: "https://one.example.com/v1", Model: "vision-1"},
		},
	}
	deleteCalls := 0
	nextSuggestion := true

	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored.Clone(), true, nil
		case "system.set_settings":
			if v, ok := params["next_suggestion"].(bool); ok {
				stored.NextSuggestion = v
			}
			return stored.Clone(), true, nil
		case "system.delete_fastgui_endpoint":
			deleteCalls++
			stored.FastGUIEndpoints = nil
			stored.FastGUIActiveID = ""
			return stored.Clone(), true, nil
		}
		return nil, false, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))
	f.press(zh.HarnesscfgFastGUIEditItem("端点一"))

	// 场景 1：删除确认框打开期间，其他主机设置的 applyCoreWrite 完成并递增 h.syncGen。
	q := f.queued()
	f.host.applySettings(&f.host.nextSuggestionWorking, sessionproto.CoreSettingsPatch{NextSuggestion: &nextSuggestion})
	f.click(zh.CommonDelete())
	f.see(zh.HarnesscfgFastGUIDeleteTitle("端点一"))
	if !f.host.fastGUI.askDelete || !f.host.fastGUI.busy {
		t.Fatalf("打开删除确认框后应处于 askDelete+busy：askDelete=%v busy=%v", f.host.fastGUI.askDelete, f.host.fastGUI.busy)
	}
	f.drain(q)
	f.refresh()

	clickLastEnabledButton(f, zh.CommonCancel())
	if f.host.fastGUI.askDelete || f.host.fastGUI.busy {
		t.Fatalf("其他设置写回递增 syncGen 后，删除确认框的取消按钮应仍可点击并恢复非 busy：askDelete=%v busy=%v", f.host.fastGUI.askDelete, f.host.fastGUI.busy)
	}
	if deleteCalls != 0 || f.host.fastGUI.view != fastGUIViewEdit {
		t.Fatalf("取消删除不应发出删除请求或离开编辑视图：calls=%d view=%v", deleteCalls, f.host.fastGUI.view)
	}

	// 场景 2：删除确认框打开期间，外层 outerKey 的其他字段变化触发 FormDialog 重建。
	f.click(zh.CommonDelete())
	f.see(zh.HarnesscfgFastGUIDeleteTitle("端点一"))
	f.host.fastGUI.edit.keyRev++
	f.refresh()

	clickLastEnabledButton(f, zh.CommonDelete())
	if f.host.fastGUI.askDelete || !f.host.fastGUI.deleting {
		t.Fatalf("外层 FormDialog 重建后，点击删除确认框的删除按钮应关闭确认框并开始删除：askDelete=%v deleting=%v", f.host.fastGUI.askDelete, f.host.fastGUI.deleting)
	}
	f.drain(q)
	if f.host.fastGUI.askDelete || f.host.fastGUI.busy {
		t.Fatalf("删除完成后应恢复非 busy：askDelete=%v busy=%v", f.host.fastGUI.askDelete, f.host.fastGUI.busy)
	}
	if deleteCalls != 1 || f.host.fastGUI.view != fastGUIViewMain {
		t.Fatalf("点击确认删除后应删除端点并返回主视图：calls=%d view=%v", deleteCalls, f.host.fastGUI.view)
	}
}

func TestHostFastGUIAllowFailoverDuplicateAndPhoneMcpWarning(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		FastGUIEnabled:  true,
		FastGUIActiveID: "ep-1",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{
				ID:              "ep-1",
				Name:            "主视觉",
				BaseURL:         "https://primary.example.com/v1",
				Model:           "vision-pro",
				ReasoningEffort: "low",
				HasKey:          true,
				KeyRev:          1,
				AllowFailover:   false,
			},
		},
	}
	phoneStatus := coreapi.PhoneMcpStatus{
		BinaryReady: true,
		Harnesses: []coreapi.PhoneMcpHarnessStatus{
			{Harness: sessionproto.HarnessCodex, CLIInstalled: true, Configured: true, UpToDate: false},
		},
	}
	installCalls := 0
	var lastSaveParams map[string]any

	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored.Clone(), true, nil
		case "config.phone_mcp.status":
			return phoneStatus, true, nil
		case "config.phone_mcp.install":
			installCalls++
			phoneStatus.Harnesses[0].UpToDate = true
			return phoneStatus, true, nil
		case "system.save_fastgui_endpoint":
			lastSaveParams = params
			allow, _ := params["allow_failover"].(bool)
			epID, _ := params["endpoint_id"].(string)
			name, _ := params["name"].(string)
			baseURL, _ := params["base_url"].(string)
			model, _ := params["model"].(string)
			effort, _ := params["reasoning_effort"].(string)
			if epID == "" {
				stored.FastGUIEndpoints = append(stored.FastGUIEndpoints, sessionproto.FastGUIEndpoint{
					ID:              "ep-2",
					Name:            name,
					BaseURL:         baseURL,
					Model:           model,
					ReasoningEffort: effort,
					AllowFailover:   allow,
				})
			} else {
				for i := range stored.FastGUIEndpoints {
					if stored.FastGUIEndpoints[i].ID == epID {
						stored.FastGUIEndpoints[i].AllowFailover = allow
					}
				}
			}
			return stored.Clone(), true, nil
		}
		return nil, false, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgFastGUI()))

	// 1. 兜底提示与 PhoneMcpStatus 警告 + 一键安装/更新按钮。
	f.see(zh.HarnesscfgFastGUINewChatHint())
	f.see(zh.HarnesscfgFastGUIPhoneMcpWarning(), zh.HarnesscfgFastGUIPhoneMcpFix())
	f.click(zh.HarnesscfgFastGUIPhoneMcpFix())
	f.refresh()
	if installCalls != 1 {
		t.Fatalf("点击一键修复应调用 1 次 config.phone_mcp.install，实际 %d 次", installCalls)
	}
	if f.tt.HasText(zh.HarnesscfgFastGUIPhoneMcpWarning()) {
		t.Fatal("修复 zeta-phone-use 后警告应立即消失")
	}

	// 2. 编辑弹窗开启「允许作为自动故障转移备用」并保存，列表摘要展示「允许故障转移」。
	f.press(zh.HarnesscfgFastGUIEditItem("主视觉"))
	f.see(zh.HarnesscfgFastGUIAllowFailover(), zh.HarnesscfgFastGUIAllowFailoverNote())
	f.press(zh.HarnesscfgFastGUIAllowFailover())
	f.click(zh.CommonSave())
	f.refresh()
	if lastSaveParams["allow_failover"] != true || !stored.FastGUIEndpoints[0].AllowFailover {
		t.Fatalf("保存端点应透传 allow_failover=true：params=%+v stored=%+v", lastSaveParams, stored.FastGUIEndpoints[0])
	}
	f.see(zh.HarnesscfgFastGUIAllowFailoverTag())

	// 3. 点击「复制端点」进入新建草稿，预填字段且绝不复制密钥。
	f.press(zh.HarnesscfgFastGUIDuplicateItem("主视觉"))
	if f.host.fastGUI.view != fastGUIViewEdit || f.host.fastGUI.edit.endpointID != "" {
		t.Fatalf("复制端点应进入新建视图且 endpointID 为空：%+v", f.host.fastGUI.edit)
	}
	e := f.host.fastGUI.edit
	if e.name != zh.HarnesscfgFastGUIDuplicateName("主视觉") ||
		e.baseURL != "https://primary.example.com/v1" ||
		e.model != "vision-pro" ||
		e.effort != "low" ||
		!e.allowFailover ||
		e.hasKey || e.keyRev != 0 || e.apiKey != "" {
		t.Fatalf("复制端点预填字段或密钥隔离异常：%+v", e)
	}
	f.click(zh.CommonSave())
	f.refresh()
	if len(stored.FastGUIEndpoints) != 2 || stored.FastGUIEndpoints[1].Name != zh.HarnesscfgFastGUIDuplicateName("主视觉") || !stored.FastGUIEndpoints[1].AllowFailover {
		t.Fatalf("保存复制端点失败：%+v", stored.FastGUIEndpoints)
	}
}

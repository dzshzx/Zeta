package harnesscfg

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestHostThinkingTranslateSettingsSaveAndTestConnection(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:           sessionproto.HarnessAgy,
		AutoTitle:                true,
		IdleMinutes:              10,
		ThinkingTranslateEnabled: false,
		ThinkingTranslateBaseURL: "",
		ThinkingTranslateModel:   "",
		ThinkingTranslateHasKey:  false,
		ThinkingTranslateKeyRev:  0,
	}
	var lastSetParams map[string]any
	var testReqs []coreapi.ThinkingTranslateTestRequest
	testShouldFail := true

	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored, true, nil
		case "system.set_settings":
			lastSetParams = params
			if v, ok := params["thinking_translate_enabled"].(bool); ok {
				stored.ThinkingTranslateEnabled = v
			}
			if v, ok := params["thinking_translate_base_url"].(string); ok {
				stored.ThinkingTranslateBaseURL = v
			}
			if v, ok := params["thinking_translate_model"].(string); ok {
				stored.ThinkingTranslateModel = v
			}
			if v, ok := params["thinking_translate_reasoning_effort"].(string); ok {
				stored.ThinkingTranslateReasoningEffort = v
			}
			if v, ok := params["thinking_translate_api_key"].(string); ok {
				if v == "" {
					if stored.ThinkingTranslateHasKey {
						stored.ThinkingTranslateKeyRev++
					}
					stored.ThinkingTranslateHasKey = false
				} else {
					stored.ThinkingTranslateHasKey = true
					stored.ThinkingTranslateKeyRev++
				}
			}
			return stored, true, nil
		}
		return nil, false, nil
	})
	f.host.BindThinkingTranslateTest(func(_ context.Context, req coreapi.ThinkingTranslateTestRequest) (coreapi.ThinkingTranslateTestResult, error) {
		testReqs = append(testReqs, req)
		if testShouldFail {
			return coreapi.ThinkingTranslateTestResult{OK: false, Error: "HTTP 401 unauthorized"}, nil
		}
		return coreapi.ThinkingTranslateTestResult{OK: true}, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	en := locales.In("en")

	// 1. 入口行可见且初始为「未开启」。
	f.see(zh.HarnesscfgThinkingTranslate(), zh.HarnesscfgThinkingTranslateOff())

	// 2. 点开表单弹窗，校验配置项、轻量非推理模型提示、思考强度下拉（剔除 max）与测试连接按钮。
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgThinkingTranslate()))
	f.see(
		zh.HarnesscfgThinkingTranslateEnabled(),
		zh.HarnesscfgThinkingTranslateBaseURL(),
		zh.HarnesscfgThinkingTranslateAPIKey(),
		zh.HarnesscfgThinkingTranslateModel(),
		zh.HarnesscfgThinkingTranslateModelNote(),
		zh.HarnesscfgAgentEffort(),
		zh.HarnesscfgThinkingTranslateReasoningEffortNote(),
		zh.HarnesscfgThinkingTranslateTest(),
	)
	f.press(zh.HarnesscfgAgentEffort())
	f.see(zh.HarnesscfgFastGUIEffortDefault(), EffortLabel("none"), EffortLabel("low"), EffortLabel("medium"), EffortLabel("high"), EffortLabel("xhigh"))
	if f.tt.HasText(EffortLabel("max")) {
		t.Fatalf("思维链翻译思考强度下拉绝不能包含 %q", EffortLabel("max"))
	}
	f.tt.Key(0, ui.KeyEscape)
	f.refresh()
	f.pick(zh.HarnesscfgAgentEffort(), EffortLabel("none"))

	// 3. 空配置点测试连接：拦截提示且不发请求，切英文后报错即时更新。
	f.click(zh.HarnesscfgThinkingTranslateTest())
	f.see(zh.HarnesscfgThinkingTranslateTestFailed(zh.HarnesscfgThinkingTranslateNeedConfig()))
	if len(testReqs) != 0 {
		t.Fatalf("缺少配置时不应发起测试连接请求，实际 %d 次", len(testReqs))
	}
	f.tt.SetLocale("en")
	f.tt.Frame()
	f.see(en.HarnesscfgThinkingTranslateTestFailed(en.HarnesscfgThinkingTranslateNeedConfig()))
	f.tt.SetLocale("zh-Hans")
	f.tt.Frame()

	// 4. 填写配置并测试连接（先失败再成功）。
	f.typeInto(zh.HarnesscfgThinkingTranslateBaseURL(), "https://api.example.com/v1")
	f.typeInto(zh.HarnesscfgThinkingTranslateAPIKey(), "sk-secret-123")
	f.typeInto(zh.HarnesscfgThinkingTranslateModel(), "gpt-4o-mini")

	f.click(zh.HarnesscfgThinkingTranslateTest())
	f.see(zh.HarnesscfgThinkingTranslateTestFailed("HTTP 401 unauthorized"))
	if f.host.translateForm.testErr == nil || f.host.translateForm.testErr.Error() != "HTTP 401 unauthorized" {
		t.Fatalf("上游失败错误应统一存入 testErr：got=%v", f.host.translateForm.testErr)
	}
	if len(testReqs) != 1 || testReqs[0].BaseURL == nil || *testReqs[0].BaseURL != "https://api.example.com/v1" ||
		testReqs[0].APIKey == nil || *testReqs[0].APIKey != "sk-secret-123" ||
		testReqs[0].Model == nil || *testReqs[0].Model != "gpt-4o-mini" ||
		testReqs[0].ReasoningEffort == nil || *testReqs[0].ReasoningEffort != "none" {
		t.Fatalf("测试连接入参不对：%+v", testReqs)
	}

	testShouldFail = false
	f.click(zh.HarnesscfgThinkingTranslateTest())
	f.see(zh.HarnesscfgThinkingTranslateTestOK())

	// 5. 开启自动翻译并保存 -> 经 system.set_settings 写入并关闭弹窗，行尾显示「已开启 · gpt-4o-mini」。
	f.press(zh.HarnesscfgThinkingTranslateEnabled())
	f.click(zh.CommonSave())
	f.refresh()
	if f.host.translateForm.open {
		t.Fatal("保存成功后应关闭思维链翻译弹窗")
	}
	if got, _ := lastSetParams["thinking_translate_enabled"].(bool); !got {
		t.Fatalf("未写入 thinking_translate_enabled=true：%+v", lastSetParams)
	}
	if got, _ := lastSetParams["thinking_translate_api_key"].(string); got != "sk-secret-123" {
		t.Fatalf("未写入 thinking_translate_api_key：%+v", lastSetParams)
	}
	if got, ok := lastSetParams["thinking_translate_reasoning_effort"].(string); !ok || got != "none" {
		t.Fatalf("未写入 thinking_translate_reasoning_effort=none：%+v", lastSetParams)
	}
	f.see(zh.HarnesscfgThinkingTranslateOn("gpt-4o-mini"))

	// 6. 重新打开弹窗：不回显已存密钥原文，显示「留空则保持不变」与「清除已存密钥」，且回显已存思考强度。
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgThinkingTranslate()))
	if f.tt.HasText("sk-secret-123") {
		t.Fatal("已存 API Key 绝不能回显明文")
	}
	if f.host.translateForm.reasoningEffort != "none" {
		t.Fatalf("重开弹窗应回显已存思考强度 none，实际 %q", f.host.translateForm.reasoningEffort)
	}
	if keyField, ok := f.tt.AccessByRole(ui.RoleTextField, zh.HarnesscfgThinkingTranslateAPIKey()); !ok || keyField.Value != "" {
		t.Fatalf("API Key 输入框应为空，实际 ok=%v val=%q", ok, keyField.Value)
	}
	f.see(zh.HarnesscfgThinkingTranslateClearKey())
	// 切回「跟随默认」（""）并测试连接：必须显式透传非 nil 空串以覆盖主机已存值。
	f.pick(zh.HarnesscfgAgentEffort(), zh.HarnesscfgFastGUIEffortDefault())
	f.click(zh.HarnesscfgThinkingTranslateTest())
	if len(testReqs) != 3 || testReqs[2].ReasoningEffort == nil || *testReqs[2].ReasoningEffort != "" {
		t.Fatalf("切回跟随默认后试连应显式发送空串 ReasoningEffort：%+v", testReqs)
	}

	// 7. 更改 Base URL 到不同源站且未填新密钥/未清除：展示警告并拦截保存与试连。
	f.host.translateForm.baseURL = "https://other.example.org/v1"
	f.refresh()
	f.see(zh.HarnesscfgThinkingTranslateOriginChangedNote())
	f.click(zh.CommonSave())
	f.see(zh.HarnesscfgThinkingTranslateNeedKeyOnOriginChange())
	if !f.host.translateForm.open {
		t.Fatal("换源站省略密钥时应拦截保存并保持弹窗打开")
	}

	// 8. 点击「清除已存密钥」后再保存：显式传 thinking_translate_api_key: "" 清空旧密钥。
	f.click(zh.HarnesscfgThinkingTranslateClearKey())
	f.see(zh.HarnesscfgThinkingTranslateClearKeyNote())
	f.click(zh.CommonSave())
	f.refresh()
	if f.host.translateForm.open {
		t.Fatal("清除旧密钥并改源站后保存应成功关闭弹窗")
	}
	rawKey, hasKeyField := lastSetParams["thinking_translate_api_key"]
	if !hasKeyField || rawKey != "" {
		t.Fatalf("清除已存密钥时应显式发送空串 thinking_translate_api_key，实际 %+v", lastSetParams)
	}
	if stored.ThinkingTranslateHasKey {
		t.Fatal("清空密钥后 stored.ThinkingTranslateHasKey 应为 false")
	}
}

func TestHostThinkingTranslateSaveFailureRetainsDraftAndFallbackCoreTest(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:           sessionproto.HarnessAgy,
		ThinkingTranslateEnabled: true,
		ThinkingTranslateBaseURL: "https://api.example.com/v1",
		ThinkingTranslateModel:   "gpt-4o-mini",
		ThinkingTranslateHasKey:  true,
		ThinkingTranslateKeyRev:  1,
	}
	coreTestCalls := 0
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored, true, nil
		case "system.set_settings":
			return nil, true, errors.New("save rejected")
		case "system.test_thinking_translate":
			coreTestCalls++
			if _, hasKey := params["api_key"]; hasKey {
				t.Errorf("同源站未填新密钥时不应发送 api_key：%+v", params)
			}
			return coreapi.ThinkingTranslateTestResult{OK: true}, true, nil
		}
		return nil, false, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgThinkingTranslate()))

	// 未绑定自定义 ThinkingTranslateTestCaller 时回退 core.TestThinkingTranslate。
	f.click(zh.HarnesscfgThinkingTranslateTest())
	f.see(zh.HarnesscfgThinkingTranslateTestOK())
	if coreTestCalls != 1 {
		t.Fatalf("期望回退调用 1 次 system.test_thinking_translate，实际 %d 次", coreTestCalls)
	}

	// 保存失败时保留弹窗与草稿并在表单内展示错误。
	f.host.translateForm.model = "gpt-4.1-mini"
	f.refresh()
	f.click(zh.CommonSave())
	f.see("save rejected")
	if !f.host.translateForm.open || strings.TrimSpace(f.host.translateForm.model) != "gpt-4.1-mini" {
		t.Fatalf("保存失败应保留弹窗与草稿：open=%v model=%q", f.host.translateForm.open, f.host.translateForm.model)
	}
}

// C12-Win: 已有孤立旧密钥但 origBaseURL 为空时，填写新合法 BaseURL 应触发警告并拦截保存与试连；
// 输入半截 URL（如 "https://"）时不提前误报源站变更警告。
func TestHostThinkingTranslateOrphanKeyOriginChangeAndPartialURL(t *testing.T) {
	stored := sessionproto.CoreSettings{
		DefaultHarness:           sessionproto.HarnessAgy,
		ThinkingTranslateEnabled: false,
		ThinkingTranslateBaseURL: "",
		ThinkingTranslateModel:   "gpt-4o-mini",
		ThinkingTranslateHasKey:  true,
		ThinkingTranslateKeyRev:  1,
	}
	testCalls := 0
	saveCalls := 0
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("zh-Hans")

	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "system.settings":
			return stored, true, nil
		case "system.set_settings":
			saveCalls++
			return stored, true, nil
		}
		return nil, false, nil
	})
	f.host.BindThinkingTranslateTest(func(_ context.Context, _ coreapi.ThinkingTranslateTestRequest) (coreapi.ThinkingTranslateTestResult, error) {
		testCalls++
		return coreapi.ThinkingTranslateTestResult{OK: true}, nil
	})
	f.host.Load()
	f.refresh()

	zh := locales.In("zh-Hans")
	f.press(zh.HarnesscfgOpenEntry(zh.HarnesscfgThinkingTranslate()))

	// 1. 刚输入半截 URL "https://" 不提前显示源站变更警告。
	f.host.translateForm.baseURL = "https://"
	f.refresh()
	if f.tt.HasText(zh.HarnesscfgThinkingTranslateOriginChangedNote()) {
		t.Fatal("输入半截 URL 时不应误报源站已变更警告")
	}

	// 2. 填新合法 BaseURL，虽然 origBaseURL 为空，但 hasKey=true -> 必须显示警告并拦截保存与测试连接。
	f.host.translateForm.baseURL = "https://new.example.com/v1"
	f.refresh()
	f.see(zh.HarnesscfgThinkingTranslateOriginChangedNote())

	f.click(zh.HarnesscfgThinkingTranslateTest())
	f.see(zh.HarnesscfgThinkingTranslateTestFailed(zh.HarnesscfgThinkingTranslateNeedKeyOnOriginChange()))
	if testCalls != 0 {
		t.Fatalf("孤立旧密钥填写新源站未给新密钥/未清除时不应发试连请求，实际 %d 次", testCalls)
	}

	f.click(zh.CommonSave())
	f.see(zh.HarnesscfgThinkingTranslateNeedKeyOnOriginChange())
	if saveCalls != 0 || !f.host.translateForm.open {
		t.Fatalf("孤立旧密钥填写新源站未给新密钥/未清除时应拦截保存：saveCalls=%d open=%v", saveCalls, f.host.translateForm.open)
	}
}

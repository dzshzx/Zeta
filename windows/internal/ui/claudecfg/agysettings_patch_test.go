package claudecfg

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// 保存只发改过的字段（与打开时读到的比）：没动的信任工作区、编排模型不发，免得盖掉在别处（如终端里）对 settings.json 的修改；
// 按 ID 写的编排模型只改了思考强度时，模型本身不发，不被改写成别的写法。
func TestAgySettingsSaveSendsOnlyChangedFields(t *testing.T) {
	initial := coreapi.AgySettings{
		Orchestrator: coreapi.AgyOrchestrator{
			Executor: "Gemini 4 Neon (Medium)", ExecutorModel: "models/gemini-4-neon", ExecutorEffort: "medium",
		},
		TrustedWorkspaces: []string{"/w/a"},
	}
	var sent []map[string]any
	f := newFixture(t, Options{Harness: "agy"})
	f.page.SetModelChoices([]Model{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "models/gemini-4-neon", EffortLevels: []string{"low", "medium", "high"}},
	}, ModelSourceHarness, false)
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.agy.settings.read":
			return initial, true, nil
		case "config.agy.settings.update":
			sent = append(sent, params)
			return initial, true, nil
		}
		return nil, false, nil
	})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgAgySettings()))
	f.press(locales.ClaudecfgSandbox())
	f.page.agySet.executorEffort = "high"
	f.click(locales.CommonSave())
	if len(sent) != 1 {
		t.Fatalf("点保存应发 1 次，实际 %d 次", len(sent))
	}
	b, _ := json.Marshal(sent[0])
	const want = `{"harness":"agy","patch":{"enableTerminalSandbox":true,"orchestrator":{"executorEffort":"high"}}}`
	if string(b) != want {
		t.Fatalf("发出的是 %s，应为 %s", b, want)
	}
}

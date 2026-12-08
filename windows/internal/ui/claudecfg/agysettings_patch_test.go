package claudecfg

import (
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// 保存时带上打开时读到的设置（base）和整页草稿（draft），由核心只写改过的字段（核心侧测试
// helper/internal/configrpc/agysettings_test.go）。这里核对两端约好的形状：base 原样是读到的设置；
// 草稿里没动的信任工作区、按 ID 写的编排模型都照读到的原值填，核心比对后才不会把它们算成改过、盖掉别处的修改或改写写法。
func TestAgySettingsSaveSendsBaseAndDraft(t *testing.T) {
	initial := coreapi.AgySettings{
		Orchestrator: coreapi.AgyOrchestrator{
			Executor: "Gemini 4 Neon (Medium)", ExecutorModel: "models/gemini-4-neon", ExecutorEffort: "medium",
		},
		TrustedWorkspaces: []string{"/w/a"},
	}
	var sent []agySave
	f := newMemFixture(t, Options{Harness: "agy"})
	f.page.SetModelChoices([]Model{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "models/gemini-4-neon", EffortLevels: []string{"low", "medium", "high"}},
	}, ModelSourceHarness, false)
	f.script(func(method string, params map[string]any) (any, bool, error) {
		switch method {
		case "config.agy.settings.read":
			return initial, true, nil
		case "config.agy.settings.update":
			got, err := decodeAgySave(params)
			if err != nil {
				return nil, true, err
			}
			sent = append(sent, got)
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
	if !reflect.DeepEqual(sent[0].Base, initial) {
		t.Fatalf("base 应是打开时读到的设置：%+v", sent[0].Base)
	}
	d := sent[0].Draft
	if !d.EnableTerminalSandbox || d.Orchestrator.ExecutorModel != "models/gemini-4-neon" || d.Orchestrator.ExecutorEffort != "high" ||
		!reflect.DeepEqual(d.TrustedWorkspaces, []string{"/w/a"}) {
		t.Fatalf("草稿不符预期：%+v", d)
	}
}

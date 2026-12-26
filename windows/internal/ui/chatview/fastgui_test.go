package chatview

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestParseGUITaskStandby(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		want   StandbyEndpoint
		wantOK bool
	}{
		{
			name:   "standard",
			text:   "status: error\nendpoint: 主视觉\nstandby_endpoint_id: ep-backup\nstandby_endpoint_name: 本地备用\nturns: 3\nerror: HTTP 502",
			want:   StandbyEndpoint{ID: "ep-backup", Name: "本地备用"},
			wantOK: true,
		},
		{
			name:   "crlf-and-spaces",
			text:   "status: error\r\n  standby_endpoint_id:  ep-2  \r\n  standby_endpoint_name:  Backup Vision  \r\n",
			want:   StandbyEndpoint{ID: "ep-2", Name: "Backup Vision"},
			wantOK: true,
		},
		{
			name:   "missing-name-fallback-to-id",
			text:   "status: error\nstandby_endpoint_id: ep-only\n",
			want:   StandbyEndpoint{ID: "ep-only", Name: "ep-only"},
			wantOK: true,
		},
		{
			name:   "empty-id",
			text:   "status: error\nstandby_endpoint_id:   \nstandby_endpoint_name: 本地备用\n",
			wantOK: false,
		},
		{
			name:   "no-field",
			text:   "status: error\nerror: timeout\n",
			wantOK: false,
		},
		{
			name:   "empty",
			text:   "",
			wantOK: false,
		},
		{
			name:   "inline-noise-ignored",
			text:   "error: see standby_endpoint_id: ep-fake in log\n",
			wantOK: false,
		},
		{
			name:   "body-standby-ignored",
			text:   "status: error\nreply:\nstandby_endpoint_id: ep-fake-reply\nstandby_endpoint_name: 假备用\nlast_observation:\nstandby_endpoint_id: ep-fake-obs\n",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseGUITaskStandby(tc.text)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("ParseGUITaskStandby(%q) = (%+v, %v), want (%+v, %v)", tc.text, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestRunGUITaskFailedCardStandbySwitchAndRetry(t *testing.T) {
	var switchedID, switchedName string
	calls := 0

	ch := New()
	ch.SwitchFastGUIAndRetry = func(id, name string) {
		calls++
		switchedID, switchedName = id, name
	}

	ch.SetItems([]items.Item{
		{
			ID:   "w1",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:        "gui-fail",
					Kind:      items.Tool,
					Name:      "mcp__zeta-phone-use__run_gui_task",
					PhoneTool: "run_gui_task",
					Icon:      string(transcript.IconPhone),
					Title:     "打开微信发消息",
					Status:    items.ToolFailed,
					Result:    "status: error\nstandby_endpoint_id: ep-backup\nstandby_endpoint_name: 本地备用\nerror: HTTP 502",
				},
			},
		},
		{
			ID:   "w2",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:        "gui-no-standby",
					Kind:      items.Tool,
					Name:      "run_gui_task",
					PhoneTool: "run_gui_task",
					Icon:      string(transcript.IconPhone),
					Title:     "无备用任务",
					Status:    items.ToolFailed,
					Result:    "status: error\nerror: timeout",
				},
			},
		},
		{
			ID:   "w3",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:        "gui-ok",
					Kind:      items.Tool,
					Name:      "run_gui_task",
					PhoneTool: "run_gui_task",
					Icon:      string(transcript.IconPhone),
					Title:     "成功任务",
					Status:    items.ToolSuccess,
					Result:    "status: completed\nstandby_endpoint_id: ep-ignored\nstandby_endpoint_name: 不该出现",
				},
			},
		},
		{
			ID:   "w4",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:     "other-fail",
					Kind:   items.Tool,
					Name:   "exec_command",
					Icon:   string(transcript.IconTerminal),
					Title:  "其他失败命令",
					Status: items.ToolFailed,
					Result: "standby_endpoint_id: ep-other\nstandby_endpoint_name: 不该出现2",
				},
			},
		},
	})

	tt := tester.New(t, func() { ch.View() }, 900, 600)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	zh := locales.In("zh-Hans")
	wantBtn := zh.ChatFastGUISwitchAndRetry("本地备用")
	if !tt.HasText(wantBtn) {
		t.Fatalf("失败的 run_gui_task 卡片应渲染 %q，实际文本：%q", wantBtn, tt.Texts())
	}
	if tt.HasText(zh.ChatFastGUISwitchAndRetry("不该出现")) || tt.HasText(zh.ChatFastGUISwitchAndRetry("不该出现2")) {
		t.Fatalf("成功态或非 run_gui_task 步骤不得渲染切换按钮：%q", tt.Texts())
	}

	uitest.Click(t, tt, wantBtn)
	if calls != 1 || switchedID != "ep-backup" || switchedName != "本地备用" {
		t.Fatalf("点击切换重试按钮回调不对：calls=%d id=%q name=%q", calls, switchedID, switchedName)
	}
}

func TestRunGUITaskLiveHintAndOutput(t *testing.T) {
	type watchCall struct {
		id    string
		watch bool
	}
	var calls []watchCall
	rev := ui.NewSignal(uint64(0))
	outputs := map[string]tasks.Output{}

	ch := New()
	ch.WatchStepOutput = func(stepID string, watch bool) {
		calls = append(calls, watchCall{stepID, watch})
	}
	ch.StepOutput = func(stepID string) (tasks.Output, bool) {
		o, ok := outputs[stepID]
		return o, ok
	}
	ch.StepOutputRevision = rev.Get

	ch.SetItems([]items.Item{
		{
			ID:   "w1",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:         "gui-run",
					Kind:       items.Tool,
					Name:       "mcp__zeta-phone-use__run_gui_task",
					PhoneTool:  "run_gui_task",
					Icon:       string(transcript.IconPhone),
					Title:      "打开设置",
					Hint:       "第 3/45 轮 · 视觉模型思考中",
					Input:      json.RawMessage(`{"task":"打开设置"}`),
					Status:     items.ToolRunning,
					LiveOutput: true,
				},
			},
		},
	})

	tt := tester.New(t, func() { ch.View() }, 900, 600)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	// 1. 折叠态展示 Look.Hint 实时轮次与阶段，不发订阅。
	if !tt.HasText("第 3/45 轮 · 视觉模型思考中") {
		t.Fatalf("运行中 run_gui_task 卡片应展示 Hint，实际文本：%q", tt.Texts())
	}
	if len(calls) != 0 {
		t.Fatalf("折叠态不应订阅：%v", calls)
	}

	// 2. 更新 Hint 为工具执行阶段。
	if err := ch.PatchSteps(0, items.StepPatch{
		ID: "w1",
		Updates: []items.StepPatchUpdate{
			{
				Index: 0,
				Step: items.Step{
					ID:         "gui-run",
					Kind:       items.Tool,
					Name:       "mcp__zeta-phone-use__run_gui_task",
					PhoneTool:  "run_gui_task",
					Icon:       string(transcript.IconPhone),
					Title:      "打开设置",
					Hint:       "第 4/45 轮 · 点按",
					Input:      json.RawMessage(`{"task":"打开设置"}`),
					Status:     items.ToolRunning,
					LiveOutput: true,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("第 4/45 轮 · 点按") {
		t.Fatalf("更新后的 Hint 未显示：%q", tt.Texts())
	}

	// 3. 展开卡片订阅并展示步进尾日志。
	uitest.Click(t, tt, "打开设置")
	if !reflect.DeepEqual(calls, []watchCall{{"gui-run", true}}) {
		t.Fatalf("展开后应订阅 gui-run：%v", calls)
	}
	outputs["gui-run"] = tasks.Output{
		Text:       "[第 3/45 轮] 观察屏幕（模型 1.2s，工具 0.3s）\n[第 4/45 轮] 点按（模型 0.9s，工具 0.2s）\n",
		TotalBytes: 120,
	}
	rev.Update(func(v uint64) uint64 { return v + 1 })
	tt.Frame()
	if !tt.HasText("[第 4/45 轮] 点按（模型 0.9s，工具 0.2s）") {
		t.Fatalf("展开后未展示实时步进尾日志：%q", tt.Texts())
	}

	// 4. 结束后自动退订并展示终态结果。
	calls = nil
	if err := ch.PatchSteps(0, items.StepPatch{
		ID: "w1",
		Updates: []items.StepPatchUpdate{
			{
				Index: 0,
				Step: items.Step{
					ID:         "gui-run",
					Kind:       items.Tool,
					Name:       "mcp__zeta-phone-use__run_gui_task",
					PhoneTool:  "run_gui_task",
					Icon:       string(transcript.IconPhone),
					Title:      "打开设置",
					Status:     items.ToolSuccess,
					Result:     "status: completed\nturns: 4",
					LiveOutput: false,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !reflect.DeepEqual(calls, []watchCall{{"gui-run", false}}) {
		t.Fatalf("任务完成后应退订：%v", calls)
	}
	if !tt.HasText("status: completed") {
		t.Fatalf("任务完成后应展示终态结果：%q", tt.Texts())
	}
}

func TestRunGUITaskFailedCardStandbyFromLookFieldsWhenResultStripped(t *testing.T) {
	var switchedID, switchedName string
	calls := 0

	ch := New()
	ch.SwitchFastGUIAndRetry = func(id, name string) {
		calls++
		switchedID, switchedName = id, name
	}

	// 模拟 LeanSteps: true 剥离 Result 后，仅凭 GuiStandbyID / GuiStandbyName 渲染切换按钮。
	ch.SetItems([]items.Item{
		{
			ID:   "w1",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:             "gui-lean-fail",
					Kind:           items.Tool,
					Name:           "mcp__zeta-phone-use__run_gui_task",
					PhoneTool:      "run_gui_task",
					Icon:           string(transcript.IconPhone),
					Title:          "打开微信",
					Status:         items.ToolFailed,
					Result:         "",
					GuiStandbyID:   "ep-lean-bak",
					GuiStandbyName: "精简备用视觉",
				},
			},
		},
		{
			ID:   "w2",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:           "gui-lean-id-only",
					Kind:         items.Tool,
					Name:         "mcp__zeta-phone-use__run_gui_task",
					PhoneTool:    "run_gui_task",
					Icon:         string(transcript.IconPhone),
					Title:        "打开设置",
					Status:       items.ToolFailed,
					Result:       "",
					GuiStandbyID: "ep-only-id",
				},
			},
		},
	})

	tt := tester.New(t, func() { ch.View() }, 900, 600)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	zh := locales.In("zh-Hans")
	wantNamed := zh.ChatFastGUISwitchAndRetry("精简备用视觉")
	wantFallback := zh.ChatFastGUISwitchAndRetry("ep-only-id")
	if !tt.HasText(wantNamed) {
		t.Fatalf("LeanSteps 剥离 Result 后应渲染 %q，实际文本：%q", wantNamed, tt.Texts())
	}
	if !tt.HasText(wantFallback) {
		t.Fatalf("缺少名称时应回退 ID 并渲染 %q，实际文本：%q", wantFallback, tt.Texts())
	}

	uitest.Click(t, tt, wantNamed)
	if calls != 1 || switchedID != "ep-lean-bak" || switchedName != "精简备用视觉" {
		t.Fatalf("点击回调不对：calls=%d id=%q name=%q", calls, switchedID, switchedName)
	}
}

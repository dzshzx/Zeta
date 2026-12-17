package chatview

import (
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestWorkStepLiveCommandOutputWatchLifecycle(t *testing.T) {
	type watchCall struct {
		id    string
		watch bool
	}
	var calls []watchCall
	rev := ui.NewSignal(uint64(0))
	outputs := map[string]tasks.Output{}
	bgRunning := map[string]bool{}

	ch := New()
	ch.WatchStepOutput = func(stepID string, watch bool) {
		calls = append(calls, watchCall{stepID, watch})
	}
	ch.StepOutput = func(stepID string) (tasks.Output, bool) {
		o, ok := outputs[stepID]
		return o, ok
	}
	ch.HasRunningBgTask = func(stepID string) bool {
		return bgRunning[stepID]
	}
	ch.StepOutputRevision = rev.Get

	ch.SetItems([]items.Item{
		{
			ID:   "w1",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:     "cmd-1",
					Kind:   items.Tool,
					Name:   "exec_command",
					Icon:   string(transcript.IconTerminal),
					Title:  "go test ./...",
					Input:  map[string]any{"command": "go test ./..."},
					Status: items.ToolRunning,
				},
			},
		},
	})

	tt := tester.New(t, func() { ch.View() }, 900, 600)
	tt.Frame()

	// 折叠态不订阅
	if len(calls) != 0 {
		t.Fatalf("折叠态不应订阅：%v", calls)
	}

	// 展开运行中命令卡：立即订阅并展示尾日志
	uitest.Click(t, tt, "go test ./...")
	if !reflect.DeepEqual(calls, []watchCall{{"cmd-1", true}}) {
		t.Fatalf("展开后订阅不对：%v", calls)
	}
	outputs["cmd-1"] = tasks.Output{
		Text:       "\x1b[32mPASS\x1b[0m helper/conv\n",
		TotalBytes: 20480,
		Truncated:  true,
	}
	rev.Update(func(v uint64) uint64 { return v + 1 })
	tt.Frame()
	if !tt.HasText("输出 · 共 20.5 KB，仅显示最后 8 KB") || !tt.HasText("PASS helper/conv") {
		t.Fatalf("未展示实时尾日志，实际文字：%q", tt.Texts())
	}

	// 同组追加新步骤导致行重建（1 -> 2 步迁移展开状态）：不重复退订/重订
	calls = nil
	if err := ch.PatchSteps(0, items.StepPatch{
		ID: "w1",
		Append: []items.Step{
			{
				ID:     "read-1",
				Kind:   items.Tool,
				Name:   "read_file",
				Icon:   string(transcript.IconFile),
				Title:  "Read a.go",
				Input:  map[string]any{"path": "a.go"},
				Status: items.ToolRunning,
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(calls) != 0 {
		t.Fatalf("同帧行重建不应触发退订/重订抖动：%v", calls)
	}

	// 展开普通非命令工具步骤 read_file：不发订阅
	uitest.Click(t, tt, "Read a.go")
	if len(calls) != 0 {
		t.Fatalf("read_file 不应订阅任务输出：%v", calls)
	}

	// 折叠命令步骤：退订
	uitest.Click(t, tt, "go test ./...")
	tt.Frame()
	if !reflect.DeepEqual(calls, []watchCall{{"cmd-1", false}}) {
		t.Fatalf("折叠后应退订：%v", calls)
	}

	// 再次展开后完成步骤：自动退订并展示终态结果
	calls = nil
	uitest.Click(t, tt, "go test ./...")
	if !reflect.DeepEqual(calls, []watchCall{{"cmd-1", true}}) {
		t.Fatalf("再次展开应重新订阅：%v", calls)
	}
	calls = nil
	if err := ch.PatchSteps(0, items.StepPatch{
		ID: "w1",
		Updates: []items.StepPatchUpdate{
			{
				Index: 0,
				Step: items.Step{
					ID:     "cmd-1",
					Kind:   items.Tool,
					Name:   "exec_command",
					Icon:   string(transcript.IconTerminal),
					Title:  "go test ./...",
					Input:  map[string]any{"command": "go test ./..."},
					Status: items.ToolSuccess,
					Result: "final ok output",
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !reflect.DeepEqual(calls, []watchCall{{"cmd-1", false}}) {
		t.Fatalf("步骤结束后应自动退订：%v", calls)
	}
	if !tt.HasText("final ok output") {
		t.Fatalf("步骤结束后应显示终态结果，实际文字：%q", tt.Texts())
	}

	// 后台命令（步骤已 Success 但关联运行中可读后台任务）：订阅并在任务结束后退订
	calls = nil
	bgRunning["cmd-1"] = true
	outputs["cmd-1"] = tasks.Output{Text: "bg tail line\n", TotalBytes: 13}
	rev.Update(func(v uint64) uint64 { return v + 1 })
	tt.Frame()
	if !reflect.DeepEqual(calls, []watchCall{{"cmd-1", true}}) || !tt.HasText("bg tail line") {
		t.Fatalf("后台命令卡片未订阅或未展示尾日志：calls=%v texts=%q", calls, tt.Texts())
	}
	calls = nil
	bgRunning["cmd-1"] = false
	rev.Update(func(v uint64) uint64 { return v + 1 })
	tt.Frame()
	if !reflect.DeepEqual(calls, []watchCall{{"cmd-1", false}}) {
		t.Fatalf("后台任务结束后应退订：%v", calls)
	}
}

func TestPhoneShellIsNotLiveCommandStep(t *testing.T) {
	if isLiveCommandStep(items.Step{ID: "p1", Kind: items.Tool, Icon: string(transcript.IconTerminal), PhoneTool: "shell"}) {
		t.Fatal("手机工具 shell 不应视作可走 conv.task_output 的主机命令")
	}
}

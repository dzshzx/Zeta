package chatpage

import (
	"strings"
	"testing"
	"time"
)

func TestExpandedRunningCommandStepWatchesAndUnwatchesOutput(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true`)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"work","id":"w-cmd","steps":[{"kind":"tool","id":"cmd-1","name":"exec_command","icon":"terminal","title":"Run unit tests","input":{"command":"go test ./..."},"status":"running","has_detail":false,"live_output":true}]}]}`)
	f.tt.Frame()

	// 折叠态不发订阅
	if got := f.sent("conv.task_output"); got != nil {
		t.Fatalf("折叠态不应发 conv.task_output：%v", got)
	}

	// 展开命令卡片：发 watch:true 并展示推来的尾日志
	f.click(t, "Run unit tests")
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"cmd-1","watch":true}` {
		t.Fatalf("展开运行中命令卡片应发 watch:true，实际：%v", got)
	}
	f.pushOutput("cmd-1", `"text":"ok pkg/a\n","total_bytes":9,"truncated":false`)
	f.see(t, "ok pkg/a")

	// 收起卡片：立即发 watch:false
	f.click(t, "Run unit tests")
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"cmd-1","watch":false}` {
		t.Fatalf("收起卡片应发 watch:false，实际：%v", got)
	}

	// 再展开并让步骤结束：自动发 watch:false 并展示终态结果
	f.click(t, "Run unit tests")
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"cmd-1","watch":true}` {
		t.Fatalf("再次展开应发 watch:true，实际：%v", got)
	}
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"work","id":"w-cmd","steps":[{"kind":"tool","id":"cmd-1","name":"exec_command","icon":"terminal","title":"Run unit tests","input":{"command":"go test ./..."},"status":"success","result":"all tests passed","has_detail":false}]}]}`)
	f.tt.Frame()
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"cmd-1","watch":false}` {
		t.Fatalf("步骤结束后应发 watch:false，实际：%v", got)
	}
	f.see(t, "all tests passed")
}

func TestExpandedBackgroundedCommandStepWatchesByToolUseID(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	bgState := `"process":true,"tasks":[{"id":"b1","type":"local_bash","kind":"command","description":"dev server","command":"npm run dev","tool_use_id":"toolu_bg1","started_at":` + ms(now.Add(-10*time.Second)) + `,"state":"running","running":true,"readable":true}]`
	f.push(bgState)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"work","id":"w-bg","steps":[{"kind":"tool","id":"toolu_bg1","name":"Bash","icon":"terminal","title":"Start dev server","input":{"command":"npm run dev"},"status":"success","result":"running in background","has_detail":false,"live_output":true}]}]}`)
	f.tt.Frame()

	f.click(t, "Start dev server")
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"toolu_bg1","watch":true}` {
		t.Fatalf("展开已转后台的命令卡片应按 tool_use_id 发 watch:true，实际：%v", got)
	}
	f.pushOutput("toolu_bg1", `"text":"listening :3000\n","total_bytes":16,"truncated":false`)
	f.see(t, "listening :3000")

	// 核心在后台任务结束后清掉步骤的 live_output，卡片自动退订
	f.push(strings.Replace(bgState, `"state":"running","running":true`, `"state":"completed","running":false`, 1))
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"work","id":"w-bg","steps":[{"kind":"tool","id":"toolu_bg1","name":"Bash","icon":"terminal","title":"Start dev server","input":{"command":"npm run dev"},"status":"success","result":"running in background","has_detail":false,"live_output":false}]}]}`)
	f.tt.Frame()
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"toolu_bg1","watch":false}` {
		t.Fatalf("后台任务结束后应发 watch:false，实际：%v", got)
	}
}

func TestSwitchingConversationClearsExpandedStepOutputWatch(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true`)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"work","id":"w-cmd","steps":[{"kind":"tool","id":"cmd-switch","name":"exec_command","icon":"terminal","title":"Build project","input":{"command":"make build"},"status":"running","has_detail":false,"live_output":true}]}]}`)
	f.tt.Frame()

	f.click(t, "Build project")
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"cmd-switch","watch":true}` {
		t.Fatalf("展开应发 watch:true，实际：%v", got)
	}

	// 切换对话（leavePane）立即取消订阅
	f.app.leavePane(f.app.pane)
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"cmd-switch","watch":false}` {
		t.Fatalf("切换对话应立即发 watch:false，实际：%v", got)
	}
}

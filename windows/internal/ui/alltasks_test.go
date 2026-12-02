package ui

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// oneTask 是一个在跑的后台命令（chatpage 的测试里同名的两个任务的第一个），按测试的时钟已经跑了 2 分 05 秒。
var oneTask = `"process":true,"tasks":[
{"id":"b1","type":"local_bash","kind":"command","description":"监听构建日志","command":"tail -f build.log","tool_use_id":"toolu_b1",
 "started_at":` + strconv.FormatInt(now.Add(-125*time.Second).UnixMilli(), 10) + `,"state":"running","running":true,"readable":true}]`

// 面板里开着任务页时离开（进设置再回来）：回到的是聊天，不是那一页，也不再看着输出。
func TestLeavingAllTasksClosesItsPages(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(oneTask)
	f.click(t, "后台任务")
	f.click(t, "监听构建日志")
	f.sent("conv.task_output")
	f.tt.Key(ui.Cmd, ui.KeyComma)
	f.tt.Frame()
	f.click(t, "返回应用")
	f.see(t, "消息")
	f.notSee(t, "tail -f build.log")
	if got := f.sent("conv.task_output"); len(got) != 1 || got[0] != `{"conv":"w1","task":"b1","watch":false}` {
		t.Fatalf("离开后：%v", got)
	}
}

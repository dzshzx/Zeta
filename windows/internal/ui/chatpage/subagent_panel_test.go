package chatpage

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

func TestAgentPanelOpensInPlaceAndKeepsSubscriptionWhileResizing(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(agentItems)
	f.push(`"process":true,"busy":true,"agent_tree":{"totalNodes":3,"activeCount":1,"roots":[
		{"id":"toolu_a1","role":"核对读配置的位置","status":"running","activity":"正在读 config.go","startedAt":` + ms(now.Add(-65*time.Second)) + `},
		{"id":"waiting","role":"核对调用","status":"waiting"},
		{"id":"old","role":"旧步骤","status":"stopped","endedAt":` + ms(now.Add(-2*time.Minute)) + `}
	]},"tasks":[{"id":"a1","kind":"agent","tool_use_id":"toolu_a1","description":"已在树中","state":"running"}]`)
	f.see(t, "代理 2", "2 个后台代理", "进行中 · 2", "1 个等待中", "核对读配置的位置", "1 分 05 秒", "已结束 · 1", "已停止 · 2 分钟前")
	f.notSee(t, "已在树中")
	f.click(t, "正在读 config.go")
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"tool_use_id":"toolu_a1"`) {
		t.Fatalf("打开侧栏详情：%v", got)
	}
	f.link().Push(uitest.ToolLooks(agentLog))
	f.tt.Frame()
	f.see(t, "消息", "返回", "找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")
	f.notSee(t, "进行中 · 2")
	answer, ok := f.tt.Find("找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")
	input, ok2 := f.tt.Find("消息")
	if !ok || !ok2 || answer.X < input.X+input.W || answer.X+answer.W > uitest.WindowWidth {
		t.Fatalf("详情未在输入栏右侧：%v, %v", input, answer)
	}
	f.tt.Resize(800, 800)
	f.see(t, "返回", "核对读配置的位置")
	f.notSee(t, "消息")
	f.tt.Resize(1280, 800)
	f.see(t, "返回", "消息", "核对读配置的位置")
	if got := f.sent("conv.subagent"); len(got) > 0 {
		t.Fatalf("调整宽度不应改变订阅：%v", got)
	}
	f.click(t, "返回")
	f.see(t, "进行中 · 2", "旧步骤")
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"watch":false`) {
		t.Fatalf("返回退订：%v", got)
	}
	f.click(t, "收起会话详情")
	f.click(t, "2 个后台代理")
	f.see(t, "核对读配置的位置", "核对调用")
	f.click(t, "核对读配置的位置")
	f.see(t, "返回", "消息", "收起会话详情")
	f.click(t, "核对调用")
	f.see(t, "返回", "消息")
	f.click(t, "收起会话详情")
	f.notSee(t, "返回")
	if got := f.sent("conv.subagent"); len(got) != 4 || !strings.Contains(got[1], `"watch":false`) || !strings.Contains(got[3], `"watch":false`) {
		t.Fatalf("关闭侧栏退订：%v", got)
	}
}

func TestAgentPanelShowsMoreAndCollapses(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	push := func(n int, active bool) {
		var roots []string
		state := "completed"
		if active {
			state = "running"
		}
		for i := n; i > 0; i-- {
			roots = append(roots, fmt.Sprintf(`{"id":"r%d","role":"代理行 %d","status":"%s"}`, i, i, state))
		}
		f.push(fmt.Sprintf(`"process":true,"agent_tree":{"totalNodes":%d,"roots":[%s]}`, n, strings.Join(roots, ",")))
	}
	push(6, true)
	f.see(t, "进行中 · 6", "代理行 4", "显示更多")
	f.notSee(t, "代理行 5")
	f.click(t, "显示更多")
	f.see(t, "代理行 6")
	f.click(t, "收起")
	f.notSee(t, "代理行 5")
	f.tt.Resize(1280, 1600)
	f.click(t, "收起会话详情")
	push(21, false)
	f.click(t, "展开会话详情")
	f.see(t, "进行中 · 0", "已结束 · 21", "代理行 10")
	f.notSee(t, "代理行 11")
	f.click(t, "显示更多")
	f.see(t, "代理行 20")
	f.notSee(t, "代理行 21")
	f.click(t, "显示更多")
	f.see(t, "代理行 21")
	f.click(t, "收起")
	f.notSee(t, "代理行 11")
}

func TestAgentDockOpensNarrowPage(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Resize(840, 800)
	f.push(`"process":true,"tasks":[{"id":"a1","type":"local_agent","kind":"agent","description":"运行预检","tool_use_id":"task-start","state":"running"}]`)
	f.notSee(t, "运行预检", "进行中 · 1")
	f.click(t, "1 个后台代理")
	f.click(t, "运行预检")
	f.see(t, "返回", "正在读取")
	f.notSee(t, "消息")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.see(t, "消息", "运行预检")
}

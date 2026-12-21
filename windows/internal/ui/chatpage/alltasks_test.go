package chatpage

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/egoist/mygo/ui"
)

func (f *chatFixture) entry(t *testing.T) (count, tip string) {
	t.Helper()
	a, ok := f.tt.AccessByRole(ui.RoleButton, "进行中")
	if !ok {
		t.Fatalf("侧栏没有「进行中」：%q", f.tt.Texts())
	}
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		if r, ok := f.tt.Find(n); ok && r.Y >= a.Bounds.Y && r.Y < a.Bounds.Y+a.Bounds.H && r.X > a.Bounds.X {
			count = n
		}
	}
	return count, a.Description
}

func TestAllTasksPanel(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s1.pb", Title: "修登录页", Cwd: "/home/box/web", Updated: at(14)},
		{ID: "s2", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s2.pb", Title: "审批脚本", Cwd: "/home/box/web", Updated: at(13)},
		{ID: "s7", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s7.pb", Title: "闲置对话", Cwd: "/home/box/web", Updated: at(12)},
	}})
	f.newChat(t)
	if count, tip := f.entry(t); count != "" || tip != "" {
		t.Fatalf("什么都没在跑：%q %q", count, tip)
	}
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{
		"s1": {State: "answering", Tasks: 1},
		"s2": {State: "waiting"},
		"s7": {State: "idle"},
	})
	f.tt.Frame()
	if count, tip := f.entry(t); count != "2" || tip != "1 个待确认 · 1 个正在回答" {
		t.Fatalf("新对话空闲时入口：%q %q", count, tip)
	}

	// 当前新对话跑起 1 个后台任务后，全局计为 3 个进行中对话
	f.push(twoTasks)
	if count, tip := f.entry(t); count != "3" || tip != "1 个待确认 · 1 个正在回答 · 1 个运行后台任务" {
		t.Fatalf("新对话跑任务后入口：%q %q", count, tip)
	}

	f.click(t, "进行中")
	f.see(t, "进行中的对话 · 3", "修登录页", "正在回答 · 1 个后台任务运行中", "审批脚本", "等你确认", "新对话（当前对话）", "1 个后台任务运行中")
	f.notSee(t, "消息", "返回应用", "监听构建日志") // 仅展示全局进行中对话，不混入单对话任务行

	// 点击当前前台对话直接返回聊天窗格，不发 conv.open
	f.click(t, "新对话（当前对话）")
	f.see(t, "消息")
	if got := f.sent("conv.open"); len(got) != 0 {
		t.Fatalf("点当前对话不应发 conv.open：%v", got)
	}

	// 切到 s1（草稿新对话关闭，活跃对话剩 s1 与 s2），在 s1、s7、新对话之间来回切换角标恒为 2
	f.click(t, "进行中")
	f.click(t, "修登录页")
	if got := f.sent("conv.open"); len(got) != 1 || !strings.Contains(got[0], `"session":"s1"`) {
		t.Fatalf("切到进行中对话：%v", got)
	}
	f.notSee(t, "进行中的对话 · 3")
	if count, tip := f.entry(t); count != "2" || tip != "1 个待确认 · 1 个正在回答" {
		t.Fatalf("切到 s1 后入口：%q %q", count, tip)
	}
	f.click(t, "闲置对话")
	if count, tip := f.entry(t); count != "2" || tip != "1 个待确认 · 1 个正在回答" {
		t.Fatalf("切到闲置对话后入口：%q %q", count, tip)
	}
	f.click(t, "新对话")
	if count, tip := f.entry(t); count != "2" || tip != "1 个待确认 · 1 个正在回答" {
		t.Fatalf("切到空白新对话后入口：%q %q", count, tip)
	}

	// 清空全部活跃状态后，面板显示空态
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s7": {State: "idle"}})
	f.click(t, "进行中")
	f.see(t, "进行中的对话 · 0", "暂无进行中的对话")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.notSee(t, "进行中的对话 · 0")
}

func TestAllTasksWithoutAChat(t *testing.T) {
	f := newChatFixture(t)
	f.hub.ListAll()
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "waiting"}})
	f.tt.Frame()
	if count, tip := f.entry(t); count != "1" || tip != "1 个待确认" {
		t.Fatalf("入口：%q %q", count, tip)
	}
	f.click(t, "进行中")
	f.see(t, "进行中的对话 · 1", "修登录页", "box · Antigravity · 等你确认")
	f.notSee(t, "暂无后台任务")
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{})
	f.tt.Frame()
	f.see(t, "进行中的对话 · 0", "暂无进行中的对话")
	f.click(t, "返回")
	f.notSee(t, "进行中的对话 · 0")
}

func TestBackgroundLabels(t *testing.T) {
	for _, c := range []struct {
		waiting, busy bool
		tasks         int
		want          string
	}{
		{true, true, 0, "等你确认"},
		{true, true, 2, "等你确认 · 2 个后台任务运行中"},
		{false, true, 0, "正在回答"},
		{false, true, 2, "正在回答 · 2 个后台任务运行中"},
		{false, false, 2, "2 个后台任务运行中"},
		{false, false, 0, "已结束，稍后收起"},
	} {
		if got := conversationState(c.waiting, c.busy, c.tasks); got != c.want {
			t.Errorf("conversationState(%v, %v, %d) = %q，应为 %q", c.waiting, c.busy, c.tasks, got, c.want)
		}
	}
	for _, c := range []struct {
		waiting, answering, background int
		want                           string
	}{
		{0, 0, 0, ""},
		{1, 2, 3, "1 个待确认 · 2 个正在回答 · 3 个运行后台任务"},
		{0, 0, 4, "4 个运行后台任务"},
		{1, 0, 2, "1 个待确认 · 2 个运行后台任务"},
	} {
		if got := activeChatsSummary(c.waiting, c.answering, c.background); got != c.want {
			t.Errorf("activeChatsSummary(%d, %d, %d) = %q，应为 %q", c.waiting, c.answering, c.background, got, c.want)
		}
	}
}

func TestActiveChatsUntitledExistingSessionTitle(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s9", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s9.pb", Cwd: "/home/box/web", Updated: at(15)},
	}})
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s9": {State: "answering"}})
	f.tt.Frame()
	f.click(t, "进行中")
	f.see(t, "未命名对话")
	f.click(t, "未命名对话")
	f.push(`"session":"s9","title":"","preview":""`)
	f.click(t, "进行中")
	f.see(t, "未命名对话（当前对话）")
	f.notSee(t, "新对话（当前对话）")
}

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
	f.see(t, "待审批 · 1", "进行中的对话 · 2", "修登录页", "正在回答 · 1 个后台任务运行中", "审批脚本", "等你确认", "新对话（当前对话）", "1 个后台任务运行中")
	f.notSee(t, "消息", "返回应用", "监听构建日志") // 仅展示全局进行中对话，不混入单对话任务行

	// 待审批必须置顶于进行中对话之前（主面板内，避开左侧栏同名项）
	findInMain := func(text string) (ui.Rect, bool) {
		for _, info := range f.tt.AccessAll() {
			if info.Bounds.X >= f.shell.width && strings.Contains(info.Name, text) {
				return info.Bounds, true
			}
		}
		return ui.Rect{}, false
	}
	pendingRect, ok1 := findInMain("审批脚本")
	runningRect, ok2 := findInMain("修登录页")
	if !ok1 || !ok2 || pendingRect.Y >= runningRect.Y {
		t.Fatalf("待审批应置顶于普通进行中对话之前：审批=%v 进行中=%v", pendingRect, runningRect)
	}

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
	f.notSee(t, "进行中的对话 · 2")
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
	f.see(t, "待审批 · 1", "修登录页", "box · Antigravity · 等你确认")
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
		waiting, swarm, answering, background, unreadFailed, unreadDone int
		want                                                            string
	}{
		{0, 0, 0, 0, 0, 0, ""},
		{1, 0, 2, 3, 0, 0, "1 个待确认 · 2 个正在回答 · 3 个运行后台任务"},
		{0, 0, 0, 4, 0, 0, "4 个运行后台任务"},
		{1, 0, 0, 2, 0, 0, "1 个待确认 · 2 个运行后台任务"},
		{1, 2, 0, 0, 1, 3, "1 个待确认 · 2 条协同提醒 · 1 条未读报错 · 3 条未读完工"},
	} {
		if got := activeTodoSummary(c.waiting, c.swarm, c.answering, c.background, c.unreadFailed, c.unreadDone); got != c.want {
			t.Errorf("activeTodoSummary(%d, %d, %d, %d, %d, %d) = %q，应为 %q",
				c.waiting, c.swarm, c.answering, c.background, c.unreadFailed, c.unreadDone, got, c.want)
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

func TestTodoCenterPinnedApprovalsSwarmAlertsAndUnreadSummary(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s-codex", Harness: "codex", File: "/home/box/.codex/s-codex.jsonl", Title: "Codex 审批", Cwd: "/home/box/web", Updated: at(10)},
		{ID: "s-swarm", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s-swarm.pb", Title: "协同重构", Cwd: "/home/box/web", Updated: at(14)},
		{ID: "s-done", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s-done.pb", Title: "后端单测", Cwd: "/home/box/web", Updated: at(12)},
		{ID: "s-fail", Harness: "codex", File: "/home/box/.codex/s-fail.jsonl", Title: "发版脚本", Cwd: "/home/box/web", Updated: at(13)},
	}})
	f.newChat(t)
	// 先建基线
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{
		"s-codex": {State: "waiting", PendingCount: 1, PendingSummary: "exec_command: git push"},
		"s-swarm": {State: "background", Tasks: 2, SwarmAlertKind: "stuck", SwarmAlertDetail: "worker-a: 超过 10 分钟无进展"},
		"s-done":  {State: "answering", TurnEnd: 100},
		"s-fail":  {State: "answering", TurnEnd: 100},
	})
	// s-done 完工，s-fail 报错，形成带摘要的未读项
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{
		"s-codex": {State: "waiting", PendingCount: 1, PendingSummary: "exec_command: git push"},
		"s-swarm": {State: "background", Tasks: 2, SwarmAlertKind: "stuck", SwarmAlertDetail: "worker-a: 超过 10 分钟无进展"},
		"s-done":  {State: "idle", TurnEnd: 200, TurnOutcome: "done", TurnPreview: "全部 42 项单测已通过"},
		"s-fail":  {State: "idle", TurnEnd: 210, TurnOutcome: "failed", TurnPreview: "权限校验失败：token 过期"},
	})
	f.tt.Frame()
	if count, tip := f.entry(t); count != "4" || !strings.Contains(tip, "1 个待确认") || !strings.Contains(tip, "1 条协同提醒") || !strings.Contains(tip, "1 条未读报错") || !strings.Contains(tip, "1 条未读完工") {
		t.Fatalf("待办中心角标与提示异常：%q %q", count, tip)
	}
	f.click(t, "进行中")
	f.see(t,
		"待审批 · 1", "Codex 审批", "exec_command: git push",
		"协同提醒 · 1", "协同重构", "协同停滞", "worker-a: 超过 10 分钟无进展",
		"未读完工与报错 · 2",
		"发版脚本", "出错 · 权限校验失败：token 过期",
		"后端单测", "已完成 · 全部 42 项单测已通过",
	)
	// 置顶顺序校验（主面板内）：待审批 < 协同提醒 < 未读报错 < 未读完工
	findMain := func(text string) ui.Rect {
		for _, info := range f.tt.AccessAll() {
			if info.Bounds.X >= f.shell.width && strings.Contains(info.Name, text) {
				return info.Bounds
			}
		}
		t.Fatalf("主面板未找到 %q：%q", text, f.tt.Texts())
		return ui.Rect{}
	}
	rPending := findMain("Codex 审批")
	rSwarm := findMain("协同重构")
	rFail := findMain("发版脚本")
	rDone := findMain("后端单测")
	if !(rPending.Y < rSwarm.Y && rSwarm.Y < rFail.Y && rFail.Y < rDone.Y) {
		t.Fatalf("待办中心排序错误：pending=%v swarm=%v fail=%v done=%v", rPending.Y, rSwarm.Y, rFail.Y, rDone.Y)
	}
	// 点击第一条未读项的标为已读后条目从待办中心消失（左侧栏仍保留历史会话）
	f.click(t, "标为已读")
	f.see(t, "未读完工与报错 · 1", "后端单测")
	for _, info := range f.tt.AccessAll() {
		if info.Bounds.X >= f.shell.width && strings.Contains(info.Name, "发版脚本") {
			t.Fatalf("标为已读后主面板不应再显示发版脚本：%v", info)
		}
	}
}

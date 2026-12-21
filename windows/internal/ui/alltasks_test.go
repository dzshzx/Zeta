package ui

import (
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func activeChatsBadge(t *testing.T, f *chatFixture) (count, tip string) {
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

func TestActiveChatsCountConstantAndReturnsFromSettings(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy", Updated: at(14)},
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2/transcript.jsonl", Title: "闲置对话", Cwd: "/home/box/web", Harness: "agy", Updated: at(13)},
	}})
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{
		"s1": {State: "background", Tasks: 3},
		"s2": {State: "idle"},
	})
	tester.Refresh(f.tt)
	if count, tip := activeChatsBadge(t, f); count != "1" || tip != "1 个运行后台任务" {
		t.Fatalf("初始角标：%q %q", count, tip)
	}

	// 在 s1（3 个后台任务）与 s2（闲置）之间切换，角标恒为 1（不从 3 变 1）
	f.click(t, "修登录页")
	if count, tip := activeChatsBadge(t, f); count != "1" || tip != "1 个运行后台任务" {
		t.Fatalf("切到 s1 后角标：%q %q", count, tip)
	}
	f.click(t, "闲置对话")
	if count, tip := activeChatsBadge(t, f); count != "1" || tip != "1 个运行后台任务" {
		t.Fatalf("切到 s2 后角标：%q %q", count, tip)
	}

	f.click(t, "进行中")
	f.see(t, "进行中的对话 · 1", "修登录页", "3 个后台任务运行中")
	f.tt.Key(ui.Cmd, ui.KeyComma)
	f.tt.Frame()
	f.click(t, "返回应用")
	f.see(t, "消息")
	f.notSee(t, "进行中的对话 · 1")

	f.click(t, "修登录页")
	f.click(t, "进行中")
	f.click(t, "修登录页（当前对话）")
	f.see(t, "消息")
	f.notSee(t, "进行中的对话 · 1")
}

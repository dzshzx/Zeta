package ui

import (
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func (f *chatFixture) opened() string {
	if c := f.hub.Conv(f.hub.ForegroundID()); c != nil {
		return c.Session.ID
	}
	return ""
}

func TestSessionShortcuts(t *testing.T) {
	f := newChatFixture(t)
	f.listSample()
	// 列表的先后：今天的 s1、s2，更早的 s3
	steps := []struct {
		mods ui.Modifiers
		key  ui.Key
		want string
	}{
		{ui.Cmd, ui.Key1, "s1"},
		{ui.Ctrl, ui.KeyTab, "s2"},
		{ui.Ctrl, ui.KeyTab, "s3"},
		{ui.Ctrl, ui.KeyTab, "s1"},
		{ui.Ctrl | ui.Shift, ui.KeyTab, "s3"},
		{ui.Cmd, ui.Key2, "s2"},
		{ui.Cmd, ui.Key9, "s2"}, // 没有第九个：不动
		{ui.Ctrl | ui.Alt, ui.KeyBracketRight, "s3"},
		{ui.Ctrl | ui.Alt, ui.KeyBracketLeft, "s2"},
		{ui.Ctrl | ui.Alt, ui.KeyRight, "s3"},
		{ui.Ctrl | ui.Alt, ui.KeyLeft, "s2"},
	}
	for i, s := range steps {
		f.tt.Key(s.mods, s.key)
		f.tt.Frame()
		if got := f.opened(); got != s.want {
			t.Fatalf("第 %d 步开着 %q，要 %q", i, got, s.want)
		}
		f.reportSession(s.want)
	}
	f.tt.Key(ui.Cmd, ui.KeyN)
	f.tt.Frame()
	if got := f.opened(); got != "" {
		t.Fatalf("Ctrl+N 以后开着 %q，要新对话", got)
	}
	f.tt.Key(ui.Cmd, ui.Key1)
	f.tt.Frame()
	f.reportSession("s1")
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyO)
	f.tt.Frame()
	if got := f.opened(); got != "" {
		t.Fatalf("Ctrl+Shift+O 以后开着 %q，要新对话", got)
	}
}

func TestSettingsAndSearchShortcuts(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Key(ui.Cmd, ui.KeyComma)
	f.tt.Frame()
	if f.app.page != pageSettings {
		t.Fatalf("Ctrl+, 以后在 %q 页", f.app.page)
	}
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Frame()
	f.tt.Type("登录")
	f.tt.Frame()
	if f.app.query != "登录" {
		t.Fatalf("Ctrl+K 以后打的字进了 %q", f.app.query)
	}
	// 刷新搜索结果时输入框仍然接收键盘输入。
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "new", Title: "登录日志"}}})
	tester.Refresh(f.tt)
	f.tt.Type("页")
	if f.app.query != "登录页" {
		t.Fatalf("会话列表更新后继续输入，搜索框里是 %q", f.app.query)
	}
}

func TestSidebarCollapses(t *testing.T) {
	f := newChatFixture(t)
	f.see(t, "修登录页")
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.tt.Frame()
	f.notSee(t, "修登录页")
	if !f.hub.Settings().SidebarHidden() {
		t.Fatal("收起侧栏没存进设置")
	}
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "展开侧栏 (Ctrl+B)"); !ok {
		t.Fatal("收起后没有展开侧栏的按钮")
	}
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Frame()
	f.see(t, "修登录页")
	if f.hub.Settings().SidebarHidden() {
		t.Fatal("Ctrl+K 展开侧栏没存进设置")
	}
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	f.tt.Frame()
	f.notSee(t, "修登录页")
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	f.tt.Frame()
	f.see(t, "修登录页")
}

func TestSidebarDragUpdatesChatAndSavesWidth(t *testing.T) {
	f := newChatFixture(t)
	f.app.SaveLayout() // 没拖过：不写
	if _, ok := f.hub.Settings().Store().Int("desktopSidebarWidth"); ok {
		t.Fatal("没拖过也存了宽度")
	}
	f.tt.Resize(1100, 800)
	f.click(t, "修登录页")
	f.push(`"todos":[{"key":"todo","content":"修表单校验","status":"in_progress"}]`)
	f.see(t, "任务进度")
	// 拖宽侧栏后聊天页放不下详情，应在拖动中收起，不等下一条消息。
	from := ui.Point{X: f.app.layout.width.Peek() + 0.5, Y: 350}
	to := ui.Point{X: 440.5, Y: from.Y}
	f.tt.Press(from, 0)
	f.tt.MoveTo(to)
	f.tt.Frame()
	f.notSee(t, "任务进度")
	f.tt.Release(to)
	f.app.SaveLayout()
	f.app.loadLayout()
	if got := f.app.layout.width.Peek(); got != 440 {
		t.Fatalf("存过以后读回 %v", got)
	}
}

func (f *chatFixture) reportSession(id string) {
	for _, c := range f.link().Took() {
		if c.Method == "conv.open" {
			f.link().Push(`{"type":"conv.state","conv":"` + c.Conv() + `","session":"` + id + `"}`)
		}
	}
	tester.Refresh(f.tt)
}

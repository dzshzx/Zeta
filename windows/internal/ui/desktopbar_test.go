package ui

import (
	"math"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func TestDesktopBarGeometryAndCompactMenu(t *testing.T) {
	f := newChatFixture(t)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Frame()
	for i, label := range []string{locales.SidebarCollapse(), locales.DesktopBack(), locales.DesktopForward()} {
		btn, ok := f.tt.AccessByRole(ui.RoleButton, label)
		if !ok || math.Abs(float64(btn.Bounds.Center().X)-float64(19+i*34)) > 1 || btn.Bounds.Y+btn.Bounds.H > widget.DesktopBarHeight {
			t.Fatalf("顶栏按钮 %q 位置异常：%v", label, btn.Bounds)
		}
	}
	f.see(t, "文件", "编辑", "视图", "帮助")
	f.tt.Resize(368, 640)
	f.tt.Frame()
	f.notSee(t, "视图", "帮助")
	menu, ok := f.tt.Find(locales.DesktopMenu())
	if !ok || menu.X+menu.W > 368-uitest.WindowTitleBar.Right-widget.ButtonsGap {
		t.Fatalf("窄窗口没有为系统按钮让位：%+v", menu)
	}
	f.click(t, locales.DesktopMenu())
	f.see(t, "文件", "编辑", "视图", "帮助")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.click(t, locales.LayoutShowSidebar())
	f.see(t, "修登录页")
}

func TestDesktopHistoryVisitsAndPrunes(t *testing.T) {
	f := newChatFixture(t)
	f.listSample()
	open := func(id string) {
		t.Helper()
		s, ok := f.hub.Session(f.id, id)
		if !ok {
			t.Fatal("没找到 " + id)
		}
		tester.Update(f.tt, func() { f.app.openSession(s) })
		f.reportSession(id)
	}
	open("s1")
	open("s3")
	open("s2")
	f.click(t, locales.DesktopBack())
	if f.opened() != "s3" {
		t.Fatalf("后退没回到上一个访问的会话：%s", f.opened())
	}
	f.tt.Key(ui.Alt, ui.KeyRight)
	f.tt.Frame()
	if f.opened() != "s2" {
		t.Fatalf("快捷键前进后当前会话 %s", f.opened())
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Remove: []string{"s3"}})
	tester.Refresh(f.tt)
	f.tt.Key(ui.Alt, ui.KeyLeft)
	f.tt.Frame()
	if f.opened() != "s1" {
		t.Fatalf("后退没有略过已删除会话：%s", f.opened())
	}
	f.click(t, locales.DesktopHelp())
	f.clickMenuItem(t, locales.SettingsAbout())
	if f.app.page != pageAbout || f.app.desktopCanGo(1) {
		t.Fatal("进入帮助页应丢弃旧的前进记录")
	}
	f.click(t, locales.DesktopBack())
	if f.app.page != pageHome || f.opened() != "s1" {
		t.Fatal("没有从关于页回到原会话")
	}
	f.click(t, locales.DesktopForward())
	if f.app.page != pageAbout {
		t.Fatal("没有前进到关于页")
	}
}

func TestDesktopEditActsOnDraft(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, locales.DesktopFile())
	f.clickMenuItem(t, locales.CommonNewChat())
	f.click(t, locales.ComposerMessage())
	f.tt.Type("只在草稿里改动")
	f.tt.Frame()
	edit := func(name string) { t.Helper(); f.click(t, locales.CommonEdit()); f.clickMenuItem(t, name) }
	draft := func(want string) {
		t.Helper()
		got, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage())
		if !ok || got.Value != want {
			t.Fatalf("草稿为 %q，想要 %q", got.Value, want)
		}
	}
	edit(locales.SessionSelectAll())
	edit(locales.DesktopCut())
	if got := f.tt.Clipboard(); got != "只在草稿里改动" {
		t.Fatalf("剪切内容为 %q", got)
	}
	draft("")
	edit(locales.DesktopUndo())
	draft("只在草稿里改动")
	edit(locales.DesktopRedo())
	draft("")
	edit(locales.DesktopPaste())
	draft("只在草稿里改动")
	edit(locales.ChatFindInThread())
	f.see(t, locales.FindScope())
}

func TestDesktopViewTogglesWorkspaceAndSummary(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	view := func(name string) { t.Helper(); f.click(t, locales.DesktopView()); f.clickMenuItem(t, name) }
	view(locales.WsSummary())
	f.see(t, locales.InspectorHide(), locales.WsSummaryDock())
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	view(locales.WsTabToggle())
	f.see(t, locales.WsHide(), locales.WsTabNew())
	view(locales.WsTabToggle())
	f.notSee(t, locales.WsTabNew())
	view(locales.ShortcutZoomIn())
	if f.app.zoom != 110 {
		t.Fatalf("放大后缩放 %d", f.app.zoom)
	}
	view(locales.ShortcutZoomReset())
	if f.app.zoom != 100 {
		t.Fatalf("重置后缩放 %d", f.app.zoom)
	}
}

func TestDesktopBackRestoresNewChatAndDraft(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	// 默认录制的初次打开和重连都属于同一条对话。这里需要两条独立的对话。
	f.push(`"key":"fresh-draft"`)
	f.click(t, locales.ComposerMessage())
	f.tt.Type("尚未提交的草稿")
	f.tt.Frame()
	if in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); !ok || in.Value != "尚未提交的草稿" {
		t.Fatal("写入新对话失败")
	}
	f.click(t, "修登录页")
	f.tt.Frame()
	if !f.app.desktopCanGo(-1) {
		t.Fatalf("不能后退，记录数 %d，索引 %d", len(f.app.navigation.visits), f.app.navigation.index)
	}
	f.click(t, locales.DesktopBack())
	f.tt.Frame()
	if f.opened() != "" {
		t.Fatalf("后退未到新对话，当前索引 %d，历史数 %d", f.app.navigation.index, len(f.app.navigation.visits))
	}
	if in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); !ok || in.Value != "尚未提交的草稿" {
		t.Fatalf("回到新对话时草稿为 %q", in.Value)
	}
	f.click(t, locales.DesktopForward())
	if f.opened() != "s1" {
		t.Fatal("回到刚才的新对话不应清掉前进记录")
	}
	f.tt.Key(ui.Alt, ui.KeyV)
	f.tt.Frame()
	f.see(t, locales.ShortcutZoomIn())
}

func TestDesktopMenuWithoutHosts(t *testing.T) {
	f := newFixture(t)
	f.click(t, locales.DesktopFile())
	f.clickMenuItem(t, locales.CommonSettings())
	if f.app.page != pageSettings {
		t.Fatal("没有设备时仍应支持从文件菜单打开设置")
	}
	f.click(t, locales.DesktopBack())
	if f.app.page != pageHome {
		t.Fatal("没有已打开对话时应能回到欢迎页")
	}
}

package ui

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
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

func TestSidebarWidthIsSaved(t *testing.T) {
	f := newChatFixture(t)
	f.app.SaveLayout() // 没拖过：不写
	if _, ok := f.hub.Settings().Store().Int("desktopSidebarWidth"); ok {
		t.Fatal("没拖过也存了宽度")
	}
	f.app.layout.width, f.app.layout.dirty = 333, true
	f.app.SaveLayout()
	f.app.loadLayout()
	if f.app.layout.width != 333 {
		t.Fatalf("存过以后读回 %v", f.app.layout.width)
	}
}

func (f *chatFixture) reportSession(id string) {
	for _, c := range f.link().Took() {
		if c.Method == "conv.open" {
			f.link().Push(`{"type":"conv.state","conv":"` + c.Conv() + `","session":"` + id + `"}`)
		}
	}
	f.tt.Frame()
}

func TestHomeStartsChatWithSidebarHidden(t *testing.T) {
	f := newChatFixture(t)
	f.app.toggleSidebar()
	f.tt.Frame()
	f.click(t, locales.EmptyChatTitle())
	if !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatal("首页打开新对话后没有聚焦输入框")
	}
	f.tt.Type("第一段草稿")
	f.tt.Key(ui.Cmd, ui.KeyN)
	f.tt.Frame()
	if !f.tt.Focused(locales.ComposerMessage()) {
		t.Error("从输入框按 Ctrl+N 后没有聚焦新对话")
	}
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Frame()
	f.tt.Type("索引")
	f.tt.Frame()
	if f.app.query != "索引" {
		t.Fatalf("搜索焦点被输入框抢走，搜索词 %q", f.app.query)
	}
}

func TestNarrowSidebarWithLongHostName(t *testing.T) {
	f := newFixture(t)
	host := strings.Repeat("project-", 6) + "server"
	f.app.layout.width = sidebarMin
	f.withHosts(t, host)
	name, ok := f.tt.AccessByRole(ui.RoleMenuButton, host)
	collapse, found := f.tt.AccessByRole(ui.RoleButton, locales.SidebarCollapse())
	if !ok || !found || name.Bounds.X+name.Bounds.W > collapse.Bounds.X || collapse.Bounds.X+collapse.Bounds.W > sidebarMin {
		t.Fatalf("设备选择与收起侧栏按钮重叠或不可见，设备 %v，收起 %v", name.Bounds, collapse.Bounds)
	}
	f.click(t, host)
	f.see(t, locales.SidebarAllHosts())
}

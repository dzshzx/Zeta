package ui

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestSearchPanelActionUsesOpenChat(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("先保留这句")
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.click(t, locales.SearchActions())
	f.tt.Type("查找")
	f.tt.Frame()
	if f.hub.Searching() || f.app.query != "查找" {
		t.Fatalf("操作范围不应触发全文检索，输入 %q，检索 %q", f.app.query, f.hub.Query())
	}
	if row, ok := f.tt.AccessByRole(ui.RoleOption, locales.ChatFindInThread()); !ok || !row.Selected {
		t.Fatal("没有选中当前对话内的查找")
	}
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.app.layout.panel != nil || f.hub.Searching() {
		t.Fatal("启动查找后面板仍在搜索")
	}
	f.tt.Type("索引")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); !ok || in.Value != "先保留这句" {
		t.Fatalf("操作输入进入了草稿 %q", in.Value)
	}
}

func TestSearchPanelToSidebar(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.click(t, locales.SearchToSidebar())
	f.tt.Frame()
	if f.app.layout.panel != nil || f.app.layout.sidebarHidden() || !f.app.layout.searchOpen || f.hub.Query() != "登录" {
		t.Fatal("搜索结果未交给侧栏")
	}
	f.see(t, locales.SearchResults(), "修登录页")
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("别的")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.hub.Query() != "登录" || !f.tt.Focused(locales.ShortcutSearch()) {
		t.Fatalf("取消后应回到原侧栏筛选，得到 %q", f.hub.Query())
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.hub.Searching() || f.app.layout.searchOpen {
		t.Fatal("侧栏筛选不能关闭")
	}
}

func TestSearchPanelCancelsToSettings(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Key(ui.Cmd, ui.KeyComma)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.tt.Frame()
	f.tt.Press(8, 8)
	f.tt.Release(8, 8)
	f.tt.Frame()
	if f.app.layout.panel != nil || f.app.page != pageSettings || f.hub.Searching() {
		t.Fatal("取消搜索未回到设置页")
	}
}

func TestSearchPanelChatsOnly(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.click(t, locales.SearchChats())
	f.tt.Frame()
	if _, ok := f.tt.AccessByRole(ui.RoleOption, locales.CommonNewChat()); ok {
		t.Fatal("对话范围混入操作")
	}
	f.tt.Type(locales.CommonSettings())
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.app.page == pageSettings || f.app.layout.panel == nil {
		t.Fatal("空结果误执行操作")
	}
	f.click(t, locales.SearchActions())
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.app.page != pageSettings || f.hub.Searching() {
		t.Fatal("切换操作范围后没有打开设置或仍在发送查询")
	}
}

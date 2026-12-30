package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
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
	if row, ok := uitest.Option(f.tt, locales.ChatFindInThread()); !ok || !row.Selected {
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
	f.tt.Press(ui.Point{X: 8, Y: 8}, 0)
	f.tt.Release(ui.Point{X: 8, Y: 8})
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
	if _, ok := uitest.Option(f.tt, locales.CommonNewChat()); ok {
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

func TestSearchTasksExitsNarrowSelection(t *testing.T) {
	f := newOpsFixture(t)
	f.tt.Resize(496, 700)
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.menu(t, "看看日志", locales.SessionSelect())
	if !f.app.ops.selecting() || f.app.layout.sidebarHidden() {
		t.Fatal("窄窗口没有进入会话多选")
	}
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type(locales.ActiveChatsTitle())
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	f.tt.Key(0, ui.KeyDelete)
	if f.app.page != pageTasks || !f.app.layout.sidebarHidden() || f.app.ops.selecting() || f.app.ops.batch.open {
		t.Fatalf("页面 %s，侧栏隐藏 %t，仍在多选 %t，弹出删除确认 %t", f.app.page, f.app.layout.sidebarHidden(), f.app.ops.selecting(), f.app.ops.batch.open)
	}
}

func TestSearchPanelArrowKeepsResults(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Frame()
	p := f.app.layout.panel
	if p == nil || len(p.entries) < 2 {
		t.Fatal("未显示最近会话")
	}
	first := &p.entries[0]
	f.tt.Key(0, ui.KeyDown)
	if row, ok := uitest.Option(f.tt, "修登录页"); !ok || !row.Selected {
		t.Fatal("方向键没有选中最近会话")
	}
	if &p.entries[0] != first {
		t.Fatal("移动高亮不应重建搜索结果")
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2/transcript.jsonl", Title: "更新文档", Cwd: "/home/box/web", Harness: "agy", Updated: at(15)},
	}})
	tester.Refresh(f.tt)
	if row, ok := uitest.Option(f.tt, "修登录页"); !ok || !row.Selected || p.index.Peek() != 2 {
		t.Fatal("列表重排后没有保持原来选中的会话")
	}
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if opened := f.sent("conv.open"); f.app.layout.panel != nil || len(opened) != 1 || !strings.Contains(opened[0], `"session":"s1"`) {
		t.Fatalf("回车没有打开选中的会话 %v", opened)
	}
}

func TestSearchPanelKeysBeforeNextFrame(t *testing.T) {
	f := newChatFixture(t)
	p := &searchPanel{index: ui.NewSignal(0)}
	f.app.layout.panel = p
	var picked string
	for _, name := range []string{"one", "two", "three"} {
		p.entries = append(p.entries, searchEntry{key: name, action: searchAction{run: func() { picked = name }}})
	}
	// mygo 在派发按键时调用 OnTextKey，两个按键间不保证重画。
	tt := tester.New(t, func() {
		ui.TextInputBase(ui.NewSignal("")).OnTextKey(func(k ui.TextKey) bool {
			for _, key := range []ui.Key{ui.KeyDown, ui.KeyDown, ui.KeyEnter} {
				k.Key = key
				f.app.panelKey(p, k)
			}
			return true
		}).AutoFocus()
	}, 300, 100)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	if picked != "three" {
		t.Fatalf("两次向下再回车执行了 %q", picked)
	}
}

func TestSearchPanelReturnsToEditingOverFilter(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.click(t, locales.SearchToSidebar())
	f.click(t, locales.ComposerMessage())
	f.tt.Type("ABC")
	f.tt.Key(ui.Shift, ui.KeyLeft)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("其他")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.tt.Type("X")
	in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage())
	if !ok || in.Value != "ABX" || !f.tt.Focused(locales.ComposerMessage()) || f.hub.Query() != "登录" {
		t.Fatalf("取消面板后输入框 %q，侧栏筛选 %q", in.Value, f.hub.Query())
	}
}

func TestSearchPanelManageDevices(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type(locales.SidebarManageDevices())
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.app.page != pageSettings {
		t.Fatalf("管理设备进入 %s", f.app.page)
	}
}

func TestSearchPanelCommandShortcut(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("草稿")
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	f.tt.Type("登录")
	if f.app.query != "登录" || !f.tt.Focused(locales.ShortcutSearch()) {
		t.Fatal("Ctrl+Shift+P 没有打开会话与操作搜索")
	}
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	f.tt.Type("设置")
	if f.app.query != "设置" {
		t.Fatalf("重复按快捷键后检索词为 %q", f.app.query)
	}
	f.tt.Key(0, ui.KeyEscape)
	if in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); !ok || in.Value != "草稿" || !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatalf("关闭操作搜索后输入内容为 %q", in.Value)
	}
}

func TestSearchPanelFitsBelowWindowControls(t *testing.T) {
	f := newChatFixture(t)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	for _, height := range []float32{480, 320, 540} {
		f.tt.Resize(720, height)
		panel, ok := f.tt.AccessByRole(ui.RoleDialog, "")
		if !ok || panel.Bounds.Y < uitest.WindowTitleBar.Bottom || panel.Bounds.Y+panel.Bounds.H > height {
			t.Fatalf("窗口高 %v，搜索弹窗 %v 越界", height, panel.Bounds)
		}
		list, ok := f.tt.Find(locales.SearchResults())
		if !ok || list.Empty() || list.Y+list.H > panel.Bounds.Y+panel.Bounds.H {
			t.Fatalf("搜索结果 %v 超出弹窗 %v", list, panel.Bounds)
		}
		if height >= 390 {
			hint, ok := f.tt.Find("Esc " + locales.CommonClose())
			if !ok || hint.Y < list.Y+list.H || hint.Y+hint.H > panel.Bounds.Y+panel.Bounds.H {
				t.Fatalf("底栏提示 %v 与搜索结果 %v 重叠或被弹窗 %v 裁切", hint, list, panel.Bounds)
			}
		}
	}
}

func TestSearchPanelQueryChangeAfterWheelScrollResetsToTop(t *testing.T) {
	f := newChatFixture(t)
	var list []hostlink.Session
	for i := range 20 {
		id := fmt.Sprintf("a-%02d", i)
		list = append(list, hostlink.Session{
			ID:      id,
			File:    "/home/box/.gemini/antigravity-cli/brain/" + id + "/transcript.jsonl",
			Title:   fmt.Sprintf("报告-A %02d", i),
			Cwd:     "/home/box/web",
			Harness: "agy",
			Updated: now.UnixMilli() - int64(i)*60_000,
		})
	}
	for i := range 20 {
		id := fmt.Sprintf("b-%02d", i)
		list = append(list, hostlink.Session{
			ID:      id,
			File:    "/home/box/.gemini/antigravity-cli/brain/" + id + "/transcript.jsonl",
			Title:   fmt.Sprintf("报告-B %02d", i),
			Cwd:     "/home/box/web",
			Harness: "agy",
			Updated: now.UnixMilli() - int64(20+i)*60_000,
		})
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: list})
	tester.Refresh(f.tt)
	f.tt.Frame()

	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("报告")
	tester.Refresh(f.tt)
	f.tt.Frame()

	p := f.app.layout.panel
	if p == nil {
		t.Fatal("搜索面板未打开")
	}
	if p.index.Peek() != 0 || len(p.entries) != 40 {
		t.Fatalf("初始搜索结果异常：index=%d entries=%d", p.index.Peek(), len(p.entries))
	}
	listBox, ok := f.tt.AccessByRole(ui.RoleList, locales.SearchResults())
	if !ok || listBox.Bounds.Empty() {
		t.Fatalf("未找到搜索结果列表：ok=%v bounds=%v", ok, listBox.Bounds)
	}
	if opt, ok := uitest.Option(f.tt, "报告-A 00"); !ok || !opt.Selected || opt.Bounds.Empty() || opt.UnclippedBounds.Empty() || opt.UnclippedBounds.Intersect(listBox.Bounds) != opt.UnclippedBounds {
		t.Fatalf("初始首项「报告-A 00」未选中或未完整落在视口 %v 内：ok=%v selected=%v bounds=%v unclipped=%v", listBox.Bounds, ok, opt.Selected, opt.Bounds, opt.UnclippedBounds)
	}

	f.tt.Wheel(listBox.Bounds.Center(), 0, 500, true, 0)
	f.tt.Frame()
	if p.index.Peek() != 0 {
		t.Fatalf("滚轮滚动不应改变选中索引，实际 %d", p.index.Peek())
	}
	listBox, ok = f.tt.AccessByRole(ui.RoleList, locales.SearchResults())
	if !ok || listBox.Bounds.Empty() {
		t.Fatalf("滚动后未找到搜索结果列表：ok=%v bounds=%v", ok, listBox.Bounds)
	}
	if opt, ok := uitest.Option(f.tt, "报告-A 00"); ok && opt.UnclippedBounds.Y+opt.UnclippedBounds.H > listBox.Bounds.Y {
		t.Fatalf("滚轮下滚后「报告-A 00」未离开视口 %v 顶部：bounds=%v unclipped=%v", listBox.Bounds, opt.Bounds, opt.UnclippedBounds)
	}

	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("报告-B")
	tester.Refresh(f.tt)
	f.tt.Frame()

	if p.query != "报告-B" || len(p.entries) != 20 || p.index.Peek() != 0 {
		t.Fatalf("切换查询词后状态异常：query=%q entries=%d index=%d", p.query, len(p.entries), p.index.Peek())
	}
	listBox, ok = f.tt.AccessByRole(ui.RoleList, locales.SearchResults())
	if !ok || listBox.Bounds.Empty() {
		t.Fatalf("切换查询词后未找到搜索结果列表：ok=%v bounds=%v", ok, listBox.Bounds)
	}
	opt, ok := uitest.Option(f.tt, "报告-B 00")
	if !ok || !opt.Selected {
		t.Fatalf("切换查询词后首项「报告-B 00」未选中：ok=%v selected=%v", ok, opt.Selected)
	}
	if opt.Bounds.Empty() || opt.UnclippedBounds.Empty() || opt.UnclippedBounds.Intersect(listBox.Bounds) != opt.UnclippedBounds {
		t.Fatalf("切换查询词后「报告-B 00」未完整落在视口 %v 内：bounds=%v unclipped=%v", listBox.Bounds, opt.Bounds, opt.UnclippedBounds)
	}
}

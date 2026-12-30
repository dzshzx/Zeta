package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSidebarBuildsOnlyRowsInView(t *testing.T) {
	f := newChatFixture(t)
	const n = 300
	var list []hostlink.Session
	for i := range n {
		id := fmt.Sprintf("s%03d", i)
		list = append(list, hostlink.Session{ID: id, File: "/home/box/.gemini/antigravity-cli/brain/" + id + "/transcript.jsonl", Harness: "agy",
			Title: fmt.Sprintf("会话 %03d", i), Cwd: "/srv/work", Updated: now.UnixMilli() - int64(i)*60_000})
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: list})
	tester.Refresh(f.tt)
	f.tt.Frame()
	built := 0
	for _, text := range f.tt.Texts() {
		if strings.HasPrefix(text, "会话 ") {
			built++
		}
	}
	if !f.tt.HasText("会话 000") || f.tt.HasText(fmt.Sprintf("会话 %03d", n-1)) || built > 2*60 {
		t.Fatalf("%d 个会话建了 %d 段会话标题（最后一个建了：%v）", n, built, f.tt.HasText(fmt.Sprintf("会话 %03d", n-1)))
	}

	f.clickRowWith(t, ui.Cmd, "会话 000")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Frame()
	if got, want := len(f.app.chosen()), len(f.app.visible()); got != want || want <= n {
		t.Fatalf("Ctrl+A 选中 %d 个，列着 %d 个", got, want)
	}

	f.app.sideList.ScrollToEnd()
	f.tt.Frame()
	f.tt.Frame()
	if !f.tt.HasText(fmt.Sprintf("会话 %03d", n-1)) || f.tt.HasText("会话 150") { // 点过的「会话 000」有焦点，List 留着它
		t.Fatalf("滚到底以后界面上：%q", f.tt.Texts())
	}
}

func makeSidebarSessions(n int, cwd func(i int) string) []hostlink.Session {
	list := make([]hostlink.Session, n)
	for i := range n {
		id := fmt.Sprintf("s%03d", i)
		list[i] = hostlink.Session{
			ID:      id,
			File:    "/home/box/.gemini/antigravity-cli/brain/" + id + "/transcript.jsonl",
			Harness: "agy",
			Title:   fmt.Sprintf("会话 %03d", i),
			Cwd:     cwd(i),
			Updated: now.UnixMilli() - int64(i)*60_000,
		}
	}
	return list
}

func sidebarViewport(t *testing.T, f *fixture) ui.Rect {
	t.Helper()
	if !f.app.sort.list.Valid() {
		t.Fatal("侧栏列表尚未挂载")
	}
	vp := f.app.sort.list.LayoutBounds()
	if vp.Empty() {
		t.Fatalf("侧栏视口为空：%v", vp)
	}
	return vp
}

func requireRowInViewport(t *testing.T, f *fixture, label string) ui.Rect {
	t.Helper()
	vp := sidebarViewport(t, f)
	a, ok := f.tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatalf("侧栏没有「%s」：%q", label, f.tt.Texts())
	}
	if a.Bounds.Empty() || a.Bounds.Intersect(vp) != a.Bounds {
		t.Fatalf("「%s」边界 %v 不在侧栏视口 %v 内（scroll.Y=%v, MaxY=%v）", label, a.Bounds, vp, f.app.sort.scroll.Y(), f.app.sort.scroll.MaxY())
	}
	return a.Bounds
}

func requireOrderInViewport(t *testing.T, f *fixture, labels ...string) {
	t.Helper()
	var prev ui.Rect
	for i, label := range labels {
		cur := requireRowInViewport(t, f, label)
		if i > 0 && cur.Y <= prev.Y {
			t.Fatalf("行顺序错误：「%s」(%v) 应在「%s」(%v) 下方", label, cur, labels[i-1], prev)
		}
		prev = cur
	}
}

func requireScrollAtTop(t *testing.T, f *fixture, when string) {
	t.Helper()
	if got := f.app.sort.scroll.Y(); got != 0 {
		t.Errorf("%s 后 scroll.Y = %v，期望 0（MaxY=%v）", when, got, f.app.sort.scroll.MaxY())
	}
}

func openRowMoreAndClick(t *testing.T, f *chatFixture, title, item string) {
	t.Helper()
	b := requireRowInViewport(t, f.fixture, title)
	f.tt.MoveTo(b.Center())
	f.tt.Frame()
	more, ok := f.tt.Find(locales.SidebarRowActions())
	if ok && !more.Empty() && more.Center().Y >= b.Y && more.Center().Y <= b.Y+b.H {
		f.tt.ClickAt(more.Center())
	} else if ok && f.tt.Focused(locales.SidebarRowActions()) {
		f.tt.ClickAt(ui.Point{X: b.X + b.W - 20, Y: b.Center().Y})
	} else {
		t.Fatalf("悬停「%s」(%v) 后未找到行尾「%s」按钮：Find=%v(%v) focused=%v", title, b, locales.SidebarRowActions(), more, ok, f.tt.Focused(locales.SidebarRowActions()))
	}
	f.tt.Frame()
	uitest.ClickMenuItem(t, f.tt, item)
	tester.Refresh(f.tt)
	f.tt.Frame()
}

func TestSidebarPinAtTopKeepsPinnedRowsInView(t *testing.T) {
	t.Run("flat", func(t *testing.T) {
		f := newChatFixture(t)
		list := makeSidebarSessions(30, func(int) string { return "/srv/work" })
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: list})
		f.devices.PushActivity(f.id, map[string]hostlink.Activity{
			"s000": {State: "answering"},
			"s001": {State: "answering"},
		})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, "会话 002")
		f.reportSession("s002")
		f.tt.Frame()

		if f.app.sort.scroll.MaxY() <= 0 {
			t.Fatalf("侧栏未形成可滚动列表：MaxY=%v", f.app.sort.scroll.MaxY())
		}
		requireScrollAtTop(t, f.fixture, "初始打开第 3 条会话")

		openRowMoreAndClick(t, f, "会话 000", locales.SessionPin())
		requireScrollAtTop(t, f.fixture, "置顶第 1 条运行中会话")
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupPinned(), "会话 000", locales.SidebarGroupChats(), "会话 001")

		openRowMoreAndClick(t, f, "会话 001", locales.SessionPin())
		requireScrollAtTop(t, f.fixture, "置顶第 2 条运行中会话")
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupPinned(), "会话 001", "会话 000", locales.SidebarGroupChats())
	})

	t.Run("projects", func(t *testing.T) {
		f := newChatFixture(t)
		f.click(t, locales.SidebarViewOptions())
		f.clickMenuItem(t, locales.SidebarProjectView())
		list := makeSidebarSessions(30, func(i int) string { return fmt.Sprintf("/srv/proj-%02d", i%6) })
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: list})
		tester.Refresh(f.tt)
		f.tt.Frame()

		if !f.hub.Settings().GroupSessionsByProject() {
			t.Fatal("未切换到按项目分组视图")
		}
		if f.app.sort.scroll.MaxY() <= 0 {
			t.Fatalf("项目视图侧栏未形成可滚动列表：MaxY=%v", f.app.sort.scroll.MaxY())
		}
		requireScrollAtTop(t, f.fixture, "项目视图初始")

		openRowMoreAndClick(t, f, "会话 000", locales.SessionPin())
		requireScrollAtTop(t, f.fixture, "项目视图置顶顶部会话")
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupPinned(), "会话 000", locales.SidebarProjects())
	})

	t.Run("scrolled_and_back_to_top", func(t *testing.T) {
		f := newChatFixture(t)
		list := makeSidebarSessions(30, func(int) string { return "/srv/work" })
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: list})
		tester.Refresh(f.tt)
		f.tt.Frame()

		if f.app.sort.scroll.MaxY() <= 0 {
			t.Fatalf("侧栏未形成可滚动列表：MaxY=%v", f.app.sort.scroll.MaxY())
		}
		requireScrollAtTop(t, f.fixture, "初始")

		f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
			{ID: "s_new1", File: "/home/box/.gemini/antigravity-cli/brain/s_new1/transcript.jsonl", Harness: "agy",
				Title: "新对话一", Cwd: "/srv/work", Updated: now.UnixMilli() + 60_000},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()
		requireScrollAtTop(t, f.fixture, "顶部时顶部插入新会话")
		requireRowInViewport(t, f.fixture, "新对话一")

		f.app.sideList.ScrollTo(15, style.Start)
		f.tt.Frame()
		f.tt.Frame()
		if f.app.sort.scroll.Y() <= 0 {
			t.Fatalf("滚动到第 15 行后 scroll.Y = %v，期望 > 0", f.app.sort.scroll.Y())
		}
		var anchor string
		for _, s := range f.app.visible() {
			if a, ok := f.tt.AccessByRole(ui.RoleButton, s.Title); ok && !a.Bounds.Empty() && a.Bounds.Intersect(sidebarViewport(t, f.fixture)) == a.Bounds {
				anchor = s.Title
				break
			}
		}
		if anchor == "" {
			t.Fatalf("滚动到第 15 行后未找到视口内锚点会话：%q", f.tt.Texts())
		}
		f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
			{ID: "s_new2", File: "/home/box/.gemini/antigravity-cli/brain/s_new2/transcript.jsonl", Harness: "agy",
				Title: "新对话二", Cwd: "/srv/work", Updated: now.UnixMilli() + 120_000},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()
		if f.app.sort.scroll.Y() <= 0 {
			t.Fatalf("滚下浏览时插入新会话把列表拽回顶部：scroll.Y=%v", f.app.sort.scroll.Y())
		}
		requireRowInViewport(t, f.fixture, anchor)

		f.app.sideList.ScrollTo(0, style.Start)
		f.tt.Frame()
		f.tt.Frame()
		requireScrollAtTop(t, f.fixture, "手动滚回顶部")
		requireRowInViewport(t, f.fixture, "新对话二")

		openRowMoreAndClick(t, f, "新对话二", locales.SessionPin())
		requireScrollAtTop(t, f.fixture, "滚回顶部后置顶顶部会话")
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupPinned(), "新对话二", locales.SidebarGroupChats())
	})
}

func TestSidebarTogglePinUnfoldsTargetGroup(t *testing.T) {
	t.Run("pin_unfolds_pinned_group/with_existing_pinned", func(t *testing.T) {
		f := newChatFixture(t)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "p1", Title: "已置顶对话", Cwd: "/srv/work", Harness: "agy", Pinned: true, Updated: at(14)},
			{ID: "c1", Title: "普通对话", Cwd: "/srv/work", Harness: "agy", Updated: at(13)},
			{ID: "c2", Title: "另一普通对话", Cwd: "/srv/work", Harness: "agy", Updated: at(12)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, locales.SidebarGroupPinned())
		f.tt.Frame()
		f.notSee(t, "已置顶对话")

		openRowMoreAndClick(t, f, "普通对话", locales.SessionPin())
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupPinned(), "普通对话", "已置顶对话", locales.SidebarGroupChats())
	})

	t.Run("pin_unfolds_pinned_group/stale_folded_after_empty", func(t *testing.T) {
		f := newChatFixture(t)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "p1", Title: "旧置顶", Cwd: "/srv/work", Harness: "agy", Pinned: true, Updated: at(14)},
			{ID: "c1", Title: "待置顶", Cwd: "/srv/work", Harness: "agy", Updated: at(13)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, "旧置顶")
		f.reportSession("p1")
		f.click(t, locales.SidebarGroupPinned())
		f.tt.Frame()
		f.notSee(t, "旧置顶")

		f.tt.Key(ui.Ctrl|ui.Alt, ui.KeyP)
		tester.Refresh(f.tt)
		f.tt.Frame()
		if f.hub.Pinned(f.app.currentSession()) {
			t.Fatal("快捷键 Ctrl+Alt+P 未取消 p1 的置顶状态")
		}
		if _, ok := f.tt.AccessByRole(ui.RoleButton, locales.SidebarGroupPinned()); ok {
			t.Fatalf("取消唯一置顶会话后仍显示「%s」分组标题", locales.SidebarGroupPinned())
		}

		openRowMoreAndClick(t, f, "待置顶", locales.SessionPin())
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupPinned(), "待置顶", locales.SidebarGroupChats())
	})

	t.Run("unpin_unfolds_chats", func(t *testing.T) {
		f := newChatFixture(t)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "p1", Title: "置顶一", Cwd: "/srv/work", Harness: "agy", Pinned: true, Updated: at(14)},
			{ID: "c1", Title: "普通一", Cwd: "/srv/work", Harness: "agy", Updated: at(13)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, locales.SidebarGroupChats())
		f.tt.Frame()
		f.notSee(t, "普通一")

		openRowMoreAndClick(t, f, "置顶一", locales.SessionUnpin())
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupChats(), "置顶一", "普通一")
	})

	t.Run("unpin_unfolds_project", func(t *testing.T) {
		f := newChatFixture(t)
		f.click(t, locales.SidebarViewOptions())
		f.clickMenuItem(t, locales.SidebarProjectView())
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "p1", Title: "项目置顶", Cwd: "/srv/alpha", Harness: "agy", Pinned: true, Updated: at(14)},
			{ID: "c1", Title: "项目对话", Cwd: "/srv/alpha", Harness: "agy", Updated: at(13)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, "alpha")
		f.tt.Frame()
		f.notSee(t, "项目对话")

		openRowMoreAndClick(t, f, "项目置顶", locales.SessionUnpin())
		requireOrderInViewport(t, f.fixture, locales.SidebarProjects(), "alpha", "项目置顶", "项目对话")
	})
}

package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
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
	if a.Bounds.Empty() || a.UnclippedBounds.Empty() || a.UnclippedBounds.Intersect(vp) != a.UnclippedBounds {
		t.Fatalf("「%s」未完整落在侧栏视口 %v 内（Bounds=%v, UnclippedBounds=%v, scroll.Y=%v, MaxY=%v）", label, vp, a.Bounds, a.UnclippedBounds, f.app.sort.scroll.Y(), f.app.sort.scroll.MaxY())
	}
	return a.UnclippedBounds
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

func makeNamedSidebarSessions(prefix string, n int, startMs int64, stepMs int64, cwd func(i int) string, archived bool) []hostlink.Session {
	list := make([]hostlink.Session, n)
	for i := range n {
		id := fmt.Sprintf("%s-%02d", prefix, i)
		list[i] = hostlink.Session{
			ID:       id,
			File:     "/home/box/.gemini/antigravity-cli/brain/" + id + "/transcript.jsonl",
			Harness:  "agy",
			Title:    fmt.Sprintf("%s-%02d", prefix, i),
			Cwd:      cwd(i),
			Updated:  startMs - int64(i)*stepMs,
			Archived: archived,
			Ended:    archived,
		}
	}
	return list
}

func checkRowInViewport(t *testing.T, f *fixture, label string) (ui.Rect, bool) {
	t.Helper()
	vp := sidebarViewport(t, f)
	a, ok := f.tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Errorf("侧栏没有「%s」（scroll.Y=%v, MaxY=%v）", label, f.app.sort.scroll.Y(), f.app.sort.scroll.MaxY())
		return ui.Rect{}, false
	}
	if a.Bounds.Empty() || a.UnclippedBounds.Empty() || a.UnclippedBounds.Intersect(vp) != a.UnclippedBounds {
		t.Errorf("「%s」未完整落在侧栏视口 %v 内（Bounds=%v, UnclippedBounds=%v, scroll.Y=%v, MaxY=%v）", label, vp, a.Bounds, a.UnclippedBounds, f.app.sort.scroll.Y(), f.app.sort.scroll.MaxY())
		return a.UnclippedBounds, false
	}
	return a.UnclippedBounds, true
}

func checkOrderInViewport(t *testing.T, f *fixture, labels ...string) {
	t.Helper()
	var prev ui.Rect
	prevOK := false
	for i, label := range labels {
		cur, ok := checkRowInViewport(t, f, label)
		if ok && prevOK && cur.Y <= prev.Y {
			t.Errorf("行顺序错误：「%s」(%v) 应在「%s」(%v) 下方", label, cur, labels[i-1], prev)
		}
		prev, prevOK = cur, ok
	}
}

func scrollSidebarDownAndVerify(t *testing.T, f *fixture, when string) {
	t.Helper()
	if f.app.sort.scroll.MaxY() <= 0 {
		t.Fatalf("%s 侧栏未形成可滚动列表：MaxY=%v", when, f.app.sort.scroll.MaxY())
	}
	f.app.sideList.ScrollTo(15, style.Start)
	f.tt.Frame()
	f.tt.Frame()
	if f.app.sort.scroll.Y() <= 0 {
		t.Fatalf("%s 滚动到第 15 行后 scroll.Y=%v，期望 > 0（MaxY=%v）", when, f.app.sort.scroll.Y(), f.app.sort.scroll.MaxY())
	}
}

func firstVisibleSessionTitle(t *testing.T, f *fixture) string {
	t.Helper()
	vp := sidebarViewport(t, f)
	for _, s := range f.app.visible() {
		if a, ok := f.tt.AccessByRole(ui.RoleButton, s.Title); ok && !a.Bounds.Empty() && a.Bounds.Intersect(vp) == a.Bounds {
			return s.Title
		}
	}
	t.Fatalf("视口 %v 内未找到可见会话行（scroll.Y=%v）", vp, f.app.sort.scroll.Y())
	return ""
}

func TestSidebarViewSwitchResetsScrollToTop(t *testing.T) {
	t.Run("switch_hosts", func(t *testing.T) {
		f := newFixture(t)
		hosts := f.withHosts(t, "box", "lab")
		base := now.UnixMilli()
		boxSessions := makeNamedSidebarSessions("box", 30, base, 120_000, func(int) string { return "/srv/box" }, false)
		labSessions := makeNamedSidebarSessions("lab", 30, base-60_000, 120_000, func(int) string { return "/srv/lab" }, false)
		f.devices.Push(hosts[0].ID, hostlink.SessionsUpdate{Full: true, Upsert: boxSessions})
		tester.Refresh(f.tt)
		f.tt.Frame()

		scrollSidebarDownAndVerify(t, f, "box 列表")
		f.click(t, "box")
		f.clickMenuItem(t, "lab")
		f.devices.Push(hosts[1].ID, hostlink.SessionsUpdate{Full: true, Upsert: labSessions})
		tester.Refresh(f.tt)
		f.tt.Frame()
		requireScrollAtTop(t, f, "从 box 切到 lab")
		checkOrderInViewport(t, f, locales.SidebarGroupChats(), "lab-00")

		scrollSidebarDownAndVerify(t, f, "lab 列表")
		f.click(t, "lab")
		f.clickMenuItem(t, locales.SidebarAllHosts())
		f.devices.Push(hosts[0].ID, hostlink.SessionsUpdate{Full: true, Upsert: boxSessions})
		tester.Refresh(f.tt)
		f.tt.Frame()
		requireScrollAtTop(t, f, "从 lab 切到全部设备")
		checkOrderInViewport(t, f, locales.SidebarGroupChats(), "box-00")

		scrollSidebarDownAndVerify(t, f, "全部设备列表")
		f.click(t, locales.SidebarAllHosts())
		f.clickMenuItem(t, "lab")
		tester.Refresh(f.tt)
		f.tt.Frame()
		requireScrollAtTop(t, f, "从全部设备切到 lab")
		checkOrderInViewport(t, f, locales.SidebarGroupChats(), "lab-00")
	})

	t.Run("archives_roundtrip", func(t *testing.T) {
		f := newChatFixture(t)
		base := now.UnixMilli()
		all := append(
			makeNamedSidebarSessions("active", 30, base, 60_000, func(int) string { return "/srv/active" }, false),
			makeNamedSidebarSessions("arch", 30, base, 60_000, func(int) string { return "/srv/arch" }, true)...,
		)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: all})
		tester.Refresh(f.tt)
		f.tt.Frame()

		scrollSidebarDownAndVerify(t, f.fixture, "活跃列表")
		f.click(t, locales.SessionArchivedCount(30))
		tester.Refresh(f.tt)
		f.tt.Frame()
		requireScrollAtTop(t, f.fixture, "进入已归档")
		checkRowInViewport(t, f.fixture, "arch-00")

		scrollSidebarDownAndVerify(t, f.fixture, "已归档列表")
		f.click(t, locales.SessionBackToAll())
		tester.Refresh(f.tt)
		f.tt.Frame()
		requireScrollAtTop(t, f.fixture, "点返回全部对话")
		checkOrderInViewport(t, f.fixture, locales.SidebarGroupChats(), "active-00")

		f.click(t, locales.SessionArchivedCount(30))
		tester.Refresh(f.tt)
		f.tt.Frame()
		scrollSidebarDownAndVerify(t, f.fixture, "再次进入已归档")
		anchor := firstVisibleSessionTitle(t, f.fixture)
		f.ctrlClick(t, anchor)
		f.tt.Key(ui.Cmd, ui.KeyA)
		f.tt.Frame()
		if got := len(f.app.chosen()); got != 30 {
			t.Fatalf("归档列表全选期望 30 个，实际 %d 个", got)
		}
		f.click(t, locales.SessionUnarchive())
		tester.Refresh(f.tt)
		f.tt.Frame()
		if f.app.ops.archived {
			t.Errorf("批量取消全部归档后应自动退出归档视图")
		}
		requireScrollAtTop(t, f.fixture, "清空归档自动返回")
		checkOrderInViewport(t, f.fixture, locales.SidebarGroupChats(), "active-00")
	})

	t.Run("clear_search_box", func(t *testing.T) {
		f := newChatFixture(t)
		list := make([]hostlink.Session, 30)
		for i := range 30 {
			id := fmt.Sprintf("idx-%02d", i)
			list[i] = hostlink.Session{
				ID:      id,
				File:    "/home/box/.gemini/antigravity-cli/brain/" + id + "/transcript.jsonl",
				Harness: "agy",
				Title:   fmt.Sprintf("索引 %02d", i),
				Cwd:     "/srv/search",
				Updated: now.UnixMilli() - int64(i)*60_000,
			}
		}
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: list})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.app.layout.searchOpen = true
		tester.Refresh(f.tt)
		f.tt.Frame()
		uitest.ClickRole(t, f.tt, ui.RoleTextField, locales.ShortcutSearch())
		f.tt.Type("索引")
		tester.Refresh(f.tt)
		f.tt.Frame()
		if !f.hub.Searching() {
			t.Fatalf("未进入侧栏搜索态：query=%q hubQuery=%q", f.app.query, f.hub.Query())
		}

		scrollSidebarDownAndVerify(t, f.fixture, "搜索结果")
		f.clickButton(t, locales.WidgetClear(), 0)
		tester.Refresh(f.tt)
		f.tt.Frame()
		if f.hub.Searching() || f.app.query != "" {
			t.Fatalf("点击清除后未退出搜索：query=%q hubQuery=%q", f.app.query, f.hub.Query())
		}
		requireScrollAtTop(t, f.fixture, "点搜索框清除按钮")
		checkOrderInViewport(t, f.fixture, locales.SidebarGroupChats(), "索引 00")
	})
}

func TestSidebarUnarchiveAndNewChatUnfoldTarget(t *testing.T) {
	t.Run("unarchive_unfolds_chats_and_pinned/chats", func(t *testing.T) {
		f := newChatFixture(t)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "c1", Title: "普通对话", Cwd: "/srv/work", Harness: "agy", Updated: at(14)},
			{ID: "a1", Title: "归档普通对话", Cwd: "/srv/work", Harness: "agy", Archived: true, Ended: true, Updated: at(13)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, locales.SidebarGroupChats())
		f.tt.Frame()
		f.notSee(t, "普通对话")

		f.click(t, locales.SessionArchivedCount(1))
		tester.Refresh(f.tt)
		f.tt.Frame()
		f.menu(t, "归档普通对话", locales.SessionUnarchive())
		tester.Refresh(f.tt)
		f.tt.Frame()

		if f.app.ops.archived {
			t.Errorf("取消唯一归档后应自动返回全部对话")
		}
		if f.app.layout.folded[hub.GroupChats] {
			t.Errorf("取消归档普通对话后未展开「%s」分组", locales.SidebarGroupChats())
		}
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupChats(), "普通对话", "归档普通对话")
	})

	t.Run("unarchive_unfolds_chats_and_pinned/pinned", func(t *testing.T) {
		f := newChatFixture(t)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "p1", Title: "已置顶对话", Cwd: "/srv/work", Harness: "agy", Pinned: true, Updated: at(14)},
			{ID: "pa1", Title: "归档置顶对话", Cwd: "/srv/work", Harness: "agy", Pinned: true, Archived: true, Ended: true, Updated: at(13)},
			{ID: "c1", Title: "普通对话", Cwd: "/srv/work", Harness: "agy", Updated: at(12)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, locales.SidebarGroupPinned())
		f.tt.Frame()
		f.notSee(t, "已置顶对话")

		f.click(t, locales.SessionArchivedCount(1))
		tester.Refresh(f.tt)
		f.tt.Frame()
		f.menu(t, "归档置顶对话", locales.SessionUnarchive())
		tester.Refresh(f.tt)
		f.tt.Frame()

		if f.app.layout.folded[hub.GroupPinned] {
			t.Errorf("取消归档置顶对话后未展开「%s」分组", locales.SidebarGroupPinned())
		}
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupPinned(), "归档置顶对话", "已置顶对话", locales.SidebarGroupChats())
	})

	t.Run("unarchive_unfolds_project", func(t *testing.T) {
		f := newChatFixture(t)
		f.click(t, locales.SidebarViewOptions())
		f.clickMenuItem(t, locales.SidebarProjectView())
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "c1", Title: "alpha 对话", Cwd: "/srv/alpha", Harness: "agy", Updated: at(14)},
			{ID: "a1", Title: "alpha 归档对话", Cwd: "/srv/alpha", Harness: "agy", Archived: true, Ended: true, Updated: at(13)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, "alpha")
		f.tt.Frame()
		f.notSee(t, "alpha 对话")

		f.click(t, locales.SessionArchivedCount(1))
		tester.Refresh(f.tt)
		f.tt.Frame()
		f.menu(t, "alpha 归档对话", locales.SessionUnarchive())
		tester.Refresh(f.tt)
		f.tt.Frame()

		requireOrderInViewport(t, f.fixture, locales.SidebarProjects(), "alpha", "alpha 对话", "alpha 归档对话")
	})

	t.Run("new_chat_unfolds_chats_and_exits_archives", func(t *testing.T) {
		f := newChatFixture(t)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "c1", Title: "普通对话", Cwd: "/home/box/web", Harness: "agy", Updated: at(14)},
			{ID: "a1", Title: "归档对话", Cwd: "/home/box/web", Harness: "agy", Archived: true, Ended: true, Updated: at(13)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, locales.SidebarGroupChats())
		f.tt.Frame()
		f.notSee(t, "普通对话")

		f.click(t, locales.SessionArchivedCount(1))
		tester.Refresh(f.tt)
		f.tt.Frame()
		f.see(t, "归档对话")

		f.click(t, locales.CommonNewChat())
		f.link().Took()
		const newSID = "09bcfb16-001c-4fa7-914e-cd4d77baecff"
		f.push(`"full":true,"session":"` + newSID + `","harness":"agy","title":"新建对话标题","cwd":"/home/box/web","busy":true`)
		f.tt.Frame()

		if f.app.ops.archived {
			t.Errorf("发起新对话后应退出归档视图")
		}
		if f.app.layout.folded[hub.GroupChats] {
			t.Errorf("发起新对话后应展开「%s」分组", locales.SidebarGroupChats())
		}
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupChats(), "新建对话标题")
	})

	t.Run("new_chat_in_dir_unfolds_project", func(t *testing.T) {
		f := newChatFixture(t)
		f.click(t, locales.SidebarViewOptions())
		f.clickMenuItem(t, locales.SidebarProjectView())
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "c1", Title: "beta 旧对话", Cwd: "/srv/beta", Harness: "agy", Updated: at(14)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, "beta")
		f.tt.Frame()
		f.notSee(t, "beta 旧对话")

		f.newChat(t)
		f.hub.NewChatIn("/srv/beta")
		opens := f.sent("conv.open")
		if len(opens) == 0 {
			t.Fatal("NewChatIn(/srv/beta) 未发出 conv.open")
		}
		var openReq struct {
			Conv string `json:"conv"`
		}
		if err := json.Unmarshal([]byte(opens[len(opens)-1]), &openReq); err != nil || openReq.Conv == "" {
			t.Fatalf("解析 conv.open 的 conv 失败：%v raw=%s", err, opens[len(opens)-1])
		}
		const newSID = "19bcfb16-001c-4fa7-914e-cd4d77baecff"
		f.link().Push(`{"type":"conv.state","conv":"` + openReq.Conv + `","full":true,"session":"` + newSID + `","harness":"agy","title":"beta 新对话","cwd":"/srv/beta","busy":true}`)
		tester.Refresh(f.tt)
		f.tt.Frame()

		requireOrderInViewport(t, f.fixture, locales.SidebarProjects(), "beta", "beta 新对话")
	})
}

func TestSidebarEmptyGroupClearsStaleFoldedState(t *testing.T) {
	t.Run("remote_push_after_empty", func(t *testing.T) {
		f := newChatFixture(t)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
			{ID: "p1", Title: "置顶旧", Cwd: "/srv/work", Harness: "agy", Pinned: true, Updated: at(14)},
			{ID: "c1", Title: "普通对话", Cwd: "/srv/work", Harness: "agy", Updated: at(13)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, locales.SidebarGroupPinned())
		f.tt.Frame()
		f.notSee(t, "置顶旧")

		f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
			{ID: "p1", Title: "置顶旧", Cwd: "/srv/work", Harness: "agy", Pinned: false, Updated: at(14)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()
		if _, ok := f.tt.AccessByRole(ui.RoleButton, locales.SidebarGroupPinned()); ok {
			t.Fatalf("远端取消唯一置顶后仍显示「%s」分组标题", locales.SidebarGroupPinned())
		}

		f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
			{ID: "p2", Title: "远端新置顶", Cwd: "/srv/work", Harness: "agy", Pinned: true, Updated: at(15)},
		}})
		tester.Refresh(f.tt)
		f.tt.Frame()

		if btn, ok := f.tt.AccessByRole(ui.RoleButton, locales.SidebarGroupPinned()); !ok || !btn.Expanded {
			t.Fatalf("「%s」分组重新出现后未展开：ok=%v expanded=%v", locales.SidebarGroupPinned(), ok, btn.Expanded)
		}
		requireOrderInViewport(t, f.fixture, locales.SidebarGroupPinned(), "远端新置顶", locales.SidebarGroupChats())
	})

	t.Run("host_switch_without_pinned", func(t *testing.T) {
		f := newFixture(t)
		hosts := f.withHosts(t, "box", "lab")
		boxSessions := []hostlink.Session{
			{ID: "p1", Title: "盒子置顶", Cwd: "/srv/box", Harness: "agy", Pinned: true, Updated: at(14)},
			{ID: "c1", Title: "盒子普通", Cwd: "/srv/box", Harness: "agy", Updated: at(13)},
		}
		labSessions := []hostlink.Session{
			{ID: "l1", Title: "实验普通", Cwd: "/srv/lab", Harness: "agy", Updated: at(12)},
		}
		f.devices.Push(hosts[0].ID, hostlink.SessionsUpdate{Full: true, Upsert: boxSessions})
		tester.Refresh(f.tt)
		f.tt.Frame()

		f.click(t, locales.SidebarGroupPinned())
		f.tt.Frame()
		f.notSee(t, "盒子置顶")

		f.click(t, "box")
		f.clickMenuItem(t, "lab")
		f.devices.Push(hosts[1].ID, hostlink.SessionsUpdate{Full: true, Upsert: labSessions})
		tester.Refresh(f.tt)
		f.tt.Frame()
		f.see(t, "实验普通")
		if _, ok := f.tt.AccessByRole(ui.RoleButton, locales.SidebarGroupPinned()); ok {
			t.Fatalf("切换到无置顶设备后仍显示「%s」分组标题", locales.SidebarGroupPinned())
		}

		f.click(t, "lab")
		f.clickMenuItem(t, "box")
		f.devices.Push(hosts[0].ID, hostlink.SessionsUpdate{Full: true, Upsert: boxSessions})
		tester.Refresh(f.tt)
		f.tt.Frame()

		if btn, ok := f.tt.AccessByRole(ui.RoleButton, locales.SidebarGroupPinned()); !ok || !btn.Expanded {
			t.Fatalf("切回含置顶设备后「%s」分组未展开：ok=%v expanded=%v", locales.SidebarGroupPinned(), ok, btn.Expanded)
		}
		requireOrderInViewport(t, f, locales.SidebarGroupPinned(), "盒子置顶", locales.SidebarGroupChats())
	})
}

func TestSidebarDesktopBackFocusUnfoldsFoldedGroup(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "当前对话", Cwd: "/srv/work", Harness: "agy", Updated: at(14)},
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2/transcript.jsonl", Title: "另一对话", Cwd: "/srv/work", Harness: "agy", Updated: at(13)},
	}})
	tester.Refresh(f.tt)
	f.tt.Frame()

	f.click(t, "当前对话")
	f.reportSession("s1")
	f.tt.Frame()

	f.click(t, locales.SidebarGroupChats())
	f.tt.Frame()
	f.notSee(t, "当前对话")

	f.tt.Key(ui.Cmd, ui.KeyComma)
	f.tt.Frame()
	if f.app.page != pageSettings {
		t.Fatalf("快捷键未进入设置页，当前页面 %q", f.app.page)
	}

	f.click(t, locales.DesktopBack())
	f.tt.Frame()
	if f.app.page != pageHome {
		t.Fatalf("点击顶栏后退未回到对话页，当前页面 %q", f.app.page)
	}
	if btn, ok := f.tt.AccessByRole(ui.RoleButton, locales.SidebarGroupChats()); !ok || !btn.Expanded {
		t.Fatalf("从设置页后退回到当前会话后「%s」分组未展开：ok=%v expanded=%v", locales.SidebarGroupChats(), ok, btn.Expanded)
	}
	requireOrderInViewport(t, f.fixture, locales.SidebarGroupChats(), "当前对话")
}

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
	if !f.hub.Settings().SidebarHidden() || !f.tt.Focused(locales.ShortcutSearch()) {
		t.Fatal("搜索面板应获取焦点并保留侧栏收起偏好")
	}
	f.tt.Key(0, ui.KeyEscape)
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

func TestSidebarGivesChatRoomWithoutSavingResize(t *testing.T) {
	f := newChatFixture(t)
	f.app.layout.width = sidebarMax
	f.tt.SetSize(720, 600)
	f.newChat(t)
	send, ok := f.tt.Find(locales.ComposerSend())
	if !ok || send.X+send.W > 720 || f.app.layout.shownWidth > 720-321 {
		t.Fatalf("聊天区不足，侧栏 %.1f，发送按钮 %v", f.app.layout.shownWidth, send)
	}
	f.tt.SetSize(1280, 860)
	if l := f.app.layout; l.dirty || l.width != sidebarMax || l.shownWidth != sidebarMax {
		t.Fatalf("恢复窗口后没有还原侧栏宽度 %+v", l)
	}
}

func TestSidebarOnlyFoldsWhenBothPanesCannotFit(t *testing.T) {
	f := newChatFixture(t)
	f.tt.SetSize(720, 480)
	f.newChat(t)
	f.tt.Type("审阅")
	f.tt.Compose("dai ma", 6)
	for _, z := range []int{125, 150, 200, 100} {
		f.app.setZoom(z)
		f.tt.Frame()
		f.tt.Frame()
		want := z >= 150
		_, open := f.tt.AccessByRole(ui.RoleButton, locales.LayoutShowSidebar())
		if want != open || f.hub.Settings().SidebarHidden() {
			t.Fatalf("缩放到 %d%% 时展开按钮可见性 %t，保存的偏好 %t", z, open, f.hub.Settings().SidebarHidden())
		}
		if !f.tt.Focused(locales.ComposerMessage()) {
			t.Fatalf("缩放到 %d%% 时输入框失焦", z)
		}
	}
	f.tt.Type("代码")
	if in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); !ok || in.Value != "审阅代码" {
		t.Fatalf("收放侧栏后输入内容为 %q", in.Value)
	}
}

func TestNarrowSidebarSearchAndManualChoice(t *testing.T) {
	f := newChatFixture(t)
	f.tt.SetSize(720, 480)
	f.app.setZoom(200)
	f.tt.Frame()
	f.notSee(t, "修登录页")
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.see(t, "搜索结果")
	if row, ok := f.tt.AccessByRole(ui.RoleOption, "修登录页"); !ok || !row.Selected || row.Bounds.H < 40 {
		t.Fatalf("最小窗口下搜索结果不完整 %+v", row)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.notSee(t, "修登录页")
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if !f.app.layout.sidebarHidden() || f.opened() == "" {
		t.Fatal("用键盘打开搜索结果后没有返回对话")
	}
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.tt.SetSize(850, 640)
	f.see(t, "修登录页")
	f.app.setZoom(100)
	f.tt.Frame()
	f.see(t, "修登录页")
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.app.setZoom(200)
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.see(t, "修登录页")
	f.app.setZoom(100)
	f.tt.Frame()
	if !f.app.layout.sidebarHidden() || !f.hub.Settings().SidebarHidden() {
		t.Fatal("窄窗口的临时展开改变了宽窗口原有的收起偏好")
	}
}

func TestSidebarDragStopsAtChatMinimum(t *testing.T) {
	f := newChatFixture(t)
	f.tt.SetSize(720, 480)
	f.newChat(t)
	start := f.app.layout.shownWidth
	f.tt.Press(start+0.5, 210)
	f.tt.Move(start+20, 210)
	f.tt.Move(600, 210)
	f.tt.Release(600, 210)
	f.tt.Frame()
	if l := f.app.layout; l.shownWidth != 399 || l.width != 399 || !l.dirty {
		t.Fatalf("拖至最右时侧栏宽度不正确 %+v", l)
	}
	f.app.SaveLayout()
	if got := f.hub.Settings().SidebarWidth(); got != 399 {
		t.Fatalf("保存的侧栏宽度为 %.1f", got)
	}
}

func TestNarrowNavigationReturnsToChat(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("未发送的内容")
	f.tt.SetSize(720, 480)
	f.app.setZoom(200)
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.tt.Frame()
	if !f.tt.Focused(locales.ShortcutSearch()) || !f.app.layout.sidebarHidden() {
		t.Fatal("单栏下搜索没有保持当前页面和键盘焦点")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); !ok || in.Value != "未发送的内容" {
		t.Fatalf("退出窄窗口搜索后草稿为 %q", in.Value)
	}
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.click(t, locales.TasksTitle())
	f.tt.Frame()
	f.notSee(t, locales.LayoutShowSidebar())
	f.click(t, locales.WidgetBack())
	f.tt.Frame()
	f.see(t, locales.ComposerSend())
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.click(t, locales.CommonNewChat())
	f.tt.Frame()
	f.see(t, locales.ComposerSend())
	f.notSee(t, "修登录页")
}

func TestEditorReturnsFromSearch(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  ui.Key
		zoom int
	}{
		{"侧栏搜索", ui.KeyK, 100},
		{"对话内查找", ui.KeyF, 100},
		{"单栏搜索", ui.KeyK, 150},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t)
			f.newChat(t)
			f.tt.SetSize(720, 600)
			f.app.setZoom(tc.zoom)
			f.tt.Frame()
			f.tt.Type("核对旧版数据")
			f.tt.Key(ui.Cmd, ui.KeyHome)
			f.tt.Key(0, ui.KeyRight)
			f.tt.Key(0, ui.KeyRight)
			f.tt.Key(ui.Shift, ui.KeyRight)
			f.tt.Key(ui.Cmd, tc.key)
			f.tt.Type("登录")
			f.tt.Frame()
			f.tt.Key(ui.Cmd, tc.key)
			f.tt.Type("项目")
			f.tt.Frame()
			field := locales.ShortcutSearch()
			if tc.key == ui.KeyF {
				field = locales.FindPlaceholder()
			}
			if in, ok := f.tt.AccessByRole(ui.RoleTextField, field); !ok || in.Value != "项目" {
				t.Fatalf("再次搜索时没有选中原词，当前值 %q", in.Value)
			}
			f.tt.Key(0, ui.KeyEscape)
			f.tt.Frame()
			if !f.tt.Focused(locales.ComposerMessage()) {
				t.Fatal("退出时没有回到输入框")
			}
			f.tt.Type("新")
			in, _ := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage())
			if in.Value != "核对新版数据" {
				t.Fatalf("退出后原先的选区丢失，得到 %q", in.Value)
			}
		})
	}
}

func TestSearchReturnsToFindBeforeDraft(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("草稿")
	f.tt.Key(ui.Cmd, ui.KeyF)
	f.tt.Type("手册")
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if !f.tt.Focused(locales.FindPlaceholder()) {
		t.Fatal("先退出侧栏搜索时没有保留对话内查找")
	}
	f.tt.Type("更新")
	in, _ := f.tt.AccessByRole(ui.RoleTextField, locales.FindPlaceholder())
	if in.Value != "手册更新" {
		t.Fatalf("保留的查找词为 %q", in.Value)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatal("退出对话内查找后没有回到输入框")
	}
}

func TestClickSearchRestoresDraftSelection(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("保持选区")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.click(t, locales.ShortcutSearch())
	f.tt.Type("登录")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.tt.Type("已替换")
	if in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); !ok || in.Value != "已替换" {
		t.Fatalf("鼠标打开搜索后，返回的草稿为 %q", in.Value)
	}
}

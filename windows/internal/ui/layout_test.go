package ui

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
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

func TestSidebarDragUpdatesChatAndSavesWidth(t *testing.T) {
	f := newChatFixture(t)
	f.app.SaveLayout() // 没拖过：不写
	if _, ok := f.hub.Settings().Store().Int("desktopSidebarWidth"); ok {
		t.Fatal("没拖过也存了宽度")
	}
	f.tt.Resize(1440, 800)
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

func (f *chatFixture) sidebarWidth(t *testing.T) float32 {
	t.Helper()
	divider, ok := f.tt.AccessByRole(ui.RoleSplitter, "Divider")
	if !ok {
		t.Fatal("侧栏和正文之间没有分隔条")
	}
	return divider.Bounds.X + (divider.Bounds.W-dividerWidth)/2
}
func TestSidebarWidthIsSaved(t *testing.T) {
	f := newChatFixture(t)
	f.app.SaveLayout() // 没拖过：不写
	if _, ok := f.hub.Settings().Store().Int("desktopSidebarWidth"); ok {
		t.Fatal("没拖过也存了宽度")
	}
	f.app.layout.width.Set(333)
	f.app.layout.dirty = true
	f.app.SaveLayout()
	f.app.loadLayout()
	if f.app.layout.width.Peek() != 333 {
		t.Fatalf("存过以后读回 %v", f.app.layout.width.Peek())
	}
}

func TestHomeStartsChatWithSidebarHidden(t *testing.T) {
	f := newChatFixture(t)
	f.app.toggleSidebar()
	tester.Refresh(f.tt)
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
	f.app.layout.width.Set(sidebarMin)
	f.withHosts(t, host)
	name, ok := f.tt.AccessByRole(ui.RoleMenuButton, host)
	gear, found := f.tt.AccessByRole(ui.RoleButton, locales.CommonSettings())
	if !ok || !found || name.Bounds.W <= 0 || name.Bounds.X+name.Bounds.W > gear.Bounds.X || gear.Bounds.X+gear.Bounds.W > sidebarMin {
		t.Fatalf("左下角设备选择与设置按钮重叠或不可见，设备 %v，设置 %v", name.Bounds, gear.Bounds)
	}
	f.click(t, host)
	f.see(t, locales.SidebarAllHosts())
}

func TestSidebarGivesChatRoomWithoutSavingResize(t *testing.T) {
	f := newChatFixture(t)
	f.app.layout.width.Set(sidebarMax)
	f.tt.Resize(790, 600)
	f.newChat(t)
	send, ok := f.tt.Find(locales.ComposerSend())
	if !ok || send.X+send.W > 790 || f.sidebarWidth(t) > 790-321 {
		t.Fatalf("聊天区不足，侧栏 %.1f，发送按钮 %v", f.sidebarWidth(t), send)
	}
	f.tt.Resize(1280, 860)
	if l := f.app.layout; l.dirty || l.width.Peek() != sidebarMax || f.sidebarWidth(t) != sidebarMax {
		t.Fatalf("恢复窗口后没有还原侧栏宽度 %+v", l)
	}
}

func TestSidebarOnlyFoldsWhenBothPanesCannotFit(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Resize(1000, 480)
	f.newChat(t)
	f.tt.Type("审阅")
	f.tt.Compose("dai ma", 6)
	for _, z := range []int{125, 150, 200, 100} {
		f.app.setZoom(z)
		tester.Refresh(f.tt)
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

func TestNarrow760AutoCollapsesSidebarKeepsComposerLabels(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Resize(760, 640)
	f.tt.Frame()
	if !f.app.layout.sidebarHidden() {
		t.Fatal("760×640 窄窗下应自动收起侧栏，避免挤压聊天输入栏工具条")
	}
	f.see(t, "默认模式", locales.LayoutShowSidebar())
}

func TestNarrowSidebarSearchAndManualChoice(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Resize(720, 480)
	f.app.setZoom(200)
	tester.Refresh(f.tt)
	f.notSee(t, "修登录页")
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.see(t, "搜索结果")
	if row, ok := uitest.Option(f.tt, "修登录页"); !ok || !row.Selected || row.Bounds.H < 40 {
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
	f.tt.Resize(850, 640)
	f.see(t, "修登录页")
	f.app.setZoom(100)
	tester.Refresh(f.tt)
	f.see(t, "修登录页")
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.app.setZoom(200)
	tester.Refresh(f.tt)
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.see(t, "修登录页")
	f.app.setZoom(100)
	tester.Refresh(f.tt)
	if !f.app.layout.sidebarHidden() || !f.hub.Settings().SidebarHidden() {
		t.Fatal("窄窗口的临时展开改变了宽窗口原有的收起偏好")
	}
}

func TestSidebarDragStopsAtChatMinimum(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Resize(790, 480)
	f.newChat(t)
	start := f.sidebarWidth(t)
	f.tt.Press(ui.Point{X: start + 0.5, Y: 210}, 0)
	f.tt.MoveTo(ui.Point{X: start + 20, Y: 210})
	f.tt.MoveTo(ui.Point{X: 600, Y: 210})
	f.tt.Release(ui.Point{X: 600, Y: 210})
	f.tt.Frame()
	if l := f.app.layout; f.sidebarWidth(t) != 469 || l.width.Peek() != 469 || !l.dirty {
		t.Fatalf("拖至最右时侧栏宽度不正确 %+v", l)
	}
	f.app.SaveLayout()
	if got := f.hub.Settings().SidebarWidth(); got != 469 {
		t.Fatalf("保存的侧栏宽度为 %.1f", got)
	}
}

func TestNarrowNavigationReturnsToChat(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("未发送的内容")
	f.tt.Resize(720, 480)
	f.app.setZoom(200)
	tester.Refresh(f.tt)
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
	f.click(t, locales.ActiveChatsTitle())
	f.tt.Frame()
	toggle, hasToggle := f.tt.Find(locales.LayoutShowSidebar())
	back, hasBack := f.tt.Find(locales.WidgetBack())
	if !hasToggle || !hasBack || toggle.Y+toggle.H > back.Y {
		t.Fatalf("系统菜单和后台任务返回按钮重叠：%v %v", toggle, back)
	}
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
			f.tt.Resize(720, 600)
			f.app.setZoom(tc.zoom)
			tester.Refresh(f.tt)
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

func TestSidebarShortcutsWhileEditing(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("草稿")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyB)
	if !f.app.layout.sidebarHidden() || !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatal("从输入框按 Ctrl+B 没有收起侧栏或丢失了焦点")
	}
	f.tt.Key(ui.Cmd, ui.KeyB)
	f.tt.Type("替换")
	if in, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); !ok || in.Value != "替换" || f.app.layout.sidebarHidden() {
		t.Fatalf("收放侧栏后输入值 %q", in.Value)
	}
}

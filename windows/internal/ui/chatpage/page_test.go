package chatpage

import (
	"errors"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fixture 是一个不连设备的窗口：假设备（hubtest），后台的事当场跑完，时钟停在 now。窗口外壳是 testShell：
// 左边一条简化的侧栏（新对话、后台任务、各个会话的标题），右边是聊天页，和真窗口一样宽。
type fixture struct {
	devices *hubtest.Devices
	hub     *hub.Hub
	app     *Page
	shell   *testShell
	tt      *ui.Tester
}

var now = time.Date(2026, 11, 22, 15, 0, 0, 0, time.Local)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	var f *fixture
	post := func(fn func()) {
		if f == nil {
			fn()
			return
		}
		tester.Post(f.tt, fn)
	}
	d, h := hubfix.HubWithPost(t, post)
	sync := func(fn func()) { fn() }
	f = newWindow(t, h, sync, post, 860)
	f.devices = d
	f.app.now = func() time.Time { return now }
	h.Now = func() time.Time { return f.app.now() }
	h.Start()
	return f
}

func newWindow(t *testing.T, h *hub.Hub, run, post func(func()), height int) *fixture {
	t.Helper()
	f := &fixture{hub: h}
	f.shell = &testShell{hub: h, window: &testWindow{front: true}, width: settings.DefaultSidebarWidth}
	f.app = newTestPage(t, h, run, post, f.shell)
	h.OnAlert(f.app.Alert)
	f.tt = tester.NewWith(t, f.view, uitest.WindowWidth, height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	return f
}

// newTestPage 是测试用的聊天页：碰系统的都换成 uitest.System（testSystem 取它），图片的临时文件写进测试的临时目录。
func newTestPage(t *testing.T, h *hub.Hub, run, post func(func()), shell Shell) *Page {
	t.Helper()
	p := New(h, run, post, time.Now, shell, &uitest.System{}, t.TempDir())
	t.Cleanup(p.Close)
	return p
}

func testSystem(a *Page) *uitest.System { return a.sys.(*uitest.System) }

func (f *fixture) view() {
	c := ui.Current()
	a, s := f.app, f.shell
	c.SetTheme(widget.Theme(c.Theme().Dark))
	viewstate.BeforeRefresh(func() {
		a.Sync()
		a.SaveDraftsWhenDue()
		if s.shown && !s.tasks {
			a.LeftTasks()
		}
		s.shown = s.tasks
	})
	width := ui.NewSignal(s.width)
	ui.Split(width, func() {
		// 外壳只展示测试中用到的侧栏控件和会话。设备和会话清单变化才重建。
		chatBranch(func() hub.StateRevs { return f.hub.StateRevs() }, f.sidebar)
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(viewstate.Bind(func() style.Color {
			k := widget.Of()
			if s.tasks {
				return k.Page
			}
			return k.Window
		}))).Children(func() {
			ui.Show(viewstate.Bind(func() bool { return s.tasks }), a.TasksPanel, func() {
				ui.Show(viewstate.Bind(func() bool { return a.pane != nil }), a.View)
			})
		})
	}).Collapsed(viewstate.Bind(s.SidebarHidden)).Style(style.Width(style.Fill), style.Height(style.Fill))
	ui.Show(viewstate.Bind(func() bool { return s.saying }), func() {
		widget.Alert(&s.saying, s.said[0], s.said[1], widget.Action{Label: locales.CommonGotIt(), Style: widget.Recommend})
	})
	a.ViewImages(func(on bool) { s.buttonsOverDark = on; s.window.ButtonsOverDark(on) })
}

func (f *fixture) sidebar() {
	k := widget.Of()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(k.Sidebar), style.Padding(48, 10, 8, 10), style.Gap(6)).Children(func() {
		if len(f.hub.Hosts()) == 0 {
			return
		}
		widget.NavItem(widget.IconNewChat, locales.CommonNewChat(), "Ctrl+N", false).OnClick(viewstate.Action(f.shell.NewChat))
		f.app.TasksEntry()
		for _, s := range f.hub.Sessions() {
			ui.Text(RowTitle(s)).Key(hub.Key(s)).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Text), style.SingleLine(true), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Focusable().OnClick(viewstate.Action(func() { f.shell.OpenSession(s) }))
		}
	})
}

func (f *fixture) withHosts(t *testing.T, names ...string) []sshlink.Host {
	t.Helper()
	hosts := hubfix.AddHosts(t, f.hub, f.devices, names...)
	tester.Refresh(f.tt)
	return hosts
}

func (f *fixture) click(t *testing.T, text string) { t.Helper(); uitest.Click(t, f.tt, text) }

func (f *fixture) see(t *testing.T, texts ...string) { t.Helper(); uitest.See(t, f.tt, texts...) }

func (f *fixture) notSee(t *testing.T, texts ...string) { t.Helper(); uitest.NotSee(t, f.tt, texts...) }

func (f *fixture) shows(text string) bool { return uitest.Shows(f.tt, text) }

func (f *fixture) clickButton(t *testing.T, name string, n int) {
	t.Helper()
	uitest.ClickButton(t, f.tt, name, n)
}

func (f *fixture) clickMenuItem(t *testing.T, name string) {
	t.Helper()
	uitest.ClickMenuItem(t, f.tt, name)
}

func (f *fixture) clickRole(t *testing.T, role ui.AccessRole, name string) {
	t.Helper()
	uitest.ClickRole(t, f.tt, role, name)
}

func (f *fixture) buttons(name string) []ui.AccessInfo { return uitest.Buttons(f.tt, name) }

func at(hours int) int64 {
	return time.Date(2026, 11, 22, hours, 0, 0, 0, time.Local).UnixMilli()
}

type testShell struct {
	hub    *hub.Hub
	window *testWindow
	width  float32 // 侧栏宽度（同真窗口没拖过时）
	hidden bool    // 侧栏收起了

	tasks, shown bool // 主区域在看后台任务面板；上一帧在看
	said         []string
	saying       bool
	// settings 是打开过的设备设置：设备、工具、是不是直接进权限、工作目录，各一行。
	settings []settingsOpened
	// buttonsOverDark 是上次交代给窗口的系统按钮深浅（同 App.viewImages）。
	buttonsOverDark bool
}

type settingsOpened struct {
	id, tool    string
	permissions bool
	cwd         string
}

func (s *testShell) OpenSession(x hostlink.Session) { s.tasks = false; s.hub.OpenSession(x) }

func (s *testShell) NewChat() {
	if len(s.hub.Hosts()) == 0 {
		return
	}
	s.tasks = false
	s.hub.NewChat()
}

func (s *testShell) SetConnected(id string, on bool) {
	if err := s.hub.SetConnected(id, on); err != nil {
		s.Say(locales.CommonSaveFailed(), err.Error())
	}
}

func (s *testShell) OpenDeviceSettings(id, tool string, permissions bool, cwd string) bool {
	x, ok := s.hub.Host(id)
	if !ok || (permissions && x.Off) {
		return false
	}
	s.tasks = false
	s.settings = append(s.settings, settingsOpened{id: id, tool: tool, permissions: permissions, cwd: cwd})
	return true
}

func (s *testShell) Say(title, message string) { s.said, s.saying = []string{title, message}, true }

func (s *testShell) Window() Window { return s.window }

func (s *testShell) SidebarHidden() bool { return s.hidden }

func (s *testShell) ToggleSidebar() { s.hidden = !s.hidden }
func (s *testShell) Search()        {}

func (s *testShell) SidebarWidth() float32 { return s.width }

func (s *testShell) ShowTasks(on bool) { s.tasks = on }

func (s *testShell) TasksShown() bool { return s.tasks }

// testWindow 是测试里的窗口：前台与否由测试定，记下发出的通知、撤掉的通知编号和交代过的系统按钮深浅。
type testWindow struct {
	front     bool
	hidden    bool
	notes     []string
	sentNotes []Note
	opens     []func()
	withdrawn []string
	buttons   []bool
}

func (w *testWindow) Foreground() bool { return w.front }
func (w *testWindow) Visible() bool    { return !w.hidden }
func (w *testWindow) Notify(n Note) {
	w.notes = append(w.notes, n.Title+"："+n.Body)
	w.sentNotes = append(w.sentNotes, n)
	w.opens = append(w.opens, n.Open)
}
func (w *testWindow) Withdraw(id string) { w.withdrawn = append(w.withdrawn, id) }
func (w *testWindow) NewWebView(mygo.WebViewOptions) (*mygo.WebView, error) {
	return nil, errors.ErrUnsupported
}
func (w *testWindow) ButtonsOverDark(on bool) { w.buttons = append(w.buttons, on) }

func (f *fixture) showsPrefix(text string) bool { return uitest.ShowsPrefix(f.tt, text) }

func (f *chatFixture) menu(t *testing.T, row, item string) {
	t.Helper()
	uitest.Menu(t, f.tt, row, item)
}

package ui

import (
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// chatFixture 是一台假设备「box」上的窗口：侧栏列着一个会话，对话连接是 hubtest 的假 serve（hubfix.ServeChats），
// conv.open 时推来录好的整份，别的请求照 answers 答（没给的答成功）。聊天页自己的测试在 chatpage，这里测的是它和窗口外壳的配合。
type chatFixture struct {
	*fixture
	id      string
	answers map[string]string
	win     *testWindow
}

func newChatFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := &chatFixture{fixture: newFixture(t), answers: map[string]string{}, win: &testWindow{front: true}}
	f.app.Window = f.win
	hubfix.ServeChats(f.devices, f.answers)
	f.id = f.withHosts(t, "box")[0].ID
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", File: "/home/box/.claude/projects/-w/s1.jsonl", Title: "修登录页", Cwd: "/home/box/web", Updated: at(14)},
	}})
	f.tt.Frame()
	return f
}

func (f *chatFixture) link() *hubtest.ChatLink { return f.devices.Chat(f.id) }

// push 推一行 conv.state 的变化（fields 是 JSON 对象里的各项，不带大括号）。
func (f *chatFixture) push(fields string) {
	f.link().Push(`{"type":"conv.state","conv":"w1",` + fields + `}`)
	f.tt.Frame()
}

// sent 取走发出的请求，只留 method 是 want 的那些的参数 JSON。
func (f *chatFixture) sent(want string) []string {
	var out []string
	for _, c := range f.link().Took() {
		if c.Method == want {
			out = append(out, c.JSON())
		}
	}
	return out
}

func (f *chatFixture) newChat(t *testing.T) {
	t.Helper()
	f.click(t, "新对话")
	f.link().Took()
}

func (f *chatFixture) menu(t *testing.T, row, item string) {
	t.Helper()
	uitest.Menu(t, f.tt, row, item)
}

// newTestApp 是测试用的 App：碰系统的都换成 uitest.System（testSystem 取它），图片的临时文件写进测试的临时目录。
func newTestApp(t *testing.T, h *hub.Hub, run, post func(func())) *App {
	t.Helper()
	t.Cleanup(func() {
		widget.SetAnimationsPaused(false)
		widget.SetAnimationsSlow(false)
	})
	return newApp(h, run, post, &uitest.System{}, t.TempDir())
}

// testSystem 是 newTestApp 建的 app 的 uitest.System。
func testSystem(app *App) *uitest.System { return app.sys.(*uitest.System) }

// testWindow 是测试里的窗口：前台与否由测试定，记下发出的通知、撤掉的通知编号和交代过的系统按钮深浅。
type testWindow struct {
	front     bool
	hidden    bool
	notes     []string
	opens     []func()
	withdrawn []string
	buttons   []bool
}

func (w *testWindow) Foreground() bool { return w.front }
func (w *testWindow) Visible() bool    { return !w.hidden }
func (w *testWindow) Notify(n Note) {
	w.notes = append(w.notes, n.Title+"："+n.Body)
	w.opens = append(w.opens, n.Open)
}
func (w *testWindow) Withdraw(id string)      { w.withdrawn = append(w.withdrawn, id) }
func (w *testWindow) ButtonsOverDark(on bool) { w.buttons = append(w.buttons, on) }
func (w *testWindow) SetTheme(*bool)          {}

// chatScenes 是整窗预览里开着对话的几个场景（TestPreviews 画）；聊天页自己的场景在 chatpage 的 TestPreviews。
var chatScenes = map[string]func(t *testing.T, f *chatFixture){
	"chat": func(t *testing.T, f *chatFixture) { f.click(t, "修登录页") },
	// 「连接」关着：设备页的开关关着
	"device-disconnected": func(t *testing.T, f *chatFixture) {
		_ = f.hub.SetConnected(f.id, false)
		f.app.device = f.id
		f.app.open(pageDevice)
	},
}

func (f *chatFixture) clickNamed(t *testing.T, name string, n int) {
	t.Helper()
	uitest.ClickNamed(t, f.tt, name, n)
}

// openChat 摆出侧栏预览的底子：多列一个会话，开着一个有历史的对话（录好的那份）。聊天页自己的预览摆的一轮典型对话在 chatpage 的 showTurn。
func (f *chatFixture) openChat(t *testing.T) {
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s2", Title: "看看日志", Cwd: "/srv/logs", Updated: at(1) - 3600*1000},
	}})
	f.click(t, "修登录页")
}

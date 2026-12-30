package ui

import (
	"errors"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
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
		{ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy", Updated: at(14)},
	}})
	tester.Refresh(f.tt)
	return f
}

func (f *chatFixture) link() *hubtest.ChatLink { return f.devices.Chat(f.id) }

// push 推一行 conv.state 的变化（fields 是 JSON 对象里的各项，不带大括号）。
func (f *chatFixture) push(fields string) {
	f.link().Push(`{"type":"conv.state","conv":"w1",` + fields + `}`)
	tester.Refresh(f.tt)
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
	a := newApp(h, run, post, &uitest.System{}, t.TempDir())
	t.Cleanup(a.Close)
	return a
}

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
func (w *testWindow) Withdraw(id string) { w.withdrawn = append(w.withdrawn, id) }
func (w *testWindow) NewWebView(mygo.WebViewOptions) (*mygo.WebView, error) {
	return nil, errors.ErrUnsupported
}
func (w *testWindow) ButtonsOverDark(on bool) { w.buttons = append(w.buttons, on) }
func (w *testWindow) SetTheme(*bool)          {}

func (f *chatFixture) clickNamed(t *testing.T, name string, n int) {
	t.Helper()
	uitest.ClickNamed(t, f.tt, name, n)
}

package ui

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
)

// chatShell 是聊天页（chatpage）要窗口外壳做的事（chatpage.Shell），都交给 App：导出的方法放在这里，App 自己的方法集不变。
type chatShell struct{ a *App }

func (s chatShell) OpenSession(x hostlink.Session) { s.a.openSession(x) }

func (s chatShell) NewChat() { s.a.newChat() }

func (s chatShell) SetConnected(id string, on bool) { s.a.setConnected(id, on) }

func (s chatShell) OpenDeviceSettings(id, tool string, permissions bool, cwd string) bool {
	return s.a.openChatDeviceSettings(id, tool, permissions, cwd)
}

func (s chatShell) Say(title, message string) { s.a.say(title, message) }

func (s chatShell) Window() chatpage.Window { return s.a.Window }

func (s chatShell) SidebarHidden() bool { return s.a.layout.hidden }

func (s chatShell) SidebarWidth() float32 { return s.a.layout.width }

func (s chatShell) ShowTasks(on bool) {
	if on {
		s.a.page = pageTasks
	} else {
		s.a.page = pageHome
	}
}

func (s chatShell) TasksShown() bool { return s.a.page == pageTasks }

// chatOpen：聊天页开着一个对话的窗格。
func chatOpen(p *chatpage.Page) bool {
	state, _ := p.State()
	return state != nil
}

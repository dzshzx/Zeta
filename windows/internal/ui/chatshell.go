package ui

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/egoist/mygo/ui"
)

type chatShell struct{ a *App }

func (s chatShell) OpenSession(x hostlink.Session) { s.a.openSession(x) }

func (s chatShell) NewChat() { s.a.newChat() }

func (s chatShell) SetConnected(id string, on bool) { s.a.setConnected(id, on) }

func (s chatShell) OpenDeviceSettings(id, tool string, permissions bool, cwd string) bool {
	return s.a.openChatDeviceSettings(id, tool, permissions, cwd)
}

func (s chatShell) Say(title, message string) { s.a.say(title, message) }

func (s chatShell) Window() chatpage.Window { return s.a.Window }

func (s chatShell) SidebarHidden() bool { return s.a.layout.sidebarHidden() }

func (s chatShell) ToggleSidebar() { s.a.toggleSidebar() }

func (s chatShell) Search() { s.a.focusSearch() }

func (s chatShell) SidebarWidth() float32 {
	return min(s.a.layout.width.Get(), max(sidebarMin, ui.Current().Size().Get().Width-dividerWidth-chatMin))
}

func (s chatShell) ShowTasks(on bool) {
	if on {
		s.a.leaveNarrowSidebar()
		s.a.page = pageTasks
	} else {
		s.a.page = pageHome
	}
}

func (s chatShell) TasksShown() bool { return s.a.page == pageTasks }

func chatOpen(p *chatpage.Page) bool {
	state, _ := p.State()
	return state != nil
}

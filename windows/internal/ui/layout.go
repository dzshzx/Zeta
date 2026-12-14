package ui

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 窗口的布局和快捷键（照 ChatGPT 的 Windows 客户端）：左边侧栏、右边当前页，中间的分隔线能拖，双击回到默认宽度；
// Ctrl+B 收起、展开侧栏。宽度和收没收起存在设置里（拖的时候先记在内存，关窗口时存，见 SaveLayout）。

// 侧栏能拖到的最窄、最宽。
const (
	sidebarMin = 220
	sidebarMax = 480
)

type layout struct {
	width  *ui.Signal[float32] // 分隔条和聊天布局共用侧栏宽度
	hidden bool                // 侧栏收起来了
	dirty  bool                // 拖过，还没存
	// searchOpen：侧栏搜索栏正展开为输入框；searchFocus：下一帧把焦点放进搜索框（Ctrl+K 或点击入口）。
	searchOpen  bool
	searchFocus bool
	searchInput ui.Element
}

func (a *App) loadLayout() {
	s := a.hub.Settings()
	a.layout = layout{width: ui.NewSignal(s.SidebarWidth()), hidden: s.SidebarHidden()}
	a.zoom = zoomLevel(s.Zoom())
}

// SaveLayout 存拖过的侧栏宽度（关窗口时调）。
func (a *App) SaveLayout() {
	if a.layout.dirty {
		a.hub.Settings().SetSidebarWidth(a.layout.width.Peek())
		a.layout.dirty = false
	}
}

// toggleSidebar 收起或展开侧栏，马上存；收起时退出多选，避免隐藏后的快捷键劫持聊天页。
func (a *App) toggleSidebar() {
	a.layout.hidden = !a.layout.hidden
	if a.layout.hidden {
		a.clearSelection()
	}
	a.hub.Settings().SetSidebarHidden(a.layout.hidden)
}

func (a *App) frame(main func()) {
	width := a.layout.width
	hidden := viewstate.Bind(func() bool { return a.layout.hidden && !a.inSettings() })
	ui.Split(width, func() { ui.Show(func() bool { return !hidden() }, a.sidebar) }, func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(main)
			ui.Show(hidden, func() {
				ui.Row().Style(style.Position(style.Absolute), style.Top(10), style.Left(10), style.Gap(2)).Children(func() {
					widget.IconButton(widget.IconSidebar, locales.LayoutShowSidebar()).OnClick(viewstate.Action(a.toggleSidebar))
					ui.Show(viewstate.Bind(func() bool { return a.hub.HostCount() > 0 }), func() {
						widget.IconButton(widget.IconNewChat, locales.LayoutNewChat()).OnClick(viewstate.Action(a.newChat))
					})
				})
			})
		})
	}).Limits(ui.SplitLimits{FirstMin: sidebarMin, FirstMax: sidebarMax}).Reset(settings.DefaultSidebarWidth).Collapsed(hidden).
		Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(func() {
		a.layout.dirty = true
	})
}

// shortcut 是窗口的一个快捷键：键、在设置「常规」里怎么写和做什么，按下时 run。needs 是什么时候才有：
// 0 一直有，needHosts 加过设备以后，needSession 开着一个会话时。
type shortcut struct {
	mods  ui.Modifiers
	key   ui.Key
	keys  string        // 设置里写的键，同一行管几个键时写在第一个上，别的空着
	label func() string // 按界面当前的语言取字；同一行管的别的键是 nil
	needs int
	run   func(a *App, s hostlink.Session)
}

const (
	needHosts = 1 + iota
	needSession
)

// shortcuts 是窗口的快捷键，键位照 ChatGPT Windows 客户端命令表里的默认键（安装包 app.asar 的 defaultKeybindings）；聊天页自己的（查找、停止）在 chatKeys。
var shortcuts = []shortcut{
	{ui.Cmd, ui.KeyN, "Ctrl+N / Ctrl+Shift+O", locales.CommonNewChat, 0, func(a *App, _ hostlink.Session) { a.newChat() }},
	{ui.Cmd | ui.Shift, ui.KeyO, "", nil, 0, func(a *App, _ hostlink.Session) { a.newChat() }},
	{ui.Cmd, ui.KeyK, "Ctrl+K", locales.ShortcutSearch, needHosts, func(a *App, _ hostlink.Session) { a.focusSearch() }},
	{ui.Cmd, ui.KeyComma, "Ctrl+,", locales.CommonSettings, 0, func(a *App, _ hostlink.Session) { a.open(pageSettings) }},
	{ui.Cmd, ui.KeyB, "Ctrl+B / Ctrl+Shift+S", locales.ShortcutToggleSidebar, 0, func(a *App, _ hostlink.Session) { a.toggleSidebar() }},
	{ui.Cmd | ui.Shift, ui.KeyS, "", nil, 0, func(a *App, _ hostlink.Session) { a.toggleSidebar() }},
	// ChatGPT 的上一个、下一个对话是 Ctrl+Alt+[ ] 和 Ctrl+Alt+← →，它的 Ctrl+Tab 切标签页；Zeta 没有标签页，Ctrl+Tab 也切对话
	{ui.Ctrl | ui.Alt, ui.KeyBracketRight, "Ctrl+Alt+] / Ctrl+Alt+→ / Ctrl+Tab", locales.ShortcutNextChat, needHosts, step(1)},
	{ui.Ctrl | ui.Alt, ui.KeyRight, "", nil, needHosts, step(1)},
	{ui.Ctrl, ui.KeyTab, "", nil, needHosts, step(1)},
	{ui.Ctrl | ui.Alt, ui.KeyBracketLeft, "Ctrl+Alt+[ / Ctrl+Alt+← / Ctrl+Shift+Tab", locales.ShortcutPreviousChat, needHosts, step(-1)},
	{ui.Ctrl | ui.Alt, ui.KeyLeft, "", nil, needHosts, step(-1)},
	{ui.Ctrl | ui.Shift, ui.KeyTab, "", nil, needHosts, step(-1)},
	{ui.Cmd, ui.Key1, "Ctrl+1 … 9", locales.ShortcutNthChat, needHosts, nth(0)},
	{ui.Cmd, ui.Key2, "", nil, needHosts, nth(1)},
	{ui.Cmd, ui.Key3, "", nil, needHosts, nth(2)},
	{ui.Cmd, ui.Key4, "", nil, needHosts, nth(3)},
	{ui.Cmd, ui.Key5, "", nil, needHosts, nth(4)},
	{ui.Cmd, ui.Key6, "", nil, needHosts, nth(5)},
	{ui.Cmd, ui.Key7, "", nil, needHosts, nth(6)},
	{ui.Cmd, ui.Key8, "", nil, needHosts, nth(7)},
	{ui.Cmd, ui.Key9, "", nil, needHosts, nth(8)},
	{ui.Ctrl | ui.Alt, ui.KeyA, "Ctrl+Alt+A", locales.ShortcutNextWaiting, needHosts, func(a *App, _ hostlink.Session) { a.nextWaiting() }},
	{ui.Ctrl | ui.Shift, ui.KeyA, "Ctrl+Shift+A", locales.ShortcutArchive, needSession, func(a *App, s hostlink.Session) { a.archive(s) }},
	{ui.Ctrl | ui.Alt, ui.KeyP, "Ctrl+Alt+P", locales.ShortcutPin, needSession, func(a *App, s hostlink.Session) { a.togglePin(s) }},
	{ui.Ctrl | ui.Alt, ui.KeyR, "Ctrl+Alt+R", locales.ShortcutRename, needSession, func(a *App, s hostlink.Session) { a.rename(s) }},
	// 缩放（zoom.go）：加号和等号是同一个键，按不按 Shift 都放大；小键盘的减号、0 也是这两个键，小键盘的加号 mygo 认不出
	{ui.Cmd, ui.KeyEqual, "Ctrl++", locales.ShortcutZoomIn, 0, func(a *App, _ hostlink.Session) { a.setZoom(zoomStep(a.zoom, 1)) }},
	{ui.Cmd | ui.Shift, ui.KeyEqual, "", nil, 0, func(a *App, _ hostlink.Session) { a.setZoom(zoomStep(a.zoom, 1)) }},
	{ui.Cmd, ui.KeyMinus, "Ctrl+-", locales.ShortcutZoomOut, 0, func(a *App, _ hostlink.Session) { a.setZoom(zoomStep(a.zoom, -1)) }},
	{ui.Cmd, ui.Key0, "Ctrl+0", locales.ShortcutZoomReset, 0, func(a *App, _ hostlink.Session) { a.setZoom(100) }},
}

func step(d int) func(a *App, _ hostlink.Session) {
	return func(a *App, _ hostlink.Session) { a.stepSession(d) }
}

func nth(i int) func(a *App, _ hostlink.Session) {
	return func(a *App, _ hostlink.Session) { a.openNth(i) }
}

// chatKeys 是只在焦点落在某处时才响的键（聊天页的在 chatpage 的 chat.go、find.go 里接，侧栏列表的在 sidebar.go），只列在设置「常规」里。
// 侧栏列表的 Ctrl+A 照 ChatGPT 客户端多选列表的 Mod+A（全选，焦点在输入框里时不管）。
var chatKeys = []struct {
	keys  string
	label func() string
}{
	{"Ctrl+F", locales.ShortcutFind},
	{"Enter / Shift+Enter", locales.ShortcutFindStep},
	{"Ctrl+A", locales.ShortcutSelectAll},
}

func (a *App) shortcuts() {
	a.selectionKeys()
	for _, sc := range shortcuts {
		ui.Shortcut(sc.mods, sc.key, func() {
			s := a.currentSession()
			if sc.needs == needHosts && a.hub.HostCount() == 0 || sc.needs == needSession && s.ID == "" {
				return
			}
			sc.run(a, s)
			viewstate.Refresh()
		})
	}
}

func (a *App) focusSearch() {
	a.leaveSettings()
	if a.layout.hidden {
		a.toggleSidebar()
	}
	a.layout.searchOpen = true
	a.layout.searchFocus = true
	if a.layout.searchInput.Valid() {
		a.layout.searchInput.Focus()
		a.layout.searchFocus = false
	}
}

func shortcutsSection() {
	widget.Group(locales.ShortcutsTitle(), "", func(l *widget.List) {
		for _, sc := range shortcuts {
			if sc.keys != "" {
				l.Row(widget.Row{Key: sc.keys, Title: sc.label(), Value: sc.keys})
			}
		}
		for _, k := range chatKeys {
			l.Row(widget.Row{Key: k.keys, Title: k.label(), Value: k.keys})
		}
	})
}

func (a *App) openSession(s hostlink.Session) {
	a.clearSelection()
	a.page = pageHome
	a.query = ""
	a.layout.searchOpen = false
	a.hub.SetQuery("")
	a.hub.OpenSession(s)
}

func (a *App) stepSession(step int) {
	list := a.visible()
	if len(list) == 0 {
		return
	}
	at := -1
	for i, s := range list {
		if a.showing(s) {
			at = i
		}
	}
	switch {
	case at < 0 && step > 0:
		at = 0
	case at < 0:
		at = len(list) - 1
	default:
		at = (at + step + len(list)) % len(list)
	}
	a.openSession(list[at])
}

func (a *App) openNth(i int) {
	if list := a.visible(); i < len(list) {
		a.openSession(list[i])
	}
}

func (a *App) nextWaiting() {
	list := a.visible()
	at := -1
	for i, s := range list {
		if a.showing(s) {
			at = i
		}
	}
	for n := 1; n <= len(list); n++ {
		s := list[(at+n+len(list))%len(list)]
		if !a.showing(s) && a.hub.Status(s, hub.Local{}).Activity == hub.Waiting {
			a.openSession(s)
			return
		}
	}
}

package ui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

type searchScope int

const (
	searchAll searchScope = iota
	searchChats
	searchActions
)

// 面板只借用中枢的全文检索。取消时恢复原页面、原侧栏过滤词和光标。
type searchPanel struct {
	scope           searchScope
	previous, query string
	back            func()
	focus           bool
	entries         []searchEntry
	cursor          string
	index           int
	list            ui.ListState
}

type searchEntry struct {
	key, section string
	session      *hostlink.Session
	action       searchAction
}

type searchAction struct {
	title, hint, keywords string
	icon                  *ui.SVG
	run                   func()
}

func (a *App) focusSearch() {
	l := &a.layout
	if l.panel == nil {
		var back func()
		if a.chatVisible() {
			back = a.chat.InputReturn()
		}
		l.panel = &searchPanel{previous: a.query, back: back, index: -1}
	}
	l.panel.focus = true
}

func (a *App) leaveSearchPanel(p *searchPanel) bool {
	if a.layout.panel != p {
		return false
	}
	a.layout.panel = nil
	a.query = p.previous
	return true
}

func (a *App) cancelPanel(p *searchPanel) {
	if !a.leaveSearchPanel(p) {
		return
	}
	a.hub.SetQuery(a.query)
	if p.back != nil {
		p.back()
	} else if a.layout.searchOpen {
		a.layout.searchFocus = true
	}
}

func (a *App) keepResults(p *searchPanel) {
	l := &a.layout
	l.panel = nil
	a.leaveSettings()
	a.clearSelection()
	if !l.narrow && l.hidden {
		a.toggleSidebar()
	}
	l.searchOpen, l.searchFocus = true, true
	if p.back != nil {
		l.searchReturn = p.back
	}
	l.searchCursor = p.cursor
	l.searchIndex = -1
}

func (a *App) runResult(p *searchPanel, e searchEntry) {
	if !a.leaveSearchPanel(p) {
		return
	}
	if e.session != nil {
		a.openSession(*e.session)
		return
	}
	a.hub.SetQuery(a.query)
	e.action.run()
}

func (a *App) newChatAction() searchAction {
	return searchAction{locales.CommonNewChat(), "Ctrl+N", "Ctrl+Shift+O", widget.IconNewChat, a.newChat}
}

func (a *App) searchActions() []searchAction {
	actions := []searchAction{a.newChatAction()}
	if chatOpen(a.chat) && !a.chat.SubpageOpen() {
		show := func(run func()) func() { return func() { a.open(pageHome); a.leaveNarrowSidebar(); run() } }
		actions = append(actions,
			searchAction{locales.ChatFindInThread(), "Ctrl+F", locales.ShortcutSearch(), widget.IconSearchText, show(a.chat.OpenFind)},
			searchAction{locales.SavedPromptsTitle(), "", "", widget.IconFavorites, show(a.chat.OpenPrompts)})
		if a.chat.HasOutline() {
			actions = append(actions, searchAction{locales.ChatQuestions(), "", "", widget.IconOutline, show(a.chat.OpenOutline)})
		}
	}
	return append(actions,
		searchAction{locales.TasksTitle(), "", "", widget.IconTimer, a.chat.OpenAllTasks},
		searchAction{locales.ShortcutToggleSidebar(), "Ctrl+B", "Ctrl+Shift+S", widget.IconSidebar, func() { a.leaveSettings(); a.toggleSidebar() }},
		searchAction{locales.SidebarManageDevices(), "", "", widget.IconServer, func() { a.open(pageSettings) }},
		searchAction{locales.CommonSettings(), "Ctrl+,", "", widget.IconSettings, func() { a.open(pageSettings) }})
}

// 空搜索的「全部」只取最近五条。时间相同时沿用置顶和普通分组中的顺序。
func recentSessions(g hub.Groups, short bool) []hostlink.Session {
	if !short {
		ss := slices.Concat(g.Pinned, g.Chats)
		slices.SortStableFunc(ss, func(x, y hostlink.Session) int { return cmp.Compare(y.Updated, x.Updated) })
		return ss
	}
	const limit = 5
	ss := make([]hostlink.Session, 0, limit)
	for _, group := range [][]hostlink.Session{g.Pinned, g.Chats} {
		for i := range group {
			at := len(ss)
			for at > 0 && ss[at-1].Updated < group[i].Updated {
				at--
			}
			if at < limit {
				ss = slices.Insert(ss[:min(len(ss), limit-1)], at, group[i])
			}
		}
	}
	return ss
}

func (a *App) panelEntries(p *searchPanel) []searchEntry {
	needle := strings.ToLower(strings.TrimSpace(p.query))
	var entries []searchEntry
	recent := p.scope == searchAll && needle == ""
	if recent {
		action := a.newChatAction()
		entries = append(entries, searchEntry{key: "action:" + action.title, action: action})
	}
	if p.scope != searchActions {
		section := locales.SearchChats()
		var results []hostlink.Session
		if needle == "" {
			section = locales.SearchRecent()
			results = recentSessions(a.hub.Groups(a.now(), a.currentSession()), recent)
		} else {
			results = a.hub.Results(a.currentSession(), a.now())
		}
		for i := range results {
			entries = append(entries, searchEntry{key: hub.Key(results[i]), section: section, session: &results[i]})
			section = ""
		}
	}
	if p.scope != searchChats && !recent {
		section := locales.SearchActions()
		for _, act := range a.searchActions() {
			if needle != "" && !strings.Contains(strings.ToLower(act.title+" "+act.hint+" "+act.keywords), needle) {
				continue
			}
			row := searchEntry{key: "action:" + act.title, section: section, action: act}
			entries = append(entries, row)
			section = ""
		}
	}
	return entries
}

func (a *App) syncPanel(p *searchPanel) {
	if p.query != a.query {
		p.query = a.query
		p.cursor = ""
	}
	q := p.query
	if p.scope == searchActions {
		q = ""
	}
	if q != a.hub.Query() {
		a.hub.SetQuery(q)
	}
	p.entries = a.panelEntries(p)
	// 正文命中和各台设备的更新会改变结果顺序。只在选中项换位时才跟着滚动。
	i := slices.IndexFunc(p.entries, func(e searchEntry) bool { return e.key == p.cursor })
	if len(p.entries) == 0 {
		p.cursor = ""
		p.index = -1
		return
	}
	if i < 0 {
		i = 0
	}
	p.choose(i)
}

// 同一帧内可以连续收到方向键和回车。立即同步下标和标识，重排时再按标识找回选中项。
func (p *searchPanel) choose(i int) {
	if i != p.index || p.cursor != p.entries[i].key {
		p.cursor = p.entries[i].key
		p.index = i
		p.list.ScrollIntoView(i)
	}
}

func (a *App) panelKey(p *searchPanel, key ui.TextKey) bool {
	if key.Mods != 0 || (key.Key != ui.KeyUp && key.Key != ui.KeyDown && key.Key != ui.KeyEnter) {
		return false
	}
	n := len(p.entries)
	if key.Text() != p.query || p.index < 0 || p.index >= n {
		return true
	}
	if key.Key == ui.KeyEnter {
		key.SetText(p.previous)
		a.runResult(p, p.entries[p.index])
	} else {
		step := 1
		if key.Key == ui.KeyUp {
			step = -1
		}
		p.choose((p.index + step + n) % n)
	}
	return true
}

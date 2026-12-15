package ui

import (
	"path"
	"strconv"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 设备和完整目录共同标识项目。目录末段只用来显示，两个设备上的同名目录互不影响。
type sidebarProjectKey struct {
	backend, dir string
}

type sidebarProjects struct {
	folded map[sidebarProjectKey]bool
}

func projectOf(s hostlink.Session) sidebarProjectKey {
	dir := s.Cwd
	if dir != "" {
		dir = path.Clean(dir)
	}
	return sidebarProjectKey{s.Backend, dir}
}

func (k sidebarProjectKey) rowKey() string {
	return "project:" + strconv.Itoa(len(k.backend)) + ":" + k.backend + k.dir
}

func (k sidebarProjectKey) title() string {
	if k.dir == "" {
		return locales.SidebarOtherChats()
	}
	return path.Base(k.dir)
}

type sidebarProject struct {
	key     sidebarProjectKey
	indices []int
}

// 使用组里最靠前的会话决定项目顺序。项目内保留原始排序，不改动跨设备共用的 Rank。
func groupProjects(chats []hostlink.Session) []sidebarProject {
	index := make(map[sidebarProjectKey]int)
	var projects []sidebarProject
	for i, s := range chats {
		key := projectOf(s)
		at, ok := index[key]
		if !ok {
			at = len(projects)
			index[key] = at
			projects = append(projects, sidebarProject{key: key})
		}
		projects[at].indices = append(projects[at].indices, i)
	}
	return projects
}

func (a *App) revealProject(s hostlink.Session) {
	delete(a.layout.projects.folded, projectOf(s))
}

func (a *App) projectSessions(chats []hostlink.Session) []hostlink.Session {
	visible := make([]hostlink.Session, 0, len(chats))
	for _, project := range groupProjects(chats) {
		if !a.layout.projects.folded[project.key] {
			for _, idx := range project.indices {
				visible = append(visible, chats[idx])
			}
		}
	}
	return visible
}

func (a *App) projectRows(chats []hostlink.Session, add addRow) {
	current := a.currentSession()
	for _, project := range groupProjects(chats) {
		key := project.key
		// 收起项目时仍能看到最需要处理的状态。
		var status hub.Status
		for _, idx := range project.indices {
			session := chats[idx]
			st := a.rowStatus(session, hub.IsSameSession(session, current))
			if st.Activity != hub.Quiet && (status.Activity == hub.Quiet || st.Activity < status.Activity) {
				status = st
			}
		}
		add(sideRow{key: key.rowKey(), project: key, status: status})
		if a.layout.projects.folded[key] {
			continue
		}
		for _, idx := range project.indices {
			s := chats[idx]
			add(sideRow{key: hub.Key(s), session: s, inProject: true})
		}
	}
}

var sidebarViewIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M2 5h16M5 10h10M8 15h4"/></svg>`))

func (a *App) sidebarFilterButton() {
	widget.MenuButton(func(t ui.Element) {
		widget.IconButtonOf(t, sidebarViewIcon, locales.SidebarViewOptions())
	}, func(m *widget.Menu) {
		prefs := a.hub.Settings()
		projects := prefs.GroupSessionsByProject()
		choice := func(label string, on bool) {
			m.Choice(label, on == projects).OnClick(viewstate.Action(func() {
				if err := prefs.SetGroupSessionsByProject(on); err != nil {
					a.say(locales.CommonSaveFailed(), err.Error())
				}
				a.clearSelection()
				a.clearSearch()
				a.ops.archived = false
				delete(a.layout.folded, hub.GroupChats)
				if s := a.currentSession(); s.ID != "" {
					a.revealProject(s)
				}
				if a.sideList != nil {
					a.sideList.ScrollTo(0, style.Start)
				}
			}))
		}
		choice(locales.SidebarProjectView(), true)
		choice(locales.SidebarChatView(), false)
	})
}

func (a *App) projectHeading(it sideRow) {
	key := it.project
	k := widget.Of()
	name := key.title()
	device := viewstate.Bind(func() string { return a.hub.Name(key.backend) })
	expanded := viewstate.Bind(func() bool { return !a.layout.projects.folded[key] })
	hint := func() string {
		s := device()
		if key.dir != "" {
			s += " · " + key.dir
		}
		if text := statusText(it.status); text != "" {
			s += "\n" + text
		}
		return s
	}
	b := ui.ButtonBase().Label(name).Description(hint).Tooltip(hint).Expanded(expanded).KeepFocus().
		Style(style.Margin(3, 7, 0, 7), style.Height(31), style.Padding(0, 9, 0, 8), style.Align(style.Center), style.Gap(8), style.Justify(style.Start))
	widget.Surface{Shape: widget.ShapeRow}.PaintSidebarInteractive(b)
	over := ui.NewSignal(false)
	b.OnHover(over.Set)
	b.OnClick(viewstate.Action(func() {
		ps := &a.layout.projects
		if ps.folded == nil {
			ps.folded = make(map[sidebarProjectKey]bool)
		}
		if ps.folded[key] {
			delete(ps.folded, key)
		} else {
			ps.folded[key] = true
		}
		a.clearSelection()
	}))
	b.Children(func() {
		ui.DynamicOn(func() *ui.SVG {
			if !expanded() {
				return widget.IconForward
			}
			if over.Get() || b.FocusVisible() {
				return widget.IconChevronDown
			}
			return widget.IconFolder
		}, func(icon *ui.SVG) {
			ui.Icon(icon).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(k.Secondary))
		})
		ui.Text(name).Style(style.FontSize(widget.SizeBodyM), style.Grow(1), style.MinWidth(0), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
		ui.Text(device).Style(style.FontSize(widget.SizeBodyS), style.MaxWidth(style.Percent(42)), style.MinWidth(0), style.Shrink(1), style.TextColor(k.Tertiary), style.SingleLine(true), style.Ellipsis("…")).TruncateMiddle()
		if it.status.Activity != hub.Quiet && it.status.Activity != hub.Idle {
			tone := widget.StatusSuccess
			if it.status.Activity == hub.Waiting {
				tone = widget.StatusWarning
			}
			widget.StatusDot(tone, widget.StatusDotMD)
		}
	})
}

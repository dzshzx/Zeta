package chatpage

import (
	"cmp"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	wsAgents       = "agents"
	wsAgent        = "agent"
	wsTasks        = "tasks"
	wsPlan         = "plan"
	wsFiles        = "files"
	wsReview       = "review"
	wsArtifacts    = "artifacts"
	wsDoc          = "doc"
	wsWeb          = "web"
	wsArchive      = "archive"
	wsFileActivity = "fileactivity"
	wsCompaction   = "compaction"
)

// 标签的身份与内容分开；同一个资源重新定位不重建页面，名单标签在自己的栈中打开详情。
type workspaceTab struct {
	kind, id, title, opener, path string
	preview                       bool
	stack                         []subpage
	files                         *workspaceFiles
	review                        *workspaceReview
}

func (t *workspaceTab) top() subpage {
	if t == nil || len(t.stack) == 0 {
		return subpage{}
	}
	return t.stack[len(t.stack)-1]
}

// transient 表示只存在于当前会话内存中的临时阅读标签（不落盘、不进撤销关闭栈、离线也可查看）。
func (t *workspaceTab) transient() bool {
	return t != nil && (t.kind == wsFileActivity || t.kind == wsCompaction)
}

func (a *Page) openTransientPage(p *chatPane, page subpage, tabID, kind, title, path string) {
	if a.usesPageStack(p) {
		p.pages.stack = append(p.pages.stack, page)
		return
	}
	if existing := p.ws.byID(tabID); existing != nil {
		existing.title = title
		existing.path = path
		existing.stack = []subpage{page}
		a.workspaceSelect(p, existing.id)
		return
	}
	t := &workspaceTab{
		kind:    kind,
		id:      tabID,
		title:   title,
		path:    path,
		preview: true,
		stack:   []subpage{page},
	}
	a.workspaceShow(p, t)
}

func (a *Page) transientToolbar(p *chatPane, inWorkspace bool, title string, left, right func()) {
	k := widget.Of()
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(6, 10), style.Gap(6), style.BorderWidth(0, 0, 1, 0), style.BorderColor(k.Divider), style.NoShrink(true)).Children(func() {
		if !inWorkspace {
			ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
			widget.FlatButton(widget.IconBack, locales.WidgetBack(), widget.FlatToolbar).OnClick(viewstate.Action(func() { a.back(p) }))
			if title != "" {
				ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			}
		}
		if left != nil {
			left()
		}
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

type workspace struct {
	tabs                 []*workspaceTab
	closed               []settings.WorkspaceTab
	cancelSave           func()
	active               string
	open, full, tabsMenu bool
	// 宽度按可用区域的比例记。自动收起不覆盖用户上次手动打开的状态。
	ratio, summarySize float32
	width, summary     *ui.Signal[float32]
	autoHidden, docked bool
	popup              *ui.Signal[bool]
	key                workspaceKey
	suspendSave        bool
	repo               workspaceRepo
}

func (w *workspace) dismissSummary() {
	if w.popup != nil {
		w.popup.Set(false)
	}
}

func (w *workspace) byID(id string) *workspaceTab {
	for _, t := range w.tabs {
		if t.id == id {
			return t
		}
	}
	return nil
}
func (w *workspace) current() *workspaceTab { return w.byID(w.active) }

func (a *Page) workspaceRoot(p *chatPane) string {
	if cwd := a.chatCwd(p); cwd != "" {
		return cwd
	}
	if host, ok := a.hub.Host(p.src.Backend); ok {
		return cmp.Or(host.DefaultCwd, host.Home)
	}
	return ""
}

func (a *Page) openWorkspace(p *chatPane, kind string) {
	if kind == wsAgents {
		if t := p.ws.byID(kind); t != nil {
			t.stack = nil
		}
	}
	a.workspaceShow(p, &workspaceTab{kind: kind, id: kind, title: workspaceTabTitle(kind)})
}

// workspaceShow 在发起页旁插入新标签。每个工作区只有一个临时预览，替换它时沿用原来的来源。
func (a *Page) workspaceShow(p *chatPane, t *workspaceTab) *workspaceTab {
	w := &p.ws
	if old := w.byID(t.id); old != nil {
		if !t.preview {
			old.preview = false
		}
		if old.kind == wsDoc && len(old.stack) == 0 && len(t.stack) > 0 {
			t.opener, t.preview = old.opener, old.preview
			w.tabs[slices.Index(w.tabs, old)] = t
		} else {
			t = old
		}
	} else {
		t.opener = w.active
		if t.kind == wsReview && t.review == nil {
			t.review = &workspaceReview{}
		}
		idx := -1
		if t.preview {
			idx = slices.IndexFunc(w.tabs, func(tab *workspaceTab) bool { return tab.preview })
		}
		if idx >= 0 {
			old := w.tabs[idx]
			t.opener = old.opener
			w.tabs[idx] = t
			a.releaseTab(old)
		} else {
			at := len(w.tabs)
			if active := w.current(); active != nil {
				at = slices.Index(w.tabs, active) + 1
			}
			w.tabs = slices.Insert(w.tabs, at, t)
		}
	}
	a.workspaceSelect(p, t.id)
	return t
}

func (a *Page) workspaceSelect(p *chatPane, id string) {
	w := &p.ws
	t := w.byID(id)
	if t == nil {
		return
	}
	w.dismissSummary()
	w.open, w.active, w.autoHidden = true, t.id, false
	w.tabsMenu = false
	a.workspaceLoad(p, t)
	a.workspaceSave(p)
}

func (a *Page) workspaceAgent(p *chatPane, id string, independent bool) {
	if id == "" {
		return
	}
	kind, key := wsAgents, wsAgents
	if independent {
		kind, key = wsAgent, wsAgent+":"+id
	}
	t := p.ws.byID(key)
	if t == nil {
		t = &workspaceTab{id: key, kind: kind, title: locales.SubagentTitle()}
	}
	if independent {
		if r, ok := p.crews.agents.byID(id); ok {
			t.title = r.name
		}
	}
	if v := t.top().agent; v == nil || v.toolUseID != id {
		t.stack = []subpage{{agent: a.newSubagentView(p, id)}}
	}
	a.workspaceShow(p, t)
}

func (a *Page) workspaceLoad(p *chatPane, t *workspaceTab) {
	// 只打开选中的文件；恢复会话时不应一次下载所有预览。
	if t != nil && t.kind == wsDoc && len(t.stack) == 0 && t.path != "" {
		a.workspaceFile(p, t.path, 0, false)
		return
	}
	a.syncAgentWatch(p)
}

func (a *Page) workspaceBack(p *chatPane) {
	t := p.ws.current()
	if t == nil || len(t.stack) == 0 {
		a.workspaceToggle(p)
		return
	}
	if t.kind == wsAgents || t.kind == wsTasks {
		t.stack = t.stack[:len(t.stack)-1]
		a.syncAgentWatch(p)
		a.workspaceSave(p)
		return
	}
	if len(t.stack) > 1 {
		top := t.stack[len(t.stack)-1]
		if top.web != nil {
			top.web.close()
		}
		t.stack = t.stack[:len(t.stack)-1]
		a.workspaceSave(p)
		return
	}
	a.workspaceClose(p, t.id)
}

func (a *Page) releaseTab(t *workspaceTab) {
	if t.review != nil {
		t.review.close()
	}
	for _, s := range t.stack {
		if s.web != nil {
			s.web.close()
		}
		if s.agent != nil && s.agent.list != nil {
			s.agent.list.CancelThinkingTranslations()
		}
	}
}

func (a *Page) workspaceClose(p *chatPane, id string) {
	w := &p.ws
	t := w.byID(id)
	if t == nil {
		return
	}
	foreground := w.visible() && w.active == id
	if foreground {
		w.dismissSummary()
	}
	idx := slices.Index(w.tabs, t)
	w.tabs = slices.Delete(w.tabs, idx, idx+1)
	if !t.preview && !t.transient() {
		// 撤销关闭只留路由，不持有旧网页、文件正文或订阅。
		w.closed = append(w.closed, workspaceRoute(t))
		if len(w.closed) > 12 {
			w.closed = slices.Delete(w.closed, 0, 1)
		}
	}
	a.releaseTab(t)
	for _, other := range w.tabs {
		if other.opener == id {
			other.opener = t.opener
		}
	}
	if w.active == id {
		w.active = ""
		if len(w.tabs) > 0 {
			next := w.byID(t.opener)
			if next == nil {
				next = w.tabs[min(idx, len(w.tabs)-1)]
			}
			if foreground {
				a.workspaceSelect(p, next.id)
				return
			}
			// 文件探测回包也会移除占位页。已收起时只更新下一次打开要显示的标签。
			w.active = next.id
		} else {
			w.open, w.full, w.tabsMenu, w.autoHidden = false, false, false, false
			if foreground {
				p.focusInput()
			}
		}
	}
	a.syncAgentWatch(p)
	a.workspaceSave(p)
}

func (a *Page) workspaceRestore(p *chatPane) {
	w := &p.ws
	if len(w.closed) == 0 {
		return
	}
	i := len(w.closed) - 1
	t := a.workspaceFromRoute(p, w.closed[i])
	w.closed = slices.Delete(w.closed, i, i+1)
	a.workspaceShow(p, t)
}

func (a *Page) workspaceMove(p *chatPane, id string, delta int) {
	w := &p.ws
	t := w.byID(id)
	if t == nil {
		return
	}
	from := slices.Index(w.tabs, t)
	to := max(0, min(len(w.tabs)-1, from+delta))
	if to == from {
		return
	}
	w.tabs = slices.Insert(slices.Delete(w.tabs, from, from+1), to, t)
	a.workspaceSave(p)
}

func (a *Page) workspaceKeep(p *chatPane, id string) {
	if t := p.ws.byID(id); t != nil && t.preview {
		t.preview = false
		a.workspaceSave(p)
	}
}

func (a *Page) workspaceToggle(p *chatPane) {
	w := &p.ws
	w.dismissSummary()
	w.open, w.autoHidden = !w.visible(), false
	if !w.open {
		w.tabsMenu = false
		p.focusInput()
	}
	if w.open {
		a.workspaceLoad(p, w.current())
	} else {
		a.syncAgentWatch(p)
	}
	a.workspaceSave(p)
}

func (a *Page) workspaceExpand(p *chatPane) {
	w := &p.ws
	w.full = !w.full
	w.dismissSummary()
	w.open, w.autoHidden = true, false
	a.workspaceLoad(p, w.current())
	a.workspaceSave(p)
}

func (a *Page) workspaceNavigation(p *chatPane) {
	t := p.ws.current()
	if t != nil && t.kind == wsReview && p.ws.visible() {
		a.workspaceReviewNavigation(p, t)
		return
	}
	if p.ws.visible() {
		a.workspaceFileNavigation(p, t)
		return
	}
	a.openWorkspace(p, wsFiles)
}

func (a *Page) workspaceBody(p *chatPane, t *workspaceTab) {
	if t == nil {
		a.workspaceEmpty(p)
		return
	}
	if v := t.top().agent; v != nil {
		a.subagentPage(p, v, true)
		return
	}
	switch t.kind {
	case wsAgents:
		a.workspaceAgentsBody(p, t)
	case wsTasks:
		a.workspaceTasksBody(p)
	case wsPlan:
		a.workspacePlanBody(p)
	case wsReview:
		a.workspaceReviewBody(p, t)
	case wsFiles:
		a.workspaceFilesBody(p, t)
	case wsDoc, wsWeb, wsArchive, wsArtifacts:
		a.workspaceFileBody(p, t)
	case wsFileActivity:
		a.fileActivityPage(p, t.top().fileActivity, true)
	case wsCompaction:
		a.compactionPage(p, t.top().compaction, true)
	default:
		widget.PageMessage(locales.WsMissing(), "", "", nil)
	}
}

func (a *Page) workspaceTasksBody(p *chatPane) {
	c := ui.Current()
	widget.ScrollPage().Children(func() {
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			ui.DynamicOn(viewstate.Changes(), func(uint64) {
				if a.chatTasksBody(p, a.chatTitle(p)) {
					ui.OnCleanup(c.After(time.Second, viewstate.Refresh))
				}
			})
		})
	})
}

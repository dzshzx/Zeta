package chatpage

import (
	"path"

	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

type workspaceKey struct{ backend, tool, session string }

func workspaceRoute(t *workspaceTab) settings.WorkspaceTab {
	r := settings.WorkspaceTab{Kind: t.kind, ID: t.id, Path: t.path, Opener: t.opener, Preview: t.preview}
	if v := t.top().agent; v != nil {
		r.AgentID = v.toolUseID
	}
	if v := t.review; v != nil {
		r.Scope, r.Base, r.Commit = v.scope, v.base, v.commit
	}
	return r
}

func (a *Page) workspaceFromRoute(p *chatPane, r settings.WorkspaceTab) *workspaceTab {
	t := &workspaceTab{id: r.ID, kind: r.Kind, title: workspaceTabTitle(r.Kind), path: r.Path, opener: r.Opener}
	switch r.Kind {
	case wsDoc, wsWeb:
		t.title = path.Base(r.Path)
		t.kind = wsDoc
	case wsAgent, wsAgents:
		if r.AgentID != "" {
			t.stack = []subpage{{agent: a.newSubagentView(p, r.AgentID)}}
			if row, ok := p.crews.agents.byID(r.AgentID); ok && r.Kind == wsAgent {
				t.title = row.name
			}
		}
	case wsReview:
		t.review = &workspaceReview{scope: r.Scope, base: r.Base, commit: r.Commit}
	}
	return t
}

func (a *Page) workspaceSave(p *chatPane) {
	w := &p.ws
	k := w.key
	if w.restoring || k.session == "" || p != a.pane || a.hub == nil {
		return
	}
	state := settings.Workspace{Open: w.open, Collapsed: !w.open, Full: w.full, Width: w.ratio, SummaryWidth: w.summarySize, Active: w.active, Pinned: w.pinned, SummaryTouched: p.inspectorTouched, SummaryHidden: !p.inspectorOpen}
	for _, t := range w.tabs {
		if !t.preview {
			state.Tabs = append(state.Tabs, workspaceRoute(t))
		} else if w.active == t.id {
			state.Active = t.opener
		}
	}
	if err := a.hub.Settings().SetWorkspace(k.backend, k.tool, k.session, state); err != nil {
		a.toast = locales.WsSaveError()
	}
}

func (a *Page) disposeWorkspace(p *chatPane) {
	w := &p.ws
	if w.cancelSave != nil {
		w.cancelSave()
		// 快速切换不能吞掉最后一次拖动，删除会话时也不能重建已经清掉的设置。
		if _, ok := a.hub.Session(w.key.backend, w.key.session); ok {
			a.workspaceSave(p)
		}
	}
	w.open = false
	a.syncWorkspaceWatch(p)
	for _, t := range w.tabs {
		a.releaseTab(t)
	}
	// 令所有迟到的文件查询、网页回调和变更请求失效。
	*w = workspace{width: w.width, summary: w.summary}
}

// 在会话已有正式编号、加载历史完成后还原。第一次发送才得到编号时，先保留新对话里打开的内容。
func (a *Page) syncWorkspace(p *chatPane) {
	if p.src.Opening || loadingHistory(p) {
		return
	}
	w := &p.ws
	k := workspaceKey{p.src.Backend, p.tool(), p.readingKey().session}
	if k.session == "" || k == w.key {
		return
	}
	if w.key.session != "" {
		a.disposeWorkspace(p)
		if w.width != nil {
			w.width.Set(w.percentage())
		}
		if w.summary != nil {
			w.summary.Set(w.summaryWidth())
		}
		p.inspectorOpen, p.inspectorTouched = false, false
	}
	w.key = k
	if len(w.tabs) > 0 || w.open || p.inspectorTouched {
		a.workspaceSave(p)
		return
	}
	s, ok := a.hub.Settings().Workspace(k.backend, k.tool, k.session)
	if !ok {
		return
	}
	w.restoring = true
	defer func() { w.restoring = false }()
	w.pinned, w.ratio, w.full, w.summarySize = s.Pinned, s.Width, s.Full, s.SummaryWidth
	if w.summary != nil {
		w.summary.Set(w.summaryWidth())
	}
	p.inspectorTouched = s.SummaryTouched
	if p.inspectorTouched {
		p.inspectorOpen = !s.SummaryHidden
	}
	if w.width != nil {
		w.width.Set(w.percentage())
	}
	for _, r := range s.Tabs {
		w.tabs = append(w.tabs, a.workspaceFromRoute(p, r))
	}
	w.active = s.Active
	w.open = s.Open && !s.Collapsed && len(w.tabs) > 0
	if w.open {
		a.workspaceLoad(p, w.current())
	}
}

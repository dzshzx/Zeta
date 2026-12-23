package chatpage

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// 文件、聊天链接和变更暂存的都是主机路径。同一文件在同一对话内只有一个标签，
// 定位到其他行时复用已加载的正文。主机实际文件类型要等 files.stat 返回后才知道。
func (a *Page) workspaceFile(p *chatPane, file string, line int, preview bool) {
	a.workspaceFileRange(p, file, line, line, preview)
}

func (a *Page) workspaceFileRange(p *chatPane, file string, startLine, endLine int, preview bool) {
	if p == nil || p.src == nil || a.hub == nil || file == "" {
		return
	}
	file = a.resolveWorkspacePath(p, file)
	if file == "" {
		return
	}
	tab, fresh := a.showWorkspaceFileRange(p, file, safeSaveFileName(file), preview, startLine, endLine)
	if fresh {
		a.probeFile(p, tab, file, startLine, endLine)
	}
}

func (a *Page) resolveWorkspacePath(p *chatPane, file string) string {
	if file == "~" || strings.HasPrefix(file, "~/") {
		if x, ok := a.hub.Host(p.src.Backend); ok {
			if abs, ok := hub.NormalizeCwd(file, x.Home); ok {
				file = abs
			}
		}
	} else if !path.IsAbs(file) {
		root := a.workspaceRoot(p)
		if root == "" {
			a.toast = locales.WsFileNoRoot()
			return ""
		}
		file = path.Join(root, file)
	}
	return path.Clean(file)
}

func (a *Page) showWorkspaceFile(p *chatPane, file, name string, preview bool, line int) (*workspaceTab, bool) {
	return a.showWorkspaceFileRange(p, file, name, preview, line, line)
}

func (a *Page) showWorkspaceFileRange(p *chatPane, file, name string, preview bool, startLine, endLine int) (*workspaceTab, bool) {
	id := wsDoc + ":" + file
	if file == "" {
		id = wsDoc + ":artifact:" + name
	}
	tab := p.ws.byID(id)
	if tab == nil && file == "" {
		for _, candidate := range p.ws.tabs {
			if d := candidate.top().doc; d != nil && !d.byFile && d.name == name {
				tab = candidate
				break
			}
		}
	}
	// 旧产物列表可能只报文件名，读正文才得到绝对路径。之后从聊天打开同一文件也复用原标签。
	if tab == nil && file != "" {
		for _, candidate := range p.ws.tabs {
			if (candidate.kind == wsDoc || candidate.kind == wsWeb || candidate.kind == wsArchive) && candidate.path == file {
				tab = candidate
				break
			}
		}
	}
	if tab != nil && len(tab.stack) > 0 {
		id = tab.id
		if !preview && tab.preview {
			a.workspaceKeep(p, id)
		}
		a.workspaceSelect(p, id)
		if startLine > 0 {
			page := tab.stack[0]
			if page.doc != nil {
				page.doc.code.jump(startLine, endLine)
			}
			if page.web != nil && page.web.kind == previewKindHTML {
				page.web.mode = 1
				page.web.code.jump(startLine, endLine)
			}
		}
		return tab, false
	}
	d := &artifactDoc{byFile: true, path: file, name: name, md: a.newDocRenderer(p), backend: p.src.Backend}
	d.code.setTarget(startLine, endLine)
	t := &workspaceTab{kind: wsDoc, id: id, path: file, title: name, preview: preview, stack: []subpage{{doc: d}}}
	return a.workspaceShow(p, t), true
}

func (p *chatPane) subpageTab(page subpage) *workspaceTab {
	if p == nil {
		return nil
	}
	for _, t := range p.ws.tabs {
		if slices.Contains(t.stack, page) {
			return t
		}
	}
	return nil
}

func paneHasSubpage(p *chatPane, page subpage) bool {
	if p == nil {
		return false
	}
	return p.subpageTab(page) != nil || slices.Contains(p.pages.stack, page)
}

func (a *Page) fileSubpageBody(p *chatPane, top func() subpage) {
	type state struct {
		page                   subpage
		doc                    *coreapi.ArtifactContent
		listing                *coreapi.ArchiveListing
		failed, webErr         error
		sess                   *previewSession
		wrapped, busy, loading bool
		dark                   bool
		rawSize                int
		mode, line, endLine    int
	}
	ui.DynamicOn(viewstate.Bind(func() state {
		s := state{page: top(), wrapped: a.wrapLines(), dark: widget.Of().Dark}
		if d := s.page.doc; d != nil {
			s.doc, s.failed, s.busy, s.mode, s.line, s.endLine = d.content, d.failed, d.saving, d.mode, d.code.line, d.code.endLine
		}
		if w := s.page.web; w != nil {
			s.sess, s.failed, s.webErr, s.busy, s.loading, s.rawSize, s.mode, s.line, s.endLine =
				w.sess, w.failed, w.webErr, w.busy, w.loading, len(w.raw), w.mode, w.code.line, w.code.endLine
		}
		if ar := s.page.archive; ar != nil {
			s.listing, s.failed, s.busy, s.loading = ar.listing, ar.failed, ar.busy, ar.loading
		}
		return s
	}), func(s state) {
		switch {
		case s.page.doc != nil:
			a.artifactDocPage(p, s.page.doc)
		case s.page.web != nil:
			a.webPreviewPage(p, s.page.web)
		case s.page.archive != nil:
			a.archivePreviewPage(p, s.page.archive)
		default:
			widget.PageMessage(locales.WsMissing(), "", "", nil)
		}
	})
}

func (a *Page) workspaceFileBody(p *chatPane, t *workspaceTab) {
	if t.kind == wsArtifacts {
		a.artifactsBody(p)
		return
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		a.fileSubpageBody(p, t.top)
	})
}

// 只有进入正文交互才固定预览。点返回或定位文件时仍可在原位置预览下一份文件。
func (a *Page) fileContent(p *chatPane, t *workspaceTab, body func()) {
	if t == nil {
		body()
		return
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).OnPressInside(func() {
		if t.preview && p.ws.current() == t {
			a.workspaceKeep(p, t.id)
			viewstate.Refresh()
		}
	}).Children(body)
}

func toolbarDivider() {
	ui.Box().Style(style.Width(1), style.Height(16), style.Margin(0, 2), style.Background(widget.Of().Divider), style.NoShrink(true))
}

func (a *Page) fileToolbar(p *chatPane, t *workspaceTab, subtitle string, actions func()) {
	k := widget.Of()
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(6, 10), style.Gap(6), style.Wrap(true), style.BorderWidth(0, 0, 1, 0), style.BorderColor(k.Divider), style.NoShrink(true)).Children(func() {
		widget.FlatButton(widget.IconBack, locales.WidgetBack(), widget.FlatToolbar).OnClick(viewstate.Action(func() { a.workspaceBack(p) }))
		if t.path != "" {
			widget.FlatButton(widget.IconFolder, locales.WsFileReveal(), widget.FlatToolbar).OnClick(viewstate.Action(func() { a.workspaceFileNavigation(p, t) }))
		}
		ui.DynamicOn(viewstate.Bind(func() bool { return t.preview }), func(preview bool) {
			if preview {
				widget.FlatButton(widget.IconPin, locales.WsFileKeep(), widget.FlatToolbar).OnClick(viewstate.Action(func() { a.workspaceKeep(p, t.id) }))
			}
		})
		if subtitle != "" {
			widget.Footnote(subtitle).Style(style.SingleLine(true))
		}
		ui.Spacer()
		hasRefresh := false
		if d := t.top().doc; d != nil && d.content != nil && d.path != "" {
			hasRefresh = true
			widget.FlatButton(widget.IconRefresh, locales.CommonRefresh(), widget.FlatToolbar).Disabled(d.saving).OnClick(viewstate.Action(func() { a.loadArtifactDoc(p, d) }))
		} else if w := t.top().web; w != nil && !w.loading && w.path != "" {
			hasRefresh = true
			widget.FlatButton(widget.IconRefresh, locales.CommonRefresh(), widget.FlatToolbar).Disabled(w.busy).OnClick(viewstate.Action(func() { a.loadWebPreview(p, w) }))
		} else if ar := t.top().archive; ar != nil && !ar.loading && ar.path != "" {
			hasRefresh = true
			widget.FlatButton(widget.IconRefresh, locales.CommonRefresh(), widget.FlatToolbar).Disabled(ar.busy).OnClick(viewstate.Action(func() { a.loadArchivePreview(p, ar) }))
		}
		if hasRefresh && actions != nil {
			toolbarDivider()
		}
		if actions != nil {
			actions()
		}
	})
}

// 原生只读编辑器按视口排源码，复用同一个 State 保留折叠、选择和滚动位置。
type workspaceCode struct {
	state   *editor.State
	line    int
	endLine int
	hlDark  bool
	hlSet   bool
}

func (v *workspaceCode) setTarget(startLine, endLine int) {
	if startLine <= 0 {
		v.line, v.endLine = 0, 0
		return
	}
	if endLine < startLine {
		endLine = startLine
	}
	v.line, v.endLine = startLine, endLine
}

func (v *workspaceCode) applyHighlight(k *widget.Colors) {
	if v.state == nil {
		return
	}
	count := v.state.Buffer.LineCount()
	v.hlDark, v.hlSet = k.Dark, true
	if v.line <= 0 || v.line > count {
		if len(v.state.LineBackgrounds) > 0 {
			v.state.LineBackgrounds = nil
			v.state.Refresh()
		}
		return
	}
	start := v.line
	end := min(max(v.endLine, start), count)
	v.state.LineBackgrounds = []editor.LineBackground{{First: start - 1, Last: end - 1, Color: k.LineHighlight}}
	v.state.Refresh()
}

func (v *workspaceCode) jump(startLine, endLine int) {
	v.setTarget(startLine, endLine)
	v.hlSet = false
	if v.state == nil {
		return
	}
	v.applyHighlight(widget.For(v.hlDark))
	if v.line > 0 && v.line <= v.state.Buffer.LineCount() {
		v.state.GoTo(editor.Pos{Line: v.line - 1})
	}
}

func (v *workspaceCode) view(name, src string, wrap bool, footer string) {
	k := widget.Of()
	fresh := v.state == nil
	if fresh {
		buf := editor.NewBuffer(src)
		buf.SetLanguage(editor.LanguageFor(name))
		v.state = &editor.State{Buffer: buf, Font: editor.Font{Family: widget.Mono}, Label: cmp.Or(name, locales.WsFilePreview()), ReadOnly: true, NoScrollPastEnd: true, GutterDigits: 2}
	}
	st := v.state
	st.SoftWrap = wrap
	st.Theme = widget.EditorTheme(k.Window)
	if fresh || !v.hlSet || v.hlDark != k.Dark {
		v.applyHighlight(k)
	}
	editor.View(st).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
	if fresh && v.line > 0 && v.line <= st.Buffer.LineCount() {
		st.GoTo(editor.Pos{Line: v.line - 1})
	}
	if v.line > 0 {
		count := st.Buffer.LineCount()
		if v.line > count {
			footer = locales.WsFileLineMissing(v.line)
		} else if end := min(max(v.endLine, v.line), count); end > v.line {
			ui.Text(locales.WsFileLineRange(v.line, end)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(5, 14))
		} else {
			ui.Text(func() string { return locales.WsFileLine(st.CursorPos().Line + 1) }).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(5, 14))
		}
	}
	if footer != "" {
		widget.Footnote(footer).Style(style.Padding(6, 14))
	}
}

// dropFileTab 关掉先占的文件标签，返回它关掉前是不是正在看的那个。
func (a *Page) dropFileTab(p *chatPane, t *workspaceTab) bool {
	active := p == a.pane && p.ws.current() == t && p.ws.visible()
	t.preview = true
	a.workspaceClose(p, t.id)
	return active
}

// 只有仍在前台的请求可以弹出下载确认框。后台标签读到二进制时不打断当前工作。
func (a *Page) binaryDocument(p *chatPane, d *artifactDoc, size int64) {
	if t := p.subpageTab(subpage{doc: d}); t != nil {
		if !a.dropFileTab(p, t) {
			return
		}
	} else if !popArtifactDoc(p, d) {
		return
	}
	a.openDownloadConfirm(p, d.name, d.path, "", size, 0)
}

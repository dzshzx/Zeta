package chatpage

import (
	"cmp"
	"path"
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
	if p == nil || p.src == nil || a.hub == nil || file == "" {
		return
	}
	file = a.resolveWorkspacePath(p, file)
	if file == "" {
		return
	}
	tab, fresh := a.showWorkspaceFile(p, file, remoteBaseName(file), preview, line)
	if fresh {
		a.probeFile(p, tab, file, line)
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
			if (candidate.kind == wsDoc || candidate.kind == wsWeb) && candidate.path == file {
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
		if line > 0 {
			page := tab.stack[0]
			if page.doc != nil {
				page.doc.code.jump(line)
			}
			if page.web != nil && page.web.kind == previewKindHTML {
				page.web.mode = 1
				page.web.code.jump(line)
			}
		}
		return tab, false
	}
	d := &artifactDoc{byFile: true, path: file, name: name, md: a.newDocRenderer(p), backend: p.src.Backend}
	d.code.line = line
	t := &workspaceTab{kind: wsDoc, id: id, path: file, title: name, preview: preview, stack: []subpage{{doc: d}}}
	return a.workspaceShow(p, t), true
}

func (p *chatPane) fileTab(d *artifactDoc, w *webPreview) *workspaceTab {
	for _, t := range p.ws.tabs {
		if len(t.stack) == 0 {
			continue
		}
		s := t.stack[0]
		if d != nil && s.doc == d || w != nil && s.web == w {
			return t
		}
	}
	return nil
}

func (a *Page) workspaceFileBody(p *chatPane, t *workspaceTab) {
	if t.kind == wsArtifacts {
		a.artifactsBody(p)
		return
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		type state struct {
			page                         subpage
			doc                          *coreapi.ArtifactContent
			failed, webErr               error
			sess                         *previewSession
			wrapped, busy, loading, dark bool
			mode, line                   int
		}
		ui.DynamicOn(viewstate.Bind(func() state {
			s := state{wrapped: a.wrapLines(), dark: widget.Of().Dark}
			if len(t.stack) == 0 {
				return s
			}
			s.page = t.stack[0]
			if d := s.page.doc; d != nil {
				s.doc, s.failed, s.busy, s.line = d.content, d.failed, d.saving, d.code.line
			}
			if w := s.page.web; w != nil {
				s.sess, s.failed, s.webErr, s.busy, s.loading, s.mode, s.line = w.sess, w.failed, w.webErr, w.busy, w.loading, w.mode, w.code.line
			}
			return s
		}), func(s state) {
			switch {
			case s.page.doc != nil:
				a.artifactDocPage(p, s.page.doc)
			case s.page.web != nil:
				a.webPreviewPage(p, s.page.web)
			default:
				widget.PageMessage(locales.WsMissing(), "", "", nil)
			}
		})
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

func (a *Page) fileToolbar(p *chatPane, t *workspaceTab, subtitle string, actions func()) {
	k := widget.Of()
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(6, 10), style.Gap(6), style.Wrap(true), style.BorderWidth(0, 0, 1, 0), style.BorderColor(k.Divider), style.NoShrink(true)).Children(func() {
		widget.FlatButton(widget.IconBack, locales.WidgetBack(), widget.ControlSM, widget.FlatIconMD).OnClick(viewstate.Action(func() { a.workspaceBack(p) }))
		if t.path != "" {
			widget.FlatButton(widget.IconFolder, locales.WsFileReveal(), widget.ControlSM, widget.FlatIconMD).OnClick(viewstate.Action(func() { a.workspaceFileNavigation(p, t) }))
		}
		ui.DynamicOn(viewstate.Bind(func() bool { return t.preview }), func(preview bool) {
			if preview {
				widget.FlatButton(widget.IconPin, locales.WsFileKeep(), widget.ControlSM, widget.FlatIconMD).OnClick(viewstate.Action(func() { a.workspaceKeep(p, t.id) }))
			}
		})
		if subtitle != "" {
			widget.Footnote(subtitle).Style(style.SingleLine(true))
		}
		ui.Spacer()
		if d := t.top().doc; d != nil && d.content != nil {
			widget.FlatButton(widget.IconRefresh, locales.CommonRefresh(), widget.ControlSM, widget.FlatIconMD).Disabled(d.saving).OnClick(viewstate.Action(func() { a.loadArtifactDoc(p, d) }))
		} else if w := t.top().web; w != nil && !w.loading {
			widget.FlatButton(widget.IconRefresh, locales.CommonRefresh(), widget.ControlSM, widget.FlatIconMD).Disabled(w.busy).OnClick(viewstate.Action(func() { a.loadWebPreview(p, w) }))
		}
		if actions != nil {
			actions()
		}
	})
}

// 原生只读编辑器按视口排源码，复用同一个 State 保留折叠、选择和滚动位置。
type workspaceCode struct {
	state *editor.State
	line  int
}

func (v *workspaceCode) jump(line int) {
	v.line = line
	if v.state != nil && line > 0 && line <= v.state.Buffer.LineCount() {
		v.state.GoTo(editor.Pos{Line: line - 1})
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
	editor.View(st).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
	if fresh {
		v.jump(v.line)
	}
	if v.line > 0 {
		if v.line > st.Buffer.LineCount() {
			footer = locales.WsFileLineMissing(v.line)
		} else {
			ui.Text(func() string { return locales.WsFileLine(st.CursorPos().Line + 1) }).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(5, 14))
		}
	}
	if footer != "" {
		widget.Footnote(footer).Style(style.Padding(6, 14))
	}
}

// 只有仍在前台的请求可以弹出下载确认框。后台标签读到二进制时不打断当前工作。
func (a *Page) binaryDocument(p *chatPane, d *artifactDoc, size int64) {
	if t := p.fileTab(d, nil); t != nil {
		active := p == a.pane && p.ws.current() == t && p.ws.visible()
		t.preview = true
		a.workspaceClose(p, t.id)
		if !active {
			return
		}
	} else if !popArtifactDoc(p, d) {
		return
	}
	a.openDownloadConfirm(p, d.name, d.path, size, false)
}

package chatpage

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const workspaceFileRowHeight = 30

func workspacePathLabel(text string, ink style.Color) ui.Element {
	return widget.RowLabel(text, widget.SizeBodyS, ink).TruncateMiddle()
}

// 每个目录只在首次展开时读取。刷新或换工作目录时整体更换缓存，迟到的应答仍指向旧目录。
type workspaceFiles struct {
	conv                        *chat.Conversation
	root, cwd, selected, reveal string
	dirs                        map[string]*workspaceDir
	scroll                      *ui.ScrollState
	cursor                      *ui.Signal[string]
	revision                    int
	list                        *ui.ListElement[workspaceFileRow, string]
}

type workspaceDir struct {
	open, loading bool
	problem       string
	content       coreapi.Listing
}

type workspaceFileRow struct {
	file, name                  string
	depth                       int
	folder, open, notice, retry bool
}

func (a *Page) workspaceFilesBody(p *chatPane, t *workspaceTab) {
	type source struct {
		cwd  string
		conv *chat.Conversation
	}
	ui.DynamicOn(viewstate.Bind(func() source { return source{a.workspaceRoot(p), p.src.Conv} }), func(src source) {
		cwd := src.cwd
		if t.files == nil || t.files.cwd != cwd || t.files.conv != src.conv {
			a.newWorkspaceFiles(p, t, cwd)
		}
		f := t.files
		ui.DynamicOn(viewstate.Bind(func() int { return f.revision }), func(int) {
			k := widget.Of()
			ui.Row().Style(style.Width(style.Fill), style.Padding(6, 10, 6, 14), style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
				if f.root != cwd && cwd != "" {
					widget.FlatButton(widget.IconBack, locales.ChatCwdTitle(), widget.FlatPanel).OnClick(viewstate.Action(func() { a.resetWorkspaceFiles(p, t, cwd) }))
				}
				workspacePathLabel(f.root, k.Text).Style(style.FontWeight(widget.WeightItemTitle)).Tooltip(f.root).ContextMenu(func(m *ui.Menu) { chatview.CopyFilePathItem(m, f.root) })
				widget.FlatButton(widget.IconCollapse, locales.WsFileCollapse(), widget.FlatPanel).OnClick(viewstate.Action(func() {
					for dir, d := range f.dirs {
						d.open = dir == f.root
					}
					f.reveal = ""
					f.scroll = ui.NewScrollState()
					f.revision++
				}))
				widget.FlatButton(widget.IconRefresh, locales.CommonRefresh(), widget.FlatPanel).OnClick(viewstate.Action(func() { a.resetWorkspaceFiles(p, t, f.root) }))
			})
			if f.root == "" {
				widget.PageMessage(locales.WsFileNoRoot(), "", "", nil)
				return
			}
			// 只为可见行构建原生控件。展开并加载目录时保留原来的首行及其滚动偏移。
			rows := f.rows()
			activate := func(row workspaceFileRow) {
				f.cursor.Set(row.file)
				if row.retry {
					a.loadWorkspaceDir(p, t, row.file)
				} else if row.folder {
					f.reveal = ""
					if d := f.dirs[row.file]; d != nil {
						d.open = !d.open
						f.revision++
					} else {
						a.loadWorkspaceDir(p, t, row.file)
					}
				} else if !row.notice {
					f.selected = row.file
					f.revision++
					a.workspaceFile(p, row.file, 0, true)
				}
			}
			list := ui.List(rows, func(r workspaceFileRow) string {
				if r.notice {
					return r.file + "\x00"
				}
				return r.file
			}, func(r workspaceFileRow, _ ui.ListRow) {
				a.workspaceTreeRow(p, t, r, activate)
			}).RowHeight(workspaceFileRowHeight).RowLabel(func(r workspaceFileRow) string { return r.name }).Label(locales.WsFileTree()).Style(widget.ScrollBounds(), style.Grow(1), style.Padding(4, 6, 16, 6))
			list.Select(f.cursor).SelectionColor(k.Chip).OnActivate(func(row workspaceFileRow) {
				activate(row)
				viewstate.Refresh()
			})
			list.TrackScroll(f.scroll)
			f.list = list
			ui.OnCleanup(func() {
				if f.list == list {
					f.list = nil
				}
			})
			if f.reveal != "" {
				if i := slices.IndexFunc(rows, func(r workspaceFileRow) bool { return !r.notice && r.file == f.reveal }); i >= 0 {
					list.ScrollTo(i, style.Center)
					f.reveal = ""
				}
			}
		})
	})
}

func (a *Page) newWorkspaceFiles(p *chatPane, t *workspaceTab, root string) {
	if t.files == nil {
		t.files = &workspaceFiles{}
	}
	a.resetWorkspaceFiles(p, t, root)
}

func (a *Page) resetWorkspaceFiles(p *chatPane, t *workspaceTab, root string) {
	f := t.files
	*f = workspaceFiles{cwd: a.workspaceRoot(p), conv: p.src.Conv, root: root, dirs: make(map[string]*workspaceDir), scroll: ui.NewScrollState(), cursor: ui.NewSignal(""), revision: f.revision + 1}
	if root != "" {
		a.loadWorkspaceDir(p, t, root)
	}
}

func (a *Page) loadWorkspaceDir(p *chatPane, t *workspaceTab, dir string) {
	f := t.files
	d := &workspaceDir{open: true, loading: true}
	f.dirs[dir] = d
	f.revision++
	files := a.hub.FileClient(p.src.Backend)
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
		defer cancel()
		listing, err := files.ListDir(ctx, dir)
		return func() {
			if p.ws.byID(t.id) != t || t.files != f || f.dirs[dir] != d {
				return
			}
			d.loading = false
			f.revision++
			if err != nil {
				d.problem = fileReplyErrorText(dir, err, true)
				return
			}
			d.content = listing
			if f.reveal != "" {
				a.expandWorkspacePath(p, t)
			}
		}
	})
}

func (f *workspaceFiles) rows() []workspaceFileRow {
	var rows []workspaceFileRow
	var visit func(string, int)
	visit = func(dir string, depth int) {
		d := f.dirs[dir]
		if d == nil || !d.open {
			return
		}
		for _, item := range d.content.Entries {
			if item.Name == "" || item.Name == "." || item.Name == ".." || strings.Contains(item.Name, "/") {
				continue
			}
			file := path.Join(dir, item.Name)
			child := f.dirs[file]
			open := item.Dir && child != nil && child.open
			rows = append(rows, workspaceFileRow{file: file, name: item.Name, depth: depth, folder: item.Dir, open: open})
			if open {
				visit(file, depth+1)
			}
		}
		notice := ""
		switch {
		case d.loading:
			notice = locales.CommonLoading()
		case d.problem != "":
			notice = d.problem
		case d.content.Truncated:
			notice = locales.WsFileMore(d.content.Total)
		case len(d.content.Entries) == 0:
			notice = locales.WsFileEmpty()
		}
		if notice != "" {
			rows = append(rows, workspaceFileRow{file: dir, name: notice, depth: depth, notice: true, retry: d.problem != ""})
		}
	}
	visit(f.root, 0)
	return rows
}

type fileTreeRowSpec struct {
	name, tooltip string
	indent        int
	rightPad      float32
	folder, open  bool
	notice, retry bool
	meta          string
	onClick       func()
	contextMenu   func(*ui.Menu)
}

func fileTreeRow(spec fileTreeRowSpec) {
	k := widget.Of()
	var row ui.Element
	if spec.notice && !spec.retry {
		row = ui.Row()
	} else {
		row = ui.ButtonBase().Label(spec.name).FocusRingOffset(-2)
		widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(row)
		if spec.onClick != nil {
			row.OnClick(viewstate.Action(spec.onClick))
		}
	}
	if spec.tooltip != "" {
		row.Tooltip(spec.tooltip)
	}
	if spec.contextMenu != nil {
		row.ContextMenu(spec.contextMenu)
	}
	row.Style(style.Width(style.Fill), style.Height(workspaceFileRowHeight), style.Align(style.Center), style.Gap(6), style.Padding(0, spec.rightPad, 0, float32(6+spec.indent))).Children(func() {
		if spec.folder {
			chevron := widget.IconForward
			if spec.open {
				chevron = widget.IconChevronDown
			}
			ui.Icon(chevron).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(k.Secondary))
		} else {
			ui.Box().Style(style.Width(12), style.NoShrink(true))
		}
		ink := k.Text
		if spec.notice {
			ink = k.Secondary
			if spec.retry {
				ui.Icon(widget.IconRefresh).Style(style.Width(14), style.Height(14), style.TextColor(k.Secondary), style.NoShrink(true))
			}
		} else {
			icon := chatview.FileIcon(spec.name)
			if spec.folder {
				icon = widget.IconFolder
			}
			ui.Icon(icon).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(k.Secondary))
		}
		workspacePathLabel(spec.name, ink)
		if spec.retry {
			ui.Text(locales.CommonRetry()).Style(style.FontSize(widget.SizeBodyXS), style.NoShrink(true), style.TextColor(k.PrimaryText))
		} else if spec.meta != "" {
			widget.NumericMeta(spec.meta, k.Tertiary)
		}
	})
}

func (a *Page) workspaceTreeRow(p *chatPane, t *workspaceTab, r workspaceFileRow, activate func(workspaceFileRow)) {
	tooltip := r.name
	var menu func(*ui.Menu)
	if !r.notice {
		tooltip = r.file
		menu = func(m *ui.Menu) {
			if !r.folder {
				m.Item(locales.WsFileTab()).OnClick(viewstate.Action(func() { t.files.selected = r.file; t.files.revision++; a.workspaceFile(p, r.file, 0, false) }))
				m.Separator()
			}
			if r.folder {
				chatview.CopyFilePathItem(m, r.file)
			} else {
				chatview.CopyFilePathAndNameItems(m, r.file)
			}
		}
	}
	indent := min(r.depth, 9) * 14
	if t.kind == wsReview {
		indent = min(r.depth, 4) * 10
	}
	fileTreeRow(fileTreeRowSpec{
		name:        r.name,
		tooltip:     tooltip,
		indent:      indent,
		rightPad:    6,
		folder:      r.folder,
		open:        r.open,
		notice:      r.notice,
		retry:       r.retry,
		onClick:     func() { activate(r) },
		contextMenu: menu,
	})
}

func (a *Page) workspaceFileNavigation(p *chatPane, t *workspaceTab) {
	if t != nil && t.kind == wsFiles {
		if f := t.files; f != nil {
			if doc := p.ws.byID(wsDoc + ":" + f.selected); doc != nil {
				a.workspaceSelect(p, doc.id)
				return
			}
			if f.list != nil {
				f.list.Focus()
			}
		}
		return
	}
	file := ""
	if t != nil {
		file = t.path
	}
	a.openWorkspace(p, wsFiles)
	tree := p.ws.current()
	if tree == nil || tree.kind != wsFiles || file == "" {
		return
	}
	cwd := a.workspaceRoot(p)
	if tree.files == nil || tree.files.cwd != cwd || tree.files.conv != p.src.Conv {
		a.newWorkspaceFiles(p, tree, cwd)
	}
	f := tree.files
	inside := func(root string) bool {
		return root != "" && strings.HasPrefix(file, strings.TrimSuffix(root, "/")+"/")
	}
	if !inside(f.root) {
		if !inside(cwd) {
			a.toast = locales.WsFileOutside()
			return
		}
		a.resetWorkspaceFiles(p, tree, cwd)
	}
	f.selected, f.reveal = file, file
	f.cursor.Set(file)
	f.revision++
	a.expandWorkspacePath(p, tree)
}

// 定位只展开路径经过的目录。每次得到父目录列表后才读取下一层，避免误读已更换的工作目录。
func (a *Page) expandWorkspacePath(p *chatPane, t *workspaceTab) {
	f := t.files
	dir := f.root
	parts := strings.Split(strings.TrimPrefix(f.reveal, strings.TrimSuffix(dir, "/")+"/"), "/")
	for _, name := range parts[:len(parts)-1] {
		d := f.dirs[dir]
		if d == nil || d.loading || d.problem != "" {
			return
		}
		if !slices.ContainsFunc(d.content.Entries, func(e coreapi.DirEntry) bool { return e.Name == name && e.Dir }) {
			f.reveal = ""
			return
		}
		dir = path.Join(dir, name)
		child := f.dirs[dir]
		if child == nil {
			a.loadWorkspaceDir(p, t, dir)
			return
		}
		child.open = true
	}
}

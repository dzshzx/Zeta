package chatpage

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// archivePreview 是压缩包目录树预览子页的状态。
type archivePreview struct {
	name    string
	path    string
	size    int64
	backend string

	loading bool
	busy    bool
	failed  error
	round   uint64

	listing  *coreapi.ArchiveListing
	tree     *archiveNode
	openDirs map[string]bool
	scroll   *ui.ScrollState
	cursor   *ui.Signal[string]
	revision int
}

type archiveNode struct {
	name     string
	fullPath string
	dir      bool
	entry    coreapi.ArchiveEntry
	children []*archiveNode
	byName   map[string]*archiveNode
}

type archiveRow struct {
	path, name string
	depth      int
	folder     bool
	open       bool
	entry      coreapi.ArchiveEntry
}

func buildArchiveTree(entries []coreapi.ArchiveEntry) *archiveNode {
	root := &archiveNode{dir: true, byName: map[string]*archiveNode{}}
	ensureDir := func(parts []string) *archiveNode {
		cur := root
		var acc strings.Builder
		for _, part := range parts {
			if part == "" || part == "." {
				continue
			}
			if acc.Len() > 0 {
				acc.WriteByte('/')
			}
			acc.WriteString(part)
			child := cur.byName[part]
			if child == nil {
				child = &archiveNode{name: part, fullPath: acc.String(), dir: true, byName: map[string]*archiveNode{}}
				cur.byName[part] = child
				cur.children = append(cur.children, child)
			} else {
				child.dir = true
				if child.byName == nil {
					child.byName = map[string]*archiveNode{}
				}
			}
			cur = child
		}
		return cur
	}

	for _, e := range entries {
		clean := strings.Trim(strings.ReplaceAll(e.Path, "\\", "/"), "/")
		if clean == "" || clean == "." {
			continue
		}
		parts := strings.Split(clean, "/")
		if e.Dir {
			n := ensureDir(parts)
			n.entry = e
			continue
		}
		parent := ensureDir(parts[:len(parts)-1])
		name := parts[len(parts)-1]
		if existing := parent.byName[name]; existing != nil {
			existing.entry = e
			continue
		}
		leaf := &archiveNode{name: name, fullPath: clean, dir: false, entry: e}
		parent.byName[name] = leaf
		parent.children = append(parent.children, leaf)
	}

	var sortNode func(*archiveNode)
	sortNode = func(n *archiveNode) {
		slices.SortFunc(n.children, func(a, b *archiveNode) int {
			if a.dir != b.dir {
				if a.dir {
					return -1
				}
				return 1
			}
			return cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
		})
		for _, ch := range n.children {
			if ch.dir {
				sortNode(ch)
			}
		}
	}
	sortNode(root)
	return root
}

func (ar *archivePreview) rows() []archiveRow {
	if ar.tree == nil {
		return nil
	}
	var out []archiveRow
	var visit func(n *archiveNode, depth int)
	visit = func(n *archiveNode, depth int) {
		for _, ch := range n.children {
			open := ch.dir && ar.openDirs[ch.fullPath]
			out = append(out, archiveRow{
				path:   ch.fullPath,
				name:   ch.name,
				depth:  depth,
				folder: ch.dir,
				open:   open,
				entry:  ch.entry,
			})
			if open {
				visit(ch, depth+1)
			}
		}
	}
	visit(ar.tree, 0)
	return out
}

func (a *Page) openArchivePreview(p *chatPane, tab *workspaceTab, name, remotePath string, size int64) {
	if p == nil || p.src == nil || remotePath == "" {
		return
	}
	if name == "" {
		name = safeSaveFileName(remotePath)
	}
	ar := &archivePreview{
		name:     name,
		path:     remotePath,
		size:     size,
		backend:  p.src.Backend,
		loading:  true,
		openDirs: map[string]bool{},
		scroll:   ui.NewScrollState(),
		cursor:   ui.NewSignal(""),
	}
	if tab != nil {
		tab.kind, tab.title, tab.path = wsArchive, name, remotePath
		tab.stack = []subpage{{archive: ar}}
	} else {
		p.pages.stack = append(p.pages.stack, subpage{archive: ar})
	}
	a.loadArchivePreview(p, ar)
}

func (a *Page) loadArchivePreview(p *chatPane, ar *archivePreview) {
	if p == nil || ar == nil || a.hub == nil {
		return
	}
	ar.round++
	round := ar.round
	ar.loading = true
	ar.failed = nil
	ar.listing = nil
	ar.tree = nil

	backend := ar.backend
	if backend == "" && p.src != nil {
		backend = p.src.Backend
		ar.backend = backend
	}
	files := a.hub.FileClient(backend)
	remotePath := ar.path

	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
		listing, err := files.ListArchive(ctx, remotePath)
		cancel()
		var tree *archiveNode
		if err == nil {
			tree = buildArchiveTree(listing.Entries)
		}
		return func() {
			if ar.round != round || !paneHasSubpage(p, subpage{archive: ar}) {
				return
			}
			ar.loading = false
			if err != nil {
				ar.failed = err
				return
			}
			ar.listing = &listing
			ar.tree = tree
			clear(ar.openDirs)
			// 如果顶层只有一个根目录，默认展开便于直接浏览。
			if len(ar.tree.children) == 1 && ar.tree.children[0].dir {
				ar.openDirs[ar.tree.children[0].fullPath] = true
			}
			ar.revision++
		}
	})
}

func (a *Page) archivePreviewPage(p *chatPane, ar *archivePreview) {
	tab := p.subpageTab(subpage{archive: ar})
	subtitle := ""
	if ar.listing != nil {
		subtitle = locales.PreviewArchiveEntries(ar.listing.Total)
		if ar.size > 0 {
			subtitle = attach.FormatBytes(ar.size) + " · " + subtitle
		}
	} else if ar.size > 0 {
		subtitle = attach.FormatBytes(ar.size)
	}

	right := func() {
		if ar.path != "" {
			widget.IconButton(widget.IconFile, locales.ChatCopyFilePath()).Tooltip(ar.path).
				OnClick(func() { chatview.CopyFilePath(ar.path) })
			widget.IconButton(widget.IconDownload, locales.PreviewArchiveDownloadAll()).Disabled(ar.busy).
				OnClick(viewstate.Action(func() { a.downloadRemoteFile(p, ar.name, ar.path) }))
		}
	}

	if tab != nil {
		a.fileToolbar(p, tab, subtitle, right)
	} else {
		ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
		widget.WideHeaderSubtitle(ar.name, subtitle, func() { a.back(p) }, right)
	}

	a.fileContent(p, tab, func() {
		switch {
		case ar.failed != nil:
			ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				widget.PageMessage(fileReplyErrorText(ar.path, ar.failed, true), "", locales.CommonRetry(), func() {
					a.loadArchivePreview(p, ar)
				})
			})
		case ar.loading:
			ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				widget.LoadingCenter("")
			})
		case ar.listing == nil || len(ar.listing.Entries) == 0:
			ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				widget.PageMessage(locales.PreviewArchiveEmpty(), "", "", nil)
			})
		default:
			ui.DynamicOn(viewstate.Bind(func() int { return ar.revision }), func(int) {
				k := widget.Of()
				rows := ar.rows()
				activate := func(r archiveRow) {
					ar.cursor.Set(r.path)
					if r.folder {
						ar.openDirs[r.path] = !ar.openDirs[r.path]
						ar.revision++
						return
					}
					a.openArchiveEntry(p, tab, ar, r.entry)
				}
				list := ui.List(rows, func(r archiveRow) string { return r.path }, func(r archiveRow, _ ui.ListRow) {
					a.archiveTreeRow(p, ar, r, activate)
				}).RowHeight(workspaceFileRowHeight).RowLabel(func(r archiveRow) string { return r.name }).
					Label(ar.name).Style(widget.ScrollBounds(), style.Grow(1), style.Padding(4, 6, 16, 6))
				list.Select(ar.cursor).SelectionColor(k.Chip).OnActivate(func(r archiveRow) {
					activate(r)
					viewstate.Refresh()
				})
				list.TrackScroll(ar.scroll)
				if ar.listing.Truncated {
					note := locales.PreviewArchivePartial(len(ar.listing.Entries))
					if ar.listing.Total > len(ar.listing.Entries) {
						note = locales.PreviewArchiveTruncated(len(ar.listing.Entries), ar.listing.Total)
					}
					widget.Footnote(note).Style(style.Padding(6, 14), style.NoShrink(true))
				}
			})
		}
	})
}

func (a *Page) archiveTreeRow(p *chatPane, ar *archivePreview, r archiveRow, activate func(archiveRow)) {
	var menu func(*ui.Menu)
	if !r.folder {
		menu = func(m *ui.Menu) {
			m.Item(locales.PreviewArchiveSaveEntry()).OnClick(viewstate.Action(func() {
				a.downloadArchiveEntryFile(p, ar.backend, ar.path, r.entry.Path, r.name, r.entry.Size)
			}))
			m.Separator()
			chatview.CopyFilePathAndNameItems(m, r.path)
		}
	}
	var meta string
	if !r.folder && r.entry.Size >= 0 {
		meta = attach.FormatBytes(r.entry.Size)
	}
	fileTreeRow(fileTreeRowSpec{
		name:        r.name,
		tooltip:     r.path,
		indent:      min(r.depth, 9) * 14,
		rightPad:    10,
		folder:      r.folder,
		open:        r.open,
		meta:        meta,
		onClick:     func() { activate(r) },
		contextMenu: menu,
	})
}

func (a *Page) openArchiveEntry(p *chatPane, tab *workspaceTab, ar *archivePreview, entry coreapi.ArchiveEntry) {
	if p == nil || ar == nil || a.hub == nil || entry.Dir || entry.Path == "" || ar.busy {
		return
	}
	name := safeSaveFileName(entry.Path)
	kind := entry.Kind
	if kind == "" {
		kind, _ = sessionproto.ClassifyFile(name, nil)
	}
	limit := hub.MaxPreviewFileBytes
	if kind == coreapi.ArtifactMarkdown || kind == coreapi.ArtifactText || kind == coreapi.ArtifactCSV {
		limit = textPreviewBytes
	}
	if entry.Size > limit {
		a.openArchiveEntryDownloadConfirm(p, ar, entry, name, limit)
		return
	}
	if kind == coreapi.ArtifactBinary || kind == coreapi.ArtifactArchive {
		a.openArchiveEntryDownloadConfirm(p, ar, entry, name, 0)
		return
	}

	files := a.hub.FileClient(ar.backend)
	dark := widget.Of().Dark
	ar.busy = true
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
		data, err := files.ReadArchiveEntry(ctx, ar.path, entry.Path, limit)
		cancel()
		var im items.Image
		var table *csvTable
		var html []byte
		if err == nil {
			if kind == coreapi.ArtifactHTML {
				html = []byte(sessionproto.WrapHTMLFragment(string(data), dark))
			} else if kind == coreapi.ArtifactImage || kind == coreapi.ArtifactSVG {
				im = inlineImageItem(previewContentKey(ar.path+"#"+entry.Path, data), name, data)
			} else if kind == coreapi.ArtifactCSV && utf8.Valid(data) {
				table = parseCSVTable(name, string(data))
			}
		}
		return func() {
			ar.busy = false
			// 读的时候用户可能已经切走或返回：只在还看着这个压缩包时弹出来
			if !a.archiveShown(p, tab, ar) {
				return
			}
			if errors.Is(err, hostlink.ErrTooLarge) {
				a.openArchiveEntryDownloadConfirm(p, ar, entry, name, limit)
				return
			}
			if err != nil {
				a.toast = fileReplyErrorText(entry.Path, err, true)
				return
			}
			if kind == coreapi.ArtifactImage || kind == coreapi.ArtifactSVG {
				a.openImages(p.list, []items.Image{im}, 0)
				return
			}
			if kind == coreapi.ArtifactHTML || kind == coreapi.ArtifactPDF || kind == coreapi.ArtifactAudio || kind == coreapi.ArtifactVideo {
				a.openInMemoryWebPreview(p, tab, ar.backend, kind, name, data, html)
				return
			}
			if !utf8.Valid(data) {
				a.openArchiveEntryDownloadConfirm(p, ar, entry, name, 0)
				return
			}
			c := coreapi.ArtifactContent{
				Name:      name,
				Kind:      kind,
				Size:      entry.Size,
				Truncated: entry.Size > int64(len(data)),
				Content:   string(data),
			}
			d := &artifactDoc{
				name:    name,
				kind:    kind,
				backend: ar.backend,
				byFile:  true,
				content: &c,
				table:   table,
				md:      a.newDocRenderer(p),

				inArchive: true,
			}
			if tab != nil {
				tab.stack = append(tab.stack, subpage{doc: d})
			} else {
				p.pages.stack = append(p.pages.stack, subpage{doc: d})
			}
		}
	})
}

func (a *Page) archiveShown(p *chatPane, tab *workspaceTab, ar *archivePreview) bool {
	if p != a.pane {
		return false
	}
	if tab != nil {
		return p.ws.visible() && p.ws.current() == tab && tab.top().archive == ar
	}
	n := len(p.pages.stack)
	return n > 0 && p.pages.stack[n-1].archive == ar
}

func (a *Page) openArchiveEntryDownloadConfirm(p *chatPane, ar *archivePreview, entry coreapi.ArchiveEntry, name string, limit int64) {
	p.prepareModal()
	p.dialog.openDownload(&downloadConfirm{
		name:        name,
		path:        ar.path + " :: " + entry.Path,
		mime:        entry.Mime,
		size:        entry.Size,
		limit:       limit,
		archivePath: ar.path,
		entryPath:   entry.Path,
	})
}

// openInMemoryWebPreview 预览已读进内存的压缩包条目；html 是 HTML 条目包好外壳后的正文，其余种类为空。
func (a *Page) openInMemoryWebPreview(p *chatPane, tab *workspaceTab, backend, fileKind, name string, data, html []byte) {
	if p == nil {
		return
	}
	if backend == "" && p.src != nil {
		backend = p.src.Backend
	}
	kind := previewKindForArtifact(fileKind)
	wp := &webPreview{kind: kind, name: name, size: int64(len(data)), backend: backend, raw: data}
	doc := previewDocument{kind: kind, fileName: name, data: data, dark: widget.Of().Dark}
	if kind == previewKindHTML {
		wp.source = string(data)
		doc.data = html
	}
	wp.sess, wp.webErr = a.startPreview(doc, wp.allowExt, func(loadErr error) {
		a.post(func() {
			if paneHasSubpage(p, subpage{web: wp}) {
				wp.webErr = loadErr
			}
		})
	})
	if tab != nil {
		tab.stack = append(tab.stack, subpage{web: wp})
	} else {
		p.pages.stack = append(p.pages.stack, subpage{web: wp})
	}
}

func archiveEntryDownloadLimit(size int64) int64 {
	return max(size, maxMediaPreviewBytes)
}

func (a *Page) downloadArchiveEntryFile(p *chatPane, backend, archivePath, entryPath, name string, size int64) {
	if archivePath == "" || entryPath == "" {
		return
	}
	a.downloadToLocal(p, backend, name, entryPath, "dl:"+archivePath+"#"+entryPath, func(ctx context.Context, files hub.FileClient, localPath string, progress func(int64)) error {
		_, err := files.DownloadArchiveEntryTo(ctx, archivePath, entryPath, localPath, archiveEntryDownloadLimit(size), progress)
		return err
	})
}

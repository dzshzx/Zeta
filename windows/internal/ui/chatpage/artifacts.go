package chatpage

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 对话产物（Antigravity 对话写进会话目录的文件）：从对话菜单或工作区的标签菜单打开。
// 页面不分组、不列图标行，直接露出内容：图片是一格格按比例的大图，点开用聊天里看大图的那一页；Markdown 和文字各是一张带正文开头的卡片，
// 点开是另一页；认不出的文件缩成末尾的一排小标签。

// artifactDoc 是点开的一份文档产物：name 是文件名，content 是读到的正文，读不到时 failed 是原因，两样都还没有就是在读。
// 纯文字和带定位的 Markdown 使用只读编辑器，普通 Markdown 按文档预览。
type artifactDoc struct {
	name     string
	path     string
	kind     string
	backend  string
	byFile   bool
	content  *coreapi.ArtifactContent
	code     workspaceCode
	scroll   *ui.ScrollState
	failed   error
	round    uint64
	md       *chatview.Document
	copiedAt time.Time
	saving   bool
}

func (a *Page) openArtifact(p *chatPane, art coreapi.ArtifactInfo) {
	if p == nil || p.src == nil || p.src.Conv == nil {
		return
	}
	web := (art.Kind == coreapi.ArtifactHTML || art.Kind == coreapi.ArtifactPDF) && art.Path != ""
	if web && art.Size > hub.MaxPreviewFileBytes {
		a.openDownloadConfirm(p, art.Name, art.Path, art.Size, true)
		return
	}
	var tab *workspaceTab
	if !a.usesPageStack(p) {
		var fresh bool
		tab, fresh = a.showWorkspaceFile(p, art.Path, art.Name, false, 0)
		if !fresh {
			return
		}
	}
	if web {
		a.openWebPreview(p, tab, art.Kind, art.Name, art.Path, art.Size, 0)
		return
	}
	var d *artifactDoc
	if tab != nil {
		d = tab.stack[0].doc
	} else {
		d = &artifactDoc{name: art.Name, path: art.Path, backend: p.src.Backend, md: a.newDocRenderer(p)}
		p.pages.stack = append(p.pages.stack, subpage{doc: d})
	}
	d.kind, d.byFile = art.Kind, false
	a.loadArtifactDoc(p, d)
}

func (a *Page) loadArtifactDoc(p *chatPane, d *artifactDoc) {
	if p == nil || d == nil {
		return
	}
	d.round++
	round := d.round
	d.failed = nil
	d.content = nil
	d.code.state = nil

	if d.byFile {
		if a.hub == nil {
			return
		}
		backend := d.backend
		if backend == "" && p.src != nil {
			backend = p.src.Backend
			d.backend = backend
		}
		files := a.hub.FileClient(backend)
		remotePath := d.path
		kind := d.kind
		a.run(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			got, err := files.ReadText(ctx, remotePath, 512<<10)
			cancel()
			a.post(func() {
				if d.round != round || !paneHasArtifactDoc(p, d) {
					return
				}
				if err != nil {
					d.failed = err
					return
				}
				if got.Binary {
					a.binaryDocument(p, d, got.Size)
					return
				}
				docKind := kind
				if docKind == "" {
					docKind = coreapi.ArtifactText
				}
				c := coreapi.ArtifactContent{
					Kind:      docKind,
					Path:      remotePath,
					Size:      got.Size,
					Truncated: got.Truncated,
					Content:   got.Text,
				}
				d.content = &c
			})
		})
		return
	}

	if p.src == nil || p.src.Conv == nil {
		return
	}
	conv := p.src.Conv
	name := d.name
	a.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		got, err := conv.ReadArtifact(ctx, name)
		cancel()
		a.post(func() {
			if d.round != round || !paneHasArtifactDoc(p, d) {
				return
			}
			if err != nil {
				d.failed = err
				return
			}
			d.content = &got
			if d.path == "" {
				d.path = got.Path
			}
			if tab := p.fileTab(d, nil); tab != nil && tab.path == "" && d.path != "" {
				a.resolveArtifactTab(p, tab, d.path)
			}
		})
	})
}

// 只有名称的产物拿到路径后，标签和所有指向它的返回路径改用正式标识。
func (a *Page) resolveArtifactTab(p *chatPane, t *workspaceTab, file string) {
	w := &p.ws
	old, id := t.id, wsDoc+":"+file
	if existing := w.byID(id); existing != nil && existing != t {
		// 同路径的文件可能已从文件树打开。保留它的阅读位置，尚未加载时直接沿用产物正文。
		if len(existing.stack) == 0 {
			existing.stack = t.stack
		}
		existing.preview = existing.preview && t.preview
		i := slices.Index(w.tabs, t)
		w.tabs = slices.Delete(w.tabs, i, i+1)
	} else {
		t.id, t.path = id, file
	}
	if w.active == old {
		w.active = id
	}
	for _, other := range w.tabs {
		if other.opener == old {
			other.opener = id
			if other.id == id {
				other.opener = ""
			}
		}
	}
	for i := range w.closed {
		if w.closed[i].Opener == old {
			w.closed[i].Opener = id
		}
	}
	a.workspaceSave(p)
}

func paneHasArtifactDoc(p *chatPane, d *artifactDoc) bool {
	if p == nil || d == nil {
		return false
	}
	return p.fileTab(d, nil) != nil || slices.ContainsFunc(p.pages.stack, func(s subpage) bool { return s.doc == d })
}

func popArtifactDoc(p *chatPane, d *artifactDoc) bool {
	if p == nil || d == nil {
		return false
	}
	for i := len(p.pages.stack) - 1; i >= 0; i-- {
		if p.pages.stack[i].doc == d {
			p.pages.stack = append(p.pages.stack[:i], p.pages.stack[i+1:]...)
			return true
		}
	}
	return false
}

// artifactGroups 按核心给的分组（ArtifactInfo.Group）把产物分成图片、文档、其余三块，组内保持核心给的顺序；
// 认不出的分组、没带位置的图片放进其余。
func artifactGroups(list []coreapi.ArtifactInfo) (images, docs, others []coreapi.ArtifactInfo) {
	for _, art := range list {
		switch {
		case art.Group == coreapi.ArtifactGroupImage && art.Image != nil:
			images = append(images, art)
		case art.Group == coreapi.ArtifactGroupDocument:
			docs = append(docs, art)
		default:
			others = append(others, art)
		}
	}
	return images, docs, others
}

func artifactMeta(art coreapi.ArtifactInfo) string {
	meta := attach.FormatBytes(art.Size)
	if t, err := time.Parse(time.RFC3339Nano, art.UpdatedAt); err == nil {
		meta += " · " + t.Local().Format("01-02 15:04")
	}
	return meta
}

// 图片产物的一格：一样高，宽按图的比例定，限在两个比例之间，超出的裁掉（竖长的图露出顶上那一段）；图还没取到时先按 pending 的比例占位。
const (
	artifactImageHeight   = 200
	artifactImageMinRatio = 0.62
	artifactImageMaxRatio = 1.6
	artifactImagePending  = 0.75
)

const artifactPreviewHeight = 164

func (a *Page) artifactsPage(p *chatPane) {
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
	widget.Header(locales.ChatArtifactsTitle(), func() { a.back(p) })
	a.artifactsBody(p)
}

func (a *Page) artifactsBody(p *chatPane) {
	widget.Body("artifacts", func() {
		ui.DynamicOn(viewstate.Bind(func() uint64 { return p.revs.Artifacts }), func(uint64) {
			images, docs, others := artifactGroups(p.state.Artifacts)
			if len(p.state.Artifacts) == 0 {
				widget.Group("", "", func(l *widget.List) { l.Message(locales.ChatArtifactsEmpty()) })
				return
			}
			if len(images) > 0 {
				artifactImages(p, images)
			}
			if len(docs) > 0 {
				a.artifactDocs(p, docs)
			}
			if len(others) > 0 {
				a.artifactOthers(p, others)
			}
		})
	})
}

func artifactImages(p *chatPane, images []coreapi.ArtifactInfo) {
	k := widget.Of()
	subInk := widget.For(true).Secondary
	list := make([]items.Image, len(images))
	for i, art := range images {
		list[i] = items.Image{Kind: items.Session, File: art.Image.File, Ref: art.Image.Ref}
	}
	row := ui.Row().Style(style.Width(style.Fill), style.Padding(0, 16, 16, 16), style.Gap(12), style.Wrap(true))
	row.Children(func() {
		for i, art := range images {
			aspect := p.list.Aspect(chatview.TileThumbnail(list[i]))
			ui.DynamicOn(func() float32 {
				ratio := aspect()
				if ratio == 0 {
					ratio = artifactImagePending
				}
				return min(max(row.Size().Get().Width-32, 120), artifactImageHeight*min(max(ratio, artifactImageMinRatio), artifactImageMaxRatio))
			}, func(w float32) {
				p.list.Tile(list, i, w, artifactImageHeight, art.Path, func() {
					widget.Surface{
						Shape:    widget.Shape{Radii: [4]float32{0, 0, widget.RadiusCard, widget.RadiusCard}},
						Gradient: ui.LinearGradient{From: style.Transparent, To: k.Mask, Angle: 180},
					}.Paint(ui.Column()).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Padding(28, 12, 10, 12)).Children(func() {
						ui.Text(art.Name).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.OnDanger), style.MaxLines(1), style.Ellipsis("…")).TruncateMiddle()
						ui.Text(attach.FormatBytes(art.Size)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(subInk), style.SingleLine(true))
					})
				}).Key(art.Name)
			})
		}
	})
}

func (a *Page) artifactDocs(p *chatPane, docs []coreapi.ArtifactInfo) {
	if p.artifactPreview == nil {
		p.artifactPreview = chatview.NewDocument()
		p.artifactPreview.WrapLines = a.wrapLines
		p.artifactPreview.SetWrapLines = a.setWrapLines
	}
	p.artifactPreview.OnOpenFile = func(path string) { a.openFileLink(p, path) }
	col := ui.Column().Style(style.Width(style.Fill), style.Padding(0, 16, 16, 16), style.Gap(12))
	col.Children(func() {
		ui.DynamicOn(func() bool { return col.Size().Get().Width < 610 }, func(narrow bool) {
			if narrow {
				for _, art := range docs {
					a.artifactDocCard(p, art).Style(style.Width(style.Fill), style.Grow(0), style.Basis(style.Auto))
				}
				return
			}
			for i := 0; i < len(docs); i += 2 {
				ui.Row().Key(docs[i].Name).Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
					a.artifactDocCard(p, docs[i])
					if i+1 < len(docs) {
						a.artifactDocCard(p, docs[i+1])
					} else {
						ui.Box().Style(style.Grow(1), style.Basis(0))
					}
				})
			}
		})
	})
}

// artifactDocCard 是一份文档产物的卡片：上面是正文开头的样子（Markdown 照回答的样子排，别的文字用等宽字），下面一行小字是文件名、
// 大小和改动时间。整张卡片是一个按钮，盖在最上面：预览里的链接、代码块都点不到，点哪里都是打开这份文档。
func (a *Page) artifactDocCard(p *chatPane, art coreapi.ArtifactInfo) ui.Element {
	k := widget.Of()
	card := widget.CardSurface(k).Paint(ui.Column().Key(art.Name)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Overflow(style.Clip))
	card.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(artifactPreviewHeight), style.Padding(14, 18, 0, 18), style.Overflow(style.Clip)).
			Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: k.Text, At: 0}, {Color: k.Text, At: 0.62}, {Color: style.Transparent, At: 1}}}}).
			Children(func() {
				switch art.Kind {
				case coreapi.ArtifactMarkdown:
					p.artifactPreview.View(art.Preview).Style(style.Width(style.Fill), style.NoShrink(true))
				case coreapi.ArtifactHTML:
					ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.NoShrink(true)).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
							widget.Tag("HTML", widget.StatusRunning)
							title := strings.TrimSpace(art.Preview)
							if title == "" {
								title = art.Name
							}
							ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
						})
						hint := strings.TrimSpace(art.Summary)
						if hint == "" {
							hint = locales.PreviewHTMLHint()
						}
						ui.Text(hint).Style(style.FontSize(widget.SizeBodyXS), style.LineHeight(1.45), style.TextColor(k.Secondary), style.MaxLines(4), style.Ellipsis("…"))
					})
				case coreapi.ArtifactPDF:
					ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.NoShrink(true)).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
							widget.Tag("PDF", widget.StatusWarning)
							ui.Text(art.Name).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.MaxLines(1), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0)).TruncateMiddle()
						})
						hint := strings.TrimSpace(art.Summary)
						if hint == "" {
							hint = locales.PreviewPDFHint()
						}
						if art.Size > 0 {
							hint = attach.FormatBytes(art.Size) + " · " + hint
						}
						ui.Text(hint).Style(style.FontSize(widget.SizeBodyXS), style.LineHeight(1.45), style.TextColor(k.Secondary), style.MaxLines(4), style.Ellipsis("…"))
					})
				default:
					ui.Text(art.Preview).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.5), style.TextColor(k.Text), style.NoShrink(true))
				}
			})
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center), style.Padding(10, 18, 12, 18)).Children(func() {
			ui.Text(art.Name).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.MaxLines(1), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
			ui.Text(artifactMeta(art)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.NoShrink(true))
		})
		open := ui.ButtonBase().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Cursor(style.CursorPointer)).Label(art.Name).FocusRingOffset(-2)
		if art.Path != "" {
			open.Tooltip(art.Path).ContextMenu(func(m *ui.Menu) { chatview.CopyFilePathItem(m, art.Path) })
		}
		paintRowState(k, open)
		open.OnClick(viewstate.Action(func() { a.openArtifact(p, art) }))
	})
	return card
}

// artifactOthers 是不能在这里直接浏览的文件（不是图片也不是文档）：一行说明，下面一排写文件名和大小的小标签；
// 有路径时点击弹出确认下载到本地对话框，右键继续保留「复制路径」。
func (a *Page) artifactOthers(p *chatPane, others []coreapi.ArtifactInfo) {
	k := widget.Of()
	ui.Text(locales.ChatArtifactsOther()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(4, 16, 8, 16))
	ui.Row().Style(style.Width(style.Fill), style.Padding(0, 16, 16, 16), style.Gap(8), style.Wrap(true)).Children(func() {
		for _, art := range others {
			surface := widget.Surface{Shape: widget.ShapeControl, Fill: k.Tint}
			var chip ui.Element
			if art.Path != "" {
				btn := ui.ButtonBase().Key(art.Name).Label(art.Name).Tooltip(art.Path).
					ContextMenu(func(m *ui.Menu) { chatview.CopyFilePathItem(m, art.Path) })
				btn.OnClick(viewstate.Action(func() { a.openDownloadConfirm(p, art.Name, art.Path, art.Size, false) }))
				chip = surface.PaintInteractive(btn)
			} else {
				chip = surface.Paint(ui.Row().Key(art.Name))
			}
			chip.Style(style.MaxWidth(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Padding(5, 10)).Children(func() {
				ui.Text(art.Name).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.MaxLines(1)).TruncateMiddle()
				ui.Text(attach.FormatBytes(art.Size)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true))
				if art.Path != "" {
					ui.Icon(widget.IconDownload).Style(style.Width(12), style.Height(12), style.TextColor(k.Tertiary))
				}
			})
		}
	})
}

func (a *Page) artifactDocPage(p *chatPane, d *artifactDoc) {
	tab := p.fileTab(d, nil)
	wrapped := a.wrapLines()
	var right func()
	if d.path != "" || d.content != nil {
		right = func() {
			if d.path != "" {
				widget.IconButton(widget.IconFile, locales.ChatCopyFilePath()).Tooltip(d.path).
					OnClick(func() { chatview.CopyFilePath(d.path) })
			}
			if d.content != nil {
				wrapLabel := locales.ChatWrapLines()
				if wrapped {
					wrapLabel = locales.ChatUnwrapLines()
				}
				widget.ToggleIconButton(widget.IconWrapText, wrapLabel, wrapped).OnClick(viewstate.Action(func() {
					wrapped = !wrapped
					a.setWrapLines(wrapped)
				}))
				widget.CopyIconButton(&d.copiedAt, locales.ChatCopyAll(), func() string { return d.content.Content }, true)
				widget.IconButton(widget.IconDownload, locales.PreviewSaveToLocal()).Disabled(d.saving).
					OnClick(viewstate.Action(func() { a.saveArtifactDocToLocal(p, d) }))
			}
		}
	}
	if tab != nil {
		a.fileToolbar(p, tab, "", right)
	} else {
		ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
		widget.HeaderWith(d.name, func() { a.back(p) }, right)
	}
	switch {
	case d.failed != nil:
		ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			failure := locales.ChatArtifactLoadFailed(clientlocales.ErrorText(d.failed))
			if d.byFile {
				failure = formatFileOpenError(d.path, d.failed)
			}
			widget.PageMessage(failure, "", locales.CommonRetry(), func() {
				if tab != nil && d.byFile && d.kind == "" {
					d.failed = nil
					a.probeFile(p, tab, d.path, d.code.line)
					return
				}
				a.loadArtifactDoc(p, d)
			})
		})
	case d.content != nil:
		a.fileContent(p, tab, func() { artifactDocBody(d, wrapped) })
	default:
		ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			widget.LoadingCenter("")
		})
	}
}

func artifactDocBody(d *artifactDoc, wrapLines bool) {
	isMarkdown := d.content.Kind == coreapi.ArtifactMarkdown
	footer := ""
	if d.content.Truncated {
		footer = locales.ChatArtifactTruncated(attach.FormatBytes(d.content.Size))
	}
	if !isMarkdown || d.code.line > 0 {
		d.code.view(d.name, d.content.Content, wrapLines, footer)
		return
	}
	k := widget.Of()
	if d.scroll == nil {
		d.scroll = ui.NewScrollState()
	}
	ui.ScrollView().TrackScroll(d.scroll).Key("artifact-doc").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(widget.PageWidth), style.AlignSelf(style.Center), style.Padding(8, 32, 32, 32)).Children(func() {
			d.md.View(d.content.Content).Style(style.Width(style.Fill))
			if footer != "" {
				ui.Text(footer).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(12, 0, 0, 0)).Unselectable()
			}
		})
	})
}

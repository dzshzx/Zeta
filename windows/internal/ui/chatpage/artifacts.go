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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 对话产物（Antigravity 对话写进会话目录的文件）：从顶栏的对话菜单打开，是盖在聊天窗格上的一页（同手机版的对话产物页）。
// 页面不分组、不列图标行，直接露出内容：图片是一格格按比例的大图，点开用聊天里看大图的那一页；Markdown 和文字各是一张带正文开头的卡片，
// 点开是另一页；认不出的文件缩成末尾的一排小标签。

// artifactDoc 是点开的一份文档产物：name 是文件名，content 是读到的正文，读不到时 failed 是原因，两样都还没有就是在读。
// chunks 是纯文字按块切好的正文（Markdown 整篇交给 md 排）。
type artifactDoc struct {
	name     string
	path     string
	kind     string
	backend  string
	byFile   bool
	content  *coreapi.ArtifactContent
	chunks   []string
	failed   error
	round    uint64
	md       *chatview.Document
	copiedAt time.Time
	saving   bool
}

func (p *chatPane) openArtifacts() {
	p.pages.stack = append(p.pages.stack, subpage{artifacts: true})
}

func (a *Page) openArtifact(p *chatPane, art coreapi.ArtifactInfo) {
	if p == nil || p.src == nil {
		return
	}
	switch art.Kind {
	case coreapi.ArtifactHTML:
		if art.Size > hub.MaxPreviewFileBytes && art.Path != "" {
			a.openDownloadConfirm(p, art.Name, art.Path, art.Size, true)
			return
		}
		if art.Path != "" && a.hub != nil {
			a.openWebPreview(p, previewKindHTML, art.Name, art.Path, art.Size)
			return
		}
	case coreapi.ArtifactPDF:
		if art.Size > hub.MaxPreviewFileBytes && art.Path != "" {
			a.openDownloadConfirm(p, art.Name, art.Path, art.Size, true)
			return
		}
		if art.Path != "" && a.hub != nil {
			a.openWebPreview(p, previewKindPDF, art.Name, art.Path, art.Size)
			return
		}
	}
	if p.src.Conv == nil {
		return
	}
	d := &artifactDoc{
		name:    art.Name,
		path:    art.Path,
		kind:    art.Kind,
		backend: p.src.Backend,
		md:      a.newDocRenderer(p),
	}
	p.pages.stack = append(p.pages.stack, subpage{doc: d})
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
	d.chunks = nil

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
			got, err := files.ReadText(ctx, remotePath, 0)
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
					if popArtifactDoc(p, d) {
						a.openDownloadConfirm(p, d.name, remotePath, got.Size, false)
					}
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
				if docKind != coreapi.ArtifactMarkdown {
					d.chunks = textChunks(c.Content)
				}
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
			if got.Kind != coreapi.ArtifactMarkdown {
				d.chunks = textChunks(got.Content)
			}
		})
	})
}

func paneHasArtifactDoc(p *chatPane, d *artifactDoc) bool {
	if p == nil || d == nil {
		return false
	}
	return slices.ContainsFunc(p.pages.stack, func(s subpage) bool { return s.doc == d })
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

const artifactChunkLines = 200

func textChunks(text string) []string {
	lines := strings.Split(text, "\n")
	chunks := make([]string, 0, len(lines)/artifactChunkLines+1)
	for len(lines) > 0 {
		n := min(artifactChunkLines, len(lines))
		chunks = append(chunks, strings.Join(lines[:n], "\n"))
		lines = lines[n:]
	}
	return chunks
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

func (a *Page) artifactsPage(c *ui.Context, p *chatPane) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	widget.Header(c, locales.ChatArtifactsTitle(), func() { a.back(p) })
	images, docs, others := artifactGroups(p.state.Artifacts)
	widget.Body(c, "artifacts", func() {
		if len(p.state.Artifacts) == 0 {
			widget.Group(c, "", "", func(l *widget.List) { l.Message(locales.ChatArtifactsEmpty()) })
			return
		}
		if len(images) > 0 {
			artifactImages(c, p, images)
		}
		if len(docs) > 0 {
			a.artifactDocs(c, p, docs)
		}
		if len(others) > 0 {
			a.artifactOthers(c, p, others)
		}
	})
}

func artifactImages(c *ui.Context, p *chatPane, images []coreapi.ArtifactInfo) {
	k := widget.Of(c)
	subInk := widget.For(true).Secondary
	list := make([]items.Image, len(images))
	for i, art := range images {
		list[i] = items.Image{Kind: items.Session, File: art.Image.File, Ref: art.Image.Ref}
	}
	ui.Row(c).FillWidth().Padding(0, 16, 16, 16).Gap(12).Wrap().Children(func() {
		for i, art := range images {
			ratio := p.list.Aspect(c, chatview.TileThumbnail(list[i]))
			if ratio == 0 {
				ratio = artifactImagePending
			}
			w := artifactImageHeight * min(max(ratio, artifactImageMinRatio), artifactImageMaxRatio)
			p.list.Tile(c.Key(art.Name), list, i, w, artifactImageHeight, art.Path, func() {
				widget.Surface{
					Shape:    widget.Shape{Radii: [4]float32{0, 0, widget.RadiusCard, widget.RadiusCard}},
					Gradient: ui.LinearGradient{From: ui.Transparent, To: k.Mask, Angle: 180},
				}.Paint(ui.Column(c)).Absolute().Left(0).Right(0).Bottom(0).Padding(28, 12, 10, 12).Children(func() {
					ui.Text(c, art.Name).FontSize(widget.SizeBodyS).FontWeight(widget.WeightItemTitle).TextColor(k.OnDanger).SingleLine().Ellipsis("…")
					ui.Text(c, attach.FormatBytes(art.Size)).FontSize(widget.SizeBodyXS).TextColor(subInk).SingleLine()
				})
			})
		}
	})
}

func (a *Page) artifactDocs(c *ui.Context, p *chatPane, docs []coreapi.ArtifactInfo) {
	if p.artifactPreview == nil {
		p.artifactPreview = chatview.NewDocument()
		p.artifactPreview.WrapLines = a.wrapLines
		p.artifactPreview.SetWrapLines = a.setWrapLines
	}
	p.artifactPreview.OnOpenFile = func(path string) { a.openFileLink(p, path) }
	ui.Column(c).FillWidth().Padding(0, 16, 16, 16).Gap(12).Children(func() {
		for i := 0; i < len(docs); i += 2 {
			ui.Row(c.Key(docs[i].Name)).FillWidth().Gap(12).Children(func() {
				a.artifactDocCard(c, p, docs[i])
				if i+1 < len(docs) {
					a.artifactDocCard(c, p, docs[i+1])
				} else {
					ui.Box(c).Grow(1).Basis(0)
				}
			})
		}
	})
}

// artifactDocCard 是一份文档产物的卡片：上面是正文开头的样子（Markdown 照回答的样子排，别的文字用等宽字），下面一行小字是文件名、
// 大小和改动时间。整张卡片是一个按钮，盖在最上面：预览里的链接、代码块都点不到，点哪里都是打开这份文档。
func (a *Page) artifactDocCard(c *ui.Context, p *chatPane, art coreapi.ArtifactInfo) {
	k := widget.Of(c)
	c = c.Key(art.Name)
	card := widget.CardSurface(k).Paint(ui.Column(c)).Grow(1).Basis(0).MinWidth(0).Clip()
	card.Children(func() {
		ui.Column(c).FillWidth().Height(artifactPreviewHeight).Padding(14, 18, 0, 18).Clip().
			MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: k.Text, At: 0}, {Color: k.Text, At: 0.62}, {Color: ui.Transparent, At: 1}}}).
			Children(func() {
				switch art.Kind {
				case coreapi.ArtifactMarkdown:
					p.artifactPreview.View(c, art.Preview).FillWidth().Shrink(0)
				case coreapi.ArtifactHTML:
					ui.Column(c).FillWidth().Gap(8).Shrink(0).Children(func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							widget.Tag(c, "HTML", widget.StatusRunning)
							title := strings.TrimSpace(art.Preview)
							if title == "" {
								title = art.Name
							}
							ui.Text(c, title).FontSize(widget.SizeBodyS).FontWeight(widget.WeightSectionTitle).TextColor(k.Text).
								SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						})
						hint := strings.TrimSpace(art.Summary)
						if hint == "" {
							hint = locales.PreviewHTMLHint()
						}
						ui.Text(c, hint).FontSize(widget.SizeBodyXS).LineHeight(1.45).TextColor(k.Secondary).MaxLines(4).Ellipsis("…")
					})
				case coreapi.ArtifactPDF:
					ui.Column(c).FillWidth().Gap(8).Shrink(0).Children(func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							widget.Tag(c, "PDF", widget.StatusWarning)
							ui.Text(c, art.Name).FontSize(widget.SizeBodyS).FontWeight(widget.WeightSectionTitle).TextColor(k.Text).
								SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						})
						hint := strings.TrimSpace(art.Summary)
						if hint == "" {
							hint = locales.PreviewPDFHint()
						}
						if art.Size > 0 {
							hint = attach.FormatBytes(art.Size) + " · " + hint
						}
						ui.Text(c, hint).FontSize(widget.SizeBodyXS).LineHeight(1.45).TextColor(k.Secondary).MaxLines(4).Ellipsis("…")
					})
				default:
					ui.Text(c, art.Preview).Font(widget.Mono).FontSize(widget.SizeBodyXS).LineHeight(1.5).TextColor(k.Text).Shrink(0)
				}
			})
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Padding(10, 18, 12, 18).Children(func() {
			ui.Text(c, art.Name).FontSize(widget.SizeBodyS).FontWeight(widget.WeightItemTitle).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
			ui.Text(c, artifactMeta(art)).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().Shrink(0)
		})
		open := ui.ButtonBase(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Label(art.Name).Cursor(ui.CursorPointer).FocusRingOffset(-2)
		if art.Path != "" {
			open.Tooltip(art.Path).ContextMenu(func(m *ui.Menu) { chatview.CopyFilePathItem(c, m, art.Path) })
		}
		paintRowState(k, open)
		open.OnClick(func() { a.openArtifact(p, art) })
	})
}

// artifactOthers 是不能在这里直接浏览的文件（不是图片也不是文档）：一行说明，下面一排写文件名和大小的小标签；
// 有路径时点击弹出确认下载到本地对话框，右键继续保留「复制路径」。
func (a *Page) artifactOthers(c *ui.Context, p *chatPane, others []coreapi.ArtifactInfo) {
	k := widget.Of(c)
	ui.Text(c, locales.ChatArtifactsOther()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(4, 16, 8, 16)
	ui.Row(c).FillWidth().Padding(0, 16, 16, 16).Gap(8).Wrap().Children(func() {
		for _, art := range others {
			surface := widget.Surface{Shape: widget.ShapeControl, Fill: k.Tint}
			var chip ui.Element
			if art.Path != "" {
				btn := ui.ButtonBase(c.Key(art.Name)).Label(art.Name).Tooltip(art.Path).
					ContextMenu(func(m *ui.Menu) { chatview.CopyFilePathItem(c, m, art.Path) })
				btn.OnClick(func() { a.openDownloadConfirm(p, art.Name, art.Path, art.Size, false) })
				chip = surface.PaintInteractive(c, btn)
			} else {
				chip = surface.Paint(ui.Row(c.Key(art.Name)))
			}
			chip.Gap(8).AlignItems(ui.Center).Padding(5, 10).Children(func() {
				ui.Text(c, art.Name).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
				ui.Text(c, attach.FormatBytes(art.Size)).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine()
				if art.Path != "" {
					ui.Icon(c, widget.IconDownload).Size(12, 12).TextColor(k.Tertiary)
				}
			})
		}
	})
}

func (a *Page) artifactDocPage(c *ui.Context, p *chatPane, d *artifactDoc) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	wrapped := a.wrapLines()
	var right func()
	if d.path != "" || d.content != nil {
		right = func() {
			if d.path != "" {
				widget.IconButton(c, widget.IconFile, locales.ChatCopyFilePath()).Tooltip(d.path).
					OnClick(func() { chatview.CopyFilePath(c, d.path) })
			}
			if d.content != nil {
				wrapLabel := locales.ChatWrapLines()
				if wrapped {
					wrapLabel = locales.ChatUnwrapLines()
				}
				if widget.ToggleIconButton(c, widget.IconWrapText, wrapLabel, wrapped).Clicked() {
					wrapped = !wrapped
					a.setWrapLines(wrapped)
				}
				widget.CopyIconButton(c, &d.copiedAt, locales.ChatCopyAll(), d.content.Content, true)
				widget.IconButton(c, widget.IconDownload, locales.PreviewSaveToLocal()).Disabled(d.saving).
					OnClick(func() { a.saveArtifactDocToLocal(p, d) })
			}
		}
	}
	widget.HeaderWith(c, d.name, func() { a.back(p) }, right)
	switch {
	case d.failed != nil:
		ui.Box(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			widget.PageMessage(c, locales.ChatArtifactLoadFailed(clientlocales.ErrorText(d.failed)), "", locales.CommonRetry(), func() {
				a.loadArtifactDoc(p, d)
			})
		})
	case d.content != nil:
		artifactDocBody(c, d, wrapped)
	default:
		ui.Box(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			widget.LoadingCenter(c, "")
		})
	}
}

func artifactDocBody(c *ui.Context, d *artifactDoc, wrapLines bool) {
	isMarkdown := d.content.Kind == coreapi.ArtifactMarkdown
	footer := ""
	if d.content.Truncated {
		footer = locales.ChatArtifactTruncated(attach.FormatBytes(d.content.Size))
	}
	if !isMarkdown {
		renderMonospaceChunks(c, "artifact-doc", d.chunks, wrapLines, footer)
		return
	}
	k := widget.Of(c)
	ui.Scroll(c.Key("artifact-doc")).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Padding(8, 32, 32, 32).Children(func() {
			d.md.View(c, d.content.Content).FillWidth()
			if footer != "" {
				ui.Text(c, footer).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(12, 0, 0, 0).Unselectable()
			}
		})
	})
}

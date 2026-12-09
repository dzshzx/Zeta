package chatpage

import (
	"context"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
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
	name      string
	path      string
	content   *coreapi.ArtifactContent
	chunks    []string
	failed    error
	round     uint64
	md        *chatview.Document
	wrapLines bool // Markdown 产物控制代码块折行（默认 false）；纯文本产物控制正文折行（默认 true）
	copiedAt  time.Time
}

// openArtifacts 打开对话产物页。
func (p *chatPane) openArtifacts() {
	p.pages.stack = append(p.pages.stack, subpage{artifacts: true})
}

// openArtifact 打开一份文档产物，在后台读它的正文。
func (a *Page) openArtifact(p *chatPane, art coreapi.ArtifactInfo) {
	if p.src == nil || p.src.Conv == nil {
		return
	}
	d := &artifactDoc{name: art.Name, path: art.Path, md: chatview.NewDocument()}
	p.pages.stack = append(p.pages.stack, subpage{doc: d})
	a.loadArtifactDoc(p, d)
}

// loadArtifactDoc 在后台重读同一份文档产物：先清掉上次结果和失败，再用 round 拦住晚到的旧请求。
func (a *Page) loadArtifactDoc(p *chatPane, d *artifactDoc) {
	if p.src == nil || p.src.Conv == nil {
		return
	}
	d.round++
	round := d.round
	d.failed = nil
	d.content = nil
	d.chunks = nil
	conv := p.src.Conv
	name := d.name
	a.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		got, err := conv.ReadArtifact(ctx, name)
		cancel()
		a.post(func() {
			if d.round != round {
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
			d.wrapLines = got.Kind != coreapi.ArtifactMarkdown
			if got.Kind != coreapi.ArtifactMarkdown {
				d.chunks = textChunks(got.Content)
			}
		})
	})
}

// artifactChunkLines 是纯文字每块多少行：一块一个文字元素，长文不用一次排完整篇。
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

// artifactMeta 是「大小 · 改动时间」（本地的月-日 时:分）；时间认不出时只有大小。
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

// artifactPreviewHeight 是文档卡片里正文预览那一截的高：一行两张卡片对得齐，再长的裁掉、往下渐隐。
const artifactPreviewHeight = 164

// artifactsPage 是对话产物页：不分组，直接露出内容。图片是一格格按比例的大图，文档是带正文开头的卡片，认不出的文件缩成末尾的一排小标签。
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
			artifactOthers(c, others)
		}
	})
}

// artifactImages 是图片产物的一格格大图，排不下时折行；点一格看大图，左右能翻到别的图片产物。文件名和大小压在图底下一条渐深的带子上。
func artifactImages(c *ui.Context, p *chatPane, images []coreapi.ArtifactInfo) {
	list := make([]items.Image, len(images))
	for i, art := range images {
		list[i] = items.Image{Kind: items.Session, File: art.Image.File, Ref: art.Image.Ref}
	}
	white, scrim := ui.RGB(255, 255, 255), ui.RGB(0, 0, 0).Alpha(0.62)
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
					Gradient: ui.LinearGradient{From: ui.Transparent, To: scrim, Angle: 180},
				}.Paint(ui.Column(c)).Absolute().Left(0).Right(0).Bottom(0).Padding(28, 12, 10, 12).Children(func() {
					ui.Text(c, art.Name).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(white).SingleLine().Ellipsis("…")
					ui.Text(c, attach.FormatBytes(art.Size)).FontSize(widget.SizeBodyXS).TextColor(white.Alpha(0.78)).SingleLine()
				})
			})
		}
	})
}

// artifactDocs 是文档产物的卡片，一行两张。
func (a *Page) artifactDocs(c *ui.Context, p *chatPane, docs []coreapi.ArtifactInfo) {
	if p.artifactPreview == nil {
		p.artifactPreview = chatview.NewDocument()
	}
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
		black := ui.RGB(0, 0, 0)
		ui.Column(c).FillWidth().Height(artifactPreviewHeight).Padding(14, 18, 0, 18).Clip().
			MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: black, At: 0}, {Color: black, At: 0.62}, {Color: ui.Transparent, At: 1}}}).
			Children(func() {
				if art.Kind == coreapi.ArtifactMarkdown {
					p.artifactPreview.View(c, art.Preview).FillWidth().Shrink(0)
				} else {
					ui.Text(c, art.Preview).Font(widget.Mono).FontSize(widget.SizeBodyXS).LineHeight(1.5).TextColor(k.Text).Shrink(0)
				}
			})
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Padding(10, 18, 12, 18).Children(func() {
			ui.Text(c, art.Name).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
			ui.Text(c, artifactMeta(art)).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().Shrink(0)
		})
		open := ui.ButtonBase(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Label(art.Name).Cursor(ui.CursorPointer).FocusRingOffset(-2)
		if art.Path != "" {
			open.Tooltip(art.Path).ContextMenu(func(m *ui.Menu) { chatview.CopyFilePathItem(c, m, art.Path) })
		}
		switch {
		case open.Pressed():
			open.Background(k.Press)
		case open.Hovered():
			open.Background(k.Hover)
		}
		open.OnClick(func() { a.openArtifact(p, art) })
	})
}

// artifactOthers 是不能在这里看的文件（不是图片也不是文字）：一行说明，下面一排只写文件名和大小的小标签；有路径时点击或右键复制路径。
func artifactOthers(c *ui.Context, others []coreapi.ArtifactInfo) {
	k := widget.Of(c)
	ui.Text(c, locales.ChatArtifactsOther()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(4, 16, 8, 16)
	ui.Row(c).FillWidth().Padding(0, 16, 16, 16).Gap(8).Wrap().Children(func() {
		for _, art := range others {
			var chip ui.Element
			bg := k.Tint
			if art.Path != "" {
				btn := ui.ButtonBase(c.Key(art.Name)).Label(art.Name).Cursor(ui.CursorPointer).Tooltip(art.Path).
					ContextMenu(func(m *ui.Menu) { chatview.CopyFilePathItem(c, m, art.Path) })
				switch {
				case btn.Pressed():
					bg = k.Press
				case btn.Hovered():
					bg = k.Hover
				}
				btn.OnClick(func() { chatview.CopyFilePath(c, art.Path) })
				chip = btn
			} else {
				chip = ui.Row(c.Key(art.Name))
			}
			widget.Surface{Shape: widget.ShapeControl, Fill: bg}.Paint(chip).Gap(8).AlignItems(ui.Center).Padding(5, 10).Children(func() {
				ui.Text(c, art.Name).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
				ui.Text(c, attach.FormatBytes(art.Size)).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine()
				if art.Path != "" {
					ui.Icon(c, widget.IconCopy).Size(12, 12).TextColor(k.Tertiary)
				}
			})
		}
	})
}

// artifactDocPage 是一份文档产物：Markdown 照回答的样子排，别的文字用等宽字；顶栏带折行开关与复制全文。
func (a *Page) artifactDocPage(c *ui.Context, p *chatPane, d *artifactDoc) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	var right func()
	if d.path != "" || d.content != nil {
		right = func() {
			if d.path != "" {
				widget.IconButton(c, widget.IconFile, locales.ChatCopyFilePath()).Tooltip(d.path).
					OnClick(func() { chatview.CopyFilePath(c, d.path) })
			}
			if d.content != nil {
				wrapLabel := locales.ChatWrapLines()
				if d.wrapLines {
					wrapLabel = locales.ChatUnwrapLines()
				}
				if widget.ToggleIconButton(c, widget.IconWrapText, wrapLabel, d.wrapLines).Clicked() {
					d.wrapLines = !d.wrapLines
				}
				widget.CopyIconButton(c, &d.copiedAt, locales.ChatCopyAll(), d.content.Content, true)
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
		artifactDocBody(c, d)
	default:
		ui.Box(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			widget.LoadingCenter(c, "")
		})
	}
}

func artifactDocBody(c *ui.Context, d *artifactDoc) {
	k := widget.Of(c)
	isMarkdown := d.content.Kind == coreapi.ArtifactMarkdown
	renderBody := func() {
		if isMarkdown {
			d.md.ViewWithCodeWrap(c, d.content.Content, d.wrapLines).FillWidth()
		} else {
			for i, chunk := range d.chunks {
				el := ui.Text(c.Key(i), chunk).Font(widget.Mono).FontSize(widget.SizeBodyS).LineHeight(1.5).TextColor(k.Text)
				if !d.wrapLines {
					el.NoWrap()
				}
			}
		}
		if d.content.Truncated {
			ui.Text(c, locales.ChatArtifactTruncated(attach.FormatBytes(d.content.Size))).FontSize(widget.SizeBodyXS).
				TextColor(k.Secondary).Padding(12, 0, 0, 0).Unselectable()
		}
	}
	if isMarkdown {
		ui.Scroll(c.Key("artifact-doc")).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Padding(8, 32, 32, 32).Children(renderBody)
		})
		return
	}
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Padding(8, 16, 16, 16).Children(func() {
		var box ui.Element
		if d.wrapLines {
			box = ui.Scroll(c.Key("artifact-doc")).Grow(1).MinHeight(0).FillWidth().Selectable()
		} else {
			box = ui.ScrollBoth(c.Key("artifact-doc-nowrap")).Grow(1).MinHeight(0).FillWidth().Selectable()
		}
		widget.CardSurface(k).Paint(box)
		box.Children(func() {
			col := ui.Column(c).Padding(16, 20)
			if d.wrapLines {
				col.FillWidth()
			}
			col.Children(renderBody)
		})
	})
}

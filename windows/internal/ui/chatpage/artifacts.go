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

// 会话产物（Antigravity 对话写进会话目录的文件）：从顶栏的对话菜单打开，是盖在聊天窗格上的一页（同手机版的会话产物页）。
// 图片排成一格格缩略图，点开用聊天里看大图的那一页；Markdown 和文字各占一行，点开是另一页；认不出的文件只列名字。

// artifactDoc 是点开的一份文档产物：name 是文件名，正文读到前 loading，读不到时 failed 是原因。
// chunks 是纯文字按块切好的正文（Markdown 整篇交给 md 排）。
type artifactDoc struct {
	name    string
	loading bool
	content *coreapi.ArtifactContent
	chunks  []string
	failed  error
	md      *chatview.Document
}

// openArtifacts 打开会话产物页。
func (p *chatPane) openArtifacts() {
	p.pages.stack = append(p.pages.stack, subpage{artifacts: true})
}

// openArtifact 打开一份文档产物，在后台读它的正文。
func (a *Page) openArtifact(p *chatPane, name string) {
	if p.src == nil || p.src.Conv == nil {
		return
	}
	d := &artifactDoc{name: name, loading: true, md: chatview.NewDocument()}
	p.pages.stack = append(p.pages.stack, subpage{doc: d})
	conv := p.src.Conv
	a.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		got, err := conv.ReadArtifact(ctx, name)
		cancel()
		a.post(func() {
			d.loading = false
			if err != nil {
				d.failed = err
				return
			}
			d.content = &got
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

// artifactGroups 把产物按怎么看分三组：能取到图的图片、能读成文字的、其余（认不出的文件，和没带位置的图片）。组内保持核心给的顺序。
func artifactGroups(list []coreapi.ArtifactInfo) (images, docs, others []coreapi.ArtifactInfo) {
	for _, art := range list {
		switch {
		case art.Kind == coreapi.ArtifactImage && art.Image != nil:
			images = append(images, art)
		case art.Kind == coreapi.ArtifactMarkdown || art.Kind == coreapi.ArtifactText:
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

// artifactSummary 是 Antigravity 给产物写的摘要里开头的一行。
func artifactSummary(art coreapi.ArtifactInfo) string {
	for line := range strings.Lines(art.Summary) {
		if s := strings.TrimSpace(line); s != "" {
			return s
		}
	}
	return ""
}

// 图片产物的一格：缩略图 4:3，一行排得下三格（卡片区 768 宽）。
const (
	artifactTileWidth  = 240
	artifactTileHeight = 180
)

// artifactsPage 是会话产物页。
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
			widget.Group(c, locales.ChatArtifactsDocuments(), "", func(l *widget.List) {
				for _, art := range docs {
					l.Row(widget.Row{
						Icon: widget.IconFile, Title: art.Name, Summary: artifactSummary(art), Value: artifactMeta(art),
						Arrow: true, Key: art.Name, OnClick: func() { a.openArtifact(p, art.Name) },
					})
				}
			})
		}
		if len(others) > 0 {
			widget.Group(c, locales.ChatArtifactsOther(), locales.ChatArtifactNoPreview(), func(l *widget.List) {
				for _, art := range others {
					l.Row(widget.Row{Icon: widget.IconFile, Title: art.Name, Value: artifactMeta(art), Key: art.Name})
				}
			})
		}
	})
}

// artifactImages 是图片产物的一格格缩略图，排不下时折行；点一格看大图，左右能翻到别的图片产物。
func artifactImages(c *ui.Context, p *chatPane, images []coreapi.ArtifactInfo) {
	k := widget.Of(c)
	list := make([]items.Image, len(images))
	for i, art := range images {
		list[i] = items.Image{Kind: items.Session, File: art.Image.File, Ref: art.Image.Ref}
	}
	ui.Text(c, locales.ChatArtifactsImages()).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(k.Secondary).
		Padding(8, 32, 8, 32)
	ui.Row(c).FillWidth().Padding(0, 16, 16, 16).Gap(12).Wrap().Children(func() {
		for i, art := range images {
			ui.Column(c.Key(art.Name)).Width(artifactTileWidth).Gap(2).Children(func() {
				p.list.Tile(c, list, i, artifactTileWidth, artifactTileHeight)
				ui.Text(c, art.Name).FontSize(widget.SizeBodyS).TextColor(k.Text).SingleLine().Ellipsis("…").Padding(6, 2, 0, 2)
				ui.Text(c, artifactMeta(art)).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().Padding(0, 2)
			})
		}
	})
}

// artifactDocPage 是一份文档产物：Markdown 照回答的样子排，别的文字用等宽字。
func (a *Page) artifactDocPage(c *ui.Context, p *chatPane, d *artifactDoc) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	widget.Header(c, d.name, func() { a.back(p) })
	k := widget.Of(c)
	switch {
	case d.loading:
		ui.Box(c).Grow(1).Center().Children(func() { ui.Spinner(c).Size(20, 20) })
	case d.failed != nil:
		ui.Box(c).Grow(1).Center().Padding(24).Children(func() {
			ui.Text(c, locales.ChatArtifactLoadFailed(clientlocales.ErrorText(d.failed))).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
		})
	case d.content != nil:
		ui.Scroll(c.Key("artifact-doc")).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Padding(8, 32, 32, 32).Children(func() {
				if d.content.Kind == coreapi.ArtifactMarkdown {
					d.md.View(c, d.content.Content).FillWidth()
				}
				for i, chunk := range d.chunks {
					ui.Text(c.Key(i), chunk).Font(widget.Mono).FontSize(13).LineHeight(1.5).TextColor(k.Text).Selectable()
				}
				if d.content.Truncated {
					ui.Text(c, locales.ChatArtifactTruncated(attach.FormatBytes(d.content.Size))).FontSize(widget.SizeBodyXS).
						TextColor(k.Secondary).Padding(12, 0, 0, 0)
				}
			})
		})
	}
}

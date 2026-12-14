package chatview

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (ch *Chat) userMessage(c *ui.Context, it items.Item, row int) {
	shown := it.Images[:min(len(it.Images), 4)]
	ui.Column(c).FillWidth().AlignItems(ui.End).Gap(6).Padding(16, 0, 10, 0).Children(func() {
		if len(it.Images) > 0 {
			size := float32(76)
			if len(it.Images) == 1 {
				size = 148
			}
			// 窗口窄得排不下时折行，不伸出聊天区
			ui.Row(c).Gap(6).Wrap().Justify(ui.End).MaxWidthPercent(100).Children(func() {
				for k, im := range shown {
					ch.opensImage(c, ui.Box(c.Key(k)), it.Images, k).Children(func() { ch.thumbnail(c, im, size) })
				}
			})
		}
		for _, f := range it.Files {
			if !slices.ContainsFunc(it.Images, func(im items.Image) bool { return im.Original == f }) {
				fileChip(c, f)
			}
		}
		if it.Text == "" {
			return
		}
		k := widget.Of(c)
		text := it.Text
		// 用户气泡与回答间留一行左右的间隔，外层开 Selectable 让拖选触发列表滚动。
		bubble := widget.Surface{Shape: widget.ShapeBubble, Fill: k.Bubble, Edge: ch.editingEdge(c, it)}
		bubble.Paint(ui.Box(c)).Selectable().MaxWidthPercent(bubbleWidthPercent).Padding(10.5, 16).ContextMenu(func(m *ui.Menu) {
			widget.CopyItem(c, m, text)
			if ch.UserMenu != nil {
				ch.UserMenu(c, m, it, ch.laterThan(row))
			}
		}).Children(func() {
			ch.bubbleText(c, it).FontSize(widget.SizeBodyXL).LineHeight(1.44).TextColor(k.Text)
		})
	})
}

// fileChip 是消息附带的一个路径：图标加名字。写法见 Kotlin 的 AttachedPaths：「@路径」是引用，「@路径/」是文件夹，
// 别的是传上去的附件。
func fileChip(c *ui.Context, entry string) {
	k := widget.Of(c)
	folder := strings.HasPrefix(entry, "@") && strings.HasSuffix(entry, "/")
	path := strings.TrimPrefix(entry, "@")
	name := baseName(path)
	if name == "" {
		name = "/"
	}
	ic := iconFolder
	if !folder {
		ic = FileIcon(name)
	}
	chip := widget.Surface{Shape: widget.ShapeCard, Fill: k.Chip}.Paint(ui.Row(c)).Gap(6).AlignItems(ui.Center).Padding(6, 12, 6, 10).MaxWidth(320).
		Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(c, m, path) })
	chip.Children(func() {
		ui.Icon(c, ic).Size(15, 15).TextColor(k.Secondary)
		ui.Text(c, name).FontSize(widget.SizeBodyS).SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
	})
}

func (ch *Chat) answerBlock(c *ui.Context, it items.Item, row int) {
	shown := it
	shown.Text = it.DisplayText()
	ui.Column(c).FillWidth().Padding(4, 0, 6, 0).Children(func() {
		if it.Streaming && strings.TrimSpace(it.Text) == "" {
			typingDots(c)
			return
		}
		var md ui.Element
		switch {
		case strings.TrimSpace(shown.Text) == "":
			md = ui.Box(c) // 只有图
		case it.Streaming:
			md = markdown.Stream(c, mathtex.Source(shown.Text), &ch.answer)
		default:
			md = markdown.View(c, mathtex.Source(ch.answerSource(shown)), &ch.answer)
		}
		md.FillWidth()
		ch.answerImages(c, it.AnswerImages)
		if !it.Streaming && strings.TrimSpace(it.Text) != "" && markdown.Revealed(md) {
			rowEl := ui.Row(c).AlignItems(ui.Center).Margin(6, 0, 0, -8)
			rowEl.Children(func() {
				copyButton(c, rowEl, it.Text)
				ch.actions(c, row)
			})
		}
	})
}

// thoughtBlock 是一段中间说明（Claude 在工具调用之间说它在做什么）：同回答一样排正文，不带复制键和回答的操作；
// 一轮的操作排挂在它下面时照样画（核心定的 round_last）。
func (ch *Chat) thoughtBlock(c *ui.Context, it items.Item, row int) {
	shown := it
	shown.Text = it.DisplayText()
	ui.Column(c).FillWidth().Padding(4, 0, 6, 0).Children(func() {
		var md ui.Element
		if it.Streaming {
			md = markdown.Stream(c, mathtex.Source(shown.Text), &ch.answer)
		} else {
			md = markdown.View(c, mathtex.Source(ch.answerSource(shown)), &ch.answer)
		}
		md.FillWidth()
	})
	ch.actionRow(c, row, 0)
}

type answerCopyKey struct{}

func copyButton(c *ui.Context, host ui.Element, text string) {
	copiedAt := ui.Local(host, answerCopyKey{}, func() time.Time { return time.Time{} })
	widget.FlatCopyButton(c, copiedAt, locales.CommonCopy(), func() string { return text }, widget.FlatMD, widget.FlatIconMD, true)
}

func typingDots(c *ui.Context) {
	muted := widget.Of(c).Secondary
	ui.Box(c).Size(26, 6).Margin(8, 0).Label(locales.ChatAnswering()).Draw(func(p *ui.Painter, r ui.Rect) {
		phase := widget.PaintStep(p, 12)
		for k := range 3 {
			at := phase - float32(k)*0.15
			if at < 0 {
				at++
			}
			p.FillPath(new(ui.Path).Circle(r.X+3+float32(k)*10, r.Y+3, 3), muted.Alpha(0.3+0.7*triangle(at)))
		}
	})
}

func triangle(p float32) float32 {
	if p < 0.5 {
		return p * 2
	}
	return (1 - p) * 2
}

func noticeRow(c *ui.Context, it items.Item) {
	k := widget.Of(c)
	said := it.Said(c.Locale())
	if it.Error {
		widget.Notice(c, said, widget.Failure).MarginY(6)
		return
	}
	ui.Row(c).FillWidth().Justify(ui.Center).PaddingY(8).Selectable().ContextMenu(func(m *ui.Menu) { widget.CopyItem(c, m, said) }).Children(func() {
		ui.Text(c, said).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
	})
}

// bubbleWidthPercent 是用户消息的气泡最宽占聊天区内容宽度的几成。手机版定的是 316dp（UserTextBubble），在手机上约是
// 内容宽度的九成多；桌面的窗口宽窄差得多，按比例算：窗口宽时气泡跟着宽，窄时也不伸出去。比手机略窄，宽窗口上一行不至于太长。
const bubbleWidthPercent = 80

func (ch *Chat) answerImages(c *ui.Context, imgs *items.AnswerImages) {
	if imgs == nil || len(imgs.Groups) == 0 {
		return
	}
	all := imgs.Flat()
	at := 0
	for g, group := range imgs.Groups {
		ch.imageGroupRow(c, "images:"+strconv.Itoa(g), 10, group, all, at)
		at += len(group)
	}
}

// imageGroupRow 画回答或步骤详情中的一组图片缩略图，用图片缓存键作为稳定 Key。
func (ch *Chat) imageGroupRow(c *ui.Context, rowKey string, marginTop float32, group, all []items.Image, startAt int) {
	ui.Row(c.Key(rowKey)).Wrap().Gap(8).Margin(marginTop, 0, 0, 0).MaxWidthPercent(100).Children(func() {
		for i, im := range group {
			key := im.CacheKey()
			if ch.waitsForTap(im) {
				ui.Box(c.Key(key)).Children(func() { ch.remotePrompt(c, im) })
			} else {
				ch.opensImage(c, ui.Box(c.Key(key)), all, startAt+i).Children(func() { ch.picture(c, im) })
			}
		}
	})
}

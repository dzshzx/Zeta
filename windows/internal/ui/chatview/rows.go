package chatview

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (ch *Chat) userMessage(it items.Item, row int) {
	shown := it.Images[:min(len(it.Images), 4)]
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(6), s.Padding(16, 0, 6, 0)).Children(func() {
		if len(it.Images) > 0 {
			size := float32(76)
			if len(it.Images) == 1 {
				size = 148
			}
			// 窗口窄得排不下时折行，不伸出聊天区
			ui.Row().Style(s.Gap(6), s.Wrap(true), s.Justify(s.End), s.MaxWidth(s.Percent(100))).Children(func() {
				for k, im := range shown {
					ch.opensImage(ui.Box().Key(k), it.Images, k).Children(func() { ch.thumbnail(im, size) })
				}
			})
		}
		for _, f := range it.Files {
			if !slices.ContainsFunc(it.Images, func(im items.Image) bool { return im.Original == f }) {
				fileChip(f)
			}
		}
		if it.Text == "" {
			return
		}
		k := widget.Of()
		text := it.Text
		// 同手机版的气泡（ChatItems.kt）：淡蓝灰，三个角 22、右下角 4，字 16；外层盒子开 Selectable 让拖选触发列表滚动
		bubble := widget.Surface{Shape: widget.ShapeBubble, Fill: k.Bubble, Edge: ch.editingEdge(it)}
		menu := func(m *ui.Menu) {
			widget.CopyItem(m, text)
			if ch.UserMenu != nil {
				ch.UserMenu(m, it, ch.laterThan(row))
			}
		}
		bubble.Paint(ui.Box()).Style(s.MaxWidth(s.Percent(bubbleWidthPercent)), s.Padding(10.5, 16)).ContextMenu(menu).Children(func() {
			ch.selectableContent(func() ui.Element {
				return ui.Box().Selectable().ContextMenu(menu).Children(func() {
					ch.bubbleText(it).Style(s.FontSize(widget.SizeBodyXL), s.LineHeight(1.44), s.TextColor(k.Text))
				})
			})
		})
	})
}

// fileChip 是消息附带的一个路径：图标加名字。写法见 Kotlin 的 AttachedPaths：「@路径」是引用，「@路径/」是文件夹，
// 别的是传上去的附件。
func fileChip(entry string) {
	k := widget.Of()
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
	widget.Surface{Shape: widget.ShapeCard, Fill: k.Chip}.Paint(ui.Row()).Style(s.Gap(6), s.Align(s.Center), s.Padding(6, 12, 6, 10), s.MaxWidth(320)).
		Tooltip(path).Children(func() {
		ui.Icon(ic).Style(s.Width(15), s.Height(15), s.TextColor(k.Secondary))
		ui.Text(name).Style(s.FontSize(widget.SizeBodyS), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
	})
}

func (ch *Chat) answerBlock(it items.Item, row int) {
	shown := it
	shown.Text = it.DisplayText()
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 0, 6, 0)).Children(func() {
		if it.Streaming {
			src := ch.streamSource(it)
			ui.Show(func() bool { return strings.TrimSpace(src.Get()) == "" }, typingDots, func() {
				ch.selectableContent(func() ui.Element {
					return markdown.Stream(func() string { return mathtex.Source(src.Get()) }, false, &ch.answer).Style(s.Width(s.Fill))
				})
				ch.answerImages(it.AnswerImages)
			})
			return
		}
		if strings.TrimSpace(shown.Text) != "" {
			ch.selectableContent(func() ui.Element {
				md := markdown.View(mathtex.Source(ch.answerSource(shown)), &ch.answer)
				ch.scrollToMatch(md, it.ID)
				return md.Style(s.Width(s.Fill))
			})
		}
		ch.answerImages(it.AnswerImages)
		if strings.TrimSpace(it.Text) != "" {
			rowEl := ui.Row().Style(s.Align(s.Center), s.Margin(6, 0, 0, -8))
			rowEl.Children(func() {
				copyButton(it.Text)
				ch.actions(row)
			})
		}
	})
}

// thoughtBlock 是一段中间说明（Claude 在工具调用之间说它在做什么）：同回答一样排正文，不带复制键和回答的操作；
// 一轮的操作排挂在它下面时照样画（核心定的 round_last）。
func (ch *Chat) thoughtBlock(it items.Item, row int) {
	shown := it
	shown.Text = it.DisplayText()
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 0, 6, 0)).Children(func() {
		ch.selectableContent(func() ui.Element {
			if it.Streaming {
				src := ch.streamSource(it)
				return markdown.Stream(func() string { return mathtex.Source(src.Get()) }, false, &ch.answer).Style(s.Width(s.Fill))
			}
			md := markdown.View(mathtex.Source(ch.answerSource(shown)), &ch.answer)
			ch.scrollToMatch(md, it.ID)
			return md.Style(s.Width(s.Fill))
		})
	})
	ch.actionRow(row, 0)
}

func (ch *Chat) streamSource(it items.Item) *ui.Signal[string] {
	src := ui.NewSignal(it.DisplayText())
	ch.streams[it.ID] = src
	ui.OnCleanup(func() {
		if ch.streams[it.ID] == src {
			delete(ch.streams, it.ID)
		}
	})
	return src
}

func (ch *Chat) scrollToMatch(view *markdown.ViewElement, id string) {
	if current, ok := ch.find.current(); ok && current.Item == id {
		view.ScrollToAnchor(findAnchor)
	}
}

func copyButton(text string) {
	widget.FlatCopyButton(new(time.Time), locales.CommonCopy(), func() string { return text }, widget.FlatMD, widget.FlatIconMD, true)
}

func typingDots() {
	muted := widget.Of().Secondary
	widget.AnimateSteps(ui.Box().Style(s.Width(26), s.Height(6), s.Margin(8, 0)).Label(locales.ChatAnswering())).Draw(func(p *ui.Painter, r ui.Rect) {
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

func noticeRow(it items.Item) {
	c := ui.Current()
	k := widget.Of()
	said := it.Said(c.Locale())
	if it.Error {
		widget.Notice(said, widget.Failure).Style(s.Margin(6, 0, 6, 0))
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(8, 0, 8, 0)).Selectable().ContextMenu(func(m *ui.Menu) { widget.CopyItem(m, said) }).Children(func() {
		ui.Text(said).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary))
	})
}

// bubbleWidthPercent 是用户消息的气泡最宽占聊天区内容宽度的几成。手机版定的是 316dp（UserTextBubble），在手机上约是
// 内容宽度的九成多；桌面的窗口宽窄差得多，按比例算：窗口宽时气泡跟着宽，窄时也不伸出去。比手机略窄，宽窗口上一行不至于太长。
const bubbleWidthPercent = 80

func (ch *Chat) answerImages(imgs *items.AnswerImages) {
	if imgs == nil || len(imgs.Groups) == 0 {
		return
	}
	all := imgs.Flat()
	at := 0
	for g, group := range imgs.Groups {
		ch.imageGroupRow("images:"+strconv.Itoa(g), 10, group, all, at)
		at += len(group)
	}
}

// imageGroupRow 画回答或步骤详情中的一组图片缩略图，用图片缓存键作为稳定 Key。
func (ch *Chat) imageGroupRow(rowKey string, marginTop float32, group, all []items.Image, startAt int) {
	ui.Row().Key(rowKey).Style(s.Wrap(true), s.Gap(8), s.Margin(marginTop, 0, 0, 0), s.MaxWidth(s.Percent(100))).Children(func() {
		for i, im := range group {
			key := im.CacheKey()
			ui.DynamicOn(viewstate.Bind(func() bool { return ch.waitsForTap(im) }), func(wait bool) {
				if wait {
					ui.Box().Key(key).Children(func() { ch.remotePrompt(im) })
				} else {
					ch.opensImage(ui.Box().Key(key), all, startAt+i).Children(func() { ch.picture(im) })
				}
			})
		}
	})
}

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
	"github.com/egoist/mygo/ui/richtext"
)

func (ch *Chat) userMessage(it items.Item, row int) {
	shown := it.Images[:min(len(it.Images), 4)]
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(6), s.Padding(16, 0, 24, 0)).Children(func() {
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
		ch.userBubble(it, row)
	})
}

// fileChip 是消息附带的一个路径：图标加名字。写法见 Kotlin 的 AttachedPaths：「@路径」是引用，「@路径/」是文件夹，
// 别的是传上去的附件。
func fileChip(entry string) {
	k := widget.Of()
	folder := strings.HasPrefix(entry, "@") && strings.HasSuffix(entry, "/")
	path := strings.TrimPrefix(entry, "@")
	name := items.BaseName(path)
	if name == "" {
		name = "/"
	}
	ic := iconFolder
	if !folder {
		ic = FileIcon(name)
	}
	widget.Surface{Shape: widget.ShapeCard, Fill: k.Chip}.Paint(ui.Row()).Style(s.Gap(6), s.Align(s.Center), s.Padding(6, 12, 6, 10), s.MaxWidth(320)).
		Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(m, path) }).Children(func() {
		ui.Icon(ic).Style(s.Width(15), s.Height(15), s.TextColor(k.Secondary))
		ui.Text(name).Style(s.FontSize(widget.SizeBodyS), s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0)).TruncateMiddle()
	})
}

func (ch *Chat) answerBlock(it items.Item, row int) {
	shown := it
	shown.Text = it.DisplayText()
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 0, 6, 0)).Children(func() {
		if it.Streaming {
			src := ch.streamSource(it)
			rewriteStream := it.RenderedText == ""
			ui.Show(func() bool { return strings.TrimSpace(src.Get()) == "" }, typingDots, func() {
				ch.answerContent(func() ui.Element {
					return markdown.Stream(func() string { return mathtex.Source(ch.prepareDisplay(src.Get(), rewriteStream)) }, false, &ch.answer).Style(s.Width(s.Fill))
				})
				ch.answerImages(it.AnswerImages)
			})
			return
		}
		if strings.TrimSpace(shown.Text) != "" {
			ch.answerContent(func() ui.Element {
				md := markdown.View(mathtex.Source(ch.prepareDisplay(ch.answerSource(shown), false)), &ch.answer)
				ch.scrollToMatch(md, it.ID)
				return md.Style(s.Width(s.Fill))
			})
		}
		ch.answerImages(it.AnswerImages)
		if strings.TrimSpace(it.Text) != "" {
			rowEl := ui.Row().Style(s.Align(s.Center), s.Margin(6, 0, 0, -8))
			rowEl.Children(func() {
				copyButton(it.Text)
				ui.Show(viewstate.Bind(func() bool { return ch.Quote != nil }), func() {
					widget.FlatButtonTip(widget.IconAsk, locales.ChatQuoteAnswer(), widget.FlatMD, 6).KeepFocus().OnClick(viewstate.Action(func() {
						if ch.Quote != nil {
							ch.Quote(strings.Trim(it.Text, "\r\n"))
						}
					}))
				})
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
		ch.answerContent(func() ui.Element {
			if it.Streaming {
				src := ch.streamSource(it)
				rewriteStream := it.RenderedText == ""
				return markdown.Stream(func() string { return mathtex.Source(ch.prepareDisplay(src.Get(), rewriteStream)) }, false, &ch.answer).Style(s.Width(s.Fill))
			}
			md := markdown.View(mathtex.Source(ch.prepareDisplay(ch.answerSource(shown), false)), &ch.answer)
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
	widget.FlatCopyAction(new(time.Time), locales.CommonCopy(), func() { copyMessage(text, richtext.ParseMarkdown) }, widget.FlatMD)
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

func isCompactionCode(code string) bool {
	switch code {
	case "noticeCompacted", "noticeAutoCompacted", "noticeCompactedFrom", "noticeAutoCompactedFrom":
		return true
	}
	return false
}

// IsCompactionNotice 报告条目是否为纯成功态上下文压缩提示（失败走普通出错提示，进行中留在状态栏）。
func IsCompactionNotice(it items.Item) bool {
	return it.Kind == items.Notice && !it.Error && (it.Compaction != nil || isCompactionCode(it.Code))
}

func (ch *Chat) noticeRow(it items.Item) {
	c := ui.Current()
	k := widget.Of()
	said := it.Said(c.Locale())
	if it.Error {
		widget.Notice(said, widget.Failure).Style(s.Margin(6, 0, 6, 0))
		return
	}
	if IsCompactionNotice(it) {
		ch.compactionCapsule(it, said)
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(8, 0, 8, 0)).Selectable().ContextMenu(func(m *ui.Menu) { widget.CopyItem(m, said) }).Children(func() {
		ui.Text(said).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary))
	})
}

func (ch *Chat) compactionCapsule(it items.Item, said string) {
	k := widget.Of()
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(8, 0, 8, 0)).Children(func() {
		if ch.OpenCompaction != nil {
			item := it
			btn := ui.ButtonBase().Key("compaction-capsule:"+it.ID).
				Label(said).
				Tooltip(locales.ChatCompactionOpenTip()).
				ContextMenu(func(m *ui.Menu) { widget.CopyItem(m, said) }).
				Style(
					s.Radius(widget.RadiusPill),
					s.Padding(5, 12),
					s.Gap(6),
					s.Align(s.Center),
					s.MaxWidth(s.Percent(100)),
					s.BorderWidth(1),
					s.BorderColor(k.Divider),
					widget.ButtonFeedback(k.NestedBlock, k.NestedBlock.Mix(k.Text, 0.06), k.NestedBlock.Mix(k.Text, 0.12)),
				).
				OnClick(viewstate.Action(func() {
					if ch.OpenCompaction != nil {
						ch.OpenCompaction(item)
					}
				}))
			btn.Children(func() {
				ui.Icon(widget.IconCollapse).Style(s.Width(13), s.Height(13), s.TextColor(k.Secondary), s.NoShrink(true))
				ui.Text(said).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				ui.Icon(widget.IconForward).Style(s.Width(12), s.Height(12), s.TextColor(k.Tertiary), s.NoShrink(true))
			})
			return
		}
		ui.Row().Key("compaction-capsule:"+it.ID).
			Selectable().
			ContextMenu(func(m *ui.Menu) { widget.CopyItem(m, said) }).
			Style(
				s.Radius(widget.RadiusPill),
				s.Padding(5, 12),
				s.Gap(6),
				s.Align(s.Center),
				s.MaxWidth(s.Percent(100)),
				s.Background(k.NestedBlock),
				s.BorderWidth(1),
				s.BorderColor(k.Divider),
			).
			Children(func() {
				ui.Icon(widget.IconCollapse).Style(s.Width(13), s.Height(13), s.TextColor(k.Secondary), s.NoShrink(true))
				ui.Text(said).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
			})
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

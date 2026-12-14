package chatview

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

// CopyMarkdown 同时提供 Markdown 和纯文本，保留草稿与回答中显式复制的格式。
func CopyMarkdown(text string) { copyMessage(text, nil) }

// 纯文本和 Markdown 都保留原文，代码编辑器可以直接粘贴。带格式的提问和回答另给文档软件
// 一份排好版的 HTML。长日志跳过 HTML 转换，折叠也不影响复制的内容。
func copyMessage(text string, format func(string) richtext.Text) {
	raw := []byte(text)
	formats := []transfer.Representation{transfer.Bytes(transfer.Text, raw), transfer.Bytes(transfer.Markdown, raw)}
	if format != nil && !widget.LongText(text) {
		if t := format(text); t.Len() > 0 {
			formats = append(formats, transfer.Bytes(transfer.HTML, []byte(t.HTML())))
		}
	}
	ui.Current().Clipboard().SetData(transfer.New(transfer.NewItem(formats...)))
}

func (ch *Chat) userBubble(it items.Item, row int) {
	k := widget.Of()
	long := widget.LongText(it.Text)
	line := ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Start), s.Gap(5))
	hover := ui.NewSignal(false)
	line.OnHover(hover.Set).Children(func() {
		ui.Show(func() bool { return hover.Get() || line.FocusWithin() }, func() {
			ui.Row().Style(s.Align(s.Center), s.Margin(6, 0, 0, 0)).Children(func() {
				ui.Show(viewstate.Bind(func() bool { return it.Rewindable && ch.EditUser != nil && line.Size().Get().Width >= 360 }), func() {
					widget.FlatButtonTip(widget.IconEdit, locales.ChatEditMessage(), widget.FlatMD, widget.FlatIconMD, 6).KeepFocus().OnClick(viewstate.Action(func() {
						if ch.EditUser != nil {
							ch.EditUser(it, ch.laterThan(row))
						}
					}))
				})
				widget.FlatCopyAction(new(time.Time), locales.ChatCopyMessage(), func() { copyMessage(it.Text, ch.FormatPrompt) }, widget.FlatMD, widget.FlatIconMD, true).KeepFocus()
			})
		})
		bubble := widget.Surface{Shape: widget.ShapeBubble, Fill: k.Bubble, Edge: ch.editingEdge(it)}
		menu := func(m *ui.Menu) {
			m.Item(locales.CommonCopy()).OnClick(func() { copyMessage(it.Text, ch.FormatPrompt) })
			if ch.UserMenu != nil {
				ch.UserMenu(m, it, ch.laterThan(row))
			}
		}
		bubble.Paint(ui.Column()).Style(s.MaxWidth(s.Percent(bubbleWidthPercent)), s.Padding(10.5, 16)).ContextMenu(menu).Children(func() {
			render := func(open bool) {
				ch.selectableContent(func() ui.Element {
					return ui.Box().Selectable().ContextMenu(menu).Children(func() {
						if formatted := ch.formattedPrompt(it, long); formatted != "" {
							markdown.View(formatted, &ch.prompt)
							return
						}
						var body ui.Element
						if long && !open {
							body = ch.userPreview(it)
						} else {
							body = ch.bubbleText(it)
						}
						body.Style(s.FontSize(widget.SizeBodyXL), s.LineHeight(1.44), s.TextColor(k.Text))
					})
				})
			}
			if !long {
				render(false)
				return
			}
			expanded := ch.flag("prompt:"+it.ID, false)
			ui.DynamicOn(expanded.Get, func(open bool) {
				render(open)
				label := locales.ChatExpandMessage()
				if open {
					label = locales.ChatCollapseMessage()
				}
				widget.TextButton(label).Style(s.AlignSelf(s.Start), s.Margin(4, 0, 0, -10)).Expanded(open).KeepFocus().OnClick(func() {
					expanded.Set(!open)
					ch.ScrollToRow(row)
				})
			})
		})
	})
}

// 默认展示开头。查找时取命中所在的一小段，跳到日志末尾也能直接读到，
// 仍然保留一键展开和复制整条消息的入口。
func (ch *Chat) userPreview(it items.Item) ui.Element {
	ms, cur := ch.find.matchesIn(it.ID)
	if cur < 0 {
		return ui.Text(excerpt(it.Text)).Style(s.MaxLines(8), s.Ellipsis("…"))
	}
	m := ms[cur]
	start := m.Start
	for n := 0; n < 32 && start > 0 && it.Text[start-1] != '\n'; n++ {
		_, size := utf8.DecodeLastRuneInString(it.Text[:start])
		start -= size
	}
	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	text := prefix + it.Text[start:m.End] + excerpt(it.Text[m.End:])
	m.Start, m.End = m.Start-start+len(prefix), m.End-start+len(prefix)
	k := widget.Of()
	return ui.Spans(styledSpans(text, nil, []Match{m}, 0, k.FindMatch, k.FindCurrent)).Style(s.MaxLines(8), s.Ellipsis("…"))
}

func excerpt(s string) string {
	lines, n := 1, 0
	for i, r := range s {
		if r == '\n' {
			lines++
		}
		if lines > 8 || n >= 420 {
			return strings.TrimRight(s[:i], "\r\n") + "…"
		}
		n++
	}
	return s
}

// 查找时按原文字节定位。仅命中时还原源码即可精确标亮标记本身和链接地址。
func (ch *Chat) formattedPrompt(it items.Item, long bool) string {
	if long || ch.FormatPrompt == nil || !widget.MayContainMarkdown(it.Text) {
		return ""
	}
	if matches, _ := ch.find.matchesIn(it.ID); len(matches) > 0 {
		return ""
	}
	if t := ch.FormatPrompt(it.Text); t.Len() > 0 {
		return t.Markdown()
	}
	return ""
}

package chatview

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

// 纯文本和 Markdown 都保留原文，代码编辑器可以直接粘贴。带格式的提问和回答另给文档软件
// 一份排好版的 HTML。长日志跳过 HTML 转换，折叠也不影响复制的内容。
func copyMessage(c *ui.Context, text string, format func(string) richtext.Text) {
	raw := []byte(text)
	formats := []transfer.Representation{transfer.Bytes(transfer.Text, raw), transfer.Bytes(transfer.Markdown, raw)}
	if format != nil && !widget.LongText(text) {
		if t := format(text); t.Len() > 0 {
			formats = append(formats, transfer.Bytes(transfer.HTML, []byte(t.HTML())))
		}
	}
	c.Services().WriteClipboardData(transfer.New(transfer.NewItem(formats...)))
}

func (ch *Chat) userBubble(c *ui.Context, it items.Item, row int) {
	k := widget.Of(c)
	long := widget.LongText(it.Text)
	var expanded *bool
	if long {
		expanded = ch.flag("prompt:"+it.ID, false)
	}
	line := ui.Row(c).FillWidth().Justify(ui.End).AlignItems(ui.Start).Gap(5)
	line.Children(func() {
		if line.Hovered() || line.FocusWithin() {
			ch.userTools(c, line, it, row)
		}
		bubble := widget.Surface{Shape: widget.ShapeBubble, Fill: k.Bubble, Edge: ch.editingEdge(c, it)}
		box := bubble.Paint(ui.Column(c.Key("bubble")))
		box.Selectable().MaxWidthPercent(bubbleWidthPercent).Padding(10.5, 16).ContextMenu(func(m *ui.Menu) {
			if m.Item(locales.CommonCopy()).Chosen() {
				copyMessage(c, it.Text, ch.FormatPrompt)
			}
			if ch.UserMenu != nil {
				ch.UserMenu(c, m, it, ch.laterThan(row))
			}
		}).Children(func() {
			if formatted := ch.formattedPrompt(box, it, long); formatted != "" {
				markdown.View(c, formatted, &ch.prompt)
			} else {
				var body ui.Element
				if long && !*expanded {
					body = ch.userPreview(c, it)
				} else {
					body = ch.bubbleText(c, it)
				}
				body.FontSize(widget.SizeBodyXL).LineHeight(1.44).TextColor(k.Text)
			}
			if long {
				label := locales.ChatExpandMessage()
				if *expanded {
					label = locales.ChatCollapseMessage()
				}
				widget.TextButton(c, label).AlignSelf(ui.Start).Margin(4, 0, 0, -10).Expanded(*expanded).KeepFocus().OnClick(func() {
					*expanded = !*expanded
					if *expanded {
						ch.list.ScrollTo(row, ui.Start)
					} else {
						ch.list.HoldPlace()
					}
				})
			}
		})
	})
}

type userCopyKey struct{}

func (ch *Chat) userTools(c *ui.Context, line ui.Element, it items.Item, row int) {
	copied := ui.Local(line, userCopyKey{}, func() time.Time { return time.Time{} })
	ui.Row(c).AlignItems(ui.Center).Margin(6, 0, 0, 0).Children(func() {
		if it.Rewindable && ch.EditUser != nil && line.LayoutBounds().W >= 360 {
			widget.FlatButtonTip(c, widget.IconEdit, locales.ChatEditMessage(), widget.FlatMD, widget.FlatIconMD, 6).KeepFocus().
				OnClick(func() { ch.EditUser(it, ch.laterThan(row)) })
		}
		widget.FlatCopyAction(c, copied, locales.ChatCopyMessage(), func() { copyMessage(c, it.Text, ch.FormatPrompt) }, widget.FlatMD, widget.FlatIconMD, true).KeepFocus()
	})
}

// 默认展示开头。查找时取命中所在的一小段，跳到日志末尾也能直接读到，
// 仍然保留一键展开和复制整条消息的入口。
func (ch *Chat) userPreview(c *ui.Context, it items.Item) ui.Element {
	ms, cur := ch.find.matchesIn(it.ID)
	if cur < 0 {
		return ui.Text(c, excerpt(it.Text)).MaxLines(8).Ellipsis("…")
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
	k := widget.Of(c)
	return ui.RichText(c, styledSpans(text, nil, []Match{m}, 0, k.FindMatch, k.FindCurrent)...).MaxLines(8).Ellipsis("…")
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

type promptRendering struct{ source, markdown string }
type promptRenderingKey struct{}

// 查找时按原文字节定位。仅命中时还原源码即可精确标亮标记本身和链接地址。
func (ch *Chat) formattedPrompt(box ui.Element, it items.Item, long bool) string {
	if long || ch.FormatPrompt == nil || !strings.ContainsAny(it.Text, "#*`[>~-_") {
		return ""
	}
	if matches, _ := ch.find.matchesIn(it.ID); len(matches) > 0 {
		return ""
	}
	cached := ui.Local(box, promptRenderingKey{}, func() promptRendering { return promptRendering{} })
	if cached.source != it.Text {
		cached.source = it.Text
		cached.markdown = ""
		if t := ch.FormatPrompt(it.Text); t.Len() > 0 {
			cached.markdown = t.Markdown()
		}
	}
	return cached.markdown
}

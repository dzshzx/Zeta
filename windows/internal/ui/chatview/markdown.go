package chatview

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// styleMarkdown 照手机版的 MarkdownStyle 设回答和思考的排版：正文 16、行高 25，标题加粗；行内代码淡灰底；
// 思考用 14 的次要文字色。每一帧跟着深浅色设一次。
func styleMarkdown(c *ui.Context, answer, thinking *markdown.Theme) {
	k := widget.Of(c)
	checkbox := k.Primary
	if k.Dark {
		// mygo markdown.View 的勾选框对勾固定画成白色，深色下 k.Primary（#EDEDED）会白底白勾不可见，改用中灰底保对比度。
		checkbox = k.Quaternary
	}
	*answer = markdown.Theme{
		FontSize: widget.SizeBodyXL, LineHeight: 25.0 / 16 / 1.17, CodeFont: widget.Mono, CodeLineHeight: 20.0 / 13 / 1.17,
		Text: k.Text, Muted: k.Secondary, Link: k.PrimaryText, Strong: k.Text, StrongWeight: 700,
		CodeBackground: k.CodeEdge, CodeSize: 0.85, BlockSpacing: 0.7, ItemSpacing: 0.3,
		Rule: k.Divider, QuoteBar: k.Divider, QuoteText: k.Secondary, TableBorder: k.Divider, TableHeader: k.CodeBody,
		CodeBlockBackground: k.CodeBody, CodeBlockBorder: k.CodeEdge, CodeBlockRadius: widget.RadiusCard, CodeBlockPadding: 0.875,
		Checkbox: checkbox,
	}
	*thinking = *answer
	thinking.FontSize, thinking.Text, thinking.Strong = widget.SizeBodyM, k.Secondary, k.Secondary
	thinking.CodeBlockPadding = 14.0 / widget.SizeBodyM
}

type (
	codeWrapKey struct{}
	codeCopyKey struct{}
)

type codeWrapState struct {
	wrapped     bool
	lastDefault bool
}

// codeBlockFor 返回一个代码块绘制回调（同手机版 MarkdownContent 的 MarkdownCodeBlock）：16 的圆角、细边；
// 顶上一栏写语言、右边是折行开关和复制，下面一条细线；正文 13 的等宽字，默认不折行、块内横着滚，
// 点折行开关后可按代码块宽度自动折行。opts.WrapCode 变化时同步整页所有代码块的折行状态。
func codeBlockFor(opts *markdown.Options) func(*ui.Context, *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		k := widget.Of(c)
		box := widget.Surface{Shape: widget.ShapeBlock, Fill: k.CodeBody, Edge: k.CodeEdge}.Paint(ui.Column(c)).AlignSelf(ui.Stretch).Clip().MarginY(2)
		box.Role(ui.RoleGroup).Label(locales.ChatCode())
		def := opts.WrapCode
		ws := ui.Local(box, codeWrapKey{}, func() codeWrapState { return codeWrapState{wrapped: def, lastDefault: def} })
		if ws.lastDefault != def {
			ws.wrapped, ws.lastDefault = def, def
		}
		copiedAt := ui.Local(box, codeCopyKey{}, func() time.Time { return time.Time{} })
		box.Children(func() {
			ui.Row(c).MinHeight(36).Padding(6, 6, 6, 14).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, b.Language).Font(widget.Mono).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(k.Secondary).Unselectable()
				ui.Spacer(c)
				wrapLabel := locales.ChatWrapLines()
				if ws.wrapped {
					wrapLabel = locales.ChatUnwrapLines()
				}
				if widget.FlatToggleButton(c, widget.IconWrapText, wrapLabel, widget.FlatSM, widget.FlatIconSM, ws.wrapped).Clicked() {
					ws.wrapped = !ws.wrapped
				}
				widget.FlatCopyButton(c, copiedAt, locales.ChatCopyCode(), b.Code, widget.FlatSM, widget.FlatIconSM, !b.Open)
			})
			ui.Box(c).Height(1).Background(k.CodeEdge)
			prev := opts.WrapCode
			opts.WrapCode = ws.wrapped
			// b.Body 内层列已带 (0.25em, 14, 14, 14) 内边距，这里只补顶距对齐上下 14 DIP，避免左右叠加。
			b.Body(c).FontSize(widget.SizeBodyS).Padding(10, 0, 0, 0)
			opts.WrapCode = prev
		})
	}
}

// Document 是照回答的样子排的一段 Markdown（同一套字号、代码块、公式），给聊天以外要这样排的地方用：记忆、CLAUDE.md、产物文档的预览。
// 一段文字一个，只在界面线程上用。链接照 mygo 的默认，网址用系统浏览器打开。
type Document struct {
	opts          markdown.Options
	theme, unused markdown.Theme
	ctx           *ui.Context
}

// DocumentLinkHandler 返回文档内 Markdown 链接回调：# 锚点跳到文内对应位置，其余走 OpenMarkdownLink。
func DocumentLinkHandler(opts *markdown.Options, ctx **ui.Context) func(string) {
	return func(raw string) {
		if ctx == nil || *ctx == nil {
			return
		}
		if strings.HasPrefix(raw, "#") {
			opts.Anchor = raw
			opts.AnchorVersion++
			(*ctx).Invalidate()
			return
		}
		OpenMarkdownLink(*ctx, raw, nil)
	}
}

// NewDocument 建一个。
func NewDocument() *Document {
	d := &Document{}
	d.opts.Theme = &d.theme
	d.opts.CodeBlock = codeBlockFor(&d.opts)
	d.opts.OnLink = DocumentLinkHandler(&d.opts, &d.ctx)
	d.opts.LinkMenu = MarkdownLinkMenu(&d.ctx)
	setMath(&d.opts, &d.theme, answerMathScale)
	return d
}

// View 排 text，配色每帧跟着深浅色换，代码块默认不折行；file:// 链接点击复制路径，其余交给系统打开。
func (d *Document) View(c *ui.Context, text string) ui.Element {
	return d.ViewWithCodeWrap(c, text, false)
}

// ViewWithCodeWrap 排 text：正文始终按宽折行，wrapCode 控制页面内代码块的默认折行状态。
func (d *Document) ViewWithCodeWrap(c *ui.Context, text string, wrapCode bool) ui.Element {
	d.ctx = c
	d.opts.WrapCode = wrapCode
	styleMarkdown(c, &d.theme, &d.unused)
	return markdown.View(c, mathtex.Source(text), &d.opts)
}

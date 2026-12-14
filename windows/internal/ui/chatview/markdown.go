package chatview

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func styleMarkdown(c *ui.Context, answer, thinking *markdown.Theme) {
	k := widget.Of(c)
	*answer = widget.MarkdownBaseTheme(c, widget.SizeBodyXL)
	if thinking == nil {
		return
	}
	*thinking = widget.MarkdownBaseTheme(c, widget.SizeBodyM)
	thinking.Text, thinking.Strong = k.Secondary, k.Secondary
	for i := range thinking.Headings {
		thinking.Headings[i].Weight = widget.WeightMarkdownHeading
	}
}

type codeCopyKey struct{}

// CodeBlockHandler 返回一个代码块绘制回调（同手机版 MarkdownContent 的 MarkdownCodeBlock）：16 的圆角、细边；
// 顶上一栏写语言、右边是折行开关和复制，下面一条细线；正文 13 的等宽字。
// 折行状态统一经 getWrap / setWrap 读写全局设置，点击折行开关后立即同步全部代码与文本框。
func CodeBlockHandler(opts *markdown.Options, getWrap func() bool, setWrap func(bool)) func(*ui.Context, *markdown.CodeBlockView) {
	return func(c *ui.Context, b *markdown.CodeBlockView) {
		k := widget.Of(c)
		box := widget.Surface{Shape: widget.ShapeBlock, Fill: k.CodeBody, Edge: k.CodeEdge}.Paint(ui.Column(c)).AlignSelf(ui.Stretch).Clip().MarginY(2)
		box.Role(ui.RoleGroup).Label(locales.ChatCode())
		wrapped := opts.WrapCode
		if getWrap != nil {
			wrapped = getWrap()
		}
		copiedAt := ui.Local(box, codeCopyKey{}, func() time.Time { return time.Time{} })
		box.Children(func() {
			ui.Row(c).MinHeight(36).Padding(6, 6, 6, 14).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, b.Language).FontSize(widget.SizeBodyXS).FontWeight(widget.WeightLabel).TextColor(k.Secondary).Unselectable()
				ui.Spacer(c)
				wrapLabel := locales.ChatWrapLines()
				if wrapped {
					wrapLabel = locales.ChatUnwrapLines()
				}
				if widget.FlatToggleButton(c, widget.IconWrapText, wrapLabel, widget.FlatSM, widget.FlatIconSM, wrapped).Clicked() {
					wrapped = !wrapped
					if setWrap != nil {
						setWrap(wrapped)
					} else {
						opts.WrapCode = wrapped
					}
				}
				widget.FlatCopyButton(c, copiedAt, locales.ChatCopyCode(), b.Code, widget.FlatSM, widget.FlatIconSM, !b.Open)
			})
			ui.Box(c).Height(1).Background(k.CodeEdge)
			prev := opts.WrapCode
			opts.WrapCode = wrapped
			// b.Body 内层列已带 (0.25em, 14, 14, 14) 内边距与 CodeSize 字号，这里仅按当前正文字号补齐顶距到 14 DIP。
			bodyFont := float32(widget.SizeBodyXL)
			if opts.Theme != nil && opts.Theme.FontSize > 0 {
				bodyFont = opts.Theme.FontSize
			}
			b.Body(c).Padding(max(0, 14-bodyFont*0.25), 0, 0, 0)
			opts.WrapCode = prev
		})
	}
}

// Document 是照回答的样子排的一段 Markdown（同一套字号、代码块、公式），给聊天以外要这样排的地方用：记忆、CLAUDE.md、产物文档的预览。
// 一段文字一个，只在界面线程上用。链接照 mygo 的默认，网址用系统浏览器打开。
type Document struct {
	// WrapLines / SetWrapLines：全局控制文档内代码块是否自动折行；未提供时回退到 wrapFallback（默认 true）。
	WrapLines    func() bool
	SetWrapLines func(bool)
	// OnOpenFile：文档里的 file:// 链接点了调它；未提供时退回复制文件路径。
	OnOpenFile func(path string)

	opts         markdown.Options
	theme        markdown.Theme
	ctx          *ui.Context
	wrapFallback bool
}

// DocumentLinkHandler 返回文档内 Markdown 链接回调：# 锚点跳到文内对应位置，其余走 OpenMarkdownLink。
func DocumentLinkHandler(opts *markdown.Options, ctx **ui.Context) func(string) {
	return DocumentLinkHandlerWith(opts, ctx, nil)
}

// DocumentLinkHandlerWith 返回文档内 Markdown 链接回调：# 锚点跳到文内对应位置，其余走 OpenMarkdownLinkWith。
func DocumentLinkHandlerWith(opts *markdown.Options, ctx **ui.Context, onOpenFile func() func(string)) func(string) {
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
		var openFile func(string)
		if onOpenFile != nil {
			openFile = onOpenFile()
		}
		OpenMarkdownLinkWith(*ctx, raw, openFile, nil)
	}
}

// NewDocument 建一个。
func NewDocument() *Document {
	d := &Document{wrapFallback: true}
	d.opts.Theme = &d.theme
	d.opts.CodeBlock = CodeBlockHandler(&d.opts, d.wrapLines, d.setWrapLines)
	d.opts.OnLink = DocumentLinkHandlerWith(&d.opts, &d.ctx, func() func(string) { return d.OnOpenFile })
	d.opts.LinkMenu = MarkdownLinkMenu(&d.ctx)
	setMath(&d.opts, &d.theme, answerMathScale)
	return d
}

func (d *Document) wrapLines() bool {
	if d.WrapLines != nil {
		return d.WrapLines()
	}
	return d.wrapFallback
}

func (d *Document) setWrapLines(on bool) {
	d.wrapFallback = on
	if d.SetWrapLines != nil {
		d.SetWrapLines(on)
	}
}

// View 排 text，配色每帧跟着深浅色换，代码块折行跟随全局 WrapLines；file:// 链接点击复制路径，其余交给系统打开。
func (d *Document) View(c *ui.Context, text string) ui.Element {
	d.ctx = c
	d.opts.WrapCode = d.wrapLines()
	styleMarkdown(c, &d.theme, nil)
	return markdown.View(c, mathtex.Source(text), &d.opts)
}

// LastCodeBlock 按需查找已载入的回答，复制内容和代码块自己的复制按钮一致。
// 流式回答里已经闭合的代码块也能复制，略过还没写完的、空白的和用户发来的代码。
func (ch *Chat) LastCodeBlock() string {
	for i := len(ch.items) - 1; i >= 0; i-- {
		it := ch.items[i]
		if it.Kind != items.Answer {
			continue
		}
		src := it.DisplayText()
		if !strings.ContainsAny(src, "`~\t") && !strings.Contains(src, "    ") {
			continue
		}
		doc := parser.Parse(mathtex.Source(src))
		for j := doc.Len() - 1; j > 0; j-- {
			block := doc.Block(j)
			if block.Kind == parser.CodeBlock && !block.Open {
				if code := doc.Lines(j); strings.TrimSpace(code) != "" {
					return code
				}
			}
		}
	}
	return ""
}

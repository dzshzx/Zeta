package chatview

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const thinkingSegmentGap float32 = 8

func styleMarkdown(answer, thinking *markdown.Theme) {
	k := widget.Of()
	*answer = widget.MarkdownBaseTheme(widget.SizeBodyM)
	answer.LineHeight = 22.0 / widget.SizeBodyM
	answer.BlockSpacing = 0.85
	answer.ItemSpacing = 0.1
	if thinking == nil {
		return
	}
	*thinking = widget.MarkdownBaseTheme(widget.SizeBodyM)
	thinking.LineHeight = 21.0 / widget.SizeBodyM
	thinking.BlockSpacing = thinkingSegmentGap / widget.SizeBodyM
	thinking.Text, thinking.Strong = k.Secondary, k.Secondary
	for i := range thinking.Headings {
		h := &thinking.Headings[i]
		h.Size, h.Weight, h.Top, h.Bottom = 1, widget.WeightMarkdownHeading, 0.6, 0.3
	}
}

func styleCompactMarkdown(th *markdown.Theme) {
	*th = widget.MarkdownBaseTheme(widget.SizeBodyS)
	for i := range th.Headings {
		h := &th.Headings[i]
		h.Size, h.Weight, h.Top, h.Bottom = 1, widget.WeightMarkdownHeading, 0.6, 0.3
	}
}

// CodeBlockHandler 返回一个代码块绘制回调（同手机版 MarkdownContent 的 MarkdownCodeBlock）：16 的圆角、细边；
// 顶上一栏写语言、右边是折行开关和复制，下面一条细线；正文 13 的等宽字。
// 折行状态统一经 getWrap / setWrap 读写全局设置，点击折行开关后立即同步全部代码与文本框。
func CodeBlockHandler(opts *markdown.Options, getWrap func() bool, setWrap func(bool)) func(*markdown.CodeBlockView) {
	return func(b *markdown.CodeBlockView) {
		k := widget.Of()
		box := widget.OutputSurface(k).Paint(ui.Column()).Style(s.AlignSelf(s.Stretch), s.Overflow(s.Clip), s.Margin(2, 0, 2, 0))
		box.Role(ui.RoleGroup).Label(locales.ChatCode())
		copiedAt := new(time.Time)
		box.Children(func() {
			ui.DynamicOn(viewstate.Bind(func() bool {
				if getWrap != nil {
					return getWrap()
				}
				return opts.WrapCode
			}), func(wrapped bool) {
				ui.Row().Style(s.MinHeight(36), s.Padding(6, 6, 6, 14), s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Text(b.Language).Style(s.FontSize(widget.SizeBodyXS), s.FontWeight(s.Weight(widget.WeightLabel)), s.TextColor(k.Secondary)).Unselectable()
					ui.Spacer()
					wrapLabel := locales.ChatWrapLines()
					if wrapped {
						wrapLabel = locales.ChatUnwrapLines()
					}
					widget.FlatToggleButton(widget.IconWrapText, wrapLabel, widget.FlatSM, wrapped).OnClick(viewstate.Action(func() {
						wrapped = !wrapped
						if setWrap != nil {
							setWrap(wrapped)
						} else {
							opts.WrapCode = wrapped
						}
					}))
					widget.FlatCopyButton(copiedAt, locales.ChatCopyCode(), b.Code, widget.FlatSM).Disabled(b.Open())
				})
				ui.Divider().Style(s.Background(k.CodeEdge))
				opts.WrapCode = wrapped
				// b.Body 内层列已带 (0.25em, 14, 14, 14) 内边距与 CodeSize 字号，这里仅按当前正文字号补齐顶距到 14 DIP。
				bodyFont := float32(widget.SizeBodyXL)
				if opts.Theme != nil && opts.Theme.FontSize > 0 {
					bodyFont = opts.Theme.FontSize
				}
				b.Body().Style(s.Padding(max(0, 14-bodyFont*0.25), 0, 0, 0))
			})
		})
	}
}

// Document 是照回答的样子排的一段 Markdown（同一套字号、代码块、公式），给聊天以外要这样排的地方用：记忆、AGENTS.md、产物文档的预览。
// 一段文字一个，只在界面线程上用。链接照 mygo 的默认，网址用系统浏览器打开。
type Document struct {
	// WrapLines / SetWrapLines：全局控制文档内代码块是否自动折行；未提供时回退到 wrapFallback（默认 true）。
	WrapLines    func() bool
	SetWrapLines func(bool)
	// OnOpenFile：文档里的 file:// 链接点了调它；未提供时退回复制文件路径。
	OnOpenFile         func(path string)
	OnOpenFileAt       func(path string, startLine, endLine int)
	OnOpenConversation func(id string)
	OnOpenEmbed        func(embed sessionproto.WebEmbed)
	ResolveBase        func() (cwd, home string)
	// LoadImage 取文档 Markdown 里的图片；调用方应由缓存（如 ImageStore.Load）支撑，避免重复下载。
	LoadImage          func(url string) (ui.ImageSource, error)
	OnOpenImage        func(url string)
	RenderMermaid      func(code string, dark bool) ([]byte, error)
	OnOpenMermaidImage func(pngBytes []byte, name string)
	MermaidCache       *MermaidCache
	// Compact 为真时使用紧凑正文（SizeBodyS，标题与正文同字号、仅加粗），供计划审批卡片等窄弹窗使用。
	Compact bool

	opts         markdown.Options
	theme        markdown.Theme
	wrapFallback bool
	prepared     *preparedDisplayCache
}

func openDocumentLink(view *markdown.ViewElement, raw string, openFile func(string), openAt func(string, int, int), openConversation func(string)) {
	if strings.HasPrefix(raw, "#") {
		if view != nil {
			view.ScrollToAnchor(raw)
		}
		return
	}
	openMarkdownLinkAt(raw, openFile, openAt, openConversation, nil)
}

// NewDocument 建一个。
func NewDocument() *Document {
	d := &Document{wrapFallback: true, MermaidCache: NewMermaidCache(0), prepared: newPreparedDisplayCache(0, 0)}
	d.opts.Theme = &d.theme
	codeHandler := CodeBlockHandler(&d.opts, d.wrapLines, d.setWrapLines)
	d.opts.CodeBlock = codeHandler
	d.opts.LinkMenu = MarkdownLinkMenu
	d.opts.CodeLink = func(code string) (string, bool) {
		cwd, home := d.resolveBase()
		return sessionproto.ResolveCodeLink(code, cwd, home)
	}
	setMath(&d.opts, &d.theme, answerMathScale)
	mathBlock := d.opts.Block
	d.opts.Block = func(doc *parser.Document, i int) bool {
		return mathBlock(doc, i) || standaloneImageBlock(doc, i, &d.opts, func(u string) {
			if d.OnOpenImage != nil {
				d.OnOpenImage(u)
			}
		})
	}
	installRichCodeBlocks(&d.opts, richBlockHooks{
		opts:           &d.opts,
		fallbackCode:   codeHandler,
		getWrap:        d.wrapLines,
		setWrap:        d.setWrapLines,
		resolveBase:    d.resolveBase,
		prepareDisplay: d.preparedMarkdown,
		onOpenFile: func(p string) {
			if d.OnOpenFile != nil {
				d.OnOpenFile(p)
			}
		},
		onOpenEmbed: func(e sessionproto.WebEmbed) {
			if d.OnOpenEmbed != nil {
				d.OnOpenEmbed(e)
			}
		},
		hasMermaid: func() bool { return d.RenderMermaid != nil },
		renderMermaid: func(code string, dark bool) ([]byte, error) {
			if d.RenderMermaid != nil {
				return d.RenderMermaid(code, dark)
			}
			return nil, errNoLoader
		},
		openMermaid: func(png []byte, name string) {
			if d.OnOpenMermaidImage != nil {
				d.OnOpenMermaidImage(png, name)
			}
		},
		getMermaidCache: func() *MermaidCache { return d.MermaidCache },
		allowCarousel:   true,
		loadImage: func(u string) (ui.ImageSource, error) {
			if d.LoadImage != nil {
				return d.LoadImage(u)
			}
			return nil, errNoLoader
		},
	})
	return d
}

func (d *Document) resolveBase() (string, string) {
	if d.ResolveBase != nil {
		return d.ResolveBase()
	}
	return "", ""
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

func (d *Document) preparedMarkdown(src, cwd, home string, streaming bool) string {
	if d.prepared == nil {
		d.prepared = newPreparedDisplayCache(0, 0)
	}
	return d.prepared.getOrCompute("", src, cwd, home, streaming, func() string {
		return mathtex.Source(prepareMarkdownDisplay(src, cwd, home, streaming))
	})
}

// View 排 text，使用当前窗口配色，代码块订阅全局 WrapLines；file:// 链接点击复制路径，其余交给系统打开。
func (d *Document) View(text string) ui.Element {
	var view *markdown.ViewElement
	d.opts.OnLink = func(raw string) bool {
		openDocumentLink(view, raw, d.OnOpenFile, d.OnOpenFileAt, d.OnOpenConversation)
		return true
	}
	d.opts.LoadImage = d.LoadImage
	d.opts.WrapCode = d.wrapLines()
	if d.Compact {
		styleCompactMarkdown(&d.theme)
	} else {
		styleMarkdown(&d.theme, nil)
	}
	cwd, home := d.resolveBase()
	view = markdown.View(d.preparedMarkdown(text, cwd, home, false), &d.opts)
	return view.Element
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

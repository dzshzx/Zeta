package chatpage

import (
	"strings"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// 输入法、选区和撤销历史由原生编辑器管理。只有文字或格式变动时才生成发送和存盘所用的 Markdown。
type draftEditor struct {
	doc             richtext.Document
	version         uint64
	source, visible string
	expand          string
	typedTick       bool
}

func (p *chatPane) syncDraft() {
	in := &p.input
	if in.source != p.draft {
		in.doc.SetText(restoreDraftText(p.draft))
	}
	if in.expand != "" {
		in.expandPaste(in.expand)
		in.expand = ""
	}
	if in.version == in.doc.Version() {
		return
	}
	t := in.doc.Text()
	in.visible = t.String()
	p.draft = promptText(t)
	in.source, in.version = p.draft, in.doc.Version()
}

func (a *Page) sendDraft(p *chatPane) {
	p.syncDraft()
	a.sendWith(p.draft, func() {
		p.input.doc.SetText(richtext.Text{})
		p.syncDraft()
	})
}

func (a *Page) draftField(c *ui.Context, p *chatPane, hint string, ready bool, line float32) ui.Element {
	d := &p.input.doc
	svc := c.Services()
	opt := richtext.EditorOptions{
		Label: locales.ComposerMessage(), Placeholder: hint, ReadOnly: !ready,
		Theme: draftTheme(widget.Of(c)), Font: ui.Font{Size: composerFontSize, LineHeight: composerLeading},
		Spans: draftSpans,
		Menu: func(m *ui.Menu) {
			m.EditItems()
			if !ready {
				return
			}
			m.Separator()
			if m.Item(locales.ComposerPastePlain()).Shortcut(ui.Cmd|ui.Shift, ui.KeyV).Chosen() {
				a.draftCommand(p, svc, "pasteAndMatchStyle")
			}
			if start, end := selected(d); start < end && m.Item(locales.ComposerCopyMarkdown()).Chosen() {
				svc.WriteClipboard(promptText(draftSelection(d.Text(), start, end)))
			}
		},
		OnKey:     func(key ui.Key, mods ui.Modifiers) bool { return ready && a.handleDraftKey(p, svc, key, mods) },
		OnCommand: func(name string) bool { return ready && a.draftCommand(p, svc, name) },
		OnLink: func(link string) {
			if strings.HasPrefix(link, pasteLinkPrefix) {
				p.input.expand = link
			} else if webAddress(link) {
				a.enqueueOpenURL(link)
			}
		},
	}
	_, winH := c.Size()
	lines := composerMaxLines(winH, line)
	var in ui.Element
	// 用外层留白隔开正文和工具栏，避免滚动时露出下一行，保持代码块左右边距一致。
	col := ui.Column(c.Key("draft")).Grow(1).MinWidth(0).Padding(5, draftPadding)
	if p.editorExpanded {
		col.AlignSelf(ui.Stretch).MinHeight(0)
	}
	col.Children(func() {
		in = richtext.EditorBase(c, d, opt).FillWidth().FocusRing(false).Disabled(!ready)
		in.ObserveInput(p.input.observeInput)
		tick := p.input.typedTick
		p.input.typedTick = false
		if tick && in.Changed() && typedFence(d) {
			p.syncDraft()
			c.Invalidate()
		}
		if p.editorExpanded {
			in.Grow(1).MinHeight(0)
			return
		}
		h, ok := d.ContentHeight()
		if !ok && d.Text().Len() > 0 {
			c.Invalidate()
		}
		// 首次粘贴多行时，尚未排版的段落只有估算高度。至少给每一段留出一行。
		minLines := max(composerMinLines, d.Text().ParagraphCount())
		in.Height(min(max(h, float32(minLines)*line), float32(lines)*line))
	})
	return in
}

// 只有键入反引号才识别围栏。撤销和重做也会让编辑器报告文字变化。
func (in *draftEditor) observeInput(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputText:
		in.typedTick = ev.Text == "`"
		clearPasteLink(&in.doc)
	case ui.InputKeyDown, ui.InputCommand:
		in.typedTick = false
	}
}

func (a *Page) handleDraftKey(p *chatPane, svc ui.Services, key ui.Key, mods ui.Modifiers) bool {
	switch mods {
	case 0:
		if a.slashKey(p, key) {
			return true
		}
		if p.editorExpanded && key == ui.KeyEscape {
			p.editorExpanded = false
			return true
		}
		if !p.editorExpanded && key == ui.KeyEnter {
			a.sendDraft(p)
			return true
		}
		if key == ui.KeyDelete || key == ui.KeyBackspace {
			return replaceEntireDraft(&p.input.doc, "")
		}
	case ui.Cmd:
		switch key {
		case ui.KeyA:
			return selectDraftCode(&p.input.doc)
		case ui.KeyEnter:
			if p.editorExpanded {
				a.sendDraft(p)
				return true
			}
			return exitDraftCode(&p.input.doc)
		case ui.KeyC, ui.KeyInsert:
			return a.draftCommand(p, svc, "copy")
		case ui.KeyX:
			return a.draftCommand(p, svc, "cut")
		case ui.KeyV:
			return a.draftCommand(p, svc, "paste")
		}
	case ui.Shift:
		if key == ui.KeyInsert {
			return a.draftCommand(p, svc, "paste")
		}
		if key == ui.KeyDelete {
			return a.draftCommand(p, svc, "cut")
		}
	case ui.Cmd | ui.Shift:
		if key == ui.KeyC && a.chatCwd(p) != "" {
			a.pendingCopy = a.chatCwd(p)
			a.toast = locales.ChatFilePathCopied()
			return true
		}
		if key == ui.KeyV {
			return a.draftCommand(p, svc, "pasteAndMatchStyle")
		}
	}
	return false
}

func draftTheme(k *widget.Colors) *richtext.Theme {
	t := &richtext.Theme{
		Text: k.Text, Muted: k.Tertiary, Link: k.PrimaryText, Caret: k.Text,
		Code: k.Text, CodeFont: widget.Mono, CodeBackground: k.Tint, CodeBlockBackground: k.Tint, CodeBlockRadius: .6, CodeBlockPadding: [2]float32{.7, .5},
		QuoteBar: k.Edge, QuoteText: k.Secondary, Indent: 1.45,
	}
	for i, size := range [...]float32{1.38, 1.24, 1.12, 1, 1, 1} {
		t.Headings[i] = richtext.HeadingStyle{Size: size, Weight: widget.WeightMarkdownHeading, Top: .22, Bottom: .14}
	}
	return t
}

// 内联代码周围的留白也计入光标定位。折叠标签的下沿略低于基线，使文字和正文对齐。
func draftSpans(_ int, _ richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
	for i := range spans {
		s := &spans[i]
		if s.ObjectHeight > 0 {
			s.ObjectDescent = 5
		}
		if s.Font == widget.Mono && s.Radius > 0 {
			s.PaddingX = 4
			s.PaddingY = 1
		}
	}
	return spans
}

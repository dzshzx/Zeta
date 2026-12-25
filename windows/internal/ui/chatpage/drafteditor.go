package chatpage

import (
	"strings"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// 输入法、选区和撤销历史由原生编辑器管理。只有文字或格式变动时才生成发送和存盘所用的 Markdown。
type draftEditor struct {
	doc             richtext.Document
	field           ui.Element
	version         uint64
	source, visible string
	expand          string
	typedTick       bool
	composing       *ui.Signal[bool]
}

func (in *draftEditor) isComposing() bool {
	return in.composing != nil && in.composing.Peek()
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

func (a *Page) draftField(p *chatPane, ready func() bool, line float32) (ui.Element, func() float32) {
	c := ui.Current()
	d := &p.input.doc
	svc := c.Clipboard()
	opt := richtext.EditorOptions{
		Label: locales.ComposerMessage(),
		Theme: draftTheme(widget.Of()), FontSize: composerFontSize, LineHeight: composerLeading, Spans: draftSpans,
		Menu: func(m *ui.Menu) {
			m.EditItems()
			if !ready() {
				return
			}
			m.Separator()
			m.Item(locales.ComposerPastePlain()).Shortcut(ui.Cmd|ui.Shift, ui.KeyV).OnClick(viewstate.Action(func() { a.draftCommand(p, svc, "pasteAndMatchStyle") }))
			if start, end := selected(d); start < end {
				m.Item(locales.ComposerCopyMarkdown()).OnClick(func() { chatview.CopyMarkdown(promptText(draftSelection(d.Text(), start, end))) })
			}
		},
		OnChange: func() {
			if p.input.typedTick {
				p.input.typedTick = false
				typedFence(d)
			}
			p.syncDraft()
			viewstate.Refresh()
		},
		OnKey: func(key ui.Key, mods ui.Modifiers) bool {
			if !ready() || !a.handleDraftKey(p, svc, key, mods) {
				return false
			}
			p.syncDraft()
			viewstate.Refresh()
			return true
		},
		OnCommand: func(name string) bool {
			if !ready() || !a.draftCommand(p, svc, name) {
				return false
			}
			p.syncDraft()
			viewstate.Refresh()
			return true
		},
		OnLink: viewLink(a, p),
	}
	expanded := viewstate.Bind(func() bool { return p.editorExpanded })
	col := ui.Column().Key("draft").Style(style.Grow(1), style.MinWidth(0), style.Padding(5, draftPadding),
		style.When(expanded, style.AlignSelf(style.Stretch), style.MinHeight(0)))
	var in ui.Element
	natural := ui.NewSignal(float32(composerMinLines) * line)
	col.Children(func() {
		// EditorOptions 的占位字在挂载时读取。工具和忙碌状态可能稍后才返回，提示跟随它们更新，编辑器始终保留原选区和撤销历史。
		if p.input.composing == nil {
			p.input.composing = ui.NewSignal(false)
		} else {
			p.input.composing.Set(false)
		}
		composing := p.input.composing
		hint := viewstate.Bind(func() string {
			if d.Text().Len() != 0 || composing.Get() {
				return ""
			}
			if s := a.visibleSuggestion(p); s != "" {
				return locales.ComposerNextSuggestionHint(s)
			}
			return composerHint(a.harness(p).Names.Short, p.state.Busy)
		})
		desc := viewstate.Bind(func() string {
			if d.Text().Len() != 0 || composing.Get() {
				return ""
			}
			if s := a.visibleSuggestion(p); s != "" {
				return locales.ComposerNextSuggestionDescription(s)
			}
			return composerHint(a.harness(p).Names.Short, p.state.Busy)
		})
		in = richtext.EditorBase(d, opt).FocusRing(false).Disabled(viewstate.Bind(func() bool { return !ready() })).Description(desc).ObserveInput(func(ev ui.InputEvent) {
			p.input.observeInput(ev)
		})
		ui.Text(hint).Style(style.Position(style.Absolute), style.Top(5), style.Left(draftPadding), style.Right(draftPadding), style.FontSize(composerFontSize), style.LineHeight(composerLeading), style.TextColor(widget.Of().Tertiary), style.MaxLines(composerMinLines), style.Ellipsis("…")).AccessHidden(true).PassThrough(true)
		p.input.field = in
		size := in.Size()
		overflow := ui.NewScrollState()
		in.TrackScroll(overflow)
		ui.Effect(func() {
			d.Version()
			size.Get()
			overflow.MaxY()
			if h, ok := d.ContentHeight(); ok {
				natural.Set(h)
			}
		})
		in.Style(style.Width(style.Fill), style.MinHeight(0), widget.TextCursor(), style.Dynamic(func() style.Attr {
			if expanded() {
				return style.Of(style.Grow(1), style.Height(0))
			}
			lines := composerMaxLines(c.Size().Get().Height, line)
			minLines := max(composerMinLines, d.Text().ParagraphCount())
			h := min(max(natural.Get(), float32(minLines)*line), float32(lines)*line)
			return style.Of(style.Grow(0), style.Height(h))
		}))
	})
	return in, natural.Get
}

func viewLink(a *Page, p *chatPane) func(string) {
	return func(link string) {
		if strings.HasPrefix(link, pasteLinkPrefix) {
			p.input.expand = link
			p.syncDraft()
		} else if webAddress(link) {
			a.enqueueOpenURL(link)
		}
		viewstate.Refresh()
	}
}

// 只有键入反引号才识别围栏。撤销和重做也会让编辑器报告文字变化。
func (in *draftEditor) observeInput(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputCompose:
		if in.composing != nil {
			in.composing.Set(ev.Text != "")
		}
	case ui.InputText:
		if in.composing != nil {
			in.composing.Set(false)
		}
		in.typedTick = ev.Text == "`"
		clearPasteLink(&in.doc)
	case ui.InputKeyDown, ui.InputCommand:
		in.typedTick = false
	}
}

func (a *Page) visibleSuggestion(p *chatPane) string {
	if p == nil || p.editorExpanded || p.state.Busy || p.state.Blocked {
		return ""
	}
	if p.src == nil || p.src.Conv == nil || p.src.CwdProblem != nil || !p.connected || a.hub.Off(p.src.Backend) {
		return ""
	}
	if p.input.doc.Text().Len() != 0 || p.input.isComposing() {
		return ""
	}
	if len(p.att.Images) > 0 || len(p.att.Files) > 0 || p.att.Loading > 0 {
		return ""
	}
	if len(p.state.Prompts) > 0 || len(p.state.DelegatedPrompts) > 0 {
		return ""
	}
	s := strings.TrimSpace(p.state.NextSuggestion)
	if s == "" || s == p.dismissedSuggestion {
		return ""
	}
	return s
}

func (p *chatPane) acceptSuggestion(s string) {
	p.input.doc.Edit(func(e *richtext.Edit) {
		e.Replace(0, e.Text().Len(), richtext.NewText(s))
		n := e.Text().Len()
		e.FormatParagraphs(0, n, func(ps *richtext.ParagraphStyle) { *ps = richtext.ParagraphStyle{} })
		e.Select(n, n)
	})
	p.input.doc.SetTypingAttributes(richtext.Attributes{})
}

func (a *Page) handleDraftKey(p *chatPane, svc ui.Clipboard, key ui.Key, mods ui.Modifiers) bool {
	switch mods {
	case 0:
		if a.agentMentionKey(p, key) || a.slashKey(p, key) {
			return true
		}
		if p.editorExpanded && key == ui.KeyEscape {
			p.editorExpanded = false
			return true
		}
		if !p.input.isComposing() {
			if s := a.visibleSuggestion(p); s != "" {
				switch key {
				case ui.KeyTab:
					p.acceptSuggestion(s)
					return true
				case ui.KeyEscape:
					p.dismissedSuggestion = s
					return true
				}
			}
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
		case ui.KeyK:
			a.shell.Search()
			return true
		case ui.KeyB:
			a.shell.ToggleSidebar()
			return true
		case ui.KeyU:
			a.pickAttachments(false, false)
			return true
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
		if look := style.Resolve(s.Style); look.Font() == widget.Mono && look.Background().IsSet() {
			s.Style = style.Of(s.Style, style.Padding(1, 4))
		}
	}
	return spans
}

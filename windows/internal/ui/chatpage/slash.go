package chatpage

import (
	"context"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func settingsCommand(p *chatPane, text string) string {
	return comp.ResolveSettingsCommandFor(p.tool(), text, p.acts.editing != nil)
}

// 斜杠命令（同 Composer.kt 的 SlashSuggestions）：光标前那个词是「/名字」（在开头或空白后面，见 chat.SlashAt）时，输入框上方列出
// Claude Code 报的命令和 Zeta 的设置命令，按打的字过滤；上下键换选中的那条，回车、Tab 或点一下把那个词换成「/命令 」，Esc 收起（再打字又出来）。
// Claude Code 的命令是这个对话的 conv.state 报的：还没起过进程时核心给它记着的这个工作目录（或这台设备）上次那份，打开对话就有；
// 开始打 / 时让核心先把进程起好（prepareForSlash），起好后换成 Claude Code 这次报的。

type slashMenu struct {
	// chosen 是选中第几条；dismissed 是按 Esc 收起时输入框里的字（字变了再出来）。
	chosen    int
	dismissed string
	// reveal：选中的换了，把它滚进视野。
	reveal bool
	// typing：上一帧光标前是「/…」（prepareForSlash 看它从不是变成是）。
	typing bool
}

func (a *Page) suggestions(p *chatPane, text string, caret int) (chat.Slash, []chat.Command) {
	if text == p.slash.dismissed || p.src.Conv == nil {
		return chat.Slash{}, nil
	}
	state := p.state
	state.Harness = p.tool()
	s, list, ok := comp.SuggestCommands(text, caret, state, p.acts.editing == nil)
	if !ok {
		return s, nil
	}
	return s, list
}

// 只在可见正文里找命令。Markdown 标记、链接地址和折叠的日志都不占光标位置。
func (p *chatPane) slashInput() (string, int) {
	t := p.input.doc.Text()
	start, end := p.input.doc.Selection()
	if start != end || t.ParagraphStyleAt(end).CodeBlock || p.input.doc.TypingAttributes().Code {
		return "", -1
	}
	return p.input.visible, end
}

func (a *Page) slashKey(p *chatPane, key ui.Key) bool {
	switch key {
	case ui.KeyUp, ui.KeyDown, ui.KeyEnter, ui.KeyTab, ui.KeyEscape:
	default:
		return false
	}
	p.syncDraft()
	if key == ui.KeyEnter && settingsCommand(p, p.draft) != "" {
		return false
	}
	text, caret := p.slashInput()
	s, list := a.suggestions(p, text, caret)
	if len(list) == 0 {
		return false
	}
	m := &p.slash
	m.chosen = min(max(m.chosen, 0), len(list)-1)
	switch key {
	case ui.KeyUp:
		m.chosen, m.reveal = (m.chosen+len(list)-1)%len(list), true
	case ui.KeyDown:
		m.chosen, m.reveal = (m.chosen+1)%len(list), true
	case ui.KeyEscape:
		m.dismissed = text
	default:
		p.completeCommand(s, list[m.chosen].Name)
	}
	return true
}

// 仅替换命令词，保留前后文字的格式和附件。
func (p *chatPane) completeCommand(s chat.Slash, name string) {
	next, at := s.Complete(p.input.visible, name)
	r := []rune(next)
	p.input.doc.Edit(func(e *richtext.Edit) {
		end := e.Text().Len() - (len(r) - at)
		e.ReplaceString(s.Start, end, string(r[s.Start:at]), richtext.Attributes{})
		e.Select(at, at)
	})
	p.slash.chosen = 0
	p.focusInput()
	p.syncDraft()
}

const slashCommandHeight = 232

func (a *Page) slashList(p *chatPane) {
	text, caret := p.slashInput()
	a.prepareForSlash(p, text, caret)
	s, list := a.suggestions(p, text, caret)
	if len(list) == 0 {
		p.slash.chosen = 0
		return
	}
	k := widget.Of()
	m := &p.slash
	m.chosen = min(max(m.chosen, 0), len(list)-1)
	trigger := string(s.TriggerChar())
	innerShape := widget.ShapeComposer.Inner(10)
	widget.Surface{Shape: innerShape}.Paint(widget.ScrollBody().Key("slash")).Style(style.MaxHeight(slashCommandHeight), style.Margin(0, 0, 4, 0)).Label(locales.SlashCommands()).Children(func() {
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			for i, cmd := range list {
				row := slashRow(cmd, trigger, i == m.chosen)
				if i == m.chosen && m.reveal {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{})
					m.reveal = false
				}
				row.OnClick(viewstate.Action(func() { p.completeCommand(s, cmd.Name) }))
			}
		})
	})
	ui.Box().Style(style.Height(1), style.Margin(0, 6, 4, 6), style.Background(k.Divider))
}

func slashRow(cmd chat.Command, trigger string, chosen bool) ui.Element {
	k := widget.Of()
	prefix := trigger + cmd.Name
	row := ui.Column().Label(prefix).Role(ui.RoleButton).Style(style.Width(style.Fill), style.Padding(7, widget.ScrollbarGutter, 7, 6), style.Gap(1), style.Cursor(style.CursorPointer))
	var fill style.Color
	if chosen {
		fill = k.Hover
	}
	widget.Surface{Shape: widget.ShapeComposer.Inner(10), Fill: fill}.PaintInteractive(row)
	row.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(prefix).Style(style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.PrimaryText), style.SingleLine(true), style.NoShrink(true))
			if cmd.ArgumentHint != "" {
				ui.Text(cmd.ArgumentHint).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			}
		})
		if cmd.Description != "" {
			ui.Text(cmd.Description).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
		}
	})
	return row
}

// prepareForSlash：开始打斜杠命令（光标前那个词从不是变成「/…」）、对话还没接着 Claude Code 进程时，让核心先起好进程
// （conv.prepare，同手机版 Composer.kt 的 onSlashTyped）：起好后 Claude Code 报的斜杠命令和模型清单随 conv.state 推来，
// 不用等发第一条消息。一个词只问一次，接着打字、已经接着进程时不问；只认打字带来的变化，进程结束时光标正停在「/…」后面也不自己再起
// （放着的草稿不该让进程一直起着）。起不来时核心在列表里加一条「启动失败」，这里不另说。
func (a *Page) prepareForSlash(p *chatPane, text string, caret int) {
	m := &p.slash
	_, typing := chat.SlashAtFor(text, caret, p.tool())
	start := comp.ShouldPrepareForSlash(m.typing, typing, p.src.Conv != nil, clientlocales.ErrorText(p.src.CwdProblem), p.state)
	m.typing = typing
	if !start {
		return
	}
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error { return conv.Prepare(ctx) }, nil)
}

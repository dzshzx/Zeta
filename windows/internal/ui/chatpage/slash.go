package chatpage

import (
	"context"
	"unicode/utf8"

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
	// pick 是选了命令以后输入框里的字、pickAt 是光标，按键或选择候选项后写回编辑器；pick 为空是没有要填的。
	pick   string
	pickAt int
	// caret 是最后收到输入或指针事件时的光标（按字符），选中了一段时为 -1；caretText 是那时输入框里的字。
	caret     int
	caretText string
	// reveal：选中的换了，把它滚进视野。
	reveal bool
	// typing：上次收到输入时光标前是「/…」（prepareForSlash 看它从不是变成是）。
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

// caretIn 在输入事件还没更新光标时，按新文本的字符数修正刚记录的位置。
func (m *slashMenu) caretIn(text string) int {
	if m.caret < 0 {
		return -1
	}
	return m.caret + utf8.RuneCountInString(text) - utf8.RuneCountInString(m.caretText)
}

func (a *Page) slashKey(p *chatPane, tk ui.TextKey) bool {
	if tk.Mods != 0 {
		return false
	}
	switch tk.Key {
	case ui.KeyUp, ui.KeyDown, ui.KeyEnter, ui.KeyTab, ui.KeyEscape:
	default:
		return false
	}
	text := tk.Text()
	if tk.Key == ui.KeyEnter && settingsCommand(p, text) != "" {
		return false // 已经打完裸命令，回车打开页面，不再填一次补全。
	}
	s, list := a.suggestions(p, text, p.slash.caretIn(text))
	if len(list) == 0 {
		return false
	}
	m := &p.slash
	m.chosen = min(max(m.chosen, 0), len(list)-1)
	switch tk.Key {
	case ui.KeyUp:
		m.chosen, m.reveal = (m.chosen+len(list)-1)%len(list), true
	case ui.KeyDown:
		m.chosen, m.reveal = (m.chosen+1)%len(list), true
	case ui.KeyEscape:
		m.dismissed = text
	default:
		// 补全后把光标放到命令后面，继续输入参数。
		m.pick, m.pickAt = s.Complete(text, list[m.chosen].Name)
		m.chosen = 0
	}
	return true
}

func slashInsert(in *ui.TextAreaElement, p *chatPane, draft *ui.Signal[string]) {
	m := &p.slash
	if m.pick == "" {
		return
	}
	in.ReplaceText(0, utf8.RuneCountInString(draft.Peek()), m.pick)
	in.SetTextSelection(m.pickAt, m.pickAt)
	in.Focus()
	m.pick = ""
	p.draft = draft.Peek()
	saveCaret(in, p)
}

func saveCaret(in *ui.TextAreaElement, p *chatPane) {
	start, end := in.TextSelection()
	p.slash.caret, p.slash.caretText = -1, p.draft
	if start == end {
		p.slash.caret = start
	}
}

const slashCommandHeight = 232

func (a *Page) slashList(p *chatPane) {
	caret := p.slash.caretIn(p.draft)
	a.prepareForSlash(p, p.draft, caret)
	s, list := a.suggestions(p, p.draft, caret)
	if len(list) == 0 {
		p.slash.chosen = 0
		return
	}
	k := widget.Of()
	m := &p.slash
	m.chosen = min(max(m.chosen, 0), len(list)-1)
	trigger := string(s.TriggerChar())
	innerShape := widget.ShapeComposer.Inner(10)
	widget.Surface{Shape: innerShape}.Paint(ui.ScrollView().Key("slash")).Style(style.Width(style.Fill), style.MaxHeight(slashCommandHeight), style.Margin(0, 0, 4, 0)).Label(locales.SlashCommands()).Children(func() {
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			for i, cmd := range list {
				row := slashRow(cmd, trigger, i == m.chosen)
				if i == m.chosen && m.reveal {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{})
					m.reveal = false
				}
				row.OnClick(viewstate.Action(func() { m.pick, m.pickAt = s.Complete(p.draft, cmd.Name); m.chosen = 0 }))
			}
		})
	})
	ui.Box().Style(style.Height(1), style.Margin(0, 6, 4, 6), style.Background(k.Divider))
}

func slashRow(cmd chat.Command, trigger string, chosen bool) ui.Element {
	k := widget.Of()
	prefix := trigger + cmd.Name
	row := ui.Column().Label(prefix).Role(ui.RoleButton).Style(style.Width(style.Fill), style.Padding(7, 6), style.Gap(1), style.Cursor(style.CursorPointer))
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

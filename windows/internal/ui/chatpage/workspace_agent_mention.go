package chatpage

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// 只把开头的 @ 词当选择收件人的入口。单独开子代理输入框，保留主对话的草稿和附件。
func (p *chatPane) agentMentionText() string {
	if p.acts.editing != nil || !p.state.CanQuerySubagents() || !strings.HasPrefix(p.input.visible, "@") {
		return ""
	}
	text, caret := p.slashInput()
	if caret < 1 || text == p.agents.control.mention.dismissed {
		return ""
	}
	if caret > utf8.RuneCountInString(text) {
		return ""
	}
	prefix := string([]rune(text)[:caret])
	if strings.IndexFunc(prefix, unicode.IsSpace) >= 0 {
		return ""
	}
	return prefix
}

func (a *Page) mentionChoices(p *chatPane, text string, load bool) (choices []agentPanelRow, pending bool) {
	if text == "" {
		return nil, false
	}
	prefix := strings.ToLower(strings.TrimPrefix(text, "@"))
	s := &p.agents.control
	budget := 2
	for _, q := range s.queries {
		if q.pending {
			budget--
		}
	}
	// 候选身份随代理数据更新，能否发送仍逐项读取实时权限。
	if s.candidates == nil || s.candidateRev != p.crews.revision || s.candidateSession != p.state.Session {
		s.candidates = make(map[string]bool)
		for _, id := range p.state.SubagentCandidates() {
			s.candidates[id] = true
		}
		s.candidateRev, s.candidateSession = p.crews.revision, p.state.Session
	}
	ids := s.candidates
	for _, rows := range [][]agentPanelRow{p.crews.agents.active, p.crews.agents.done} {
		for _, r := range rows {
			if (!ids[r.id] && !ids[r.taskID]) || !strings.Contains(strings.ToLower(r.name), prefix) {
				continue
			}
			id := r.id
			if load && budget > 0 && a.queryAgent(p, id) {
				budget--
			}
			q := s.queries[id]
			if q != nil && q.pending {
				pending = true
			}
			if p.agentControls(id).CanSend {
				choices = append(choices, r)
			}
		}
	}
	return choices, pending
}

func (a *Page) chooseAgent(p *chatPane, text string, r agentPanelRow) {
	if text == "" || text != p.agentMentionText() || !p.agentControls(r.id).CanSend {
		return
	}
	p.input.doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(0, utf8.RuneCountInString(text), "", richtext.Attributes{})
		e.Select(0, 0)
	})
	p.syncDraft()
	p.agents.control.mention = slashMenu{}
	p.agents.control.focus = r.id
	a.workspaceAgent(p, r.id, true)
}

func (a *Page) agentMentionKey(p *chatPane, key ui.Key) bool {
	switch key {
	case ui.KeyUp, ui.KeyDown, ui.KeyEscape, ui.KeyEnter, ui.KeyTab:
	default:
		return false
	}
	text := p.agentMentionText()
	choices, pending := a.mentionChoices(p, text, false)
	if len(choices) == 0 && !pending {
		return false
	}
	m := &p.agents.control.mention
	if key == ui.KeyEscape {
		m.dismissed = p.input.visible
		return true
	}
	if len(choices) == 0 {
		return true
	}
	m.chosen = min(m.chosen, len(choices)-1)
	switch key {
	case ui.KeyUp:
		m.chosen, m.reveal = (m.chosen+len(choices)-1)%len(choices), true
	case ui.KeyDown:
		m.chosen, m.reveal = (m.chosen+1)%len(choices), true
	default:
		a.chooseAgent(p, text, choices[m.chosen])
	}
	return true
}

func (a *Page) agentMentions(p *chatPane) {
	m := &p.agents.control.mention
	type state struct {
		text            string
		chosen          int
		version, agents uint64
	}
	chatBranch(func() state {
		t := p.agentMentionText()
		if t == "" {
			return state{}
		}
		return state{t, m.chosen, p.agents.control.version, p.crews.revision}
	}, func() {
		text := p.agentMentionText()
		choices, pending := a.mentionChoices(p, text, true)
		if len(choices) == 0 {
			m.chosen = 0
			if pending {
				widget.Footnote(locales.CommonLoading()).Style(style.Padding(4, 8))
			}
			return
		}
		m.chosen = min(m.chosen, len(choices)-1)
		k := widget.Of()
		widget.ScrollBody().Key("agent-mentions").Style(style.MaxHeight(slashCommandHeight)).Label(locales.WsAgentMention()).Children(func() {
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				for i, r := range choices {
					b := ui.ButtonBase().Label(locales.WsAgentSendTo(r.name)).KeepFocus().Style(style.Width(style.Fill), style.Justify(style.Start), style.Align(style.Center), style.Gap(8), style.Padding(7, widget.ScrollbarGutter, 7, 8), style.Cursor(style.CursorPointer))
					var fill style.Color
					if i == m.chosen {
						fill = k.Hover
						if m.reveal {
							b.ScrollIntoView(ui.ScrollIntoViewOptions{})
							m.reveal = false
						}
					}
					widget.Surface{Shape: widget.ShapeControl, Fill: fill}.PaintInteractive(b)
					b.OnClick(viewstate.Action(func() { a.chooseAgent(p, text, r) }))
					b.Children(func() {
						agentAvatar(r.id, 18)
						ui.Text(r.name).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
						ui.Text(r.status).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
					})
				}
			})
		})
	})
}

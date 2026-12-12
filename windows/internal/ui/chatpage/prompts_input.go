package chatpage

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// questionPromptState 是多题问答卡片的填写与步骤状态。
type questionPromptState struct {
	answers []questionAnswer
	active  int
}

func newQuestionPromptState(count int) *questionPromptState {
	return &questionPromptState{answers: make([]questionAnswer, count)}
}

// questionAnswer 是一个问题的作答：选中的选项、自己写的（「其他」）和备注。
type questionAnswer struct {
	skipped bool
	chosen  []string
	otherOn bool
	other   string
	notes   string
}

// text 是交回去的回答：多选按选项的顺序用 ", " 连起来，自己写的排在最后。
func (qa *questionAnswer) text(q prompt.Question) string {
	var parts []string
	for _, o := range q.Options {
		if slices.Contains(qa.chosen, o.Label) && (q.MultiSelect || !qa.otherOn) {
			parts = append(parts, o.Label)
		}
	}
	if own := strings.TrimSpace(qa.other); qa.otherOn && own != "" {
		parts = append(parts, own)
	}
	return strings.Join(parts, ", ")
}

func (s *questionPromptState) activeIndex(count int) int {
	if s.active < 0 || s.active >= count {
		s.active = 0
	}
	return s.active
}

func (s *questionPromptState) isComplete(qs []prompt.Question) bool {
	for i, q := range qs {
		if !s.answers[i].skipped && s.answers[i].text(q) == "" {
			return false
		}
	}
	return true
}

func (s *questionPromptState) showNext(qs []prompt.Question) bool {
	return len(qs) > 1 && !s.isComplete(qs) && s.activeIndex(len(qs)) < len(qs)-1
}

// advance 跳到下一道还没答的题；后面都答过了就切到紧邻的下一题。
func (s *questionPromptState) advance(qs []prompt.Question) {
	cur := s.activeIndex(len(qs))
	if cur+1 >= len(qs) {
		return
	}
	next := cur + 1
	for i := cur + 1; i < len(qs); i++ {
		if !s.answers[i].skipped && s.answers[i].text(qs[i]) == "" {
			next = i
			break
		}
	}
	s.active = next
}

func (qa *questionAnswer) selectOption(q prompt.Question, label string) {
	qa.skipped = false
	on := slices.Contains(qa.chosen, label) && (q.MultiSelect || !qa.otherOn)
	switch {
	case !q.MultiSelect:
		qa.chosen, qa.otherOn = []string{label}, false
	case on:
		qa.chosen = slices.DeleteFunc(qa.chosen, func(s string) bool { return s == label })
	default:
		qa.chosen = append(qa.chosen, label)
	}
}

func (qa *questionAnswer) toggleOther(q prompt.Question) {
	qa.skipped = false
	qa.otherOn = !q.MultiSelect || !qa.otherOn
	if !q.MultiSelect {
		qa.chosen = nil
	}
}

// replies 是各题的回答和备注（问题 → 回答），没答的不列。
func (s *questionPromptState) replies(qs []prompt.Question) (map[string]string, map[string]string) {
	replies, notes := map[string]string{}, map[string]string{}
	for i, q := range qs {
		if s.answers[i].skipped {
			continue
		}
		if text := s.answers[i].text(q); text != "" {
			replies[cmp.Or(q.AnswerKey, q.Question)] = text
		}
		if n := strings.TrimSpace(s.answers[i].notes); n != "" {
			notes[q.Question] = n
		}
	}
	return replies, notes
}

// questionCard 是 AskUserQuestion（QuestionSheet）：多题时单题聚焦配顶部步骤切换，每题选一个或几个，也可以自己写；
// 带预览的单选题显示选中那项的预览、能写备注；支持讨论时可先不答直接回到对话聊。
func (a *Page) questionCard(c *ui.Context, p *chatPane, pr prompt.Prompt, qsState *questionPromptState) {
	f := p.formFor(pr)
	k := widget.Of(c)
	qs := pr.Questions
	activeIdx := qsState.activeIndex(len(qs))
	complete := qsState.isComplete(qs)
	activeQ := qs[activeIdx]
	activeAnswered := qsState.answers[activeIdx].text(activeQ) != ""
	showNext := qsState.showNext(qs)
	answers, notes := qsState.replies(qs)

	var right func()
	maxBody := float32(540)
	if pr.AsyncQuestion {
		if f.minimized {
			widget.DockTray(c, func() {
				ui.ButtonBase(c.Key("expandQuestions")).FillWidth().AlignItems(ui.Center).Gap(10).Padding(10, 16).Cursor(ui.CursorPointer).Expanded(false).Label(locales.NotifyQuestions()).OnClick(func() { f.minimized = false }).Children(func() {
					ui.Text(c, locales.NotifyQuestions()).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
					ui.Text(c, activeQ.Question).Grow(1).MinWidth(0).MaxLines(1).FontSize(widget.SizeBodyM).TextColor(k.Text)
					ui.Icon(c, widget.IconChevronUp).Size(16, 16).TextColor(k.Tertiary)
				})
			})
			return
		}
		right = func() {
			widget.FlatButtonTip(c, widget.IconChevronDown, locales.ChatCollapse(), widget.FlatMD, widget.FlatIconMD, 7).OnClick(func() { f.minimized = true })
		}
		_, height := c.Size()
		maxBody = min(maxBody, max(84, height*0.33))
	}
	widget.PanelWithAction(c, locales.PromptQuestionTitle(), "", maxBody, right, func() {
		if len(qs) > 1 {
			questionStepBar(c, qs, qsState)
		}
		ui.Column(c.Key("question/" + strconv.Itoa(activeIdx))).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(4).Padding(10, widget.DialogPadding, 6, widget.DialogPadding).Children(func() {
				ui.Text(c, activeQ.Question).FontSize(widget.SizeBodyL).TextColor(k.Text)
				if activeQ.MultiSelect {
					widget.Tag(c, locales.PromptQuestionMultiHint(), widget.StatusNeutral).AlignSelf(ui.Start)
				}
			})
			questionOptions(c, activeQ, &qsState.answers[activeIdx], a.wrapLines())
		})
		if !pr.NoClarify {
			clarify := ui.Text(c, locales.PromptQuestionClarify()).FontSize(widget.SizeBodyS).TextColor(k.PrimaryText).
				Padding(12, widget.DialogPadding).Cursor(ui.CursorPointer).Role(ui.RoleButton)
			if !f.sending {
				clarify.OnClick(func() {
					a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyClarify, Answers: answers, Notes: notes})
				})
			}
		}
	}, func() {
		cardButton(c, locales.PromptQuestionSkip(), false, f.sending, func() {
			if pr.AsyncQuestion {
				qsState.answers[activeIdx] = questionAnswer{skipped: true}
				for i, q := range qs {
					if !qsState.answers[i].skipped && qsState.answers[i].text(q) == "" {
						qsState.active = i
						return
					}
				}
				if selected, _ := qsState.replies(qs); len(selected) > 0 {
					a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyAnswer, Answers: selected})
					return
				}
			}
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyDeny})
		})
		if showNext {
			cardButton(c, locales.PromptQuestionNext(), true, f.sending || !activeAnswered, func() {
				qsState.advance(qs)
			})
			return
		}
		cardButton(c, locales.PromptQuestionSubmit(), true, f.sending || !complete, func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyAnswer, Answers: answers, Notes: notes})
		})
	})
}

// questionStepBar 画多题问答顶部的紧凑步骤切换栏：优先显示题目的 header，没有时显示「第 N 题」。
func questionStepBar(c *ui.Context, qs []prompt.Question, s *questionPromptState) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().Padding(4, widget.DialogPadding, 4, widget.DialogPadding).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			for i, q := range qs {
				idx := i
				label := strings.TrimSpace(q.Header)
				if label == "" {
					label = locales.PromptQuestionStep(idx + 1)
				}
				widget.FilterChip(c.Key("step/"+strconv.Itoa(idx)), label, idx == s.active).
					OnClick(func() { s.active = idx })
			}
		})
		ui.Text(c, strconv.Itoa(s.active+1)+" / "+strconv.Itoa(len(qs))).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Shrink(0)
	})
}

// questionOptions 是一个问题的选项：单选题点一项换成它，多选题各项开关；最后一项「其他」是自己写。
func questionOptions(c *ui.Context, q prompt.Question, qa *questionAnswer, wrapLines bool) {
	mark := widget.MarkRadio
	if q.MultiSelect {
		mark = widget.MarkCheck
	}
	for i, o := range q.Options {
		on := slices.Contains(qa.chosen, o.Label) && (q.MultiSelect || !qa.otherOn)
		badge := ""
		if o.Recommended {
			badge = locales.PromptQuestionRecommended()
		}
		label := o.Label
		widget.ChoiceWithBadge(c.Key("option/"+strconv.Itoa(i)), o.DisplayTitle(), o.DisplayDetail(), badge, mark, on).OnClick(func() {
			qa.selectOption(q, label)
		})
	}
	otherHint := ""
	if !qa.otherOn {
		otherHint = locales.PromptOtherInput()
	}
	widget.Choice(c.Key("other"), locales.PromptOther(), otherHint, mark, qa.otherOn).OnClick(func() {
		qa.toggleOther(q)
	})
	field := func(key string, value *string, label, hint string, lines int) {
		ui.Box(c).FillWidth().Padding(0, widget.DialogPadding).Children(func() {
			widget.LineInput(c.Key(key), value, lines).Placeholder(hint).Label(label)
		})
	}
	if qa.otherOn {
		field("other-text", &qa.other, locales.PromptOtherInput(), locales.PromptOtherInput(), 4)
		return
	}
	if q.MultiSelect || len(qa.chosen) == 0 {
		return
	}
	i := slices.IndexFunc(q.Options, func(o prompt.Option) bool { return o.Label == qa.chosen[0] })
	if i >= 0 && q.Options[i].Preview != nil {
		detailBlock(c, *q.Options[i].Preview, wrapLines)
	}
	if q.TakesNotes {
		field("notes", &qa.notes, locales.PromptNotes(), locales.PromptNotesPlaceholder(), 3)
	}
}

// elicitPromptState 是 MCP 表单的填写与字段报错状态。
type elicitPromptState struct {
	// values、errors 是 MCP 表单各项填的（键 → 输入框里的字，多选是选中的各值）和核心说不对的原因。
	values map[string][]string
	// texts 是表单里输入框的字（键 → 字），输入框直接改它；交出去时并进 values。
	texts  map[string]*string
	errors map[string]string
}

func newElicitPromptState(fields []prompt.Field) *elicitPromptState {
	es := &elicitPromptState{
		values: map[string][]string{},
		texts:  map[string]*string{},
		errors: map[string]string{},
	}
	for _, field := range fields {
		es.values[field.Key] = slices.Clone(field.Default)
	}
	return es
}

func (s *elicitPromptState) set(key string, vals []string) {
	s.values[key] = vals
	delete(s.errors, key)
}

func (s *elicitPromptState) toggleChoice(field prompt.Field, value string) {
	cur := s.values[field.Key]
	on := slices.Contains(cur, value)
	switch {
	case field.Kind == prompt.FieldSingle:
		s.set(field.Key, []string{value})
	case on:
		s.set(field.Key, slices.DeleteFunc(slices.Clone(cur), func(v string) bool { return v == value }))
	default:
		s.set(field.Key, append(slices.Clone(cur), value))
	}
}

func (s *elicitPromptState) textPtr(key string) *string {
	text := s.texts[key]
	if text == nil {
		text = new(string)
		if value := s.values[key]; len(value) > 0 {
			*text = value[0]
		}
		s.texts[key] = text
	}
	return text
}

func (s *elicitPromptState) clearError(key string) {
	delete(s.errors, key)
}

func (s *elicitPromptState) requiredFilled(fields []prompt.Field) bool {
	for _, field := range fields {
		if !field.Required || field.Kind == prompt.FieldToggle {
			continue
		}
		if t := s.texts[field.Key]; t != nil {
			if strings.TrimSpace(*t) == "" {
				return false
			}
			continue
		}
		filled := false
		for _, v := range s.values[field.Key] {
			if strings.TrimSpace(v) != "" {
				filled = true
				break
			}
		}
		if !filled {
			return false
		}
	}
	return true
}

func (s *elicitPromptState) submitValues(include bool) map[string][]string {
	if !include {
		return nil
	}
	out := make(map[string][]string, len(s.values)+len(s.texts))
	for k, v := range s.values {
		out[k] = slices.Clone(v)
	}
	for k, text := range s.texts {
		out[k] = []string{*text}
	}
	return out
}

func (s *elicitPromptState) applyError(err error) bool {
	var problems chat.FormError
	if !errors.As(err, &problems) {
		return false
	}
	s.errors = problems
	return true
}

// elicitCard 是 MCP 服务器的表单（逐项填，核心核对，不对的原因写在那一项下面）或网址（去网页上做，点「打开网页」算同意），
// 照手机版的 ElicitationSheet。
func (a *Page) elicitCard(c *ui.Context, p *chatPane, pr prompt.Prompt, es *elicitPromptState) {
	k := widget.Of(c)
	f := &p.form
	title := locales.PromptElicitForm(pr.Server)
	if pr.URL != "" {
		title = locales.PromptElicitUrl(pr.Server)
	}
	widget.Panel(c, title, pr.Message, 520, func() {
		if pr.URL != "" {
			ui.Text(c, pr.URL).FontSize(widget.SizeBodyS).TextColor(k.PrimaryText).Selectable().TextAlign(ui.Center).FillWidth().
				Padding(0, widget.DialogPadding)
		}
		for _, field := range pr.Fields {
			ui.Column(c.Key("field/" + field.Key)).FillWidth().Children(func() { elicitField(c, field, es) })
		}
	}, func() {
		cardButton(c, locales.PromptDecline(), false, f.sending, func() { a.elicit(p, pr, prompt.ElicitDecline, false) })
		if pr.URL != "" {
			cardButton(c, locales.PromptOpenPage(), true, f.sending, func() {
				c.OpenURL(pr.URL)
				a.elicit(p, pr, prompt.ElicitAccept, false)
			})
			return
		}
		cardButton(c, locales.PromptSubmit(), true, f.sending || !es.requiredFilled(pr.Fields), func() {
			a.elicit(p, pr, prompt.ElicitAccept, true)
		})
	})
}

// elicitField 是表单的一项：开关是开关行，单选、多选是选项行，别的是输入框；核心说不对时原因写在下面。
func elicitField(c *ui.Context, field prompt.Field, es *elicitPromptState) {
	k := widget.Of(c)
	title := field.Title
	if title == "" {
		title = field.Key
	}
	if field.Required {
		title += " *"
	}
	value := es.values[field.Key]
	switch field.Kind {
	case prompt.FieldToggle:
		on := len(value) > 0 && value[0] == "true"
		widget.Choice(c.Key("toggle"), title, field.Description, widget.MarkSwitch, on).
			OnClick(func() { es.set(field.Key, []string{strconv.FormatBool(!on)}) })
	case prompt.FieldSingle, prompt.FieldMulti:
		ui.Row(c).Padding(10, widget.DialogPadding, 4, widget.DialogPadding).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
			if field.Kind == prompt.FieldMulti {
				widget.Tag(c, locales.PromptQuestionMultiHint(), widget.StatusNeutral)
			}
		})
		mark := widget.MarkRadio
		if field.Kind == prompt.FieldMulti {
			mark = widget.MarkCheck
		}
		for i, ch := range field.Choices {
			on := slices.Contains(value, ch.Value)
			val := ch.Value
			widget.Choice(c.Key("choice/"+strconv.Itoa(i)), ch.Label, "", mark, on).OnClick(func() {
				es.toggleChoice(field, val)
			})
		}
		if field.Description != "" {
			ui.Text(c, field.Description).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(0, widget.DialogPadding)
		}
	default:
		text := es.textPtr(field.Key)
		ui.Column(c).FillWidth().Gap(6).Padding(4, widget.DialogPadding, 0, widget.DialogPadding).Children(func() {
			ui.Text(c, title).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
			hint := field.Description
			if hint == "" {
				hint = title
			}
			input := widget.LineInput(c.Key("text"), text, 1).Placeholder(hint).Label(title)
			if input.Changed() {
				es.clearError(field.Key)
			}
		})
	}
	if why := es.errors[field.Key]; why != "" {
		ui.Box(c).FillWidth().Padding(2, widget.DialogPadding, 4, widget.DialogPadding).Children(func() {
			widget.InlineError(c, why)
		})
	}
}

// elicit 交回对 MCP 表单、网址的回应；表单有几项不对时把原因写到各项下面，表单留着。
func (a *Page) elicit(p *chatPane, pr prompt.Prompt, action prompt.ElicitAction, includeValues bool) {
	p.form.sending = true
	p.failed = nil
	id := pr.RequestID
	var values map[string][]string
	if p.form.elicit != nil {
		values = p.form.elicit.submitValues(includeValues)
	}
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Elicit(ctx, id, action, values)
	}, func(err error) {
		if p.form.id == id {
			p.form.sending = false
			if p.form.elicit != nil && p.form.elicit.applyError(err) {
				return
			}
		}
		p.fail(err)
	})
}

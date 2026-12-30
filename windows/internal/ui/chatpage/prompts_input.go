package chatpage

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type questionPromptState struct {
	answers []questionAnswer
	active  int
}

func newQuestionPromptState(count int) *questionPromptState {
	return &questionPromptState{answers: make([]questionAnswer, count)}
}

type questionAnswer struct {
	skipped bool
	chosen  []string
	otherOn bool
	other   string
	notes   string
}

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
func (a *Page) questionCard(p *chatPane, pr prompt.Prompt, qsState *questionPromptState) {
	c := ui.Current()
	f := p.formFor(pr)
	k := widget.Of()
	qs := pr.Questions
	activeIdx := qsState.activeIndex(len(qs))
	activeQ := qs[activeIdx]

	button := func(label string, primary bool, disabled func() bool, do func()) {
		promptButton(label, primary, disabled, do, !pr.AsyncQuestion)
	}
	var right func()
	maxBody := float32(540)
	if pr.AsyncQuestion {
		if f.minimized || p.editorExpanded {
			widget.DockTray(func() {
				ui.ButtonBase().Key("expandQuestions").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10), style.Padding(10, 16), widget.PointerCursor()).Expanded(false).Label(locales.NotifyQuestions()).OnClick(viewstate.Action(func() { p.editorExpanded = false; f.minimized = false })).Children(func() {
					ui.Text(locales.NotifyQuestions()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary))
					ui.Text(activeQ.Question).Style(style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.FontSize(widget.SizeBodyM), style.TextColor(k.Text))
					ui.Icon(widget.IconChevronUp).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary))
				})
			})
			return
		}
		right = func() {
			widget.FlatButtonTip(widget.IconChevronDown, locales.ChatCollapse(), widget.FlatMD, 7).OnClick(viewstate.Action(func() { f.minimized = true }))
		}
		height := c.Size().Peek().Height
		maxBody = min(maxBody, max(84, height*0.33))
	}
	summary := ""
	if pr.IsDelegated() {
		summary = delegatedSourceLine(pr, c.Locale())
	}
	widget.PanelWithAction(locales.PromptQuestionTitle(), summary, maxBody, right, func() {
		delegatedScopeRow(pr, [4]float32{2, widget.DialogPadding, 2, widget.DialogPadding})
		if len(qs) > 1 {
			questionStepBar(qs, qsState)
		}
		ui.Column().Key("question/" + strconv.Itoa(activeIdx)).Style(style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Padding(10, widget.DialogPadding, 6, widget.DialogPadding)).Children(func() {
				ui.Text(activeQ.Question).Style(style.FontSize(widget.SizeBodyL), style.TextColor(k.Text))
				if activeQ.MultiSelect {
					widget.Tag(locales.PromptQuestionMultiHint(), widget.StatusNeutral).Style(style.AlignSelf(style.Start))
				}
			})
			qa := &qsState.answers[activeIdx]
			chatBranch(func() struct {
				chosen string
				other  bool
			} {
				return struct {
					chosen string
					other  bool
				}{strings.Join(qa.chosen, "\x00"), qa.otherOn}
			}, func() { questionOptions(activeQ, qa, a.wrapLines()) })
		})
		if !pr.NoClarify {
			widget.TextButton(locales.PromptQuestionClarify()).
				Style(style.AlignSelf(style.Start), style.Margin(4, 0, 4, widget.DialogPadding-widget.TextButtonPadX)).
				Disabled(f.sending).
				OnClick(viewstate.Action(func() {
					answers, notes := qsState.replies(qs)
					a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyClarify, Answers: answers, Notes: notes})
				}))
		}
	}, func() {
		button(locales.PromptQuestionSkip(), false, func() bool { return f.sending }, func() {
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
		ui.Show(viewstate.Bind(func() bool { return qsState.showNext(qs) }), func() {
			button(locales.PromptQuestionNext(), true, func() bool { return f.sending || qsState.answers[activeIdx].text(activeQ) == "" }, func() {
				qsState.advance(qs)
			})
		}, func() {
			button(locales.PromptQuestionSubmit(), true, func() bool { return f.sending || !qsState.isComplete(qs) }, func() {
				answers, notes := qsState.replies(qs)
				a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyAnswer, Answers: answers, Notes: notes})
			})
		})
	})
}

func questionStepBar(qs []prompt.Question, s *questionPromptState) {
	k := widget.Of()
	ui.Row().Style(style.Width(style.Fill), style.Padding(4, widget.DialogPadding, 4, widget.DialogPadding), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
			for i, q := range qs {
				idx := i
				label := strings.TrimSpace(q.Header)
				if label == "" {
					label = locales.PromptQuestionStep(idx + 1)
				}
				widget.FilterChip(label, idx == s.active).Key("step/" + strconv.Itoa(idx)).
					OnClick(viewstate.Action(func() { s.active = idx }))
			}
		})
		ui.Text(strconv.Itoa(s.active+1)+" / "+strconv.Itoa(len(qs))).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.NoShrink(true))
	})
}

func questionOptions(q prompt.Question, qa *questionAnswer, wrapLines bool) {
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
		widget.ChoiceWithBadge(o.DisplayTitle(), o.DisplayDetail(), badge, mark, on).Key("option/" + strconv.Itoa(i)).OnClick(viewstate.Action(func() {
			qa.selectOption(q, label)
		}))
	}
	otherHint := ""
	if !qa.otherOn {
		otherHint = locales.PromptOtherInput()
	}
	widget.Choice(locales.PromptOther(), otherHint, mark, qa.otherOn).Key("other").OnClick(viewstate.Action(func() {
		qa.toggleOther(q)
	}))
	field := func(key string, value *string, label, hint string, lines int) {
		ui.Box().Style(style.Width(style.Fill), style.Padding(0, widget.DialogPadding)).Children(func() {
			widget.LineInput(value, lines, hint).Label(label)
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
		detailBlock(*q.Options[i].Preview, wrapLines)
	}
	if q.TakesNotes {
		field("notes", &qa.notes, locales.PromptNotes(), locales.PromptNotesPlaceholder(), 3)
	}
}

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

// elicitFields 返回征询表单的字段清单：优先使用核心已解析好的 Fields，缺失时从 RequestedSchema（JSON Schema）兜底解析。
func elicitFields(pr prompt.Prompt) []prompt.Field {
	if len(pr.Fields) > 0 {
		return pr.Fields
	}
	return parseElicitSchema(pr.RequestedSchema)
}

func parseElicitSchema(raw json.RawMessage) []prompt.Field {
	if len(raw) == 0 {
		return nil
	}
	var doc struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Properties) == 0 {
		return nil
	}
	keys := slices.Sorted(maps.Keys(doc.Properties))
	out := make([]prompt.Field, 0, len(keys))
	for _, key := range keys {
		var prop struct {
			Type        string   `json:"type"`
			Title       string   `json:"title"`
			Description string   `json:"description"`
			Format      string   `json:"format"`
			Enum        []string `json:"enum"`
			EnumNames   []string `json:"enumNames"`
			OneOf       []struct {
				Const string `json:"const"`
				Title string `json:"title"`
			} `json:"oneOf"`
			Items *struct {
				Enum  []string `json:"enum"`
				AnyOf []struct {
					Const string `json:"const"`
					Title string `json:"title"`
				} `json:"anyOf"`
			} `json:"items"`
			Default   json.RawMessage `json:"default"`
			Minimum   *float64        `json:"minimum"`
			Maximum   *float64        `json:"maximum"`
			MinItems  *float64        `json:"minItems"`
			MaxItems  *float64        `json:"maxItems"`
			MinLength *int            `json:"minLength"`
			MaxLength *int            `json:"maxLength"`
		}
		if json.Unmarshal(doc.Properties[key], &prop) != nil {
			continue
		}
		f := prompt.Field{
			Key:         key,
			Title:       cmp.Or(prop.Title, key),
			Description: prop.Description,
			Required:    slices.Contains(doc.Required, key),
			Format:      prop.Format,
			Min:         cmp.Or(prop.Minimum, prop.MinItems),
			Max:         cmp.Or(prop.Maximum, prop.MaxItems),
			MinLength:   prop.MinLength,
			MaxLength:   prop.MaxLength,
		}
		switch prop.Type {
		case "boolean":
			f.Kind = prompt.FieldToggle
			var b bool
			if json.Unmarshal(prop.Default, &b) == nil {
				f.Default = []string{strconv.FormatBool(b)}
			}
		case "integer":
			f.Kind = prompt.FieldInteger
		case "number":
			f.Kind = prompt.FieldNumber
		case "array":
			f.Kind = prompt.FieldMulti
			if prop.Items != nil {
				for _, v := range prop.Items.Enum {
					f.Choices = append(f.Choices, prompt.Choice{Value: v, Label: v})
				}
				for _, o := range prop.Items.AnyOf {
					f.Choices = append(f.Choices, prompt.Choice{Value: o.Const, Label: cmp.Or(o.Title, o.Const)})
				}
			}
			var arr []string
			if json.Unmarshal(prop.Default, &arr) == nil {
				f.Default = arr
			}
		default:
			if len(prop.OneOf) > 0 {
				f.Kind = prompt.FieldSingle
				for _, o := range prop.OneOf {
					f.Choices = append(f.Choices, prompt.Choice{Value: o.Const, Label: cmp.Or(o.Title, o.Const)})
				}
			} else if len(prop.Enum) > 0 {
				f.Kind = prompt.FieldSingle
				for i, v := range prop.Enum {
					lbl := v
					if i < len(prop.EnumNames) && prop.EnumNames[i] != "" {
						lbl = prop.EnumNames[i]
					}
					f.Choices = append(f.Choices, prompt.Choice{Value: v, Label: lbl})
				}
			} else {
				f.Kind = prompt.FieldText
			}
		}
		if len(f.Default) == 0 && len(prop.Default) > 0 {
			var s string
			if json.Unmarshal(prop.Default, &s) == nil {
				f.Default = []string{s}
			} else if n, err := strconv.ParseFloat(strings.TrimSpace(string(prop.Default)), 64); err == nil {
				f.Default = []string{strconv.FormatFloat(n, 'f', -1, 64)}
			}
		}
		out = append(out, f)
	}
	return out
}

func fieldConstraintHint(field prompt.Field) string {
	var parts []string
	if field.Format != "" {
		parts = append(parts, field.Format)
	}
	if field.Min != nil && field.Max != nil {
		parts = append(parts, strconv.FormatFloat(*field.Min, 'f', -1, 64)+".."+strconv.FormatFloat(*field.Max, 'f', -1, 64))
	} else if field.Min != nil {
		parts = append(parts, ">="+strconv.FormatFloat(*field.Min, 'f', -1, 64))
	} else if field.Max != nil {
		parts = append(parts, "<="+strconv.FormatFloat(*field.Max, 'f', -1, 64))
	}
	if field.MinLength != nil && field.MaxLength != nil {
		parts = append(parts, strconv.Itoa(*field.MinLength)+".."+strconv.Itoa(*field.MaxLength))
	} else if field.MinLength != nil {
		parts = append(parts, ">="+strconv.Itoa(*field.MinLength))
	} else if field.MaxLength != nil {
		parts = append(parts, "<="+strconv.Itoa(*field.MaxLength))
	}
	return strings.Join(parts, " · ")
}

// elicitCard 是 MCP/ACP 结构化表单（支持 JSON Schema 字段约束，核心核对并将错误标在对应项下方）或网址授权卡，
// 照手机版的 ElicitationSheet。
func (a *Page) elicitCard(p *chatPane, pr prompt.Prompt, es *elicitPromptState) {
	c := ui.Current()
	k := widget.Of()
	f := &p.form
	fields := elicitFields(pr)
	title := locales.PromptElicitForm(pr.Server)
	if pr.URL != "" && len(fields) == 0 {
		title = locales.PromptElicitUrl(pr.Server)
	}
	summary := pr.Message
	if pr.IsDelegated() {
		from := delegatedSourceLine(pr, c.Locale())
		if summary != "" {
			summary = from + "\n" + summary
		} else {
			summary = from
		}
	}
	widget.Panel(title, summary, 520, func() {
		delegatedScopeRow(pr, [4]float32{2, widget.DialogPadding, 2, widget.DialogPadding})
		if pr.URL != "" {
			ui.Box().Style(style.Width(style.Fill), style.Padding(0, widget.DialogPadding)).Children(func() {
				row := ui.Row().Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(10), style.Align(style.Center))
				widget.Surface{Shape: widget.ShapeBlock, Fill: k.NestedBlock}.Paint(row).Children(func() {
					ui.Icon(widget.IconLink).Style(style.Width(15), style.Height(15), style.TextColor(k.Secondary), style.NoShrink(true))
					ui.Text(pr.URL).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.PrimaryText), style.Grow(1), style.MinWidth(0)).Selectable()
					if len(fields) > 0 {
						widget.SmallButton(locales.PromptOpenPage()).OnClick(func() { c.OpenURL(pr.URL) })
					}
				})
			})
		}
		for _, field := range fields {
			ui.Column().Key("field/" + field.Key).Style(style.Width(style.Fill)).Children(func() {
				chatBranch(func() string { return strings.Join(es.values[field.Key], "\x00") }, func() { elicitField(field, es) })
			})
		}
	}, func() {
		cardButton(locales.PromptDecline(), false, f.sending, func() { a.elicit(p, pr, prompt.ElicitDecline, false) })
		if pr.URL != "" && len(fields) == 0 {
			cardButton(locales.PromptOpenPage(), true, f.sending, func() {
				c.OpenURL(pr.URL)
				a.elicit(p, pr, prompt.ElicitAccept, false)
			})
			return
		}
		cardButtonWhen(locales.PromptSubmit(), true, func() bool { return f.sending || !es.requiredFilled(fields) }, func() {
			a.elicit(p, pr, prompt.ElicitAccept, true)
		})
	})
}

func elicitField(field prompt.Field, es *elicitPromptState) {
	k := widget.Of()
	title := field.Title
	if title == "" {
		title = field.Key
	}
	if field.Required {
		title += " *"
	}
	constraint := fieldConstraintHint(field)
	value := es.values[field.Key]
	switch field.Kind {
	case prompt.FieldToggle:
		on := len(value) > 0 && value[0] == "true"
		ui.Box().Style(style.Width(style.Fill), style.Padding(4, widget.DialogPadding, 0, widget.DialogPadding)).Children(func() {
			box := ui.Box().Style(style.Width(style.Fill), style.Overflow(style.Clip))
			widget.Surface{Shape: widget.ShapeBlock, Fill: k.NestedBlock}.Paint(box).Children(func() {
				widget.Choice(title, field.Description, widget.MarkSwitch, on).Key("toggle").
					Style(style.Padding(10, 12)).
					OnClick(viewstate.Action(func() { es.set(field.Key, []string{strconv.FormatBool(!on)}) }))
			})
		})
	case prompt.FieldSingle, prompt.FieldMulti:
		ui.Row().Style(style.Padding(10, widget.DialogPadding, 4, widget.DialogPadding), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary))
			if field.Kind == prompt.FieldMulti {
				widget.Tag(locales.PromptQuestionMultiHint(), widget.StatusNeutral)
			}
			if constraint != "" {
				widget.Tag(constraint, widget.StatusNeutral)
			}
		})
		mark := widget.MarkRadio
		if field.Kind == prompt.FieldMulti {
			mark = widget.MarkCheck
		}
		for i, ch := range field.Choices {
			on := slices.Contains(value, ch.Value)
			val := ch.Value
			widget.Choice(ch.Label, "", mark, on).Key("choice/" + strconv.Itoa(i)).OnClick(viewstate.Action(func() {
				es.toggleChoice(field, val)
			}))
		}
		if field.Description != "" {
			ui.Text(field.Description).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(0, widget.DialogPadding))
		}
	default:
		text := es.textPtr(field.Key)
		ui.Column().Style(style.Width(style.Fill), style.Gap(6), style.Padding(4, widget.DialogPadding, 0, widget.DialogPadding)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary))
				if constraint != "" {
					widget.Tag(constraint, widget.StatusNeutral)
				}
			})
			hint := field.Description
			if hint == "" {
				hint = cmp.Or(constraint, title)
			}
			input := widget.LineInput(text, 1, hint).Label(title)
			input.OnChange(viewstate.Action(func() {
				es.clearError(field.Key)
			}))
		})
	}
	chatBranch(func() string { return es.errors[field.Key] }, func() {
		if why := es.errors[field.Key]; why != "" {
			ui.Box().Style(style.Width(style.Fill), style.Padding(2, widget.DialogPadding, 4, widget.DialogPadding)).Children(func() {
				widget.InlineError(why)
			})
		}
	})
}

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

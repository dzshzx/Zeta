package chatpage

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// promptForm 是确认、提问对话框里填的东西，跟着一个请求（id），换了请求就重来。
// 只有明确点按钮才算回应，换会话、点别处都不替用户做决定（同手机版）。
type promptForm struct {
	id       string
	feedback string
	// remember：勾了「以后不再询问」，允许时按 Claude Code 给的建议记下来。
	remember bool
	// planMode 是批准计划以后的权限模式。
	planMode       string
	answers        []questionAnswer
	activeQuestion int
	// values、errors 是 MCP 表单各项填的（键 → 输入框里的字，多选是选中的各值）和核心说不对的原因。
	values map[string][]string
	// texts 是表单里输入框的字（键 → 字），输入框直接改它；交出去时并进 values。
	texts  map[string]*string
	errors map[string]string
	// sending：回应发出去了，等核心收起这个请求。
	sending bool
}

// questionAnswer 是一个问题的作答：选中的选项、自己写的（「其他」）和备注。
type questionAnswer struct {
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

// promptCard 是 Claude Code 在等的第一个请求（工具确认、计划审批、提问、MCP 表单或网址）：照 ChatGPT 客户端，是输入栏
// 位置上的一张卡片（widget.Panel），等你回应时输入栏先收起，上面的对话照样能翻；只有点按钮（或 Enter、Esc）才算回应。
func (a *Page) promptCard(c *ui.Context, p *chatPane) {
	if len(p.state.Prompts) == 0 {
		return
	}
	pr := p.state.Prompts[0]
	f := &p.form
	if f.id != pr.RequestID {
		*f = promptForm{id: pr.RequestID, planMode: "acceptEdits", answers: make([]questionAnswer, len(pr.Questions)),
			values: map[string][]string{}, texts: map[string]*string{}, errors: map[string]string{}}
		for _, field := range pr.Fields {
			f.values[field.Key] = slices.Clone(field.Default)
		}
	}
	c = c.Key("prompt/" + pr.RequestID)
	switch {
	case pr.Kind == prompt.KindElicitation:
		a.elicitCard(c, p, pr)
	case len(pr.Questions) > 0:
		a.questionCard(c, p, pr)
	case pr.IsPlan:
		a.planCard(c, p, pr)
	default:
		a.toolCard(c, p, pr)
	}
}

// answer 交回对请求 pr 的回应；没成时原因显示出来，卡留着可以再点。
func (a *Page) answer(p *chatPane, pr prompt.Prompt, reply prompt.Reply) {
	p.form.sending = true
	p.failed = nil
	id := pr.RequestID
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Answer(ctx, id, reply)
	}, func(err error) {
		p.form.sending = false
		p.fail(err)
	})
}

// detailBlock 是对话框里一段等宽的原文（命令、参数、预览，同手机版 DetailBlock）：淡灰底、12 的平滑圆角，太长时在框里滚动。
func detailBlock(c *ui.Context, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if r := []rune(text); len(r) > 4000 {
		text = string(r[:4000]) + "\n…"
	}
	k := widget.Of(c)
	ui.Column(c).FillWidth().Padding(0, widget.DialogPadding).Children(func() {
		box := widget.Surface{Shape: widget.ShapeBlock, Fill: k.DialogBlock}.Paint(ui.Scroll(c)).FillWidth().MaxHeight(260)
		box.Children(func() {
			ui.Text(c, text).FontSize(widget.SizeBodyXS).LineHeight(1.25).Font(widget.Mono).TextColor(k.Text.Alpha(0.8)).Padding(10, 12).Selectable()
		})
	})
}

// cardButton 是确认卡片底下的一个按钮，点了做 do。能点时接上键（同 ChatGPT 客户端）：主按钮是 Enter，别的是 Esc；
// 卡片出来时焦点在主按钮上（原先在侧栏按钮上时 Enter 会点到那边）；焦点在卡片里的输入框时 Enter 归输入框（换行、
// 提交那一项）。
func cardButton(c *ui.Context, label string, primary, disabled bool, do func()) {
	style, key := widget.Plain, ui.KeyEscape
	if primary {
		style, key = widget.Recommend, ui.KeyEnter
	}
	b := widget.DialogButton(c, label, style).Disabled(disabled).OnClick(do)
	if primary {
		b.AutoFocus()
	}
	if !disabled {
		c.OnWindowShortcut(0, key, do)
	}
}

// toolCard 是工具确认（ToolSheet）：命令或参数；Claude Code 给了「以后不再问」的建议时可以勾「以后不再询问」；
// 拒绝时可以写理由让 Claude 换个做法。
func (a *Page) toolCard(c *ui.Context, p *chatPane, pr prompt.Prompt) {
	var input map[string]any
	_ = json.Unmarshal(pr.Input, &input)
	summary := []string{pr.TitleIn(c.Locale())}
	if pr.AgentID != "" {
		summary = append(summary, locales.PromptFromSubagent(cmp.Or(pr.AgentLabelIn(c.Locale()), locales.PromptBackgroundSubagent())))
	}
	if pr.Reason != "" {
		summary = append(summary, pr.Reason)
	}
	f := &p.form
	widget.Panel(c, locales.PromptToolTitle(), strings.Join(summary, "\n"), 460, func() {
		detailBlock(c, chatview.ToolDetail(pr.ToolName, input, c.Locale()))
		if len(pr.SuggestionLines) > 0 {
			widget.Choice(c, locales.PromptDontAskAgain(), strings.Join(pr.SuggestionLinesIn(c.Locale()), "\n"), widget.MarkCheck, f.remember).
				OnClick(func() { f.remember = !f.remember })
		}
		ui.Box(c).FillWidth().Padding(0, widget.DialogPadding).Children(func() {
			widget.LineInput(c.Key("feedback"), &f.feedback, 4).Placeholder(locales.PromptDenyPlaceholder()).Label(locales.PromptDenyReason())
		})
	}, func() {
		deny := locales.PromptDeny()
		if strings.TrimSpace(f.feedback) != "" {
			deny = locales.PromptDenyAndTell()
		}
		cardButton(c, deny, false, f.sending, func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyDeny, Feedback: strings.TrimSpace(f.feedback)})
		})
		cardButton(c, locales.PromptAllow(), true, f.sending, func() {
			kind := prompt.ReplyAllow
			if f.remember && len(pr.SuggestionLines) > 0 {
				kind = prompt.ReplyAllowAlways
			}
			a.answer(p, pr, prompt.Reply{Kind: kind})
		})
	})
}

// planMarkdown、planTheme 是计划审批里排计划用的 Markdown 设置（只在界面线程上用）：同 Compose 的 PlanSheet，
// 正文 13，标题和正文一样大、只加粗。
var (
	planMarkdown markdown.Options
	planTheme    markdown.Theme
	planCtx      *ui.Context
)

func stylePlan(c *ui.Context) {
	k := widget.Of(c)
	planCtx = c
	planTheme = *markdown.DefaultTheme(c.Theme())
	planTheme.FontSize, planTheme.Text, planTheme.Strong, planTheme.Link = widget.SizeBodyS, k.Text, k.Text, k.PrimaryText
	if k.Dark {
		planTheme.Checkbox = k.Quaternary
	} else {
		planTheme.Checkbox = k.Primary
	}
	for i := range planTheme.Headings {
		planTheme.Headings[i] = markdown.HeadingStyle{Size: 1, Weight: 600, Top: 0.6, Bottom: 0.3}
	}
	planMarkdown.Theme = &planTheme
	if planMarkdown.OnLink == nil {
		planMarkdown.OnLink = chatview.DocumentLinkHandler(&planMarkdown, &planCtx)
	}
}

// planCard 是计划审批（PlanSheet）：计划正文；批准后自动接受改动或逐项确认；不批准就写下要改什么，Claude 接着完善计划。
func (a *Page) planCard(c *ui.Context, p *chatPane, pr prompt.Prompt) {
	var input struct {
		Plan string `json:"plan"`
	}
	_ = json.Unmarshal(pr.Input, &input)
	f := &p.form
	widget.Panel(c, locales.PromptPlanTitle(), "", 520, func() {
		ui.Box(c).FillWidth().Padding(4, widget.DialogPadding).Children(func() {
			stylePlan(c)
			markdown.View(c, input.Plan, &planMarkdown).FillWidth()
		})
		for _, m := range []struct{ value, label string }{{"acceptEdits", locales.PromptPlanAcceptEdits()}, {"default", locales.PromptPlanAskEach()}} {
			widget.Choice(c.Key(m.value), m.label, "", widget.MarkRadio, f.planMode == m.value).OnClick(func() { f.planMode = m.value })
		}
		ui.Box(c).FillWidth().Padding(0, widget.DialogPadding).Children(func() {
			widget.LineInput(c.Key("feedback"), &f.feedback, 4).Placeholder(locales.PromptPlanFeedbackPlaceholder()).Label(locales.PromptPlanFeedbackLabel())
		})
	}, func() {
		cardButton(c, locales.PromptPlanRevise(), false, f.sending || strings.TrimSpace(f.feedback) == "", func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyDeny, Feedback: strings.TrimSpace(f.feedback)})
		})
		cardButton(c, locales.PromptPlanApprove(), true, f.sending, func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyApprovePlan, Mode: f.planMode})
		})
	})
}

// questionCard 是 AskUserQuestion（QuestionSheet）：多题时单题聚焦配顶部步骤切换，每题选一个或几个，也可以自己写；
// 带预览的单选题显示选中那项的预览、能写备注；支持讨论时可先不答直接回到对话聊。
func (a *Page) questionCard(c *ui.Context, p *chatPane, pr prompt.Prompt) {
	f := &p.form
	k := widget.Of(c)
	qs := pr.Questions
	if f.activeQuestion < 0 || f.activeQuestion >= len(qs) {
		f.activeQuestion = 0
	}
	complete := true
	for i, q := range qs {
		if f.answers[i].text(q) == "" {
			complete = false
		}
	}
	activeIdx := f.activeQuestion
	activeQ := qs[activeIdx]
	activeAnswered := f.answers[activeIdx].text(activeQ) != ""
	showNext := len(qs) > 1 && !complete && activeIdx < len(qs)-1
	answers, notes := questionReplies(qs, f.answers)

	widget.Panel(c, locales.PromptQuestionTitle(), "", 540, func() {
		if len(qs) > 1 {
			questionStepBar(c, qs, f)
		}
		ui.Column(c.Key("question/" + strconv.Itoa(activeIdx))).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(4).Padding(10, widget.DialogPadding, 6, widget.DialogPadding).Children(func() {
				ui.Text(c, activeQ.Question).FontSize(widget.SizeBodyL).TextColor(k.Text)
				if activeQ.MultiSelect {
					ui.Box(c).Padding(1, 6).Radius(4).Background(k.Hover).Children(func() {
						ui.Text(c, locales.PromptQuestionMultiHint()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary)
					})
				}
			})
			questionOptions(c, activeQ, &f.answers[activeIdx])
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
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyDeny})
		})
		if showNext {
			cardButton(c, locales.PromptQuestionNext(), true, f.sending || !activeAnswered, func() {
				next := activeIdx + 1
				for i := activeIdx + 1; i < len(qs); i++ {
					if f.answers[i].text(qs[i]) == "" {
						next = i
						break
					}
				}
				f.activeQuestion = next
			})
			return
		}
		cardButton(c, locales.PromptQuestionSubmit(), true, f.sending || !complete, func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyAnswer, Answers: answers, Notes: notes})
		})
	})
}

// questionStepBar 画多题问答顶部的紧凑步骤切换栏：优先显示题目的 header，没有时显示「第 N 题」。
func questionStepBar(c *ui.Context, qs []prompt.Question, f *promptForm) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().Padding(4, widget.DialogPadding, 4, widget.DialogPadding).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			for i, q := range qs {
				idx := i
				label := strings.TrimSpace(q.Header)
				if label == "" {
					label = locales.PromptQuestionStep(idx + 1)
				}
				selected := idx == f.activeQuestion
				done := f.answers[idx].text(q) != ""
				btn := ui.ButtonBase(c.Key("step/"+strconv.Itoa(idx))).Label(label).
					Padding(4, 10).Radius(14).Gap(4).AlignItems(ui.Center).Cursor(ui.CursorPointer)
				if selected {
					btn.Background(k.Card).Border(1, k.Edge)
				} else {
					btn.Background(k.Chip)
				}
				btn.OnClick(func() { f.activeQuestion = idx })
				btn.Children(func() {
					if done {
						ui.Icon(c, widget.IconOK).Size(12, 12).TextColor(k.PrimaryText)
					}
					textColor := k.Secondary
					if selected || done {
						textColor = k.Text
					}
					ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(textColor)
				})
			}
		})
		ui.Text(c, strconv.Itoa(f.activeQuestion+1)+" / "+strconv.Itoa(len(qs))).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Shrink(0)
	})
}

// questionOptions 是一个问题的选项：单选题点一项换成它，多选题各项开关；最后一项「其他」是自己写。
func questionOptions(c *ui.Context, q prompt.Question, qa *questionAnswer) {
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
		widget.ChoiceWithBadge(c.Key("option/"+strconv.Itoa(i)), o.DisplayTitle(), o.DisplayDetail(), badge, mark, on).OnClick(func() {
			switch {
			case !q.MultiSelect:
				qa.chosen, qa.otherOn = []string{o.Label}, false
			case on:
				qa.chosen = slices.DeleteFunc(qa.chosen, func(s string) bool { return s == o.Label })
			default:
				qa.chosen = append(qa.chosen, o.Label)
			}
		})
	}
	otherHint := ""
	if !qa.otherOn {
		otherHint = locales.PromptOtherInput()
	}
	widget.Choice(c.Key("other"), locales.PromptOther(), otherHint, mark, qa.otherOn).OnClick(func() {
		qa.otherOn = !q.MultiSelect || !qa.otherOn
		if !q.MultiSelect {
			qa.chosen = nil
		}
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
		detailBlock(c, *q.Options[i].Preview)
	}
	if q.TakesNotes {
		field("notes", &qa.notes, locales.PromptNotes(), locales.PromptNotesPlaceholder(), 3)
	}
}

// questionReplies 是各题的回答和备注（问题 → 回答），没答的不列。
func questionReplies(questions []prompt.Question, answers []questionAnswer) (map[string]string, map[string]string) {
	replies, notes := map[string]string{}, map[string]string{}
	for i, q := range questions {
		if text := answers[i].text(q); text != "" {
			replies[q.Question] = text
		}
		if n := strings.TrimSpace(answers[i].notes); n != "" {
			notes[q.Question] = n
		}
	}
	return replies, notes
}

// elicitCard 是 MCP 服务器的表单（逐项填，核心核对，不对的原因写在那一项下面）或网址（去网页上做，点「打开网页」算同意），
// 照手机版的 ElicitationSheet。
func (a *Page) elicitCard(c *ui.Context, p *chatPane, pr prompt.Prompt) {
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
			ui.Column(c.Key("field/" + field.Key)).FillWidth().Children(func() { elicitField(c, field, f) })
		}
	}, func() {
		cardButton(c, locales.PromptDecline(), false, f.sending, func() { a.elicit(p, pr, prompt.ElicitDecline, nil) })
		if pr.URL != "" {
			cardButton(c, locales.PromptOpenPage(), true, f.sending, func() {
				c.OpenURL(pr.URL)
				a.elicit(p, pr, prompt.ElicitAccept, nil)
			})
			return
		}
		cardButton(c, locales.PromptSubmit(), true, f.sending || !elicitRequiredFilled(pr.Fields, f), func() {
			a.elicit(p, pr, prompt.ElicitAccept, f.values)
		})
	})
}

func elicitRequiredFilled(fields []prompt.Field, f *promptForm) bool {
	for _, field := range fields {
		if !field.Required || field.Kind == prompt.FieldToggle {
			continue
		}
		if t := f.texts[field.Key]; t != nil {
			if strings.TrimSpace(*t) == "" {
				return false
			}
			continue
		}
		filled := false
		for _, v := range f.values[field.Key] {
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

// elicitField 是表单的一项：开关是开关行，单选、多选是选项行，别的是输入框；核心说不对时原因写在下面。
func elicitField(c *ui.Context, field prompt.Field, f *promptForm) {
	k := widget.Of(c)
	title := field.Title
	if title == "" {
		title = field.Key
	}
	if field.Required {
		title += " *"
	}
	value := f.values[field.Key]
	set := func(v []string) {
		f.values[field.Key] = v
		delete(f.errors, field.Key)
	}
	switch field.Kind {
	case prompt.FieldToggle:
		on := len(value) > 0 && value[0] == "true"
		widget.Choice(c.Key("toggle"), title, field.Description, widget.MarkSwitch, on).
			OnClick(func() { set([]string{strconv.FormatBool(!on)}) })
	case prompt.FieldSingle, prompt.FieldMulti:
		ui.Row(c).Padding(10, widget.DialogPadding, 4, widget.DialogPadding).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
			if field.Kind == prompt.FieldMulti {
				ui.Box(c).Padding(1, 6).Radius(4).Background(k.Hover).Children(func() {
					ui.Text(c, locales.PromptQuestionMultiHint()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary)
				})
			}
		})
		mark := widget.MarkRadio
		if field.Kind == prompt.FieldMulti {
			mark = widget.MarkCheck
		}
		for i, ch := range field.Choices {
			on := slices.Contains(value, ch.Value)
			widget.Choice(c.Key("choice/"+strconv.Itoa(i)), ch.Label, "", mark, on).OnClick(func() {
				switch {
				case field.Kind == prompt.FieldSingle:
					set([]string{ch.Value})
				case on:
					set(slices.DeleteFunc(slices.Clone(value), func(s string) bool { return s == ch.Value }))
				default:
					set(append(slices.Clone(value), ch.Value))
				}
			})
		}
		if field.Description != "" {
			ui.Text(c, field.Description).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(0, widget.DialogPadding)
		}
	default:
		text := f.texts[field.Key]
		if text == nil {
			text = new(string)
			if len(value) > 0 {
				*text = value[0]
			}
			f.texts[field.Key] = text
		}
		ui.Column(c).FillWidth().Padding(4, widget.DialogPadding, 0, widget.DialogPadding).Children(func() {
			ui.Text(c, title).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
			hint := field.Description
			if hint == "" {
				hint = title
			}
			input := widget.LineInput(c.Key("text"), text, 1).Placeholder(hint).Label(title)
			if input.Changed() {
				delete(f.errors, field.Key)
			}
		})
	}
	if why := f.errors[field.Key]; why != "" {
		ui.Box(c).FillWidth().Padding(2, widget.DialogPadding, 4, widget.DialogPadding).Children(func() {
			widget.InlineError(c, why)
		})
	}
}

// elicit 交回对 MCP 表单、网址的回应；表单有几项不对时把原因写到各项下面，表单留着。
func (a *Page) elicit(p *chatPane, pr prompt.Prompt, action prompt.ElicitAction, values map[string][]string) {
	p.form.sending = true
	p.failed = nil
	id := pr.RequestID
	values = cloneValues(values)
	for k, text := range p.form.texts {
		if values != nil {
			values[k] = []string{*text}
		}
	}
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Elicit(ctx, id, action, values)
	}, func(err error) {
		p.form.sending = false
		var problems chat.FormError
		if errors.As(err, &problems) && p.form.id == id {
			p.form.errors = problems
			return
		}
		p.fail(err)
	})
}

func cloneValues(values map[string][]string) map[string][]string {
	if values == nil {
		return nil
	}
	out := make(map[string][]string, len(values))
	for k, v := range values {
		out[k] = slices.Clone(v)
	}
	return out
}

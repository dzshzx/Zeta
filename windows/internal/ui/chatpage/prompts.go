package chatpage

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type promptKind int

const (
	promptKindNone promptKind = iota
	promptKindTool
	promptKindPlan
	promptKindQuestion
	promptKindElicit
	promptKindPeerHold
)

// promptForm 是确认、提问对话框里填的东西，跟着一个请求（id），换了请求就重来。
// 只有明确点按钮才算回应，换会话、点别处都不替用户做决定（同手机版）。
type promptForm struct {
	id   string
	kind promptKind
	// sending：回应发出去了，等核心收起这个请求。
	sending   bool
	detail    *chatview.DetailEntry
	tool      *toolPromptState
	plan      *planPromptState
	question  *questionPromptState
	minimized bool
	questions []prompt.Question
	elicit    *elicitPromptState
	peerHold  *peerHoldPromptState
}

type peerHoldPromptState struct {
	always bool
}

type toolPromptState struct {
	feedback string
	// remember：勾了「以后不再询问」，允许时按 Claude Code 给的建议记下来。
	remember bool
}

func (s *toolPromptState) hasFeedback() bool {
	return strings.TrimSpace(s.feedback) != ""
}

func (s *toolPromptState) denyReply() prompt.Reply {
	return prompt.Reply{Kind: prompt.ReplyDeny, Feedback: strings.TrimSpace(s.feedback)}
}

func (s *toolPromptState) allowReply(hasSuggestions bool) prompt.Reply {
	kind := prompt.ReplyAllow
	if s.remember && hasSuggestions {
		kind = prompt.ReplyAllowAlways
	}
	return prompt.Reply{Kind: kind}
}

type planPromptState struct {
	feedback string
	// mode 是批准计划以后的权限模式。
	mode string
}

func (s *planPromptState) canRevise() bool {
	return strings.TrimSpace(s.feedback) != ""
}

func (s *planPromptState) reviseReply() prompt.Reply {
	return prompt.Reply{Kind: prompt.ReplyDeny, Feedback: strings.TrimSpace(s.feedback)}
}

func (s *planPromptState) approveReply() prompt.Reply {
	return prompt.Reply{Kind: prompt.ReplyApprovePlan, Mode: s.mode}
}

func promptKindOf(pr prompt.Prompt) promptKind {
	switch {
	case pr.Kind == prompt.KindPeerHold:
		return promptKindPeerHold
	case pr.Kind == prompt.KindElicitation:
		return promptKindElicit
	case len(pr.Questions) > 0:
		return promptKindQuestion
	case pr.IsPlan:
		return promptKindPlan
	default:
		return promptKindTool
	}
}

func (f *promptForm) sync(pr prompt.Prompt) {
	kind := promptKindOf(pr)
	if f.kind == kind && f.id == pr.RequestID && (kind != promptKindQuestion || (f.question != nil && len(f.question.answers) == len(pr.Questions))) {
		return
	}
	*f = promptForm{id: pr.RequestID, kind: kind}
	switch kind {
	case promptKindTool:
		f.tool = &toolPromptState{}
	case promptKindPlan:
		f.plan = &planPromptState{mode: "acceptEdits"}
	case promptKindQuestion:
		f.question = newQuestionPromptState(len(pr.Questions))
	case promptKindElicit:
		f.elicit = newElicitPromptState(pr.Fields)
	case promptKindPeerHold:
		f.peerHold = &peerHoldPromptState{}
	}
}

func (p *chatPane) blockingPrompt() bool {
	return len(p.state.Prompts) > 0 && !p.state.Prompts[0].AsyncQuestion
}

func (p *chatPane) formFor(pr prompt.Prompt) *promptForm {
	if pr.AsyncQuestion {
		return &p.asyncForm
	}
	return &p.form
}

// 同步审批临时占住输入栏时，不丢异步问题的草稿。另一端答过的题可能从同一组里单独消失。
func (p *chatPane) syncAsyncForm() {
	var next prompt.Prompt
	for _, pr := range p.state.Prompts {
		if pr.AsyncQuestion {
			next = pr
			break
		}
	}
	p.updateAsyncForm(next)
}

func (p *chatPane) updateAsyncForm(next prompt.Prompt) {
	f := &p.asyncForm
	if next.RequestID == f.id && len(next.Questions) == len(f.questions) {
		return
	}
	old := *f
	*f = promptForm{}
	if next.RequestID != "" {
		f.sync(next)
		f.questions = next.Questions
		for i, q := range next.Questions {
			f.question.answers[i].otherOn = len(q.Options) == 0
		}
	}
	if !old.sending || old.id == next.RequestID {
		p.restoreAnswers(old)
		f.sending = old.sending && old.id == next.RequestID
	}
}

func (p *chatPane) restoreAnswers(old promptForm) {
	f := &p.asyncForm
	for i, q := range old.questions {
		answer := old.question.answers[i]
		j := slices.IndexFunc(f.questions, func(n prompt.Question) bool { return n.AnswerKey == q.AnswerKey })
		if j >= 0 {
			f.question.answers[j] = answer
			f.minimized = old.minimized
		} else if !answer.skipped && strings.TrimSpace(answer.other) != "" {
			if p.draft != "" {
				p.draft += "\n\n"
			}
			p.draft += "> " + strings.ReplaceAll(q.Question, "\n", "\n> ") + "\n\n" + answer.other
		}
	}
}

func (a *Page) promptCardView(p *chatPane) {
	type cardState struct {
		id                 string
		rev                uint64
		step               int
		minimized, sending bool
		height             float32
	}
	chatBranch(func() cardState {
		if len(p.state.Prompts) == 0 {
			return cardState{}
		}
		pr := p.state.Prompts[0]
		f := p.formFor(pr)
		step := 0
		if f.question != nil {
			step = f.question.active
		}
		height := float32(0)
		if pr.AsyncQuestion {
			height = ui.Current().Size().Get().Height
		}
		return cardState{pr.RequestID, p.revs.Prompts, step, f.minimized || pr.AsyncQuestion && p.editorExpanded, f.sending, height}
	}, func() { a.promptCard(p) })
}

func (a *Page) promptCard(p *chatPane) {
	if len(p.state.Prompts) == 0 {
		return
	}
	pr := p.state.Prompts[0]
	f := p.formFor(pr)
	f.sync(pr)
	switch f.kind {
	case promptKindPeerHold:
		a.peerHoldCard(p, pr, f.peerHold)
	case promptKindElicit:
		a.elicitCard(p, pr, f.elicit)
	case promptKindQuestion:
		a.questionCard(p, pr, f.question)
	case promptKindPlan:
		a.planCard(p, pr, f.plan)
	default:
		a.toolCard(p, pr, f.tool)
	}
}

func (a *Page) answer(p *chatPane, pr prompt.Prompt, reply prompt.Reply) {
	f := p.formFor(pr)
	f.sending = true
	p.failed = nil
	id := pr.RequestID
	sent := *f
	key := p.questionKey()
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Answer(ctx, id, reply)
	}, func(err error) {
		if pr.AsyncQuestion {
			a.failedAnswer(key, sent, err)
			return
		}
		if f.id == id {
			f.sending = false
		}
		p.fail(err)
	})
}

// 失败回调可能晚于问题撤回或切换会话。只向原会话交回未发送的文字。
func (a *Page) failedAnswer(key sessionKey, sent promptForm, err error) {
	sent.sending = false
	if p := a.pane; p != nil && p.questionKey() == key {
		if p.asyncForm.id == sent.id {
			p.asyncForm.sending = false
		} else {
			p.restoreAnswers(sent)
		}
		p.fail(err)
		return
	}
	a.keepQuestions(key, sent)
}

func detailBlock(text string, wrapLines bool) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if r := []rune(text); len(r) > 4000 {
		text = string(r[:4000]) + "\n…"
	}
	k := widget.Of()
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, widget.DialogPadding)).Children(func() {
		var sc ui.Element
		if wrapLines {
			sc = ui.ScrollView().Key("detail-wrap")
		} else {
			sc = ui.ScrollView().Style(mygostyle.Overflow(mygostyle.ScrollBoth)).Key("detail-nowrap")
		}
		box := widget.Surface{Shape: widget.ShapeBlock, Fill: k.DialogBlock, Edge: k.Divider}.Paint(sc).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxHeight(260)).Selectable()
		box.Children(func() {
			el := ui.Text(text).Style(mygostyle.FontSize(widget.SizeBodyXS), mygostyle.LineHeight(1.25), mygostyle.Font(widget.Mono), mygostyle.TextColor(k.Secondary), mygostyle.Padding(10, 12))
			if !wrapLines {
				el.Style(mygostyle.NoWrap(true))
			}
		})
	})
}

// cardButton 是确认卡片底下的一个按钮，点了做 do。能点时接上键（同 ChatGPT 客户端）：主按钮是 Enter，别的是 Esc；
// 卡片出来时焦点在主按钮上（原先在侧栏按钮上时 Enter 会点到那边）；焦点在卡片里的输入框时 Enter 归输入框（换行、
// 提交那一项）。
func cardButton(label string, primary, disabled bool, do func()) {
	cardButtonWhen(label, primary, func() bool { return disabled }, do)
}

func cardButtonWhen(label string, primary bool, disabled func() bool, do func()) {
	promptButton(label, primary, disabled, do, true)
}

// 后台提问允许继续编辑消息。只有阻塞式确认卡才自动聚焦、接管 Enter 和 Esc。
func promptButton(label string, primary bool, disabled func() bool, do func(), modal bool) {
	style, key := widget.Plain, ui.KeyEscape
	if primary {
		style, key = widget.Recommend, ui.KeyEnter
	}
	b := widget.DialogButton(label, style).Disabled(viewstate.Bind(disabled)).OnClick(viewstate.Action(do))
	if !modal {
		return
	}
	if primary {
		b.AutoFocus()
	}
	ui.Show(viewstate.Bind(func() bool { return !disabled() }), func() {
		ui.Shortcut(0, key, viewstate.Action(do))
	})
}

// toolCard 是工具确认（ToolSheet）：命令或参数；Claude Code 给了「以后不再问」的建议时可以勾「以后不再询问」；
// 拒绝时可以写理由让 Claude 换个做法。
func (a *Page) toolCard(p *chatPane, pr prompt.Prompt, ts *toolPromptState) {
	c := ui.Current()
	detail := func() string {
		if pr.HasDetail && (len(pr.Input) == 0 || pr.PhoneTool != "") {
			return a.promptDetail(p, pr)
		}
		if len(pr.Input) == 0 {
			return ""
		}
		var input map[string]any
		_ = json.Unmarshal(pr.Input, &input)
		return chatview.ToolDetail(pr.ToolName, input, c.Locale())
	}
	summary := []string{pr.TitleIn(c.Locale())}
	if pr.AgentID != "" {
		summary = append(summary, locales.PromptFromSubagent(cmp.Or(pr.AgentLabelIn(c.Locale()), locales.PromptBackgroundSubagent())))
	}
	if pr.Reason != "" {
		summary = append(summary, pr.Reason)
	}
	f := &p.form
	widget.Panel(locales.PromptToolTitle(), strings.Join(summary, "\n"), 460, func() {
		ui.DynamicOn(detail, func(text string) { detailBlock(text, a.wrapLines()) })
		if len(pr.SuggestionLines) > 0 {
			chatBranch(func() bool { return ts.remember }, func() {
				widget.Choice(locales.PromptDontAskAgain(), strings.Join(pr.SuggestionLinesIn(c.Locale()), "\n"), widget.MarkCheck, ts.remember).
					OnClick(viewstate.Action(func() { ts.remember = !ts.remember }))
			})
		}
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, widget.DialogPadding)).Children(func() {
			widget.LineInput(&ts.feedback, 4, locales.PromptDenyPlaceholder()).Label(locales.PromptDenyReason())
		})
	}, func() {
		chatBranch(ts.hasFeedback, func() {
			deny := locales.PromptDeny()
			if ts.hasFeedback() {
				deny = locales.PromptDenyAndTell()
			}
			cardButton(deny, false, f.sending, func() {
				a.answer(p, pr, ts.denyReply())
			})
		})
		cardButton(locales.PromptAllow(), true, f.sending, func() {
			a.answer(p, pr, ts.allowReply(len(pr.SuggestionLines) > 0))
		})
	})
}

// planOptions 把计划正文的链接和代码块绑定到显示它的窗口与对话。标题与正文同字号，只加粗。
func (a *Page) planOptions(p *chatPane, view **markdown.ViewElement) *markdown.Options {
	theme := widget.MarkdownBaseTheme(widget.SizeBodyS)
	for i := range theme.Headings {
		h := &theme.Headings[i]
		h.Size, h.Weight, h.Top, h.Bottom = 1, widget.WeightMarkdownHeading, 0.6, 0.3
	}
	opts := &markdown.Options{Theme: &theme, WrapCode: a.wrapLines()}
	opts.CodeBlock = chatview.CodeBlockHandler(opts, a.wrapLines, a.setWrapLines)
	openFile := func(path string) { a.openFileLink(p, path) }
	docLink := chatview.DocumentLinkHandler(view, openFile)
	opts.OnLink = func(raw string) {
		if id, ok := sessionproto.ParseConversationURL(raw); ok {
			a.openConversationLink(p, id)
			viewstate.Refresh()
			return
		}
		docLink(raw)
	}
	opts.LinkMenu = chatview.MarkdownLinkMenu
	return opts
}

// planCard 是计划审批（PlanSheet）：计划正文；批准后自动接受改动或逐项确认；不批准就写下要改什么，Claude 接着完善计划。
func (a *Page) planCard(p *chatPane, pr prompt.Prompt, ps *planPromptState) {
	var input struct {
		Plan string `json:"plan"`
	}
	_ = json.Unmarshal(pr.Input, &input)
	planText := input.Plan

	f := &p.form
	widget.Panel(locales.PromptPlanTitle(), "", 520, func() {
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, widget.DialogPadding)).Children(func() {
			var view *markdown.ViewElement
			opts := a.planOptions(p, &view)
			ui.DynamicOn(func() string {
				if planText == "" && pr.HasDetail {
					return a.promptDetail(p, pr)
				}
				return planText
			}, func(text string) { view = markdown.View(text, opts); view.Style(mygostyle.Width(mygostyle.Fill)) })
		})
		chatBranch(func() string { return ps.mode }, func() {
			for _, m := range []struct{ value, label string }{{"acceptEdits", locales.PromptPlanAcceptEdits()}, {"default", locales.PromptPlanAskEach()}} {
				widget.Choice(m.label, "", widget.MarkRadio, ps.mode == m.value).Key(m.value).OnClick(viewstate.Action(func() { ps.mode = m.value }))
			}
		})
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, widget.DialogPadding)).Children(func() {
			widget.LineInput(&ps.feedback, 4, locales.PromptPlanFeedbackPlaceholder()).Label(locales.PromptPlanFeedbackLabel())
		})
	}, func() {
		cardButtonWhen(locales.PromptPlanRevise(), false, func() bool { return f.sending || !ps.canRevise() }, func() {
			a.answer(p, pr, ps.reviseReply())
		})
		cardButton(locales.PromptPlanApprove(), true, f.sending, func() {
			a.answer(p, pr, ps.approveReply())
		})
	})
}

func (a *Page) peerHoldCard(p *chatPane, pr prompt.Prompt, hs *peerHoldPromptState) {
	from := locales.ChatFromSession(pr.PeerFrom)
	if pr.PeerHarness != "" {
		if info, ok := sessionproto.FindHarness(a.hub.Harnesses(p.src.Backend), pr.PeerHarness); ok && info.Names.Short != "" {
			from = locales.ChatFromSessionWithHarness(info.Names.Short, pr.PeerFrom)
		}
	}
	summary := []string{from, locales.PromptPeerHoldCause(pr.PeerCause)}
	if pr.PeerTruncated {
		summary = append(summary, locales.PromptPeerHoldTruncated())
	}
	f := &p.form
	widget.Panel(locales.PromptPeerHoldTitle(), strings.Join(summary, "\n"), 460, func() {
		detailBlock(pr.PeerPreview, a.wrapLines())
		if pr.PeerCanAlways {
			chatBranch(func() bool { return hs.always }, func() {
				widget.Choice(locales.PromptPeerHoldAlways(), "", widget.MarkCheck, hs.always).
					OnClick(viewstate.Action(func() { hs.always = !hs.always }))
			})
		}
	}, func() {
		cardButton(locales.PromptPeerHoldDrop(), false, f.sending, func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyDeny})
		})
		if pr.PeerCanDeliver {
			cardButton(locales.PromptPeerHoldDeliver(), true, f.sending, func() {
				kind := prompt.ReplyAllow
				if hs.always && pr.PeerCanAlways {
					kind = prompt.ReplyAllowAlways
				}
				a.answer(p, pr, prompt.Reply{Kind: kind})
			})
		}
	})
}

func (a *Page) promptDetail(p *chatPane, pr prompt.Prompt) string {
	c := ui.Current()
	if p == nil || p.src == nil || p.src.Conv == nil || pr.RequestID == "" {
		return ""
	}
	load := a.hub.PromptDetailLoader(p.src.Backend, p.src.Conv)
	if load == nil {
		return ""
	}
	text, entry := p.form.detail.Resolve(pr.RequestID, c.Locale(), false, a.now, nil, load)
	p.form.detail = entry
	return text
}

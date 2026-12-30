package chatpage

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	// remember：勾了「以后不再询问」，允许时按工具给的建议记下来。
	remember     bool
	detailLocale string
	detailTool   string
	detailInput  json.RawMessage
	detailText   string
	detailReady  bool
}

func (s *toolPromptState) cachedDetail(toolName string, input json.RawMessage, locale string) string {
	if s.detailReady && s.detailLocale == locale && s.detailTool == toolName && bytes.Equal(s.detailInput, input) {
		return s.detailText
	}
	s.detailLocale = locale
	s.detailTool = toolName
	s.detailInput = bytes.Clone(input)
	s.detailText = chatview.ToolDetail(toolName, input, locale)
	s.detailReady = true
	return s.detailText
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
		f.elicit = newElicitPromptState(elicitFields(pr))
	case promptKindPeerHold:
		f.peerHold = &peerHoldPromptState{}
	}
}

// blockingPrompt 仅检查主对话自身待确认请求（跨工具委派代理审批走 EffectivePrompts 展示，不锁死主对话输入栏）。
func (p *chatPane) blockingPrompt() bool {
	return p.state.PrimaryBlockingPrompt() != nil
}

func (p *chatPane) isAnswering(id string) bool {
	return id != "" && p.answering[id]
}

func (p *chatPane) setAnswering(id string, on bool) {
	if id == "" {
		return
	}
	if on {
		if p.answering == nil {
			p.answering = map[string]bool{}
		}
		p.answering[id] = true
		return
	}
	delete(p.answering, id)
}

func (p *chatPane) pruneAnswering() {
	if len(p.answering) == 0 {
		return
	}
	eff := p.state.EffectivePrompts()
	if len(eff) == 0 {
		clear(p.answering)
		return
	}
	keep := make(map[string]bool, len(eff))
	for _, pr := range eff {
		keep[pr.RequestID] = true
	}
	for id := range p.answering {
		if !keep[id] {
			delete(p.answering, id)
		}
	}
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
	for _, pr := range p.state.EffectivePrompts() {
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

func (p *chatPane) activePrompt() (prompt.Prompt, bool) {
	if eff := p.state.EffectivePrompts(); len(eff) > 0 {
		return eff[0], true
	}
	return prompt.Prompt{}, false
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
		pr, ok := p.activePrompt()
		if !ok {
			return cardState{}
		}
		f := p.formFor(pr)
		step := 0
		if f.question != nil {
			step = f.question.active
		}
		height := float32(0)
		if pr.AsyncQuestion {
			height = ui.Current().Size().Get().Height
		}
		return cardState{pr.RequestID, p.revs.Prompts, step, f.minimized || pr.AsyncQuestion && p.editorExpanded, f.sending || p.isAnswering(pr.RequestID), height}
	}, func() { a.promptCard(p) })
}

func (a *Page) promptCard(p *chatPane) {
	pr, ok := p.activePrompt()
	if !ok {
		return
	}
	f := p.formFor(pr)
	f.sync(pr)
	if !f.sending && p.isAnswering(pr.RequestID) {
		f.sending = true
	}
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
	id := pr.RequestID
	if p.isAnswering(id) {
		return
	}
	f := p.formFor(pr)
	p.setAnswering(id, true)
	if f.id == id {
		f.sending = true
	}
	p.failed = nil
	sent := *f
	key := p.questionKey()
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Answer(ctx, id, reply)
	}, func(err error) {
		p.setAnswering(id, false)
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
		// 详情与下方的选项、反馈框随卡片一起上下滚动。
		var box ui.Element
		if wrapLines {
			box = ui.Box().Key("detail-wrap")
		} else {
			box = widget.ScrollRow().Key("detail-nowrap")
		}
		widget.Surface{Shape: widget.ShapeBlock, Fill: k.DialogBlock, Edge: k.Divider}.Paint(box).
			Style(mygostyle.Width(mygostyle.Fill)).Selectable().Children(func() {
			widget.OutputText(text).Style(mygostyle.NoWrap(!wrapLines), mygostyle.LineHeight(1.3), mygostyle.TextColor(k.Text), mygostyle.Padding(10, 12))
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
	btnStyle, key := widget.Plain, ui.KeyEscape
	if primary {
		btnStyle, key = widget.Recommend, ui.KeyEnter
	}
	if !modal {
		key = ui.KeyUnknown
	}
	styledPromptButton(label, btnStyle, key, modal && primary, disabled, do)
}

func styledPromptButton(label string, btnStyle widget.Style, shortcut ui.Key, autoFocus bool, disabled func() bool, do func()) ui.Element {
	b := widget.DialogButton(label, btnStyle).Disabled(viewstate.Bind(disabled)).OnClick(viewstate.Action(do))
	if autoFocus {
		b.AutoFocus()
	}
	if shortcut != ui.KeyUnknown {
		ui.Show(viewstate.Bind(func() bool { return !disabled() }), func() {
			ui.Shortcut(0, shortcut, viewstate.Action(do))
		})
	}
	return b
}

func isRejectPermOptionKind(kind string) bool {
	return prompt.IsRejectOptionKind(kind)
}

func isAllowOncePermOptionKind(kind string) bool {
	return kind == "allow_once"
}

func dynamicOptionReply(optionID, kind string, ts *toolPromptState) prompt.Reply {
	if isRejectPermOptionKind(kind) && ts != nil && ts.hasFeedback() {
		return prompt.Reply{
			Kind:     prompt.ReplyDeny,
			OptionID: optionID,
			Feedback: strings.TrimSpace(ts.feedback),
		}
	}
	return prompt.Reply{
		Kind:     prompt.ReplySelectOption,
		OptionID: optionID,
	}
}

type locationEntry struct {
	path string
	line *int
}

func (a *Page) locationList(p *chatPane, listKey, itemKeyPrefix string, locs []locationEntry, pad [4]float32, itemGap float32, beforeOpen func()) {
	if len(locs) == 0 {
		return
	}
	k := widget.Of()
	ui.Column().Key(listKey).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(pad[0], pad[1], pad[2], pad[3]), mygostyle.Gap(2)).Children(func() {
		ui.Text(locales.PromptLocations()).Style(mygostyle.FontSize(widget.SizeBodyXS), mygostyle.TextColor(k.Secondary))
		for i, loc := range locs {
			if strings.TrimSpace(loc.path) == "" {
				continue
			}
			locPath := loc.path
			locLine := 0
			if loc.line != nil {
				locLine = *loc.line
			}
			label := chatview.FormatLocationLabel(locPath, loc.line)
			b := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Key(itemKeyPrefix+strconv.Itoa(i)).Label(label).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(3, 6), mygostyle.Gap(itemGap), mygostyle.Align(mygostyle.Center)))
			b.OnClick(viewstate.Action(func() {
				if beforeOpen != nil {
					beforeOpen()
				}
				if locLine > 0 {
					a.openFileAt(p, locPath, locLine, locLine)
				} else {
					a.openFileLink(p, locPath)
				}
			})).Children(func() {
				ui.Icon(chatview.FileIcon(locPath)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(k.Tertiary), mygostyle.NoShrink(true))
				ui.Text(label).Style(mygostyle.Font(widget.Mono), mygostyle.FontSize(widget.SizeBodyXS), mygostyle.TextColor(k.PrimaryText), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"), mygostyle.Grow(1), mygostyle.MinWidth(0)).TruncateMiddle()
			})
		}
	})
}

func delegatedSourceLine(pr prompt.Prompt, locale string) string {
	return locales.PromptFromSubagent(cmp.Or(pr.DelegatedTitle, pr.AgentLabelIn(locale), corelocales.In(locale).PromptBackgroundSubagent()))
}

func delegatedScopeInfo(pr prompt.Prompt) (mode, target string, tone widget.StatusTone) {
	if !pr.IsDelegated() {
		return "", "", widget.StatusNeutral
	}
	if pr.DelegatedAccessMode == sessionproto.DelegatedAccessWrite {
		mode = locales.PromptDelegatedWrite()
		tone = widget.StatusWarning
	} else {
		mode = locales.PromptDelegatedReadOnly()
		tone = widget.StatusNeutral
	}
	var parts []string
	if b := strings.TrimSpace(pr.DelegatedWorktreeBranch); b != "" {
		parts = append(parts, b)
	}
	if wtPath := strings.TrimSpace(pr.DelegatedWorktreePath); wtPath != "" {
		parts = append(parts, wtPath)
	}
	target = strings.Join(parts, " · ")
	return mode, target, tone
}

func delegatedScopeRow(pr prompt.Prompt, pad [4]float32) {
	mode, target, tone := delegatedScopeInfo(pr)
	if mode == "" {
		return
	}
	k := widget.Of()
	ui.Row().Style(
		mygostyle.Width(mygostyle.Fill),
		mygostyle.Padding(pad[0], pad[1], pad[2], pad[3]),
		mygostyle.Gap(6),
		mygostyle.Align(mygostyle.Center),
	).Children(func() {
		widget.Tag(mode, tone)
		if target != "" {
			ui.Text(target).Style(
				mygostyle.Font(widget.Mono),
				mygostyle.FontSize(widget.SizeBodyXS),
				mygostyle.TextColor(k.Secondary),
				mygostyle.SingleLine(true),
				mygostyle.Ellipsis("…"),
				mygostyle.Grow(1),
				mygostyle.MinWidth(0),
			).TruncateMiddle().Tooltip(target)
		}
	})
}

// toolCard 是工具确认（ToolSheet）：命令或参数、涉及文件位置；支持 ACP 动态多选项权限审批（OptionID），
// 静态模式下工具给了「以后不再问」建议时可勾「以后不再询问」；拒绝时可写理由让模型调整做法。
func (a *Page) toolCard(p *chatPane, pr prompt.Prompt, ts *toolPromptState) {
	c := ui.Current()
	detail := func() string {
		if pr.HasDetail && (len(pr.Input) == 0 || pr.PhoneTool != "") {
			return a.promptDetail(p, pr)
		}
		if len(pr.Input) == 0 {
			return ""
		}
		return ts.cachedDetail(pr.ToolName, pr.Input, c.Locale())
	}
	summary := []string{pr.TitleIn(c.Locale())}
	if pr.AgentID != "" || pr.IsDelegated() {
		summary = append(summary, delegatedSourceLine(pr, c.Locale()))
	}
	if pr.Reason != "" {
		summary = append(summary, pr.Reason)
	}
	f := &p.form
	widget.Panel(locales.PromptToolTitle(), strings.Join(summary, "\n"), 460, func() {
		delegatedScopeRow(pr, [4]float32{2, widget.DialogPadding, 2, widget.DialogPadding})
		ui.DynamicOn(detail, func(text string) { detailBlock(text, a.wrapLines()) })
		if len(pr.Locations) > 0 {
			locs := make([]locationEntry, len(pr.Locations))
			for i, loc := range pr.Locations {
				locs[i] = locationEntry{path: loc.Path, line: loc.Line}
			}
			a.locationList(p, "prompt-locations", "loc/", locs, [4]float32{4, widget.DialogPadding, 0, widget.DialogPadding}, 6, nil)
		}
		if len(pr.Options) == 0 && len(pr.SuggestionLines) > 0 {
			chatBranch(func() bool { return ts.remember }, func() {
				widget.Choice(locales.PromptDontAskAgain(), strings.Join(pr.SuggestionLinesIn(c.Locale()), "\n"), widget.MarkCheck, ts.remember).
					OnClick(viewstate.Action(func() { ts.remember = !ts.remember }))
			})
		}
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, widget.DialogPadding)).Children(func() {
			widget.LineInput(&ts.feedback, 4, locales.PromptDenyPlaceholder()).Label(locales.PromptDenyReason())
		})
	}, func() {
		if len(pr.Options) > 0 {
			type dynOpt struct {
				id, label, desc, kind string
			}
			var rejects, allows []dynOpt
			for _, o := range pr.Options {
				d := dynOpt{id: o.OptionID, label: cmp.Or(strings.TrimSpace(o.Name), o.OptionID), desc: strings.TrimSpace(o.Description), kind: string(o.Kind)}
				if isRejectPermOptionKind(d.kind) {
					rejects = append(rejects, d)
				} else {
					allows = append(allows, d)
				}
			}
			primaryIdx := -1
			for i, o := range allows {
				if isAllowOncePermOptionKind(o.kind) {
					primaryIdx = i
					break
				}
			}
			if primaryIdx < 0 && len(allows) > 0 {
				primaryIdx = 0
			}
			sending := func() bool { return f.sending }
			renderOption := func(o dynOpt, btnStyle widget.Style, bindEsc bool) {
				primary := btnStyle == widget.Recommend
				shortcut := ui.KeyUnknown
				if primary {
					shortcut = ui.KeyEnter
				} else if bindEsc {
					shortcut = ui.KeyEscape
				}
				b := styledPromptButton(o.label, btnStyle, shortcut, primary, sending, func() {
					a.answer(p, pr, dynamicOptionReply(o.id, o.kind, ts))
				}).Key("perm-option/" + o.id)
				if o.desc != "" {
					b.Tooltip(o.desc)
				}
			}
			for i, o := range rejects {
				renderOption(o, widget.DangerOutline, i == 0)
			}
			for i, o := range allows {
				btnStyle := widget.Plain
				if i == primaryIdx {
					btnStyle = widget.Recommend
				}
				renderOption(o, btnStyle, false)
			}
			return
		}
		chatBranch(ts.hasFeedback, func() {
			deny := locales.PromptDeny()
			if ts.hasFeedback() {
				deny = locales.PromptDenyAndTell()
			}
			styledPromptButton(deny, widget.DangerOutline, ui.KeyEscape, false, func() bool { return f.sending }, func() {
				a.answer(p, pr, ts.denyReply())
			})
		})
		cardButton(locales.PromptAllow(), true, f.sending, func() {
			a.answer(p, pr, ts.allowReply(len(pr.SuggestionLines) > 0))
		})
	})
}

// planCard 是计划审批（PlanSheet）：计划正文；批准后自动接受改动或逐项确认；不批准就写下要改什么，模型接着完善计划。
func (a *Page) planCard(p *chatPane, pr prompt.Prompt, ps *planPromptState) {
	planText := strings.TrimSpace(pr.RenderedPlan)
	if planText == "" {
		var input struct {
			Plan string `json:"plan"`
		}
		_ = json.Unmarshal(pr.Input, &input)
		planText = input.Plan
	}

	summary := ""
	if pr.IsDelegated() {
		summary = delegatedSourceLine(pr, ui.Current().Locale())
	}
	f := &p.form
	widget.Panel(locales.PromptPlanTitle(), summary, 520, func() {
		delegatedScopeRow(pr, [4]float32{2, widget.DialogPadding, 2, widget.DialogPadding})
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, widget.DialogPadding)).Children(func() {
			doc := a.newDocRenderer(p)
			doc.Compact = true
			ui.DynamicOn(func() string {
				if planText == "" && pr.HasDetail {
					return a.promptDetail(p, pr)
				}
				return planText
			}, func(text string) { doc.View(text).Style(mygostyle.Width(mygostyle.Fill)) })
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

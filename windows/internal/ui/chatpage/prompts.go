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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// promptKind 是当前确认卡片的类型：四类卡片互斥，各自只持有本类需要的表单字段。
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

// peerHoldPromptState 是跨对话入站消息扣留确认卡的填写状态。
type peerHoldPromptState struct {
	always bool
}

// toolPromptState 是工具确认卡的填写状态。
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

// planPromptState 是计划审批卡的填写状态。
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

// sync 让表单状态与当前请求 pr 对齐：换了请求或类型时重置并只初始化对应一类卡片的子状态。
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

// promptCard 展示第一个待回应请求。异步问题保留输入栏，其他请求暂时替换输入栏。
func (a *Page) promptCard(c *ui.Context, p *chatPane) {
	if len(p.state.Prompts) == 0 {
		return
	}
	pr := p.state.Prompts[0]
	f := p.formFor(pr)
	f.sync(pr)
	c = c.Key("prompt/" + pr.RequestID)
	switch f.kind {
	case promptKindPeerHold:
		a.peerHoldCard(c, p, pr, f.peerHold)
	case promptKindElicit:
		a.elicitCard(c, p, pr, f.elicit)
	case promptKindQuestion:
		a.questionCard(c, p, pr, f.question)
	case promptKindPlan:
		a.planCard(c, p, pr, f.plan)
	default:
		a.toolCard(c, p, pr, f.tool)
	}
}

// answer 交回对请求 pr 的回应；没成时原因显示出来，卡留着可以再点。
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
func (a *Page) failedAnswer(key questionDraftKey, sent promptForm, err error) {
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

// detailBlock 是对话框里一段等宽的原文（命令、参数、预览，同手机版 MonoBlock）：淡灰底、12 的平滑圆角，
// 太长时在框里滚动；wrapLines 跟随全局折行设置，关闭时改为横竖双向滚动。
func detailBlock(c *ui.Context, text string, wrapLines bool) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if r := []rune(text); len(r) > 4000 {
		text = string(r[:4000]) + "\n…"
	}
	k := widget.Of(c)
	ui.Column(c).FillWidth().Padding(0, widget.DialogPadding).Children(func() {
		var sc ui.Element
		if wrapLines {
			sc = ui.Scroll(c.Key("detail-wrap"))
		} else {
			sc = ui.ScrollBoth(c.Key("detail-nowrap"))
		}
		box := widget.Surface{Shape: widget.ShapeBlock, Fill: k.DialogBlock, Edge: k.Divider}.Paint(sc).FillWidth().MaxHeight(260).Selectable()
		box.Children(func() {
			el := ui.Text(c, text).FontSize(widget.SizeBodyXS).LineHeight(1.25).Font(widget.Mono).TextColor(k.Secondary).Padding(10, 12)
			if !wrapLines {
				el.NoWrap()
			}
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
func (a *Page) toolCard(c *ui.Context, p *chatPane, pr prompt.Prompt, ts *toolPromptState) {
	detail := ""
	if pr.HasDetail && (len(pr.Input) == 0 || pr.PhoneTool != "") {
		detail = a.promptDetail(c, p, pr)
	} else if len(pr.Input) > 0 {
		var input map[string]any
		_ = json.Unmarshal(pr.Input, &input)
		detail = chatview.ToolDetail(pr.ToolName, input, c.Locale())
	}
	summary := []string{pr.TitleIn(c.Locale())}
	if pr.AgentID != "" {
		summary = append(summary, locales.PromptFromSubagent(cmp.Or(pr.AgentLabelIn(c.Locale()), locales.PromptBackgroundSubagent())))
	}
	if pr.Reason != "" {
		summary = append(summary, pr.Reason)
	}
	f := &p.form
	widget.Panel(c, locales.PromptToolTitle(), strings.Join(summary, "\n"), 460, func() {
		detailBlock(c, detail, a.wrapLines())
		if len(pr.SuggestionLines) > 0 {
			widget.Choice(c, locales.PromptDontAskAgain(), strings.Join(pr.SuggestionLinesIn(c.Locale()), "\n"), widget.MarkCheck, ts.remember).
				OnClick(func() { ts.remember = !ts.remember })
		}
		ui.Box(c).FillWidth().Padding(0, widget.DialogPadding).Children(func() {
			widget.LineInput(c.Key("feedback"), &ts.feedback, 4).Placeholder(locales.PromptDenyPlaceholder()).Label(locales.PromptDenyReason())
		})
	}, func() {
		deny := locales.PromptDeny()
		if ts.hasFeedback() {
			deny = locales.PromptDenyAndTell()
		}
		cardButton(c, deny, false, f.sending, func() {
			a.answer(p, pr, ts.denyReply())
		})
		cardButton(c, locales.PromptAllow(), true, f.sending, func() {
			a.answer(p, pr, ts.allowReply(len(pr.SuggestionLines) > 0))
		})
	})
}

// planMarkdown、planTheme 是计划审批里排计划用的 Markdown 设置（只在界面线程上用）：同 Compose 的 PlanSheet，
// 正文 13，标题和正文一样大、只加粗。
var (
	planMarkdown markdown.Options
	planTheme    markdown.Theme
	planCtx      *ui.Context
	planOpenConv func(string)
	planGetWrap  func() bool
	planSetWrap  func(bool)
)

func stylePlan(c *ui.Context, openConv func(string), getWrap func() bool, setWrap func(bool)) {
	planCtx = c
	planOpenConv = openConv
	planGetWrap = getWrap
	planSetWrap = setWrap
	planTheme = widget.MarkdownBaseTheme(c, widget.SizeBodyS)
	for i := range planTheme.Headings {
		planTheme.Headings[i] = markdown.HeadingStyle{Size: 1, Weight: widget.SemiBold, Top: 0.6, Bottom: 0.3}
	}
	planMarkdown.Theme = &planTheme
	if getWrap != nil {
		planMarkdown.WrapCode = getWrap()
	}
	if planMarkdown.CodeBlock == nil {
		planMarkdown.CodeBlock = chatview.CodeBlockHandler(&planMarkdown, func() bool {
			if planGetWrap != nil {
				return planGetWrap()
			}
			return true
		}, func(on bool) {
			if planSetWrap != nil {
				planSetWrap(on)
			}
		})
	}
	if planMarkdown.OnLink == nil {
		docLink := chatview.DocumentLinkHandler(&planMarkdown, &planCtx)
		planMarkdown.OnLink = func(raw string) {
			if id, ok := sessionproto.ParseConversationURL(raw); ok {
				if planOpenConv != nil {
					planOpenConv(id)
				}
				return
			}
			docLink(raw)
		}
		planMarkdown.LinkMenu = chatview.MarkdownLinkMenu(&planCtx)
	}
}

// planCard 是计划审批（PlanSheet）：计划正文；批准后自动接受改动或逐项确认；不批准就写下要改什么，Claude 接着完善计划。
func (a *Page) planCard(c *ui.Context, p *chatPane, pr prompt.Prompt, ps *planPromptState) {
	var input struct {
		Plan string `json:"plan"`
	}
	_ = json.Unmarshal(pr.Input, &input)
	planText := input.Plan
	if planText == "" && pr.HasDetail {
		planText = a.promptDetail(c, p, pr)
	}
	f := &p.form
	widget.Panel(c, locales.PromptPlanTitle(), "", 520, func() {
		ui.Box(c).FillWidth().Padding(4, widget.DialogPadding).Children(func() {
			stylePlan(c, func(id string) { a.openConversationLink(p, id) }, a.wrapLines, a.setWrapLines)
			markdown.View(c, planText, &planMarkdown).FillWidth()
		})
		for _, m := range []struct{ value, label string }{{"acceptEdits", locales.PromptPlanAcceptEdits()}, {"default", locales.PromptPlanAskEach()}} {
			widget.Choice(c.Key(m.value), m.label, "", widget.MarkRadio, ps.mode == m.value).OnClick(func() { ps.mode = m.value })
		}
		ui.Box(c).FillWidth().Padding(0, widget.DialogPadding).Children(func() {
			widget.LineInput(c.Key("feedback"), &ps.feedback, 4).Placeholder(locales.PromptPlanFeedbackPlaceholder()).Label(locales.PromptPlanFeedbackLabel())
		})
	}, func() {
		cardButton(c, locales.PromptPlanRevise(), false, f.sending || !ps.canRevise(), func() {
			a.answer(p, pr, ps.reviseReply())
		})
		cardButton(c, locales.PromptPlanApprove(), true, f.sending, func() {
			a.answer(p, pr, ps.approveReply())
		})
	})
}

func (a *Page) peerHoldCard(c *ui.Context, p *chatPane, pr prompt.Prompt, hs *peerHoldPromptState) {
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
	widget.Panel(c, locales.PromptPeerHoldTitle(), strings.Join(summary, "\n"), 460, func() {
		detailBlock(c, pr.PeerPreview, a.wrapLines())
		if pr.PeerCanAlways {
			widget.Choice(c, locales.PromptPeerHoldAlways(), "", widget.MarkCheck, hs.always).
				OnClick(func() { hs.always = !hs.always })
		}
	}, func() {
		cardButton(c, locales.PromptPeerHoldDrop(), false, f.sending, func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyDeny})
		})
		if pr.PeerCanDeliver {
			cardButton(c, locales.PromptPeerHoldDeliver(), true, f.sending, func() {
				kind := prompt.ReplyAllow
				if hs.always && pr.PeerCanAlways {
					kind = prompt.ReplyAllowAlways
				}
				a.answer(p, pr, prompt.Reply{Kind: kind})
			})
		}
	})
}

func (a *Page) promptDetail(c *ui.Context, p *chatPane, pr prompt.Prompt) string {
	if p == nil || p.src == nil || p.src.Conv == nil || pr.RequestID == "" {
		return ""
	}
	load := a.hub.PromptDetailLoader(p.src.Backend, p.src.Conv)
	if load == nil {
		return ""
	}
	text, entry := p.form.detail.Resolve(c, pr.RequestID, c.Locale(), false, a.now, nil, load)
	p.form.detail = entry
	return text
}

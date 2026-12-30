package chatpage

import (
	"cmp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// subagentView 是子代理页的界面状态（同手机版 SubagentScreen.kt）：看着 Agent 调用 toolUseID 发起的子代理，
// 它的记录用聊天列表画（条目和聊天里的一样，它又派的子代理也能点进去）。
type subagentView struct {
	toolUseID       string
	conv            *chat.Conversation
	translateRemote *hub.Remote
	mdLoader        atomic.Pointer[func(string) ([]byte, error)]
	fileLoader      atomic.Pointer[func(string, int, int) ([]byte, error)]
	list            *chatview.Chat
	// rev 是套给列表的那一版（chat.Subagent.Rev）；failed 是没看上的原因。
	rev    int
	failed string
	// promptOpen：交给它的指令展开了。
	promptOpen bool
	draft      string
	sending    bool
}

func (a *Page) newSubagentView(p *chatPane, toolUseID string) *subagentView {
	v := &subagentView{toolUseID: toolUseID, conv: p.src.Conv, list: chatview.New()}
	v.list.Now = a.now
	v.list.LoadImage, v.list.LoadInlineImage = p.list.LoadImage, p.list.LoadInlineImage
	fn := a.hub.MarkdownImageLoader(p.src.Backend, p.src.Conv, toolUseID)
	v.mdLoader.Store(&fn)
	fileFn := a.hub.FileImageLoader(p.src.Backend, p.src.Conv, toolUseID)
	v.fileLoader.Store(&fileFn)
	v.list.LoadMarkdownImage = func(target string) ([]byte, error) {
		if f := v.mdLoader.Load(); f != nil && *f != nil {
			return (*f)(target)
		}
		return nil, errMarkdownImageUnbound
	}
	v.list.LoadFileImage = func(target string, maxEdge, minEdge int) ([]byte, error) {
		if f := v.fileLoader.Load(); f != nil && *f != nil {
			return (*f)(target, maxEdge, minEdge)
		}
		return nil, errMarkdownImageUnbound
	}
	v.list.LoadToolDetail = a.toolDetailLoader(p.src.Backend, p.src.Conv, toolUseID)
	v.list.LoadToolDetailFull = a.toolDetailFullLoader(p.src.Backend, p.src.Conv, toolUseID)
	v.list.OpenFileActivity = func(step items.Step) { a.openFileActivity(p, step, toolUseID) }
	v.list.OpenLink = p.list.OpenLink
	v.list.AutoLoadRemote = p.list.AutoLoadRemote
	v.list.WrapLines = p.list.WrapLines
	v.list.SetWrapLines = p.list.SetWrapLines
	v.list.OpenSubagent = func(id string) { a.openSubagent(p, id) }
	v.list.OpenConversation = p.list.OpenConversation
	v.list.OpenImages = func(list []items.Image, index int) { a.openImages(v.list, list, index) }
	v.list.OnOpenFile = p.list.OnOpenFile
	v.list.OnOpenFileAt = p.list.OnOpenFileAt
	v.list.OnOpenEmbed = p.list.OnOpenEmbed
	v.list.ResolveBase = p.list.ResolveBase
	v.list.RenderMermaid = p.list.RenderMermaid
	v.list.NewSVGWebView = p.list.NewSVGWebView
	v.list.Files = a.images
	a.wireStores(v.list, p.src.Backend, p.convID, toolUseID, paneSessionFn(p))
	a.syncThinkingTranslate(v.list, p.src.Backend, &v.translateRemote, true)
	return v
}

func (a *Page) usesPageStack(p *chatPane) bool {
	return a.showSubpage(p)
}

func (a *Page) openSubagent(p *chatPane, toolUseID string) {
	if !a.usesPageStack(p) {
		a.workspaceAgent(p, toolUseID, true)
		return
	}
	v := a.newSubagentView(p, toolUseID)
	p.pages.stack = append(p.pages.stack, subpage{agent: v})
	a.syncAgentWatch(p)
}

// follow 把列表跟到子代理 s 这一版：照协议层收到的增量一段段换（文件改动的对比只丢换掉的那几步），
// 整份推来过、差得太多或对不上时整份换。
func (v *subagentView) follow(s chat.Subagent) {
	changes, ok := s.ChangesSince(v.rev)
	for _, ch := range changes {
		if ch.Full {
			v.list.SetItems(ch.Items)
		} else if v.list.Splice(ch.At, ch.Remove, ch.Items) != nil {
			ok = false
			break
		}
	}
	if !ok {
		v.list.SetItems(s.Items)
	}
	v.rev = s.Rev
}

// subagentState 是对话标题下的状态：核心给的结论（conv.subagent 的 state）换成文案，在跑和结局照任务的说法（taskState）。
// 还没推来时是正在读取。协同工作板的成员照看板的说法（工作中、等待、已终止）。
func subagentState(s chat.Subagent) (string, widget.StatusTone) {
	if s.SwarmStatus != "" {
		t := widget.StatusDisabled
		switch s.State {
		case sessionproto.SubagentRunning:
			t = widget.StatusRunning
		case sessionproto.SubagentFailed:
			t = widget.StatusError
		}
		return chat.SwarmStatusText(s.SwarmStatus, i18n.Locale()), t
	}
	switch s.State {
	case sessionproto.SubagentRunning:
		return taskState(tasks.StateRunning, false)
	case sessionproto.SubagentWaiting:
		return locales.SubagentStateWaiting(), widget.StatusNeutral
	case sessionproto.SubagentCompleted, sessionproto.SubagentFailed, sessionproto.SubagentStopped:
		return taskState(tasks.State(s.State), false)
	case sessionproto.AgentNodeKilled:
		return locales.SubagentStateKilled(), widget.StatusDisabled
	case sessionproto.SubagentReadFailed:
		return locales.SubagentStateReadFailed(), widget.StatusError
	case sessionproto.SubagentMissing:
		return locales.SubagentStateMissing(), widget.StatusDisabled
	case sessionproto.SubagentLoading, "":
		// 空串是第一次推送还没到
		return locales.SubagentStateLoading(), widget.StatusDisabled
	}
	// unfinished 和认不出的值（核心以后加的）
	return locales.SubagentStateUnfinished(), widget.StatusDisabled
}

func noStepsText(s chat.Subagent) string {
	switch {
	case s.State == sessionproto.SubagentMissing:
		return locales.SubagentMissing()
	case s.State == sessionproto.SubagentReadFailed:
		return s.Failure
	case s.State == sessionproto.SubagentLoading, s.State == "":
		return ""
	}
	return locales.SubagentNoSteps()
}

// 子代理与主对话共用聊天列表。标题始终可见，交给它的指令随首条消息滚动。
func (a *Page) subagentPage(p *chatPane, v *subagentView, inRail bool) {
	back := viewstate.Action(func() { a.back(p) })
	if inRail {
		back = viewstate.Action(func() { a.workspaceBack(p) })
	} else {
		ui.Shortcut(0, ui.KeyEscape, back)
		a.workspaceAgentDialogs(p)
		chatBranch(p.dialog.active, func() { a.paneDialogs(p) })
	}
	type controlsKey struct {
		conv    *chat.Conversation
		session string
		enabled bool
	}
	ui.Watch(viewstate.Bind(func() controlsKey { return controlsKey{p.src.Conv, p.state.Session, p.state.CanQuerySubagents()} }), func(k, _ controlsKey) {
		if k.enabled {
			a.queryAgent(p, v.toolUseID)
		}
	})

	// 同一次窗口更新只向会话取一次快照，供列表、页头和状态栏共用。
	current := ui.NewMemoFunc(viewstate.Bind(func() chat.Subagent {
		if p.src.Conv != nil {
			s, _ := p.src.Conv.Subagent(v.toolUseID)
			return s
		}
		return chat.Subagent{}
	}), nil).Get
	l := v.list
	ui.Watch(viewstate.Changes(), func(uint64, uint64) {
		convChanged := p.src.Conv != v.conv
		if convChanged {
			v.conv = p.src.Conv
			l.LoadImage, l.LoadInlineImage = p.list.LoadImage, p.list.LoadInlineImage
			fn := a.hub.MarkdownImageLoader(p.src.Backend, p.src.Conv, v.toolUseID)
			v.mdLoader.Store(&fn)
			fileFn := a.hub.FileImageLoader(p.src.Backend, p.src.Conv, v.toolUseID)
			v.fileLoader.Store(&fileFn)
			l.LoadToolDetail = a.toolDetailLoader(p.src.Backend, p.src.Conv, v.toolUseID)
			l.LoadToolDetailFull = a.toolDetailFullLoader(p.src.Backend, p.src.Conv, v.toolUseID)
		}
		a.syncThinkingTranslate(l, p.src.Backend, &v.translateRemote, convChanged)
		if s := current(); s.Rev != v.rev {
			if s.Rev > 0 && v.failed != "" {
				// 重连后核心会自动恢复订阅。收到记录即可撤掉上次的失败提示。
				v.failed = ""
				viewstate.Refresh()
			}
			v.follow(s)
			if t := p.ws.current(); inRail && t != nil && t.kind == wsAgent && t.top().agent == v && s.Meta != nil {
				name := tasks.SingleLine(s.Meta.Description)
				if row, ok := p.crews.agents.byID(s.Meta.AgentID); ok {
					name = row.name
				}
				if name != "" && t.title != name {
					t.title = name
					viewstate.Refresh()
				}
			}
		}
	})
	l.Header = func() {
		// 计时和流式更新不能重建指令气泡，否则读长指令时选区和滚动位置会丢失。
		type head struct {
			prompt, problem string
			skipped         int
			open            bool
		}
		ui.DynamicOn(viewstate.Bind(func() head {
			s := current()
			prompt := s.Prompt
			if len(s.Items) != 0 && s.Items[0].Kind == items.User && s.Items[0].Peer == "" && s.Items[0].Text == prompt {
				prompt = ""
			}
			return head{prompt, s.ErrorIn(i18n.Locale()), s.Skipped, v.promptOpen}
		}), func(h head) {
			if h.problem != "" {
				textBlock(locales.TasksError(), h.problem, false, true)
			}
			if h.prompt != "" {
				promptBlock(v, h.prompt)
			}
			if h.skipped > 0 {
				widget.Footnote(locales.SubagentStepsSkipped(h.skipped)).Style(style.Padding(8, 0))
			}
		})
	}
	l.Footer = func() {
		ui.Show(func() bool {
			s := current()
			return s.State == sessionproto.SubagentRunning && !subagentTailProducing(s.Items)
		}, func() { working().Style(style.Padding(10, 0, 14, 0)) })
	}
	ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Background(widget.Of().Window)).Children(func() {
		type headerKey struct {
			crews                     crewsKey
			controls                  chat.SubagentControls
			agentID, kind             string
			description               string
			model, state, swarmStatus string
			accessMode                string
			worktreeLabel             string
			worktreePath              string
			toolUses                  int
			stopping, watchFailed     bool
		}
		ui.DynamicOn(viewstate.Bind(func() headerKey {
			s := current()
			var wtPath string
			if s.Worktree != nil {
				wtPath = strings.TrimSpace(s.Worktree.Path)
			}
			key := headerKey{
				crews: p.crews.key, controls: p.agentControls(v.toolUseID), stopping: p.agents.control.stopping,
				state: s.State, swarmStatus: s.SwarmStatus,
				accessMode: s.AccessMode, worktreeLabel: s.WorktreeLabelIn(i18n.Locale()), worktreePath: wtPath,
				toolUses: s.ToolUses, watchFailed: v.failed != "",
			}
			model, effort := key.controls.Model, key.controls.Effort
			if m := s.Meta; m != nil {
				key.agentID, key.kind, key.description = m.AgentID, m.AgentType, m.Description
				model = cmp.Or(m.Model, model)
				effort = cmp.Or(m.Effort, effort)
			}
			key.model = a.subagentModelText(p, s.Harness, model, effort, i18n.Locale())
			return key
		}), func(k headerKey) { a.subagentHeader(p, v, current(), k.controls, k.model, inRail, back) })
		ui.DynamicOn(viewstate.Bind(func() string { return v.failed }), func(failure string) {
			if failure != "" {
				widget.Notice(locales.SubagentWatchFailed(failure), widget.Failure)
			}
		})
		l.ViewWithEmptyState(func() {
			type status struct {
				state, failure string
				watchFailed    bool
			}
			chatBranch(func() status {
				s := current()
				return status{s.State, s.Failure, v.failed != ""}
			}, func() {
				if v.failed == "" {
					a.noSteps(p, v, current())
				}
			})
		})
		a.agentMessageField(p, v)
	})
}

func (a *Page) subagentHeader(p *chatPane, v *subagentView, s chat.Subagent, controls chat.SubagentControls, modelText string, inRail bool, back func()) {
	k := widget.Of()
	var meta chat.SubagentMeta
	if s.Meta != nil {
		meta = *s.Meta
	}
	id := v.toolUseID
	name := cmp.Or(tasks.SingleLine(meta.Description), meta.AgentType, locales.SubagentTitle())
	task, listed := p.state.AgentTask(id)
	started, running := task.StartedAt, task.Running()
	var ended int64
	if task.EndedAt != nil {
		ended = *task.EndedAt
	}
	if tree := p.state.AgentTree; tree != nil {
		for _, r := range tree.Roots {
			if r.ID != "" && (r.ID == id || r.ID == meta.AgentID) {
				id = r.ID
				name = cmp.Or(tasks.SingleLine(r.Role), tasks.SingleLine(r.Label), name)
				if !listed {
					started, ended = r.StartedAt, r.EndedAt
					running = chat.AgentTreeRootOngoing(r, p.state.SessionAlive())
				}
				break
			}
		}
	}
	hint := name
	if meta.AgentType != "" && meta.AgentType != name {
		hint += "\n" + locales.SubagentKind(meta.AgentType)
	}
	if s.ToolUses > 0 {
		hint += "\n" + locales.SubagentToolUses(s.ToolUses)
	}
	bar := ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.NoShrink(true))
	if inRail {
		bar.Style(style.Height(44), style.Padding(0, 16, 0, 8))
	} else {
		bar.Style(style.Height(widget.TitleBarHeight), style.Padding(func() style.Edges {
			return style.Pad(0, 24, 0, 16)
		})).DragWindow()
	}
	bar.Children(func() {
		widget.FlatButton(widget.IconBack, locales.WidgetBack(), widget.FlatMD).OnClick(back)
		agentAvatar(id, agentRowAvatar)
		widget.RowLabel(name, widget.SizeBodyM, k.Text).Style(style.FontWeight(style.Weight(widget.WeightPageTitle))).Tooltip(hint)
		if modelText != "" {
			ui.Text(modelText).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.MaxWidth(style.Percent(46)), style.NoShrink(true), style.SingleLine(true), style.Ellipsis("…")).Tooltip(modelText)
		}
	})
	state, tone := subagentState(s)
	if v.failed != "" {
		state, tone = locales.SubagentStateReadFailed(), widget.StatusError
	}
	var facts []string
	if meta.AgentType != "" && meta.AgentType != name {
		facts = append(facts, meta.AgentType)
	}
	if s.ToolUses > 0 {
		facts = append(facts, locales.SubagentToolUses(s.ToolUses))
	}
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.MinHeight(26), style.Gap(8), style.Padding(0, 16, 6, 24), style.NoShrink(true)).Children(func() {
		ui.Text(state).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.StatusTextColor(k, tone)), style.SingleLine(true), style.NoShrink(true))
		if started > 0 && (running || ended >= started) {
			var clock func() time.Time
			if running {
				elapsed := max(a.now().UnixMilli()-started, 0)
				clock = a.agentClockAfter(time.Second-time.Duration(elapsed%1000)*time.Millisecond, time.Second)
			}
			widget.NumericMeta(func() string {
				elapsed := ended - started
				if clock != nil {
					elapsed = max(clock().UnixMilli()-started, 0)
				}
				return tasks.FormatElapsedIn(i18n.Locale(), elapsed)
			}, k.Secondary)
		}
		if len(facts) > 0 {
			text := strings.Join(facts, " · ")
			// 侧栏过窄时不留半截工具计数，悬停标题仍能读到完整的类型与调用次数。
			space := ui.Box().Style(style.Grow(1), style.MinWidth(0))
			space.Children(func() {
				ui.Show(func() bool { return !inRail || space.Size().Get().Width >= 98 }, func() {
					ui.Text(text).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(style.Percent(100))).Tooltip(text)
				})
			})
		} else {
			ui.Spacer()
		}
		if controls.CanStop && !sessionproto.IsAgentNodeTerminal(s.State) {
			widget.FlatButton(widget.IconStop, locales.TasksStop(), widget.FlatSM).Disabled(p.agents.control.stopping).OnClick(viewstate.Action(func() { p.confirmAgentStop(v.toolUseID) }))
		}
		if listed {
			widget.FlatButton(widget.IconExternal, locales.TasksOwner(), widget.FlatSM).Tooltip(a.chatTitle(p)).OnClick(viewstate.Action(func() {
				if inRail {
					a.workspaceToggle(p)
				} else {
					a.closePages(p)
					a.shell.ShowTasks(false)
				}
			}))
			if task.Running() && !p.state.CanQuerySubagents() && (task.Stopping || slices.Contains(p.state.StoppableSubagents(), task.ID)) {
				label := locales.TasksStop()
				if task.Stopping {
					label = locales.TasksStopping()
				}
				widget.FlatButton(widget.IconStop, label, widget.FlatSM).Disabled(task.Stopping || !p.state.Process).OnClick(viewstate.Action(func() {
					p.pages.stop.open, p.pages.stop.task = true, task
				}))
			}
		}
	})
	wtLabel := s.WorktreeLabelIn(i18n.Locale())
	var wtPath string
	if s.Worktree != nil {
		wtPath = strings.TrimSpace(s.Worktree.Path)
	}
	if wtLabel != "" || wtPath != "" {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6), style.Padding(0, 16, 6, 24), style.NoShrink(true)).Children(func() {
			if s.AccessMode == sessionproto.DelegatedAccessWrite {
				widget.Tag(locales.PromptDelegatedWrite(), widget.StatusWarning)
			} else if s.AccessMode != "" {
				widget.Tag(locales.PromptDelegatedReadOnly(), widget.StatusNeutral)
			}
			text := cmp.Or(wtLabel, wtPath)
			if wtLabel != "" && wtPath != "" && !strings.Contains(wtLabel, wtPath) {
				text = wtLabel + " · " + wtPath
			}
			color := worktreeTextColor(k, s.Worktree)
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.Align(style.Center)).Tooltip(text).Children(func() {
				ui.Icon(widget.IconBranch).Style(style.Width(12), style.Height(12), style.TextColor(color), style.NoShrink(true))
				ui.Text(text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(color), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
			})
		})
	}
	ui.Divider().Style(style.NoShrink(true))
}

func promptBlock(v *subagentView, prompt string) {
	k := widget.Of()
	long := utf8.RuneCountInString(prompt) > 160 || strings.Count(prompt, "\n") > 2
	chatview.PromptBubble(style.Color{}).Style(style.AlignSelf(style.End), style.Margin(4, 0, 12, 0)).ContextMenu(func(m *ui.Menu) {
		m.Item(locales.CommonCopy()).OnClick(func() { chatview.CopyMarkdown(prompt) })
	}).Children(func() {
		text := func() ui.Element {
			return ui.Text(prompt).Style(style.FontSize(widget.SizeBodyXL), style.LineHeight(1.44), style.TextColor(k.Text))
		}
		if long && !v.promptOpen {
			text().Style(style.MaxLines(3), style.Ellipsis("…"))
		} else {
			v.list.SelectableContent(func() ui.Element {
				return ui.Box().Selectable().Children(func() { text() })
			})
		}
		if !long {
			return
		}
		label := locales.SubagentExpandPrompt()
		if v.promptOpen {
			label = locales.SubagentCollapse()
		}
		widget.MutedTextButton(label).Expanded(v.promptOpen).KeepFocus().Style(style.AlignSelf(style.Start), style.Margin(4, 0, 0, -widget.TextButtonPadX)).OnClick(viewstate.Action(func() {
			v.promptOpen = !v.promptOpen
			v.list.ScrollToHeader()
		}))
	})
}

func subagentTailProducing(list []items.Item) bool {
	if len(list) == 0 {
		return false
	}
	last := list[len(list)-1]
	switch last.Kind {
	case items.Answer, items.Thought:
		return last.Streaming
	case items.Work:
		running, _ := items.LastRunningStep(last.Steps)
		return running != nil
	}
	return false
}

func (a *Page) noSteps(p *chatPane, v *subagentView, s chat.Subagent) {
	switch s.State {
	case sessionproto.SubagentRunning:
		working().Style(style.Padding(10, 0, 14, 0))
		return
	case sessionproto.SubagentLoading, "":
		widget.Group("", "", func(l *widget.List) {
			widget.LoadingRow(l, locales.SubagentStateLoading())
		})
		return
	case sessionproto.SubagentReadFailed:
		widget.Group("", "", func(l *widget.List) {
			widget.ErrorRow(l, locales.SubagentStateReadFailed(), s.Failure, func() { a.retryAgentWatch(p, v) })
		})
		return
	}
	if text := noStepsText(s); text != "" {
		widget.Footnote(text).Style(style.Padding(10, 0))
	}
}

func working() ui.Element {
	k := widget.Of()
	return ui.Row().Style(style.Align(style.Center)).Children(func() {
		widget.SpinnerColored(widget.StatusColor(k, widget.StatusRunning)).Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS)).Label(locales.SubagentWorking())
	})
}

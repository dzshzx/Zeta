package chatpage

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// chatPane 是聊天窗格的界面状态：跟着中枢的一个对话（src），换了对话就换一个新的。收到窗口更新通知后，按本地游标
// 从协议层 ReadSince 读出（主线程上），条目的变化依次套给聊天列表。
type chatPane struct {
	convID          string
	src             *hub.Chat
	conv            *chat.Conversation
	translateRemote *hub.Remote
	sessionID       atomic.Value
	mdLoader        atomic.Pointer[func(string) ([]byte, error)]
	fileLoader      atomic.Pointer[func(string, int, int) ([]byte, error)]
	revs            chat.Revs
	itemSeq         uint64
	turnChanges     *[]chat.TurnChange
	turnSeq         uint64
	synced          bool
	list            *chatview.Chat
	state           chat.State
	// harness 是第一次看到这份对话状态时那台设备的工具模型清单；还是它时才拿对话报的清单去更新。
	harness *hub.ModelHarness
	// modelMenu 缓存按当前模型来源与对话状态算好的 ModelMenuSpec，输入不变时直接复用。
	modelMenu *modelMenuCache
	// connected：对话开着、连接在；断线重连期间为假，照旧显示，操作会失败。
	connected bool
	// historyDue：核心读过会话记录（见过 loading_history），读出的条目还没到（loadingHistory）。
	historyDue bool

	draft               string
	input               draftEditor
	editorExpanded      bool
	focusDraft          bool
	dismissedSuggestion string
	// failed 是上次操作没成的原因（显示时用 clientlocales.ErrorText 说），下次操作成了或换了对话时清掉。
	failed error
	// taking：正在取撤回放回输入框的那条；took 是取过的最后一条（uuid）。
	taking    bool
	took      string
	form      promptForm
	asyncForm promptForm
	answering map[string]bool
	usage     bool // 用量弹出框开着
	// att 是输入栏里待发的图和文件；insert 是要插进输入框光标处的字（常用指令），窗口收到更新时插进去。
	att    comp.Attachments
	insert string
	agents agentPanelState
	ws     workspace
	// pages 是盖在聊天窗格上的后台任务页、子代理页（taskpages.go）。
	pages chatPages
	// stepOutputWatches 记着聊天时间线里展开的运行中命令卡片正在订阅的 conv.task_output（taskpages.go）。
	stepOutputWatches map[string]bool
	// artifactPreview 排对话产物页里各张文档卡片上的正文预览（artifacts.go），第一次打开那一页时才建。
	artifactPreview *chatview.Document
	// slash 是斜杠命令提示（slash.go）。
	slash slashMenu
	// find 是对话内查找的查找栏（find.go）。
	find findBar
	// load 是输入栏上的负载标识（hostload.go）。
	load hostLoad
	// crews 是对话里的工作流和协同队伍（crews.go）。
	crews paneCrews
	// waitSince 是当前活动首次显示等待行的时间。收到新的进展后重新计时。
	waitSince time.Time
	// alerted 是提醒过的最后一个等回应的请求；alertNote 是正为它显示着的通知的编号，没有时为空（notify.go）。
	alerted, alertNote string
	// earlier 是载入更早记录的情况：这边发出了请求、上次没读成的原因、那个原因能不能重试。
	earlier struct {
		asked  bool
		failed error
		stale  bool
	}
	// dialog 是聊天窗格上互斥的模态对话框状态（结束对话确认、启动项、工作目录选择，panedialog.go）。
	dialog paneDialog
	// fastGUIRetryBusy 防止双击 run_gui_task 失败卡片的切换备用端点并重试按钮。
	fastGUIRetryBusy bool
}

func imageScopeFor(backend, convKey, subagentID string, sessionFn func() string) func(items.Image) string {
	return func(im items.Image) string {
		if im.Remote() {
			return im.CacheKey()
		}
		if im.Kind == items.Session {
			return backend + "|" + im.CacheKey()
		}
		// 路径即使带版本也可能已被删除，届时需要从当前对话或子代理的工具记录回退。
		return backend + "|" + cmp.Or(sessionFn(), convKey) + "|" + subagentID + "|" + im.CacheKey()
	}
}

func toolDetailScopeFor(backend, subagentID string, sessionFn func() string) func() string {
	return func() string {
		sid := sessionFn()
		if sid == "" {
			return ""
		}
		return backend + "|" + sid + "|" + subagentID
	}
}

var errMarkdownImageUnbound = errors.New("markdown image loader unbound")

func (p *chatPane) syncSessionID() {
	var sid string
	if p.conv != nil {
		sid = p.conv.Session()
	}
	if sid == "" && p.src != nil {
		sid = p.src.Session.ID
	}
	p.sessionID.Store(sid)
}

func paneSessionFn(p *chatPane) func() string {
	return func() string {
		if sid, ok := p.sessionID.Load().(string); ok {
			return sid
		}
		return ""
	}
}

func (a *Page) wireStores(list *chatview.Chat, backend, convKey, subagentID string, sessionFn func() string) {
	list.Images = a.imageStore
	list.ImageScope = imageScopeFor(backend, convKey, subagentID, sessionFn)
	list.MermaidCache = a.mermaidCache
	list.ToolDetails = a.toolDetailStore
	list.ToolDetailScope = toolDetailScopeFor(backend, subagentID, sessionFn)
	list.ThinkingTranslations = a.thinkingTranslateStore
}

func (a *Page) syncPaneThinkingTranslate(p *chatPane, backend string, force bool) {
	if p == nil {
		return
	}
	a.syncThinkingTranslate(p.list, backend, &p.translateRemote, force)
	for _, sp := range p.pages.stack {
		if sp.agent != nil {
			a.syncThinkingTranslate(sp.agent.list, backend, &sp.agent.translateRemote, force)
		}
	}
	for _, t := range p.ws.tabs {
		for _, sp := range t.stack {
			if sp.agent != nil {
				a.syncThinkingTranslate(sp.agent.list, backend, &sp.agent.translateRemote, force)
			}
		}
	}
}

func (a *Page) syncThinkingTranslate(list *chatview.Chat, backend string, boundRemote **hub.Remote, force bool) {
	if list.ThinkingTranslateConfig == nil {
		list.ThinkingTranslateConfig = func() chatview.ThinkingTranslateConfig {
			cs, ready := a.hub.CoreSettings(backend)
			offline := !ready || !a.hub.Usable(backend) || a.hub.Remote(backend) == nil
			return chatview.ThinkingTranslateConfig{
				Backend:         backend,
				Enabled:         cs.ThinkingTranslateEnabled,
				BaseURL:         cs.ThinkingTranslateBaseURL,
				Model:           cs.ThinkingTranslateModel,
				ReasoningEffort: cs.ThinkingTranslateReasoningEffort,
				HasKey:          cs.ThinkingTranslateHasKey,
				KeyRev:          cs.ThinkingTranslateKeyRev,
				Offline:         offline,
			}
		}
	}
	r := a.hub.Remote(backend)
	if !a.hub.Usable(backend) || r == nil {
		if list.TranslateThinking != nil {
			list.TranslateThinking = nil
			list.CancelThinkingTranslations()
		}
		if boundRemote != nil {
			*boundRemote = nil
		}
		if a.thinkingTranslateStore != nil && list.ThinkingTranslateConfig != nil {
			a.thinkingTranslateStore.SyncConfig(list.ThinkingTranslateConfig())
		}
		return
	}
	sameRemote := boundRemote != nil && *boundRemote == r
	if !force && list.TranslateThinking != nil && sameRemote {
		return
	}
	caller, err := a.hub.ThinkingTranslateCaller(backend)
	if err != nil {
		list.TranslateThinking = nil
		if boundRemote != nil {
			*boundRemote = nil
		}
		return
	}
	if boundRemote != nil {
		*boundRemote = r
	}
	list.TranslateThinking = func(ctx context.Context, text, targetLocale string, manual bool) (chatview.ThinkingTranslateResult, error) {
		res, err := caller(ctx, coreapi.ThinkingTranslateRequest{
			Text:   text,
			Lang:   targetLocale,
			Manual: manual,
		})
		if err != nil {
			return chatview.ThinkingTranslateResult{}, err
		}
		return chatview.ThinkingTranslateResult{
			Status:      chatview.ThinkingTranslateStatus(res.Status),
			Translation: res.Translation,
			Reason:      res.Reason,
		}, nil
	}
}

func newChatPane(c *hub.Chat, loadImage func(file, ref string, maxEdge, minEdge int) ([]byte, error)) *chatPane {
	list := chatview.New()
	list.LoadImage = loadImage
	p := &chatPane{convID: c.ConvID, src: c, list: list, focusDraft: c.Fresh()}
	p.syncSessionID()
	p.list.LoadMarkdownImage = func(target string) ([]byte, error) {
		if fn := p.mdLoader.Load(); fn != nil && *fn != nil {
			return (*fn)(target)
		}
		return nil, errMarkdownImageUnbound
	}
	p.list.LoadFileImage = func(target string, maxEdge, minEdge int) ([]byte, error) {
		if fn := p.fileLoader.Load(); fn != nil && *fn != nil {
			return (*fn)(target, maxEdge, minEdge)
		}
		return nil, errMarkdownImageUnbound
	}
	return p
}

func (a *Page) switchFastGUIAndRetry(p *chatPane, endpointID, endpointName string) {
	if p == nil || p.src == nil || a.hub == nil || endpointID == "" || p.fastGUIRetryBusy {
		return
	}
	backend := p.src.Backend
	r := a.hub.Remote(backend)
	if a.hub.Off(backend) || r == nil {
		a.toast = clientlocales.HubOffline(a.hub.Name(backend))
		return
	}
	id := endpointID
	name := strings.TrimSpace(endpointName)
	if name == "" {
		name = id
	}
	finishWrite := r.Settings.BeginWrite()
	p.fastGUIRetryBusy = true
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
		callCtx, cancel := context.WithTimeout(ctx, sessionproto.DefaultCoreCallTimeout)
		defer cancel()
		cs, err := r.Core.SetSettings(callCtx, sessionproto.CoreSettingsPatch{FastGUIActiveID: &id})
		if err != nil {
			return func() {
				p.fastGUIRetryBusy = false
				p.fail(err)
			}
		}
		sendErr := a.hub.SendUser(ctx, conv, coreapi.Outgoing{Text: locales.ChatFastGUIRetryPrompt(name)})
		return func() {
			p.fastGUIRetryBusy = false
			finishWrite(cs)
			if sendErr != nil {
				p.fail(sendErr)
				return
			}
			p.list.ScrollToEnd()
		}
	}, func(err error) {
		p.fastGUIRetryBusy = false
		p.fail(err)
	})
}

func (a *Page) leavePane(p *chatPane) {
	if p == nil {
		return
	}
	if pos, key := p.list.Position(), p.readingKey(); pos.ID != "" && key.session != "" {
		if a.reading == nil {
			a.reading = make(map[sessionKey]chatview.ReadingPosition)
		}
		a.reading[key] = pos
	}
	a.closePages(p)
	a.clearStepOutputWatches(p)
	a.disposeWorkspace(p)
	p.list.CancelThinkingTranslations()
	p.dialog.close()
	a.leaveDraft(p)
}

func (a *Page) wrapLines() bool { return a.hub.Settings().WrapLines() }

func (a *Page) setWrapLines(on bool) {
	if err := a.hub.Settings().SetWrapLines(on); err != nil && a.shell != nil {
		a.shell.Say(locales.CommonSaveFailed(), err.Error())
	}
}

func (a *Page) syncReadingAtBottom() {
	if a.chatOccluded || a.shell.TasksShown() || a.pane == nil || a.showSubpage(a.pane) || a.viewer.Open() {
		a.hub.SetReadingAtBottom(false)
		return
	}
	a.hub.SetReadingAtBottom(a.pane.list.ReadingAtBottom())
}

// Sync 在中枢或窗口状态变化时跟上当前对话：换了对话换一个新的窗格（开着的看大图一起关上）；取走协议层的变化，套给聊天列表；
// 一轮结束而窗口不在前台时发通知；有撤回放回输入框的消息时取过来。
func (a *Page) Sync() {
	c := a.hub.Conv(a.hub.ForegroundID())
	if c == nil {
		a.leavePane(a.pane)
		a.viewer.Close()
		a.pane, a.viewer = nil, nil
		a.syncReadingAtBottom()
		return
	}
	if a.pane == nil || a.pane.convID != c.ConvID {
		a.leavePane(a.pane)
		p := newChatPane(c, a.hub.ImageLoader(c.Backend))
		p.list.Now = a.now
		p.list.LoadEarlier = func() { a.loadEarlier(p, false) }
		p.list.OpenSubagent = func(id string) { a.openSubagent(p, id) }
		p.list.WatchStepOutput = func(stepID string, watch bool) { a.setStepOutputWatch(p, stepID, watch) }
		p.list.StepOutput = func(stepID string) (tasks.Output, bool) {
			if p.src.Conv == nil {
				return tasks.Output{}, false
			}
			return p.src.Conv.TaskOutput(stepID)
		}
		p.list.StepOutputRevision = viewstate.Bind(func() uint64 { return p.revs.TaskOutput })
		p.list.Records = func(it items.Item) (items.Item, []chatview.Record) { return a.records(p, it) }
		p.list.RecordsRevision = func() uint64 { return p.crews.revision }
		p.list.RecordVersion = p.crews.recordVersion
		p.list.OpenConversation = func(id string) { a.openConversationLink(p, id) }
		p.list.HarnessShort = func(h string) string {
			if info, ok := sessionproto.FindHarness(a.hub.Harnesses(p.src.Backend), h); ok {
				return info.Names.Short
			}
			return ""
		}
		p.list.OpenImages = func(list []items.Image, index int) { a.openImages(p.list, list, index) }
		p.list.OnOpenFile = func(path string) { a.openFileLink(p, path) }
		p.list.OnOpenFileAt = func(path string, startLine, endLine int) { a.openFileAt(p, path, startLine, endLine) }
		p.list.OnOpenEmbed = func(embed sessionproto.WebEmbed) { a.openWebEmbed(p, embed) }
		p.list.OpenFileActivity = func(step items.Step) { a.openFileActivity(p, step, "") }
		p.list.OpenCompaction = func(it items.Item) { a.openCompaction(p, it) }
		p.list.SwitchFastGUIAndRetry = func(id, name string) { a.switchFastGUIAndRetry(p, id, name) }
		p.list.ResolveBase = func() (string, string) { return a.resolveBaseDirs(p) }
		p.list.RenderMermaid = a.renderMermaidDiagram
		p.list.NewSVGWebView = a.newSVGWebView
		p.list.Files = a.images
		a.wireStores(p.list, c.Backend, c.ConvID, "", paneSessionFn(p))
		a.syncThinkingTranslate(p.list, c.Backend, &p.translateRemote, true)
		p.list.AutoLoadRemote = a.hub.Settings().AutoLoadRemoteImages
		p.list.WrapLines = a.wrapLines
		p.list.SetWrapLines = a.setWrapLines
		p.list.OnAtEndChange = func(bool) {
			if a.pane == p {
				a.syncReadingAtBottom()
			}
		}
		a.messageCallbacks(p)
		a.viewer.Close()
		a.pane, a.viewer = p, nil
		a.enterDraft(p)
		if key := p.readingKey(); a.reading[key].ID != "" {
			p.list.Resume(a.reading[key])
			delete(a.reading, key)
		}
	} else {
		a.pane.src = c
		a.pane.syncSessionID()
	}
	p := a.pane
	a.syncPaneThinkingTranslate(p, c.Backend, false)
	if c.Conv == nil {
		p.closeLockedLaunch()
		a.syncReadingAtBottom()
		return
	}
	if p.conv != c.Conv {
		p.conv = c.Conv
		p.syncSessionID()
		p.turnChanges = nil
		p.itemSeq, p.turnSeq, p.synced = 0, 0, false
		p.list.LoadImage = a.hub.ImageLoader(c.Backend)
		p.list.LoadInlineImage = a.hub.InlineImageLoader(c.Backend, c.Conv)
		fn := a.hub.MarkdownImageLoader(c.Backend, c.Conv, "")
		p.mdLoader.Store(&fn)
		fileFn := a.hub.FileImageLoader(c.Backend, c.Conv, "")
		p.fileLoader.Store(&fileFn)
		p.list.LoadToolDetail = a.toolDetailLoader(c.Backend, c.Conv, "")
		p.list.LoadToolDetailFull = a.toolDetailFullLoader(c.Backend, c.Conv, "")
		a.syncPaneThinkingTranslate(p, c.Backend, true)
		a.rewatchStepOutputs(p)
	}
	u := c.Conv.ReadSince(p.itemSeq, p.turnSeq, !p.synced)
	p.syncSessionID()
	p.revs = u.Revs
	if p.itemSeq != u.ItemSeq {
		p.turnChanges = nil
	}
	p.itemSeq, p.turnSeq, p.synced = u.ItemSeq, u.TurnSeq, true
	if p.state.Busy != u.State.Busy || p.state.LastActivity != u.State.LastActivity || len(p.state.Prompts) != len(u.State.Prompts) || len(p.state.DelegatedPrompts) != len(u.State.DelegatedPrompts) {
		p.waitSince = time.Time{}
	}
	p.state, p.connected = u.State, u.Connected
	if p.dismissedSuggestion != "" && strings.TrimSpace(u.State.NextSuggestion) != p.dismissedSuggestion {
		p.dismissedSuggestion = ""
	}
	p.pruneAnswering()
	p.syncAsyncForm()
	p.list.WaitingPrompt = p.blockingPrompt()
	p.list.Quote = nil
	if p.src.CwdProblem == nil && !p.state.Blocked && !p.blockingPrompt() && !a.hub.Off(p.src.Backend) {
		p.list.Quote = p.quoteReply
	} else {
		p.editorExpanded = false
	}
	p.crews.sync(p.conv, u, i18n.Locale())
	a.trackDraft(p)
	applyConvItemChanges(p, c.Conv, u.Items)
	p.closeLockedLaunch()
	p.historyDue = (p.historyDue || p.state.LoadingHistory) && len(p.list.Items()) == 0
	a.syncWorkspace(p)
	a.syncAgentWatch(p)
	p.list.Earlier = chatview.Earlier{Skipped: u.State.Earlier, Loading: p.earlier.asked || u.State.EarlierLoading,
		Failed: clientlocales.ErrorText(p.earlier.failed), Retry: !p.earlier.stale}
	a.paneAlerts(p, u.Turns)
	// 同一条只取一次：取走以后核心推来 recalled 为空之前，这一条还挂在状态里
	if r := u.State.Recalled; r != nil && !p.taking && r.UUID != p.took {
		p.taking, p.took = true, r.UUID
		a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
			m, err := conv.TakeRecalled(ctx)
			return func() {
				p.taking = false
				if m != nil {
					p.putBack(*m)
				}
				if err != nil {
					p.fail(err)
				}
			}
		}, func(err error) {
			// 没取成：下次推来时再取
			p.taking, p.took = false, ""
			p.fail(err)
		})
	}
	a.syncReadingAtBottom()
}

func applyConvItemChanges(p *chatPane, conv *chat.Conversation, changes []chat.ItemsChange) {
	for _, ch := range changes {
		var err error
		switch {
		case ch.Full:
			p.list.SetItems(ch.Items)
			continue
		case ch.StepPatch != nil:
			err = p.list.PatchSteps(ch.At, *ch.StepPatch)
		case ch.Append != nil:
			err = p.list.Append(ch.At, *ch.Append)
		default:
			err = p.list.Splice(ch.At, ch.Remove, ch.Items)
		}
		if err != nil {
			p.list.SetItems(conv.Items()) // 对不上了（不该发生）：整份重来
		}
	}
}

func (p *chatPane) recall(text string) {
	p.draft = comp.MergePutBackText(text, p.draft)
}

func (p *chatPane) fail(err error) { p.failed = err }

// runOnPane 在后台对窗格 p 持有的 convID 执行 do，出错时在确认 convID 仍有效后把原因交给 failed；
// 对话已不可用、do 没跑或结果交不回来时，也把原因交给 failed。
func (a *Page) runOnPane(p *chatPane, do func(ctx context.Context, conv *chat.Conversation) error, failed func(error)) {
	if p == nil {
		return
	}
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
		if err := do(ctx, conv); err != nil && failed != nil {
			return func() { failed(err) }
		}
		return nil
	}, failed)
}

func (a *Page) act(do func(ctx context.Context, conv *chat.Conversation) error) {
	p := a.pane
	if p == nil {
		return
	}
	p.failed = nil
	a.runOnPane(p, do, p.fail)
}

func (a *Page) chatTitle(p *chatPane) string {
	switch {
	case strings.TrimSpace(p.state.DisplayTitle()) != "":
		return p.state.DisplayTitle()
	case strings.TrimSpace(hub.SessionLabel(p.src.Session, i18n.Locale())) != "":
		return hub.SessionLabel(p.src.Session, i18n.Locale())
	}
	return clientlocales.ChatNewTitle()
}

func (a *Page) disconnected(p *chatPane) {
	k := widget.Of()
	id := p.src.Backend
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(32)).Children(func() {
		ui.Text(locales.ChatDisconnectedTitle(a.hub.Name(id))).Style(style.FontSize(widget.SizeHeadlineS), style.TextColor(k.Text))
		ui.Text(locales.ChatDisconnectedNote()).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary), style.MaxWidth(520), style.TextAlign(style.Center))
		widget.PrimaryButton(locales.ChatConnect()).OnClick(viewstate.Action(func() { a.shell.SetConnected(id, true) })).Style(style.Margin(12, 0, 0, 0))
		a.newChatHost(p) // 新对话：也能换到别的设备上开（emptychat.go）
	})
}

// View 是聊天窗格：顶上是标题栏，中间聊天列表与右侧可折叠详情轨，底下输入栏一带。
func (a *Page) View() {
	a.deliverNotices()
	ui.Watch(viewstate.Changes(), func(_, _ uint64) { a.deliverNotices() })
	ui.DynamicOn(viewstate.Bind(a.location), func(where chatLocation) {
		if p := where.pane; p != nil && !a.chatSubpage(p) {
			a.showChat(p)
		}
	})
}

// chatBranch 只在决定这一段内容的状态变化时重建，保留旁边的输入框、菜单和滚动位置。
func chatBranch[T comparable](key func() T, build func()) {
	ui.DynamicOn(viewstate.Bind(key), func(T) { build() })
}

func (a *Page) deliverNotices() {
	c := ui.Current()
	if a.pendingCopy != "" {
		c.WriteClipboard(a.pendingCopy)
		a.pendingCopy = ""
	}
	if len(a.pendingOpenURLs) > 0 {
		for _, raw := range a.pendingOpenURLs {
			if ui.SafeToOpen(raw) {
				c.OpenURL(raw)
			}
		}
		a.pendingOpenURLs = nil
	}
	if len(a.toasts) > 0 {
		for _, t := range a.toasts {
			c.AddToast(t)
		}
		a.toasts = nil
	}
	if a.toast != "" {
		c.Toast(a.toast)
		a.toast = ""
	}
}

func (a *Page) showChat(p *chatPane) {
	page := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill))
	page.OnFileDrop(func(files []string) {
		if p.src.Conv != nil && p.src.CwdProblem == nil {
			a.addPaths(p, files)
			viewstate.Refresh()
		}
	})
	page.Children(func() {
		chatBranch(func() string { return strings.Join(p.att.Problems, "\n") }, func() { a.attachProblems(p) })
		a.findShortcuts()
		ui.Show(viewstate.Bind(func() bool { return a.path.open }), func() { a.pathDialog(p) })
		a.savedPrompts(p)
		p.list.QuestionDialog()
		chatBranch(p.dialog.active, func() { a.paneDialogs(p) })
		a.chatHeader(p)
		a.workspaceLayout(p, func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
				a.chatStreamArea(p)
				a.chatBottomArea(p)
				ui.Show(viewstate.Bind(func() bool { return a.centerComposer(p) }), func() {
					a.startActions(p)
					ui.Box().Style(style.Grow(1.25), style.MinHeight(0))
				})
			})
		})
	})
}

type streamState uint8

const (
	streamDisconnected streamState = iota
	streamOpening
	streamLoading
	streamError
	streamEmpty
	streamReady
)

func (a *Page) streamState(p *chatPane) streamState {
	switch {
	case a.hub.Off(p.src.Backend):
		return streamDisconnected
	case p.src.Opening && (p.src.Conv == nil || !p.src.Conv.Seeded() || len(p.list.Items()) == 0):
		return streamOpening
	case p.src.Conv != nil && loadingHistory(p):
		return streamLoading
	case p.src.Conv == nil:
		return streamError
	case emptyChat(p):
		return streamEmpty
	default:
		return streamReady
	}
}

func (a *Page) chatStreamArea(p *chatPane) {
	k := widget.Of()
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Hidden(viewstate.Bind(func() bool { return p.editorExpanded })).Children(func() {
		ui.DynamicOn(viewstate.Bind(func() streamState { return a.streamState(p) }), func(state streamState) {
			switch state {
			case streamDisconnected:
				a.disconnected(p)
			case streamOpening:
				waiting(locales.ChatOpening())
			case streamLoading:
				waiting(locales.ChatLoadingHistory())
			case streamError:
				ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).Children(func() {
					ui.Text(viewstate.Bind(func() string { return clientlocales.ErrorText(p.src.Problem) })).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary), style.MaxWidth(520), style.TextAlign(style.Center))
					a.newChatHost(p)
				})
			case streamEmpty:
				a.emptyState(p)
			case streamReady:
				p.list.Header = func() { a.streamStatus(p, true) }
				p.list.Footer = func() { a.streamStatus(p, false) }
				p.list.View().Style(style.Grow(1), style.MinHeight(0))
				ui.Show(viewstate.Bind(func() bool { return !p.find.open }), p.list.QuestionRail)
				ui.Show(viewstate.Bind(func() bool { return !p.list.AtEnd() }), func() { backToBottom(p) })
			}
		})
		ui.Show(viewstate.Bind(func() bool { return p.find.open && p.src.Conv != nil }), func() { a.findBar(p) })
	})
}

func (a *Page) chatBottomArea(p *chatPane) {
	c := ui.Current()
	expanded := viewstate.Bind(func() bool { return p.editorExpanded })
	grow := style.When(expanded, style.Grow(1), style.MinHeight(0))
	ui.Column().Style(style.Width(style.Fill), style.MaxWidth(chatWidth), style.AlignSelf(style.Center), style.Gap(6), grow,
		style.Padding(func() style.Edges {
			bottom := float32(14)
			if c.Size().Get().Height < 320 {
				bottom = 4
			}
			return style.Pad(4, chatview.ContentInset, bottom, chatview.ContentInset)
		}), style.When(expanded, style.MaxWidth(1024))).Children(func() {
		chatBranch(func() [3]string {
			return [3]string{clientlocales.ErrorText(p.src.CwdProblem), a.hub.ConvLinkProblem(p.convID), clientlocales.ErrorText(p.failed)}
		}, func() { a.chatNotices(p) })
		ui.Column().Style(style.Width(style.Fill), style.Gap(0), grow).Children(func() {
			type trayState struct {
				queued                                  uint64
				crews                                   crewsKey
				rail, busy, blocked, prompted, steering bool
				activity                                chat.TurnActivity
			}
			chatBranch(func() trayState {
				var act chat.TurnActivity
				if len(p.state.Queued) > 0 {
					act = p.state.TurnActivity(p.list.Items(), ui.Current().Locale())
				}
				return trayState{p.revs.Queued, p.crews.key, a.crewDetailsVisible(p), p.state.Busy, p.state.Blocked, p.blockingPrompt(), p.state.Steering, act}
			}, func() {
				if p.src.Conv != nil {
					a.dockTray(p)
				}
			})
			ui.Show(viewstate.Bind(func() bool { return p.src.Conv != nil && len(p.state.EffectivePrompts()) > 0 }), func() {
				// 确认卡片拥有自己的表单；回复推送与用户选择只更新这里。
				a.promptCardView(p)
				ui.Show(viewstate.Bind(func() bool { return !p.blockingPrompt() }), func() { ui.Box().Style(style.Height(6)) })
			})
			ui.Show(viewstate.Bind(func() bool { return p.src.Conv != nil && p.state.Blocked && len(p.state.EffectivePrompts()) == 0 }), func() { a.handoffCard(p) })
			ui.Show(viewstate.Bind(func() bool {
				return p.src.Conv == nil || !p.blockingPrompt() && (len(p.state.EffectivePrompts()) > 0 || !p.state.Blocked)
			}), func() { a.composer(p) })
		})
		ui.Show(expanded, func() {
			k := widget.Of()
			text := locales.ComposerExpandedKeys()
			width := c.ShapeText(text, style.FontSize(widget.SizeBodyXS), 0).Width
			ui.Text(viewstate.Bind(func() string {
				if width > a.chatStreamWidth(p)-24 {
					return locales.ComposerExpandedSend()
				}
				return text
			})).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.AlignSelf(style.Center), style.SingleLine(true), style.NoShrink(true))
		})
	})
}

func (a *Page) inspectorAvailable(p *chatPane) bool {
	if p.src.Conv == nil || a.hub.Off(p.src.Backend) || p.src.Opening || loadingHistory(p) {
		return false
	}
	// 普通会话有工作目录就能从摘要打开文件和变更。空白新对话没有可供查看的会话。
	return hasInspectorContent(p) || len(p.state.Artifacts) > 0 || !emptyChat(p) && (a.workspaceRoot(p) != "" || hasLastTurnChanges(p.list.Items()))
}

// backToBottom 是往上翻看历史时浮在聊天列表底边、输入栏上方居中的「回到底部」（照 ChatGPT 客户端：一圈细边的白色小圆钮，
// 向下的箭头，带阴影）：点了回到最新一条，并接着跟随新内容。列表显示着底部时没有它。
func backToBottom(p *chatPane) {
	if p.list.AtEnd() {
		return
	}
	ui.Row().Key("back-to-bottom").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(backToBottomGap), style.Justify(style.Center)).PassThrough(true).
		Children(func() {
			widget.FloatingButton(widget.IconArrowDown, "").
				Label(locales.ChatScrollToBottom()).Tooltip(locales.ChatScrollToBottom()).
				OnClick(viewstate.Action(p.list.ScrollToEnd))
		})
}

const backToBottomGap = 8

const chatWidth = chatview.ContentFrameWidth

const headerHeight = widget.TitleBarHeight

// 聊天标题和操作在系统菜单栏下方单独占一行，左右入口始终贴着内容区的边。
func (a *Page) chatHeader(p *chatPane) {
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyC, func() { a.copyDirectory(p) })
	ui.Row().Key("thread-header").Style(style.Width(style.Fill), style.Height(headerHeight), style.NoShrink(true), style.Padding(0, 12, 0, 15), style.Align(style.Center), style.Gap(6)).DragWindow().Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center)).Children(func() {
			ui.Show(viewstate.Bind(func() bool { return emptyChat(p) && strings.TrimSpace(p.state.DisplayTitle()) == "" }), func() {
				ui.Show(viewstate.Bind(func() bool { return !a.centerComposer(p) }), func() { a.workingDirectory(p, false) })
			}, func() { a.conversationTitle(p) })
		})
		ui.Show(viewstate.Bind(func() bool { return p.src.Conv != nil && !a.hub.Off(p.src.Backend) }), func() {
			ui.Row().Style(style.Gap(3), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				a.chatMenuButton(p)
				ui.Show(viewstate.Bind(func() bool { return a.inspectorAvailable(p) }), func() { a.inspectorToggleButton(p) })
				a.workspaceToggleButton(p)
			})
		})
	})
}

// 鼠标悬停可查看主机、工具和完整目录，标题菜单保留路径操作，右键可直接复制。
func (a *Page) conversationTitle(p *chatPane) {
	k := widget.Of()
	info := viewstate.Bind(func() string { return a.locationText(p) })
	copyPath := func() { a.copyDirectory(p) }
	widget.MenuButton(func(t ui.Element) {
		t.Key("thread-title").Label(info).Description(locales.ChatLocation()).Tooltip(info).Style(style.Height(32), style.MaxWidth(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(0, 6), style.MinWidth(0), style.Shrink(1))
		t.ContextMenu(a.directoryMenu(p))
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(t).Children(func() {
			ui.Icon(widget.IconGlobe).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(viewstate.Bind(func() style.Color {
				if a.hub.Off(p.src.Backend) {
					return k.Tertiary
				}
				return k.Green.Mix(k.Window, .3)
			})))
			ui.Text(viewstate.Bind(func() string { return a.chatTitle(p) })).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightPageTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			ui.Icon(widget.IconChevronDown).Style(style.Width(12), style.Height(12), style.TextColor(k.Secondary), style.NoShrink(true))
		})
	}, func(m *widget.Menu) {
		m.Heading(a.hub.Name(p.src.Backend) + " · " + a.harness(p).Names.Title)
		if cwd := a.chatCwd(p); cwd != "" {
			m.Add(widget.Entry{Icon: widget.IconFolder, Label: cwd}).Tooltip(cwd).OnClick(copyPath)
			m.Add(widget.Entry{Icon: widget.IconCopy, Label: locales.ChatCopyFilePath(), Shortcut: "Ctrl+Shift+C"}).OnClick(copyPath)
		}
		if newChat(p) {
			m.Item(locales.ChatChangeCwd()).OnClick(viewstate.Action(func() { a.openCwdPicker(p, a.chatCwd(p)) }))
		}
	}).Style(style.MinWidth(0), style.Shrink(1), style.MaxWidth(style.Percent(100)))
}

func waiting(text string) {
	ui.Row().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
		widget.Spinner().Style(style.Width(widget.SpinnerSM), style.Height(widget.SpinnerSM))
		ui.Text(text).Style(style.FontSize(widget.SizeBodyM), style.TextColor(widget.Of().Secondary))
	})
}

// loadingHistory：对话打开了，会话记录的条目还没到。核心答应 conv.open 后才在后台读会话记录（loading_history），
// 读完先推状态（earlier 是没载入的更早条数）、再推条目；条目大时传过来也要一阵。这两段里列表是空的。
// 读完时 earlier 为 0 的（整份都载入了），条目可能本来就没有，不等。
func loadingHistory(p *chatPane) bool {
	return len(p.list.Items()) == 0 && (p.state.LoadingHistory || p.historyDue && p.state.Earlier > 0)
}

func newChat(p *chatPane) bool {
	return p.src.Session.ID == "" && p.state.Session == "" && !p.src.Opening
}

func (p *chatPane) explicitTool() (string, bool) {
	if p != nil && p.state.Harness != "" {
		if h, err := sessionproto.ParseHarness(p.state.Harness); err == nil {
			return h, true
		}
	}
	if p != nil && p.src != nil {
		if h, err := sessionproto.ParseHarness(p.src.Harness()); err == nil {
			return h, true
		}
	}
	return "", false
}

func (p *chatPane) tool() string {
	if h, ok := p.explicitTool(); ok {
		return h
	}
	return sessionproto.DefaultNewHarness()
}

func (a *Page) harness(p *chatPane) sessionproto.HarnessInfo {
	backend := ""
	if p != nil && p.src != nil {
		backend = p.src.Backend
	}
	return Harness(a.hub, backend, p.tool())
}

func (p *chatPane) canSwitchHarness() bool {
	return p != nil && p.src != nil && p.src.Conv != nil && emptyChat(p) && p.state.CanSwitchHarness() && p.src.Conv.CanSwitchHarness()
}

// loadEarlier 载入更早的一页（列表往上翻到顶附近、或点了「载入更早的」时），rest 时一次载完（查找时）。新的经推送从最前面插进来，
// 列表保住正看着的位置。没读成时说原因；会话记录在别处改过的重试没用，不给重试。正在载或不用再试时不发，返回 false。
func (a *Page) loadEarlier(p *chatPane, rest bool) bool {
	if p.earlier.asked || p.earlier.stale {
		return false
	}
	p.earlier.asked, p.earlier.failed = true, nil
	done := func(err error) {
		p.earlier.asked = false
		if err != nil {
			p.earlier.failed = clientlocales.Wrap(err, locales.ChatEarlierFailed)
			p.earlier.stale = chat.IsEarlierStale(err)
		}
	}
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
		err := conv.LoadEarlier(ctx, rest)
		return func() { done(err) }
	}, done)
	return true
}

// chatMenuButton 是顶栏右边的「…」（对话菜单，同手机版聊天页右上角的「更多」）：新对话、在对话中查找，新对话还有启动项，有对话产物时还有产物，有会话号时还有复制对话链接。
func (a *Page) chatMenuButton(p *chatPane) {
	c := ui.Current()
	if p.src.Conv == nil || a.hub.Off(p.src.Backend) {
		return
	}
	copyLink := func() {
		if link := a.hub.ChatLink(p.src); link != "" {
			c.WriteClipboard(link)
			c.Toast(locales.CommonCopied())
		}
	}
	copyCode := func() {
		code := p.list.LastCodeBlock()
		if code == "" {
			c.Toast(locales.ChatNoCode())
			return
		}
		c.WriteClipboard(code)
		c.Toast(locales.CommonCopied())
	}
	ui.Shortcut(ui.Ctrl|ui.Alt, ui.KeyL, copyLink)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeySemicolon, copyCode)
	var trigger ui.Element
	widget.MenuButton(func(t ui.Element) {
		trigger = t
		widget.IconButtonOf(t, widget.IconThreadMore, locales.ChatActions())
	}, func(m *widget.Menu) {
		m.Add(widget.Entry{Icon: widget.IconNewChat, Label: locales.CommonNewChat(), Shortcut: "Ctrl+N"}).OnClick(viewstate.Action(func() {
			a.shell.NewChat()
		}))
		if p.state.CanEnd() {
			m.Add(widget.Entry{Icon: widget.IconStop, Label: locales.SessionEnd()}).OnClick(viewstate.Action(func() {
				trigger.Focus()
				a.endChat(p, false)
			}))
		}
		m.Add(widget.Entry{Icon: widget.IconSearch, Label: locales.ShortcutFind(), Shortcut: "Ctrl+F"}).OnClick(viewstate.Action(a.OpenFind))
		if a.HasOutline() {
			m.Add(widget.Entry{Icon: widget.IconOutline, Label: locales.ChatQuestions()}).OnClick(viewstate.Action(a.OpenOutline))
		}
		if p.canSwitchHarness() {
			m.Add(widget.Entry{
				Icon:     widget.IconSettings,
				Label:    locales.ComposerLaunch(),
				On:       a.launchSet(p),
				Disabled: !p.connected || p.src.CwdProblem != nil,
			}).OnClick(viewstate.Action(func() {
				trigger.Focus()
				a.openLaunch(p)
			}))
		}
		if n := len(p.state.Artifacts); n > 0 {
			m.Add(widget.Entry{Icon: widget.IconFolder, Label: locales.ChatArtifactsCount(n)}).OnClick(viewstate.Action(func() {
				a.openWorkspace(p, wsArtifacts)
			}))
		}
		if len(p.list.Items()) > 0 {
			m.Add(widget.Entry{Icon: widget.IconCopy, Label: locales.ChatCopyLastCode(), Shortcut: "Ctrl+Shift+;"}).OnClick(copyCode)
		}
		if a.hub.ChatLink(p.src) != "" {
			m.Add(widget.Entry{Icon: widget.IconLink, Label: locales.SessionCopyLink(), Shortcut: "Ctrl+Alt+L"}).OnClick(copyLink)
		}
	})
}

// openConversationLink 处理回答或思考里点击的 conversation://<id> 链接：先查本地列表缓存，
// 未命中则向当前主机核心发 sessions.lookup 核对，确认存在后再打开目标会话；缺失时弹出轻提示。
func (a *Page) openConversationLink(p *chatPane, id string) {
	if p == nil || id == "" {
		return
	}
	backend := p.src.Backend
	if s, ok := a.hub.Session(backend, id); ok {
		a.openListed(s)
		return
	}
	r := a.hub.Remote(backend)
	if r == nil {
		a.toast = locales.ChatConversationNotFound()
		return
	}
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, ok, _ := hub.LookupRemoteSession(ctx, r, backend, id)
		return func() {
			if ok {
				a.openListed(s)
			} else {
				a.toast = locales.ChatConversationNotFound()
			}
		}
	})
}

func (a *Page) toolDetailLoader(backend string, conv *chat.Conversation, subagentID string) func(stepID, locale string) (string, *items.Diff, error) {
	load := a.hub.ToolDetailLoader(backend, conv, subagentID)
	if load == nil {
		return nil
	}
	return func(stepID, locale string) (string, *items.Diff, error) {
		res, err := load(stepID, locale)
		return res.Text, res.Diff, err
	}
}

func (a *Page) toolDetailFullLoader(backend string, conv *chat.Conversation, subagentID string) func(stepID, locale string, full bool) (chatview.ToolDetailValue, error) {
	load := a.hub.ToolDetailFullLoader(backend, conv, subagentID)
	if load == nil {
		return nil
	}
	return func(stepID, locale string, full bool) (chatview.ToolDetailValue, error) {
		res, err := load(stepID, locale, full)
		if err != nil {
			return chatview.ToolDetailValue{}, err
		}
		return chatview.ToolDetailValue{
			Text:             res.Text,
			Head:             res.Head,
			Result:           res.Result,
			FileActivityView: res.FileActivityView,
			Diff:             res.Diff,
			Truncated:        res.Truncated,
			TotalLines:       res.TotalLines,
			TotalBytes:       res.TotalBytes,
			Degraded:         res.Degraded,
		}, nil
	}
}

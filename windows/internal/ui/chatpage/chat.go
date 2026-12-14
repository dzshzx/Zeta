package chatpage

import (
	"cmp"
	"context"
	"strings"
	"time"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// chatPane 是聊天窗格的界面状态：跟着中枢的一个对话（src），换了对话就换一个新的。对话的状态和条目每一帧开头按本地游标
// 从协议层 ReadSince 读出（主线程上），条目的变化依次套给聊天列表。
type chatPane struct {
	convID  string
	src     *hub.Chat
	conv    *chat.Conversation
	itemSeq uint64
	turnSeq uint64
	synced  bool
	list    *chatview.Chat
	state   chat.State
	// harness 是第一次看到这份对话状态时那台设备的工具模型清单；还是它时才拿对话报的清单去更新。
	harness *hub.ModelHarness
	// modelMenu 缓存按当前模型来源与对话状态算好的 ModelMenuSpec，输入不变时每帧直接复用。
	modelMenu modelMenuCache
	// connected：对话开着、连接在；断线重连期间为假，照旧显示，操作会失败。
	connected bool
	// modelsRev 在对话报来的模型清单可能变了时递增（中枢的 Revs.Composer）。
	modelsRev uint64
	// historyDue：核心读过会话记录（见过 loading_history），读出的条目还没到（loadingHistory）。
	historyDue bool

	draft          string
	caret          inputCaret
	focusDraft     bool // 新对话首次可输入时聚焦一次，收放侧栏时不抢走搜索焦点。
	input          draftEditor
	editorExpanded bool
	// failed 是上次操作没成的原因（显示时用 clientlocales.ErrorText 说），下次操作成了或换了对话时清掉。
	failed error
	// taking：正在取撤回放回输入框的那条；took 是取过的最后一条（uuid）。
	taking    bool
	took      string
	form      promptForm
	asyncForm promptForm
	usage     bool // 用量弹出框开着
	// att 是输入栏里待发的图和文件；insert 是要插进输入框光标处的字（常用指令），下一帧建输入框时插进去。
	att    comp.Attachments
	insert string
	// acts 是消息操作（编辑、确认框，msgactions.go）。
	acts msgActions
	// inspectorOpen 控制右侧「会话详情轨」是否展开；inspectorTouched 记录用户是否手动切换过展开态。
	inspectorOpen    bool
	inspectorTouched bool
	// pages 是盖在聊天窗格上的后台任务页、子代理页（taskpages.go）。
	pages chatPages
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
	// wait 是等待行上「已等待 N 秒」从哪一刻算起。
	wait waitMark
	// alerted 是提醒过的最后一个等回应的请求；alertNote 是正为它显示着的通知的编号，没有时为空（notify.go）。
	alerted, alertNote string
	// earlier 是载入更早记录的情况：这边发出了请求、上次没读成的原因、那个原因能不能重试。
	earlier struct {
		asked  bool
		failed error
		stale  bool
	}
	// dialog 是聊天窗格上互斥的模态对话框状态（结束对话确认、消息确认、启动项、MCP 面板、工作目录选择，panedialog.go）。
	dialog paneDialog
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

func paneSessionFn(p *chatPane) func() string {
	return func() string {
		if p.conv != nil {
			if sid := p.conv.Session(); sid != "" {
				return sid
			}
		}
		return p.src.Session.ID
	}
}

func (a *Page) wireStores(list *chatview.Chat, backend, convKey, subagentID string, sessionFn func() string) {
	list.Images = a.imageStore
	list.ImageJobs = &a.imageJobs
	list.ImageScope = imageScopeFor(backend, convKey, subagentID, sessionFn)
	list.ToolDetails = a.toolDetailStore
	list.ToolDetailScope = toolDetailScopeFor(backend, subagentID, sessionFn)
}

func newChatPane(c *hub.Chat, loadImage func(file, ref string, maxEdge, minEdge int) ([]byte, error)) *chatPane {
	list := chatview.New()
	list.LoadImage = loadImage
	return &chatPane{convID: c.ConvID, src: c, list: list, focusDraft: c.Fresh()}
}

func (a *Page) leavePane(p *chatPane) {
	if p == nil {
		return
	}
	if pos, key := p.list.Position(), p.readingKey(); pos.ID != "" && key.session != "" && p.acts.editing == nil {
		if a.reading == nil {
			a.reading = make(map[sessionKey]chatview.ReadingPosition)
		}
		a.reading[key] = pos
	}
	a.closePages(p)
	p.dialog.close()
	a.leaveDraft(p)
}

func (a *Page) wrapLines() bool { return a.hub.Settings().WrapLines() }

func (a *Page) setWrapLines(on bool) {
	if err := a.hub.Settings().SetWrapLines(on); err != nil && a.shell != nil {
		a.shell.Say(locales.CommonSaveFailed(), err.Error())
	}
}

// Sync 在每一帧开头跟上中枢的对话：换了对话换一个新的窗格（开着的看大图一起关上）；取走协议层的变化，套给聊天列表；
// 一轮结束而窗口不在前台时发通知；有撤回放回输入框的消息时取过来。
func (a *Page) Sync() {
	c := a.hub.Conv(a.hub.ForegroundID())
	if c == nil {
		a.leavePane(a.pane)
		a.viewer.Close()
		a.pane, a.viewer = nil, nil
		return
	}
	if a.pane == nil || a.pane.convID != c.ConvID {
		a.leavePane(a.pane)
		p := newChatPane(c, a.hub.ImageLoader(c.Backend))
		p.list.Now = a.now
		p.list.LoadEarlier = func() { a.loadEarlier(p, false) }
		p.list.OpenSubagent = func(id string) { a.openSubagent(p, id) }
		p.list.Records = func(it items.Item) (items.Item, []chatview.Record) { return a.records(p, it) }
		p.list.OpenConversation = func(id string) { a.openConversationLink(p, id) }
		p.list.HarnessShort = func(h string) string {
			if info, ok := sessionproto.FindHarness(a.hub.Harnesses(p.src.Backend), h); ok {
				return info.Names.Short
			}
			return ""
		}
		p.list.OpenImages = func(list []items.Image, index int) { a.openImages(p.list, list, index) }
		p.list.OnOpenFile = func(path string) { a.openFileLink(p, path) }
		p.list.NewSVGWebView = a.newSVGWebView
		p.list.Files = a.images
		a.wireStores(p.list, c.Backend, c.ConvID, "", paneSessionFn(p))
		p.list.AutoLoadRemote = a.hub.Settings().AutoLoadRemoteImages
		p.list.WrapLines = a.wrapLines
		p.list.SetWrapLines = a.setWrapLines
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
	}
	p := a.pane
	if c.Conv == nil {
		return
	}
	if p.conv != c.Conv {
		p.conv = c.Conv
		p.itemSeq, p.turnSeq, p.synced = 0, 0, false
		p.list.LoadInlineImage = a.hub.InlineImageLoader(c.Backend, c.Conv)
		p.list.LoadMarkdownImage = a.hub.MarkdownImageLoader(c.Backend, c.Conv, "")
		p.list.LoadToolDetail = a.toolDetailLoader(c.Backend, c.Conv, "")
	}
	u := c.Conv.ReadSince(p.itemSeq, p.turnSeq, !p.synced)
	p.itemSeq, p.turnSeq, p.synced = u.ItemSeq, u.TurnSeq, true
	p.state, p.connected, p.modelsRev = u.State, u.Connected, u.Revs.Composer
	p.syncAsyncForm()
	p.list.WaitingPrompt = p.blockingPrompt()
	p.crews.sync(p.conv, u, i18n.Locale())
	syncInspectorOpen(p)
	a.trackDraft(p)
	applyConvItemChanges(p, c.Conv, u.Items)
	p.historyDue = (p.historyDue || p.state.LoadingHistory) && len(p.list.Items()) == 0
	a.syncMessageActions(p)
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

func (a *Page) disconnected(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	id := p.src.Backend
	ui.Column(c).Grow(1).Center().Gap(10).Padding(32).Children(func() {
		ui.Text(c, locales.ChatDisconnectedTitle(a.hub.Name(id))).FontSize(widget.SizeHeadlineS).TextColor(k.Text)
		ui.Text(c, locales.ChatDisconnectedNote()).FontSize(widget.SizeBodyM).
			TextColor(k.Secondary).MaxWidth(520).TextAlign(ui.Center)
		widget.PrimaryButton(c, locales.ChatConnect()).OnClick(func() { a.shell.SetConnected(id, true) }).Margin(12, 0, 0, 0)
		a.newChatHost(c, p) // 新对话：也能换到别的设备上开（emptychat.go）
	})
}

// View 是聊天窗格：顶上是标题栏，中间聊天列表与右侧可折叠详情轨，底下输入栏一带。
func (a *Page) View(c *ui.Context) {
	if a.pendingCopy != "" {
		c.Services().WriteClipboard(a.pendingCopy)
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
	p := a.pane
	if a.chatSubpage(c, p) {
		return
	}
	page := ui.Column(c).Fill()
	// 拖进窗口的文件、文件夹收成附件
	if files := page.DroppedFiles(); len(files) > 0 && p.src.Conv != nil && p.src.CwdProblem == nil {
		a.addPaths(p, files)
	}
	page.Children(func() {
		a.attachProblems(c, p)
		a.findShortcuts(c, p)
		a.pathDialog(c, p)
		a.savedPrompts(c, p)
		p.list.QuestionDialog(c)
		a.paneDialogs(c, p)
		canCompose := p.src.Conv != nil && p.src.CwdProblem == nil && !p.state.Blocked && !p.blockingPrompt() && !a.hub.Off(p.src.Backend)
		if !canCompose || p.find.open {
			p.editorExpanded = false
		}
		centered := canCompose && len(p.state.Prompts) == 0 && !p.editorExpanded && a.centerComposer(c, p)
		a.chatHeader(c, p, centered)
		ui.Row(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
				if !p.editorExpanded {
					// 隔离每个会话的滚动容器。旧容器的像素偏移会覆盖新列表的跟底状态。
					a.chatStreamArea(c.Key(p.convID), p, centered)
				}
				// 输入框始终在同一层。发出首条消息、调整窗口大小时保留输入焦点和正在组的字。
				a.chatBottomArea(c, p)
				if centered {
					a.startActions(c, p)
					ui.Box(c).Grow(1.25).MinHeight(0)
				}
			})
			if a.showInspectorRail(c, p) {
				a.inspectorRail(c, p)
			}
		})
	})
}

func (a *Page) chatStreamArea(c *ui.Context, p *chatPane, centered bool) {
	k := widget.Of(c)
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		showingList := false
		switch {
		case a.hub.Off(p.src.Backend):
			a.disconnected(c, p)
		case p.src.Opening && (p.src.Conv == nil || !p.src.Conv.Seeded() || len(p.list.Items()) == 0):
			waiting(c, locales.ChatOpening())
		case p.src.Conv != nil && loadingHistory(p):
			waiting(c, locales.ChatLoadingHistory())
		case p.src.Conv == nil:
			ui.Column(c).Grow(1).Center().Padding(32).Children(func() {
				ui.Text(c, clientlocales.ErrorText(p.src.Problem)).FontSize(widget.SizeBodyM).TextColor(k.Secondary).MaxWidth(520).TextAlign(ui.Center)
				a.newChatHost(c, p) // 新对话：也能换到别的设备上开（emptychat.go）
			})
		case emptyChat(p):
			a.emptyState(c, p, centered)
		default:
			showingList = true
			a.syncStreamStatus(c, p)
			p.list.Quote = nil
			p.list.EditUser = nil
			if p.src.CwdProblem == nil && !p.state.Blocked && !p.blockingPrompt() {
				p.list.Quote = p.quoteReply
				if p.canRewind() {
					p.list.EditUser = func(user items.Item, later int) { a.beginEdit(p, user, later); p.caret.restore() }
				}
			}
			p.list.View(c).Grow(1).MinHeight(0)
			if !p.find.open {
				p.list.QuestionRail(c)
			}
			backToBottom(c, p)
		}
		if !showingList && p.src.Conv != nil {
			clearStreamStatus(c, p)
		}
		if p.find.open && p.src.Conv != nil {
			a.findBar(c, p) // 浮在右上角
		}
	})
}

func (a *Page) chatBottomArea(c *ui.Context, p *chatPane) {
	_, height := c.Size()
	bottom := float32(16)
	if height < 320 {
		bottom = 4
	}
	dock := ui.Column(c.Key("dock")).FillWidth().MaxWidth(chatWidth).AlignSelf(ui.Center).Padding(4, 12, bottom, 12).Gap(6)
	if p.editorExpanded {
		dock.Grow(1).MinHeight(0).MaxWidth(1024)
	}
	dock.Children(func() {
		a.chatNotices(c, p)
		body := ui.Column(c.Key("body")).FillWidth()
		if p.editorExpanded {
			body.Grow(1).MinHeight(0)
		}
		body.Children(func() {
			if p.src.Conv != nil {
				a.dockTray(c, p)
			}
			switch {
			case p.src.Conv != nil && len(p.state.Prompts) > 0:
				a.promptCard(c, p)
				if !p.blockingPrompt() {
					ui.Box(c).Height(6)
					a.composer(c, p)
				}
			case p.state.Blocked && p.src.Conv != nil:
				a.handoffCard(c, p) // 别处运行：输入栏换成接管的卡片（handoff.go）
			default:
				a.composer(c, p)
			}
		})
		if p.editorExpanded {
			hint := locales.ComposerExpandedKeys()
			w, _ := c.MeasureText(0, ui.Span{Text: hint, Size: widget.SizeBodyXS})
			if w > a.chatStreamWidth(c, p)-24 {
				hint = locales.ComposerExpandedSend()
			}
			ui.Text(c, hint).FontSize(widget.SizeBodyXS).TextColor(widget.Of(c).Secondary).AlignSelf(ui.Center).SingleLine().Shrink(0)
		}
	})
}

func (a *Page) inspectorAvailable(p *chatPane) bool {
	return p.src.Conv != nil && !a.hub.Off(p.src.Backend) && !p.src.Opening && !loadingHistory(p) && hasInspectorContent(p)
}

func (a *Page) showInspectorRail(c *ui.Context, p *chatPane) bool {
	return p.inspectorOpen && a.inspectorAvailable(p) && a.inspectorFits(c)
}

// backToBottom 是往上翻看历史时浮在聊天列表底边、输入栏上方居中的「回到底部」（照 ChatGPT 客户端：一圈细边的白色小圆钮，
// 向下的箭头，带阴影）：点了回到最新一条，并接着跟随新内容。列表显示着底部时没有它。
func backToBottom(c *ui.Context, p *chatPane) {
	if p.list.AtEnd() {
		return
	}
	ui.Row(c.Key("back-to-bottom")).Absolute().Left(0).Right(0).Bottom(backToBottomGap).Justify(ui.Center).PassThrough().
		Children(func() {
			widget.FloatingButton(c, widget.IconArrowDown, "").
				Label(locales.ChatScrollToBottom()).Tooltip(locales.ChatScrollToBottom()).
				OnClick(p.list.ScrollToEnd)
		})
}

const backToBottomGap = 8

// 宽窗上让输入文字与回答正文共用左边线。两侧各有外边距、面板内边距和文本框内边距。
const chatWidth = chatview.ContentWidth + 2*(12+composerPadding+draftPadding)

const headerHeight = widget.TitleBarHeight

// 新对话居中时顶栏只留窗口拖动区域和菜单。其他状态在这里显示标题、设备、工具和目录。
func (a *Page) chatHeader(c *ui.Context, p *chatPane, centered bool) {
	start := float32(20)
	if a.shell.SidebarHidden() {
		start = 96 // 让出左上角浮着的展开侧栏、新对话两个按钮
	}
	end := widget.EndInset(c, 20)
	hasActions := p.src.Conv != nil && !a.hub.Off(p.src.Backend)
	if hasActions {
		end = widget.EndInset(c, chatMenuInset)
	}
	bar := ui.Row(c).FillWidth().Height(headerHeight).Shrink(0).Padding(0, end, 0, start).Gap(12).
		AlignItems(ui.Center).DragWindow()
	bar.Children(func() {
		if centered {
			ui.Spacer(c)
		} else {
			k := widget.Of(c)
			ui.Column(c).Grow(1).MinWidth(0).Justify(ui.Center).Gap(1).Children(func() {
				ui.Text(c, a.chatTitle(p)).FontSize(widget.SizeHeadlineXS).FontWeight(widget.WeightPageTitle).TextColor(k.Text).
					SingleLine().Ellipsis("…").MaxWidthPercent(100)
				a.workingDirectory(c, p, false)
			})
		}
		if hasActions {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				if !centered && !emptyChat(p) && a.chatStreamWidth(c, p) >= 440 {
					widget.IconButton(c, widget.IconSearch, locales.ChatFindInThread()).KeyShortcuts(ui.Cmd, ui.KeyF).KeepFocus().OnClick(p.openFind)
				}
				if a.inspectorAvailable(p) {
					a.inspectorToggleButton(c, p)
				}
				a.chatMenuButton(c, p)
			})
		}
	})
}

func waiting(c *ui.Context, text string) {
	ui.Row(c).Grow(1).Center().Gap(8).Children(func() {
		widget.Spinner(c).Size(widget.SpinnerSM, widget.SpinnerSM)
		ui.Text(c, text).FontSize(widget.SizeBodyM).TextColor(widget.Of(c).Secondary)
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

func (p *chatPane) tool() string {
	if p != nil && p.state.Harness != "" {
		return sessionproto.NormalizeHarness(p.state.Harness)
	}
	if p != nil && p.src != nil {
		return p.src.Harness()
	}
	return sessionproto.NormalizeHarness("")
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

// chatMenuInset 是顶栏右侧操作区离右边（或系统按钮）多远。
const chatMenuInset = 12

// chatMenuButton 是顶栏右边的「…」（对话菜单，同手机版聊天页右上角的「更多」）：新对话、在对话中查找，新对话还有启动项，Claude Code 对话还有 MCP 服务器，有对话产物时还有产物，有消息时可复制最后一个代码块，有会话号时还可复制对话链接。
func (a *Page) chatMenuButton(c *ui.Context, p *chatPane) {
	if p.src.Conv == nil || a.hub.Off(p.src.Backend) {
		return
	}
	copyLink := func() {
		if link := a.hub.ChatLink(p.src); link != "" {
			c.Services().WriteClipboard(link)
			c.Toast(locales.CommonCopied())
		}
	}
	c.OnWindowShortcut(ui.Ctrl|ui.Alt, ui.KeyL, copyLink)
	copyCode := func() {
		code := p.list.LastCodeBlock()
		if code == "" {
			c.Toast(locales.ChatNoCode())
			return
		}
		c.Services().WriteClipboard(code)
		c.Toast(locales.CommonCopied())
	}
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeySemicolon, copyCode)
	var trigger ui.Element
	widget.MenuButton(c, func(t ui.Element) {
		trigger = t
		widget.IconButtonOf(c, t, widget.IconMore, locales.ChatActions())
	}, func(m *widget.Menu) {
		if m.Add(widget.Entry{Icon: widget.IconNewChat, Label: locales.CommonNewChat(), Shortcut: "Ctrl+N"}) {
			a.shell.NewChat()
		}
		if p.state.CanEnd() && m.Add(widget.Entry{Icon: widget.IconStop, Label: locales.SessionEnd()}) {
			trigger.Focus()
			a.endChat(p, false)
		}
		if m.Add(widget.Entry{Icon: widget.IconSearch, Label: locales.ShortcutFind(), Shortcut: "Ctrl+F"}) {
			p.openFind()
		}
		if a.HasOutline() && m.Add(widget.Entry{Icon: widget.IconOutline, Label: locales.ChatQuestions()}) {
			a.OpenOutline()
		}
		if p.canSwitchHarness() && m.Add(widget.Entry{
			Icon:     widget.IconSettings,
			Label:    locales.ComposerLaunch(),
			On:       a.launchSet(p),
			Disabled: !p.connected || p.src.CwdProblem != nil,
		}) {
			trigger.Focus()
			a.openLaunch(p)
		}
		if a.harness(p).Caps.MCPPanel && m.Add(widget.Entry{Icon: widget.IconServer, Label: locales.McpTitle()}) {
			trigger.Focus()
			a.openMCP(p)
		}
		if n := len(p.state.Artifacts); n > 0 && m.Add(widget.Entry{Icon: widget.IconFolder, Label: locales.ChatArtifactsCount(n)}) {
			p.openArtifacts()
		}
		if len(p.list.Items()) > 0 && m.Add(widget.Entry{Icon: widget.IconCopy, Label: locales.ChatCopyLastCode(), Shortcut: "Ctrl+Shift+;"}) {
			copyCode()
		}
		if a.hub.ChatLink(p.src) != "" && m.Add(widget.Entry{Icon: widget.IconLink, Label: locales.SessionCopyLink(), Shortcut: "Ctrl+Alt+L"}) {
			copyLink()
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

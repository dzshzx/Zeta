package chatpage

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"time"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/dirpicker"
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
	// historyDue：核心读过会话记录（见过 loading_history），读出的条目还没到（loadingHistory）。
	historyDue bool

	draft string
	// marks 是输入框里 Markdown 的显示样式（widget.MarkdownMarks），按 draft 缓存。只改显示，发出去的还是原文。
	marks widget.MarkdownCache
	// failed 是上次操作没成的原因（显示时用 clientlocales.ErrorText 说），下次操作成了或换了对话时清掉。
	failed error
	// taking：正在取撤回放回输入框的那条；took 是取过的最后一条（uuid）。
	taking bool
	took   string
	form   promptForm
	usage  bool // 用量弹出框开着
	// att 是输入栏里待发的图和文件；insert 是要插进输入框光标处的字（常用指令），下一帧建输入框时插进去。
	att    comp.Attachments
	insert string
	// acts 是消息操作（编辑、确认框，msgactions.go）。
	acts msgActions
	// todo 是输入栏上方的任务清单条（todostrip.go）。
	todo todoStrip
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
	// wait 是等待行上「已等待 N 秒」从哪一刻算起。
	wait waitMark
	// alerted 是提醒过的最后一个等回应的请求；alertNote 是正为它显示着的通知的编号，没有时为空（notify.go）。
	alerted, alertNote string
	// cwd 是新对话顶栏上换工作目录的远程目录选择器。
	cwd dirpicker.Dialog
	// earlier 是载入更早记录的情况：这边发出了请求、上次没读成的原因、那个原因能不能重试。
	earlier struct {
		asked  bool
		failed error
		stale  bool
	}
	launch launchState
	// mcp 是对话菜单里打开的 MCP 服务器面板（mcp.go）。
	mcp mcpPanel
	// askEnd 是顶栏菜单点「结束对话」后的确认框。
	askEnd bool
}

// newChatPane 是对话 c 的窗格：会话记录里的图经 loadImage 取，回答里写的图（主机上的文件、网址）经 loadLinked 取。
func newChatPane(c *hub.Chat, loadImage func(file, ref string, maxEdge int) ([]byte, error), loadLinked func(url string) ([]byte, error)) *chatPane {
	list := chatview.New()
	list.LoadImage, list.LoadMarkdownImage = loadImage, loadLinked
	return &chatPane{convID: c.ConvID, src: c, list: list}
}

// Sync 在每一帧开头跟上中枢的对话：换了对话换一个新的窗格（开着的看大图一起关上）；取走协议层的变化，套给聊天列表；
// 一轮结束而窗口不在前台时发通知；有撤回放回输入框的消息时取过来。
func (a *Page) Sync() {
	c := a.hub.Conv(a.hub.ForegroundID())
	if c == nil {
		a.leaveDraft(a.pane)
		a.pane, a.viewer = nil, nil
		return
	}
	if a.pane == nil || a.pane.convID != c.ConvID {
		a.leaveDraft(a.pane)
		p := newChatPane(c, a.hub.ImageLoader(c.Backend), a.hub.LinkedImageLoader(c.Backend))
		p.list.Now = a.now
		p.list.LoadEarlier = func() { a.loadEarlier(p, false) }
		p.list.OpenSubagent = func(id string) { a.openSubagent(p, id) }
		p.list.OpenImages = func(list []items.Image, index int) { a.openImages(p.list, list, index) }
		p.list.Files = a.images
		p.list.AutoLoadRemote = a.hub.Settings().AutoLoadRemoteImages
		if x, ok := a.hub.Host(c.Backend); ok {
			p.list.Home = x.Home
		}
		a.messageCallbacks(p)
		a.pane, a.viewer = p, nil
		a.enterDraft(p)
	} else {
		a.pane.src = c
	}
	p := a.pane
	if c.Conv == nil {
		return
	}
	if p.list.LoadInlineImage == nil {
		p.list.LoadInlineImage = a.hub.InlineImageLoader(c.Backend, c.Conv)
	}
	if p.conv != c.Conv {
		p.conv = c.Conv
		p.itemSeq, p.turnSeq, p.synced = 0, 0, false
	}
	u := c.Conv.ReadSince(p.itemSeq, p.turnSeq, !p.synced)
	p.itemSeq, p.turnSeq, p.synced = u.ItemSeq, u.TurnSeq, true
	p.state, p.connected = u.State, u.Connected
	p.list.WaitingPrompt = len(u.State.Prompts) > 0
	// 回答里图片的相对路径按对话现在的工作目录解析；还没收到时按会话记录的
	p.list.Cwd = cmp.Or(u.State.Cwd, c.Session.Cwd)
	a.trackDraft(p)
	for _, ch := range u.Items {
		if ch.Full {
			p.list.SetItems(ch.Items)
		} else if ch.Append != nil {
			if p.list.Append(ch.At, *ch.Append) != nil {
				p.list.SetItems(c.Conv.Items()) // 对不上了（不该发生）：整份重来
			}
		} else if p.list.Splice(ch.At, ch.Remove, ch.Items) != nil {
			p.list.SetItems(c.Conv.Items()) // 对不上了（不该发生）：整份重来
		}
	}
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
		})
	}
}

// recall 把撤回的一条放回输入框（复用 hub/composer.MergePutBackText）。
func (p *chatPane) recall(text string) {
	p.draft = comp.MergePutBackText(text, p.draft)
}

func (p *chatPane) fail(err error) { p.failed = err }

// runOnPane 在后台对窗格 p 持有的 convID 执行 do，出错时在确认 convID 仍有效后把原因交给 failed。
func (a *Page) runOnPane(p *chatPane, do func(ctx context.Context, conv *chat.Conversation) error, failed func(error)) {
	if p == nil {
		return
	}
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
		if err := do(ctx, conv); err != nil && failed != nil {
			return func() { failed(err) }
		}
		return nil
	})
}

// act 在后台对对话做一件事；没成时原因显示在输入栏上方。
func (a *Page) act(do func(ctx context.Context, conv *chat.Conversation) error) {
	p := a.pane
	if p == nil {
		return
	}
	p.failed = nil
	a.runOnPane(p, do, p.fail)
}

// chatTitle 是对话的标题：核心报的，接着旧会话时是侧栏上那个，新对话是「新对话」。
func (a *Page) chatTitle(p *chatPane) string {
	switch {
	case strings.TrimSpace(p.state.Title) != "":
		return p.state.Title
	case strings.TrimSpace(hub.SessionLabel(p.src.Session, i18n.Locale())) != "":
		return hub.SessionLabel(p.src.Session, i18n.Locale())
	}
	return clientlocales.ChatNewTitle()
}

// disconnected 是对话所在的设备「连接」关着时聊天窗格中间的说明，点「连接」马上连回去、接着看这个对话。
func (a *Page) disconnected(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	id := p.src.Backend
	ui.Column(c).Grow(1).Center().Gap(10).Padding(32).Margin(headerHeight, 0, 0, 0).Children(func() {
		ui.Text(c, locales.ChatDisconnectedTitle(a.hub.Name(id))).FontSize(widget.SizeHeadlineS).TextColor(k.Text)
		ui.Text(c, locales.ChatDisconnectedNote()).FontSize(widget.SizeBodyM).
			TextColor(k.Secondary).MaxWidth(520).TextAlign(ui.Center)
		widget.PrimaryButton(c, locales.ChatConnect()).OnClick(func() { a.shell.SetConnected(id, true) }).Margin(12, 0, 0, 0)
		a.newChatHost(c, p) // 新对话：也能换到别的设备上开（emptychat.go）
	})
}

// View 是聊天窗格：中间聊天列表，顶上浮着标题栏（列表从它底下滚过去，透出来的是模糊的），底下输入栏一带。
func (a *Page) View(c *ui.Context) {
	p := a.pane
	if a.chatSubpage(c, p) {
		return
	}
	k := widget.Of(c)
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
		a.messageDialogs(c, p)
		a.cwdDialog(c, p)
		a.mcpDialog(c, p)
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			switch {
			case a.hub.Off(p.src.Backend):
				a.disconnected(c, p)
			case p.src.Opening:
				waiting(c, locales.ChatOpening())
			case p.src.Conv != nil && loadingHistory(p):
				waiting(c, locales.ChatLoadingHistory())
			case p.src.Conv == nil:
				ui.Column(c).Grow(1).Center().Padding(32).Margin(headerHeight, 0, 0, 0).Children(func() {
					ui.Text(c, clientlocales.ErrorText(p.src.Problem)).FontSize(widget.SizeBodyM).TextColor(k.Secondary).MaxWidth(520).TextAlign(ui.Center)
					a.newChatHost(c, p) // 新对话：也能换到别的设备上开（emptychat.go）
				})
			case emptyChat(p):
				a.emptyState(c, p) // 新对话的空白页：标题和建议（emptychat.go）
			default:
				p.list.Top = headerHeight
				p.list.View(c).Grow(1).MinHeight(0)
				backToBottom(c, p)
			}
			a.chatHeader(c, p)
			if p.find.open && p.src.Conv != nil {
				a.findBar(c, p) // 浮在右上角
			}
		})
		ui.Column(c).FillWidth().MaxWidth(chatWidth).AlignSelf(ui.Center).Padding(4, 12, 12, 12).Gap(6).Children(func() {
			a.chatNotices(c, p)
			if p.src.Conv != nil {
				a.taskStrip(c, p)
				a.todoStrip(c, p)
				a.queueStrip(c, p)
				if len(p.state.Prompts) == 0 {
					a.editStrip(c, p)
				}
				a.chatStatus(c, p)
			}
			switch {
			case p.src.Conv != nil && len(p.state.Prompts) > 0:
				a.promptCard(c, p) // 等你回应：卡片顶替输入栏（prompts.go）
			case p.state.Blocked && p.src.Conv != nil:
				a.handoffCard(c, p) // 别处运行：输入栏换成接管的卡片（handoff.go）
			default:
				a.composer(c, p)
			}
		})
	})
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

// backToBottomGap 是「回到底部」离列表底边（输入栏上沿）多远。
const backToBottomGap = 8

// chatWidth 是输入栏一带最宽多少，和聊天列表的内容一样宽。
const chatWidth = 768 + 24

// headerHeight 是聊天页顶栏的高度：它同时是标题栏。
const headerHeight = widget.TitleBarHeight

// chatHeader 是顶上的标题（照 Codex 客户端）：左上角的对话标题，下面一行小字是设备和工作目录（模型在输入栏右下）。
// 它浮在聊天列表上面，是一层毛玻璃（MiuixBlur.kt 的 TopAppBarGlow）：底色是窗口的颜色，
// 列表没翻动时是透明的，内容滚到它底下时才透出模糊的一层。它同时是标题栏：空白处拖动窗口，系统按钮浮在右边的毛玻璃上；
// 右边让出按钮，窄了截断。
func (a *Page) chatHeader(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	cwd := a.chatCwd(p)
	bar := ui.Column(c)
	if p.list.Scrolled() {
		widget.Surface{Fill: k.Window.Alpha(0.8), Blur: widget.BlurBar}.Paint(bar)
	}
	start := float32(20)
	if a.shell.SidebarHidden() {
		start = 96 // 让出左上角浮着的展开侧栏、新对话两个按钮
	}
	end := widget.EndInset(c, 20)
	if p.src.Conv != nil {
		end = widget.EndInset(c, chatMenuInset) + chatMenuSize + 8 // 让出右边的「…」
	}
	bar.Absolute().Top(0).Left(0).Right(0).Height(headerHeight).Padding(0, end, 0, start).Justify(ui.Center).
		Gap(1).DragWindow().Children(func() {
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(1).Background(k.Divider)
		a.chatMenu(c, p)
		ui.Text(c, a.chatTitle(p)).FontSize(widget.SizeBodyM).FontWeight(600).TextColor(k.Text).SingleLine().Ellipsis("…").
			MaxWidthPercent(100)
		sub := a.hub.Name(p.src.Backend) + " · " + a.harness(p).Names.Title + " · " + cwd
		if !newChat(p) {
			ui.Text(c, sub).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().
				Ellipsis("…").MaxWidthPercent(100)
			return
		}
		// 新对话还没发消息：这一行能点，换一个工作目录重开
		b := ui.ButtonBase(c).Label(locales.ChatChangeCwd()).Tooltip(locales.ChatChangeCwd()).Cursor(ui.CursorPointer).Radius(widget.RadiusXS).Padding(0, 3).
			Margin(0, 0, 0, -3).MaxWidthPercent(100).AlignSelf(ui.Start) // 按钮默认居中，和上面靠左的标题对齐
		if b.Hovered() {
			b.Background(k.Hover)
		}
		b.Children(func() {
			ui.Text(c, sub).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().
				Ellipsis("…").Shrink(1)
		})
		b.OnClick(func() { a.openCwdPicker(p, cwd) })
	})
}

// waiting 是窗格中间转圈加一句 text：打开对话、载入会话记录时。
func waiting(c *ui.Context, text string) {
	ui.Row(c).Grow(1).Center().Gap(8).Margin(headerHeight, 0, 0, 0).Children(func() {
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

// newChat：窗格里是还没发过消息的新对话（没有会话号），这时还能换工作目录。
func newChat(p *chatPane) bool {
	return p.src.Session.ID == "" && p.state.Session == "" && !p.src.Opening
}

// tool 返回这个窗格当前使用的 CLI 工具名；还不知道时是默认工具。
func (p *chatPane) tool() string {
	if p != nil && p.state.Harness != "" {
		return sessionproto.NormalizeHarness(p.state.Harness)
	}
	if p != nil && p.src != nil {
		return p.src.Harness()
	}
	return sessionproto.NormalizeHarness("")
}

// harness 是窗格 p 所用工具在它那台设备上的描述。
func (a *Page) harness(p *chatPane) sessionproto.HarnessInfo {
	backend := ""
	if p != nil && p.src != nil {
		backend = p.src.Backend
	}
	return Harness(a.hub, backend, p.tool())
}

// canSwitchHarness 报告当前是否处于尚未开始的新对话，可在输入栏切换 CLI 工具。
func (p *chatPane) canSwitchHarness() bool {
	return p != nil && p.src != nil && p.src.Conv != nil && emptyChat(p) && p.state.CanSwitchHarness() && p.src.Conv.CanSwitchHarness()
}

// openCwdPicker 打开新对话切换工作目录的远程目录选择器：选定前经 DirChecker 核对，进不去时原因显示在列表位置不关弹窗，
// 连不上时照常用该目录开新对话。
func (a *Page) openCwdPicker(p *chatPane, cwd string) {
	id := p.src.Backend
	p.cwd.Open(dirpicker.Options{
		Hub:      a.hub,
		HostID:   id,
		Title:    locales.ChatCwdTitle,
		Summary:  func() string { return locales.ChatCwdSummary(a.hub.Name(id)) },
		Mode:     hubpicker.ModeNewChat,
		Current:  cwd,
		Async:    a.async,
		OnAccept: func(path string) { a.hub.NewChatIn(path) },
	})
}

// cwdDialog 是新对话换工作目录的远程目录选择器。
func (a *Page) cwdDialog(c *ui.Context, p *chatPane) {
	p.cwd.View(c)
}

// chatNotices 是输入栏上方的几句说明：工作目录进不去、连接断了、上次操作没成。会话在别处运行时输入栏换成卡片（handoffCard）。
func (a *Page) chatNotices(c *ui.Context, p *chatPane) {
	if why := clientlocales.ErrorText(p.src.CwdProblem); why != "" {
		widget.Notice(c, locales.ChatCwdProblem(a.harness(p).Names.Title, why), widget.Failure)
	}
	if why := a.hub.ConvLinkProblem(p.convID); why != "" && p.src.Conv != nil {
		widget.Notice(c, locales.ChatReconnecting(why), widget.Caution)
	}
	if p.failed != nil {
		widget.Notice(c, clientlocales.ErrorText(p.failed), widget.Failure)
	}
}

// chatStatus 是等待指示一行：在回答时转圈和核心给的一句（后台任务在输入栏上方的 taskStrip 里）；一轮里 idleHint 没有新动静时
// 后面写「已等待 N 秒」（同手机版的 IdleHintSeconds），每秒走一次。等你回应的卡片开着时不算：那是在等你。
func (a *Page) chatStatus(c *ui.Context, p *chatPane) {
	s := p.state
	now := c.Now()
	idle := p.wait.idle(s, now)
	if !s.Busy {
		return
	}
	k := widget.Of(c)
	waiting := len(s.Prompts) > 0
	status := s.StatusIn(c.Locale())
	if status == "" {
		if waiting {
			status = locales.TasksChatWaiting()
		} else {
			status = locales.ChatAnswering()
		}
	}
	if !waiting {
		if idle >= idleHint {
			status = locales.ChatWaited(status, int(idle/time.Second))
			c.After(time.Second - idle%time.Second)
		} else {
			c.After(idleHint - idle)
		}
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 8).Children(func() {
		if waiting {
			widget.StatusDotHollow(c, widget.StatusWarning, widget.StatusDotMD)
		} else {
			widget.Spinner(c).Size(widget.SpinnerXS, widget.SpinnerXS)
		}
		ui.Text(c, status).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine()
	})
}

// idleHint 是一轮里多久没有新动静就在等待行上写「已等待 N 秒」。
const idleHint = 15 * time.Second

// waitMark 记着「已等待」从界面时钟的哪一刻算起：开始回答、核心推来的最近活动时刻（last_activity）变了、等回应的请求来了或答完了时
// 重新记。不拿 last_activity 和这台电脑的钟相减：主机的钟可能差着几秒到几分钟，只看它变没变。
type waitMark struct {
	activity int64
	prompts  int
	since    time.Time
}

// idle 是到 now 为止多久没有动静；不在回答时清掉，返回 0。
func (w *waitMark) idle(s chat.State, now time.Time) time.Duration {
	if !s.Busy {
		w.since = time.Time{}
		return 0
	}
	if w.since.IsZero() || s.LastActivity != w.activity || len(s.Prompts) != w.prompts {
		w.activity, w.prompts, w.since = s.LastActivity, len(s.Prompts), now
	}
	return now.Sub(w.since)
}

// queueStrip 是输入栏上方的排队条（同手机版 QueueStrip.kt）：回答中发的消息排在这里。点正文撤回到输入框接着改，
// 「立即插话」把排队的马上送进这一轮，「删除」撤回不要。
func (a *Page) queueStrip(c *ui.Context, p *chatPane) {
	queued := p.state.Queued
	if len(queued) == 0 {
		return
	}
	k := widget.Of(c)
	panel(c, func() {
		ui.Row(c).Padding(3, 4, 3, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			widget.StatusDot(c, widget.StatusRunning, widget.StatusDotSM)
			title := locales.ChatQueued()
			switch {
			case p.state.Steering:
				title = locales.ChatSteering()
			case len(queued) > 1:
				title = locales.ChatQueuedCount(len(queued))
			}
			ui.Text(c, title).FontSize(widget.SizeBodyS).TextColor(k.Text)
			ui.Spacer(c)
			if !p.state.Steering {
				steer := ui.ButtonBase(c).Label(locales.ChatSteerNow()).Padding(5, 10).Radius(widget.RadiusPill).Gap(4).AlignItems(ui.Center).
					Cursor(ui.CursorPointer)
				if steer.Hovered() {
					steer.Background(k.Halftone)
				}
				steer.Children(func() {
					ui.Icon(c, widget.IconBolt).Size(14, 14).TextColor(k.PrimaryText)
					ui.Text(c, locales.ChatSteerNow()).FontSize(widget.SizeBodyS).TextColor(k.PrimaryText)
				})
				steer.OnClick(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Steer(ctx) })
				})
			}
		})
		for i, m := range queued {
			if i > 0 {
				ui.Box(c).Height(1).Margin(0, 12).Background(k.Divider)
			}
			ui.Row(c.Key("queued/"+m.UUID)).Padding(2, 4, 2, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				preview := ui.Text(c, queuedPreview(m)).FontSize(widget.SizeBodyM).TextColor(k.Text).SingleLine().Ellipsis("…").
					Grow(1).MinWidth(0).Cursor(ui.CursorPointer).Role(ui.RoleButton).Tooltip(locales.ChatUnqueue())
				preview.OnClick(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, m.UUID, true) })
				})
				widget.FlatButton(c, widget.IconDelete, locales.CommonDelete(), widget.FlatMD, widget.FlatIconMD).OnClick(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, m.UUID, false) })
				})
			})
		}
	})
}

// queuedPreview 是一条排队消息的一行：复用 hub/composer.SummarizeQueued。
func queuedPreview(m coreapi.Message) string {
	item := comp.SummarizeQueued(m)
	switch {
	case item.Preview != "" && item.Extra > 0:
		return item.Preview + " +" + strconv.Itoa(item.Extra)
	case item.Preview != "":
		return item.Preview
	case item.Images > 0:
		return locales.ChatQueuedImages(item.Images)
	}
	return locales.ChatQueuedFiles(item.Files)
}

// panel 是输入栏一带的一块面板，和输入栏一样（Composer.kt）：淡灰底、细边、24 的平滑圆角、淡淡的阴影。
func panel(c *ui.Context, fn func()) {
	k := widget.Of(c)
	widget.Surface{Shape: widget.ShapeComposer, Fill: k.Field, Edge: k.Edge}.Paint(ui.Column(c)).FillWidth().Padding(6, 0).Gap(2).
		Shadow(0, 2, 16, 0, k.PanelShadow).Children(fn)
}

// loadEarlier 载入更早的一页（列表往上翻到顶附近、或点了「载入更早的」时），rest 时一次载完（查找时）。新的经推送从最前面插进来，
// 列表保住正看着的位置。没读成时说原因；会话记录在别处改过的重试没用，不给重试。正在载或不用再试时不发，返回 false。
func (a *Page) loadEarlier(p *chatPane, rest bool) bool {
	if p.earlier.asked || p.earlier.stale {
		return false
	}
	p.earlier.asked, p.earlier.failed = true, nil
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
		err := conv.LoadEarlier(ctx, rest)
		return func() {
			p.earlier.asked = false
			if err != nil {
				p.earlier.failed = clientlocales.Wrap(err, locales.ChatEarlierFailed)
				p.earlier.stale = chat.IsEarlierStale(err)
			}
		}
	})
	return true
}

// chatMenuSize 是顶栏右边「…」的大小，chatMenuInset 是它离右边（或系统按钮）多远。
const (
	chatMenuSize  = 32
	chatMenuInset = 12
)

// chatMenu 是顶栏右边的「…」（对话菜单，同手机版聊天页右上角的「更多」）：新对话、在对话中查找，Claude Code 对话还有 MCP 服务器，有对话产物时还有产物，有会话号时还有复制对话链接。
func (a *Page) chatMenu(c *ui.Context, p *chatPane) {
	if p.src.Conv == nil {
		return
	}
	ui.Box(c).Absolute().Top((headerHeight - chatMenuSize) / 2).Right(widget.EndInset(c, chatMenuInset)).Children(func() {
		widget.MenuButton(c, func(t ui.Element) {
			widget.IconButtonOf(c, t, widget.IconMore, locales.ChatActions())
		}, func(m *widget.Menu) {
			if m.Add(widget.Entry{Icon: widget.IconNewChat, Label: locales.CommonNewChat(), Shortcut: "Ctrl+N"}) {
				a.shell.NewChat()
			}
			if (p.state.Process || p.state.Blocked) && m.Add(widget.Entry{Icon: widget.IconStop, Label: locales.SessionEnd()}) {
				p.askEnd = true
			}
			if m.Add(widget.Entry{Icon: widget.IconSearch, Label: locales.ShortcutFind(), Shortcut: "Ctrl+F"}) {
				p.find.open, p.find.focus = true, true
			}
			if a.harness(p).Caps.MCPPanel && m.Add(widget.Entry{Icon: widget.IconServer, Label: locales.McpTitle()}) {
				a.openMCP(p)
			}
			if n := len(p.state.Artifacts); n > 0 && m.Add(widget.Entry{Icon: widget.IconFolder, Label: locales.ChatArtifactsCount(n)}) {
				p.openArtifacts()
			}
			if link := a.hub.ChatLink(p.src); link != "" && m.Add(widget.Entry{Icon: widget.IconLink, Label: locales.SessionCopyLink()}) {
				c.Services().WriteClipboard(link)
				c.Toast(locales.CommonCopied())
			}
		})
	})
	a.endChatAlert(c, p)
}

func (a *Page) endChatAlert(c *ui.Context, p *chatPane) {
	if !p.askEnd {
		return
	}
	what := locales.SessionEndIdle()
	if p.state.Busy || len(p.state.Prompts) > 0 || p.hasRunningTasks() {
		what = locales.SessionEndBusy()
	}
	if widget.Alert(c, &p.askEnd, locales.SessionEndTitle(), locales.SessionEndConfirm(what),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.SessionEndButton(), Style: widget.Destructive}) == 1 {
		a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.End(ctx) })
	}
}

func (p *chatPane) hasRunningTasks() bool {
	for _, t := range p.state.Tasks {
		if t.Running() {
			return true
		}
	}
	return false
}

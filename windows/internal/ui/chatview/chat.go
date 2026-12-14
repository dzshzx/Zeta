// Package chatview 画聊天列表：用户消息、回答（Markdown，流式时逐字显现）、提示、思考与工具调用的折叠卡、
// 文件改动的红绿对比和图片，以及点图打开的看大图（Viewer，由调用方画在窗口最上层）。条目和各个回调由调用方给，
// 组件自己不碰网络和文件；都在界面线程上用。
package chatview

import (
	"math"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

// Earlier 是还没载入的更早记录的情况：长对话打开时只载入最近的一段，往上翻到顶时再接上更早的。
type Earlier struct {
	// Skipped 是还没载入的条数，0 表示没有更早的了。
	Skipped int
	// Loading：正在载入。
	Loading bool
	// Failed 是上次没读到的原因；Retry 表示点一下可以重试。
	Failed string
	Retry  bool
}

func (e Earlier) shown() bool { return e.Skipped > 0 || e.Loading || e.Failed != "" }

func (e Earlier) idle() bool {
	return e.Skipped > 0 && !e.Loading && (e.Failed == "" || e.Retry)
}

// Chat 是一个对话的聊天列表。调用方给条目（SetItems 整份替换，Splice 换掉其中一段）和回调，在窗口的视图里调 View。
type Chat struct {
	// LoadEarlier 在用户往上翻到列表顶上附近、或点「载入更早的」那一行时调；调用方开始载入，并照进度改 Earlier。
	LoadEarlier func()
	// LoadImage 取会话记录里的一张图（session 图片），返回图片文件的内容。它在单独的 goroutine 里调，不同的图
	// 可能同时在取；同一张图只调一次。
	// 没给时这些图显示为取不到。
	LoadImage func(file, ref string, maxEdge, minEdge int) ([]byte, error)
	// LoadInlineImage 取实时收到、条目里只带了 key 没带原文的图（核心按 options.image_refs 推来的），返回图片文件的内容。
	// 同 LoadImage 在单独的 goroutine 里调、同一张图只调一次；没给时这些图显示为取不到。
	LoadInlineImage func(key string) ([]byte, error)
	// OpenSubagent：给了时，发起子代理的那一步点了调它（参数是那一步的 tool_use id），不在原地展开。
	OpenSubagent func(toolUseID string)
	// Records 给出一个工作组后面要画的记录行（它发起的工作流、组建的协同队伍），没给时不画。
	Records func(it items.Item) (items.Item, []Record)
	// OpenConversation：给了时，回答或思考里点击了 conversation://<id> 链接，传给它验证并在当前主机打开该会话。
	OpenConversation func(sessionID string)
	// HarnessShort 把工具标识转成短名（如跨 CLI 对等消息卡片显示对方来源工具）；没给时只显示对话名。
	HarnessShort func(harness string) string
	// ExpandWork：思考与工具调用的卡片默认展开（子代理页看它的步骤时）。
	ExpandWork bool
	// WaitingPrompt：当前对话正在等待用户回应权限确认或提问；为真时暂停待批工具的呼吸动画与每秒耗时刷新。
	WaitingPrompt bool
	// OpenLink：回答里的链接点了调它；没给时 http、https、mailto 的链接交给系统打开。
	OpenLink func(url string)
	// OnOpenFile：回答或文档里的 file:// 链接点了调它；没给时退回复制文件路径。
	OnOpenFile func(path string)
	// OpenImages：点了图时调它（同一组的图、点的是第几张），由调用方打开看大图（NewViewer）；没给时图点不开。
	OpenImages func(list []items.Image, index int)
	// NewSVGWebView：为包含复杂特性的 SVG 创建沙盒预览控件；没给时在看图器中提示并允许用默认应用打开。
	NewSVGWebView func(data []byte) (ViewerWebView, error)
	// Files 是图片的另存为、临时文件、用默认应用打开、在文件夹中显示（imagefile.go）。没给时图的右键菜单只能复制，
	// 看大图的保存是灰的、图拖不出去。
	Files ImageFiles
	// AutoLoadRemote：为真时回答里的网络图直接取，不先显示「加载图片」等用户点（设置「常规」里的「自动加载网络图片」）。
	// 每帧问一次，改了设置马上跟着变；没给时等用户点。
	AutoLoadRemote func() bool
	// WrapLines / SetWrapLines：全局控制代码块、文件改动对比与工具详情是否自动折行；每帧读取，快捷按钮点击直接写回全局设置。
	// 没给时默认开启自动折行并落到组件内的回退值（便于离线单测）。
	WrapLines    func() bool
	SetWrapLines func(bool)
	// LoadMarkdownImage 取回答的 Markdown 里写的图片（核心拆解进 AnswerImages 的 file 路径或 remote 网址）：
	// 返回图片文件的内容。在单独的 goroutine 里调，同一缓存键只调一次。没给时这些图显示为取不到。
	LoadMarkdownImage func(url string) ([]byte, error)
	// LoadToolDetail 按步骤编号与界面语言从核心按需拉取工具展开详情及（可选的）完整 Diff（在后台 goroutine 调，同一会话缓存）。
	// 没给时回退到本地参数 s.Input 同步计算（历史预览或离线测试）。
	LoadToolDetail func(stepID, locale string) (string, *items.Diff, error)
	// Images 与 ImageScope 为可选的跨会话共享图片缓存与作用域键映射；未设置时退化为仅在当前 Chat 内缓存。
	Images *ImageStore
	// ImageJobs 由窗口内所有列表和查看器共用，窗口每帧处理一次完成的操作。
	ImageJobs  *ImageJobs
	ImageScope func(items.Image) string
	// ToolDetails 与 ToolDetailScope 为可选的跨会话已结束工具详情缓存与作用域提供者；未设置或 Scope 为空时仅在当前 Chat 内缓存。
	ToolDetails     *ToolDetailStore
	ToolDetailScope func() string
	// Earlier 是更早记录的情况。
	Earlier Earlier
	// Top 是列表顶上被浮着的东西（标题栏）盖住的高度：内容从它下面开始排，往上翻时从它底下滚过去。
	Top float32
	// Now 是当前时刻的来源（算运行中步骤已执行多久）；没给时用 time.Now。
	Now func() time.Time
	// 主对话提供提问格式、编辑和引用。UserMenu 与 Actions 处理右键菜单和轮末的操作排。
	// later 是这条提问之后还有几轮，0 表示最后一轮。
	FormatPrompt func(text string) richtext.Text // 提问可以无损恢复时的排版，空值表示使用原文
	EditUser     func(user items.Item, later int)
	Quote        func(text string) // 主对话输入框可以接收引用时设置
	UserMenu     func(c *ui.Context, m *ui.Menu, user items.Item, later int)
	Actions      func(c *ui.Context, user items.Item, later int)
	Editing      string
	// Header 画在第一条上面，和条目一起滚动（没有条目时也画）；「更早的记录」画在它下面。Footer 画在最后一条下面。
	// Framed：条目连成一张卡片，只有第一段画上面的圆角、最后一段画下面的圆角（Footer 也在卡片里）。
	// Width 是内容最宽多少，没设时是 ContentWidth。子代理页用它们在步骤上面画概要、把步骤装进卡片。
	Header, Footer func(c *ui.Context)
	Framed         bool
	Width          float32

	items []items.Item
	// users 是各条用户消息的下标，按先后；rounds 是各轮操作排挂在哪一项下面（用户消息的 RoundLast → 它在 users 里是第几条）。
	// 条目一换就重算（indexRounds），画的时候不再往前往后找。
	users   []int
	rounds  map[string]int
	list    ui.ListState
	turns   turnNavigation
	reading readingState
	// 提问与回答使用相同的排版主题，思考用较淡的文字。
	prompt, answer, thinking   markdown.Options
	answerTheme, thinkingTheme markdown.Theme
	// open 记着各张折叠卡展开没有（按「种类:id」），条目换掉后照样留着。
	open map[string]*bool
	// changes 是各步文件改动的对比（按步骤的 id），条目换掉时丢掉对应的。
	changes map[string]*changeView
	// details 是展开过的各步工具调用展开后的文字（按步骤的 id），条目换掉时丢掉对应的，界面语言变了时重算。
	details map[string]detailText
	// toolDetails 按步骤编号缓存经 LoadToolDetail 异步取回的工具核心详情，在同一会话内复用。
	toolDetails   map[string]*DetailEntry
	detailPending sync.WaitGroup
	images        imageCache
	// allowed 是用户点过「加载图片」的网络图（按缓存键）。
	allowed map[string]bool
	// saved 记着各张图（按缓存键）这次存到了本机的哪，右键菜单据此给「在文件夹中显示」。
	saved map[string]string
	// placed 是这一帧画出来、露在可视区里的各张图在窗口里的位置（按缓存键，上一帧的布局），看大图从这里放大出来、缩回这里；
	// viewport 是上一帧列表的可视区（窗口坐标，去掉顶上被浮着的东西盖住的 Top）。
	placed   map[string]ui.Rect
	viewport ui.Rect
	// workLen 记录各工作组最近一次渲染时的步数，用于在流式 1→2 步增长时迁移展开状态键；
	// workRunning 记录最近一帧各工作组运行区（折叠摘要行或展开态进行中步骤行）在窗口中的位置；
	// workRow 是当前正在构建的工作组行号（非工作组渲染期为 -1）。
	workLen     map[string]int
	workRunning map[int]ui.Rect
	workRow     int
	// hidden 是看大图正从它放大出来、缩回到它的那张图（按缓存键，看大图每帧交代，只管下一帧）：聊天里的这张这时不画。
	hidden, hiding string
	// marks 是各条用户消息按 Markdown 着色的区间（按条目 id，usertext.go），原文或配色变了时重算。
	marks  map[string]*widget.MarkdownCache
	paging paging
	// find 是对话内查找（find.go）。
	find finder
	// linkCtx 记着最近一帧绘图的上下文，供构造时复用的链接回调使用，避免每帧分配闭包。
	linkCtx *ui.Context
	// wrapFallback 是未提供 WrapLines 回调时的回退折行状态（默认 true）。
	wrapFallback bool
}

const loadAhead = 3

// New 返回一个空的聊天列表：一打开就在底部，跟着新内容走。每个对话用一个，换对话时换一个新的
// （列表的位置、折叠卡的展开与否、取过的图都跟着对话走）。
func New() *Chat {
	ch := &Chat{ImageJobs: &ImageJobs{}, open: map[string]*bool{}, changes: map[string]*changeView{}, rounds: map[string]int{}, allowed: map[string]bool{},
		details: map[string]detailText{}, toolDetails: map[string]*DetailEntry{}, marks: map[string]*widget.MarkdownCache{},
		saved: map[string]string{}, placed: map[string]ui.Rect{}, workLen: map[string]int{}, workRunning: map[int]ui.Rect{}, workRow: -1,
		wrapFallback: true}
	ch.list.FollowEnd = true
	ch.list.Key = func(row int) any { return ch.items[row].ID }
	ch.thinking.Theme = &ch.thinkingTheme
	ch.answer.Theme = &ch.answerTheme
	// 流式回答跟随核心推送节奏直接显示，不再按显示器满刷新率逐词淡入重绘整窗。
	noRevealAnim := &markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
	ch.answer.Reveal = noRevealAnim
	ch.thinking.Reveal = noRevealAnim
	ch.answer.CodeBlock = CodeBlockHandler(&ch.answer, ch.wrapLines, ch.setWrapLines)
	ch.thinking.CodeBlock = CodeBlockHandler(&ch.thinking, ch.wrapLines, ch.setWrapLines)
	onLink := func(raw string) {
		if ch.linkCtx == nil {
			return
		}
		if id, ok := sessionproto.ParseConversationURL(raw); ok {
			if ch.OpenConversation != nil {
				ch.OpenConversation(id)
			}
			return
		}
		OpenMarkdownLinkWith(ch.linkCtx, raw, ch.OnOpenFile, ch.OpenLink)
	}
	ch.answer.OnLink = onLink
	ch.thinking.OnLink = onLink
	linkMenu := MarkdownLinkMenu(&ch.linkCtx)
	ch.answer.LinkMenu = linkMenu
	ch.thinking.LinkMenu = linkMenu
	ch.prompt.ShareSelection = true
	ch.prompt.Theme = &ch.answerTheme
	ch.prompt.OnLink = onLink
	ch.prompt.LinkMenu = linkMenu
	setMath(&ch.answer, &ch.answerTheme, answerMathScale)
	setMath(&ch.thinking, &ch.thinkingTheme, thinkingMathScale)
	return ch
}

// Items 返回现在显示的条目。
func (ch *Chat) Items() []items.Item { return ch.items }

func (ch *Chat) wrapLines() bool {
	if ch.WrapLines != nil {
		return ch.WrapLines()
	}
	return ch.wrapFallback
}

func (ch *Chat) setWrapLines(on bool) {
	ch.wrapFallback = on
	if ch.SetWrapLines != nil {
		ch.SetWrapLines(on)
	}
}

// SetItems 整份换掉条目（打开会话、重新取了一份时）。折叠卡展开与否按 id 留着。
func (ch *Chat) SetItems(list []items.Item) {
	ch.items = list
	ch.indexRounds()
	ch.find.dirty = true
	clear(ch.changes)
	clear(ch.details)
	clear(ch.marks)
	clear(ch.turns.titles)
}

// Splice 把从下标 at 起的 remove 项换成 add（serve 推来的增量）。越界时返回错误、不改列表：本地和推送对不上了，
// 调用方该整份重取。
func (ch *Chat) Splice(at, remove int, add []items.Item) error {
	next, err := items.Splice(ch.items, at, remove, add)
	if err != nil {
		return err
	}
	for _, it := range ch.items[at : at+remove] {
		ch.forget(it)
	}
	for _, it := range add {
		ch.forget(it)
	}
	ch.find.dirty = true
	ch.items = next
	ch.indexRounds()
	return nil
}

// Append 把单条流式文本/思考追加增量套到下标 at 的条目上。越界或不匹配时返回错误，调用方整份重取。
func (ch *Chat) Append(at int, ap items.Append) error {
	next, err := items.ApplyAppend(ch.items, at, ap)
	if err != nil {
		return err
	}
	ch.forget(ch.items[at])
	ch.find.dirty = true
	ch.items = next
	return nil
}

// PatchSteps 把工作组条目的单步更新与尾部追加套到下标 at 上。越界或不匹配时返回错误，调用方整份重取。
func (ch *Chat) PatchSteps(at int, sp items.StepPatch) error {
	next, err := items.ApplyStepPatch(ch.items, at, sp)
	if err != nil {
		return err
	}
	for _, u := range sp.Updates {
		ch.forgetStep(ch.items[at].Steps[u.Index])
	}
	ch.find.dirty = true
	ch.items = next
	return nil
}

func (ch *Chat) forget(it items.Item) {
	delete(ch.marks, it.ID)
	delete(ch.turns.titles, it.ID)
	for _, s := range it.Steps {
		ch.forgetStep(s)
	}
}

func (ch *Chat) forgetStep(s items.Step) {
	delete(ch.changes, s.ID)
	delete(ch.details, s.ID)
	if e := ch.toolDetails[s.ID]; e != nil && e.staleWhenUpdated() {
		delete(ch.toolDetails, s.ID)
	}
}

// ScrollToEnd 回到底部并跟着新内容走（发消息、点「回到底部」时）。
func (ch *Chat) ScrollToEnd() { ch.list.ScrollToEnd() }

// ShownRows 返回列表当前实际展示的行数（编辑较早消息时只展示到被编辑条为止）。
func (ch *Chat) ShownRows() int { return ch.shownRows() }

// ScrollToRow 滚动定位到第 row 条可见消息的顶部（点击流尾运行状态行定位到进行中的工作组时用）。
func (ch *Chat) ScrollToRow(row int) {
	if row < 0 || row >= ch.shownRows() {
		return
	}
	ch.list.ScrollTo(row, ui.Start)
}

// AtEnd 报告上一帧显示着底部；不在底部时调用方显示「回到底部」。还没排过版（刚打开的第一帧）、没有条目时也算在底部。
func (ch *Chat) AtEnd() bool {
	if first, last := ch.list.Visible(); last < first {
		return true
	}
	return ch.list.AtEnd()
}

// WorkRunningVisible 报告第 row 行工作组的运行区当前是否在列表可视区内可见（用于避免底部运行状态条与屏内工作组重复播报）。
// 首帧尚未完成布局（last < first）时按跟底兜底；超长展开工作组仅顶部露出边缘像素但运行步在视口外时返回 false。
func (ch *Chat) WorkRunningVisible(row int) bool {
	rows := ch.shownRows()
	if row < 0 || row >= rows {
		return false
	}
	first, last := ch.list.Visible()
	if last < first {
		// 首帧未布局且默认跟底时，列表末尾的运行工作组必然首帧可见，避免首帧闪烁状态条。
		return ch.AtEnd() && row >= rows-2
	}
	if row < first || row > last {
		return false
	}
	r, ok := ch.workRunning[row]
	if !ok || r.H <= 0 || ch.viewport.H <= 0 {
		return ch.AtEnd()
	}
	top := max(r.Y, ch.viewport.Y)
	bot := min(r.Y+r.H, ch.viewport.Y+ch.viewport.H)
	return bot-top >= min(r.H*0.5, 24)
}

const listTop = 12

// ContentWidth 是对话正文的最大宽度，再宽就居中。
const ContentWidth = 768

// View 画聊天列表，返回列表的元素，由调用方定大小（通常 Grow(1)）。
func (ch *Chat) View(c *ui.Context) ui.Element {
	ch.ImageJobs.Apply(c)
	clear(ch.placed)
	clear(ch.workRunning)
	ch.hiding, ch.hidden = ch.hidden, ""
	rows := ch.shownRows()
	if ch.paging.next(rows) && ch.Earlier.idle() && ch.LoadEarlier != nil {
		ch.LoadEarlier()
	}
	ch.resumeReading(c, rows)
	ch.findFrame()
	ch.anchorFrame(c)
	ch.linkCtx = c
	wrap := ch.wrapLines()
	ch.answer.WrapCode = wrap
	ch.thinking.WrapCode = wrap
	styleMarkdown(c, &ch.answerTheme, &ch.thinkingTheme)
	list := ui.List(c, &ch.list, rows, func(row int) {
		if ch.paging.built(row) && ch.Earlier.idle() {
			c.Invalidate()
		}
		col := ch.column(c)
		ch.observeRow(c, row, col.Bounds())
		col.Children(func() { ch.row(c, row, rows) })
	})
	list.Children(func() {
		if rows == 0 && (ch.Header != nil || ch.Earlier.shown()) {
			ch.column(c).Children(func() { ch.header(c) })
		}
	})
	ch.viewport = list.Bounds()
	ch.viewport.Y, ch.viewport.H = ch.viewport.Y+ch.Top, ch.viewport.H-ch.Top
	// 照 Compose 从顶上往下排；内容多了跟到底部靠 FollowEnd
	return list.TrackScroll(&ch.reading.scroll).Padding(listTop+ch.Top, 24, 20, 24).Label(locales.ChatContent())
}

// paging 认出用户往上翻到了列表顶上附近，好自动载入更早的记录。列表只建看得见的行（和上下几行），所以比较相邻两帧
// 建的最上面一行：行数没变、最上面一行往上走了，就是往上翻了（滚轮、触控板、滚动条、翻页键都算）；数据插进来时行数变了，
// 跟随底部只往下走，都不算。认出来的那一帧在建列表，不能当场让调用方改条目，所以记下、要一帧，在下一帧开头载入。
type paging struct {
	top, rows         int // 这一帧建的最上面一行，这一帧的行数
	lastTop, lastRows int // 上一帧的；lastTop 为 -1 表示上一帧没建行
	due               bool
}

func (p *paging) next(rows int) bool {
	due := p.due
	p.due = false
	p.lastTop, p.lastRows = p.top, p.rows
	if p.lastTop == math.MaxInt {
		p.lastTop = -1
	}
	p.top, p.rows = math.MaxInt, rows
	return due
}

func (p *paging) built(row int) bool {
	p.top = min(p.top, row)
	if p.due || row > loadAhead || p.rows != p.lastRows || row >= p.lastTop {
		return false
	}
	p.due = true
	return true
}

// earlierRow 是列表顶上「更早的记录」那一行：平时是一句可以点的「载入更早的 N 条记录」（往上翻到顶附近时会自己载入，
// 内容不满一屏、翻不动时点它），载入中是转圈，没读到时说明原因，能重试的点一下重试。
func (ch *Chat) earlierRow(c *ui.Context) {
	k := widget.Of(c)
	e := ch.Earlier
	canLoad := e.idle() && ch.LoadEarlier != nil
	ui.Row(c).FillWidth().MinHeight(44).Padding(4, 0).Justify(ui.Center).AlignItems(ui.Center).Gap(8).Children(func() {
		switch {
		case e.Loading:
			widget.Spinner(c).Size(widget.SpinnerSM, widget.SpinnerSM)
			ui.Text(c, locales.ChatLoadingEarlier()).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
		case e.Failed != "" && canLoad:
			label := locales.ChatTapToRetry(e.Failed)
			b := widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(c,
				ui.ButtonBase(c).Label(label).Padding(4, 10).MaxWidthPercent(100),
			)
			b.Children(func() {
				ui.Text(c, label).FontSize(widget.SizeBodyS).FontWeight(widget.WeightAction).TextColor(k.PrimaryText).
					MaxLines(2).Ellipsis("…").TextAlign(ui.Center)
			}).OnClick(ch.LoadEarlier)
		case e.Failed != "":
			text := e.Failed
			if e.Retry {
				text = locales.ChatTapToRetry(text)
			}
			ui.Text(c, text).FontSize(widget.SizeBodyS).TextColor(k.Secondary).MaxLines(2).TextAlign(ui.Center)
		case canLoad:
			widget.TextButton(c, locales.ChatLoadEarlier(e.Skipped)).OnClick(ch.LoadEarlier)
		default:
			ui.Text(c, locales.ChatLoadEarlier(e.Skipped)).FontSize(widget.SizeBodyS).TextColor(k.PrimaryText)
		}
	})
}

func (ch *Chat) item(c *ui.Context, row int) {
	it := ch.items[row]
	switch it.Kind {
	case items.User:
		if it.Peer != "" {
			ch.peerMessage(c, it)
		} else {
			ch.userMessage(c, it, row)
		}
	case items.Answer:
		ch.answerBlock(c, it, row)
	case items.Thought:
		ch.thoughtBlock(c, it, row)
	case items.Notice:
		noticeRow(c, it)
		ch.actionRow(c, row, 0)
	case items.Work:
		var recs []Record
		if ch.Records != nil {
			it, recs = ch.Records(it)
		}
		if len(it.Steps) > 0 {
			ch.workGroup(c, it, row)
		}
		ch.records(c, recs)
		ch.actionRow(c, row, 2)
	}
}

func (ch *Chat) flag(key string, def bool) *bool {
	p, ok := ch.open[key]
	if !ok {
		p = &def
		ch.open[key] = p
	}
	return p
}

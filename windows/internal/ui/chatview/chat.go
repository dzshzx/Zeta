// Package chatview 画聊天列表：用户消息、回答（Markdown，流式时逐字显现）、提示、思考与工具调用的折叠卡、
// 文件改动的红绿对比和图片，以及点图打开的看大图（Viewer，由调用方画在窗口最上层）。条目和各个回调由调用方给，
// 组件自己不碰网络和文件；都在界面线程上用。
package chatview

import (
	"bytes"
	"cmp"
	"context"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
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
	// RecordsRevision 在工作流、协同队伍等记录的归属或状态改变时更新。
	RecordsRevision func() uint64
	// RecordVersion 可选：按工作组条目 ID 返回其关联协同/工作流记录的版本号，避免无关记录变更重建所有工作组。
	RecordVersion func(itemID string) uint64
	// OpenConversation：给了时，回答或思考里点击了 conversation://<id> 链接，传给它验证并在当前主机打开该会话。
	OpenConversation func(sessionID string)
	// HarnessShort 把工具标识转成短名（如跨 CLI 对等消息卡片显示对方来源工具）；没给时只显示对话名。
	HarnessShort func(harness string) string
	// WaitingPrompt：当前对话正在等待用户回应权限确认或提问；为真时暂停待批工具的呼吸动画与每秒耗时刷新。
	WaitingPrompt bool
	// OpenLink：回答里的链接点了调它；没给时 http、https、mailto 的链接交给系统打开。
	OpenLink func(url string)
	// OnOpenFile：回答或文档里的 file:// 链接点了调它；没给时退回复制文件路径。
	OnOpenFile func(path string)
	// OnOpenFileAt 处理带行号/行范围的文件链接，行号从 1 开始。
	OnOpenFileAt func(path string, startLine, endLine int)
	// OnOpenEmbed 处理交互式小网页嵌入卡片的点击。
	OnOpenEmbed func(embed sessionproto.WebEmbed)
	// ResolveBase 返回当前对话的工作目录与主机家目录，供流式链接与行内代码路径解析使用。
	ResolveBase func() (cwd, home string)
	// RenderMermaid 将闭合的 Mermaid 图表源码按深浅色离线渲染为 PNG；未提供或失败时自动回退源码框。
	RenderMermaid func(code string, dark bool) ([]byte, error)
	// OpenImages：点了图时调它（同一组的图、点的是第几张），由调用方打开看大图（NewViewer）；没给时图点不开。
	OpenImages func(list []items.Image, index int)
	// NewSVGWebView：为包含复杂特性的 SVG 创建沙盒预览控件；没给时在看图器中提示并允许用默认应用打开。
	NewSVGWebView func(data []byte) (ViewerWebView, error)
	// Files 是图片的另存为、临时文件、用默认应用打开、在文件夹中显示（imagefile.go）。没给时图的右键菜单只能复制，
	// 看大图的保存是灰的、图拖不出去。
	Files ImageFiles
	// AutoLoadRemote：为真时回答里的网络图直接取，不先显示「加载图片」等用户点（设置「常规」里的「自动加载网络图片」）。
	// 改动设置时，已显示的图片也更新加载提示；没给时等用户点。
	AutoLoadRemote func() bool
	// WrapLines / SetWrapLines：全局控制代码块、文件改动对比与工具详情是否自动折行；控件订阅设置变化，快捷按钮点击直接写回全局设置。
	// 没给时默认开启自动折行并落到组件内的回退值（便于离线单测）。
	WrapLines    func() bool
	SetWrapLines func(bool)
	// LoadMarkdownImage 取回答的 Markdown 里写的图片（核心拆解进 AnswerImages 的 file 路径或 remote 网址）：
	// 返回图片文件的内容。在单独的 goroutine 里调，同一缓存键只调一次。没给时这些图显示为取不到。
	LoadMarkdownImage func(url string) ([]byte, error)
	// LoadFileImage 按需带 maxEdge/minEdge 缩略图尺寸拉取主机图片文件（images.file）；未设置或未限制尺寸时回退 LoadMarkdownImage。
	LoadFileImage func(path string, maxEdge, minEdge int) ([]byte, error)
	// LoadToolDetail 按步骤编号与界面语言从核心按需拉取工具展开详情及（可选的）完整 Diff（在后台 goroutine 调，同一会话缓存）。
	// 没给时回退到本地参数 s.Input 同步计算（历史预览或离线测试）。
	LoadToolDetail func(stepID, locale string) (string, *items.Diff, error)
	// LoadToolDetailFull 支持显式传入 full=true 触发 256 KiB / 2000 行全量回读并返回结构化详情（头段、截断标记、总行数字节数）。
	LoadToolDetailFull func(stepID, locale string, full bool) (ToolDetailValue, error)
	// OpenFileActivity 在文件活动 L2 预览卡底栏点击「在工作区查看完整内容」时调，用于在右侧工作区标签（或子页）打开完整内容。
	OpenFileActivity func(step items.Step)
	// OpenCompaction 在聊天中点击上下文压缩成功胶囊时调，用于在右侧工作区标签（或子页）展示压缩摘要。
	OpenCompaction func(items.Item)
	// SwitchFastGUIAndRetry 在 run_gui_task 失败且存在备用视觉端点时点击快捷按钮触发，
	// 参数为目标备用端点 ID 与名称。
	SwitchFastGUIAndRetry func(endpointID, endpointName string)
	// WatchStepOutput 在展开态运行中命令步骤（或关联运行中可读后台命令的步骤）开始或停止看尾日志时调；没给时不订阅实时输出。
	WatchStepOutput func(stepID string, watch bool)
	// StepOutput 读取步骤 stepID 最近推来的实时输出（通常来自 conv.TaskOutput(stepID)）；没给时不显示实时尾日志块。
	StepOutput func(stepID string) (tasks.Output, bool)
	// StepOutputRevision 在实时输出变化时递增，用于局部刷新展开态步骤尾日志而不重建整行。
	StepOutputRevision func() uint64
	// Images 与 ImageScope 为可选的跨会话共享图片缓存与作用域键映射；未设置时退化为仅在当前 Chat 内缓存。
	Images     *ImageStore
	ImageScope func(items.Image) string
	// MermaidCache 为可选的跨会话共享 Mermaid 渲染 LRU 缓存；未设置时退化为仅在当前 Chat 内缓存。
	MermaidCache *MermaidCache
	// ToolDetails 与 ToolDetailScope 为可选的跨会话已结束工具详情缓存与作用域提供者；未设置或 Scope 为空时仅在当前 Chat 内缓存。
	ToolDetails     *ToolDetailStore
	ToolDetailScope func() string
	// ThinkingTranslations 为可选的跨会话共享思考块译文有界 LRU 缓存；未设置时退化为仅在当前 Chat 内缓存。
	ThinkingTranslations *ThinkingTranslateStore
	// ThinkingTranslateConfig 返回当前对话所在主机的思维链翻译配置快照；未设置时视为未启用。
	ThinkingTranslateConfig func() ThinkingTranslateConfig
	// TranslateThinking 在后台 goroutine 中翻译一段已完成的思考正文（ctx 随会话切换或窗口关闭取消）。
	TranslateThinking func(ctx context.Context, text, targetLocale string, manual bool) (ThinkingTranslateResult, error)
	// Earlier 是更早记录的情况。
	Earlier Earlier
	// OnAtEndChange 在列表是否稳定处于底部（未在恢复历史阅读位置且视口显示底部）发生变化时于主线程调用。
	OnAtEndChange func(atEnd bool)
	// Top 是列表顶上被浮着的东西（标题栏）盖住的高度：内容从它下面开始排，往上翻时从它底下滚过去。
	Top float32
	// Now 是当前时刻的来源（算运行中步骤已执行多久）；没给时用 time.Now。
	Now func() time.Time
	// 消息操作（见 actions.go）：用户消息右键菜单里「复制」后面的项、挂在一轮最后一项（用户消息的 RoundLast）下面的操作排。
	// 都拿到这一轮的用户消息和之后还有几轮（later，0 是最后一轮）。
	FormatPrompt func(string) richtext.Text
	Quote        func(string)
	UserMenu     func(m *ui.Menu, user items.Item, later int)
	Actions      func(user items.Item, later int)
	Editing      string
	// Header 画在第一条上面，和条目一起滚动（没有条目时也画）；「更早的记录」画在它下面。Footer 画在最后一条下面。
	Header, Footer func()

	items []items.Item
	// users 是各条用户消息的下标，按先后；rounds 是各轮操作排挂在哪一项下面（用户消息的 RoundLast → 它在 users 里是第几条）。
	// 条目一换就重算（indexRounds），画的时候不再往前往后找。
	users    []int
	rounds   map[string]int
	turns    turnNavigation
	reading  readingState
	list     *ui.ListElement[items.Item, string]
	scroll   *ui.ScrollState
	revision *ui.Signal[uint64]
	// streams 保存屏内流式 Markdown 的文本信号，追加正文只更新这一块。
	streams    map[string]*ui.Signal[string]
	pendingRow int
	// answer、thinking 是回答和思考的 Markdown 设置；thinkingTheme 是思考用的淡色字。
	prompt, answer, thinking   markdown.Options
	answerTheme, thinkingTheme markdown.Theme
	// open 记着各张折叠卡展开没有（按「种类:id」），条目换掉后照样留着。
	open map[string]*ui.Signal[bool]
	// changes 是各步文件改动的对比（按步骤的 id），extraChanges 是同一步附加的多文件差异视图（按步骤的 id），条目换掉时丢掉对应的。
	changes      map[string]*changeView
	extraChanges map[string][]*changeView
	// details 是展开过的各步工具调用展开后的文字（按步骤的 id），条目换掉时丢掉对应的，界面语言变了时重算。
	details map[string]detailText
	// toolDetails / toolDetailsFull 按步骤编号分别缓存预览与全量工具核心详情，在同一会话内复用。
	toolDetails       map[string]*DetailEntry
	toolDetailsFull   map[string]*DetailEntry
	detailPending     sync.WaitGroup
	outputWatchRefs   map[string]int
	outputWatchActive map[string]bool
	outputWatchQueued bool
	images            imageCache
	// fallbackImages 在未配置共享 Images 时为 Markdown 图片提供有界 LRU 缓存。
	fallbackImages *ImageStore
	// fallbackThinkingTranslations 在未配置共享 ThinkingTranslations 时提供会话内有界 LRU 缓存。
	fallbackThinkingTranslations *ThinkingTranslateStore
	thinkingTranslateOwner       uint64
	thinkingTranslateRev         *ui.Signal[uint64]
	thinkingOriginal             map[string]*ui.Signal[bool]
	translateMu                  sync.Mutex
	translateCtx                 context.Context
	translateCancel              context.CancelFunc
	translatePaused              bool
	thinkingSteps                map[string]*thinkingStepState
	// allowed 是用户点过「加载图片」的网络图（按缓存键）。
	allowed map[string]bool
	// saved 记着各张图（按缓存键）这次存到了本机的哪，右键菜单据此给「在文件夹中显示」。
	saved map[string]string
	// thumbnails 是仍挂在虚拟列表里的缩略图，打开或收起看图器时读取它当前的窗口坐标。
	thumbnails map[string]ui.Element
	// workLen 记录各工作组最近一次渲染时的步数，用于在流式 1→2 步增长时迁移展开状态键；
	// workRunning 保留当前工作组的运行区元素，查询时读取它在窗口中的位置；
	// thinkingProgress 追踪运行中思考步骤上次正文长度推进的时间，用于停顿提示。
	workLen          map[string]int
	workRunning      map[int]ui.Element
	thinkingProgress map[string]thinkingProgressState
	// hidden 是看图器正在从中放大或缩回去的缩略图。
	hidden *ui.Signal[string]
	// marks 是各条用户消息按 Markdown 着色的区间（按条目 id，usertext.go），原文或配色变了时重算。
	marks map[string]*widget.MarkdownCache
	// promptCache 按条目 id 缓存用户消息 Markdown 预处理文本。
	promptCache map[string]promptCacheEntry
	// prepared 有界 LRU 缓存已完成嵌入/媒体改写与 LaTeX 归一化的 Markdown 正文。
	prepared *preparedDisplayCache
	// workTimelines / workSummaries 按工作组条目 id 缓存时间线与摘要文案。
	workTimelines map[string]workTimelineEntry
	workSummaries map[string]workSummaryEntry
	// find 是对话内查找（find.go）。
	find finder
	// wrapFallback 是未提供 WrapLines 回调时的回退折行状态（默认 true）。
	wrapFallback bool
}

type promptCacheEntry struct {
	text      string
	formatted string
}

type thinkingProgressState struct {
	lastLen       int
	lastAdvanceMs int64
}

const loadAhead = 3

// New 返回一个空的聊天列表：一打开就在底部，跟着新内容走。每个对话用一个，换对话时换一个新的
// （列表的位置、折叠卡的展开与否、取过的图都跟着对话走）。
func New() *Chat {
	ch := &Chat{open: map[string]*ui.Signal[bool]{}, changes: map[string]*changeView{}, extraChanges: map[string][]*changeView{}, rounds: map[string]int{}, allowed: map[string]bool{},
		details: map[string]detailText{}, toolDetails: map[string]*DetailEntry{}, toolDetailsFull: map[string]*DetailEntry{}, outputWatchRefs: map[string]int{}, outputWatchActive: map[string]bool{},
		marks: map[string]*widget.MarkdownCache{}, promptCache: map[string]promptCacheEntry{},
		prepared:      newPreparedDisplayCache(0, 0),
		workTimelines: map[string]workTimelineEntry{}, workSummaries: map[string]workSummaryEntry{},
		MermaidCache: NewMermaidCache(0), fallbackImages: NewImageStore(0),
		fallbackThinkingTranslations: NewThinkingTranslateStore(0, 0), thinkingTranslateOwner: nextThinkingTranslateOwner(),
		thinkingTranslateRev: ui.NewSignal(uint64(0)), thinkingOriginal: map[string]*ui.Signal[bool]{},
		thinkingSteps: map[string]*thinkingStepState{},
		saved:         map[string]string{}, thumbnails: map[string]ui.Element{}, workLen: map[string]int{}, workRunning: map[int]ui.Element{}, thinkingProgress: map[string]thinkingProgressState{},
		wrapFallback: true, scroll: ui.NewScrollState(), streams: map[string]*ui.Signal[string]{}, revision: ui.NewSignal(uint64(0)), hidden: ui.NewSignal(""), pendingRow: -1}
	ch.turns.dialog = ui.NewSignal[*outline](nil)
	ch.reading.rows = make(map[string]ui.Element)
	ch.reading.resuming = ui.NewSignal(false)
	ch.thinking.Theme = &ch.thinkingTheme
	ch.answer.Theme = &ch.answerTheme
	// 流式回答跟随核心推送节奏直接显示，不再按显示器满刷新率逐词淡入重绘整窗。
	noRevealAnim := &markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
	ch.answer.Reveal = noRevealAnim
	ch.thinking.Reveal = noRevealAnim
	answerCode := CodeBlockHandler(&ch.answer, ch.wrapLines, ch.setWrapLines)
	thinkingCode := CodeBlockHandler(&ch.thinking, ch.wrapLines, ch.setWrapLines)
	ch.answer.CodeBlock = answerCode
	ch.thinking.CodeBlock = thinkingCode
	onLink := func(raw string) bool {
		openMarkdownLinkAt(raw, ch.OnOpenFile, ch.OnOpenFileAt, ch.OpenConversation, ch.OpenLink)
		return true
	}
	codeLink := func(code string) (string, bool) {
		cwd, home := ch.resolveBase()
		return sessionproto.ResolveCodeLink(code, cwd, home)
	}
	ch.answer.OnLink = onLink
	ch.thinking.OnLink = onLink
	ch.answer.CodeLink = codeLink
	ch.thinking.CodeLink = codeLink
	ch.answer.LinkMenu = MarkdownLinkMenu
	ch.thinking.LinkMenu = MarkdownLinkMenu
	ch.prompt.ShareSelection = true
	ch.prompt.Theme = &ch.answerTheme
	ch.prompt.OnLink = onLink
	ch.prompt.CodeLink = codeLink
	ch.prompt.LinkMenu = MarkdownLinkMenu
	ch.answer.ShareSelection = true
	setMath(&ch.answer, &ch.answerTheme, answerMathScale)
	setMath(&ch.thinking, &ch.thinkingTheme, thinkingMathScale)
	openMermaid := func(png []byte, name string) {
		if ch.OpenImages != nil && len(png) > 0 {
			ch.OpenImages([]items.Image{mermaidInlineImage(png, name)}, 0)
		}
	}
	loadChatMDImage := func(rawURL string) (ui.ImageSource, error) {
		load := ch.LoadMarkdownImage
		if load == nil {
			return nil, errNoLoader
		}
		im := markdownImageItem(rawURL)
		autoLoad := ch.AutoLoadRemote
		// 没开「自动加载网络图片」时不取：写完后由「加载图片」按钮问，轮播里点开看大图时再问
		if im.Remote() && (autoLoad == nil || !autoLoad()) {
			return nil, errNoLoader
		}
		target := cmp.Or(im.URL, im.Path)
		store := cmp.Or(ch.Images, ch.fallbackImages)
		return store.Load(ch.scopedImageKey(im), func() ([]byte, error) { return load(target) })
	}
	ch.answer.LoadImage = loadChatMDImage
	ch.thinking.LoadImage = loadChatMDImage
	renderMermaid := func(code string, dark bool) ([]byte, error) {
		if ch.RenderMermaid == nil {
			return nil, errNoLoader
		}
		return ch.RenderMermaid(code, dark)
	}
	baseHooks := richBlockHooks{
		getWrap:        ch.wrapLines,
		setWrap:        ch.setWrapLines,
		resolveBase:    ch.resolveBase,
		prepareDisplay: ch.preparedMarkdown,
		onOpenFile: func(p string) {
			if ch.OnOpenFile != nil {
				ch.OnOpenFile(p)
			}
		},
		onOpenEmbed: func(e sessionproto.WebEmbed) {
			if ch.OnOpenEmbed != nil {
				ch.OnOpenEmbed(e)
			}
		},
		hasMermaid:      func() bool { return ch.RenderMermaid != nil },
		renderMermaid:   renderMermaid,
		openMermaid:     openMermaid,
		getMermaidCache: func() *MermaidCache { return ch.MermaidCache },
		now: func() time.Time {
			if ch.Now != nil {
				return ch.Now()
			}
			return time.Now()
		},
		allowCarousel: true,
		loadImage:     loadChatMDImage,
		openImage: func(rawURL string) {
			if ch.OpenImages != nil {
				ch.OpenImages([]items.Image{markdownImageItem(rawURL)}, 0)
			}
		},
	}
	answerHooks := baseHooks
	answerHooks.opts = &ch.answer
	answerHooks.fallbackCode = answerCode
	installRichCodeBlocks(&ch.answer, answerHooks)

	thinkingHooks := baseHooks
	thinkingHooks.opts = &ch.thinking
	thinkingHooks.fallbackCode = thinkingCode
	installRichCodeBlocks(&ch.thinking, thinkingHooks)
	return ch
}

// markdownImageItem 把 Markdown 里写的图片地址变成看图器要的条目。
func markdownImageItem(rawURL string) items.Image {
	if ft, ok := fileLinkTarget(rawURL); ok {
		return items.Image{Kind: items.File, Path: ft.Path}
	}
	lower := strings.ToLower(rawURL)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return items.Image{Kind: items.Remote, URL: rawURL}
	}
	return items.Image{Kind: items.File, Path: rawURL}
}

func (ch *Chat) resolveBase() (string, string) {
	if ch.ResolveBase != nil {
		return ch.ResolveBase()
	}
	return "", ""
}

func (ch *Chat) preparedMarkdown(src, cwd, home string, streaming bool) string {
	if ch.prepared == nil {
		ch.prepared = newPreparedDisplayCache(0, 0)
	}
	return ch.prepared.getOrCompute("", src, cwd, home, streaming, func() string {
		return mathtex.Source(prepareMarkdownDisplay(src, cwd, home, streaming))
	})
}

func (ch *Chat) preparedMarkdownFor(owner, src string, streaming bool) string {
	cwd, home := ch.resolveBase()
	if ch.prepared == nil {
		ch.prepared = newPreparedDisplayCache(0, 0)
	}
	return ch.prepared.getOrCompute(owner, src, cwd, home, streaming, func() string {
		return mathtex.Source(prepareMarkdownDisplay(src, cwd, home, streaming))
	})
}

// streamPreparedSource 为流式渲染缓存最近一次 (原文, cwd, home, 输出)，避免同输入重复执行正则与 mathtex.Source。
func (ch *Chat) streamPreparedSource(src *ui.Signal[string], rewrite bool) func() string {
	var (
		hasCache bool
		lastRaw  string
		lastCwd  string
		lastHome string
		lastOut  string
	)
	return func() string {
		raw := src.Get()
		cwd, home := ch.resolveBase()
		if hasCache && raw == lastRaw && cwd == lastCwd && home == lastHome {
			return lastOut
		}
		out := mathtex.Source(prepareMarkdownDisplay(raw, cwd, home, rewrite))
		hasCache, lastRaw, lastCwd, lastHome, lastOut = true, raw, cwd, home, out
		return out
	}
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

// SetItems 整份换掉条目（打开会话、重新取了一份时）。折叠卡展开与否与未变更条目的缓存按 id 留着。
func (ch *Chat) SetItems(list []items.Item) {
	ch.retainCachesFor(ch.items, list)
	ch.items = list
	for _, it := range list {
		ch.syncWorkExpandState(it)
	}
	if len(ch.thinkingProgress) > 0 {
		var keep map[string]struct{}
		for _, it := range list {
			for _, s := range it.Steps {
				if s.Kind == items.Thinking && s.Running() {
					if keep == nil {
						keep = make(map[string]struct{})
					}
					keep[s.ID] = struct{}{}
				}
			}
		}
		for id := range ch.thinkingProgress {
			if _, ok := keep[id]; !ok {
				delete(ch.thinkingProgress, id)
			}
		}
	}
	ch.indexRounds()
	ch.find.dirty = true
	ch.changed()
}

// retainCachesFor 在整份替换条目时，保留未变更条目的缓存，仅清理已删除或变化的条目与步骤。
func (ch *Chat) retainCachesFor(prev, next []items.Item) {
	if len(prev) == 0 && len(next) == 0 {
		return
	}
	oldByID := make(map[string]items.Item, len(prev))
	for _, it := range prev {
		oldByID[it.ID] = it
	}
	keepPrepared := make(map[string]struct{}, len(next))
	keepText := make(map[string]struct{}, len(next))
	keepWork := make(map[string]struct{})
	keepSteps := make(map[string]struct{})
	for _, newIt := range next {
		oldIt, ok := oldByID[newIt.ID]
		if !ok {
			continue
		}
		if oldIt.Kind == newIt.Kind && oldIt.Text == newIt.Text && oldIt.Peer == newIt.Peer && oldIt.RenderedText == newIt.RenderedText {
			keepText[newIt.ID] = struct{}{}
			keepPrepared[newIt.ID] = struct{}{}
		}
		if oldIt.Kind != items.Work || newIt.Kind != items.Work {
			continue
		}
		oldSteps := make(map[string]items.Step, len(oldIt.Steps))
		for _, os := range oldIt.Steps {
			oldSteps[os.ID] = os
		}
		allSame := len(oldIt.Steps) == len(newIt.Steps)
		for i, ns := range newIt.Steps {
			os, exists := oldSteps[ns.ID]
			same := exists && os.Kind == ns.Kind && os.Name == ns.Name && os.Icon == ns.Icon && os.Status == ns.Status &&
				os.Text == ns.Text && bytes.Equal(os.Input, ns.Input) && os.Result == ns.Result &&
				os.Path == ns.Path && os.Title == ns.Title && os.DetailVer == ns.DetailVer &&
				os.StartedAt == ns.StartedAt && os.EndedAt == ns.EndedAt && os.Thinking == ns.Thinking &&
				os.ExitCode == ns.ExitCode && os.Diff == ns.Diff && len(os.Diffs) == len(ns.Diffs) &&
				(len(ns.Diffs) == 0 || &os.Diffs[0] == &ns.Diffs[0])
			if same {
				keepSteps[ns.ID] = struct{}{}
				if ns.Kind == items.Thinking {
					keepPrepared[ns.ID] = struct{}{}
				}
			} else {
				allSame = false
			}
			if allSame && oldIt.Steps[i].ID != ns.ID {
				allSame = false
			}
		}
		if allSame {
			keepWork[newIt.ID] = struct{}{}
		}
	}
	dropNotIn(ch.marks, keepText)
	dropNotIn(ch.promptCache, keepText)
	dropNotIn(ch.turns.titles, keepText)
	dropNotIn(ch.workTimelines, keepWork)
	dropNotIn(ch.workSummaries, keepWork)
	dropNotIn(ch.changes, keepSteps)
	dropNotIn(ch.extraChanges, keepSteps)
	dropNotIn(ch.details, keepSteps)
	ch.prepared.retainOwners(keepPrepared)
}

func dropNotIn[V any](m map[string]V, keep map[string]struct{}) {
	for id := range m {
		if _, ok := keep[id]; !ok {
			delete(m, id)
		}
	}
}

// Splice 把从下标 at 起的 remove 项换成 add（serve 推来的增量）。越界时返回错误、不改列表：本地和推送对不上了，
// 调用方该整份重取。
func (ch *Chat) Splice(at, remove int, add []items.Item) error {
	next, err := items.Splice(ch.items, at, remove, add)
	if err != nil {
		return err
	}
	var keepRunning map[string]struct{}
	for _, it := range add {
		for _, s := range it.Steps {
			if s.Kind == items.Thinking && s.Running() {
				if keepRunning == nil {
					keepRunning = make(map[string]struct{})
				}
				keepRunning[s.ID] = struct{}{}
			}
		}
	}
	for _, it := range ch.items[at : at+remove] {
		ch.forget(it)
		if len(ch.thinkingProgress) > 0 {
			for _, s := range it.Steps {
				if s.Kind == items.Thinking {
					if _, keep := keepRunning[s.ID]; !keep {
						delete(ch.thinkingProgress, s.ID)
					}
				}
			}
		}
	}
	for _, it := range add {
		ch.syncWorkExpandState(it)
		ch.forget(it)
	}
	ch.find.dirty = true
	ch.items = next
	ch.indexRounds()
	ch.changed()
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
	if source := ch.streams[ap.ID]; source != nil && ap.StepID == "" {
		source.Set(next[at].DisplayText())
	} else {
		ch.changed()
	}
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
		if s := next[at].Steps[u.Index]; !s.Running() {
			delete(ch.thinkingProgress, s.ID)
		}
	}
	ch.syncWorkExpandState(next[at])
	delete(ch.workTimelines, next[at].ID)
	delete(ch.workSummaries, next[at].ID)
	ch.find.dirty = true
	ch.items = next
	ch.changed()
	return nil
}

func (ch *Chat) forget(it items.Item) {
	delete(ch.marks, it.ID)
	delete(ch.promptCache, it.ID)
	delete(ch.turns.titles, it.ID)
	delete(ch.workTimelines, it.ID)
	delete(ch.workSummaries, it.ID)
	ch.prepared.invalidateOwner(it.ID)
	for _, s := range it.Steps {
		ch.forgetStep(s)
	}
}

func (ch *Chat) forgetStep(s items.Step) {
	delete(ch.changes, s.ID)
	delete(ch.extraChanges, s.ID)
	delete(ch.details, s.ID)
	ch.prepared.invalidateOwner(s.ID)
	if !s.Running() {
		delete(ch.thinkingProgress, s.ID)
	}
	if e := ch.toolDetails[s.ID]; e != nil && e.staleWhenUpdated() {
		delete(ch.toolDetails, s.ID)
	}
	if e := ch.toolDetailsFull[s.ID]; e != nil && e.staleWhenUpdated() {
		delete(ch.toolDetailsFull, s.ID)
	}
}

// ScrollToEnd 回到底部并跟着新内容走（发消息、点「回到底部」时）。
func (ch *Chat) ScrollToEnd() {
	ch.setResume(ReadingPosition{})
	ch.pendingRow = -1
	if ch.list != nil {
		ch.list.ScrollToEnd()
	} else {
		ch.scroll = ui.NewScrollState()
	}
}

func (ch *Chat) changed() { ch.revision.Update(func(v uint64) uint64 { return v + 1 }) }

// ShownRows 返回列表当前实际展示的行数（编辑较早消息时只展示到被编辑条为止）。
func (ch *Chat) ShownRows() int { return ch.shownRows() }

// ScrollToRow 滚动定位到第 row 条可见消息的顶部（点击流尾运行状态行定位到进行中的工作组时用）。
func (ch *Chat) ScrollToRow(row int) {
	ch.setResume(ReadingPosition{})
	if row < 0 || row >= ch.shownRows() {
		return
	}
	if ch.list == nil || !ch.list.Valid() {
		ch.pendingRow = row
		return
	}
	ch.list.ScrollTo(row, style.Start)
}

// AtEnd 报告上一帧显示着底部；不在底部时调用方显示「回到底部」。还没排过版（刚打开的第一帧）、没有条目时也算在底部。
func (ch *Chat) AtEnd() bool {
	if ch.list == nil {
		return true
	}
	atEnd := ch.list.AtEnd()
	if first, last := ch.list.Visible(); last < first {
		return true
	}
	return atEnd
}

// ReadingAtBottom 报告列表是否已稳定处于底部（已挂载、未在恢复历史阅读位置且 AtEnd 为真）。
func (ch *Chat) ReadingAtBottom() bool {
	if ch.list == nil || (ch.reading.resuming != nil && ch.reading.resuming.Get()) {
		return false
	}
	return ch.AtEnd()
}

// WorkRunningVisible 报告第 row 行工作组的运行区当前是否在列表可视区内可见（用于避免底部运行状态条与屏内工作组重复播报）。
// 首帧尚未完成布局（last < first）时按跟底兜底；超长展开工作组仅顶部露出边缘像素但运行步在视口外时返回 false。
func (ch *Chat) WorkRunningVisible(row int) bool {
	rows := ch.shownRows()
	if row < 0 || row >= rows {
		return false
	}
	if ch.list == nil {
		return ch.AtEnd() && row >= rows-2
	}
	ch.scroll.Y()
	first, last := ch.list.Visible()
	if last < first {
		// 首帧未布局且默认跟底时，列表末尾的运行工作组必然首帧可见，避免首帧闪烁状态条。
		return ch.AtEnd() && row >= rows-2
	}
	if row < first || row > last {
		return false
	}
	r := ch.workRunning[row].Bounds()
	viewport := ch.viewportBounds()
	if r.H <= 0 || viewport.H <= 0 {
		return ch.AtEnd()
	}
	top := max(r.Y, viewport.Y)
	bot := min(r.Y+r.H, viewport.Y+viewport.H)
	return bot-top >= min(r.H*0.5, 24)
}

const listTop = 18

// View 画聊天列表，返回列表的元素，由调用方定大小（通常 Grow(1)）。
func (ch *Chat) View() ui.Element {
	return ch.view(nil)
}

func (ch *Chat) view(empty func()) ui.Element {
	c := ui.Current()
	dark := func() bool { return widget.SystemDark(c) }
	ui.Watch(dark, func(_, _ bool) { styleMarkdown(&ch.answerTheme, &ch.thinkingTheme) })
	ch.answer.AnchorBlock = ch.find.anchorBlock
	window := viewstate.Changes()

	// 条目本身的增量与编辑截断分别订阅。中枢推送其他会话时不让虚拟列表再核对一遍所有行。
	editing := ui.NewMemo(viewstate.Bind(func() string { return ch.Editing }))
	shown := ui.NewMemo(func() int {
		ch.revision.Get()
		editing.Get()
		return ch.shownRows()
	})
	visible := func() []items.Item {
		ch.revision.Get()
		return ch.items[:shown.Get()]
	}
	// 有等待提示时首行以固定内容挂载。页头和第一条消息共用行号，消息替换不打断指令选区。
	rows := visible
	if empty != nil {
		// 首行固定，后续条目沿用原下标。复用行切片，避免每次推送都分配整份列表。
		slots := []items.Item{{}}
		rows = func() []items.Item {
			all := visible()
			if n := max(1, len(all)); n < len(slots) {
				clear(slots[n:])
			}
			slots = append(slots[:1], all[min(1, len(all)):]...)
			return slots
		}
	}
	// 每次条目修订至多执行一次 refind，避免在每行 DynamicOn 闭包里重复调用。
	findRev := ui.NewMemo(func() uint64 {
		rev := ch.revision.Get()
		ch.refind()
		return rev
	})
	key := func(it items.Item) string { return it.ID }
	list := ui.List(rows, key, func(it items.Item, r ui.ListRow) {
		col := chatColumn()
		message := func(it items.Item) {
			ch.noteRow(it.ID, col)
			ui.DynamicOn(func() rowView {
				findRev.Get()
				window()
				v := ch.rowView(it.ID, r.Index(), shown.Get())
				v.dark = dark()
				return v
			}, func(v rowView) {
				if v.valid {
					if v.row == 0 && empty == nil {
						ch.header()
					}
					ch.row(v.row, shown.Peek())
				}
			})
		}
		col.Children(func() {
			if empty != nil && r.Index() == 0 {
				ch.header()
				ui.Show(func() bool { return shown.Get() == 0 }, empty)
				ui.For(func() []items.Item {
					all := visible()
					return all[:min(1, len(all))]
				}, key, message)
				return
			}
			message(it)
		})
	}).FollowEnd()
	ch.list = list
	ui.OnCleanup(func() {
		if ch.list == list {
			ch.list = nil
			clear(ch.workRunning)
			ch.CancelThinkingTranslations()
			if ch.OnAtEndChange != nil {
				ch.OnAtEndChange(false)
			}
		}
	})
	list.TrackScroll(ch.scroll)
	ch.translateMu.Lock()
	ch.translatePaused = false
	ch.translateMu.Unlock()
	if empty == nil {
		list.Children(func() {
			ui.DynamicOn(func() Earlier {
				window()
				if shown.Get() == 0 {
					return ch.Earlier
				}
				return Earlier{}
			}, func(_ Earlier) {
				ui.Show(func() bool { return len(visible()) == 0 }, func() { chatColumn().Children(ch.header) })
			})
		})
	}
	list.Style(style.Padding(listTop+ch.Top, ContentInset, 24, ContentInset)).Label(locales.ChatContent())
	if ch.pendingRow >= 0 {
		list.ScrollTo(ch.pendingRow, style.Start)
		ch.pendingRow = -1
	}

	// 滚动状态在布局完成后更新。只有同一批条目向上滚进顶端时自动取更早记录。
	type position struct {
		rows, first int
		y           float32
	}
	ui.Watch(func() position {
		y := ch.scroll.Y()
		first, _ := list.Visible()
		return position{shown.Get(), first, y}
	}, func(p, old position) {
		if p.rows == old.rows && p.y < old.y && p.first <= loadAhead && ch.Earlier.idle() && ch.LoadEarlier != nil {
			viewstate.Action(ch.LoadEarlier)()
		}
	})
	ui.Watch(ch.revision.Get, func(_, _ uint64) { ch.resumeReading(); ch.findFrame() })
	ui.Watch(ch.ReadingAtBottom, func(atEnd, _ bool) {
		if ch.OnAtEndChange != nil {
			ch.OnAtEndChange(atEnd)
		}
	})
	return list.Element
}

// rowView 记下同一条记录的内容之外会改变该行的状态。虚拟列表负责更新内容，其他行的流式文字不会重建这一行。
// 折行设置（wrap）已由各代码块/Diff/实时输出/工具详情局部订阅，不再因折行切换拆掉整行。
type rowView struct {
	row, matches, current, later int
	valid, last, editing         bool
	waiting, dark                bool
	roundLast                    string
	records                      uint64
	query                        string
	earlier                      Earlier
}

func (ch *Chat) rowView(id string, row, shown int) rowView {
	if row < 0 || row >= shown || ch.items[row].ID != id {
		return rowView{}
	}
	it := ch.items[row]
	matches, cur := ch.find.matchesIn(id)
	v := rowView{row: row, valid: true, last: row == shown-1, editing: id == ch.Editing, matches: len(matches), current: cur}
	if it.Kind == items.Work {
		if workHasRunningStep(it.Steps) {
			v.waiting = ch.WaitingPrompt
		}
		switch {
		case ch.RecordVersion != nil:
			v.records = ch.RecordVersion(id)
		case ch.RecordsRevision != nil:
			v.records = ch.RecordsRevision()
		}
	}
	if len(matches) > 0 {
		v.query = ch.find.query
	}
	if row == 0 {
		v.earlier = ch.Earlier
	}
	if user, later, ok := ch.roundAt(row); ok {
		v.roundLast, v.later = user.ID, later
	}
	return v
}

func (ch *Chat) viewportBounds() ui.Rect {
	if ch.list == nil {
		return ui.Rect{}
	}
	r := ch.list.Bounds()
	r.Y, r.H = r.Y+ch.Top, r.H-ch.Top
	return r
}

// earlierRow 是列表顶上「更早的记录」那一行：平时是一句可以点的「载入更早的 N 条记录」（往上翻到顶附近时会自己载入，
// 内容不满一屏、翻不动时点它），载入中是转圈，没读到时说明原因，能重试的点一下重试。
func (ch *Chat) earlierRow() {
	k := widget.Of()
	e := ch.Earlier
	canLoad := e.idle() && ch.LoadEarlier != nil
	ui.Row().Style(style.Width(style.Fill), style.MinHeight(44), style.Padding(4, 0), style.Justify(style.Center), style.Align(style.Center), style.Gap(8)).Children(func() {
		switch {
		case e.Loading:
			widget.Spinner().Style(style.Width(widget.SpinnerSM), style.Height(widget.SpinnerSM))
			ui.Text(locales.ChatLoadingEarlier()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary))
		case e.Failed != "" && canLoad:
			label := locales.ChatTapToRetry(e.Failed)
			b := widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(
				ui.ButtonBase().Label(label).Style(style.Padding(4, 10), style.MaxWidth(style.Percent(100))),
			)
			b.Children(func() {
				ui.Text(label).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightAction)), style.TextColor(k.PrimaryText), style.MaxLines(2), style.Ellipsis("…"), style.TextAlign(style.Center))
			}).OnClick(ch.LoadEarlier)
		case e.Failed != "":
			text := e.Failed
			if e.Retry {
				text = locales.ChatTapToRetry(text)
			}
			ui.Text(text).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary), style.MaxLines(2), style.TextAlign(style.Center))
		case canLoad:
			widget.MutedTextButton(locales.ChatLoadEarlier(e.Skipped)).OnClick(ch.LoadEarlier)
		default:
			ui.Text(locales.ChatLoadEarlier(e.Skipped)).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary))
		}
	})
}

func (ch *Chat) item(row int) {
	it := ch.items[row]
	switch it.Kind {
	case items.User:
		if it.Peer != "" {
			ch.peerMessage(it)
		} else {
			ch.userMessage(it, row)
		}
	case items.Answer:
		ch.answerBlock(it, row)
	case items.Thought:
		ch.thoughtBlock(it, row)
	case items.Notice:
		ch.noticeRow(it)
		ch.actionRow(row, 0)
	case items.Work:
		var recs []Record
		if ch.Records != nil {
			it, recs = ch.Records(it)
		}
		if len(it.Steps) > 0 {
			ch.workGroup(it, row)
		}
		ch.records(recs)
		ch.actionRow(row, 2)
	}
}

func (ch *Chat) flag(key string, def bool) *ui.Signal[bool] {
	if p := ch.open[key]; p != nil {
		return p
	}
	p := ui.NewSignal(def)
	ch.open[key] = p
	return p
}

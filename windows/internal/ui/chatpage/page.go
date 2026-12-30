// Package chatpage 是桌面版的聊天页：聊天窗格（标题栏、聊天列表、输入栏、确认卡片）、盖在窗格上的后台任务页与子代理页、
// 进行中对话面板、各对话没发的输入、输入栏的模型来源和聊天里的系统通知。窗口外壳（侧栏、设置、设备页）在上一层的 ui 包，
// 经 Shell 交给它做的事；这里只画中枢（hub）的对话、把操作交给它，要等设备的事放到后台跑，结果经 post 回到主线程再改状态。
package chatpage

import (
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// Shell 是聊天页要窗口外壳做的事。都在主线程上调。
type Shell interface {
	// OpenSession 打开会话 s（侧栏点了一行那样）。
	OpenSession(s hostlink.Session)
	// NewChat 开一个新对话（侧栏的「新对话」）。
	NewChat()
	// SetConnected 打开、关上设备 id 的「连接」。
	SetConnected(id string, on bool)
	// OpenDeviceSettings 打开设备 id 上工具 tool 的设置页；permissions 时直接进权限，工作目录是 cwd。打不开（没这台、
	// 要权限而那台关着连接）时返回 false。
	OpenDeviceSettings(id, tool string, permissions bool, cwd string) bool
	// Say 弹框说一声结果。
	Say(title, message string)
	// Window 是真窗口（在不在前台、发通知、撤通知）。
	Window() Window
	// SidebarHidden 报告侧栏收起了没有（收起时左上角浮着展开侧栏、新对话两个按钮）。
	SidebarHidden() bool
	// ToggleSidebar、Search 也用于编辑器优先接收到的窗口快捷键。
	ToggleSidebar()
	Search()
	// SidebarWidth 报告侧栏当前展开时的目标宽度（DIP）。
	SidebarWidth() float32
	// ShowTasks 让主区域换成全局「进行中」对话面板（true）或回到聊天（false）；TasksShown 报告它这一帧在不在显示。
	ShowTasks(on bool)
	TasksShown() bool
}

// Window 是聊天页碰真窗口的几样。
type Window interface {
	// Foreground 报告窗口在不在前台。
	Foreground() bool
	// Visible 报告窗口当前是否可见（未藏到托盘且未最小化）。
	Visible() bool
	// Notify 发一条系统通知（notify.go：回答完了、等你回应而窗口不在前台时）。
	Notify(n Note)
	// Withdraw 撤掉编号 id 的系统通知（等的请求处理掉了）；已经没了的什么也不做。
	Withdraw(id string)
	// NewWebView 在主线程上创建一个嵌入窗口的沙盒网页视图；不可用时返回错误（如未安装 WebView2 或未开启 WebView）。
	NewWebView(opts mygo.WebViewOptions) (*mygo.WebView, error)
}

// Page 是聊天页的状态：跟着中枢的对话的窗格，和窗格以外、跟着整个窗口的（各对话的草稿、各台设备的模型来源、看大图、通知）。
// 接收者叫 a，同 ui 包的 App。
type Page struct {
	agentFeeds map[string]*agentFeed
	hub        *hub.Hub
	run        func(func()) // 在后台跑
	post       func(func()) // 交回主线程跑（窗口的 Update）
	scope      *async.Scope // 页面级异步作用域
	now        func() time.Time
	shell      Shell

	pane            *chatPane // 聊天窗格，跟着中枢的对话
	questionDrafts  map[sessionKey]promptForm
	reading         map[sessionKey]chatview.ReadingPosition
	cancelDraftSave func()
	drafts          *comp.DraftBook // 各对话没发的输入（drafts.go），只在主线程访问

	path    pathAttach // 「输入路径」的对话框
	prompts promptsUI  // 常用指令的对话框
	// sys 是碰这台电脑的系统的几样（选文件、保存对话框、默认应用、资源管理器，attachments.go）；New 给真的，测试里换掉。
	sys System
	// images 是聊天里、看大图里的图碰本机的几样（imagefiles.go），交给各个聊天列表；碰系统也经 sys。
	images    *imageFiles
	tempFiles *imageFiles
	mermaid   *mermaidRenderer
	// docImageLoads 给每次载入的文档编号，区分没有版本号的图片。
	docImageLoads uint64
	// imageStore 与 toolDetailStore 为跨对话切换复用的字节预算 LRU 不可变缓存（窗口生命周期内有效）。

	imageStore             *chatview.ImageStore
	mermaidCache           *chatview.MermaidCache
	toolDetailStore        *chatview.ToolDetailStore
	thinkingTranslateStore *chatview.ThinkingTranslateStore
	// viewer 是开着的看大图（盖住整个窗口），没开时为 nil。
	viewer *chatview.Viewer

	// waitingNotes / finishedNotes 分别记录正显示着的「等你回应」与「这一轮结束」系统通知编号（notify.go）：
	// 等的请求处理掉只撤 waitingNotes；会话变为已读（AlertRead）只撤 finishedNotes，绝不误撤待审批通知。
	waitingNotes  map[string]bool
	finishedNotes map[string]bool
	// hidden 由外壳同步：主区域不在聊天首页（如设置、设备、进行中面板）时为 true，不把后台隐藏的聊天窗格误算作正在底部阅读。
	hidden bool
	// toast 是后台异步操作结束后排队待下一帧在窗口底部弹出的一句轻提示。
	toast           string
	pendingCopy     string
	pendingOpenURLs []string
	toasts          []ui.Toast

	newWebView      func(mygo.WebViewOptions) (previewWebView, error)
	renderMermaidFn func(code string, dark bool) ([]byte, error)
}

// New 建聊天页。run 把要等设备的事放到后台，post 把结果交回主线程（窗口的 Update），now 是时钟，shell 是窗口外壳；
// 碰系统经 sys（真的是 OSSystem），图片的临时文件写在 tempImages（真的是 SystemTempImages）。
func New(h *hub.Hub, run, post func(func()), now func() time.Time, shell Shell, sys System, tempImages string) *Page {
	a := &Page{
		hub:                    h,
		run:                    run,
		post:                   post,
		now:                    now,
		shell:                  shell,
		sys:                    sys,
		images:                 newImageFiles(tempImages, sys),
		tempFiles:              newImageFiles(tempFilesDirFor(tempImages), sys),
		mermaid:                &mermaidRenderer{},
		imageStore:             chatview.NewImageStore(0),
		mermaidCache:           chatview.NewMermaidCache(0),
		toolDetailStore:        chatview.NewToolDetailStore(0),
		thinkingTranslateStore: chatview.NewThinkingTranslateStore(0, 0),
	}
	a.scope = async.NewScope(async.FromRunPost(func(fn func()) { a.run(fn) }, func(fn func()) { a.post(fn) }))
	return a
}

func (a *Page) async(work func() func()) {
	a.run(func() {
		apply := work()
		a.post(apply)
	})
}

func (a *Page) openImages(from *chatview.Chat, list []items.Image, index int) {
	a.viewer.Close()
	a.viewer = chatview.NewViewer(from, list, index)
	a.syncReadingAtBottom()
}

// ViewImages 按看图页的身份挂载，后台推送到达时保住手势和缩放动画。
func (a *Page) ViewImages(onChange func(bool)) {
	visible := false
	ui.DynamicOn(viewstate.Bind(func() *chatview.Viewer {
		if a.viewer.Open() {
			return a.viewer
		}
		return nil
	}), func(v *chatview.Viewer) {
		if v != nil {
			v.View()
		} else if a.viewer != nil {
			a.viewer.Close()
			a.viewer = nil
		}
		if on := v != nil; on != visible {
			visible = on
			a.syncReadingAtBottom()
			onChange(on)
		}
	})
}

// Close 退出窗口或销毁聊天页时清理预览子页与看大图持有的 WebView 和资源。
func (a *Page) Close() {
	if a == nil {
		return
	}
	if a.cancelDraftSave != nil {
		a.cancelDraftSave()
		a.cancelDraftSave = nil
	}
	if a.pane != nil {
		a.leavePane(a.pane)
		a.pane = nil
	}
	if a.hub != nil {
		a.hub.SetReadingAtBottom(false)
	}
	if a.viewer != nil {
		a.viewer.Close()
		a.viewer = nil
	}
	if a.mermaid != nil {
		a.mermaid.close()
	}
	if a.mermaidCache != nil {
		a.mermaidCache.Clear()
	}
	if a.imageStore != nil {
		a.imageStore.Clear()
	}
	if a.thinkingTranslateStore != nil {
		a.thinkingTranslateStore.Clear()
	}
	if a.scope != nil {
		a.scope.Close()
	}
	if a.images != nil {
		a.images.close()
	}
	if a.tempFiles != nil {
		a.tempFiles.close()
	}
}

// SetHidden 通知聊天页主区域是否正被其他页面遮挡（如设置、设备或进行中面板）。
func (a *Page) SetHidden(hidden bool) { a.hidden = hidden }

// RowTitle 是一行会话的标题：没有标题时是第一句话，都没有时是「未命名对话」。
func RowTitle(s hostlink.Session) string {
	return hub.SessionTitle(s, i18n.Locale(), locales.SidebarUntitled())
}

// OffLabel 是「连接」关着的设备在设置侧栏和侧栏设备菜单里注明的字；开着时是空。
func OffLabel(x sshlink.Host) string {
	if x.Off {
		return locales.SettingsOff()
	}
	return ""
}

// State 是聊天窗格开着的对话的状态和窗格跟着的中枢对话；没开着窗格时都是 nil。
func (a *Page) State() (*chat.State, *hub.Chat) {
	if a.pane == nil {
		return nil, nil
	}
	return &a.pane.state, a.pane.src
}

// InputReturn 记住搜索前聚焦的输入框。富文本的选区随文档保留。
func (a *Page) InputReturn() func() {
	p := a.pane
	if p == nil {
		return nil
	}
	if f := p.find.field; f != nil && f.Valid() && f.Focused() {
		start, end := f.TextSelection()
		return func() {
			if p.find.open && p.find.field != nil {
				p.find.field.Focus()
				p.find.field.SetTextSelection(start, end)
			}
		}
	}
	if p.input.field.Valid() && p.input.field.Focused() {
		return p.focusInput
	}
	return nil
}
func (p *chatPane) focusInput() {
	if p.input.field.Valid() {
		p.input.field.Focus()
	} else {
		p.focusDraft = true
	}
}

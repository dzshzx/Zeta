// Package ui 是桌面版的 mygo 界面：窗口、侧栏（设备切换、分组和排序）、设备的添加与编辑。只画中枢（hub）的状态、
// 把操作交给它；要等设备的事（探测、读 SSH 配置）放到后台跑，结果经 post 回到主线程再改状态。
package ui

import (
	"errors"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/about"
	uiacct "github.com/dzshzx/Zeta/windows/internal/ui/accounts"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/diag"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 主区域显示哪一页。
const (
	pageHome     = ""
	pageSettings = "settings"
	pageDevices  = "devices" // 添加远程设备
	pageDevice   = "device"  // App.device 那一台
	pageAbout    = "about"
	pageDiag     = "diag"  // 诊断：Zeta 的运行日志、环境，各台设备上 Claude Code 的日志
	pageTasks    = "tasks" // 后台任务面板（chatpage 的 alltasks.go）
)

// App 是窗口的状态：中枢，和界面自己的（在看哪一页、对话框、输入框里的字）。
type App struct {
	hub  *hub.Hub
	run  func(func()) // 在后台跑
	post func(func()) // 交回主线程跑（窗口的 Update）
	now  func() time.Time

	page     string
	device   string // pageDevice 时看的那台
	shown    string // 上一帧画的那一页（离开设备页时把改过的设置交给开着的对话）
	diagOpen atomic.Bool

	cfg  *claudecfg.Page // 设备页上那台的 Claude Code 配置
	acct *uiacct.Page    // 账号与额度页
	diag *diag.Page      // 诊断页，打开时建
	// DiagEnv 是诊断包里这台电脑的几行环境（Windows 版本），由入口给；Zeta 的版本和设备清单诊断页自己取。
	DiagEnv func() []diag.Line
	// DiagDir 是这台电脑上 Zeta 自己的诊断目录（设置目录的 diag：运行日志、崩溃记录、安装记录），由入口给；空是没有。
	DiagDir string
	// RunLog 是 Zeta 自己的运行日志（诊断页能看、筛、清空），由入口给；nil 时诊断页不列这一组。
	RunLog *runlog.Log
	// About 是关于页（版本、自动更新）。New 给的不查更新，窗口起来前由入口换成接了 update.Updater 的。
	About *about.Page
	// updateVersion 是窗口底部提示的新版本（自动查到的版本名），空是没有提示。
	updateVersion string

	startupDevice string  // 只记录启动时已明确选定的设备。第一屏打开后清空。
	notice        *notice // 弹出的结果
	add           adding
	edit          editing
	chat          *chatpage.Page // 聊天页：聊天窗格、后台任务面板、草稿、看大图（chatpage）
	query         string         // 当前搜索框里的字（面板和侧栏共用）
	ops           sessionOps     // 侧栏的会话操作（sessionops.go）
	sideList      ui.ListState   // 侧栏的会话列表（sidebar.go 的 sideRows）
	sort          sidebarSort    // 侧栏的实时让位拖动排序（sidebarsort.go）
	rows          []sideRow      // sideRows 每帧重用的切片
	layout        layout         // 侧栏的宽度、收起（layout.go）
	zoom          int            // 界面缩放的百分数（zoom.go）

	// sys 是碰这台电脑的系统的几样（选文件、保存对话框、默认应用、资源管理器，chatpage 的 System）；New 给真的，测试里换掉。
	sys chatpage.System
	// buttonsOverDark 是上次交代给窗口的系统按钮深浅（看大图时按深色底画）。
	buttonsOverDark bool

	// Window 是真窗口（在不在前台、通知、系统按钮）。New 给的是窗口起来之前的（总在前台、什么也不做），
	// 窗口起来后由入口换成真的。
	Window Window
	// Language 是界面语言的选择（设置「常规」的「语言」）。New 给的只记在内存里，入口换成 mygo 的（马上换语言、下次启动还记得）。
	Language Language
}

// Language 是界面语言的选择：Chosen 是选了哪种（BCP 47 标签，"" 是跟随系统），Choose 改成 tag。
type Language interface {
	Chosen() string
	Choose(tag string)
}

type memoryLanguage struct{ tag string }

func (l *memoryLanguage) Chosen() string    { return l.tag }
func (l *memoryLanguage) Choose(tag string) { l.tag = tag }

// Window 是 App 碰真窗口的几样：聊天页要的（在不在前台、发通知、撤通知，见 chatpage.Window），和系统按钮。
type Window interface {
	chatpage.Window
	// ButtonsOverDark 让系统的最小化、最大化、关闭按钮按深色底画（on，看大图时），或回到跟着主题。
	ButtonsOverDark(on bool)
	// SetTheme 同步应用外观（nil 跟随系统、false 浅色、true 深色），让系统标题栏按钮与原生菜单跟着换深浅。
	SetTheme(dark *bool)
}

// noWindow 是窗口起来之前的：总在前台，不发通知，系统按钮不管。
// Note 是一条系统通知（chatpage.Note）。
type Note = chatpage.Note

type noWindow struct{}

func (noWindow) Foreground() bool { return true }
func (noWindow) Visible() bool    { return true }
func (noWindow) Notify(Note)      {}
func (noWindow) Withdraw(string)  {}
func (noWindow) NewWebView(mygo.WebViewOptions) (*mygo.WebView, error) {
	return nil, errors.ErrUnsupported
}
func (noWindow) ButtonsOverDark(bool) {}
func (noWindow) SetTheme(*bool)       {}

type notice struct {
	title, message string
	open           bool
}

// New 建窗口的状态。run 把要等设备的事放到后台，post 把结果交回主线程（窗口的 Update）。
func New(h *hub.Hub, run, post func(func())) *App {
	return newApp(h, run, post, chatpage.OSSystem{}, chatpage.SystemTempImages())
}

// newApp 同 New，碰系统经 sys，图片的临时文件写在 tempImages（测试给假的和测试的临时目录）。
func newApp(h *hub.Hub, run, post func(func()), sys chatpage.System, tempImages string) *App {
	a := &App{hub: h, run: run, post: post, now: time.Now, sys: sys, Window: noWindow{}, Language: &memoryLanguage{},
		About: defaultAbout(h)}
	a.chat = chatpage.New(h, run, post, func() time.Time { return a.now() }, chatShell{a}, sys, tempImages)
	h.OnAlert(a.chat.Alert)
	a.loadLayout()
	if id := h.Backend(); id != "" && !h.Off(id) && (h.HostCount() == 1 || !h.AllHosts()) {
		a.startupDevice = id
	}
	return a
}

// Go 在后台跑 work，它返回的函数交回主线程跑。
func (a *App) async(work func() func()) {
	a.run(func() {
		apply := work()
		a.post(apply)
	})
}

// SetVisible 同步窗口当前是否可见，不可见时暂停所有循环指示动画排帧。
func (a *App) SetVisible(visible bool) { widget.SetAnimationsPaused(!visible) }

// SetFocused 同步窗口当前是否聚焦，失焦时将循环指示动画切到低频节拍。
func (a *App) SetFocused(focused bool) { widget.SetAnimationsSlow(!focused) }

// DiagOpen 报告当前是否正显示诊断页，供日志变更回调判断是否需要触发界面重绘（并发安全）。
func (a *App) DiagOpen() bool { return a.diagOpen.Load() }

// Close 退出窗口时清理聊天页持有的沙盒预览器、看大图与本地预览服务。
func (a *App) Close() {
	if a.chat != nil {
		a.chat.Close()
	}
}

// View 是窗口的内容：黑白灰配色（跟着系统的深浅色），左边侧栏（能拖宽、能收起，layout.go），右边是在看的那一页。
func (a *App) View(c *ui.Context) {
	c.SetTheme(widget.Theme(a.dark(widget.SystemDark(c))))
	c.SetMenuPresentation(ui.PopoverMenus)
	widget.SetTranslucent(a.hub.Settings().Translucent())
	a.SetVisible(a.Window.Visible())
	a.SetFocused(a.Window.Foreground())
	a.diagOpen.Store(a.page == pageDiag)
	a.applyZoom(c)
	a.startComposer()
	a.chat.Sync()
	a.chat.SaveDraftsWhenDue(c)
	// 上一帧还在后台任务面板、这一帧离开了：面板里点开的任务页一起关掉（chatpage 的 LeftTasks）
	if a.shown == pageTasks && a.page != pageTasks {
		a.chat.LeftTasks()
	}
	a.shown = a.page
	k := widget.Of(c)
	a.shortcuts(c)
	a.frame(c, func() {
		main := ui.Column(c).Fill().Background(k.Window)
		if a.page != pageHome {
			main.Background(k.Page)
		}
		main.Children(func() {
			switch {
			case a.page == pageSettings:
				a.settingsPage(c)
			case a.page == pageDevices:
				a.devicesPage(c)
			case a.page == pageDevice:
				a.devicePage(c)
			case a.page == pageAbout:
				a.aboutPage(c)
			case a.page == pageDiag:
				a.diagPage(c)
			case a.page == pageTasks:
				a.chat.TasksPanel(c) // 后台任务面板（chatpage 的 alltasks.go）
			case chatOpen(a.chat):
				a.chat.View(c)
			default:
				a.home(c)
				widget.DragStrip(c)
			}
			a.updateBar(c)
		})
	})
	a.searchDialog(c)
	a.sessionDialogs(c)
	a.noticeDialog(c)
	a.viewImages(c)
}

// SaveDrafts 马上把正显示的对话的草稿存盘，等写完才返回（关窗口时，见 chatpage 的 SaveDrafts）。
func (a *App) SaveDrafts() { a.chat.SaveDrafts() }

// viewImages 画开着的看大图（chatpage），关上了丢掉。看大图是黑底：开着时系统按钮画浅色字形，关上后回到跟着主题（只在变了时交代）。
func (a *App) viewImages(c *ui.Context) {
	if on := a.chat.ViewImages(c); on != a.buttonsOverDark {
		a.buttonsOverDark = on
		a.Window.ButtonsOverDark(on)
	}
}

func (a *App) open(page string) {
	a.clearSelection()
	a.page = page
	a.diagOpen.Store(page == pageDiag)
	switch page {
	case pageSettings:
		a.startSettings()
	case pageDevices:
		a.startAdding()
	case pageDevice:
		a.startEditing()
	case pageDiag:
		a.startDiag()
	}
}

// 启动时等已连接的设备给出默认工具和目录，再进入新对话。设备返回前，
// 用户已经找会话、换设备或离开首页时，不能用空白对话抢走原来的页面和焦点。
func (a *App) startComposer() {
	id := a.startupDevice
	if id == "" {
		return
	}
	h := a.hub
	if a.page != pageHome || a.layout.panel != nil || a.layout.searchOpen || a.layout.expanded ||
		a.ops.selecting() || a.ops.archived || a.query != "" || h.ForegroundID() != "" ||
		h.Backend() != id || h.Off(id) || h.HostCount() > 1 && h.AllHosts() {
		a.startupDevice = ""
		return
	}
	if !a.Window.Visible() {
		return
	}
	if _, ready := h.CoreSettings(id); !ready {
		return
	}
	a.startupDevice = ""
	a.newChat()
}

func (a *App) home(c *ui.Context) {
	k := widget.Of(c)
	ui.Column(c).Fill().Center().Gap(14).Padding(32).Children(func() {
		brand(c, 56)
		ui.Text(c, "Zeta").FontSize(widget.SizeHeadlineM + 4).FontWeight(widget.WeightStrong).TextColor(k.Text)
		if a.hub.HostCount() > 0 {
			widget.PrimaryButton(c, locales.EmptyChatTitle()).OnClick(a.newChat).Margin(8, 0, 0, 0)
			return
		}
		ui.Text(c, locales.DevicesFooter()).FontSize(widget.SizeBodyS).LineHeight(1.5).TextColor(k.Secondary).MaxWidth(420).
			TextAlign(ui.Center)
		widget.PrimaryButton(c, locales.SettingsAddDevice()).OnClick(func() { a.open(pageDevices) }).Margin(8, 0, 0, 0)
	})
}

func brand(c *ui.Context, size float32) {
	k := widget.Of(c)
	deep := k.Primary.Mix(k.OnPrimary, 0.12)
	widget.Surface{
		Shape:    widget.Rounded(size * 0.29),
		Gradient: ui.LinearGradient{From: k.Primary, To: deep, Angle: 180},
	}.Paint(ui.Box(c)).Size(size, size).Center().Shrink(0).Children(func() {
		ui.Icon(c, widget.IconBrand).Size(size*0.78, size*0.78).TextColor(k.OnPrimary)
	})
}

func (a *App) say(title, message string) {
	a.notice = &notice{title: title, message: message, open: true}
}

func (a *App) noticeDialog(c *ui.Context) {
	n := a.notice
	if n == nil {
		return
	}
	widget.Alert(c, &n.open, n.title, n.message, widget.Action{Label: locales.CommonGotIt(), Style: widget.Recommend})
	if !n.open {
		a.notice = nil
	}
}

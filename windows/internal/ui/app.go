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
	"github.com/dzshzx/Zeta/windows/internal/ui/diag"
	"github.com/dzshzx/Zeta/windows/internal/ui/harnesscfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 主区域显示哪一页。
const (
	pageHome     = ""
	pageSettings = "settings"
	pageDevices  = "devices" // 添加远程设备
	pageDevice   = "device"  // App.device 那一台
	pageAbout    = "about"
	pageDiag     = "diag"  // 诊断：Zeta 的运行日志、环境，各台设备上核心与工具的日志
	pageTasks    = "tasks" // 全局「进行中」对话面板（chatpage 的 alltasks.go）
)

// App 是窗口的状态：中枢，和界面自己的（在看哪一页、对话框、输入框里的字）。
type App struct {
	navigation    desktopHistory
	startupDevice string // 启动时已明确选定的设备，第一屏打开后清空。
	hub           *hub.Hub
	run           func(func()) // 在后台跑
	post          func(func()) // 交回主线程跑（窗口的 Update）
	now           func() time.Time

	page     string
	device   string // pageDevice 时看的那台
	shown    string // 上一帧显示的主区域页面，离开设备添加/探测页时取消异步操作
	diagOpen atomic.Bool
	mounted  bool

	cfg  *harnesscfg.Page // 设备页上那台的工具配置
	acct *uiacct.Page     // 账号与额度页
	diag *diag.Page       // 诊断页，打开时建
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

	notice   *notice // 弹出的结果
	add      adding
	edit     editing
	chat     *chatpage.Page                  // 聊天页：聊天窗格、进行中对话面板、草稿、看大图（chatpage）
	query    string                          // 侧栏搜索框里的字
	ops      sessionOps                      // 侧栏的会话操作（sessionops.go）
	sideList *ui.ListElement[string, string] // 侧栏的会话列表
	sort     sidebarSort                     // 侧栏的实时让位拖动排序（sidebarsort.go）
	layout   layout                          // 侧栏的宽度、收起（layout.go）
	zoom     int                             // 界面缩放的百分数（zoom.go）

	// sys 是碰这台电脑的系统的几样（选文件、保存对话框、默认应用、资源管理器，chatpage 的 System）；New 给真的，测试里换掉。
	sys chatpage.System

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
// Note 与 NotifyAction 是系统通知类型别名（chatpage.Note / chatpage.NotifyAction）。
type Note = chatpage.Note
type NotifyAction = chatpage.NotifyAction

const (
	NotifyActionApprove = chatpage.NotifyActionApprove
	NotifyActionDeny    = chatpage.NotifyActionDeny
)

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

// DiagOpen 报告当前是否正显示诊断页，供日志变更回调判断是否需要触发界面重绘（并发安全）。
func (a *App) DiagOpen() bool { return a.diagOpen.Load() }

// Close 退出窗口时清理聊天页和看大图持有的预览资源。
func (a *App) Close() {
	a.cancelAdding()
	a.cancelDeviceProbe()
	if a.chat != nil {
		a.chat.Close()
	}
}

// View 是窗口的内容：黑白灰配色（跟着系统的深浅色），左边侧栏（能拖宽、能收起，layout.go），右边是在看的那一页。
func (a *App) View() { viewstate.Mount(a.window) }

func (a *App) window() {
	c := ui.Current()
	a.mounted = true
	ui.OnCleanup(func() { a.mounted = false })
	c.SetMenuPresentation(ui.PopoverMenus)
	viewstate.BeforeRefresh(a.syncModel)
	ui.Watch(viewstate.Bind(func() int {
		return themeOf(a.hub.Settings().Dark())
	}), func(choice, _ int) {
		if choice == 0 {
			c.SetThemes(widget.Theme(false), widget.Theme(true))
		} else {
			c.SetTheme(widget.Theme(choice == 2))
		}
	})
	a.shortcuts()
	// 页面在挂载时取色板，切换深浅色时重新应用。
	ui.DynamicOn(func() bool { return widget.SystemDark(c) }, func(bool) {
		a.frame(a.mainPage)
	})
	a.searchDialog()
	a.sessionDialogs()
	ui.DynamicOn(viewstate.Bind(func() *notice {
		if a.notice != nil && a.notice.open {
			return a.notice
		}
		return nil
	}), func(n *notice) {
		if n != nil {
			widget.Alert(&n.open, n.title, n.message, widget.Action{Label: locales.CommonGotIt(), Style: widget.Recommend})
		}
	})
	a.chat.ViewImages(func(on bool) { a.Window.ButtonsOverDark(on) })
}

// Refresh 在窗口的 Update 回调里通知界面。窗口创建前或关闭后收到的结果已留在中枢。
func (a *App) Refresh() {
	if a.mounted {
		viewstate.Refresh()
	}
}

func (a *App) syncModel() {
	widget.SetTranslucent(a.hub.Settings().Translucent())
	widget.SetAnimationsPaused(!a.Window.Visible())
	widget.SetAnimationsSlow(!a.Window.Foreground())
	a.diagOpen.Store(a.page == pageDiag)
	a.applyZoom()
	a.startComposer()
	if p := a.layout.panel; p != nil {
		a.syncPanel(p)
	} else {
		a.syncSidebarQuery()
	}
	a.chat.SetHidden(a.page != pageHome || (a.layout.narrow && !a.layout.sidebarHidden()))
	a.chat.Sync()
	a.hub.SetWindowFocused(a.Window.Visible() && a.Window.Foreground())
	cur := a.currentSession()
	curKey := ""
	if cur.ID != "" {
		curKey = hub.Key(cur)
	}
	if curKey != a.layout.lastCurrentKey {
		a.layout.lastCurrentKey = curKey
		if curKey != "" {
			a.revealSession(cur)
		}
	}
	a.syncDesktopHistory()
	a.syncSettingsModels()
	a.chat.SaveDraftsWhenDue()
	if a.shown == pageDevices && a.page != pageDevices {
		a.cancelAdding()
	}
	if a.shown == pageDevice && a.page != pageDevice {
		a.cancelDeviceProbe()
	}
	a.shown = a.page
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

func (a *App) mainPage() {
	k := widget.Of()
	// 内容区与左侧导航、顶栏之间只保留一条细边，右侧贴着窗口。
	panel := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip))
	widget.Surface{Shape: widget.Shape{Radii: [4]float32{widget.RadiusCard, 0, 0, widget.RadiusCard}}, Edge: k.Text.Alpha(.07)}.Paint(panel)
	panel.Style(s.Background(viewstate.Bind(func() s.Color {
		if a.page == pageHome {
			return k.Window
		}
		return k.Page
	}))).Children(func() {
		type route struct {
			page, device string
			chat         bool
		}
		ui.DynamicOn(viewstate.Bind(func() route {
			return route{a.page, a.device, a.page == pageHome && chatOpen(a.chat)}
		}), func(r route) {
			switch r.page {
			case pageSettings:
				a.settingsPage()
			case pageDevices:
				a.devicesPage()
			case pageDevice:
				a.devicePage()
			case pageAbout:
				a.aboutPage()
			case pageDiag:
				a.diagPage()
			case pageTasks:
				a.chat.TasksPanel() // 全局「进行中」对话面板（chatpage 的 alltasks.go）
			default:
				if r.chat {
					a.chat.View()
				} else {
					a.home()
				}
			}
		})
		a.updateBar()
	})
}

// SaveDrafts 马上把正显示的对话的草稿存盘，等写完才返回（关窗口时，见 chatpage 的 SaveDrafts）。
func (a *App) SaveDrafts() { a.chat.SaveDrafts() }

func (a *App) open(page string) {
	a.clearSelection()
	if a.page == pageDevices && page != pageDevices {
		a.cancelAdding()
	}
	if a.page == pageDevice && page != pageDevice {
		a.cancelDeviceProbe()
	}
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

func (a *App) home() {
	k := widget.Of()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(14), s.Padding(32)).Children(func() {
		brand(56)
		ui.Text("Zeta").Style(s.FontSize(widget.SizeHeadlineM+4), s.FontWeight(s.Weight(widget.WeightStrong)), s.TextColor(k.Text))
		ui.Show(viewstate.Bind(func() bool { return a.hub.HostCount() == 0 }), func() {
			ui.Text(locales.DevicesFooter()).Style(s.FontSize(widget.SizeBodyS), s.LineHeight(1.5), s.TextColor(k.Secondary), s.MaxWidth(420), s.TextAlign(s.Center))
			widget.PrimaryButton(locales.SettingsAddDevice()).Style(s.Margin(8, 0, 0, 0)).OnClick(viewstate.Action(func() { a.open(pageDevices) }))
		}, func() {
			widget.PrimaryButton(locales.EmptyChatTitle()).Style(s.Margin(8, 0, 0, 0)).OnClick(viewstate.Action(a.newChat))
		})
	})
}

func brand(size float32) {
	k := widget.Of()
	deep := k.Primary.Mix(k.OnPrimary, 0.12)
	widget.Surface{
		Shape:    widget.Rounded(size * 0.29),
		Gradient: ui.LinearGradient{From: k.Primary, To: deep, Angle: 180},
	}.Paint(ui.Box()).Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Icon(widget.IconBrand).Style(s.Width(size*0.78), s.Height(size*0.78), s.TextColor(k.OnPrimary))
	})
}

func (a *App) say(title, message string) {
	a.notice = &notice{title: title, message: message, open: true}
}

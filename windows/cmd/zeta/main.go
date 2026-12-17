// Command zeta 是 Zeta 的 Windows 桌面版：经 SSH 用远程设备上的 Claude Code（见 docs/desktop.md）。
package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/assets/helperbin"
	"github.com/dzshzx/Zeta/hub/host"

	// 界面的文字表：注册后 mygo 的语言就是简体中文（源语言）和英文，它自带的文字（菜单、输入框菜单）跟着用同一种
	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/fonts"
	_ "github.com/dzshzx/Zeta/windows/internal/locales"
	zui "github.com/dzshzx/Zeta/windows/internal/ui"
	"github.com/dzshzx/Zeta/windows/internal/ui/about"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/dzshzx/Zeta/windows/internal/update"
	"github.com/dzshzx/Zeta/windows/internal/wintoast"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	// 只跑一个：关了窗口的 Zeta 还在托盘里跑，再打开一次是把它的窗口叫回来（OnSecondInstance），不另起一个
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	// 换了界面语言（设置里改，或跟随的系统语言变了）：开着的连接都把新语言报给核心，核心之后的应答用它。
	// 写连接可能卡在网络上，不占主线程
	mygo.App.OnLocaleChanged(func(string) { go hostlink.IntroduceAll() })
	dir, err := settings.Dir()
	if err != nil {
		log.Fatalf("zeta: 找不到放设置的目录：%v", err)
	}
	// 界面程序没有控制台：标准库 log 的输出（各处出岔子时的 log.Printf）记进设置目录 diag 下的运行日志，诊断页能看、
	// 诊断包里带着；崩溃时的调用栈另写进同一目录的 crash.log
	diagDir := filepath.Join(dir, "diag")
	runLog := runlog.Open(diagDir, nil)
	log.SetFlags(0)
	log.SetOutput(runLog)
	keepCrashes(diagDir)
	version := appversion.Current()
	toastID := wintoast.IdentityFor(version.Release())
	_ = wintoast.SetProcessAUMID(toastID.AUMID)
	runLog.Add(runlog.Info, runlog.App, "Zeta "+version.Name+" 启动")
	fatal := func(err error) {
		runLog.Add(runlog.Error, runlog.App, "启动失败："+err.Error())
		os.Exit(1)
	}
	prefs, err := settings.Load(dir)
	if err != nil {
		log.Printf("zeta: %v", err)
	}
	config := sshlink.NewOpenSSH()
	helper, err := host.LoadProgram(helperbin.Read, hostlink.ZetaHelper)
	if err != nil {
		fatal(err)
	}
	devices := host.NewDevices(config, helper)
	devices.Device = host.ThisDevice()

	// 后台 goroutine 的结果经窗口的 Update 回到主线程，改完重画；窗口就绪前先暂存，就绪后按序排空
	var uiPost poster
	post := uiPost.post
	run := func(f func()) { go f() }
	h := hub.New(prefs, hub.Ports{Conn: devices, Files: devices, SSHConfig: config}, run, post)
	app := zui.New(h, run, post)
	// 自动更新：只有正式版查（Updater.Enabled），关于页能下载安装
	updater := &update.Updater{
		Version: version,
		Source:  &update.Client{UserAgent: "Zeta-Desktop/" + version.Name},
		Dir:     update.DownloadDir(dir),
		Install: update.Installer{Log: filepath.Join(diagDir, "msi-install.log")}.Install,
		Prefs:   prefs,
	}
	app.About = &about.Page{Version: version, Updates: updater, Prefs: prefs}
	// 诊断页的运行日志和环境；诊断包里带上 Windows 版本和 diag 下的文件（运行日志、崩溃记录、安装记录）
	app.DiagEnv = osLines
	app.DiagDir = diagDir
	app.RunLog = runLog
	var toastMgr atomic.Pointer[wintoast.Manager]
	var toastClosed atomic.Bool
	closeToasts := func() {
		toastClosed.Store(true)
		if m := toastMgr.Swap(nil); m != nil {
			_ = m.Close()
		}
	}
	mygo.App.WhenReady(func() {
		fonts.Register()
		// mygo 的 App.Run 开头会把崩溃输出改到它自己的日志目录；就绪后再接回设置目录的 diag/crash.log
		// （App.Run 开头到就绪之间的崩溃会写进 mygo 自己的日志目录）。
		keepCrashes(diagDir)
		// 启动时先把已保存的外观同步给 mygo，系统窗口按钮和原生菜单才和界面深浅一致。
		if dark, set := prefs.Dark(); set {
			mygo.Theme.SetSource(themeSource(&dark))
		} else {
			mygo.Theme.SetSource(mygo.ThemeSystem)
		}
		// 界面画出来之前先铺窗口底色，打开时不闪一下白。没有系统标题栏：侧栏和各页的顶栏就是标题栏，
		// 系统自己的最小化、最大化、关闭按钮浮在右上角，和顶栏一样高（见 widget/titlebar.go）。窗口的位置、大小、
		// 最大化记在 StateKey 下，下次打开时照旧；1280×860 只是第一次打开的大小。标题（任务栏、Alt+Tab 里的名字）测试版是 Zeta Dev
		win := mygo.NewWindow(mygo.WindowOptions{Title: version.AppName(), Width: 1280, Height: 860, MinWidth: 720, MinHeight: 480,
			StateKey: "main", BackgroundColor: windowBackground(prefs), TitleBarStyle: mygo.TitleBarHidden,
			TitleBarHeight: widget.DesktopBarHeight, Content: ui.View(app.View)})
		uiPost.attach(func(fn func()) {
			win.Update(func() {
				fn()
				app.Refresh()
			})
		})
		// 关窗口只是藏到托盘，后台照旧连着、发通知；托盘右键「退出」才退出（tray.go）。藏起来或真关时，
		// 没存的草稿马上存盘（平时输入停下约一秒才存），拖过的侧栏宽度也存上
		bg := &background{win: win, version: version}
		bg.start()
		win.OnClose(func(e *mygo.CloseEvent) {
			app.SaveDrafts()
			app.SaveLayout()
			if bg.hideOnClose() {
				e.PreventDefault()
				win.Hide()
			} else {
				app.Close()
			}
		})
		mygo.App.OnSecondInstance(func(args []string, _ string) {
			// Windows COM LocalServer32 唤起带 -Embedding 时不强拉主窗口抢焦点。
			if wintoast.HasEmbeddingArg(args) {
				return
			}
			bg.show()
		})
		// 回答完了或等待确认而窗口不在前台时发通知：后台异步初始化 WinRT Toast（含快捷按钮），不阻塞主窗口首屏展示；
		// 初始化完成前或系统不支持时自动回退到 mygo 托盘气泡。
		var screenLocked atomic.Bool
		app.Window = desktopWindow{win: win, show: bg.show, post: post, locked: &screenLocked, toasts: &toastMgr}
		run(func() {
			toasts := wintoast.NewManager(toastID, wintoast.NewNativeBackend(), mygoFallback{show: bg.show, post: post}, wintoast.Callbacks{
				OnOpen: func(open func()) {
					post(func() {
						bg.show()
						if open != nil {
							open()
						}
					})
				},
				OnFallbackOpen: func() { post(bg.show) },
			}, log.Printf)
			if toastClosed.Load() {
				_ = toasts.Close()
				return
			}
			toastMgr.Store(toasts)
			if toastClosed.Load() {
				if m := toastMgr.Swap(nil); m != nil {
					_ = m.Close()
				}
			}
		})
		// 显隐、焦点和锁屏都改变动画节拍及设备负载轮询，统一在窗口的下一次更新读取。
		refresh := func() { win.Update(app.Refresh) }
		win.OnShow(refresh)
		win.OnHide(refresh)
		win.OnMinimize(refresh)
		win.OnRestore(refresh)
		win.OnFocus(refresh)
		win.OnBlur(refresh)
		mygo.Power.OnLockScreen(func() {
			screenLocked.Store(true)
			refresh()
		})
		mygo.Power.OnUnlockScreen(func() {
			screenLocked.Store(false)
			refresh()
		})
		app.Language = mygoLanguage{}
		// 更新的状态在后台变：重画；查到新版本时窗口底部提示；安装程序起好后退出
		updater.Changed = refresh
		updater.Notify = func(version string) { post(func() { app.ShowUpdate(version) }) }
		updater.Exit = func() { win.Update(mygo.App.Quit) }
		// 运行日志记了新的一条：仅诊断页打开时才触发重画，避免平时日志和 MYGO_FRAME_STATS 引发循环重绘
		runLog.OnChange(func() {
			if app.DiagOpen() {
				refresh()
			}
		})
		h.Start()
		updater.Start()
	})
	// 退出时反注册 COM Toast 激活类厂（排在 exitWhenSessionEnds 之前，保证关机/升级时也能跑完）。
	mygo.App.OnQuit(closeToasts)
	defer closeToasts()
	// 最后注册：系统结束会话时等别的退出回调都跑完再结束进程（endsession.go）
	exitWhenSessionEnds(func(s string) { runLog.Add(runlog.Info, runlog.App, s) })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// windowBackground 是窗口在界面画出来之前的底色：设置里选了浅色或深色就照它，没选时跟着系统（同 widget.Colors.Window）。
func windowBackground(prefs *settings.Settings) string {
	if dark, set := prefs.Dark(); set {
		return widget.WindowBackground(&dark)
	}
	return widget.WindowBackground(nil)
}

const crashLimit = 1 << 20

// keepCrashes 让程序崩溃（没接住的 panic、运行时的致命错误）时的调用栈追加到 dir 下的 crash.log：界面程序没有控制台，
// 不接时这些就丢了。打不开时不管。
func keepCrashes(dir string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, "crash.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(path); err == nil && st.Size() > crashLimit {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return
	}
	defer f.Close() // SetCrashOutput 自己留着一份
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
}

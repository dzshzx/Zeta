package main

import (
	"errors"
	"log"
	"strings"
	"sync/atomic"
	"unicode/utf16"

	zui "github.com/dzshzx/Zeta/windows/internal/ui"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/dzshzx/Zeta/windows/internal/wintoast"
	"github.com/egoist/mygo"
)

// Windows Shell_NotifyIcon (NOTIFYICONDATAW) 字段的可用 UTF-16 码元上限（各留 1 个终止零）。
const (
	winNotifyMaxTitleUTF16 = 63
	winNotifyMaxBodyUTF16  = 255
)

type desktopWindow struct {
	win    *mygo.Window
	show   func()
	post   func(func())
	locked *atomic.Bool
	toasts *atomic.Pointer[wintoast.Manager]
}

func (w desktopWindow) Foreground() bool { return w.win.IsFocused() }
func (w desktopWindow) Visible() bool {
	return w.win.IsVisible() && !w.win.IsMinimized() && (w.locked == nil || !w.locked.Load())
}

// Notify 发系统通知：优先经 Windows 原生 WinRT Toast（支持「允许 / 拒绝」快捷按钮，按钮回调经 post 在后台执行不强拉主窗口）；
// 异步初始化完成前、系统不支持或发送失败时自动降级到 mygo 托盘气泡。同步投递保证之后的 Withdraw 严格排在后面。
func (w desktopWindow) Notify(n zui.Note) {
	req := toToastRequest(n, w.post)
	if w.toasts != nil {
		if mgr := w.toasts.Load(); mgr != nil {
			mgr.Show(req)
			return
		}
	}
	mygoFallback{show: w.show, post: w.post}.Show(req)
}

// Withdraw 撤掉编号 id 的通知：优先通过 WinRT ToastNotificationHistory 撤回，必要时同时撤回回退的 mygo 气泡。
func (w desktopWindow) Withdraw(id string) {
	if w.toasts != nil {
		if mgr := w.toasts.Load(); mgr != nil {
			mgr.Withdraw(id)
			return
		}
	}
	mygoFallback{show: w.show, post: w.post}.Withdraw(id)
}

func toToastRequest(n zui.Note, post func(func())) wintoast.Request {
	req := wintoast.Request{
		ID:        n.ID,
		Title:     n.Title,
		Body:      n.Body,
		RequestID: n.RequestID,
		OnOpen:    n.Open,
	}
	if len(n.Actions) > 0 {
		req.Buttons = make([]wintoast.Button, 0, len(n.Actions))
		for _, act := range n.Actions {
			var actionID string
			switch act.ID {
			case zui.NotifyActionApprove:
				actionID = wintoast.ActionApprove
			case zui.NotifyActionDeny:
				actionID = wintoast.ActionDeny
			default:
				continue
			}
			if act.OnClick == nil {
				continue
			}
			onClick := act.OnClick
			req.Buttons = append(req.Buttons, wintoast.Button{
				ID:    actionID,
				Label: act.Label,
				OnClick: func() {
					if post != nil {
						post(onClick)
					} else {
						onClick()
					}
				},
			})
		}
	}
	return req
}

// mygoFallback 是 WinRT Toast 不可用或发送失败时的回退通知器（原 mygo Shell_NotifyIcon 托盘气泡）。
type mygoFallback struct {
	show func()
	post func(func())
}

func (f mygoFallback) Show(req wintoast.Request) {
	if !mygo.NotificationsSupported() {
		return
	}
	m := mygo.NewNotification(mygo.NotificationOptions{
		ID:    req.ID,
		Title: clipUTF16(req.Title, winNotifyMaxTitleUTF16),
		Body:  clipUTF16(req.Body, winNotifyMaxBodyUTF16),
	})
	m.OnClick(func() {
		if f.show != nil {
			f.show()
		}
		if req.OnOpen != nil && f.post != nil {
			f.post(req.OnOpen)
		}
	})
	if err := m.Show(); err != nil {
		log.Printf("zeta: 通知没发出去：%v", err)
	}
}

func (f mygoFallback) Withdraw(id string) {
	mygo.NewNotification(mygo.NotificationOptions{ID: id}).Close()
}

// NewWebView 在主线程上创建一个嵌入当前窗口的沙盒网页视图；不可用时返回错误。
func (w desktopWindow) NewWebView(opts mygo.WebViewOptions) (*mygo.WebView, error) {
	if w.win == nil {
		return nil, errors.ErrUnsupported
	}
	return w.win.NewWebView(opts)
}

// ButtonsOverDark：看大图是黑底，系统按钮画浅色字形；关上后回到跟着主题。
func (w desktopWindow) ButtonsOverDark(on bool) {
	if on {
		w.win.SetWindowButtonsTheme(mygo.ThemeDark)
	} else {
		w.win.SetWindowButtonsTheme(mygo.ThemeSystem)
	}
}

// SetTheme 把应用的外观选择同步给 mygo，让系统窗口按钮、原生菜单和窗口底色跟着换深浅。
func (w desktopWindow) SetTheme(dark *bool) {
	mygo.Theme.SetSource(themeSource(dark))
	_ = w.win.SetBackgroundColor(widget.WindowBackground(dark))
}

func themeSource(dark *bool) mygo.ThemeSource {
	if dark == nil {
		return mygo.ThemeSystem
	}
	if *dark {
		return mygo.ThemeDark
	}
	return mygo.ThemeLight
}

// mygoLanguage 是界面语言的选择（设置「常规」的「语言」）：mygo 选了就换（窗口重画、OnLocaleChanged），记在用户数据目录里下次照旧。
type mygoLanguage struct{}

func (mygoLanguage) Chosen() string    { return mygo.App.ChosenLocale() }
func (mygoLanguage) Choose(tag string) { mygo.App.SetLocale(tag) }

func clipUTF16(s string, maxUnits int) string {
	if maxUnits <= 0 || len(s) <= maxUnits {
		return s
	}
	used, cut := 0, -1
	for i, r := range s {
		n := utf16.RuneLen(r)
		if cut < 0 && used+n > maxUnits-1 {
			cut = i
		}
		used += n
		if used > maxUnits {
			return strings.TrimSpace(s[:cut]) + "…"
		}
	}
	return s
}

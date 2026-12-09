package main

import (
	"log"
	"strings"
	"sync/atomic"
	"unicode/utf16"

	zui "github.com/dzshzx/Zeta/windows/internal/ui"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
)

// Windows Shell_NotifyIcon (NOTIFYICONDATAW) 字段的可用 UTF-16 码元上限（各留 1 个终止零）。
const (
	winNotifyMaxTitleUTF16 = 63
	winNotifyMaxBodyUTF16  = 255
)

// desktopWindow 是界面碰的真窗口（ui.Window）；show 把它叫回来（藏在托盘里的也显示出来，见 tray.go）。
type desktopWindow struct {
	win    *mygo.Window
	show   func()
	locked *atomic.Bool
}

func (w desktopWindow) Foreground() bool { return w.win.IsFocused() }
func (w desktopWindow) Visible() bool {
	return w.win.IsVisible() && !w.win.IsMinimized() && (w.locked == nil || !w.locked.Load())
}

// Notify 发系统通知：点通知回到窗口，再在主线程上做 n.Open。界面在主线程上调它，就在主线程上发：mygo 在 Windows 上
// 当场把气泡交给系统（internal/windows/tray.go 的 ShowNotification 同步调 done，Show 不转事件循环），
// 这样之后的 Withdraw 一定在它后面，不会先撤后发、留下一条过时的。
func (w desktopWindow) Notify(n zui.Note) {
	if !mygo.NotificationsSupported() {
		return
	}
	m := mygo.NewNotification(mygo.NotificationOptions{
		ID:    n.ID,
		Title: clipUTF16(n.Title, winNotifyMaxTitleUTF16),
		Body:  clipUTF16(n.Body, winNotifyMaxBodyUTF16),
	})
	m.OnClick(func() {
		w.show()
		if n.Open != nil {
			w.win.Update(n.Open)
		}
	})
	if err := m.Show(); err != nil {
		log.Printf("zeta: 通知没发出去：%v", err)
	}
}

// Withdraw 撤掉编号 id 的通知：mygo 的 Close 按编号撤（Windows 上去掉显示它的那个通知区图标，气泡随之消失）。
func (w desktopWindow) Withdraw(id string) {
	mygo.NewNotification(mygo.NotificationOptions{ID: id}).Close()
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

// clipUTF16 按 UTF-16 码元上限截断字符串，保证停在完整 Unicode 码点边界并追加省略号。
func clipUTF16(s string, maxUnits int) string {
	if maxUnits <= 0 || len(utf16.Encode([]rune(s))) <= maxUnits {
		return s
	}
	if maxUnits == 1 {
		return "…"
	}
	var b strings.Builder
	used := 0
	limit := maxUnits - 1
	for _, r := range s {
		n := len(utf16.Encode([]rune{r}))
		if used+n > limit {
			break
		}
		b.WriteRune(r)
		used += n
	}
	return strings.TrimSpace(b.String()) + "…"
}

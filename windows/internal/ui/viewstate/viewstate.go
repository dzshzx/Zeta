// Package viewstate 把中枢和桌面版模型的更新通知交给当前窗口的 mygo 绑定。
// 窗口在主线程上处理一次操作后唤醒订阅者，各控件按自己的值决定是否更新。
package viewstate

import "github.com/egoist/mygo/ui"

type model struct {
	revision *ui.Signal[uint64]
	sync     func()
}

var windows = map[*ui.Context]*model{}

// Mount 在窗口的根视图登记更新信号，视图卸载时一并释放。
func Mount(view func()) {
	c := ui.Current()
	if windows[c] == nil {
		windows[c] = &model{revision: ui.NewSignal(uint64(0))}
		ui.OnCleanup(func() { delete(windows, c) })
	}
	view()
}

// Changes 在挂载视图时取得本窗口的更新信号。绑定稍后求值时可以直接读取。
func Changes() func() uint64 { return windows[ui.Current()].revision.Get }

// Bind 在收到模型更新时重读属性或视图的标识。
func Bind[T any](read func() T) func() T {
	changes := Changes()
	return func() T {
		changes()
		return read()
	}
}

// BeforeRefresh 同步窗口的当前会话，使控件读到这次操作后的模型。
// 挂载时先执行一次，之后在唤醒订阅者前执行。
func BeforeRefresh(sync func()) {
	windows[ui.Current()].sync = sync
	sync()
}

// Refresh 在主线程的事件回调里通知本窗口。窗口内容尚未挂载或已卸载时无需更新。
func Refresh() {
	if m := windows[ui.Current()]; m != nil {
		if m.sync != nil {
			m.sync()
		}
		m.revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// Action 在处理一次输入或后台结果后通知模型订阅者。
func Action(fn func()) func() {
	return func() {
		fn()
		Refresh()
	}
}

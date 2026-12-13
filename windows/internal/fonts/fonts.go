// Package fonts 管理桌面端随包内嵌的小米官方原版 MiSans 可变字体，独立成叶子包仅由桌面端入口引入，
// 避免下游测试二进制无谓链接 20 MB 字体资产。
package fonts

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

var registerOnce sync.Once

// Register 将内嵌的 MiSans VF 字体注册到 mygo 文字系统；无内嵌资源时静默跳过并回退系统字体。
func Register() {
	registerOnce.Do(func() {
		if len(misansFontData) == 0 {
			return
		}
		_ = ui.RegisterFont(misansFontData, "")
	})
}

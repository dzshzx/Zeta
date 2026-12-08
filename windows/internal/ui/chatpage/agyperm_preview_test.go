package chatpage

import (
	"image"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
)

// TestAgyPermPreviews 在设了 ZETA_PREVIEW_DIR 时把 Antigravity 对话的权限菜单（全部放行关着、开着、设置锁定）和
// 收起菜单时开着全部放行的输入栏画成 PNG（浅色、深色）；不设时只搭场景、不画。状态是推给中枢的 conv.state。
func TestAgyPermPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	looks := uitest.PreviewLooks(dir, uitest.Look{Lang: "zh-Hans", Dark: false}, uitest.Look{Lang: "zh-Hans", Dark: true})
	for _, scene := range []struct {
		name, allowAll string
		open           bool
	}{
		{"menu", `{"on":false,"locked":false}`, true},
		{"menu-allow-on", `{"on":true,"locked":false}`, true},
		{"menu-allow-locked", `{"on":true,"locked":true}`, true},
		{"composer-allow-on", `{"on":true,"locked":false}`, false},
	} {
		for _, look := range looks {
			i18n.SetLocaleFunc(nil)
			f := agyChat(t, scene.allowAll)
			if scene.open {
				f.click(t, "自动判断")
			}
			look.Speak(t, f.tt)
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(look.Dark)
			uitest.SettlePreview(f.tt, dir, 2*time.Second)
			f.tt.Frame()
			uitest.SavePreview(t, dir, "agy-chat-"+scene.name+"-"+look.Suffix()+".png", func() image.Image { return uitest.WithCaptionButtons(f.tt.Image(), look.Dark) })
		}
	}
}

package chatpage

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
)

// TestAgyPermPreviews 在设了 ZETA_PREVIEW_DIR 时把 Antigravity 对话的权限菜单（全部放行关着、开着、设置锁定）和
// 收起菜单时开着全部放行的输入栏画成 PNG（简体中文浅色）；不设时不画。状态是推给中枢的 conv.state。
func TestAgyPermPreviews(t *testing.T) {
	dir := os.Getenv("ZETA_PREVIEW_DIR")
	if dir == "" {
		t.Skip("ZETA_PREVIEW_DIR 没设，不画预览")
	}
	look := uitest.Looks[0]
	for _, scene := range []struct {
		name, allowAll string
		open           bool
	}{
		{"menu", `{"on":false,"locked":false}`, true},
		{"menu-allow-on", `{"on":true,"locked":false}`, true},
		{"menu-allow-locked", `{"on":true,"locked":true}`, true},
		{"composer-allow-on", `{"on":true,"locked":false}`, false},
	} {
		i18n.SetLocaleFunc(nil)
		f := agyChat(t, scene.allowAll)
		if scene.open {
			f.click(t, "自动判断")
		}
		look.Speak(t, f.tt)
		f.tt.SetTitleBar(uitest.WindowTitleBar)
		f.tt.SetDark(look.Dark)
		f.tt.Advance(2 * time.Second)
		f.tt.Frame()
		out, err := os.Create(filepath.Join(dir, "agy-chat-"+scene.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(out, uitest.WithCaptionButtons(f.tt.Image(), look.Dark)); err != nil {
			t.Fatal(err)
		}
		_ = out.Close()
	}
}

package chatpage

import (
	"image"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// TestHandoffPreviews 在设了 ZETA_PREVIEW_DIR 时把「别处运行」卡片的几种样子画成 PNG（浅色、深色）：
// 别的电脑经 SSH 开的终端里正在回答、另一台设备的 Zeta 测试版闲着、只知道在别处。
func TestHandoffPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	scenes := map[string]string{
		"handoff-terminal-busy": `"blocked":true,"occupant":{"status":"busy","waiting_for":null,"hands_over":false,"app":"terminal","device":"work-pc"}`,
		"handoff-zeta-idle":     `"blocked":true,"occupant":{"status":"idle","waiting_for":null,"hands_over":true,"app":"zeta-dev","device":"Xiaomi 17"}`,
		"handoff-local-waiting": `"blocked":true,"occupant":{"status":"waiting","waiting_for":"Bash","hands_over":true,"app":"terminal","local":true}`,
	}
	for name, state := range scenes {
		for _, look := range uitest.PreviewLooks(dir) {
			i18n.SetLocaleFunc(nil) // 场景按源语言的文字点控件，画之前再换语言
			dark := look.Dark
			f := newChatFixture(t)
			f.tt = ui.NewTester(f.view, uitest.PreviewWidth, 860)
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(dark)
			f.click(t, "修登录页")
			f.push(state)
			uitest.SettlePreview(f.tt, dir, 2*time.Second)
			f.tt.Frame()
			look.Speak(t, f.tt)
			f.tt.Frame()
			f.tt.Frame()
			uitest.SavePreview(t, dir, name+"-"+look.Suffix()+".png", func() image.Image { return uitest.WithCaptionButtons(f.tt.Image(), dark || f.shell.buttonsOverDark) })
		}
	}
}

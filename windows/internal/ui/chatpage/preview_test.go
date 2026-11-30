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

// previewCoreLang 是摆预览场景时假核心出字用的语言（核心按客户端的语言写好的字，比如 MCP 面板的小字），
// 和这次要画的样子一致；不画预览时为空，即源语言。
var previewCoreLang string

// TestPreviews 在设了 ZETA_PREVIEW_DIR 时把聊天页的几个场景（chatScenes）画成 PNG（简体中文浅色、深色，英文浅色），给人看样子；
// 不设时不画。窗口外壳是测试的 testShell（左边是简化的侧栏），整窗的样子看 ui 包的 TestPreviews。
func TestPreviews(t *testing.T) {
	dir := os.Getenv("ZETA_PREVIEW_DIR")
	if dir == "" {
		t.Skip("ZETA_PREVIEW_DIR 没设，不画预览")
	}
	for name, setup := range chatScenes {
		for _, look := range uitest.Looks {
			i18n.SetLocaleFunc(nil) // 场景按源语言的文字点控件，画之前再换语言
			previewCoreLang = look.Lang
			f := newChatFixture(t)
			setup(t, f)
			previewCoreLang = ""
			look.Speak(t, f.tt)
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(look.Dark)
			f.tt.Advance(2 * time.Second) // 列表跟到底部的动画走完
			f.tt.Frame()
			out, err := os.Create(filepath.Join(dir, name+"-"+look.Suffix()+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(out, uitest.WithCaptionButtons(f.tt.Image(), look.Dark)); err != nil {
				t.Fatal(err)
			}
			_ = out.Close()
		}
	}
}

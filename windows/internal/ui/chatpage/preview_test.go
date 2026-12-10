package chatpage

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
)

func init() {
	setupQueuedWork := func(t *testing.T, f *chatFixture, queuedJSON string) {
		f.newChat(t)
		started := now.Add(-6 * time.Second).UnixMilli()
		f.pushItems(fmt.Sprintf(`[{"kind":"user","id":"u1","text":"修一下排队和思考预览"},`+
			`{"kind":"work","id":"w1","steps":[`+
			`{"kind":"tool","id":"t1","name":"read_file","icon":"file","title":"读取 work.go","status":"success"},`+
			`{"kind":"tool","id":"t2","name":"run_command","icon":"terminal","title":"go test ./windows/...","status":"running","started_at":%d}`+
			`]}]`, started))
		f.push(`"busy":true,"queued":` + queuedJSON)
	}
	chatScenes["queue-strip-after-step"] = func(t *testing.T, f *chatFixture) {
		setupQueuedWork(t, f, `[{"uuid":"q-step","text":"先检查回归用例覆盖率","images":[],"files":[],"wait_mode":"after_step","can_cancel":true}]`)
	}
	chatScenes["queue-strip-non-cancellable"] = func(t *testing.T, f *chatFixture) {
		setupQueuedWork(t, f, `[{"uuid":"q-nc","text":"优先修并发竞态问题","images":[],"files":[],"wait_mode":"after_step","can_cancel":false}]`)
	}
	chatScenes["queue-strip-after-turn"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		for _, name := range []string{"turn", "permission", "permission-answered"} {
			f.replay(name)
		}
		lines := hubtest.Recorded("queued", "w1")
		for _, line := range lines[:len(lines)-1] {
			f.link().Push(line)
		}
		f.push(`"busy":true,"queued":[{"uuid":"q-turn","text":"整轮完成后再补充基准测试","images":[],"files":[],"wait_mode":"after_turn","can_cancel":true}]`)
	}
}

// previewCoreLang 是摆预览场景时假核心出字用的语言（核心按客户端的语言写好的字，比如 MCP 面板的小字），
// 和这次要画的样子一致；不画预览时为空，即源语言。
var previewCoreLang string

// TestPreviews 在设了 ZETA_PREVIEW_DIR 时把聊天页的几个场景（chatScenes）画成 PNG（简体中文浅色、深色，英文浅色），给人看样子；
// 不设时每个场景只按浅色中文搭一遍、不画。窗口外壳是测试的 testShell（左边是简化的侧栏），整窗的样子看 ui 包的 TestPreviews。
func TestPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	for name, setup := range chatScenes {
		for _, look := range uitest.PreviewLooks(dir) {
			i18n.SetLocaleFunc(nil) // 场景按源语言的文字点控件，画之前再换语言
			previewCoreLang = look.Lang
			f := newChatFixture(t)
			setup(t, f)
			previewCoreLang = ""
			look.Speak(t, f.tt)
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(look.Dark)
			uitest.SettlePreview(f.tt, dir, 2*time.Second) // 列表跟到底部的动画走完
			f.tt.Frame()
			uitest.SavePreview(t, dir, name+"-"+look.Suffix()+".png", func() image.Image { return uitest.WithCaptionButtons(f.tt.Image(), look.Dark) })
		}
	}
}

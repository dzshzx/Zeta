package chatpage

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestCompactDialogActions(t *testing.T) {
	t.Run("下载长路径", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.app.openDownloadConfirm(f.app.pane, "notes.txt", "/"+strings.Repeat("项目文档/", 80)+"notes.txt", "", 2048, 1024)
		tester.Refresh(f.tt)
		f.checkCompactAction(t, locales.PreviewOpenDirect())
	})
	t.Run("无效路径", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.attach(t, "输入路径")
		f.app.path.input = "/" + strings.Repeat("不存在的目录/", 60)
		tester.Refresh(f.tt)
		if f.app.path.result.problem == "" {
			t.Fatal("未显示路径错误")
		}
		f.checkCompactAction(t, "引用")
	})
}

func (f *chatFixture) checkCompactAction(t *testing.T, label string) {
	t.Helper()
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Resize(480, 320)
	uitest.CheckDialogButtons(t, f.tt, label, locales.CommonCancel())
	f.click(t, locales.CommonCancel())
}

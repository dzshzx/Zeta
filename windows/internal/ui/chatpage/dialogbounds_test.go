package chatpage

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestCompactDialogActions(t *testing.T) {
	t.Run("下载长路径", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.app.openDownloadConfirm(f.app.pane, "notes.txt", "/"+strings.Repeat("项目文档/", 80)+"notes.txt", 2048, true)
		tester.Refresh(f.tt)
		f.checkCompactAction(t, locales.PreviewDownloadAction())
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
	t.Run("恢复多文件", func(t *testing.T) {
		f := openedForActions(t)
		f.answers["conv.code_changes"] = `{"files":["a","b","c","d","e","f","g"],"insertions":12,"deletions":4}`
		_ = f.tt.RightClick("说慢点")
		if err := uitest.ChooseMenuItem(f.tt, "还原代码"); err != nil {
			t.Fatal(err)
		}
		f.tt.Frame()
		f.checkCompactAction(t, "还原")
	})
	t.Run("登录回调报错", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		m := f.fakeMCP()
		f.openMCPPanel(t)
		m.answers["conv.mcp_login"] = `{"auth_url":"https://auth.example/notion","callback_expected":true}`
		f.click(t, "登录")
		f.click(t, locales.McpLoginPlaceholder())
		f.tt.Type("http://localhost:5974/callback?code=" + strings.Repeat("bad", 50))
		m.fail["conv.mcp_login_callback"] = hubtest.Refuse("这个网址不是这次登录的", "errMcpFailed")
		f.click(t, "提交")
		f.see(t, "这个网址不是这次登录的")
		f.checkCompactAction(t, "提交")
	})
}

func (f *chatFixture) checkCompactAction(t *testing.T, label string) {
	t.Helper()
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Resize(480, 320)
	uitest.CheckDialogButtons(t, f.tt, label, locales.CommonCancel())
	f.click(t, locales.CommonCancel())
}

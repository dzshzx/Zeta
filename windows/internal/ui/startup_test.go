package ui

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

// 窗口初始化时就有配置好的设备，不同于首次启动后才添加。
func (f *chatFixture) reopen(t *testing.T) {
	t.Helper()
	f.app.Close()
	run := func(fn func()) { fn() }
	f.app = newTestApp(t, f.hub, run, run)
	f.tt = tester.New(t, f.app.View, uitest.WindowWidth, 860)
	f.tt.Frame()
}

func TestStartupComposerUsesConnectedDevice(t *testing.T) {
	f := newChatFixture(t)
	f.reopen(t)
	if f.hub.ForegroundID() != "" {
		t.Fatal("设备配置尚未返回就打开了新对话")
	}
	f.hub.ReceiveCoreSettings(f.id, sessionproto.DefaultCoreSettings("codex"))
	tester.Refresh(f.tt)
	f.tt.Frame()
	if f.hub.ForegroundID() == "" || !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatal("设备就绪后没有直接进入输入框")
	}
	f.tt.Type("先记下这句话")
	f.hub.ReceiveCoreSettings(f.id, sessionproto.DefaultCoreSettings("claude"))
	tester.Refresh(f.tt)
	opens := 0
	for _, call := range f.link().Took() {
		switch call.Method {
		case "conv.open":
			opens++
			if call.Str("harness") != "codex" {
				t.Fatalf("未采用设备的默认工具 %s", call.JSON())
			}
		case "conv.send":
			t.Fatal("启动就发送了消息")
		}
	}
	if opens != 1 {
		t.Fatalf("启动时打开了 %d 次对话", opens)
	}
	if msg, _ := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage()); msg.Value != "先记下这句话" {
		t.Fatalf("就绪后丢失草稿 %q", msg.Value)
	}
}

func TestStartupComposerLeavesSearchAlone(t *testing.T) {
	f := newChatFixture(t)
	f.reopen(t)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.hub.ReceiveCoreSettings(f.id, sessionproto.DefaultCoreSettings("codex"))
	tester.Refresh(f.tt)
	if f.hub.ForegroundID() != "" || !f.tt.Focused(locales.ShortcutSearch()) {
		t.Fatal("新对话中断了正在进行的搜索")
	}
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.opened() != "s1" {
		t.Fatal("启动后没有保留手动打开的会话")
	}
}

func TestStartupComposerAvoidsAmbiguousDevice(t *testing.T) {
	for _, tc := range []string{"已断开", "全部设备"} {
		t.Run(tc, func(t *testing.T) {
			f := newChatFixture(t)
			if tc == "已断开" {
				if err := f.hub.SetConnected(f.id, false); err != nil {
					t.Fatal(err)
				}
			} else {
				f.withHosts(t, "second")
				if err := f.hub.Settings().SetPaneAll(true); err != nil {
					t.Fatal(err)
				}
			}
			f.reopen(t)
			f.hub.ReceiveCoreSettings(f.id, sessionproto.DefaultCoreSettings("codex"))
			tester.Refresh(f.tt)
			if f.app.startupDevice != "" || f.hub.ForegroundID() != "" {
				t.Fatal("未明确选择可用设备时自动启动了对话")
			}
		})
	}
}

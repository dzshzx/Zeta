package ui

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// TestHeadersClearWindowButtons：系统按钮占着右上角时，聊天页的标题在聊天区左上角、不压到按钮，窗口窄了截断；
// 整页的顶栏也让出按钮。
func TestHeadersClearWindowButtons(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页") // 录好的那份带着核心报的标题
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	// 侧栏里也有正开着的这个会话、和顶栏同名，Find 会先找到侧栏那行：让列表里这条叫别的名字，找到的就只有顶栏的标题
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s1", Title: "侧栏里的名字", Updated: at(14)}}})
	tester.Refresh(f.tt)
	buttons := float32(uitest.WindowWidth) - uitest.WindowTitleBar.Right
	state, _ := f.app.chat.State()
	name := state.Title
	title, ok := f.tt.Find(name)
	if !ok {
		t.Fatalf("聊天页没有标题 %q", name)
	}
	if title.X+title.W > buttons {
		t.Fatalf("标题 %v 压到了系统按钮（从 %v 起）", title, buttons)
	}
	// 标题在聊天区左上角（照 Codex 客户端）
	if left := f.app.layout.width.Peek() + 20; title.X < left-2 || title.X > left+2 {
		t.Fatalf("标题从 %v 起，要从聊天区左边 %v 起", title.X, left)
	}

	long := strings.Repeat("把构建命令换成仓里的脚本", 6)
	f.push(`"title":"` + long + `"`)
	if title, ok = f.tt.Find(long); !ok {
		t.Fatal("聊天页没有长标题")
	}
	if title.X+title.W > buttons-widget.ButtonsGap {
		t.Fatalf("长标题 %v 没截断，压到了系统按钮（从 %v 起）", title, buttons)
	}
}

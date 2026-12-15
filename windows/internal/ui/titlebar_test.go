package ui

import (
	"math"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 系统按钮与菜单同排。会话标题在下一行，长标题在右侧操作区之前截断。
func TestHeadersClearWindowButtons(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页") // 录好的那份带着核心报的标题
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	// 侧栏里也有正开着的这个会话、和顶栏同名，Find 会先找到侧栏那行：让列表里这条叫别的名字，找到的就只有顶栏的标题
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{{ID: "s1", Title: "侧栏里的名字", Updated: at(14)}}})
	tester.Refresh(f.tt)
	// 当前侧栏行也有同名菜单，把鼠标移到正文。
	f.tt.MoveTo(ui.Point{X: 600, Y: 205})
	f.tt.Frame()
	actions, ok := f.tt.Find(locales.ChatActions())
	if !ok || actions.Y < widget.DesktopBarHeight {
		t.Fatalf("会话操作与系统标题栏重叠：%v", actions)
	}
	workspace, ok := f.tt.Find(locales.WsShow())
	if !ok || workspace.X+workspace.W > uitest.WindowWidth || workspace.X < uitest.WindowWidth-uitest.WindowTitleBar.Right || workspace.Y < widget.DesktopBarHeight {
		t.Fatalf("右侧按钮应在系统按钮下方：%v", workspace)
	}
	buttons := actions.X
	state, _ := f.app.chat.State()
	name := state.Title
	title, ok := f.tt.Find(name)
	if !ok {
		t.Fatalf("聊天页没有标题 %q", name)
	}
	if title.X+title.W > buttons || title.Y < widget.DesktopBarHeight || math.Abs(float64(title.Center().Y-actions.Center().Y)) > 2 {
		t.Fatalf("标题 %v 没有与操作区对齐（从 %v 起）", title, buttons)
	}
	// 标题在聊天区左上角（照 Codex 客户端）
	if left := f.app.layout.width.Peek() + 44; title.X < left-2 || title.X > left+2 {
		t.Fatalf("标题从 %v 起，要从聊天区左边 %v 起", title.X, left)
	}

	long := strings.Repeat("把构建命令换成仓里的脚本", 6)
	f.push(`"title":"` + long + `"`)
	if title, ok = f.tt.Find(long); !ok {
		t.Fatal("聊天页没有长标题")
	}
	if title.X+title.W > buttons-widget.ButtonsGap {
		t.Fatalf("长标题 %v 没截断，压到了会话操作按钮（从 %v 起）", title, buttons)
	}
}

func TestDesktopLayoutAtHighDPI(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Resize(1302, 802)
	f.tt.SetScale(1.75)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.click(t, "修登录页")
	f.push(`"title":"桌面布局","session":"s1","cwd":"/home/box/web","loading_history":false`)
	f.tt.Frame()
	for _, tc := range []struct {
		name string
		x, y float32
	}{
		{locales.SidebarCollapse(), 19, 17.5}, {locales.ShortcutSearch(), 228, 58}, {locales.CommonNewChat(), 130, 103.5},
		{locales.WsShow(), 1274, 58}, {locales.InspectorShow(), 1239, 58},
	} {
		r, ok := f.tt.Find(tc.name)
		if !ok || math.Abs(float64(r.Center().X-tc.x)) > 2 || math.Abs(float64(r.Center().Y-tc.y)) > 2 {
			t.Errorf("%s 坐标与预期不符：%v", tc.name, r)
		}
	}
	field, ok := f.tt.Find(locales.ComposerMessage())
	if !ok || math.Abs(float64(field.Center().X-781.5)) > 1 || math.Abs(float64(field.W-712)) > 1 {
		t.Errorf("输入框应居中，左右各留 12：%v", field)
	}
	f.click(t, "桌面布局")
	f.see(t, "/home/box/web", locales.ChatCopyFilePath())
	f.clickMenuItem(t, locales.ChatCopyFilePath())
	if f.tt.Clipboard() != "/home/box/web" {
		t.Fatalf("标题菜单没有复制当前会话目录")
	}
}

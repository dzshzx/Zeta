package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/coretest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

// 整条链路：设置页经 SSH（sshtest，命令在临时家目录里真跑 bash）起 zeta-helper serve 和核心，账号一行读一次账号列表，
// 进设备页、点进 Claude Code 的工具页读一次它的新对话默认（那边 ~/.claude/settings.json）。
func TestSettingsThroughServe(t *testing.T) {
	f := newCoreFixture(t, 1800)
	home := f.server.Home
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"model":"sonnet"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	f.click(t, "设置")
	r := f.hub.Remote(f.host.ID)
	f.until(t, "读到账号", func() bool { _, ok := r.AccountsFor("").State(); return ok || r.AccountsFor("").Problem() != "" })
	if p := r.AccountsFor("").Problem(); p != "" {
		t.Fatalf("账号没读成：%s", p)
	}
	f.app.device = f.host.ID
	f.app.open(pageDevice)
	f.app.openAccounts()
	f.until(t, "账号页", func() bool { return f.shows("尚未登录") }) // 临时家目录里没登录过

	// 连上时招呼里的主机名记下了：设备叫它
	x, _ := f.hub.Host(f.host.ID)
	if hostname, _ := os.Hostname(); x.Name() != hostname {
		t.Errorf("设备的名字 %q，主机名 %q", x.Name(), hostname)
	}
	f.clickButton(t, x.Name(), 0)
	// 新对话默认在工具页里：设备页的编程工具列表点进 Claude Code
	f.until(t, "设备页的编程工具列表", func() bool { return f.shows("命令行工具") })
	f.clickButton(t, "Claude Code", 0)
	f.until(t, "读到新对话默认", func() bool {
		return f.shows("Sonnet") || strings.Contains(strings.Join(f.tt.Texts(), "\n"), "读取失败")
	})
	f.see(t, "Sonnet", "新对话默认设置", "Claude Code 配置")
	f.notSee(t, "尚未读取到 Claude Code 的设置")
}

// coreFixture 是整条链路的测试窗口：连一台经 SSH 连的设备（coretest.Core），中枢和界面交回主线程的函数由 until 一个个跑。
type coreFixture struct {
	*fixture
	server *sshtest.Server
	host   sshlink.Host
	posts  chan func()
}

// newCoreFixture 建 1280×height 的窗口和它连的设备；还不连，测试点了什么才连。
func newCoreFixture(t *testing.T, height int) *coreFixture {
	t.Helper()
	core := coretest.NewCore(t)
	app := newTestApp(t, core.Hub, core.Run, core.Post)
	return &coreFixture{fixture: &fixture{hub: core.Hub, app: app, tt: tester.New(app.View, uitest.WindowWidth, height)},
		server: core.Server, host: core.Host, posts: core.Posts}
}

// until 跑交回主线程的函数、画帧，直到 done；90 秒没等到就失败。
func (f *coreFixture) until(t *testing.T, what string, done func() bool) {
	t.Helper()
	uitest.Until(t, f.tt, f.posts, what, 90*time.Second, done)
}

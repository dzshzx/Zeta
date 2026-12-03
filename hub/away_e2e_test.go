package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 界面退到后台（SetAway）经真的 SSH 连接和 serve 走一遍：中枢断开会话列表的订阅，设备那边给它订阅的 zeta-helper serve
// 跟着退出；回到前台重新订阅，又起一个。
func TestAwayEndsTheServeOnTheDevice(t *testing.T) {
	e := newE2E(t, "")
	h := e.hub
	h.Start()
	e.until(t, "订阅起来、设备上有 serve", func() bool { return h.Hosts()[0].Hostname != "" && len(serves(e.server.Home)) > 0 })

	h.SetAway(true)
	e.until(t, "退到后台后 serve 都退出", func() bool { return len(serves(e.server.Home)) == 0 })

	h.SetAway(false)
	e.until(t, "回到前台又起了 serve", func() bool { return len(serves(e.server.Home)) > 0 })
}

// 对话关了、界面还在眼前时对话连接留着（马上可能再开一个）；退到后台时这条没有对话在用的连接当场关掉，设备那边的 serve 随之退出。
func TestAwayClosesAChatConnLeftIdleEarlier(t *testing.T) {
	f := newChatFixture(t)
	h := f.hub
	h.Start()
	h.NewChat()
	link := f.link()
	h.CloseChat()
	if link == nil || link.Closed() {
		t.Fatalf("界面在眼前，对话连接不该关：%v", link)
	}
	h.SetAway(true)
	if !link.Closed() {
		t.Fatal("退到后台时没关闲着的对话连接")
	}
}

// serves 是 home 里装的 zeta-helper 跑着的 serve 进程（可执行文件在 home 下，第一个参数是 serve）。
func serves(home string) []string {
	var out []string
	procs, _ := filepath.Glob("/proc/[0-9]*")
	for _, p := range procs {
		exe, err := os.Readlink(p + "/exe")
		if err != nil || !strings.HasPrefix(exe, home+"/") || !strings.Contains(filepath.Base(exe), "zeta-helper") {
			continue
		}
		cmdline, err := os.ReadFile(p + "/cmdline")
		if args := strings.Split(string(cmdline), "\x00"); err == nil && len(args) > 1 && args[1] == "serve" {
			out = append(out, filepath.Base(p))
		}
	}
	return out
}

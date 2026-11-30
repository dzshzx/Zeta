package uitest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Core 是整条链路的测试里窗口连的那一台：经 SSH 连（sshtest，命令在临时家目录里真跑 bash），上面按内容哈希装
// zeta-helper 和 claude-switch。中枢和界面交回主线程的函数排进 Posts，Until 在测试的 goroutine 上一个个跑。
type Core struct {
	Server *sshtest.Server
	Host   sshlink.Host
	Hub    *hub.Hub
	Posts  chan func()
	// Run、Post 是中枢用的：在后台跑、交回主线程（排进 Posts）。窗口也用这两个。
	Run, Post func(func())
}

// NewCore 建那台设备和连它的中枢；还不连，测试点了什么才连。测试结束时停掉拉起的核心。
func NewCore(t *testing.T) *Core {
	t.Helper()
	helper := LoadProgram(t, hostlink.ZetaHelper)
	key := sshtest.NewKey(t)
	server := sshtest.Start(t, t.TempDir(), key.PublicKey())
	x := sshlink.Host{ID: "r-e2e", Target: "zeta@127.0.0.1:" + strconv.Itoa(server.Port), Home: server.Home,
		DefaultCwd: server.Home, Via: sshlink.ViaDirect, HostKey: sshlink.EncodeHostKey(server.HostKey.PublicKey())}
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetHosts([]sshlink.Host{x}); err != nil {
		t.Fatal(err)
	}
	devices := noSSHConfig{&host.Devices{Links: sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute),
		Helper: helper, Switch: LoadProgram(t, hostlink.ClaudeSwitch)}}
	posts := make(chan func(), 1000)
	run := func(f func()) { go f() }
	post := func(f func()) { posts <- f }
	t.Cleanup(func() { stopCore(server.Home, helper) })
	return &Core{Server: server, Host: x, Hub: hub.New(s, devices, run, post), Posts: posts, Run: run, Post: post}
}

// LoadProgram 是中枢内嵌的程序 name（hub/scripts/assets.sh 放好的）。
func LoadProgram(t *testing.T, name string) *hostlink.Program {
	t.Helper()
	program, err := host.LoadProgram(name)
	if err != nil {
		t.Fatal(err)
	}
	return program
}

// FakeClaude 把假 Claude（tools/fake-claude，script 是它的脚本相对测试包目录的路径）装成设备上的 claude，
// 按 scenario 一行一轮回话。
func (c *Core) FakeClaude(t *testing.T, script, scenario string) {
	t.Helper()
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("假 Claude 要 %s：%v", tool, err)
		}
	}
	fake, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(c.Server.Home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), fake, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "scenario.jsonl"), []byte(scenario), 0o644); err != nil {
		t.Fatal(err)
	}
}

// noSSHConfig 是测试用的真设备：这台电脑的 SSH 配置和私钥不去读（设备页打开时会列私钥），当作没有。
type noSSHConfig struct{ *host.Devices }

func (noSSHConfig) Keys() []string                 { return nil }
func (noSSHConfig) ConfigHosts() ([]string, error) { return nil, nil }

// stopCore 停掉测试里拉起的核心：它自己记在锁文件里的进程号（同 hub 的端到端测试）。
func stopCore(home string, program *hostlink.Program) {
	data, err := os.ReadFile(filepath.Join(home, ".cache", host.LinuxName, "core", program.Version+".lock"))
	if err != nil {
		return
	}
	if pid, _ := strconv.Atoi(strings.TrimSpace(string(data))); pid > 0 {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Signal(syscall.SIGTERM)
		}
	}
}

package hub

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/debiantest"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

const threeTurns = `{"steps":[{"text":"第一轮"}]}
{"steps":[{"text":"第二轮"}]}
{"steps":[{"text":"第三轮"}]}
`

func TestConversationViaDebianOpenSSH(t *testing.T) {
	e, d := newDebianE2E(t, threeTurns)
	e.openAndTurn(t, "remote-1", "第一轮")
	pid := e.hostedPid(t)
	masters := d.masters(t)
	if len(masters) != 1 {
		t.Fatalf("ControlMaster 主连接应有一条，实际 %v", masters)
	}
	clients := d.clients(t)
	if len(clients) == 0 {
		t.Fatal("测试进程底下没有 ssh 客户端：对话没走 Debian 的 OpenSSH")
	}
	dialed := e.server.Dialed()

	for _, p := range clients {
		_ = syscall.Kill(p, syscall.SIGTERM)
	}
	e.until(t, "掐断 ssh 以后重新打开", func() bool { return e.reopened(2) })
	e.turn(t, "remote-2", "第二轮")
	if got := e.hostedPid(t); got != pid {
		t.Fatalf("掐断 ssh 后托管进程换了（%d → %d）", pid, got)
	}
	if got := d.masters(t); len(got) != 1 || got[0] != masters[0] {
		t.Fatalf("掐断客户端不该动主连接：原来 %v，现在 %v", masters, got)
	}
	if got := e.server.Dialed(); got != dialed {
		t.Fatalf("重连应走原来的主连接，却新连了 %d 次 SSH", got-dialed)
	}

	e.hub.DropAll()
	e.until(t, "主连接被关掉", func() bool { return !alive(masters[0]) })
	e.until(t, "断开全部以后重新打开", func() bool { return e.reopened(3) })
	e.turn(t, "remote-3", "第三轮")
	if got := e.hostedPid(t); got != pid {
		t.Fatalf("断开全部后托管进程换了（%d → %d）", pid, got)
	}
	if got := d.masters(t); len(got) != 1 || got[0] == masters[0] {
		t.Fatalf("重连应新起一条主连接：原来 %v，现在 %v", masters, got)
	}
}

func (e *e2e) openAndTurn(t *testing.T, text, answer string) {
	t.Helper()
	convID := e.hub.NewChat()
	t.Cleanup(e.hub.CloseChat)
	e.until(t, "打开新对话", func() bool { c := e.hub.Conv(convID); return c != nil && !c.Opening })
	if c := e.hub.Conv(convID); c.Conv == nil || c.Problem != nil || c.CwdProblem != nil {
		t.Fatalf("打开：%+v", c)
	}
	e.turn(t, text, answer)
}

func (e *e2e) reopened(n int) bool {
	return e.connected && e.hub.ConvLinkProblem(e.hub.ForegroundID()) == "" && e.fulls == n
}

type viaDebian struct {
	*debiantest.Fake
}

func newDebianE2E(t *testing.T, scenario string) (*e2e, *viaDebian) {
	t.Helper()
	if testing.Short() {
		t.Skip("hub Debian OpenSSH e2e tests run only in full gate")
	}
	requireDep(t, "Linux 的 /proc", fileExists("/proc/self/stat"))
	sshPath, err := exec.LookPath("ssh")
	requireDep(t, "OpenSSH 客户端 ssh", err == nil)

	program := hubtest.LoadProgram(t, hostlink.ZetaHelper)
	key, keyPEM := sshtest.NewKeyPEM(t, "")
	server := sshtest.Start(t, sshtest.ShortHome(t), key.PublicKey())
	hubtest.InstallFakeClaude(t, "../tools/fake-claude/fake-claude.sh", server.Home, scenario)

	d := &viaDebian{debiantest.New(t)}
	d.installOpenSSH(t, sshPath, keyPEM)
	t.Cleanup(func() {
		for _, p := range d.masters(t) {
			_ = syscall.Kill(p, syscall.SIGTERM)
		}
	})
	env := hostlink.NewDebianEnv(hostlink.DebianConfig{
		Rootfs: d.Rootfs, User: "zeta", UID: os.Getuid(), GID: os.Getgid(), Home: d.Home, DefaultCwd: d.Home,
		BusyBox: d.BusyBox, LinuxName: host.LinuxName, DisplayName: "本机",
	})
	env.SetSuBinary(d.Su)

	x := sshlink.Host{ID: "r-debian", Target: "ssh://zeta@127.0.0.1:" + strconv.Itoa(server.Port), Home: server.Home,
		DefaultCwd: server.Home, Via: sshlink.ViaDebian}
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetHosts([]sshlink.Host{x}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBackend(x.ID); err != nil {
		t.Fatal(err)
	}
	e := &e2e{server: server, posts: make(chan func(), 1000), recorded: map[string][]string{}}
	devices := &host.Devices{Links: sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute), Helper: program}
	e.hub = New(s, Ports{Conn: devices, Files: devices, Local: devices}, func(f func()) { go f() }, func(f func()) { e.posts <- f })
	e.hub.SetLocalEnv(env)
	t.Cleanup(func() { hubtest.StopCore(server.Home) })
	return e, d
}

// installOpenSSH 在假 Debian 里放好 ssh：私钥、配置和 known_hosts 都在它的家目录。OpenSSH 按 passwd 里的家目录展开 ~，
// 不看 HOME，所以 Debian 里的 ssh 是个包装：把 Zeta 给的 ControlPath=~/… 换到假 Debian 的家目录，用 -F 只读那里的配置，
// 不碰跑测试的人自己的 ~/.ssh。
func (d *viaDebian) installOpenSSH(t *testing.T, sshPath, keyPEM string) {
	t.Helper()
	dir := filepath.Join(d.Home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	config := "Host *\n" +
		"  IdentityFile " + filepath.Join(dir, "id_ed25519") + "\n" +
		"  IdentitiesOnly yes\n" +
		"  UserKnownHostsFile " + filepath.Join(dir, "known_hosts") + "\n" +
		"  GlobalKnownHostsFile /dev/null\n"
	wrapper := `#!/bin/sh
for a do
  shift
  case $a in 'ControlPath=~/'*) a="ControlPath=$HOME/${a#'ControlPath=~/'}" ;; esac
  set -- "$@" "$a"
done
exec ` + hostlink.Quote(sshPath) + ` -F "$HOME/.ssh/config" "$@"
`
	for path, body := range map[string]string{
		filepath.Join(dir, "id_ed25519"): keyPEM,
		filepath.Join(dir, "config"):     config,
		filepath.Join(d.Bin, "ssh"):      wrapper,
	} {
		mode := os.FileMode(0o600)
		if strings.HasSuffix(path, "/bin/ssh") {
			mode = 0o755
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
}

// masters 是这个假 Debian 的 ControlMaster 主连接：OpenSSH 把它的进程标题改成「ssh: <ControlPath> [mux]」。
func (d *viaDebian) masters(t *testing.T) []int {
	t.Helper()
	prefix := []byte("ssh: " + filepath.Join(d.Home, ".ssh", "zeta-"))
	var out []int
	for _, p := range procs(t) {
		if cmdline := p.cmdline(); bytes.HasPrefix(cmdline, prefix) && bytes.Contains(cmdline, []byte("[mux]")) {
			out = append(out, p.pid)
		}
	}
	return out
}

func (d *viaDebian) clients(t *testing.T) []int {
	t.Helper()
	all := procs(t)
	parent := map[int]int{}
	for _, p := range all {
		parent[p.pid] = p.ppid
	}
	self := os.Getpid()
	var out []int
	for _, p := range all {
		if p.comm != "ssh" || bytes.HasPrefix(p.cmdline(), []byte("ssh: ")) {
			continue
		}
		for q := p.ppid; q > 1; q = parent[q] {
			if q == self {
				out = append(out, p.pid)
				break
			}
		}
	}
	return out
}

type proc struct {
	pid, ppid int
	comm      string
}

func (p proc) cmdline() []byte {
	b, _ := os.ReadFile("/proc/" + strconv.Itoa(p.pid) + "/cmdline")
	return b
}

func procs(t *testing.T) []proc {
	t.Helper()
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	var out []proc
	for _, dir := range dirs {
		pid, err := strconv.Atoi(dir.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + dir.Name() + "/stat")
		if err != nil {
			continue
		}
		open, end := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
		if open < 0 || end < open {
			continue
		}
		rest := strings.Fields(string(stat[end+1:]))
		if len(rest) < 2 {
			continue
		}
		ppid, _ := strconv.Atoi(rest[1])
		out = append(out, proc{pid: pid, ppid: ppid, comm: string(stat[open+1 : end])})
	}
	return out
}

func alive(pid int) bool { return fileExists("/proc/" + strconv.Itoa(pid)) }

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func requireDep(t *testing.T, what string, present bool) {
	t.Helper()
	if present {
		return
	}
	if os.Getenv("CI") != "" {
		t.Skipf("CI 上缺 %s", what)
	}
	t.Fatalf("缺 %s：本机测试要它，装上再跑（只在 CI 里跳过）", what)
}

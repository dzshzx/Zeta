package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/client/debiantest"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/egoist/mygo/i18n"
)

type fakeDebianHost struct {
	env    *hostlink.DebianEnv
	dir    string
	home   string
	binDir string
	sshLog string
}

func newFakeDebianHost(t *testing.T) *fakeDebianHost {
	t.Helper()
	f := debiantest.New(t)
	sshLog := filepath.Join(f.Dir, "ssh.log")
	fakeSSH := `#!/bin/sh
printf '%s\n' "$*" >> ` + hostlink.Quote(sshLog) + `
for a in "$@"; do
  if [ "$a" = "exit" ]; then exit 0; fi
done
for last; do :; done
exec /bin/sh -c "$last"
`
	if err := os.WriteFile(filepath.Join(f.Bin, "ssh"), []byte(fakeSSH), 0o755); err != nil {
		t.Fatal(err)
	}

	env := hostlink.NewDebianEnv(hostlink.DebianConfig{
		Rootfs:      f.Rootfs,
		User:        "zeta",
		UID:         1000,
		GID:         1000,
		Home:        f.Home,
		DefaultCwd:  f.Home,
		BusyBox:     f.BusyBox,
		LinuxName:   LinuxName,
		DisplayName: "本机",
	})
	env.SetSuBinary(f.Su)
	return &fakeDebianHost{env: env, dir: f.Dir, home: f.Home, binDir: f.Bin, sshLog: sshLog}
}

func TestDevicesLocalBackendWatchCheckDirAndUpload(t *testing.T) {
	if testing.Short() {
		t.Skip("local helper e2e tests run only in full gate")
	}
	f := newFakeDebianHost(t)
	program := loadTestHelper(t)
	localHost := sshlink.Host{ID: hostlink.LocalBackendID, Home: f.home, DefaultCwd: f.home, Hostname: "本机"}

	// 未配置 Local 时拒绝连接本机
	unconfigured := &Devices{Helper: program}
	if _, err := unconfigured.CheckDir(localHost, f.home); err == nil {
		t.Fatal("expected error when Local is nil")
	}

	devices := &Devices{Helper: program}
	devices.SetLocal(f.env)
	devices.SetTimeZone("Asia/Shanghai")

	if prob, err := devices.CheckDir(localHost, f.home); err != nil || prob != nil {
		t.Fatalf("CheckDir(home): prob=%v err=%v", prob, err)
	}
	if prob, err := devices.CheckDir(localHost, filepath.Join(f.home, "missing")); err != nil || prob == nil || !strings.Contains(prob.Error(), "不存在") {
		t.Fatalf("CheckDir(missing): prob=%v err=%v", prob, err)
	}

	uploaded, err := devices.Upload(context.Background(), localHost, Upload{Name: "note.txt", Data: []byte("local-data"), Limit: 1 << 20}, nil)
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if kind, err := devices.CheckPath(localHost, uploaded); err != nil || kind != hostlink.PathFile {
		t.Fatalf("CheckPath = %v, %v", kind, err)
	}
	devices.RemoveUploaded(localHost, uploaded)

	// 在假本机 Debian 里跑真 zeta-helper serve 订阅会话列表
	sessFile := filepath.Join(f.home, ".claude", "projects", "-w", "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.jsonl")
	if err := os.MkdirAll(filepath.Dir(sessFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessFile, []byte(`{"type":"user","cwd":"/w/app","message":{"content":"本机会话"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := newEvents()
	w := devices.WatchSessions(localHost, ev.watch())
	defer w.Close()
	ev.waitFor(t, "local session list", func() bool { return len(ev.updates) == 1 })
	if len(ev.updates[0].Upsert) != 1 || ev.updates[0].Upsert[0].Backend != hostlink.LocalBackendID || ev.updates[0].Upsert[0].Label() != "本机会话" {
		t.Fatalf("unexpected local update: %+v", ev.updates[0])
	}
	if len(ev.problems) != 1 || ev.problems[0] != "" {
		t.Errorf("problems %q", ev.problems)
	}

	// 再写入一个新会话文件，验证 WatchSessions 在初始全量后能收到增量更新（Full=false）
	sessFile2 := filepath.Join(f.home, ".claude", "projects", "-w", "11111111-2222-3333-4444-555555555555.jsonl")
	if err := os.WriteFile(sessFile2, []byte(`{"type":"user","cwd":"/w/app","message":{"content":"新增本机会话"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev.waitFor(t, "local incremental session update", func() bool {
		_, ok := findSessionUpdate(ev.updates[1:], "新增本机会话")
		return ok
	})
	delta, ok := findSessionUpdate(ev.updates[1:], "新增本机会话")
	if !ok || delta.Full {
		t.Fatalf("expected incremental update (Full=false), got ok=%v update=%+v", ok, delta)
	}
}

func findSessionUpdate(updates []hostlink.SessionsUpdate, label string) (hostlink.SessionsUpdate, bool) {
	for _, u := range updates {
		for _, s := range u.Upsert {
			if s.Label() == label {
				return u, true
			}
		}
	}
	return hostlink.SessionsUpdate{}, false
}

func TestDevicesViaDebianProbeConfigHostsRetainAndDropAll(t *testing.T) {
	b := newBox(t)
	f := newFakeDebianHost(t)
	// 在假 Debian 中放假 claude 供 ProbeVia(ViaDebian) 识别，并写 ~/.ssh/config 供 ConfigHosts 读取
	if err := os.WriteFile(filepath.Join(f.binDir, "claude"), []byte("#!/bin/sh\necho '2.1.400 (Claude Code)'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sshDir := filepath.Join(f.home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte("Host deb-box other-box\n  HostName 10.0.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	devices := &Devices{Links: b.links}
	devices.SetLocal(f.env)
	devices.SetTimeZone("Asia/Shanghai")

	aliases, err := devices.ConfigHosts()
	if err != nil || !reflect.DeepEqual(aliases, []string{"deb-box", "other-box"}) {
		t.Fatalf("ConfigHosts via Debian = %v, %v", aliases, err)
	}

	found, err := devices.ProbeVia("deb-box", sshlink.ViaDebian, "", "")
	if err != nil || found.Home != f.home || found.Claude != "2.1.400" || found.HostKey != "" {
		t.Fatalf("ProbeVia(ViaDebian) = %+v, %v", found, err)
	}

	// 启动一条真实直连 SSH 命令，以及一次 ViaDebian CheckDir（记录 deb-box 目标）
	directProc, err := b.shell.StartPlain("cat")
	if err != nil {
		t.Fatalf("direct StartPlain: %v", err)
	}
	directDone := make(chan int, 1)
	go func() { directDone <- directProc.Wait() }()

	debHost := sshlink.Host{ID: "r-deb1", Target: "deb-box", Home: f.home, DefaultCwd: f.home, Via: sshlink.ViaDebian}
	if prob, err := devices.CheckDir(debHost, f.home); err != nil || prob != nil {
		t.Fatalf("ViaDebian CheckDir: prob=%v err=%v", prob, err)
	}

	// DropAll 必须同时断开直连 SSH 与清理经 Debian 的 ControlMaster
	devices.DropAll("extra-box")
	devices.WaitCleanup()

	select {
	case code := <-directDone:
		if code != sshlink.ConnectionFailed {
			t.Fatalf("direct SSH exit code = %d, want ConnectionFailed(%d)", code, sshlink.ConnectionFailed)
		}
	case <-time.After(5 * time.Second):
		directProc.Close()
		t.Fatal("DropAll did not drop direct SSH connection")
	}

	logged, err := os.ReadFile(f.sshLog)
	if err != nil {
		t.Fatal(err)
	}
	text := string(logged)
	for _, target := range []string{"deb-box", "extra-box"} {
		want := "-o ControlPath=~/.ssh/zeta-%C -O exit -- " + target
		if !strings.Contains(text, want) {
			t.Errorf("DropAll did not close Debian master for %s:\n%s", target, text)
		}
	}

	// Retain 移除 r-deb1 时也应关闭它的 ControlMaster
	if err := os.WriteFile(f.sshLog, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	devices.Retain([]string{b.host.ID})
	devices.WaitCleanup()
	logged, err = os.ReadFile(f.sshLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "-o ControlPath=~/.ssh/zeta-%C -O exit -- deb-box") {
		t.Errorf("Retain did not close dropped ViaDebian master:\n%s", logged)
	}
	devices.Close()
}

// 经手机 Debian 探测：OpenSSH 连不上时给的是翻好的一句话，不是它的原话；地址格式不对时也按界面语言说。
func TestProbeDebianSaysOpenSSHProblems(t *testing.T) {
	f := newFakeDebianHost(t)
	fakeSSH := `#!/bin/sh
while [ $# -gt 0 ]; do
  if [ "$1" = "--" ]; then shift; break; fi
  shift
done
case "$1" in
  deny-box) echo 'zeta@10.0.0.2: Permission denied (publickey,password).' >&2 ;;
  gone-box) echo 'ssh: Could not resolve hostname gone-box: Name or service not known' >&2 ;;
  shut-box) echo 'ssh: connect to host 10.0.0.2 port 22: Connection refused' >&2 ;;
esac
exit 255
`
	if err := os.WriteFile(filepath.Join(f.binDir, "ssh"), []byte(fakeSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ target, zh, en string }{
		{"deny-box", "对方主机拒绝了手机 Debian 中的 SSH 密钥（Permission denied）", "The device rejected the SSH key in the phone's Debian (Permission denied)"},
		{"gone-box", "无法找到该设备（地址解析失败）", "Can't find this device (couldn't resolve the address)"},
		{"shut-box", "连接被拒绝（该端口未运行 SSH 服务）", "Connection refused (no SSH service on that port)"},
		{"silent-box", "无法连接", "Couldn't connect"},
		{"-oProxyCommand=x", "地址格式不正确", "The address isn't in a valid format"},
	}
	probe := func(target string) string {
		_, err := ProbeDebian(f.env, target, "UTC")
		var problem sshlink.Problem
		if !errors.As(err, &problem) {
			t.Fatalf("%s：%v 不是 sshlink.Problem", target, err)
		}
		return problem.Error()
	}
	for _, c := range cases {
		if got := probe(c.target); got != c.zh {
			t.Errorf("%s 中文：%q，要 %q", c.target, got, c.zh)
		}
	}
	i18n.SetLocaleFunc(func() string { return "en" })
	defer i18n.SetLocaleFunc(nil)
	for _, c := range cases {
		if got := probe(c.target); got != c.en {
			t.Errorf("%s 英文：%q，要 %q", c.target, got, c.en)
		}
	}
}

func TestDevicesLocalErrorsFollowLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	devices := &Devices{}
	localHost := sshlink.Host{ID: hostlink.LocalBackendID, Home: "/home/zeta"}
	debHost := sshlink.Host{ID: "r-deb", Target: "deb-box", Hostname: "deb-box", Via: sshlink.ViaDebian}

	_, localErr := devices.CheckDir(localHost, "/home/zeta")
	_, debErr := devices.CheckDir(debHost, "/home/zeta")
	if localErr == nil || debErr == nil {
		t.Fatalf("expected errors: local=%v deb=%v", localErr, debErr)
	}

	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	if got := localErr.Error(); got != "本机 Debian 环境未配置" {
		t.Errorf("local zh = %q", got)
	}
	if got := debErr.Error(); got != "「deb-box」需要本机 Debian 环境" {
		t.Errorf("deb zh = %q", got)
	}

	i18n.SetLocaleFunc(func() string { return "en" })
	if got := localErr.Error(); got != "Local Debian environment isn't configured" {
		t.Errorf("local en = %q", got)
	}
	if got := debErr.Error(); got != "deb-box requires the local Debian environment" {
		t.Errorf("deb en = %q", got)
	}
}

func TestDevicesDebianConfigHostsAndColdMasterCleanup(t *testing.T) {
	f := newFakeDebianHost(t)
	if err := os.WriteFile(filepath.Join(f.binDir, "claude"), []byte("#!/bin/sh\necho '2.1.400 (Claude Code)'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sshDir := filepath.Join(f.home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte("Host alpha beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	devices := &Devices{}
	devices.SetLocal(f.env)
	devices.SetTimeZone("Asia/Shanghai")

	// 1. 设了本机 Debian 时 ConfigHosts 读的是 Debian 里的 ~/.ssh/config（解析、Include、只进一次 su 由 hostlink 的
	// TestDebianConfigHostsSingleSuSemanticsAndSafety 测）
	aliases, err := devices.ConfigHosts()
	if err != nil || !reflect.DeepEqual(aliases, []string{"alpha", "beta"}) {
		t.Fatalf("ConfigHosts = %v, %v", aliases, err)
	}

	// 2. 本进程从未打开过连接的 ViaDebian 目标，Retain 传入 dropDebianTargets 时仍必须关闭其 ControlMaster
	_ = os.Remove(f.sshLog)
	devices.Retain(nil, "stale-prev-proc")
	devices.WaitCleanup()
	logged, err := os.ReadFile(f.sshLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "-o ControlPath=~/.ssh/zeta-%C -O exit -- stale-prev-proc") {
		t.Fatalf("Retain did not close cold target:\n%s", logged)
	}

	// 3. 仅经过 ProbeVia(ViaDebian) 而从未加入设备清单或打开连接的目标，DropAll 也必须关闭其 ControlMaster
	if _, err := devices.ProbeVia("probe-only-box", sshlink.ViaDebian, "", ""); err != nil {
		t.Fatalf("ProbeVia: %v", err)
	}
	_ = os.Remove(f.sshLog)
	devices.DropAll()
	devices.WaitCleanup()
	logged, err = os.ReadFile(f.sshLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "-o ControlPath=~/.ssh/zeta-%C -O exit -- probe-only-box") {
		t.Fatalf("DropAll did not close probed-only target:\n%s", logged)
	}
	devices.Close()
}

// Retain / DropAll 通过内部串行后台回收器异步关闭 ControlMaster，不阻塞调用方；
// 同 target 快速断连再连时，尚未开始的旧回收按代次跳过，已在途的旧回收与新连接串行互斥不误杀新主连接。
func TestDevicesSerialMasterRecyclerGenerationAndClose(t *testing.T) {
	synctest.Test(t, testSerialMasterRecycler)
}

func testSerialMasterRecycler(t *testing.T) {
	devices := &Devices{Local: &hostlink.DebianEnv{}}
	t.Cleanup(devices.Close)

	entered := make(chan []string, 4)
	release := make(chan struct{})
	var closedTargets [][]string
	devices.closeMastersFn = func(_ *hostlink.DebianEnv, targets []string) {
		cp := append([]string(nil), targets...)
		closedTargets = append(closedTargets, cp)
		entered <- cp
		<-release
	}

	// 1. 排入第一个慢回收（阻塞在 release），立即返回不卡调用方
	devices.Retain(nil, "slow-box")
	select {
	case got := <-entered:
		if !reflect.DeepEqual(got, []string{"slow-box"}) {
			t.Fatalf("first cleanup targets = %v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("background recycler did not start first job")
	}

	// 2. 在第一个任务阻塞期间，再排入对 "reconnect-box" 的回收，随后在它开始前模拟快速重连（beginDebianUse）
	devices.Retain(nil, "reconnect-box")
	devices.beginDebianUse("reconnect-box")

	// 3. 对正在执行关闭的 "slow-box" 发起重连（beginDebianUse）必须等待在途关闭完成
	reused := make(chan struct{})
	go func() {
		devices.beginDebianUse("slow-box")
		close(reused)
	}()
	synctest.Wait() // 它已经跑到等在途关闭那一步
	select {
	case <-reused:
		t.Fatal("beginDebianUse(slow-box) should wait for in-flight CloseMasters")
	default:
	}

	// 放行在途关闭：slow-box 的重连立即解除阻塞，且排在后面的 reconnect-box 因代次已推进被跳过
	close(release)
	select {
	case <-reused:
	case <-time.After(5 * time.Second):
		t.Fatal("beginDebianUse(slow-box) did not resume after in-flight CloseMasters finished")
	}
	devices.WaitCleanup()
	if len(closedTargets) != 1 || !reflect.DeepEqual(closedTargets[0], []string{"slow-box"}) {
		t.Fatalf("expected reconnect-box to be skipped by generation bump, got closed=%v", closedTargets)
	}

	// 4. Close 等待剩余任务清空并幂等返回
	devices.Close()
	devices.Close()
}

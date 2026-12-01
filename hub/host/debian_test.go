package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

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
	suLog  string
}

func newFakeDebianHost(t *testing.T) *fakeDebianHost {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake su/busybox requires POSIX shell")
	}
	dir, err := os.MkdirTemp("", "zd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	rootfs := filepath.Join(dir, "rootfs")
	home := filepath.Join(dir, "home")
	binDir := filepath.Join(dir, "bin")
	for _, p := range []string{filepath.Join(rootfs, "bin"), home, binDir} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(rootfs, "bin", "sh"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	suPath := filepath.Join(dir, "fake-su")
	bbPath := filepath.Join(dir, "fake-busybox")
	sshLog := filepath.Join(dir, "ssh.log")
	suLog := filepath.Join(dir, "su.log")
	fakePath := binDir + ":" + os.Getenv("PATH")

	suScript := "#!/bin/sh\n" +
		"printf 'su\\n' >> " + hostlink.Quote(suLog) + "\n" +
		"export FAKE_ROOTFS=" + hostlink.Quote(rootfs) + "\n" +
		"export FAKE_PATH=" + hostlink.Quote(fakePath) + "\n" +
		"if [ \"$1\" = \"-c\" ]; then shift; fi\n" +
		"exec /bin/sh -c \"$1\"\n"
	if err := os.WriteFile(suPath, []byte(suScript), 0o755); err != nil {
		t.Fatal(err)
	}

	bbScript := `#!/bin/sh
cmd="$1"; shift
case "$cmd" in
  nsenter)
    while [ $# -gt 0 ]; do
      if [ "$1" = "--" ]; then shift; break; fi
      shift
    done
    exec "$@"
    ;;
  unshare)
    while [ $# -gt 0 ]; do
      case "$1" in
        -m) shift ;;
        --propagation) shift 2 ;;
        *) break ;;
      esac
    done
    exec "$@"
    ;;
  sh) exec /bin/sh "$@" ;;
  grep) exec grep "$@" ;;
  mount|chown) exit 0 ;;
  mkdir)
    for a in "$@"; do
      case "$a" in "$FAKE_ROOTFS"*) mkdir -p "$a" 2>/dev/null || true ;; esac
    done
    exit 0
    ;;
  ps) exec ps -e -o pid,ppid ;;
  awk) exec awk "$@" ;;
  usleep) exec sleep 0.05 ;;
  chroot)
    shift
    [ "$1" = "/usr/bin/env" ] && shift
    [ "$1" = "-i" ] && shift
    env_home=""; env_user=""; env_tz=""; env_zeta=""; env_lang="C.UTF-8"; env_term="dumb"
    while [ $# -gt 0 ]; do
      case "$1" in
        HOME=*) env_home="${1#HOME=}"; shift ;;
        USER=*) env_user="${1#USER=}"; shift ;;
        TZ=*) env_tz="${1#TZ=}"; shift ;;
        ZETA_NAME=*) env_zeta="${1#ZETA_NAME=}"; shift ;;
        LANG=*) env_lang="${1#LANG=}"; shift ;;
        TERM=*) env_term="${1#TERM=}"; shift ;;
        *=*) shift ;;
        /usr/bin/setpriv)
          shift
          while [ $# -gt 0 ]; do
            case "$1" in --*) shift ;; *) break ;; esac
          done
          break
          ;;
        *) break ;;
      esac
    done
    if [ "$1" = "/bin/bash" ] && [ "$2" = "-lc" ]; then
      shift 2
      exec env PATH="$FAKE_PATH" HOME="$env_home" USER="$env_user" LOGNAME="$env_user" \
        LANG="$env_lang" TERM="$env_term" TZ="$env_tz" ZETA_NAME="$env_zeta" /bin/bash -c "$1"
    fi
    exec "$@"
    ;;
  *) exec "$cmd" "$@" ;;
esac
`
	if err := os.WriteFile(bbPath, []byte(bbScript), 0o755); err != nil {
		t.Fatal(err)
	}
	fakeSSH := `#!/bin/sh
printf '%s\n' "$*" >> ` + hostlink.Quote(sshLog) + `
for a in "$@"; do
  if [ "$a" = "exit" ]; then exit 0; fi
done
for last; do :; done
exec /bin/sh -c "$last"
`
	if err := os.WriteFile(filepath.Join(binDir, "ssh"), []byte(fakeSSH), 0o755); err != nil {
		t.Fatal(err)
	}

	env := hostlink.NewDebianEnv(hostlink.DebianConfig{
		Rootfs:      rootfs,
		User:        "zeta",
		UID:         1000,
		GID:         1000,
		Home:        home,
		DefaultCwd:  home,
		BusyBox:     bbPath,
		LinuxName:   LinuxName,
		DisplayName: "本机",
	})
	env.SetSuBinary(suPath)
	return &fakeDebianHost{env: env, dir: dir, home: home, binDir: binDir, sshLog: sshLog, suLog: suLog}
}

func TestDevicesLocalBackendWatchCheckDirAndUpload(t *testing.T) {
	f := newFakeDebianHost(t)
	program, err := LoadProgram(hostlink.ZetaHelper)
	if err != nil {
		t.Fatal(err)
	}
	localHost := sshlink.Host{ID: hostlink.LocalBackendID, Home: f.home, DefaultCwd: f.home, Hostname: "本机"}

	// 未配置 Local 时拒绝连接本机
	unconfigured := &Devices{Helper: program}
	if _, err := unconfigured.CheckDir(localHost, f.home); err == nil {
		t.Fatal("expected error when Local is nil")
	}

	devices := &Devices{Helper: program}
	devices.SetLocal(f.env)
	devices.SetTimeZone("Asia/Shanghai")

	if prob, err := devices.CheckDir(localHost, f.home); err != nil || prob != "" {
		t.Fatalf("CheckDir(home): prob=%q err=%v", prob, err)
	}
	if prob, err := devices.CheckDir(localHost, filepath.Join(f.home, "missing")); err != nil || !strings.Contains(prob, "不存在") {
		t.Fatalf("CheckDir(missing): prob=%q err=%v", prob, err)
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
	if prob, err := devices.CheckDir(debHost, f.home); err != nil || prob != "" {
		t.Fatalf("ViaDebian CheckDir: prob=%q err=%v", prob, err)
	}

	// DropAll 必须同时断开直连 SSH 与清理经 Debian 的 ControlMaster
	devices.DropAll("extra-box")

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
	logged, err = os.ReadFile(f.sshLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "-o ControlPath=~/.ssh/zeta-%C -O exit -- deb-box") {
		t.Errorf("Retain did not close dropped ViaDebian master:\n%s", logged)
	}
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

func TestDevicesDebianConfigHostsSingleSuAndColdMasterCleanup(t *testing.T) {
	f := newFakeDebianHost(t)
	if err := os.WriteFile(filepath.Join(f.binDir, "claude"), []byte("#!/bin/sh\necho '2.1.400 (Claude Code)'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sshDir := filepath.Join(f.home, ".ssh")
	confD := filepath.Join(sshDir, "conf.d")
	if err := os.MkdirAll(confD, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte("Include conf.d/*.conf\nHost alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confD, "01.conf"), []byte("Host beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "config.local"), []byte("Host gamma\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	devices := &Devices{}
	devices.SetLocal(f.env)
	devices.SetTimeZone("Asia/Shanghai")

	// 1. ConfigHosts 走 DebianEnv.ConfigHosts 单次进环境，不按 Include 文件数多次 su
	_ = os.Remove(f.suLog)
	aliases, err := devices.ConfigHosts()
	if err != nil || !reflect.DeepEqual(aliases, []string{"alpha", "beta", "gamma"}) {
		t.Fatalf("ConfigHosts = %v, %v", aliases, err)
	}
	suData, err := os.ReadFile(f.suLog)
	if err != nil {
		t.Fatal(err)
	}
	if calls := len(strings.Split(strings.TrimSpace(string(suData)), "\n")); calls != 1 {
		t.Fatalf("ConfigHosts su calls = %d, want 1", calls)
	}

	// 2. 本进程从未打开过连接的 ViaDebian 目标，Retain 传入 dropDebianTargets 时仍必须关闭其 ControlMaster
	_ = os.Remove(f.sshLog)
	devices.Retain(nil, "stale-prev-proc")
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
	logged, err = os.ReadFile(f.sshLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "-o ControlPath=~/.ssh/zeta-%C -O exit -- probe-only-box") {
		t.Fatalf("DropAll did not close probed-only target:\n%s", logged)
	}
}

func TestDevicesPrepareRetainDefersCloseMasters(t *testing.T) {
	f := newFakeDebianHost(t)
	devices := &Devices{}
	devices.SetLocal(f.env)
	devices.SetTimeZone("Asia/Shanghai")

	_ = os.Remove(f.sshLog)
	closeMasters := devices.PrepareRetain(nil, "deferred-box")
	if data, err := os.ReadFile(f.sshLog); err == nil && strings.TrimSpace(string(data)) != "" {
		t.Fatalf("PrepareRetain should not run ssh -O exit before calling returned closure:\n%s", data)
	}
	closeMasters()
	logged, err := os.ReadFile(f.sshLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "-o ControlPath=~/.ssh/zeta-%C -O exit -- deferred-box") {
		t.Fatalf("returned closure did not close deferred master:\n%s", logged)
	}
}

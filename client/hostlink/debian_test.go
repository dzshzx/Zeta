package hostlink

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"golang.org/x/crypto/ssh"
)

type fakeDebianFixture struct {
	env      *DebianEnv
	dir      string
	rootfs   string
	home     string
	binDir   string
	mountLog string
	awkLog   string
	suLog    string
}

func newFakeDebian(t *testing.T) *fakeDebianFixture {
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
	// MOUNT_AND_CHROOT 检查 $R/bin/sh 可执行
	if err := os.WriteFile(filepath.Join(rootfs, "bin", "sh"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mountLog := filepath.Join(dir, "mounts.log")
	awkLog := filepath.Join(dir, "awk.log")
	suLog := filepath.Join(dir, "su.log")
	suPath := filepath.Join(dir, "fake-su")
	bbPath := filepath.Join(dir, "fake-busybox")
	fakePath := binDir + ":" + os.Getenv("PATH")

	suScript := "#!/bin/sh\n" +
		"printf 'su\\n' >> " + Quote(suLog) + "\n" +
		"export FAKE_ROOTFS=" + Quote(rootfs) + "\n" +
		"export FAKE_MOUNT_LOG=" + Quote(mountLog) + "\n" +
		"export FAKE_AWK_LOG=" + Quote(awkLog) + "\n" +
		"export FAKE_PATH=" + Quote(fakePath) + "\n" +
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
  sh)
    exec /bin/sh "$@"
    ;;
  grep)
    exec grep "$@"
    ;;
  mount)
    [ -n "$FAKE_MOUNT_LOG" ] && printf '%s\n' "$*" >> "$FAKE_MOUNT_LOG"
    exit 0
    ;;
  mkdir)
    for a in "$@"; do
      case "$a" in
        "$FAKE_ROOTFS"*) mkdir -p "$a" 2>/dev/null || true ;;
      esac
    done
    exit 0
    ;;
  chown)
    exit 0
    ;;
  ps)
    exec ps -e -o pid,ppid
    ;;
  awk)
    [ -n "$FAKE_AWK_LOG" ] && printf 'awk\n' >> "$FAKE_AWK_LOG"
    exec awk "$@"
    ;;
  usleep)
    exec sleep 0.05
    ;;
  chroot)
    shift # rootfs
    if [ "$1" = "/usr/bin/env" ]; then shift; fi
    if [ "$1" = "-i" ]; then shift; fi
    set -- "$@"
    # 收集环境变量并跳过 setpriv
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
            case "$1" in
              --*) shift ;;
              *) break ;;
            esac
          done
          break
          ;;
        *) break ;;
      esac
    done
    # 此时剩下 /bin/bash -lc "$3"
    if [ "$1" = "/bin/bash" ] && [ "$2" = "-lc" ]; then
      shift 2
      exec env PATH="$FAKE_PATH" HOME="$env_home" USER="$env_user" LOGNAME="$env_user" \
        LANG="$env_lang" TERM="$env_term" TZ="$env_tz" ZETA_NAME="$env_zeta" /bin/bash -c "$1"
    fi
    exec "$@"
    ;;
  *)
    exec "$cmd" "$@"
    ;;
esac
`
	if err := os.WriteFile(bbPath, []byte(bbScript), 0o755); err != nil {
		t.Fatal(err)
	}

	env := NewDebianEnv(DebianConfig{
		Rootfs:      rootfs,
		User:        "zeta",
		UID:         1000,
		GID:         1000,
		Home:        home,
		DefaultCwd:  home,
		BusyBox:     bbPath,
		LinuxName:   testName,
		DisplayName: "测试手机",
	})
	env.SetSuBinary(suPath)
	env.SetTimeZone("Asia/Shanghai")
	return &fakeDebianFixture{
		env:      env,
		dir:      dir,
		rootfs:   rootfs,
		home:     home,
		binDir:   binDir,
		mountLog: mountLog,
		awkLog:   awkLog,
		suLog:    suLog,
	}
}

func waitFileLines(t *testing.T, path string, want int) []string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil {
			lines := nonEmptyLines(string(data))
			if len(lines) >= want {
				return lines
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d lines in %s (got %q)", want, path, string(data))
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func waitPIDDead(t *testing.T, pid int) {
	t.Helper()
	statPath := filepath.Join("/proc", strconv.Itoa(pid), "stat")
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, err := os.ReadFile(statPath)
		if err != nil {
			return
		}
		if idx := strings.LastIndex(string(data), ") "); idx >= 0 && idx+2 < len(data) {
			state := data[idx+2]
			if state == 'Z' || state == 'X' {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("process %d still alive (stat=%q)", pid, strings.TrimSpace(string(data)))
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestBindSourceAndMountSpec(t *testing.T) {
	cases := []struct {
		src  string
		user int
		want string
	}{
		{"/sdcard", 0, "/data/media/0"},
		{"/sdcard/Download", 0, "/data/media/0/Download"},
		{"/storage/self/primary/DCIM", 10, "/data/media/10/DCIM"},
		{"/mnt/sdcard", 10, "/data/media/10"},
		{"/storage/emulated/0/Documents", 10, "/data/media/0/Documents"},
		{"/storage/emulated/11", 0, "/data/media/11"},
		{"/data/local/custom", 0, "/data/local/custom"},
	}
	for _, c := range cases {
		if got := BindSource(c.src, c.user); got != c.want {
			t.Errorf("BindSource(%q, %d) = %q, want %q", c.src, c.user, got, c.want)
		}
	}
	spec := MountSpec([]SharedFolder{
		{Name: "downloads", Source: "/sdcard/Download"},
		{Name: "notes", Source: "/data/local/notes"},
	}, 0)
	wantSpec := "downloads\t/data/media/0/Download\nnotes\t/data/local/notes"
	if spec != wantSpec {
		t.Errorf("MountSpec = %q, want %q", spec, wantSpec)
	}
}

func TestDebianEnterScriptAlignment(t *testing.T) {
	env := NewDebianEnv(DebianConfig{
		Rootfs:      DebianOwnRootfs,
		User:        "dzshzx",
		UID:         5000,
		GID:         5000,
		Home:        "/home/dzshzx",
		DefaultCwd:  "/workspace",
		LinuxName:   "zeta-dev",
		AndroidUser: 0,
	})
	env.SetTimeZone("Asia/Shanghai")
	env.SetSharedFolders([]SharedFolder{{Name: "docs", Source: "/sdcard/Documents"}})

	script := env.snapshot("").enterScript("echo 'hi'")
	for _, want := range []string{
		"/data/adb/ksu/bin/busybox",
		DebianOwnImage,
		DebianImageScript,
		`nsenter -t 1 -m -- "$BB" unshare -m --propagation private`,
		`mount -o bind ` + DebianWorkspace + ` "$R/workspace"`,
		`ZETA_NAME='\''zeta-dev'\''`,
		`--reuid="$6" --regid="$7" --init-groups /bin/bash -lc "$3"`,
		Quote("Asia/Shanghai"),
		Quote("docs\t/data/media/0/Documents"),
		" 5000 5000 ",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("enterScript missing %q\nscript:\n%s", want, script)
		}
	}
}

func TestDebianRunEnvSharedFoldersAndStreamingServe(t *testing.T) {
	f := newFakeDebian(t)
	sharedSrc := filepath.Join(f.dir, "shared-docs")
	if err := os.MkdirAll(sharedSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	f.env.SetSharedFolders([]SharedFolder{{Name: "docs", Source: sharedSrc}})
	f.env.SetTimeZone("America/New_York")

	// 一次性命令：核对 TZ、ZETA_NAME、HOME、stdin、stdout、退出码与挂载参数
	r, err := f.env.Run(`printf '%s|%s|%s|%s\n' "$TZ" "$ZETA_NAME" "$HOME" "$(cat)"`, []byte("hello-stdin"), 10*time.Second, false)
	if err != nil || r.Code != 0 || r.TimedOut {
		t.Fatalf("Run failed: err=%v res=%+v", err, r)
	}
	wantOut := "America/New_York|" + testName + "|" + f.home + "|hello-stdin\n"
	if r.Stdout != wantOut {
		t.Fatalf("stdout = %q, want %q", r.Stdout, wantOut)
	}
	mounts, err := os.ReadFile(f.mountLog)
	if err != nil {
		t.Fatalf("mount log missing: %v", err)
	}
	if !strings.Contains(string(mounts), "-o bind "+sharedSrc+" "+f.rootfs+SharedLinuxRoot+"/docs") {
		t.Errorf("shared folder mount missing from log:\n%s", mounts)
	}
	// 本机 Debian 的退出码 255 不应被判成网络断连
	if problem := f.env.LinkProblem(sshlink.Result{Code: sshlink.ConnectionFailed, Stderr: "boom"}); problem != "" {
		t.Errorf("local LinkProblem = %q, want empty", problem)
	}

	// 流式常驻命令（OpenServe + StartServe）
	shell := NewLocalShell(f.env, testName)
	ev := newEvents()
	srv := StartServe(ServeOptions{
		Open: func() (*sshlink.Process, error) {
			return shell.StartPlain(`echo '{"type":"zeta_hello","protocol":1,"hostname":"phone"}'; cat`)
		},
		Message: func(string, []byte) {},
		Problem: ev.problem,
	})
	defer srv.Close()
	ev.waitFor(t, "connected", func() bool { return len(ev.problems) == 1 && ev.problems[0] == "" })
}

func TestDebianKillSubtreeKillsAllDescendantsAndTrappedSIGTERM(t *testing.T) {
	f := newFakeDebian(t)
	pidFile := filepath.Join(f.dir, "tree.pids")
	// 派生 3 层进程树：父 shell -> 子 shell -> 忽略 SIGTERM 的孙进程，全写进 pidFile
	cmd := `
(
  (
    trap '' TERM
    echo $$ >> ` + Quote(pidFile) + `
    while true; do sleep 30; done
  ) &
  echo $! >/dev/null
  echo $$ >> ` + Quote(pidFile) + `
  wait
) &
echo $$ >> ` + Quote(pidFile) + `
echo ready
wait
`
	p, err := f.env.Start(cmd)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	// 等事件（stdout 打印 ready 且 3 个 PID 都落盘），不硬编码 sleep
	rd := bufio.NewReader(p.Stdout)
	line, err := rd.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("expected ready, got %q err=%v", line, err)
	}
	rawPIDs := waitFileLines(t, pidFile, 3)
	var pids []int
	for _, s := range rawPIDs {
		pid, err := strconv.Atoi(s)
		if err != nil {
			t.Fatalf("bad pid %q: %v", s, err)
		}
		pids = append(pids, pid)
	}

	p.Close()
	_ = p.Wait()

	for _, pid := range pids {
		waitPIDDead(t, pid)
	}
	// 核对单次 ps + 单次 awk 约束：一次 SIGTERM 前收集 + 最多一次 SIGKILL 前重新收集，绝不能按 /proc/<pid> 逐个 fork awk
	awkData, err := os.ReadFile(f.awkLog)
	if err != nil {
		t.Fatalf("awk log missing: %v", err)
	}
	if calls := len(nonEmptyLines(string(awkData))); calls == 0 || calls > 2 {
		t.Errorf("awk invoked %d times, want 1..2 (must not fork awk per /proc/<pid>)", calls)
	}
}

func TestDebianRunTimeoutKillsSubtreeAndLeavesNoOrphans(t *testing.T) {
	f := newFakeDebian(t)
	pidFile := filepath.Join(f.dir, "timeout.pids")
	// 启动子进程和忽略 SIGTERM 的孙进程，验证超时能及时返回且整棵子树被回收
	cmd := `
(
  trap '' TERM
  echo $$ >> ` + Quote(pidFile) + `
  while true; do sleep 30; done
) &
echo $$ >> ` + Quote(pidFile) + `
wait
`
	r, err := f.env.Run(cmd, nil, 300*time.Millisecond, true)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !r.TimedOut {
		t.Fatalf("expected TimedOut=true, got %+v", r)
	}
	if data, err := os.ReadFile(pidFile); err == nil {
		for _, s := range nonEmptyLines(string(data)) {
			if pid, err := strconv.Atoi(s); err == nil {
				waitPIDDead(t, pid)
			}
		}
	}
}

func TestDebianSSHOptionsAndCloseMasters(t *testing.T) {
	cmd := debianSSHCommand("dev-box", "echo 'ok'")
	for _, opt := range []string{
		"BatchMode=yes",
		"ConnectTimeout=15",
		"StrictHostKeyChecking=accept-new",
		"ServerAliveInterval=15",
		"ServerAliveCountMax=3",
		"Compression=yes",
		"ControlMaster=auto",
		"ControlPath=~/.ssh/zeta-%C",
		"ControlPersist=300",
	} {
		if !strings.Contains(cmd, "-o "+Quote(opt)) {
			t.Errorf("debianSSHCommand missing option %q:\n%s", opt, cmd)
		}
	}
	if !strings.HasPrefix(cmd, "exec ssh -T ") || !strings.HasSuffix(cmd, " -- 'dev-box' 'echo '\\''ok'\\'''") {
		t.Errorf("unexpected debianSSHCommand:\n%s", cmd)
	}

	gotClose := closeMastersCommand([]string{"dev-box", "ssh://me@example.com:2222"})
	wantClose := "ssh -o 'ControlPath=~/.ssh/zeta-%C' -O exit -- 'dev-box' 2>/dev/null; " +
		"ssh -o 'ControlPath=~/.ssh/zeta-%C' -O exit -- 'ssh://me@example.com:2222' 2>/dev/null; exit 0"
	if gotClose != wantClose {
		t.Errorf("closeMastersCommand =\n%s\nwant:\n%s", gotClose, wantClose)
	}
}

func TestDebianSSHTransportAndCloseMastersExecution(t *testing.T) {
	f := newFakeDebian(t)
	sshLog := filepath.Join(f.dir, "ssh.log")
	// 放一个假 ssh 到 binDir：记录参数；-O exit 直接退出 0；否则执行远端命令（最后一项参数）
	fakeSSH := `#!/bin/sh
printf '%s\n' "$*" >> ` + Quote(sshLog) + `
for a in "$@"; do
  if [ "$a" = "exit" ]; then exit 0; fi
done
# 最后一个参数是 remote 命令
for last; do :; done
exec /bin/sh -c "$last"
`
	if err := os.WriteFile(filepath.Join(f.binDir, "ssh"), []byte(fakeSSH), 0o755); err != nil {
		t.Fatal(err)
	}

	h := sshlink.Host{ID: "r-deb", Target: "prod-box", Home: "/home/prod", Via: sshlink.ViaDebian}
	shell := NewDebianSSHShell(f.env, h, testName, "Asia/Tokyo")
	r, err := shell.Run(`printf '%s|%s' "$ZETA_NAME" "$TZ"`, nil, 10*time.Second, false)
	if err != nil || r.Code != 0 || r.Stdout != testName+"|Asia/Tokyo" {
		t.Fatalf("ViaDebian Run failed: err=%v res=%+v", err, r)
	}
	if prob := shell.LinkProblem(sshlink.Result{Code: sshlink.ConnectionFailed, Stderr: "Connection refused"}); !strings.Contains(prob, "prod-box") || !strings.Contains(prob, "Connection refused") {
		t.Errorf("ViaDebian LinkProblem = %q", prob)
	}
	if err := CloseMasters(f.env, []string{"prod-box", "prod-box", "other-box"}, 10*time.Second); err != nil {
		t.Fatalf("CloseMasters: %v", err)
	}
	logged, err := os.ReadFile(sshLog)
	if err != nil {
		t.Fatal(err)
	}
	text := string(logged)
	if !strings.Contains(text, "ControlMaster=auto") || !strings.Contains(text, "Compression=yes") {
		t.Errorf("ssh invocation missing ControlMaster/Compression:\n%s", text)
	}
	if !strings.Contains(text, "-o ControlPath=~/.ssh/zeta-%C -O exit -- prod-box") ||
		!strings.Contains(text, "-o ControlPath=~/.ssh/zeta-%C -O exit -- other-box") {
		t.Errorf("CloseMasters calls missing:\n%s", text)
	}
}

func TestDebianOpenSSHEnvIntegration(t *testing.T) {
	f := newFakeDebian(t)
	sshDir := filepath.Join(f.home, ".ssh")
	confD := filepath.Join(sshDir, "conf dir")
	if err := os.MkdirAll(confD, 0o700); err != nil {
		t.Fatal(err)
	}
	signer, pemText := sshtest.NewKeyPEM(t, "")
	keyPath := filepath.Join(sshDir, "id_zeta")
	if err := os.WriteFile(keyPath, []byte(pemText), 0o600); err != nil {
		t.Fatal(err)
	}
	mainCfg := "Include conf.d/*.conf\nHost alpha *\n  HostName 10.1.2.3\n  User dev\n  Port 2200\n  IdentityFile ~/.ssh/id_zeta\n"
	if err := os.MkdirAll(filepath.Join(sshDir, "conf.d"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(mainCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "conf.d", "01.conf"), []byte("Include ../config\nHost beta gamma\n  HostName 10.1.2.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confD, "space.conf"), []byte("Host spaced\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	env := NewDebianOpenSSHEnv(f.env)
	if !env.IsFile(keyPath) || env.IsFile(filepath.Join(sshDir, "no-such-file")) {
		t.Fatal("IsFile mismatch")
	}
	if _, err := env.ReadFile(filepath.Join(sshDir, "no-such-file")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing ReadFile err = %v, want os.ErrNotExist", err)
	}
	matches, err := env.Glob(filepath.Join(confD, "*.conf"))
	if err != nil || !reflect.DeepEqual(matches, []string{filepath.Join(confD, "space.conf")}) {
		t.Fatalf("Glob with space = %v, err=%v", matches, err)
	}
	// 命令注入字符串在 Glob 中绝不能被执行
	marker := filepath.Join(f.dir, "pwned")
	if _, err := env.Glob(filepath.Join(confD, "$(touch "+marker+")*")); err != nil {
		t.Fatalf("Glob injection test err=%v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("Glob executed command substitution!")
	}

	// OpenSSH.ConfigHosts + OpenSSH.Resolve 端到端集成（真实 ssh -G 按 /etc/passwd 找 ~/.ssh/config，所以测试里传 -F）
	o := f.env.OpenSSH()
	aliases, err := o.ConfigHosts()
	if err != nil {
		t.Fatalf("ConfigHosts: %v", err)
	}
	if want := []string{"alpha", "beta", "gamma"}; !reflect.DeepEqual(aliases, want) {
		t.Fatalf("ConfigHosts = %v, want %v", aliases, want)
	}
	o.Config = filepath.Join(sshDir, "config")
	route, err := o.Resolve("alpha", "")
	if err != nil {
		t.Fatalf("Resolve(alpha): %v", err)
	}
	if route.Target.String() != "dev@10.1.2.3:2200" || len(route.Signers) != 1 {
		t.Fatalf("route = %+v", route)
	}
	if ssh.FingerprintSHA256(route.Signers[0].PublicKey()) != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatal("resolved wrong signer via DebianOpenSSHEnv")
	}

	// 非零退出码映射到配置错误而非「未找到客户端」
	badSSH := "#!/bin/sh\necho 'Bad configuration option: oops' >&2\nexit 255\n"
	if err := os.WriteFile(filepath.Join(f.binDir, "bad-ssh"), []byte(badSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	oBad := &sshlink.OpenSSH{Home: f.home, LocalUser: "zeta", SSH: "bad-ssh", Env: env}
	var sshErr *sshlink.Error
	if _, err := oBad.Resolve("alpha", ""); !errors.As(err, &sshErr) || sshErr.Code != sshlink.CodeConfigInvalid || !strings.Contains(sshErr.Detail, "Bad configuration option") {
		t.Fatalf("bad ssh exit error = %v, want CodeConfigInvalid", err)
	}
}

func TestDebianConfigHostsSingleSuSemanticsAndSafety(t *testing.T) {
	f := newFakeDebian(t)
	suCalls := func() int {
		data, err := os.ReadFile(f.suLog)
		if err != nil {
			return 0
		}
		return len(nonEmptyLines(string(data)))
	}
	resetSuLog := func() {
		_ = os.Remove(f.suLog)
	}

	// 1. 尚无 ~/.ssh/config 时返回空切片且无错，仅执行 1 次 su
	resetSuLog()
	aliases, err := f.env.ConfigHosts()
	if err != nil || len(aliases) != 0 {
		t.Fatalf("missing config = %v, err=%v", aliases, err)
	}
	if n := suCalls(); n != 1 {
		t.Fatalf("missing config su calls = %d, want 1", n)
	}

	// 2. 完整语义：config + config.local + 多级 Include + 符号链接循环 + 深度限制 + 空白 HOME + 命令注入防护
	spacedHome := filepath.Join(f.dir, "home with space")
	sshDir := filepath.Join(spacedHome, ".ssh")
	confD := filepath.Join(sshDir, "conf.d")
	extraDir := filepath.Join(f.dir, "extra-ssh")
	for _, p := range []string{confD, filepath.Join(confD, "subdir.conf"), extraDir} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	absConf := filepath.Join(extraDir, "abs.conf")
	if err := os.WriteFile(absConf, []byte("Host abs-host\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tildeConf := filepath.Join(spacedHome, "tilde.conf")
	if err := os.WriteFile(tildeConf, []byte("Host tilde-host\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(f.dir, "pwned-config")
	if err := os.WriteFile(filepath.Join(f.binDir, "pwn"), []byte("#!/bin/sh\ntouch "+Quote(marker)+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mainCfg := strings.Join([]string{
		"Include conf.d/*.conf # trailing comment ignored",
		"Include ~/tilde.conf " + absConf,
		"Include $(pwn)* `pwn`*",
		"Host alpha *",
		"  HostName 10.0.0.1",
		"host beta gamma",
		"Host *.example.com !bad alpha",
		"Hostname ignored-line",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(mainCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	// 01.conf 反向引用 ../config，并被符号链接 loop.conf 指向，测试 readlink -f 防循环
	if err := os.WriteFile(filepath.Join(confD, "01.conf"), []byte("Include ../config\nInclude conf.d/loop.conf\nHost inc-1 beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(confD, "01.conf"), filepath.Join(confD, "loop.conf")); err != nil {
		t.Fatal(err)
	}
	// 9 层链条验证 depth <= 8 截断：config(0) -> d1(1) -> ... -> d8(8) -> d9(9，被跳过)
	for depth := 1; depth <= 9; depth++ {
		var body string
		if depth < 9 {
			body = "Include conf.d/d" + strconv.Itoa(depth+1) + ".chain\n"
		}
		body += "Host depth-" + strconv.Itoa(depth) + "\n"
		if err := os.WriteFile(filepath.Join(confD, "d"+strconv.Itoa(depth)+".chain"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(confD, "02.conf"), []byte("Include conf.d/d1.chain\nHost inc-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "config.local"), []byte("Host local-only alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := f.env.Config()
	cfg.Home = spacedHome
	f.env.SetConfig(cfg)

	resetSuLog()
	aliases, err = f.env.ConfigHosts()
	if err != nil {
		t.Fatalf("ConfigHosts: %v", err)
	}
	if n := suCalls(); n != 1 {
		t.Fatalf("multi-include ConfigHosts su calls = %d, want 1", n)
	}
	want := []string{
		"alpha", "beta", "gamma",
		"inc-1", "inc-2",
		"depth-1", "depth-2", "depth-3", "depth-4", "depth-5", "depth-6", "depth-7",
		"tilde-host", "abs-host", "local-only",
	}
	// config(0) -> 02.conf(1) -> d1(2) -> ... -> d7(8)，d8 为 depth 9 应被限深跳过
	if !reflect.DeepEqual(aliases, want) {
		t.Fatalf("ConfigHosts = %v\nwant:         %v", aliases, want)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("ConfigHosts executed command substitution!")
	}

	// 3. su 失败时返回包含 stderr 的错误，不当成空列表
	brokenSu := filepath.Join(f.dir, "broken-su")
	if err := os.WriteFile(brokenSu, []byte("#!/bin/sh\necho 'su: permission denied' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.env.SetSuBinary(brokenSu)
	if _, err := f.env.ConfigHosts(); err == nil || !strings.Contains(err.Error(), "su: permission denied") {
		t.Fatalf("broken su err = %v, want permission denied", err)
	}
}

// 进程退出、Wait 返回以后，它写出的输出还读得到，和 SSH 会话一样：上传是一边等退出一边读结果那一行的，
// 读的那边慢一步（设备正忙）时输出不能丢，丢了就是「退出码 0、没有路径」，被当成没传上去。
func TestDebianOutputReadableAfterWait(t *testing.T) {
	f := newFakeDebian(t)
	p, err := NewLocalShell(f.env, testName).StartPlain(`printf 'out-line\n'; printf 'err-line\n' >&2`)
	if err != nil {
		t.Fatal(err)
	}
	_ = p.Stdin.Close()
	if code := p.Wait(); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	out, err := io.ReadAll(p.Stdout)
	if err != nil || string(out) != "out-line\n" {
		t.Errorf("stdout after Wait = %q, %v; want the whole output", out, err)
	}
	errOut, err := io.ReadAll(p.Stderr)
	if err != nil || string(errOut) != "err-line\n" {
		t.Errorf("stderr after Wait = %q, %v; want the whole output", errOut, err)
	}
}

// 命令留下的后台进程还拿着标准输出时，Close 以后读的那边照样结束，不等那个进程。
func TestDebianCloseEndsReadsHeldOpenByBackgroundProcess(t *testing.T) {
	f := newFakeDebian(t)
	held := filepath.Join(f.dir, "held.pid")
	// setsid 让它不在要查杀的那棵子树的会话里；写下 pid，测完由这边收掉
	p, err := NewLocalShell(f.env, testName).StartPlain("setsid sh -c 'echo $$ > " + Quote(held) + "; exec sleep 600' & printf 'ready\\n'")
	if err != nil {
		t.Fatal(err)
	}
	// 测试中途失败时也收掉：进程号从它自己写的文件里取
	t.Cleanup(func() {
		data, _ := os.ReadFile(held)
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			if proc, err := os.FindProcess(pid); err == nil {
				_ = proc.Kill()
			}
		}
	})
	waitFileLines(t, held, 1)
	line, err := bufio.NewReader(p.Stdout).ReadString('\n')
	if err != nil || line != "ready\n" {
		t.Fatalf("first line = %q, %v", line, err)
	}
	if code := p.Wait(); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	done := make(chan error, 1)
	go func() { _, err := io.ReadAll(p.Stdout); done <- err }()
	p.Close()
	if err := <-done; err == nil {
		t.Error("read ended without an error although a background process still holds the pipe")
	}
}

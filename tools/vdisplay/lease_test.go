package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func lockEnv(extra ...string) []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "ZETA_PHONE_OWNER=") &&
			!strings.HasPrefix(e, "ZETA_PHONE_TICKET=") &&
			!strings.HasPrefix(e, "ZETA_PHONE_SERIAL=") &&
			!strings.HasPrefix(e, "ZETA_DEVICE=") {
			env = append(env, e)
		}
	}
	return append(env, extra...)
}

func writeExec(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// readScripts 读一遍测试要跑的 tools/ 下的脚本：子进程读的脚本 go test 缓存看不见，由测试进程先读一遍。
func readScripts(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := os.ReadFile(filepath.Join("..", name)); err != nil {
			t.Fatal(err)
		}
	}
}

func run(t *testing.T, env []string, argv ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), string(out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}

func TestPhoneLockCheck(t *testing.T) {
	const owner, ticket = "ZETA_PHONE_OWNER=", "ZETA_PHONE_TICKET=7"
	cases := []struct {
		kind string
		env  []string
		ok   bool
	}{
		{"main", nil, false},
		{"main", []string{owner}, false},
		{"main", []string{owner + "task"}, false},
		{"main", []string{owner + "task", ticket}, false},
		{"main", []string{owner + "main", ticket}, false},
		{"main", []string{ticket}, false},
		{"main", []string{owner + "main"}, true},
		{"emu", nil, true},
		{"dev", []string{owner + "main"}, true},
		{"emu", []string{owner + "task"}, false},
		{"emu", []string{owner + "task", ticket}, true},
	}
	readScripts(t, "phone-lock")
	for _, c := range cases {
		cmd := exec.Command("../phone-lock", "--check", c.kind)
		cmd.Env = lockEnv(c.env...)
		out, err := cmd.CombinedOutput()
		if (err == nil) != c.ok {
			t.Errorf("phone-lock --check %s with %q: allowed=%v, want %v\n%s", c.kind, c.env, err == nil, c.ok, out)
		}
	}
}

// 带 --release 时 connect 先问 phone-lock --check main，phone-run 里也问，
// 被拒绝就带着它的退出码退出；测试版在 phone-run 里不问，但必须核对目标序列号在线。子进程里跑 connect：它失败时直接退出。
func TestReleaseAsksPhoneLock(t *testing.T) {
	if dir := os.Getenv("VD_TEST_TOOLS"); dir != "" {
		v := &vd{tools: dir, sdk: os.Getenv("ANDROID_HOME"), dev: os.Getenv("VD_TEST_RELEASE") == ""}
		v.connect()
		return
	}
	const refuse = "echo \"$*\" >>\"$0.log\"\n[ \"$1\" = --check ] && exit 2\nexit 0"
	cases := []struct {
		name     string
		env      []string
		adbState string
		asked    string
		status   int
	}{
		{"release in phone-run", []string{"VD_TEST_RELEASE=1", "ZETA_PHONE_TICKET=7", "ZETA_PHONE_SERIAL=phone-1"}, "device", "--check main\n", 2},
		{"release on the workstation", []string{"VD_TEST_RELEASE=1", "ZETA_PHONE_SERIAL=phone-1"}, "device", "--check main\n", 2},
		{"test build in phone-run", []string{"ZETA_PHONE_TICKET=7"}, "device", "", 0},
		{"phone missing serial", []string{"ZETA_DEVICE=phone", "ZETA_PHONE_TICKET=7"}, "device", "", 1},
		{"phone emulator serial rejected", []string{"ZETA_DEVICE=phone", "ZETA_PHONE_SERIAL=emulator-5554", "ZETA_PHONE_TICKET=7"}, "device", "", 1},
		{"offline device rejected", []string{"ZETA_PHONE_TICKET=7"}, "offline", "", 1},
	}
	for _, c := range cases {
		dir := t.TempDir()
		sdk := t.TempDir()
		lock := filepath.Join(dir, "phone-lock")
		writeExec(t, lock, refuse)
		writeExec(t, filepath.Join(sdk, "platform-tools", "adb"),
			"if [ \"$3\" = get-state ]; then echo "+c.adbState+"; [ "+c.adbState+" = device ]; exit $?; fi\nexit 0")
		env := append(lockEnv(c.env...), "VD_TEST_TOOLS="+dir, "ANDROID_HOME="+sdk)
		status, out := run(t, env, os.Args[0], "-test.run=^TestReleaseAsksPhoneLock$")
		asked, _ := os.ReadFile(lock + ".log")
		if status != c.status || string(asked) != c.asked {
			t.Errorf("%s: exit %d after asking phone-lock %q, want exit %d after %q\n%s", c.name, status, asked, c.status, c.asked, out)
		}
	}
}

// install.sh --release 必须先过 phone-lock（仅主会话放行）和真机序列号校验，不通过就在下载前停下（退出码 2）。
func TestInstallReleaseAsksPhoneLock(t *testing.T) {
	readScripts(t, "install.sh", "config.sh", "phone-lock")
	bin := t.TempDir()
	writeExec(t, filepath.Join(bin, "gh"), "exit 9")
	basePath := "PATH=" + bin + ":" + os.Getenv("PATH")

	for owner, want := range map[string]int{"": 2, "task": 2, "main": 9} {
		env := []string{basePath, "ZETA_PHONE_SERIAL=phone-123"}
		if owner != "" {
			env = append(env, "ZETA_PHONE_OWNER="+owner)
		}
		if status, out := run(t, lockEnv(env...), "../install.sh", "--release"); status != want {
			t.Errorf("install.sh --release with owner %q: exit %d, want exit %d\n%s", owner, status, want, out)
		}
	}
	// 主会话但缺真机序列号或误指模拟器：在下载前以 2 退出，不调用 gh
	for _, serial := range []string{"", "emulator-5554"} {
		env := []string{basePath, "ZETA_PHONE_OWNER=main"}
		if serial != "" {
			env = append(env, "ZETA_PHONE_SERIAL="+serial)
		}
		if status, out := run(t, lockEnv(env...), "../install.sh", "--release"); status != 2 {
			t.Errorf("install.sh --release with serial %q: exit %d, want exit 2\n%s", serial, status, out)
		}
	}
}

// 验证 tools/config.sh 的统一设备选择、adb -s 目标传递、哈希跳过、真机 su 提权与签名不匹配不卸载重装。
func TestConfigInstallApk(t *testing.T) {
	readScripts(t, "config.sh")
	tmp := t.TempDir()
	apk := filepath.Join(tmp, "test.apk")
	payload := []byte("fake-apk-bytes")
	if err := os.WriteFile(apk, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(sum[:])

	sdk := t.TempDir()
	logFile := filepath.Join(tmp, "adb.log")
	adbScript := `
echo "$*" >> "$FAKE_ADB_LOG"
serial=$2
cmd=$3
if [ "$cmd" = get-state ]; then
  [ "$serial" = "$FAKE_ONLINE_SERIAL" ] && { echo device; exit 0; }
  echo offline
  exit 1
fi
if [ "$cmd" = shell ]; then
  shift 3
  [ "$1" = -T ] && shift
  body=$1
  case "$body" in
    *"pm path"*)
      [ -n "$FAKE_INSTALLED_PATH" ] && echo "package:$FAKE_INSTALLED_PATH"
      exit 0
      ;;
    *"sha256sum"*)
      echo "$FAKE_INSTALLED_HASH  $FAKE_INSTALLED_PATH"
      exit 0
      ;;
    *"pm install"*)
      cat >/dev/null
      echo "$FAKE_INSTALL_OUT"
      exit "${FAKE_INSTALL_RC:-0}"
      ;;
  esac
fi
exit 0
`
	writeExec(t, filepath.Join(sdk, "platform-tools", "adb"), adbScript)

	runInstall := func(extra []string, args string) (int, string, string) {
		t.Helper()
		_ = os.Remove(logFile)
		env := append(lockEnv(extra...), "ANDROID_HOME="+sdk, "FAKE_ADB_LOG="+logFile)
		code, out := run(t, env, "bash", "-euo", "pipefail", "-c", "source ../config.sh && "+args)
		logged, _ := os.ReadFile(logFile)
		return code, out, string(logged)
	}

	// 1. 哈希一致时跳过安装（真机走 su -c）
	code, out, logged := runInstall([]string{
		"FAKE_ONLINE_SERIAL=phone-99",
		"FAKE_INSTALLED_PATH=/data/app/base.apk",
		"FAKE_INSTALLED_HASH=" + wantHash,
	}, "zeta_install_apk phone phone-99 com.dzshzx.zeta.dev "+apk+" 1")
	if code != 0 || !strings.Contains(out, "不重装") || !strings.Contains(logged, "-s phone-99 shell -T su -c") {
		t.Fatalf("hash skip phone: code=%d out=%q log=%q", code, out, logged)
	}

	// 2. 真机正式版：使用 su -c，不带 -d
	code, out, logged = runInstall([]string{
		"FAKE_ONLINE_SERIAL=phone-99",
		"FAKE_INSTALL_OUT=Success",
	}, "zeta_install_apk phone phone-99 com.dzshzx.zeta "+apk+" 0")
	if code != 0 || !strings.Contains(logged, "-s phone-99 shell -T su -c 'timeout 300 pm install -r -S ") || strings.Contains(logged, " -d ") {
		t.Fatalf("release phone install: code=%d out=%q log=%q", code, out, logged)
	}

	// 3. 模拟器测试版：不走 su -c，带 -r -d
	code, out, logged = runInstall([]string{
		"FAKE_ONLINE_SERIAL=emulator-5554",
		"FAKE_INSTALL_OUT=Success",
	}, "zeta_install_apk emu emulator-5554 com.dzshzx.zeta.dev "+apk+" 1")
	if code != 0 || !strings.Contains(logged, "-s emulator-5554 shell -T timeout 300 pm install -r -d -S ") || strings.Contains(logged, "su -c") {
		t.Fatalf("emu dev install: code=%d out=%q log=%q", code, out, logged)
	}

	// 4. 目标离线时停止，不回退、不调 pm install
	code, out, logged = runInstall([]string{
		"FAKE_ONLINE_SERIAL=emulator-5554",
		"FAKE_INSTALL_OUT=Success",
	}, "zeta_install_apk phone phone-99 com.dzshzx.zeta.dev "+apk+" 1")
	if code == 0 || strings.Contains(logged, "pm install") {
		t.Fatalf("offline target must stop: code=%d out=%q log=%q", code, out, logged)
	}

	// 5. 签名不匹配时停止，绝不卸载重装
	code, out, logged = runInstall([]string{
		"FAKE_ONLINE_SERIAL=phone-99",
		"FAKE_INSTALL_OUT=Failure [INSTALL_FAILED_UPDATE_INCOMPATIBLE]",
		"FAKE_INSTALL_RC=1",
	}, "zeta_install_apk phone phone-99 com.dzshzx.zeta "+apk+" 0")
	if code == 0 || !strings.Contains(out, "签名不匹配") || strings.Contains(logged, "uninstall") {
		t.Fatalf("signature mismatch must stop without uninstall: code=%d out=%q log=%q", code, out, logged)
	}
}

// 有 phone-run 在排队时，直接用（不在 phone-run 里）拿的租约 3 分钟没动静就让给它；没到时说清楚什么时候作废。
func TestIdleDirectLeaseYieldsToQueue(t *testing.T) {
	readScripts(t, "phone-lock")
	dir := t.TempDir()
	lease := filepath.Join(dir, "zeta-phone.lease")
	waiting := lockEnv("XDG_RUNTIME_DIR="+dir, "ZETA_PHONE_OWNER=task", "ZETA_PHONE_TICKET="+strconv.Itoa(os.Getpid()))
	hold := func(idle time.Duration) {
		t.Helper()
		if err := os.WriteFile(lease, []byte("main "+strconv.FormatInt(time.Now().Add(-idle).Unix(), 10)+" \n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	hold(time.Minute)
	if code, out := run(t, waiting, "../phone-lock", "dev"); code != 75 || !strings.Contains(out, "作废") {
		t.Fatalf("直接用的一分钟前还在用，却让了或没说什么时候作废：%d %s", code, out)
	}
	hold(4 * time.Minute)
	if code, out := run(t, waiting, "../phone-lock", "dev"); code != 0 {
		t.Fatalf("直接用的四分钟没动静，排队的还拿不到：%d %s", code, out)
	}
	if got, _ := os.ReadFile(lease); !strings.HasPrefix(string(got), "task ") {
		t.Fatalf("租约：%q", got)
	}
	// 没人排队时照 15 分钟：主会话自己接着用，续租
	hold(4 * time.Minute)
	if code, out := run(t, lockEnv("XDG_RUNTIME_DIR="+dir, "ZETA_PHONE_OWNER=main"), "../phone-lock", "dev"); code != 0 {
		t.Fatalf("主会话续租：%d %s", code, out)
	}
}

package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type emuSandbox struct {
	repo    string
	home    string
	sdk     string
	runDir  string
	binDir  string
	testDir string
	avdDir  string
	cgFile  string
	cgRoot  string
	env     []string
}

func cleanEmuBaseEnv() []string {
	drop := []string{
		"HOME=", "ANDROID_HOME=", "XDG_RUNTIME_DIR=", "PATH=", "BASH_ENV=", "ENV=",
		"ZETA_AVD=", "ZETA_EMU_FOR=", "ZETA_EMU_DISPLAY=", "ZETA_EMU_GPU=", "ZETA_EMU_GRACE_SEC=",
		"ZETA_PHONE_OWNER=", "ZETA_PHONE_TICKET=", "ZETA_DEVICE=",
		"ZETA_CGROUP_FILE=", "ZETA_CG_ROOT=",
		"AGENT_LOAD_GATE=", "AGENT_LOAD_GATE_LEASE=", "_ZETA_EMU_BOOT_GATED=", "_ZETA_EMU_ROOT_WARN_ONLY=", "_ZETA_GRADLE_GATED=",
		"CI=", "GITHUB_ACTIONS=", "http_proxy=", "https_proxy=", "GALLIUM_DRIVER=",
		"ANDROID_EMULATOR_WAIT_TIME_BEFORE_KILL=", "ZETA_TEST_DIR=", "ZETA_GRADLE_SLOTS=",
	}
	var env []string
	for _, kv := range os.Environ() {
		skip := false
		for _, prefix := range drop {
			if strings.HasPrefix(kv, prefix) {
				skip = true
				break
			}
		}
		if !skip {
			env = append(env, kv)
		}
	}
	return env
}

func fakeSystemdSocket(t *testing.T, runDir string) {
	t.Helper()
	bus := filepath.Join(runDir, "bus")
	ln, err := net.Listen("unix", bus)
	if err != nil {
		t.Fatalf("listen fake bus socket %s: %v", bus, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
}

func newCgroupFixture(t *testing.T, root string) (cgFile, cgRoot string) {
	t.Helper()
	cgRoot = filepath.Join(root, "cg")
	sliceDir := filepath.Join(cgRoot, "user.slice/app-agent.slice")
	if err := os.MkdirAll(sliceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sliceDir, "cpu.max"), []byte("900000 100000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cgFile = filepath.Join(root, "cgroup")
	if err := os.WriteFile(cgFile, []byte("0::/user.slice/app-agent.slice/agent-cpu-demo.scope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return cgFile, cgRoot
}

func newEmuSandbox(t *testing.T) *emuSandbox {
	t.Helper()
	readScripts(t, "own-scope.sh", "emu", "gradle", "config.sh")
	loadGate, err := os.ReadFile(filepath.Join("..", "..", "scripts/load-gate.sh"))
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	// Keep runDir short enough for a Unix domain socket even under long test names.
	runDir, err := os.MkdirTemp("", "zr-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runDir) })

	sb := &emuSandbox{
		repo:    filepath.Join(root, "repo"),
		home:    filepath.Join(root, "home"),
		sdk:     filepath.Join(root, "sdk"),
		runDir:  runDir,
		binDir:  filepath.Join(root, "bin"),
		testDir: filepath.Join(root, "state"),
	}
	sb.avdDir = filepath.Join(sb.home, ".android/avd/test-avd.avd")
	for _, d := range []string{
		filepath.Join(sb.repo, "tools"),
		filepath.Join(sb.repo, "scripts"),
		filepath.Join(sb.sdk, "platform-tools"),
		filepath.Join(sb.sdk, "emulator"),
		sb.binDir,
		sb.testDir,
		sb.avdDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{"own-scope.sh", "emu", "gradle", "config.sh"} {
		b, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sb.repo, "tools", name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sb.repo, "scripts/load-gate.sh"), loadGate, 0o644); err != nil {
		t.Fatal(err)
	}
	writeExec(t, filepath.Join(sb.repo, "tools/java-home"), "echo /nonexistent")
	writeExec(t, filepath.Join(sb.repo, "gradlew"), `
cat "$ZETA_TEST_DIR/booted" >"$ZETA_TEST_DIR/gradle-saw-booted"
if [ -e "$ZETA_TEST_DIR/keyguard-ready" ]; then
  echo 1 >"$ZETA_TEST_DIR/gradle-saw-keyguard"
else
  echo 0 >"$ZETA_TEST_DIR/gradle-saw-keyguard"
fi
touch "$ZETA_TEST_DIR/gradle-started"
`)

	iniPath := filepath.Join(sb.home, ".android/avd/test-avd.ini")
	if err := os.WriteFile(iniPath, []byte("avd.ini.encoding=UTF-8\r\npath="+sb.avdDir+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sb.testDir, "booted"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sb.testDir, "keyguard-ready"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeExec(t, filepath.Join(sb.sdk, "platform-tools/adb"), `
case "$*" in
  *"start-server"*) exit 0 ;;
  *"getprop sys.boot_completed"*) cat "$ZETA_TEST_DIR/booted" 2>/dev/null || echo 0 ;;
  *"dumpsys activity services com.android.systemui/.keyguard.KeyguardService"*)
    touch "$ZETA_TEST_DIR/dumpsys-polled"
    if [ -e "$ZETA_TEST_DIR/keyguard-ready" ]; then
      printf 'ACTIVITY MANAGER SERVICES\n  * ServiceRecord{123 u0 com.android.systemui/.keyguard.KeyguardService}\n    app=ProcessRecord{1137:com.android.systemui}\n'
    else
      printf 'ACTIVITY MANAGER SERVICES\n  * ServiceRecord{123 u0 com.android.systemui/.keyguard.KeyguardService}\n    app=ProcessRecord{1137:com.android.systemui}\n    executeNesting=1\n'
    fi
    ;;
  *"id -u"*) echo 0 ;;
  *"pm list packages"*) exit 0 ;;
  *"emu kill"*) touch "$ZETA_TEST_DIR/emu-exit" ;;
esac
exit 0
`)
	writeExec(t, filepath.Join(sb.sdk, "emulator/qemu-img"), `
[ "$1" = snapshot ] && [ "$2" = -l ] || exit 2
if [ -f "$3.snaps" ]; then
  cat "$3.snaps"
fi
exit 0
`)
	writeExec(t, filepath.Join(sb.sdk, "emulator/emulator"), `
if [ "$1" = -list-avds ]; then
  echo test-avd
  exit 0
fi
printf 'KILL_WAIT=%s ARGS=%s\n' "${ANDROID_EMULATOR_WAIT_TIME_BEFORE_KILL:-}" "$*" >>"$ZETA_TEST_DIR/emu-launch.log"
printf '%s\n' "$$" >"$ZETA_TEST_DIR/emu.pid.tmp"
mv -f "$ZETA_TEST_DIR/emu.pid.tmp" "$ZETA_TEST_DIR/emu.pid"
i=0
while [ ! -e "$ZETA_TEST_DIR/emu-exit" ] && [ "$i" -lt 600 ]; do
  sleep 0.05
  i=$((i + 1))
done
`)
	writeExec(t, filepath.Join(sb.binDir, "ss"), `
case "$*" in
  *"sport = :5554"*)
    if [ -s "$ZETA_TEST_DIR/emu.pid" ]; then
      pid=$(cat "$ZETA_TEST_DIR/emu.pid")
      if kill -0 "$pid" 2>/dev/null; then
        printf 'LISTEN 0 128 127.0.0.1:5554 0.0.0.0:* users:(("emulator",pid=%s,fd=10))\n' "$pid"
      fi
    fi
    ;;
esac
exit 0
`)
	writeExec(t, filepath.Join(sb.binDir, "glxinfo"), `exit 1`)
	writeExec(t, filepath.Join(sb.binDir, "systemd-run"), `
printf '%s\n' "$*" >>"$ZETA_TEST_DIR/systemd-run.log"
case "$*" in
  *"--unit=zeta-emu-stop-"*) exit 0 ;;
esac
while [ "$#" -gt 0 ]; do
  if [ "$1" = -- ]; then
    shift
    exec "$@"
  fi
  shift
done
exit 2
`)
	writeExec(t, filepath.Join(sb.binDir, "agent-hooks"), `
printf 'GATED=%s ARGS=%s\n' "${_ZETA_EMU_BOOT_GATED:-}" "$*" >>"$ZETA_TEST_DIR/agent-hooks.log"
touch "$ZETA_TEST_DIR/agent-hooks-entered"
while [ "$#" -gt 0 ]; do
  if [ "$1" = -- ]; then
    shift
    break
  fi
  shift
done
rc=0
"$@" || rc=$?
touch "$ZETA_TEST_DIR/agent-hooks-exited"
exit "$rc"
`)

	fakeSystemdSocket(t, sb.runDir)
	sb.cgFile, sb.cgRoot = newCgroupFixture(t, root)
	sb.env = append(cleanEmuBaseEnv(),
		"HOME="+sb.home,
		"ANDROID_HOME="+sb.sdk,
		"XDG_RUNTIME_DIR="+sb.runDir,
		"PATH="+sb.binDir+":"+os.Getenv("PATH"),
		"ZETA_AVD=test-avd",
		"ZETA_EMU_FOR=test-emu",
		"ZETA_EMU_DISPLAY=:99",
		"ZETA_EMU_GPU=auto",
		"ZETA_CGROUP_FILE="+sb.cgFile,
		"ZETA_CG_ROOT="+sb.cgRoot,
		"ZETA_TEST_DIR="+sb.testDir,
	)

	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(sb.testDir, "emu-exit"), nil, 0o644)
		if b, err := os.ReadFile(filepath.Join(sb.testDir, "emu.pid")); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 0 {
				if p, err := os.FindProcess(pid); err == nil {
					_ = p.Kill()
				}
			}
		}
	})
	return sb
}

func (sb *emuSandbox) envWith(extra ...string) []string {
	env := make([]string, 0, len(sb.env)+len(extra))
	env = append(env, sb.env...)
	return append(env, extra...)
}

func (sb *emuSandbox) setSnapshot(t *testing.T, forceCold bool, texturesSize int, userdataHasTag, cacheHasTag bool) {
	t.Helper()
	snapDir := filepath.Join(sb.avdDir, "snapshots/default_boot")
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "fastboot.forceColdBoot=no\n"
	if forceCold {
		cfg = "fastboot.forceColdBoot=yes\n"
	}
	if err := os.WriteFile(filepath.Join(sb.avdDir, "config.ini"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"snapshot.pb", "ram.bin"} {
		if err := os.WriteFile(filepath.Join(snapDir, f), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(snapDir, "textures.bin"), make([]byte, texturesSize), 0o644); err != nil {
		t.Fatal(err)
	}
	const withTag = "Snapshot list:\nID TAG VM SIZE DATE VM CLOCK\n1 default_boot 0 B 2026-01-01 00:00:00 00:00:00.000\n"
	const withoutTag = "Snapshot list:\nID TAG VM SIZE DATE VM CLOCK\n1 other_snap 0 B 2026-01-01 00:00:00 00:00:00.000\n"
	for _, item := range []struct {
		name string
		has  bool
	}{
		{"userdata-qemu.img.qcow2", userdataHasTag},
		{"cache.img.qcow2", cacheHasTag},
	} {
		p := filepath.Join(sb.avdDir, item.name)
		if err := os.WriteFile(p, []byte("qcow2"), 0o644); err != nil {
			t.Fatal(err)
		}
		snaps := withoutTag
		if item.has {
			snaps = withTag
		}
		if err := os.WriteFile(p+".snaps", []byte(snaps), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (sb *emuSandbox) setBooted(t *testing.T, v string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(sb.testDir, "booted"), []byte(v+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (sb *emuSandbox) setKeyguardReady(t *testing.T, ready bool) {
	t.Helper()
	p := filepath.Join(sb.testDir, "keyguard-ready")
	if ready {
		if err := os.WriteFile(p, []byte("1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func awaitCondition(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s 内没等到：%s", timeout, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestOwnScopeForwardsExtraProps(t *testing.T) {
	readScripts(t, "own-scope.sh")
	root := t.TempDir()
	runDir, err := os.MkdirTemp("", "zr-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runDir) })
	fakeSystemdSocket(t, runDir)
	cgFile, cgRoot := newCgroupFixture(t, root)
	binDir := filepath.Join(root, "bin")
	writeExec(t, filepath.Join(binDir, "systemd-run"), `printf '%s\n' "$@"`)

	env := append(cleanEmuBaseEnv(),
		"HOME="+root,
		"PATH="+binDir+":"+os.Getenv("PATH"),
		"XDG_RUNTIME_DIR="+runDir,
		"ZETA_CGROUP_FILE="+cgFile,
		"ZETA_CG_ROOT="+cgRoot,
	)
	rc, out := run(t, env, "bash", "-euo", "pipefail", "-c",
		`source "$1" && own_scope zeta-emu 8G -p CPUWeight=10000 && printf '%s\n' "${OWN_SCOPE[@]}"`,
		"test", filepath.Join("..", "own-scope.sh"))
	if rc != 0 {
		t.Fatalf("own_scope 退出码 %d：%s", rc, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	sep := -1
	for i, l := range lines {
		if l == "--" {
			sep = i
			break
		}
	}
	if sep < 0 {
		t.Fatalf("OWN_SCOPE 缺少 -- 分隔符：%q", out)
	}
	before := strings.Join(lines[:sep], " ")
	for _, want := range []string{"MemoryMax=8G", "CPUQuota=900%", "-p CPUWeight=10000"} {
		if !strings.Contains(before, want) {
			t.Fatalf("OWN_SCOPE 在 -- 之前缺少 %q：%q", want, before)
		}
	}
}

func TestEmuWarmDetectsTruncatedSnapshot(t *testing.T) {
	cases := []struct {
		name           string
		forceCold      bool
		texturesSize   int
		userdataHasTag bool
		cacheHasTag    bool
		wantRC         int
	}{
		{"complete", false, 16, true, true, 0},
		{"truncated textures", false, 0, true, true, 1},
		{"cache missing default_boot", false, 16, true, false, 1},
		{"forceColdBoot yes", true, 16, true, true, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sb := newEmuSandbox(t)
			sb.setSnapshot(t, tc.forceCold, tc.texturesSize, tc.userdataHasTag, tc.cacheHasTag)
			rc, out := run(t, sb.env, filepath.Join(sb.repo, "tools/emu"), "warm")
			if rc != tc.wantRC {
				t.Fatalf("tools/emu warm rc=%d wantRC=%d out=%q", rc, tc.wantRC, out)
			}
		})
	}
}

func TestEmuStartGatingPriorityAndKillTimeout(t *testing.T) {
	t.Run("start", func(t *testing.T) {
		sb := newEmuSandbox(t)
		sb.setSnapshot(t, false, 16, true, true)
		rc, out := run(t, sb.env, filepath.Join(sb.repo, "tools/emu"), "start")
		if rc != 0 {
			t.Fatalf("tools/emu start rc=%d out=%q", rc, out)
		}
		hookLog, _ := os.ReadFile(filepath.Join(sb.testDir, "agent-hooks.log"))
		if !strings.Contains(string(hookLog), "load-gate --kind emu --mem-mb 4608 --") {
			t.Fatalf("未经 agent-hooks load-gate 门控：%q", hookLog)
		}
		launchLog, _ := os.ReadFile(filepath.Join(sb.testDir, "emu-launch.log"))
		if !strings.Contains(string(launchLog), "KILL_WAIT=90 ") {
			t.Fatalf("缺少 ANDROID_EMULATOR_WAIT_TIME_BEFORE_KILL=90：%q", launchLog)
		}
		sdLog, _ := os.ReadFile(filepath.Join(sb.testDir, "systemd-run.log"))
		found := false
		for _, line := range strings.Split(string(sdLog), "\n") {
			if strings.Contains(line, "--unit=zeta-emu-") &&
				!strings.Contains(line, "--unit=zeta-emu-xvfb-") &&
				!strings.Contains(line, "--unit=zeta-emu-stop-") {
				if strings.Contains(line, "-p CPUWeight=10000") &&
					strings.Contains(line, "-p MemoryMax=8G") &&
					strings.Contains(line, "-p CPUQuota=900%") {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("zeta-emu systemd-run 缺少 -p CPUWeight=10000 / MemoryMax=8G / CPUQuota=900%%：%q", sdLog)
		}
	})

	t.Run("hold releases load-gate before cmd", func(t *testing.T) {
		sb := newEmuSandbox(t)
		sb.setSnapshot(t, false, 16, true, true)
		rc, out := run(t, sb.env, filepath.Join(sb.repo, "tools/emu"), "hold", "--",
			"sh", "-c", `test -e "$ZETA_TEST_DIR/agent-hooks-exited" && echo cmd-after-gate`)
		if rc != 0 || !strings.Contains(out, "cmd-after-gate") {
			t.Fatalf("hold 未在释放 load-gate 后执行命令：rc=%d out=%q", rc, out)
		}
		hookLog, _ := os.ReadFile(filepath.Join(sb.testDir, "agent-hooks.log"))
		if !strings.Contains(string(hookLog), "load-gate --kind emu --mem-mb 4608 --") {
			t.Fatalf("hold 未经 agent-hooks load-gate 门控：%q", hookLog)
		}
	})
}

func TestColdBootSerializesGradleWhileWarmBootOverlaps(t *testing.T) {
	t.Run("cold boot blocks gradle until booted", func(t *testing.T) {
		sb := newEmuSandbox(t)
		sb.setSnapshot(t, false, 0, true, true)
		sb.setBooted(t, "0")
		sb.setKeyguardReady(t, false)
		env := sb.envWith("AGENT_LOAD_GATE=0")

		var wg sync.WaitGroup
		var emuRC, gradleRC int
		var emuOut, gradleOut string
		wg.Add(1)
		go func() {
			defer wg.Done()
			emuRC, emuOut = run(t, env, filepath.Join(sb.repo, "tools/emu"), "start")
		}()

		awaitCondition(t, 3*time.Second, "fake emulator 启动", func() bool {
			return exists(filepath.Join(sb.testDir, "emu.pid"))
		})

		wg.Add(1)
		go func() {
			defer wg.Done()
			gradleRC, gradleOut = run(t, env, filepath.Join(sb.repo, "tools/gradle"), ":app:assembleDebug")
		}()

		time.Sleep(400 * time.Millisecond)
		if exists(filepath.Join(sb.testDir, "gradle-started")) {
			sb.setBooted(t, "1")
			sb.setKeyguardReady(t, true)
			wg.Wait()
			t.Fatalf("冷启动未完成时 gradlew 不应提前启动（emu=%d %q gradle=%d %q）", emuRC, emuOut, gradleRC, gradleOut)
		}

		sb.setBooted(t, "1")
		awaitCondition(t, 3*time.Second, "tools/emu 轮询 KeyguardService", func() bool {
			return exists(filepath.Join(sb.testDir, "dumpsys-polled")) || exists(filepath.Join(sb.testDir, "gradle-started"))
		})
		time.Sleep(400 * time.Millisecond)
		if exists(filepath.Join(sb.testDir, "gradle-started")) {
			sb.setKeyguardReady(t, true)
			wg.Wait()
			t.Fatalf("sys.boot_completed=1 但 KeyguardService 仍在 executeNesting=1 时 gradlew 不应提前启动（emu=%d %q gradle=%d %q）", emuRC, emuOut, gradleRC, gradleOut)
		}

		sb.setKeyguardReady(t, true)
		awaitCondition(t, 5*time.Second, "KeyguardService 就绪后 gradlew 及时启动", func() bool {
			return exists(filepath.Join(sb.testDir, "gradle-started"))
		})
		wg.Wait()
		if emuRC != 0 || gradleRC != 0 {
			t.Fatalf("退出码异常：emu=%d %q gradle=%d %q", emuRC, emuOut, gradleRC, gradleOut)
		}
		if !exists(filepath.Join(sb.testDir, "dumpsys-polled")) {
			t.Fatalf("冷启动未查询 KeyguardService 状态")
		}
		saw, _ := os.ReadFile(filepath.Join(sb.testDir, "gradle-saw-booted"))
		if strings.TrimSpace(string(saw)) != "1" {
			t.Fatalf("gradlew 启动时 sys.boot_completed=%q，期望 1", saw)
		}
		sawKG, _ := os.ReadFile(filepath.Join(sb.testDir, "gradle-saw-keyguard"))
		if strings.TrimSpace(string(sawKG)) != "1" {
			t.Fatalf("gradlew 启动时 keyguard-ready=%q，期望 1", sawKG)
		}
	})

	t.Run("warm boot overlaps gradle", func(t *testing.T) {
		sb := newEmuSandbox(t)
		sb.setSnapshot(t, false, 16, true, true)
		sb.setBooted(t, "0")
		env := sb.envWith("AGENT_LOAD_GATE=0")

		var wg sync.WaitGroup
		var emuRC, gradleRC int
		var emuOut, gradleOut string
		wg.Add(1)
		go func() {
			defer wg.Done()
			emuRC, emuOut = run(t, env, filepath.Join(sb.repo, "tools/emu"), "start")
		}()

		awaitCondition(t, 3*time.Second, "fake emulator 启动", func() bool {
			return exists(filepath.Join(sb.testDir, "emu.pid"))
		})

		wg.Add(1)
		go func() {
			defer wg.Done()
			gradleRC, gradleOut = run(t, env, filepath.Join(sb.repo, "tools/gradle"), ":app:assembleDebug")
		}()

		awaitCondition(t, 3*time.Second, "热启动期间 gradlew 启动", func() bool {
			return exists(filepath.Join(sb.testDir, "gradle-started"))
		})
		saw, _ := os.ReadFile(filepath.Join(sb.testDir, "gradle-saw-booted"))
		if strings.TrimSpace(string(saw)) != "0" {
			sb.setBooted(t, "1")
			wg.Wait()
			t.Fatalf("热启动期间 gradlew 启动时 sys.boot_completed=%q，期望 0", saw)
		}

		sb.setBooted(t, "1")
		wg.Wait()
		if emuRC != 0 || gradleRC != 0 {
			t.Fatalf("退出码异常：emu=%d %q gradle=%d %q", emuRC, emuOut, gradleRC, gradleOut)
		}
	})
}

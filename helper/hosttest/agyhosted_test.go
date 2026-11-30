package hosttest

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// agyHostedBy 在包 name 的托管目录 key 里摆一个 Zeta 托管、正跑着会话 session 的 agy：harness、session、pid 照 zeta_host.sh start 写，
// pid 记的进程命令行是 agy（核心的 isAgyArgv 认的样子）。它不开 presence 下的任何文件：agy 1.5.20 经 ACP 起的进程在本机实测就是这样。
func agyHostedBy(t *testing.T, home, name, key, session string) string {
	t.Helper()
	dir := filepath.Join(home, ".cache", name, "hosts", key)
	writeFile(t, filepath.Join(dir, "harness"), "agy", 0o644)
	writeFile(t, filepath.Join(dir, "session"), session, 0o644)
	writeFile(t, filepath.Join(dir, "out.jsonl"), "", 0o644)
	cmd := exec.Command("bash", "-c", "exec -a agy sleep 300")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	pid := cmd.Process.Pid
	if !waitUntil(60*time.Second, func() bool {
		b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
		return strings.HasPrefix(string(b), "agy\x00")
	}) {
		t.Fatal("假 agy 没起来")
	}
	writeFile(t, filepath.Join(dir, "pid"), strconv.Itoa(pid)+"\n", 0o644)
	return dir
}

// helperLive 是核心（编好的 zeta-helper，包 name）眼里在跑的会话：会话号 → 算不算被别处占着（external）。
func helperLive(t *testing.T, home, name string) map[string]bool {
	t.Helper()
	out := runHost(t, home, []string{helperBinaryPath(t), "live"}, named(name))
	got := map[string]bool{}
	for _, line := range nonEmptyLines(out) {
		var o struct {
			Session  string `json:"session"`
			External bool   `json:"external"`
		}
		if err := json.Unmarshal([]byte(line), &o); err != nil {
			t.Fatalf("live 输出不对：%q", line)
		}
		got[o.Session] = o.External
	}
	return got
}

// 另一个包托管着一个 agy 会话、它的进程不开 presence 锁时：zeta_host.sh 不另起进程（held_elsewhere），核心说它在跑、被别处占着；
// 那个进程留下退出码以后两边都不再算它，start 照常起。本包托管着的接上同一个进程，核心说在跑、不算别处。
func TestAnAgySessionHostedByTheOtherPackageIsHeldElsewhere(t *testing.T) {
	requireLinux(t)
	home := newTempHome(t)
	host := hostScriptPath(t)
	writeFile(t, filepath.Join(home, ".gemini", "antigravity-cli", "presence", ".keep"), "", 0o644)
	bridge := filepath.Join(home, "bin", "agy-bridge-standin")
	writeFile(t, bridge, "#!/bin/bash\nexec -a agy sleep 300\n", 0o755)
	env := mergeEnv(named(devName), map[string]string{"ZETA_HARNESS": "agy", "ZETA_HELPER_BIN": bridge})
	start := func(key string) string {
		return runHost(t, home, []string{"bash", host, "start", key, home, "t", "--resume", handoffSession}, env)
	}

	other := agyHostedBy(t, home, releaseName, "k9", handoffSession)
	if out := start("k1"); !strings.Contains(out, `"reason":"held_elsewhere"`) {
		t.Fatalf("另一个包托管着时应报 held_elsewhere：%s", out)
	}
	if fileExists(filepath.Join(home, ".cache", devName, "hosts", "k1")) {
		t.Fatal("不该建托管目录")
	}
	if external, live := helperLive(t, home, devName)[handoffSession]; !live || !external {
		t.Fatalf("核心应说在跑、被别处占着：live %v external %v", live, external)
	}

	writeFile(t, filepath.Join(other, "exit"), "0", 0o644)
	if _, live := helperLive(t, home, devName)[handoffSession]; live {
		t.Fatal("留下退出码的托管 agy 还算在跑")
	}
	if out := start("k1"); strings.Contains(out, "held_elsewhere") || !strings.Contains(out, `"key":"k1"`) {
		t.Fatalf("那边结束了应照常起：%s", out)
	}
	if external, live := helperLive(t, home, devName)[handoffSession]; !live || external {
		t.Fatalf("本包托管的应在跑、不算别处：live %v external %v", live, external)
	}
	if out := start("k2"); strings.Contains(out, "held_elsewhere") || !strings.Contains(out, `"key":"k1"`) {
		t.Fatalf("本包托管着时应接上 k1：%s", out)
	}
}

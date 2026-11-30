package hosttest

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	handoffSession = "aaaaaaaa-1111-4222-8333-444444444444"
	handoffOther   = "bbbbbbbb-1111-4222-8333-444444444444"
)

var hostMarkPattern = regexp.MustCompile(`^ZETA_HOST=(zeta[^/]*)/[^/.][^/]*$`)

type handoffFixture struct {
	t    *testing.T
	home string
	host string
	name string
}

func newHandoffFixture(t *testing.T) *handoffFixture {
	t.Helper()
	requireLinux(t)
	home := newTempHome(t)
	writeClaudeStandIn(t, home, "", readUntilEnd)
	return &handoffFixture{
		t:    t,
		home: home,
		host: hostScriptPath(t),
		name: devName,
	}
}

func (f *handoffFixture) hostDir(key string) string {
	return filepath.Join(f.home, ".cache", f.name, "hosts", key)
}

func (f *handoffFixture) command(args ...string) []string {
	return append([]string{"bash", f.host}, args...)
}

func (f *handoffFixture) start(key string, claudeArgs ...string) string {
	f.t.Helper()
	args := append([]string{"start", key, f.home, "t", "-p"}, claudeArgs...)
	return runHost(f.t, f.home, f.command(args...), named(f.name))
}

// terminalHolding 起一个占着会话 session 的终端 Claude Code（带记号 mark）并登记。等它自己报 ready 才登记：cmd.Start
// 返回时 exec 可能还没做完，/proc/<pid>/environ 会读出空内容，记号认不出来；真 Claude Code 是起来后自己登记的。
func (f *handoffFixture) terminalHolding(session, mark string) int {
	f.t.Helper()
	script := filepath.Join(f.home, "bin", "claude-terminal")
	writeFile(f.t, script, "#!/bin/bash\necho ready\nwhile :; do sleep 0.2; done\n", 0o755)
	cmd := markedCmd([]string{script}, mark)
	cmd.Dir = f.home
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		f.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); line != "ready\n" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		f.t.Fatalf("终端里的 Claude Code 没报 ready：%q %v", line, err)
	}
	go func() { _ = cmd.Wait() }()
	pid := cmd.Process.Pid
	f.register(pid, session, "")
	return pid
}

func (f *handoffFixture) register(pid int, session, procStart string) {
	f.t.Helper()
	startField := ""
	if procStart != "" {
		startField = fmt.Sprintf(`,"procStart":"%s"`, procStart)
	}
	content := fmt.Sprintf(`{"pid":%d,"sessionId":"%s"%s,"kind":"interactive","status":"idle"}`, pid, session, startField)
	writeFile(f.t, filepath.Join(f.home, ".claude", "sessions", fmt.Sprintf("%d.json", pid)), content, 0o644)
}

func (f *handoffFixture) hasProcess(key string) bool {
	return fileExists(filepath.Join(f.hostDir(key), "pid"))
}

func markedOwner(pid int) string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return ""
	}
	for _, kv := range strings.Split(string(data), "\x00") {
		if m := hostMarkPattern.FindStringSubmatch(kv); len(m) == 2 {
			return m[1]
		}
	}
	return ""
}

func TestResumingASessionHeldInATerminalDoesNotStartClaude(t *testing.T) {
	f := newHandoffFixture(t)
	f.terminalHolding(handoffSession, "")
	out := f.start("k1", "--resume", handoffSession)
	if !strings.Contains(out, `"type":"zeta_exit"`) || !strings.Contains(out, `"reason":"held_elsewhere"`) {
		t.Fatalf("未报 held_elsewhere：%s", out)
	}
	if fileExists(f.hostDir("k1")) {
		t.Fatal("不该建托管目录")
	}
}

func TestOtherSessionsAndBranchesStillStart(t *testing.T) {
	f := newHandoffFixture(t)
	f.terminalHolding(handoffSession, "")
	f.start("k1", "--resume", handoffOther)
	if !f.hasProcess("k1") {
		t.Fatal("其他会话应该能起")
	}
	f.start("k2", "--resume", handoffSession, "--fork-session")
	if !f.hasProcess("k2") {
		t.Fatal("分支会话应该能起")
	}
}

func TestASessionHeldByThisPackagesOwnProcessIsJoinedNotElsewhere(t *testing.T) {
	f := newHandoffFixture(t)
	writeClaudeStandIn(t, f.home, registersAs(handoffSession), readUntilEnd)
	f.start("k1")
	registeredPid(t, f.home)
	f.register(999999, handoffSession, "")
	out := f.start("k2", "--resume", handoffSession)
	if strings.Contains(out, "held_elsewhere") {
		t.Fatalf("本包进程不算别处：%s", out)
	}
	if !strings.Contains(out, `"key":"k1"`) {
		t.Fatalf("应接上 k1：%s", out)
	}
	if f.hasProcess("k2") {
		t.Fatal("不该另起进程")
	}
}

func TestAChildThatInheritedTheMarkHoldsItsSessionElsewhere(t *testing.T) {
	f := newHandoffFixture(t)
	writeClaudeStandIn(t, f.home, registersAs(handoffSession), readUntilEnd)
	f.start("k1")
	registeredPid(t, f.home)
	f.terminalHolding(handoffOther, f.name+"/k1")
	out := f.start("k2", "--resume", handoffOther)
	if !strings.Contains(out, `"reason":"held_elsewhere"`) {
		t.Fatalf("继承记号占另一个会话应报 held_elsewhere：%s", out)
	}
}

func TestThisPackagesWrappedProcessIsNotElsewhere(t *testing.T) {
	f := newHandoffFixture(t)
	for _, wrapper := range allWrappers {
		_ = os.RemoveAll(filepath.Join(f.home, ".claude", "sessions"))
		writeClaudeStandIn(t, f.home, registersAs(handoffSession), readUntilEnd)
		env := mergeEnv(named(f.name), wrapClaude(t, f.home, wrapper))
		runHost(t, f.home, f.command("start", "k1", f.home, "t", "-p"), env)
		claude := registeredPid(t, f.home)
		if got := markedOwner(claude); got != f.name {
			t.Fatalf("%s：记号说的归属 %q，应为 %q", wrapper, got, f.name)
		}
		out := runHost(t, f.home, f.command("start", "k2", f.home, "t", "-p", "--resume", handoffSession), env)
		if strings.Contains(out, "held_elsewhere") {
			t.Fatalf("%s：%s", wrapper, out)
		}
		if !strings.Contains(out, `"key":"k1"`) || f.hasProcess("k2") {
			t.Fatalf("%s：该接上 k1：%s", wrapper, out)
		}
		runHost(t, f.home, f.command("stop", "k1"), named(f.name))
		if !waitUntil(60*time.Second, func() bool { return !fileExists(f.hostDir("k1")) && !fileExists(f.hostDir("k2")) }) {
			t.Fatalf("%s：没收掉", wrapper)
		}
	}
}

func TestAProcessOfTheOtherPackageIsElsewhere(t *testing.T) {
	f := newHandoffFixture(t)
	f.terminalHolding(handoffSession, releaseName+"/k9")
	out := f.start("k1", "--resume", handoffSession)
	if !strings.Contains(out, `"reason":"held_elsewhere"`) {
		t.Fatalf("另一个包的进程应报 held_elsewhere：%s", out)
	}
}

func TestARegistrationWhosePidWasReusedIsNotElsewhere(t *testing.T) {
	f := newHandoffFixture(t)
	pid := f.terminalHolding(handoffOther, "")
	f.register(pid, handoffSession, "1")
	f.start("k1", "--resume", handoffSession)
	if !f.hasProcess("k1") {
		t.Fatal("PID 被复用时不应算占着")
	}
}

func TestExitReportSaysWhetherTheSessionWasReleased(t *testing.T) {
	f := newHandoffFixture(t)
	if got := f.exitAfter(true); !strings.Contains(got, `"reason":"released"`) {
		t.Fatalf("released=true 应带 released：%s", got)
	}
	if got := f.exitAfter(false); !strings.Contains(got, `"reason":null`) {
		t.Fatalf("released=false 应带 null：%s", got)
	}
}

func (f *handoffFixture) exitAfter(released bool) string {
	f.t.Helper()
	key := fmt.Sprintf("k-%t", released)
	f.start(key)
	dir := f.hostDir(key)
	pid := readPidFile(f.t, dir)
	if released {
		writeFile(f.t, filepath.Join(dir, "released"), "", 0o644)
	}
	cmd := buildCmd(f.home, f.command("attach", key, "1"), named(f.name))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		f.t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		f.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	defer func() { go func() { _ = cmd.Wait() }() }()
	reader := bufio.NewReader(stdout)
	first, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(first, "zeta_attached") {
		f.t.Fatalf("未读到 zeta_attached：%q %v", first, err)
	}
	if _, err := stdin.Write([]byte(endSession)); err != nil {
		f.t.Fatal(err)
	}
	if !waitUntil(60*time.Second, func() bool { return !alive(pid) }) {
		f.t.Fatal("替身没退出")
	}
	for {
		line, err := reader.ReadString('\n')
		if strings.Contains(line, "zeta_exit") {
			return line
		}
		if err != nil {
			return ""
		}
	}
}

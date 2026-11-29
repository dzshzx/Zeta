package hosttest

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const (
	shortGrace = 1
	longGrace  = 600
)

type stopFixture struct {
	t        *testing.T
	home     string
	host     string
	name     string
	grace    int
	extraEnv map[string]string
}

func newStopFixture(t *testing.T) *stopFixture {
	t.Helper()
	requireLinux(t)
	return &stopFixture{
		t:     t,
		home:  newTempHome(t),
		host:  hostScriptPath(t),
		name:  devName,
		grace: shortGrace,
	}
}

func (f *stopFixture) hostDir(key string) string {
	return filepath.Join(f.home, ".cache", f.name, "hosts", key)
}

func (f *stopFixture) run(args ...string) {
	f.t.Helper()
	env := mergeEnv(named(f.name), map[string]string{"ZETA_STOP_GRACE": fmt.Sprintf("%d", f.grace)}, f.extraEnv)
	runHost(f.t, f.home, append([]string{"bash", f.host}, args...), env)
}

func (f *stopFixture) start(key string) int {
	f.t.Helper()
	f.run("start", key, f.home, "t", "-p", "--input-format", "stream-json", "--output-format", "stream-json")
	return readPidFile(f.t, f.hostDir(key))
}

func (f *stopFixture) awaitStopped(key string) {
	f.t.Helper()
	if !waitUntil(60*time.Second, func() bool { return !fileExists(f.hostDir(key)) }) {
		f.t.Fatalf("%s：stop 一直没做完", key)
	}
}

func TestStopAsksClaudeCodeToEndTheSession(t *testing.T) {
	f := newStopFixture(t)
	f.grace = longGrace
	writeClaudeStandIn(t, f.home, "trap '' TERM", readUntilEnd)
	pid := f.start("k")
	f.run("stop", "k")
	f.awaitStopped("k")
	if alive(pid) {
		t.Fatal("替身收到 end_session 后没退出")
	}
}

func TestStopReturnsWithoutWaitingForTheGrace(t *testing.T) {
	f := newStopFixture(t)
	f.grace = longGrace
	writeClaudeStandIn(t, f.home, "", readForever)
	pid := f.start("k")
	f.run("stop", "k")
	if !alive(pid) || !fileExists(f.hostDir("k")) {
		t.Fatal("宽限期还没过就收掉了")
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	f.awaitStopped("k")
}

func TestStuckProcessIsTerminatedInTheBackground(t *testing.T) {
	f := newStopFixture(t)
	writeClaudeStandIn(t, f.home, "", readForever)
	pid := f.start("k")
	f.run("stop", "k")
	f.awaitStopped("k")
	if alive(pid) {
		t.Fatal("卡住的进程没被收掉")
	}
}

func TestAStuckWrappedClaudeIsTerminatedNotOrphaned(t *testing.T) {
	f := newStopFixture(t)
	for _, wrapper := range allWrappers {
		key := fmt.Sprintf("k-%s", wrapper)
		_ = os.RemoveAll(filepath.Join(f.home, ".claude", "sessions"))
		writeClaudeStandIn(t, f.home, registersAs("s"), readForever)
		f.extraEnv = wrapClaude(t, f.home, wrapper)
		outer := f.start(key)
		claude := registeredPid(t, f.home)
		if outer == claude {
			t.Fatalf("%s：pid 文件记的该是外面那层", wrapper)
		}
		if got, _ := envOf(claude, "ZETA_HOST"); got != f.name+"/"+key {
			t.Fatalf("%s：记号=%q，应为 %q", wrapper, got, f.name+"/"+key)
		}
		f.run("stop", key)
		f.awaitStopped(key)
		if alive(claude) {
			t.Fatalf("%s：Claude Code 没被收掉", wrapper)
		}
		if alive(outer) {
			t.Fatalf("%s：外面那层没被收掉", wrapper)
		}
	}
}

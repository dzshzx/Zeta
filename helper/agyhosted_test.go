package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// agyHosted 在包 name 的托管目录里摆一个 Zeta 托管、正跑着会话 session 的 agy 进程：harness、session、pid 照 zeta_host.sh start 写，
// pid 记的进程命令行是 agy（isAgyArgv 认的样子），身上带托管记号。它不开 presence 下的任何文件：
// agy 1.5.20 经 ACP 起的进程（zeta-helper agy-bridge → agy acp → agy acp --worker）在本机实测就是这样。
func agyHosted(t *testing.T, e *env, name, session string) (dir string, pid int) {
	t.Helper()
	dir = filepath.Join(newEnvAt(e.home, name).hosts, "agy-"+name)
	writeFile(t, filepath.Join(dir, "harness"), sessionproto.HarnessAgy)
	writeFile(t, filepath.Join(dir, "session"), session)
	writeFile(t, filepath.Join(dir, "out.jsonl"), "")
	if err := os.MkdirAll(filepath.Join(e.agy, "presence"), 0o755); err != nil {
		t.Fatal(err)
	}
	pid, _ = stub(t, "exec -a agy sleep 300\n", dir, hostMark+"="+name+"/"+filepath.Base(dir))
	waitFor(t, func() bool { a, _ := procArgv(pid); return len(a) > 0 && string(a[0]) == "agy" })
	writeFile(t, filepath.Join(dir, "pid"), strconv.Itoa(pid))
	return dir, pid
}

// presenceHolder 起一个开着 presence/<session>.lock 的 agy 进程（终端里的 agy 就这样占着会话），带记号 mark（空串时不带）。
func presenceHolder(t *testing.T, e *env, session, mark string) int {
	t.Helper()
	lock := filepath.Join(e.agy, "presence", session+".lock")
	writeFile(t, lock, "")
	ready := filepath.Join(t.TempDir(), "ready")
	var env []string
	if mark != "" {
		env = append(env, hostMark+"="+mark)
	}
	pid, _ := stub(t, `exec 4<"$1"; : > "`+ready+`"; exec -a agy sleep 300`+"\n", lock, env...)
	waitFile(t, ready)
	waitFor(t, func() bool { return len(agyHeldBy(e, pid)) > 0 })
	return pid
}

func agyHeldBy(e *env, pid int) []string {
	var out []string
	for _, h := range e.occupancyManager().Holders(occupancy.ScanOptions{}) {
		if h.PID == pid {
			out = append(out, h.Session)
		}
	}
	return out
}

// 托管的 agy 进程不开 presence 锁时，会话列表照托管记录认它在跑：本包的是 live、不算别处；另一个包看是被别处占着，
// 交接看得到它（app 是托管它的包名）。进程留下退出码后就不算了。
func TestAHostedAgyProcessWithoutAPresenceLockIsLive(t *testing.T) {
	e := testEnv(t)
	dir, _ := agyHosted(t, e, "zeta", handoffID)
	marks := e.sessionMarks()
	if !marks.live[handoffID] || marks.external[handoffID] {
		t.Fatalf("own hosted agy: live %v external %v", marks.live[handoffID], marks.external[handoffID])
	}
	if !e.liveSessions()[handoffID] {
		t.Fatal("liveSessions misses the hosted agy session")
	}
	if got := e.occupancy(handoffID); got.Status != nil {
		t.Fatalf("own hosted agy counts as elsewhere: %+v", got)
	}
	other := newEnvAt(e.home, "zeta-dev")
	if m := other.sessionMarks(); !m.live[handoffID] || !m.external[handoffID] {
		t.Fatalf("other package: live %v external %v", m.live[handoffID], m.external[handoffID])
	}
	if got := other.occupancy(handoffID); got.Status == nil || got.App != "zeta" {
		t.Fatalf("other package occupancy: %+v", got)
	}
	writeFile(t, filepath.Join(dir, "exit"), "0")
	if e.sessionMarks().live[handoffID] || e.liveSessions()[handoffID] {
		t.Fatal("a hosted agy that left an exit code is still live")
	}
}

// 托管目录现在的会话以输出里最新的 session_id 为准（同 hostSessionNow），不是托管 agy 的目录不算。
func TestHostedAgyFollowsTheHostsCurrentSession(t *testing.T) {
	e := testEnv(t)
	dir, _ := agyHosted(t, e, "zeta", handoffID)
	const next = "ffffffff-1111-4222-8333-444444444444"
	writeLines(t, filepath.Join(dir, "out.jsonl"), `{"type":"system","subtype":"init","session_id":"`+next+`"}`)
	if live := e.liveSessions(); live[handoffID] || !live[next] {
		t.Fatalf("live %v", live)
	}
	writeFile(t, filepath.Join(dir, "harness"), sessionproto.HarnessClaude)
	if e.liveSessions()[next] {
		t.Fatal("a Claude Code host dir was taken as a hosted agy")
	}
}

// 托管的 agy 进程也开着 presence 锁时（终端方式的 agy、别的版本）只算一个：presence 那条认出托管目录的，托管记录那条不再加。
func TestAHostedAgyHoldingThePresenceLockIsCountedOnce(t *testing.T) {
	e := testEnv(t)
	dir, _ := agyHosted(t, e, "zeta", handoffID)
	presenceHolder(t, e, handoffID, "zeta/"+filepath.Base(dir))
	var got []occupancy.Holder
	for _, h := range e.occupancyManager().Holders(occupancy.ScanOptions{WithHost: true}) {
		if h.Session == handoffID {
			got = append(got, h)
		}
	}
	if len(got) != 1 || got[0].HostDir != dir {
		t.Fatalf("registrations %+v", got)
	}
}

// 终端里的 agy 只靠 presence 锁认：照旧是 live，对两个包都是别处。
func TestATerminalAgyIsStillKnownByItsPresenceLock(t *testing.T) {
	e := testEnv(t)
	presenceHolder(t, e, handoffID, "")
	if m := e.sessionMarks(); !m.live[handoffID] || !m.external[handoffID] {
		t.Fatalf("terminal agy: live %v external %v", m.live[handoffID], m.external[handoffID])
	}
	if got := e.occupancy(handoffID); got.Status == nil || got.App != sessionproto.AppTerminal || got.Harness != sessionproto.HarnessAgy {
		t.Fatalf("terminal agy occupancy: %+v", got)
	}
}

// 存储页的统计和清理不动托管的 agy 正跑着的会话：会话列表里标 live，没有 brain 目录的残留文件也不当孤儿删。
func TestCleaningLeavesAHostedAgySessionAlone(t *testing.T) {
	e := testEnv(t)
	agyHosted(t, e, "zeta-dev", handoffID)
	writeFile(t, filepath.Join(e.agy, "brain", handoffID, "task.md"), "x")
	u := storageAgySessions(e, nil)
	if len(u.Sessions) != 1 || !u.Sessions[0].Live {
		t.Fatalf("agy sessions %+v", u.Sessions)
	}
	if err := os.RemoveAll(filepath.Join(e.agy, "brain")); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(e.agy, "conversations", handoffID+".db")
	writeFile(t, db, "x")
	age(t, db, time.Hour)
	if p := planAgyOrphan(newStorageCtx(e, nil)); len(p.items) != 0 {
		t.Fatalf("orphan plan takes the running session's files: %+v", p.items)
	}
}

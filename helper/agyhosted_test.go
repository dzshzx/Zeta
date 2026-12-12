package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/internal/storage"
	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// agyHosted 在包 name 的托管目录里摆一个 Zeta 托管、正跑着会话 session 的 agy 进程：通过 mockHost 提供 host.sock 与 meta.json。
func agyHosted(t *testing.T, e *env, name, session string) (*mockHost, int) {
	t.Helper()
	dir := filepath.Join(newEnvAt(e.Home, name).Hosts, "agy-"+name)
	if err := os.MkdirAll(filepath.Join(e.Agy, "presence"), 0o755); err != nil {
		t.Fatal(err)
	}
	pid, _ := stub(t, "exec -a agy sleep 300\n", dir, harness.HostMark+"="+name+"/"+filepath.Base(dir))
	waitAgyExec(t, pid, name+"/"+filepath.Base(dir))
	mh := startMockHost(t, dir, host.Meta{
		PID:     pid,
		Harness: sessionproto.HarnessAgy,
		Session: session,
		Cwd:     e.Home,
	}, nil, nil)
	return mh, pid
}

// presenceHolder 起一个开着 presence/<session>.lock 的 agy 进程（终端里的 agy 就这样占着会话），带记号 mark（空串时不带）。
func presenceHolder(t *testing.T, e *env, session, mark string) int {
	t.Helper()
	lock := filepath.Join(e.Agy, "presence", session+".lock")
	writeFile(t, lock, "")
	ready := filepath.Join(t.TempDir(), "ready")
	var env []string
	if mark != "" {
		env = append(env, harness.HostMark+"="+mark)
	}
	pid, _ := stub(t, `exec 4<"$1"; : > "`+ready+`"; exec -a agy sleep 300`+"\n", lock, env...)
	waitFile(t, ready)
	waitAgyExec(t, pid, mark)
	waitFor(t, func() bool { return len(agyHeldBy(e, pid)) > 0 })
	return pid
}

// waitAgyExec 等进程 pid 换成 agy，且环境里的记号就是 mark（空串即没有记号）：exec 期间 /proc/<pid>/environ 会短暂读成空。
func waitAgyExec(t *testing.T, pid int, mark string) {
	t.Helper()
	waitFor(t, func() bool {
		a, _ := fsutil.ProcArgv(pid)
		if len(a) == 0 || string(a[0]) != "agy" {
			return false
		}
		got, _ := fsutil.ProcEnv(pid, harness.HostMark)
		return got == mark
	})
}

func agyHeldBy(e *env, pid int) []string {
	var out []string
	for _, h := range e.OccupancyManager().Holders(occupancy.ScanOptions{}) {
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
	mh, _ := agyHosted(t, e, "zeta", handoffID)
	marks := sessions.ReadSessionMarks(e)
	if !marks.Live[handoffID] || marks.External[handoffID] {
		t.Fatalf("own hosted agy: live %v external %v", marks.Live[handoffID], marks.External[handoffID])
	}
	if !e.OccupancyManager().LiveSessions()[handoffID] {
		t.Fatal("LiveSessions misses the hosted agy session")
	}
	if got := e.Occupancy(handoffID); got.Status != nil {
		t.Fatalf("own hosted agy counts as elsewhere: %+v", got)
	}
	other := newEnvAt(e.Home, "zeta-dev")
	if m := sessions.ReadSessionMarks(other); !m.Live[handoffID] || !m.External[handoffID] {
		t.Fatalf("other package: live %v external %v", m.Live[handoffID], m.External[handoffID])
	}
	if got := other.Occupancy(handoffID); got.Status == nil || got.App != "zeta" {
		t.Fatalf("other package occupancy: %+v", got)
	}
	mh.close()
	if sessions.ReadSessionMarks(e).Live[handoffID] || e.OccupancyManager().LiveSessions()[handoffID] {
		t.Fatal("a hosted agy whose host.sock closed is still live")
	}
}

// 托管目录现在的会话以最新快照的 session 为准，不是托管 agy 的目录不算。
func TestHostedAgyFollowsTheHostsCurrentSession(t *testing.T) {
	e := testEnv(t)
	mh, _ := agyHosted(t, e, "zeta", handoffID)
	const next = "ffffffff-1111-4222-8333-444444444444"
	mh.setMeta(func(m *host.Meta) { m.Session = next })
	if live := e.OccupancyManager().LiveSessions(); live[handoffID] || !live[next] {
		t.Fatalf("live %v", live)
	}
	mh.setMeta(func(m *host.Meta) { m.Harness = sessionproto.HarnessClaude })
	if e.OccupancyManager().LiveSessions()[next] {
		t.Fatal("a Claude Code host dir was taken as a hosted agy")
	}
}

// 托管的 agy 进程也开着 presence 锁时（终端方式的 agy、别的版本）只算一个：presence 那条认出托管目录的，托管记录那条不再加。
func TestAHostedAgyHoldingThePresenceLockIsCountedOnce(t *testing.T) {
	e := testEnv(t)
	mh, _ := agyHosted(t, e, "zeta", handoffID)
	presenceHolder(t, e, handoffID, "zeta/"+filepath.Base(mh.dir))
	var got []occupancy.Holder
	for _, h := range e.OccupancyManager().Holders(occupancy.ScanOptions{WithHost: true}) {
		if h.Session == handoffID {
			got = append(got, h)
		}
	}
	if len(got) != 1 || got[0].HostDir != mh.dir {
		t.Fatalf("registrations %+v", got)
	}
}

// 终端里的 agy 只靠 presence 锁认：照旧是 live，对两个包都是别处。
func TestATerminalAgyIsStillKnownByItsPresenceLock(t *testing.T) {
	e := testEnv(t)
	presenceHolder(t, e, handoffID, "")
	if m := sessions.ReadSessionMarks(e); !m.Live[handoffID] || !m.External[handoffID] {
		t.Fatalf("terminal agy: live %v external %v", m.Live[handoffID], m.External[handoffID])
	}
	if got := e.Occupancy(handoffID); got.Status == nil || got.App != sessionproto.AppTerminal || got.Harness != sessionproto.HarnessAgy {
		t.Fatalf("terminal agy occupancy: %+v", got)
	}
}

// 存储页的统计和清理不动托管的 agy 正跑着的会话：会话列表里标 live，没有 brain 目录的残留文件也不当孤儿删。
func TestCleaningLeavesAHostedAgySessionAlone(t *testing.T) {
	e := testEnv(t)
	agyHosted(t, e, "zeta-dev", handoffID)
	writeFile(t, filepath.Join(e.Agy, "brain", handoffID, "task.md"), "x")
	u, err := storageSessions(e, harness.AgyStorageProjectDir, nil)
	if err != nil || len(u.Sessions) != 1 || !u.Sessions[0].Live {
		t.Fatalf("agy sessions %+v err=%v", u.Sessions, err)
	}
	if err := os.RemoveAll(filepath.Join(e.Agy, "brain")); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(e.Agy, "conversations", handoffID+".db")
	writeFile(t, db, "x")
	age(t, db, time.Hour)
	if p := storage.FindPlan(harness.StorageProviders(), "agy-orphan")(newStorageCtx(e, nil)); len(p.Items) != 0 {
		t.Fatalf("orphan plan takes the running session's files: %+v", p.Items)
	}
}

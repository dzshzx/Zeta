package occupancy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	testSessA = "aaaaaaaa-1111-4222-8333-444444444444"
	testSessB = "bbbbbbbb-1111-4222-8333-444444444444"
	testSessC = "cccccccc-1111-4222-8333-444444444444"
	tailnet   = `{"Self":{"HostName":"build-box","TailscaleIPs":["192.0.2.2","2001:db8::2"]},"Peer":{"nodekey:a":{"HostName":"work-pc","TailscaleIPs":["192.0.2.4","2001:db8::4"]}}}`
)

type fakeProcEntry struct {
	stat      procStatInfo
	cmdline   []string
	env       map[string]string
	cwd       string
	fdTargets []string
	onSignal  func(sig syscall.Signal) bool // 返回 true 表示进程随该信号退出
}

type fakeProcTable struct {
	mu      sync.Mutex
	selfPID int
	procs   map[int]*fakeProcEntry
	signals map[int][]syscall.Signal
}

func newFakeProcTable() *fakeProcTable {
	return &fakeProcTable{
		selfPID: 9999,
		procs:   map[int]*fakeProcEntry{},
		signals: map[int][]syscall.Signal{},
	}
}

func (f *fakeProcTable) add(pid int, e *fakeProcEntry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if e.stat.State == 0 {
		e.stat.State = 'S'
	}
	if e.stat.Start == "" {
		e.stat.Start = strconv.Itoa(1000 + pid)
	}
	f.procs[pid] = e
}

func (f *fakeProcTable) remove(pid int) {
	f.mu.Lock()
	delete(f.procs, pid)
	f.mu.Unlock()
}

func (f *fakeProcTable) received(pid int) []syscall.Signal {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.signals[pid])
}

func (f *fakeProcTable) SelfPID() int { return f.selfPID }

func (f *fakeProcTable) PIDs() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	pids := make([]int, 0, len(f.procs))
	for pid := range f.procs {
		pids = append(pids, pid)
	}
	slices.Sort(pids)
	return pids
}

func (f *fakeProcTable) Stat(pid int) (procStatInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.procs[pid]
	if !ok {
		return procStatInfo{}, false
	}
	return p.stat, true
}

func (f *fakeProcTable) Cmdline(pid int) ([]string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.procs[pid]
	if !ok {
		return nil, false
	}
	return slices.Clone(p.cmdline), true
}

func (f *fakeProcTable) Env(pid int, key string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.procs[pid]
	if !ok || p.env == nil {
		return "", false
	}
	v, ok := p.env[key]
	return v, ok
}

func (f *fakeProcTable) Envs(pid int, keys ...string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.procs[pid]
	if !ok || p.env == nil {
		return nil
	}
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, exists := p.env[k]; exists {
			out[k] = v
		}
	}
	return out
}

func (f *fakeProcTable) Cwd(pid int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.procs[pid]
	if !ok {
		return ""
	}
	return p.cwd
}

func (f *fakeProcTable) FDTargets(pid int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.procs[pid]
	if !ok {
		return nil
	}
	return slices.Clone(p.fdTargets)
}

func (f *fakeProcTable) Signal(pid int, sig syscall.Signal) error {
	f.mu.Lock()
	p, ok := f.procs[pid]
	if !ok {
		f.mu.Unlock()
		return syscall.ESRCH
	}
	f.signals[pid] = append(f.signals[pid], sig)
	handler := p.onSignal
	f.mu.Unlock()

	exited := sig == syscall.SIGKILL
	if !exited && handler != nil {
		exited = handler(sig)
	}
	if exited {
		f.remove(pid)
	}
	return nil
}

type fakeHostBackend struct {
	mu       sync.Mutex
	hosts    map[string]HostedProcess
	busy     map[string]bool
	released []string
	onRel    func(dir string) error
}

func newFakeHostBackend() *fakeHostBackend {
	return &fakeHostBackend{
		hosts: map[string]HostedProcess{},
		busy:  map[string]bool{},
	}
}

func (b *fakeHostBackend) ListHosts() []HostedProcess {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]HostedProcess, 0, len(b.hosts))
	for _, h := range b.hosts {
		out = append(out, h)
	}
	return out
}

func (b *fakeHostBackend) SessionOf(dir string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hosts[dir].Session
}

func (b *fakeHostBackend) DeviceOf(dir string) Device {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hosts[dir].Device
}

func (b *fakeHostBackend) IsBusy(dir string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.busy[dir]
}

func (b *fakeHostBackend) RequestRelease(dir string) error {
	b.mu.Lock()
	b.released = append(b.released, dir)
	fn := b.onRel
	b.mu.Unlock()
	if fn != nil {
		return fn(dir)
	}
	return nil
}

type testRig struct {
	t         *testing.T
	home      string
	agyDir    string
	proc      *fakeProcTable
	host      *fakeHostBackend
	agyStatus map[string]string
	now       time.Time
	tsRuns    int
	mgr       *Manager
}

func newTestRig(t *testing.T, pkg string) *testRig {
	t.Helper()
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(filepath.Join(agyDir, "presence"), 0o755); err != nil {
		t.Fatal(err)
	}
	// /proc/<pid>/fd 里是解析过符号链接的路径，假进程表照此给出
	if resolved, err := filepath.EvalSymlinks(agyDir); err == nil {
		agyDir = resolved
	}
	rig := &testRig{
		t:         t,
		home:      home,
		agyDir:    agyDir,
		proc:      newFakeProcTable(),
		host:      newFakeHostBackend(),
		agyStatus: map[string]string{},
		now:       time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
	}
	ts := NewTailscaleResolver(func(context.Context) ([]byte, error) {
		rig.tsRuns++
		return []byte(tailnet), nil
	})
	ts.now = func() time.Time { return rig.now }

	mgr := New(Config{
		Home:         home,
		Package:      pkg,
		AgyDir:       agyDir,
		Host:         rig.host,
		Tailscale:    ts,
		HandoffGrace: 50 * time.Millisecond,
		ReleaseGrace: 50 * time.Millisecond,
		EndGrace:     50 * time.Millisecond,
	})
	mgr.proc = rig.proc
	mgr.agyStatus = func(_, sid string) string { return rig.agyStatus[sid] }
	mgr.now = func() time.Time { return rig.now }
	mgr.sleep = func(d time.Duration) { rig.now = rig.now.Add(d) }
	mgr.pollInterval = 10 * time.Millisecond
	mgr.sigtermWait = 20 * time.Millisecond
	mgr.sigkillWait = 10 * time.Millisecond
	rig.mgr = mgr
	return rig
}

func (r *testRig) presenceLock(session string) string {
	return filepath.Join(r.agyDir, "presence", session+".lock")
}

func (r *testRig) hostDir(pkg, key string) string {
	return filepath.Join(r.home, ".cache", pkg, "hosts", key)
}

func TestPIDReuseAndZombieFilteringAcrossAllHarnesses(t *testing.T) {
	rig := newTestRig(t, "zeta")
	presenceDir := filepath.Join(rig.agyDir, "presence")
	if resolved, err := filepath.EvalSymlinks(presenceDir); err == nil {
		presenceDir = resolved
	}

	// 1. Agy: 正常存活与僵尸进程持有 presence 锁
	rig.proc.add(200, &fakeProcEntry{
		stat:      procStatInfo{Start: "6000", State: 'S'},
		cmdline:   []string{"agy"},
		fdTargets: []string{filepath.Join(presenceDir, testSessA+".lock")},
	})
	rig.proc.add(201, &fakeProcEntry{
		stat:      procStatInfo{Start: "6001", State: 'Z'},
		cmdline:   []string{"agy"},
		fdTargets: []string{filepath.Join(presenceDir, testSessB+".lock")},
	})

	// 2. Codex: 僵尸进程与短命令应被忽略
	rig.proc.add(301, &fakeProcEntry{
		stat:    procStatInfo{Start: "7001", State: 'Z'},
		cmdline: []string{"codex", "resume", testSessB},
	})
	rig.proc.add(302, &fakeProcEntry{
		stat:    procStatInfo{Start: "7002", State: 'S'},
		cmdline: []string{"codex", "--version", testSessC},
	})

	marks := rig.mgr.SessionMarks()
	if marks.Owners[testSessA] != "200/6000" || !marks.External[testSessA] {
		t.Fatalf("存活 Agy 会话应被识别：live=%v external=%v", marks.Owners, marks.External)
	}
	if marks.Owners[testSessB] != "" || marks.Owners[testSessC] != "" {
		t.Fatalf("僵尸进程与短命令不应被算作存活：live=%v", marks.Owners)
	}
}

func assertOccupancy(t *testing.T, label string, got sessionproto.Occupancy, status string, handsOver bool, app, harness, device string, local bool) {
	t.Helper()
	if got.Status == nil || *got.Status != status || got.HandsOver != handsOver ||
		got.App != app || got.Harness != harness || got.Device != device || got.Local != local {
		t.Fatalf("%s 占用异常：%+v", label, got)
	}
}

func TestThreeHarnessesExternalAndCrossPackageHosted(t *testing.T) {
	rig := newTestRig(t, "zeta")
	presenceDir := filepath.Join(rig.agyDir, "presence")
	if resolved, err := filepath.EvalSymlinks(presenceDir); err == nil {
		presenceDir = resolved
	}

	// Agy: 本包托管（不算外部）
	ownAgyDir := rig.hostDir("zeta", "a-own")
	rig.host.hosts[ownAgyDir] = HostedProcess{Dir: ownAgyDir, Package: "zeta", PID: 110, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.proc.add(110, &fakeProcEntry{
		cmdline:   []string{"agy", "acp"},
		env:       map[string]string{HostMark: "zeta/a-own"},
		fdTargets: []string{filepath.Join(presenceDir, testSessA+".lock")},
	})
	rig.agyStatus[testSessA] = sessionproto.StatusIdle

	// Agy: 终端 presence 锁 + 另一包托管（同时有 presence 锁与托管记录去重）
	rig.proc.add(210, &fakeProcEntry{
		cmdline:   []string{"agy"},
		fdTargets: []string{filepath.Join(presenceDir, testSessB+".lock")},
		env:       map[string]string{"SSH_CONNECTION": "192.0.2.4 51234 192.0.2.2 22"},
	})
	rig.agyStatus[testSessB] = sessionproto.StatusIdle

	otherAgyDir := rig.hostDir("zeta-dev", "a-other")
	rig.host.hosts[otherAgyDir] = HostedProcess{
		Dir: otherAgyDir, Package: "zeta-dev", PID: 211, Harness: sessionproto.HarnessAgy, Session: testSessC,
		Device: Device{Name: "work-pc"},
	}
	rig.proc.add(211, &fakeProcEntry{
		cmdline:   []string{"zeta-helper", "host-run", "--harness", "agy", "--"},
		env:       map[string]string{HostMark: "zeta-dev/a-other"},
		fdTargets: []string{filepath.Join(presenceDir, testSessC+".lock")},
	})
	rig.agyStatus[testSessC] = sessionproto.StatusBusy

	// Codex: 终端恢复 + 另一个包托管（空闲/忙闲走 HostBackend.IsBusy）
	const codexTermSess = "dddddddd-1111-4222-8333-444444444444"
	const codexHostedSess = "eeeeeeee-1111-4222-8333-444444444444"
	rig.proc.add(310, &fakeProcEntry{cmdline: []string{"codex", "resume", codexTermSess}})
	otherCodexDir := rig.hostDir("zeta-dev", "x-other")
	rig.host.hosts[otherCodexDir] = HostedProcess{
		Dir: otherCodexDir, Package: "zeta-dev", PID: 311, Harness: sessionproto.HarnessCodex, Session: codexHostedSess,
		Device: Device{Local: true},
	}
	rig.proc.add(311, &fakeProcEntry{
		cmdline: []string{"zeta-helper", "host-run", "--harness", "codex", "--"},
		env:     map[string]string{HostMark: "zeta-dev/x-other"},
	})
	rig.host.busy[otherCodexDir] = false

	// 本包托管 Agy：对本包不算外部占用，但 live 为真
	if occ := rig.mgr.Query(testSessA); occ.Status != nil || !occ.HandsOver {
		t.Fatalf("本包托管 Agy 不应算外部占用：%+v", occ)
	}
	if rig.mgr.SessionOwners()[testSessA] == "" {
		t.Fatal("SessionOwners 漏掉本包托管 Agy")
	}

	// 终端 Agy 与跨包托管 Agy（去重后仅 1 条）
	assertOccupancy(t, "终端 Agy", rig.mgr.Query(testSessB), sessionproto.StatusIdle, true, sessionproto.AppTerminal, sessionproto.HarnessAgy, "work-pc", false)
	assertOccupancy(t, "跨包托管 Agy", rig.mgr.Query(testSessC), sessionproto.StatusBusy, false, "zeta-dev", sessionproto.HarnessAgy, "work-pc", false)
	// 摘要库报 IDLE 但托管快照存在后台任务（Host.IsBusy=true）时，托管 Agy 仍应判忙
	rig.agyStatus[testSessC] = sessionproto.StatusIdle
	rig.host.busy[otherAgyDir] = true
	assertOccupancy(t, "跨包托管 Agy 后台任务忙", rig.mgr.Query(testSessC), sessionproto.StatusBusy, false, "zeta-dev", sessionproto.HarnessAgy, "work-pc", false)
	rig.host.busy[otherAgyDir] = false
	rig.agyStatus[testSessC] = sessionproto.StatusBusy
	var agyCount int
	for _, h := range rig.mgr.Holders(ScanOptions{WithHost: true, WithStatus: true}) {
		if h.Session == testSessC && h.HostDir == otherAgyDir {
			agyCount++
		}
	}
	if agyCount != 1 {
		t.Fatalf("托管 Agy 去重失败：count=%d", agyCount)
	}

	// 终端 Codex（未知忙闲不可交接）与跨包托管 Codex（由 HostBackend.IsBusy 决定忙闲）
	assertOccupancy(t, "终端 Codex", rig.mgr.Query(codexTermSess), sessionproto.StatusUnknown, false, sessionproto.AppTerminal, sessionproto.HarnessCodex, "", true)
	assertOccupancy(t, "跨包托管空闲 Codex", rig.mgr.Query(codexHostedSess), sessionproto.StatusIdle, true, "zeta-dev", sessionproto.HarnessCodex, "", true)
	rig.host.busy[otherCodexDir] = true
	assertOccupancy(t, "跨包托管忙 Codex", rig.mgr.Query(codexHostedSess), sessionproto.StatusBusy, false, "zeta-dev", sessionproto.HarnessCodex, "", true)
}

func TestNestedChildInheritingHostMarkAndMalformedMarks(t *testing.T) {
	rig := newTestRig(t, "zeta")
	dir := rig.hostDir("zeta", "k1")
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 120, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.proc.add(120, &fakeProcEntry{
		cmdline:   []string{"agy", "acp"},
		env:       map[string]string{HostMark: "zeta/k1"},
		fdTargets: []string{rig.presenceLock(testSessA)},
	})
	rig.agyStatus[testSessA] = sessionproto.StatusIdle

	// 子进程继承了 ZETA_HOST=zeta/k1 但持有另一个会话 testSessB：不能认成该托管目录的进程
	rig.proc.add(121, &fakeProcEntry{
		cmdline:   []string{"agy"},
		env:       map[string]string{HostMark: "zeta/k1"},
		fdTargets: []string{rig.presenceLock(testSessB)},
	})
	rig.agyStatus[testSessB] = sessionproto.StatusIdle

	if occ := rig.mgr.Query(testSessB); occ.Status == nil || *occ.Status != sessionproto.StatusIdle {
		t.Fatalf("嵌套子进程应被识别为外部占用：%+v", occ)
	}
	if released, busy := rig.mgr.ReleaseHosted(testSessB); released != 0 || busy || len(rig.host.released) != 0 {
		t.Fatalf("释放嵌套会话不应触碰父托管进程：released=%d busy=%v", released, busy)
	}

	for _, bad := range []string{"zeta", "zeta/", "zeta/..", "other/k", "zeta/a/b"} {
		rig.proc.add(122, &fakeProcEntry{cmdline: []string{"agy"}, env: map[string]string{HostMark: bad}})
		if got, ok := rig.mgr.HostDirOf(122, testSessA); ok {
			t.Fatalf("非法记号 %q 被误认为 %s", bad, got)
		}
	}
}

func TestStatusRankingAndDeviceAttribution(t *testing.T) {
	rig := newTestRig(t, "zeta")

	rig.proc.add(130, &fakeProcEntry{
		cmdline:   []string{"agy"},
		fdTargets: []string{rig.presenceLock(testSessA)},
		env:       map[string]string{"SSH_CONNECTION": "2001:db8::4 51234 2001:db8::2 22"},
	})
	rig.agyStatus[testSessA] = sessionproto.StatusBusy

	if occ := rig.mgr.Query(testSessA); occ.Status == nil || *occ.Status != sessionproto.StatusBusy ||
		occ.HandsOver || occ.App != sessionproto.AppTerminal || occ.Device != "work-pc" || occ.Local {
		t.Fatalf("busy 并附带设备名异常：%+v", occ)
	}

	_ = rig.mgr.PlaceOf("192.0.2.4 1 192.0.2.2 22", "DESKTOP")
	if rig.tsRuns != 1 {
		t.Fatalf("1 分钟内 tailscale 应只调用 1 次，实际 %d", rig.tsRuns)
	}
	rig.now = rig.now.Add(tailscaleFresh + time.Second)
	if got := rig.mgr.PlaceOf("192.168.1.7 1 192.168.1.2 22", "DESKTOP"); got != (Device{Name: "DESKTOP"}) {
		t.Fatalf("非 tailnet 应回退上报设备名：%+v", got)
	}
	if rig.tsRuns != 2 {
		t.Fatalf("过期后 tailscale 应刷新，实际调用 %d 次", rig.tsRuns)
	}
	if got := rig.mgr.PlaceOf("127.0.0.1 1 127.0.0.1 22", "DESKTOP"); got != (Device{Local: true}) {
		t.Fatalf("回环地址应为本机：%+v", got)
	}
	if got := rig.mgr.IntroducedDevice("Xiaomi 17", "", false); got != (Device{}) {
		t.Fatalf("未握手客户端应返回未知：%+v", got)
	}

	// 托管进程忽略自身环境中的 SSH_CONNECTION
	dir := rig.hostDir("zeta-dev", "k-no-client")
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta-dev", PID: 133, Harness: sessionproto.HarnessAgy, Session: testSessB}
	rig.proc.add(133, &fakeProcEntry{
		cmdline:   []string{"agy", "acp"},
		env:       map[string]string{HostMark: "zeta-dev/k-no-client", "SSH_CONNECTION": "192.0.2.4 1 192.0.2.2 22"},
		fdTargets: []string{rig.presenceLock(testSessB)},
	})
	if got := rig.mgr.DeviceOf(Holder{PID: 133, HostDir: dir}); got != (Device{}) {
		t.Fatalf("托管进程不应读取环境 SSH_CONNECTION：%+v", got)
	}

	// 主机未装 tailscale 时退回 IP 不报错
	noTS := NewTailscaleResolver(func(context.Context) ([]byte, error) { return nil, errors.New("not found") })
	if got := noTS.PlaceOf("192.0.2.4 1 192.0.2.2 22", ""); got != (Device{Name: "192.0.2.4"}) {
		t.Fatalf("无 tailscale 应返回 IP：%+v", got)
	}
}

func TestHandOffTerminalAndOtherPackageHosted(t *testing.T) {
	rig := newTestRig(t, "zeta")

	if res := rig.mgr.HandOff(testSessA); !res.Handed || res.Status != nil {
		t.Fatalf("无人占用应直接交接成功：%+v", res)
	}

	// 空闲终端收到 SIGINT 后退出，不影响其他会话
	rig.proc.add(140, &fakeProcEntry{
		cmdline:   []string{"agy"},
		fdTargets: []string{rig.presenceLock(testSessA)},
		onSignal:  func(sig syscall.Signal) bool { return sig == syscall.SIGINT },
	})
	rig.agyStatus[testSessA] = sessionproto.StatusIdle
	rig.proc.add(141, &fakeProcEntry{
		cmdline:   []string{"agy"},
		fdTargets: []string{rig.presenceLock(testSessB)},
	})
	rig.agyStatus[testSessB] = sessionproto.StatusIdle

	if res := rig.mgr.HandOff(testSessA); !res.Handed {
		t.Fatalf("空闲终端交接失败：%+v", res)
	}
	if !slices.Equal(rig.proc.received(140), []syscall.Signal{syscall.SIGINT}) {
		t.Fatalf("空闲终端应仅收到 SIGINT：%v", rig.proc.received(140))
	}
	if len(rig.proc.received(141)) != 0 {
		t.Fatalf("其他会话不应收到信号：%v", rig.proc.received(141))
	}

	rig.proc.add(142, &fakeProcEntry{
		cmdline:   []string{"agy"},
		fdTargets: []string{rig.presenceLock(testSessA)},
	})
	rig.agyStatus[testSessA] = sessionproto.StatusBusy
	if res := rig.mgr.HandOff(testSessA); res.Handed || res.Status == nil || *res.Status != sessionproto.StatusBusy {
		t.Fatalf("忙终端不应交接：%+v", res)
	}
	if len(rig.proc.received(142)) != 0 {
		t.Fatalf("忙终端不应收到信号：%v", rig.proc.received(142))
	}
	rig.proc.remove(142)

	// 忽略 SIGINT 的终端返回 stuck，不升级 SIGKILL
	rig.proc.add(143, &fakeProcEntry{
		cmdline:   []string{"agy"},
		fdTargets: []string{rig.presenceLock(testSessA)},
		onSignal:  func(syscall.Signal) bool { return false },
	})
	rig.agyStatus[testSessA] = sessionproto.StatusWaiting
	if res := rig.mgr.HandOff(testSessA); res.Handed || res.Status == nil || *res.Status != sessionproto.StatusStuck {
		t.Fatalf("不退出的终端应返回 stuck：%+v", res)
	}
	if !slices.Equal(rig.proc.received(143), []syscall.Signal{syscall.SIGINT}) {
		t.Fatalf("交接超时不应升级 SIGKILL：%v", rig.proc.received(143))
	}
	rig.proc.remove(143)

	otherDir := rig.hostDir("zeta-dev", "k-rel")
	rig.host.hosts[otherDir] = HostedProcess{Dir: otherDir, Package: "zeta-dev", PID: 144, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.host.onRel = func(dir string) error {
		if dir == otherDir {
			rig.proc.remove(144)
		}
		return nil
	}
	rig.proc.add(144, &fakeProcEntry{
		cmdline:   []string{"agy", "acp"},
		env:       map[string]string{HostMark: "zeta-dev/k-rel"},
		fdTargets: []string{rig.presenceLock(testSessA)},
	})
	rig.agyStatus[testSessA] = sessionproto.StatusIdle
	if res := rig.mgr.HandOff(testSessA); !res.Handed || !slices.Contains(rig.host.released, otherDir) {
		t.Fatalf("跨包托管交接失败：%+v released=%v", res, rig.host.released)
	}
}

// agy 1.6.0 的共享 server 一个进程持有它托管的所有会话锁（命令行与锁的归属取自实测）：会话照样算被占用，但接管和结束都不能向它发信号。
func TestAgySharedServerOccupiesWithoutBeingSignaled(t *testing.T) {
	presence := func(rig *testRig, id string) string { return filepath.Join(rig.agyDir, "presence", id+".lock") }
	for name, server := range map[string]func(*testRig) *fakeProcEntry{
		"后台 server": func(rig *testRig) *fakeProcEntry {
			return &fakeProcEntry{
				cmdline:   []string{"/home/u/.local/bin/agy", "--log-file=/x/daemon/cli-server.log", "server", "run"},
				fdTargets: []string{presence(rig, testSessA), presence(rig, testSessB)},
			}
		},
		"命令行认不出、持有 server 锁": func(rig *testRig) *fakeProcEntry {
			return &fakeProcEntry{
				cmdline:   []string{"agy", "some-daemon"},
				fdTargets: []string{filepath.Join(rig.agyDir, "daemon", "cli-server.lock"), presence(rig, testSessA), presence(rig, testSessB)},
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newTestRig(t, "zeta")
			// server 由本包托管的会话 A 里的命令拉起，带着 ZETA_HOST，也不算本包托管的进程
			dir := rig.hostDir("zeta", "k")
			rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 299, Harness: sessionproto.HarnessAgy, Session: testSessA}
			entry := server(rig)
			entry.env = map[string]string{HostMark: "zeta/k", "SSH_CONNECTION": "192.0.2.4 1 192.0.2.2 22"}
			entry.onSignal = func(syscall.Signal) bool { return true }
			rig.proc.add(300, entry)
			// 附着着它的终端自己不持锁，不占会话
			rig.proc.add(301, &fakeProcEntry{cmdline: []string{"agy", "--server"}})

			for _, status := range []string{sessionproto.StatusIdle, sessionproto.StatusBusy} {
				rig.agyStatus[testSessA] = status
				occ := rig.mgr.Query(testSessA)
				if occ.Status == nil || *occ.Status != status || occ.HandsOver || !occ.Shared || occ.SharedNoteCode != "occupancySharedAgy" || !strings.Contains(occ.SharedNote, "agy 共享服务") || occ.App != sessionproto.AppShared || occ.Device != "" || occ.Local {
					t.Fatalf("占用 = %+v", occ)
				}
				if res := rig.mgr.HandOff(testSessA); res.Handed || res.Status == nil || *res.Status != status {
					t.Fatalf("不应报告已交出：%+v", res)
				}
				if ended, err := rig.mgr.EndElsewhere(testSessA); ended != 0 || !errors.Is(err, ErrSharedServer) {
					t.Fatalf("EndElsewhere = %d, %v", ended, err)
				}
			}
			if n := rig.mgr.EndOwnHosted(testSessA); n != 0 || len(rig.host.released) != 0 {
				t.Fatalf("共享 server 不归本包托管：%d %v", n, rig.host.released)
			}
			if released, busy := rig.mgr.ReleaseHosted(testSessA); released != 0 || busy {
				t.Fatalf("ReleaseHosted = %d, %v", released, busy)
			}
			// 根上兜底：哪条路径把共享 server 交给 signalHolders 都不发信号
			if signaled := rig.mgr.signalHolders(rig.mgr.OutsideHolders(false), syscall.SIGTERM); len(signaled) != 0 {
				t.Fatalf("signalHolders 不应向共享 server 发信号：%v", signaled)
			}
			if got := rig.proc.received(300); len(got) != 0 {
				t.Fatalf("共享 server 收到了信号：%v", got)
			}
			if m := rig.mgr.SessionMarks(); !m.External[testSessA] || !m.External[testSessB] || m.Shared[testSessA] != "occupancySharedAgy" || m.Shared[testSessB] != "occupancySharedAgy" {
				t.Fatalf("两个会话都应标成在别处共享运行：external=%v shared=%v", m.External, m.Shared)
			}
			if !rig.mgr.Active(testSessB) {
				t.Fatal("共享 server 里的会话应算占用中")
			}
		})
	}
}

// 没人附着、在共享 server 里接着跑的会话没有会话锁，只有会话库开着：跑着时算占用，跑完就不算。
func TestAgySharedServerOccupiesUnattachedRunningSession(t *testing.T) {
	rig := newTestRig(t, "zeta")
	db := func(id string) string { return filepath.Join(rig.agyDir, "conversations", id+".db") }
	rig.proc.add(300, &fakeProcEntry{
		cmdline:   []string{"agy", "--log-file=/x/daemon/cli-server.log", "server", "run"},
		fdTargets: []string{db(testSessA), db(testSessA), db(testSessA) + "-wal", db(testSessB)},
		onSignal:  func(syscall.Signal) bool { return true },
	})
	rig.agyStatus[testSessA] = sessionproto.StatusBusy
	rig.agyStatus[testSessB] = sessionproto.StatusIdle

	if occ := rig.mgr.Query(testSessA); occ.Status == nil || *occ.Status != sessionproto.StatusBusy || !occ.Shared || occ.HandsOver {
		t.Fatalf("跑着的会话占用 = %+v", occ)
	}
	rig.agyStatus[testSessA] = sessionproto.StatusWaiting
	if occ := rig.mgr.Query(testSessA); occ.Status == nil || *occ.Status != sessionproto.StatusWaiting || !occ.Shared || occ.HandsOver {
		t.Fatalf("等待输入的未附着共享服务会话占用 = %+v", occ)
	}
	rig.agyStatus[testSessA] = sessionproto.StatusBusy
	if occ := rig.mgr.Query(testSessB); occ.Status != nil || occ.Shared {
		t.Fatalf("闲着、没人附着的会话不应算占用：%+v", occ)
	}
	if ended, err := rig.mgr.EndElsewhere(testSessA); ended != 0 || !errors.Is(err, ErrSharedServer) {
		t.Fatalf("EndElsewhere = %d, %v", ended, err)
	}

	rig.agyStatus[testSessA] = sessionproto.StatusIdle
	if occ := rig.mgr.Query(testSessA); occ.Status != nil {
		t.Fatalf("跑完后不应再算占用：%+v", occ)
	}
	if got := rig.proc.received(300); len(got) != 0 {
		t.Fatalf("共享 server 收到了信号：%v", got)
	}

	// 别的进程开着会话库（agy acp、sqlite3）不算占用
	rig.agyStatus[testSessA] = sessionproto.StatusBusy
	rig.proc.remove(300)
	rig.proc.add(302, &fakeProcEntry{cmdline: []string{"agy", "acp", "--worker"}, fdTargets: []string{db(testSessA)}})
	if occ := rig.mgr.Query(testSessA); occ.Status != nil {
		t.Fatalf("只有共享 server 才看会话库：%+v", occ)
	}
}

// 用户退出终端后 server 还开着会话库约 30 秒，这时在 Zeta 或独立终端接着跑这个会话，不算 server 占着。
func TestAgyUnattachedSharedServerYieldsToOtherHolders(t *testing.T) {
	rig := newTestRig(t, "zeta")
	db := filepath.Join(rig.agyDir, "conversations", testSessA+".db")
	rig.proc.add(300, &fakeProcEntry{cmdline: []string{"agy", "server"}, fdTargets: []string{db}, onSignal: func(syscall.Signal) bool { return true }})
	rig.agyStatus[testSessA] = sessionproto.StatusBusy

	// Zeta 自己托管的 agy acp 在跑
	dir := rig.hostDir("zeta", "k")
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 400, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.proc.add(400, &fakeProcEntry{cmdline: []string{"zeta-helper", "host-run", "--harness", "agy"}, env: map[string]string{HostMark: "zeta/k"}})
	if occ := rig.mgr.Query(testSessA); occ.Status != nil || occ.Shared {
		t.Fatalf("自己在跑的会话不应报被占用：%+v", occ)
	}
	if m := rig.mgr.SessionMarks(); m.External[testSessA] || len(m.Shared) != 0 {
		t.Fatalf("自己在跑的会话不应标成在别处或共享运行：external=%v shared=%v", m.External, m.Shared)
	}

	// 换成独立终端接着跑：照旧能交接
	delete(rig.host.hosts, dir)
	rig.proc.remove(400)
	rig.agyStatus[testSessA] = sessionproto.StatusIdle
	rig.proc.add(310, &fakeProcEntry{
		cmdline:   []string{"agy", "--no-server"},
		fdTargets: []string{filepath.Join(rig.agyDir, "presence", testSessA+".lock")},
		onSignal:  func(sig syscall.Signal) bool { return sig == syscall.SIGINT },
	})
	rig.agyStatus[testSessA] = sessionproto.StatusIdle
	if occ := rig.mgr.Query(testSessA); !occ.HandsOver || occ.Shared {
		t.Fatalf("占用 = %+v", occ)
	}
	if got := rig.proc.received(300); len(got) != 0 {
		t.Fatalf("共享 server 收到了信号：%v", got)
	}
}

// 不附着共享 server 的终端（agy --no-server）自己持锁，照旧能接管。
func TestAgyStandaloneTerminalStillHandsOver(t *testing.T) {
	rig := newTestRig(t, "zeta")
	rig.agyStatus[testSessA] = sessionproto.StatusIdle
	rig.proc.add(310, &fakeProcEntry{
		cmdline:   []string{"agy", "--no-server"},
		fdTargets: []string{filepath.Join(rig.agyDir, "presence", testSessA+".lock")},
		onSignal:  func(sig syscall.Signal) bool { return sig == syscall.SIGINT },
	})
	if occ := rig.mgr.Query(testSessA); !occ.HandsOver || occ.Shared {
		t.Fatalf("占用 = %+v", occ)
	}
	if res := rig.mgr.HandOff(testSessA); !res.Handed || !slices.Equal(rig.proc.received(310), []syscall.Signal{syscall.SIGINT}) {
		t.Fatalf("交接 = %+v，信号 %v", res, rig.proc.received(310))
	}
}

// 同一会话的占用者里只要有共享 server 就不能交出，哪怕排在前面的是独立终端（各路径与 EndElsewhere 一致）。
func TestAgyAnySharedHolderBlocksHandOff(t *testing.T) {
	rig := newTestRig(t, "zeta")
	rig.agyStatus[testSessA] = sessionproto.StatusIdle
	lock := filepath.Join(rig.agyDir, "presence", testSessA+".lock")
	rig.proc.add(290, &fakeProcEntry{cmdline: []string{"agy", "--no-server"}, fdTargets: []string{lock}, onSignal: func(syscall.Signal) bool { return true }})
	rig.proc.add(300, &fakeProcEntry{cmdline: []string{"agy", "server"}, fdTargets: []string{lock}, onSignal: func(syscall.Signal) bool { return true }})

	if occ := rig.mgr.Query(testSessA); occ.HandsOver || !occ.Shared {
		t.Fatalf("占用 = %+v", occ)
	}
	if res := rig.mgr.HandOff(testSessA); res.Handed {
		t.Fatalf("不应交出：%+v", res)
	}
	if got := append(rig.proc.received(290), rig.proc.received(300)...); len(got) != 0 {
		t.Fatalf("不应发信号：%v", got)
	}
}

func TestReleaseHostedSkipsBusyAncestorsAndEscalates(t *testing.T) {
	rig := newTestRig(t, "zeta")
	dir := rig.hostDir("zeta", "k-wait")
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 150, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.host.busy[dir] = true
	rig.proc.add(150, &fakeProcEntry{
		cmdline:   []string{"agy", "acp"},
		env:       map[string]string{HostMark: "zeta/k-wait"},
		fdTargets: []string{rig.presenceLock(testSessA)},
		onSignal:  func(sig syscall.Signal) bool { return sig == syscall.SIGKILL },
	})
	rig.agyStatus[testSessA] = sessionproto.StatusIdle

	if released, busy := rig.mgr.ReleaseHosted(testSessA); released != 0 || !busy {
		t.Fatalf("正忙不应释放：released=%d busy=%v", released, busy)
	}

	// 本进程祖先不释放：self(9999) -> parent(150)
	rig.proc.add(9999, &fakeProcEntry{stat: procStatInfo{PPID: 150, State: 'S'}, cmdline: []string{"zeta-helper"}})
	rig.host.busy[dir] = false
	if released, busy := rig.mgr.ReleaseHosted(testSessA); released != 0 || busy {
		t.Fatalf("祖先进程不应被释放：released=%d busy=%v", released, busy)
	}
	rig.proc.remove(9999)

	// 空闲时释放；进程忽略 RequestRelease 与 SIGTERM，最终升级到 SIGKILL
	if released, busy := rig.mgr.ReleaseHosted(testSessA); released != 1 || busy {
		t.Fatalf("空闲应释放：released=%d busy=%v", released, busy)
	}
	if !slices.Equal(rig.proc.received(150), []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}) {
		t.Fatalf("忽略释放请求应升级 SIGTERM→SIGKILL：%v", rig.proc.received(150))
	}
}

func TestEndElsewhereEscalatesAndProtectsPIDReuse(t *testing.T) {
	rig := newTestRig(t, "zeta")

	// 外部进程忽略 SIGTERM，升级 SIGKILL
	rig.proc.add(160, &fakeProcEntry{
		stat:      procStatInfo{Start: "8160", State: 'S'},
		cmdline:   []string{"agy"},
		fdTargets: []string{rig.presenceLock(testSessA)},
		onSignal:  func(sig syscall.Signal) bool { return sig == syscall.SIGKILL },
	})

	// 外部进程收到 SIGTERM 后退出，且同一 PID 立即被新进程（不同 Start）复用：绝不能再发 SIGKILL
	rig.proc.add(161, &fakeProcEntry{
		stat:    procStatInfo{Start: "8161", State: 'S'},
		cmdline: []string{"codex", "resume", testSessA},
		onSignal: func(sig syscall.Signal) bool {
			if sig == syscall.SIGTERM {
				rig.proc.add(161, &fakeProcEntry{
					stat:    procStatInfo{Start: "99999", State: 'S'},
					cmdline: []string{"unrelated-daemon"},
				})
			}
			return false
		},
	})

	ownDir := rig.hostDir("zeta", "k-own")
	rig.host.hosts[ownDir] = HostedProcess{Dir: ownDir, Package: "zeta", PID: 162, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.proc.add(162, &fakeProcEntry{
		stat:      procStatInfo{Start: "8162", State: 'S'},
		cmdline:   []string{"agy", "acp"},
		env:       map[string]string{HostMark: "zeta/k-own"},
		fdTargets: []string{rig.presenceLock(testSessA)},
	})
	rig.agyStatus[testSessA] = sessionproto.StatusIdle

	if ended, err := rig.mgr.EndElsewhere(testSessA); ended != 2 || err != nil {
		t.Fatalf("应结束 2 个外部进程，实际 %d，错误 %v", ended, err)
	}
	if !slices.Equal(rig.proc.received(160), []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}) {
		t.Fatalf("忽略 TERM 的进程应升级 SIGKILL：%v", rig.proc.received(160))
	}
	if !slices.Equal(rig.proc.received(161), []syscall.Signal{syscall.SIGTERM}) {
		t.Fatalf("PID 复用后的新进程不应收到 SIGKILL：%v", rig.proc.received(161))
	}
	if _, ok := rig.proc.Stat(161); !ok {
		t.Fatal("PID 复用后的新进程被误杀")
	}
	if len(rig.proc.received(162)) != 0 {
		t.Fatalf("本包托管进程不应被 EndElsewhere 触碰：%v", rig.proc.received(162))
	}

	if rig.mgr.Active(testSessA) {
		t.Fatal("外部已清且本包空闲时 Active 应为假")
	}
	rig.agyStatus[testSessA] = sessionproto.StatusBusy
	if !rig.mgr.Active(testSessA) {
		t.Fatal("本包托管进程正忙时 Active 应为真")
	}
	rig.host.onRel = func(dir string) error {
		if dir == ownDir {
			rig.proc.remove(162)
		}
		return nil
	}
	if ended := rig.mgr.EndOwnHosted(testSessA); ended != 1 || !slices.Contains(rig.host.released, ownDir) {
		t.Fatalf("EndOwnHosted 应结束本包托管进程：ended=%d released=%v", ended, rig.host.released)
	}
}

// 命令行不带会话号的 Codex 进程按写锁认：自己持锁的终端是普通占用，能结束；Zeta 托管的 app-server 不算别处占着
// （它持着的可能是刚换掉的旧会话），由托管记录认。
func TestCodexWriterHoldersByKind(t *testing.T) {
	rig := newTestRig(t, "zeta")
	locks := filepath.Join(rig.home, ".codex", "thread-writer-locks")
	rig.proc.add(210, &fakeProcEntry{
		cmdline:   []string{"codex", "resume", "--last"},
		fdTargets: []string{filepath.Join(locks, testSessA+".lock")},
		onSignal:  func(sig syscall.Signal) bool { return sig == syscall.SIGTERM },
	})
	dir := rig.hostDir("zeta", "cx")
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 220, Harness: sessionproto.HarnessCodex, Session: testSessC}
	rig.proc.add(220, &fakeProcEntry{cmdline: []string{"zeta-helper", "host-run", "--harness", "codex"}, env: map[string]string{HostMark: "zeta/cx"}})
	rig.proc.add(221, &fakeProcEntry{
		stat:      procStatInfo{PPID: 220},
		cmdline:   []string{"codex", "app-server"},
		env:       map[string]string{HostMark: "zeta/cx"},
		fdTargets: []string{filepath.Join(locks, testSessB+".lock"), filepath.Join(locks, testSessC+".lock")},
	})

	// 看不出忙闲，和带会话号的 codex resume 一样不提供接管，但能结束
	if occ := rig.mgr.Query(testSessA); occ.Status == nil || occ.Shared {
		t.Fatalf("自己持锁的终端是普通占用：%+v", occ)
	}
	if ended, err := rig.mgr.EndElsewhere(testSessA); ended != 1 || err != nil || !slices.Contains(rig.proc.received(210), syscall.SIGTERM) {
		t.Fatalf("EndElsewhere = %d, %v，信号 %v", ended, err, rig.proc.received(210))
	}
	if occ := rig.mgr.Query(testSessB); occ.Status != nil {
		t.Fatalf("Zeta 托管的 app-server 持着的旧会话不应算别处占着：%+v", occ)
	}
	if m := rig.mgr.SessionMarks(); m.External[testSessB] || m.External[testSessC] {
		t.Fatalf("Zeta 托管的不应标成在别处运行：%v", m.External)
	}

	// 托管 Codex 对话里经薄 shim（如 node 包装脚本）启动的直系 app-server 仍应豁免
	const sessShim = "11111111-1111-4222-8333-444444444444"
	rig.proc.add(225, &fakeProcEntry{stat: procStatInfo{PPID: 220}, cmdline: []string{"node", "/opt/codex/bin/codex.js", "app-server"}})
	rig.proc.add(226, &fakeProcEntry{
		stat:      procStatInfo{PPID: 225},
		cmdline:   []string{"codex", "app-server", "--listen", "stdio://"},
		env:       map[string]string{HostMark: "zeta/cx"},
		fdTargets: []string{filepath.Join(locks, sessShim+".lock")},
	})
	if occ := rig.mgr.Query(sessShim); occ.Status != nil {
		t.Fatalf("经薄 shim 启动的 Zeta 托管 app-server 应豁免：%+v", occ)
	}

	// 托管 Codex 对话内嵌套启动的独立 codex resume 与嵌套 app-server（经过 221 -> bash -> 子进程）均不得豁免
	const (
		sessNestedCLI = "22222222-1111-4222-8333-444444444444"
		sessNestedApp = "33333333-1111-4222-8333-444444444444"
		sessDetached  = "44444444-1111-4222-8333-444444444444"
	)
	rig.proc.add(222, &fakeProcEntry{stat: procStatInfo{PPID: 221}, cmdline: []string{"bash", "-c", "codex"}})
	rig.proc.add(223, &fakeProcEntry{
		stat:      procStatInfo{PPID: 222},
		cmdline:   []string{"codex", "resume", "--last"},
		env:       map[string]string{HostMark: "zeta/cx"},
		fdTargets: []string{filepath.Join(locks, sessNestedCLI+".lock")},
	})
	rig.proc.add(224, &fakeProcEntry{
		stat:      procStatInfo{PPID: 222},
		cmdline:   []string{"codex", "app-server", "--listen", "stdio://"},
		env:       map[string]string{HostMark: "zeta/cx"},
		fdTargets: []string{filepath.Join(locks, sessNestedApp+".lock")},
	})
	rig.proc.add(227, &fakeProcEntry{
		stat:      procStatInfo{PPID: 1},
		cmdline:   []string{"codex", "app-server", "--listen", "stdio://"},
		env:       map[string]string{HostMark: "zeta/cx"},
		fdTargets: []string{filepath.Join(locks, sessDetached+".lock")},
	})
	if occ := rig.mgr.Query(sessNestedCLI); occ.Status == nil || occ.Shared {
		t.Fatalf("托管 Codex 会话内嵌套运行的 codex resume 应算普通外部占用：%+v", occ)
	}
	if occ := rig.mgr.Query(sessNestedApp); occ.Status == nil || !occ.Shared || occ.HandsOver {
		t.Fatalf("托管 Codex 会话内嵌套运行的 codex app-server 应算共享占用：%+v", occ)
	}
	if occ := rig.mgr.Query(sessDetached); occ.Status == nil || !occ.Shared || occ.HandsOver || occ.App != sessionproto.AppShared {
		t.Fatalf("脱离托管父链的 codex app-server 即使带 ZETA_HOST 也应算共享占用：%+v", occ)
	}

	// 在托管的对话里拉起的常驻后台服务带着 ZETA_HOST，却不是 Zeta 托管的：照算共享占用
	const sessD = "dddddddd-1111-4222-8333-444444444444"
	rig.proc.add(230, &fakeProcEntry{
		cmdline:   []string{"codex", "app-server", "--managed-daemon"},
		env:       map[string]string{HostMark: "zeta/cx"},
		fdTargets: []string{filepath.Join(locks, sessD+".lock")},
	})
	if occ := rig.mgr.Query(sessD); occ.Status == nil || !occ.Shared || occ.HandsOver {
		t.Fatalf("带托管标记的常驻后台服务应算共享占用：%+v", occ)
	}

	// 托管的 Antigravity 对话里运行的 codex resume --last 带着那个对话的 ZETA_HOST，却不是 Zeta 托管的 Codex：照算别处占着
	const sessE = "eeeeeeee-1111-4222-8333-444444444444"
	ag := rig.hostDir("zeta", "ag")
	rig.host.hosts[ag] = HostedProcess{Dir: ag, Package: "zeta", PID: 240, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.proc.add(241, &fakeProcEntry{
		cmdline:   []string{"codex", "resume", "--last"},
		env:       map[string]string{HostMark: "zeta/ag"},
		fdTargets: []string{filepath.Join(locks, sessE+".lock")},
	})
	if occ := rig.mgr.Query(sessE); occ.Status == nil || occ.Shared {
		t.Fatalf("别的托管对话里的 codex 应算普通占用：%+v", occ)
	}

	// 锁文件已删掉的不算
	const sessF = "ffffffff-1111-4222-8333-444444444444"
	rig.proc.add(250, &fakeProcEntry{
		cmdline:   []string{"codex", "app-server"},
		fdTargets: []string{filepath.Join(locks, sessF+".lock") + " (deleted)"},
	})
	if occ := rig.mgr.Query(sessF); occ.Status != nil {
		t.Fatalf("锁文件已删掉的不应算占用：%+v", occ)
	}
}

// ~/.codex 是符号链接时，进程打开的文件给的是解析后的路径，照样认得出写锁。
func TestCodexWriterHoldersFollowSymlinkedDir(t *testing.T) {
	rig := newTestRig(t, "zeta")
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "thread-writer-locks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(rig.home, ".codex")); err != nil {
		t.Fatal(err)
	}
	rig.proc.add(240, &fakeProcEntry{
		cmdline:   []string{"codex", "resume", "--last"},
		fdTargets: []string{filepath.Join(real, "thread-writer-locks", testSessA+".lock")},
	})
	if occ := rig.mgr.Query(testSessA); occ.Status == nil {
		t.Fatalf("应认出解析后路径上的写锁：%+v", occ)
	}
}

func TestListOwnersUseHostedCLIAndNativeCodexWriter(t *testing.T) {
	rig := newTestRig(t, "zeta")
	dir := rig.hostDir("zeta", "agy")
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 101, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.proc.add(101, &fakeProcEntry{cmdline: []string{"zeta-helper", "host-run", "--harness", "agy", "--"}})
	rig.proc.add(102, &fakeProcEntry{cmdline: []string{"agy"}, env: map[string]string{HostMark: "zeta/agy"}, fdTargets: []string{filepath.Join(rig.agyDir, "presence", testSessA+".lock")}})
	rig.proc.add(203, &fakeProcEntry{cmdline: []string{"codex", "resume", "--last"}})
	locks := filepath.Join(rig.home, ".codex", "thread-writer-locks")
	rig.proc.add(204, &fakeProcEntry{cmdline: []string{"codex", "app-server", "--listen", "unix://", "--managed-daemon"}, fdTargets: []string{filepath.Join(locks, testSessB+".lock"), filepath.Join(locks, ".coordination.lock"), filepath.Join(rig.home, "other", testSessC+".lock")}})
	marks := rig.mgr.SessionMarks()
	if len(marks.Owners) != 2 || marks.Owners[testSessA] != "102/1102" || marks.Owners[testSessB] != "204/1204" || !marks.External[testSessB] || marks.External[testSessA] || marks.Shared[testSessB] != "occupancySharedCodex" {
		t.Fatalf("会话占用 %v，外部 %v，共享 %v", marks.Owners, marks.External, marks.Shared)
	}
	if got := rig.mgr.SessionOwners(); got[testSessA] != marks.Owners[testSessA] || got[testSessB] != marks.Owners[testSessB] {
		t.Fatalf("拖动和订阅使用的身份不同：%v", got)
	}
	// 常驻后台服务占着的会话：照报被占用，但不能接管、结束时报错，不向它发信号（Codex 拒绝别的进程恢复这个会话）
	if got := rig.mgr.OutsideHolders(false); len(got) != 1 || got[0].PID != 204 || !got[0].Shared {
		t.Fatalf("常驻后台服务应算作共享占用：%+v", got)
	}
	if occ := rig.mgr.Query(testSessB); occ.Status == nil || occ.HandsOver || !occ.Shared || occ.SharedNoteCode != "occupancySharedCodex" || !strings.Contains(occ.SharedNote, "Codex 后台服务") || occ.App != sessionproto.AppShared || occ.Harness != sessionproto.HarnessCodex {
		t.Fatalf("占用 = %+v", occ)
	}
	if res := rig.mgr.HandOff(testSessB); res.Handed {
		t.Fatalf("不应交出：%+v", res)
	}
	if ended, err := rig.mgr.EndElsewhere(testSessB); ended != 0 || !errors.Is(err, ErrCodexSharedServer) {
		t.Fatalf("EndElsewhere = %d, %v", ended, err)
	}
	if got := rig.proc.received(204); len(got) != 0 {
		t.Fatalf("常驻后台服务收到了信号：%v", got)
	}
	rig.proc.remove(204)
	if rig.mgr.SessionOwners()[testSessB] != "" {
		t.Fatal("写锁消失后仍算活跃")
	}
}

func TestEndElsewhereAndHandOffCancelOnContext(t *testing.T) {
	rig := newTestRig(t, "zeta")
	// 启用真实计时器路径，设置长宽限期，验证取消 ctx 后立即中止等待。
	rig.mgr.sleep = nil
	rig.mgr.now = time.Now
	rig.mgr.cfg.EndGrace = 10 * time.Second
	rig.mgr.cfg.HandoffGrace = 10 * time.Second
	rig.mgr.pollInterval = 20 * time.Millisecond

	rig.proc.add(401, &fakeProcEntry{
		cmdline: []string{"codex", "resume", testSessA},
	})
	rig.proc.add(402, &fakeProcEntry{
		cmdline:   []string{"agy"},
		fdTargets: []string{rig.presenceLock(testSessB)},
	})
	rig.agyStatus[testSessB] = sessionproto.StatusIdle

	ctx1, cancel1 := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel1()
	start := time.Now()
	if _, err := rig.mgr.EndElsewhereContext(ctx1, testSessA); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("EndElsewhereContext 取消返回 = %v，期望 DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Fatalf("EndElsewhereContext 未及时响应取消，耗时 %v", elapsed)
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel2()
	start = time.Now()
	if _, err := rig.mgr.HandOffContext(ctx2, testSessB); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("HandOffContext 取消返回 = %v，期望 DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Fatalf("HandOffContext 未及时响应取消，耗时 %v", elapsed)
	}
}

func TestHolderDelegatedFromEnviron(t *testing.T) {
	rig := newTestRig(t, "zeta")
	locks := filepath.Join(rig.home, ".codex", "thread-writer-locks")

	const (
		sessAgyDel     = "a1111111-1111-4222-8333-444444444444"
		sessAgyNorm    = "a2222222-1111-4222-8333-444444444444"
		sessAgyZero    = "a3333333-1111-4222-8333-444444444444"
		sessAgyShared  = "a4444444-1111-4222-8333-444444444444"
		sessCodexDel   = "b1111111-1111-4222-8333-444444444444"
		sessCodexNorm  = "b2222222-1111-4222-8333-444444444444"
		sessCodexLock  = "b3333333-1111-4222-8333-444444444444"
		sessCodexDaem  = "b4444444-1111-4222-8333-444444444444"
		sessHostedDel  = "c1111111-1111-4222-8333-444444444444"
		sessHostedNorm = "c2222222-1111-4222-8333-444444444444"
	)

	// Agy 非共享：ZETA_DELEGATED=1 / 未设置 / ZETA_DELEGATED=0
	rig.proc.add(501, &fakeProcEntry{
		cmdline:   []string{"agy", "acp"},
		env:       map[string]string{sessionproto.DelegatedMark: "1"},
		fdTargets: []string{rig.presenceLock(sessAgyDel)},
	})
	rig.proc.add(502, &fakeProcEntry{
		cmdline:   []string{"agy", "--no-server"},
		fdTargets: []string{rig.presenceLock(sessAgyNorm)},
	})
	rig.proc.add(503, &fakeProcEntry{
		cmdline:   []string{"agy", "--no-server"},
		env:       map[string]string{sessionproto.DelegatedMark: "0"},
		fdTargets: []string{rig.presenceLock(sessAgyZero)},
	})
	// Agy 共享 server 即使继承 ZETA_DELEGATED=1 也不标 Delegated
	rig.proc.add(504, &fakeProcEntry{
		cmdline:   []string{"agy", "server", "run"},
		env:       map[string]string{sessionproto.DelegatedMark: "1"},
		fdTargets: []string{rig.presenceLock(sessAgyShared)},
	})

	// Codex 带会话号：ZETA_DELEGATED=1 / 未设置
	rig.proc.add(511, &fakeProcEntry{
		cmdline: []string{"codex", "resume", sessCodexDel},
		env:     map[string]string{sessionproto.DelegatedMark: "1"},
	})
	rig.proc.add(512, &fakeProcEntry{
		cmdline: []string{"codex", "resume", sessCodexNorm},
	})
	// Codex 按写锁认的非共享进程：ZETA_DELEGATED=1
	rig.proc.add(513, &fakeProcEntry{
		cmdline:   []string{"codex", "resume", "--last"},
		env:       map[string]string{sessionproto.DelegatedMark: "1"},
		fdTargets: []string{filepath.Join(locks, sessCodexLock+".lock")},
	})
	// Codex 常驻后台服务（共享）即使继承 ZETA_DELEGATED=1 也不标 Delegated
	rig.proc.add(514, &fakeProcEntry{
		cmdline:   []string{"codex", "app-server", "--managed-daemon"},
		env:       map[string]string{sessionproto.DelegatedMark: "1"},
		fdTargets: []string{filepath.Join(locks, sessCodexDaem+".lock")},
	})

	// 托管列表回落路径（scanHostedOtherHarnesses）：ZETA_DELEGATED=1 / 未设置
	dirDel := rig.hostDir("zeta", "del-host")
	dirNorm := rig.hostDir("zeta", "norm-host")
	rig.host.hosts[dirDel] = HostedProcess{Dir: dirDel, Package: "zeta", PID: 521, Harness: sessionproto.HarnessCodex, Session: sessHostedDel}
	rig.host.hosts[dirNorm] = HostedProcess{Dir: dirNorm, Package: "zeta", PID: 522, Harness: sessionproto.HarnessAgy, Session: sessHostedNorm}
	rig.proc.add(521, &fakeProcEntry{
		cmdline: []string{"zeta-helper", "host-run", "--harness", "codex"},
		env:     map[string]string{HostMark: "zeta/del-host", sessionproto.DelegatedMark: "1"},
	})
	rig.proc.add(522, &fakeProcEntry{
		cmdline: []string{"zeta-helper", "host-run", "--harness", "agy"},
		env:     map[string]string{HostMark: "zeta/norm-host"},
	})

	want := map[string]bool{
		sessAgyDel:     true,
		sessAgyNorm:    false,
		sessAgyZero:    false,
		sessAgyShared:  false,
		sessCodexDel:   true,
		sessCodexNorm:  false,
		sessCodexLock:  true,
		sessCodexDaem:  false,
		sessHostedDel:  true,
		sessHostedNorm: false,
	}

	for _, withHost := range []bool{false, true} {
		bySess := map[string]Holder{}
		for _, h := range rig.mgr.Holders(ScanOptions{WithHost: withHost}) {
			bySess[h.Session] = h
		}
		for sid, expect := range want {
			h, ok := bySess[sid]
			if !ok {
				t.Fatalf("withHost=%v 缺少会话 %s 的 Holder", withHost, sid)
			}
			if h.Delegated != expect {
				t.Fatalf("withHost=%v 会话 %s Delegated=%v，期望 %v（holder=%+v）", withHost, sid, h.Delegated, expect, h)
			}
		}
	}
}

func TestPathOccupants(t *testing.T) {
	rig := newTestRig(t, "zeta")
	base := t.TempDir()
	wt := filepath.Join(base, "repo-wt")
	sub := filepath.Join(wt, "sub", "dir")
	sibling := filepath.Join(base, "repo-wt-2")
	wtLink := filepath.Join(base, "wt-link")
	for _, d := range []string{sub, sibling} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(wt, wtLink); err != nil {
		t.Fatal(err)
	}

	const (
		sessTerm    = "d1111111-1111-4222-8333-444444444444"
		sessDel     = "d2222222-1111-4222-8333-444444444444"
		sessOwn     = "d3333333-1111-4222-8333-444444444444"
		sessSibling = "d4444444-1111-4222-8333-444444444444"
		sessParent  = "d5555555-1111-4222-8333-444444444444"
		sessEmpty   = "d6666666-1111-4222-8333-444444444444"
		sessSelf    = "d7777777-1111-4222-8333-444444444444"
		sessShared  = "d8888888-1111-4222-8333-444444444444"
	)

	// 1. 精确目录命中的外部终端
	rig.proc.add(601, &fakeProcEntry{
		cmdline:   []string{"agy", "--no-server"},
		cwd:       wt,
		fdTargets: []string{rig.presenceLock(sessTerm)},
	})
	// 2. 子目录命中的 Delegated 委派子会话
	rig.proc.add(602, &fakeProcEntry{
		cmdline: []string{"codex", "resume", sessDel},
		cwd:     sub,
		env:     map[string]string{sessionproto.DelegatedMark: "1"},
	})
	// 3. 经软链目录命中的本包托管进程
	ownDir := rig.hostDir("zeta", "own-wt")
	rig.host.hosts[ownDir] = HostedProcess{Dir: ownDir, Package: "zeta", PID: 603, Harness: sessionproto.HarnessCodex, Session: sessOwn}
	rig.proc.add(603, &fakeProcEntry{
		cmdline: []string{"zeta-helper", "host-run", "--harness", "codex"},
		cwd:     wtLink,
		env:     map[string]string{HostMark: "zeta/own-wt"},
	})
	// 4. 共享服务位于目标目录下，应保留 Shared 标记供调用方区分
	rig.proc.add(604, &fakeProcEntry{
		cmdline:   []string{"agy", "server", "run"},
		cwd:       wt,
		fdTargets: []string{rig.presenceLock(sessShared)},
	})
	// 5. 无关兄弟目录（前缀相同）、父目录、空 Cwd：均不应误报
	rig.proc.add(605, &fakeProcEntry{
		cmdline: []string{"codex", "resume", sessSibling},
		cwd:     sibling,
	})
	rig.proc.add(606, &fakeProcEntry{
		cmdline: []string{"codex", "resume", sessParent},
		cwd:     base,
	})
	rig.proc.add(607, &fakeProcEntry{
		cmdline: []string{"codex", "resume", sessEmpty},
	})
	// 6. 当前进程 PID（即使出现在 HostedProcess 列表中也不应算占用）
	selfDir := rig.hostDir("zeta", "self-wt")
	rig.host.hosts[selfDir] = HostedProcess{Dir: selfDir, Package: "zeta", PID: rig.proc.SelfPID(), Harness: sessionproto.HarnessCodex, Session: sessSelf}
	rig.proc.add(rig.proc.SelfPID(), &fakeProcEntry{
		cmdline: []string{"zeta-helper", "host-run", "--harness", "codex"},
		cwd:     wt,
		env:     map[string]string{HostMark: "zeta/self-wt"},
	})

	// 分别用真实路径和软链路径查询，结果应一致
	for _, query := range []string{wt, wtLink, filepath.Join(wt, "..", "repo-wt") + "/"} {
		got := rig.mgr.PathOccupants(query)
		bySess := map[string]Holder{}
		for _, h := range got {
			bySess[h.Session] = h
		}
		if len(bySess) != 4 {
			t.Fatalf("query=%q 命中数=%d，期望 4，got=%+v", query, len(bySess), got)
		}
		if h, ok := bySess[sessTerm]; !ok || h.Delegated || h.OwnHost || h.Shared {
			t.Fatalf("query=%q 外部终端标记异常：%+v", query, h)
		}
		if h, ok := bySess[sessDel]; !ok || !h.Delegated || h.OwnHost || h.Shared {
			t.Fatalf("query=%q 委派子会话标记异常：%+v", query, h)
		}
		if h, ok := bySess[sessOwn]; !ok || !h.OwnHost || h.Delegated || h.Shared {
			t.Fatalf("query=%q 本包托管标记异常：%+v", query, h)
		}
		if h, ok := bySess[sessShared]; !ok || !h.Shared || h.Delegated || h.OwnHost {
			t.Fatalf("query=%q 共享服务标记异常：%+v", query, h)
		}
		for _, bad := range []string{sessSibling, sessParent, sessEmpty, sessSelf} {
			if _, ok := bySess[bad]; ok {
				t.Fatalf("query=%q 不应误报会话 %s", query, bad)
			}
		}
	}

	// 空路径与 selfPID<=0 回退 os.Getpid()
	if got := rig.mgr.PathOccupants("  "); len(got) != 0 {
		t.Fatalf("空路径应返回空，got=%+v", got)
	}
	filtered := FilterPathOccupants(wtLink, []Holder{
		{PID: os.Getpid(), Session: "self", Cwd: wt},
		{PID: 700, Session: "other", Cwd: sub, Delegated: true},
	}, 0)
	if len(filtered) != 1 || filtered[0].PID != 700 || !filtered[0].Delegated {
		t.Fatalf("FilterPathOccupants 异常：%+v", filtered)
	}

	// osProc.Cwd 对当前进程应返回非空有效目录
	if cwd := (osProc{}).Cwd(os.Getpid()); cwd == "" {
		t.Fatal("osProc.Cwd(os.Getpid()) 返回空")
	}
}

func TestHostSocketBackendIsBusyFalseWhenSocketGoneOrExited(t *testing.T) {
	home := t.TempDir()
	b := &HostSocketBackend{Home: home}

	// 1. 托管目录或 host.sock 已不存在（刚退出删目录或尚未建好）：不应误判为忙
	missingDir := filepath.Join(home, ".cache", "zeta-dev", "hosts", "gone")
	if err := os.MkdirAll(missingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if b.IsBusy(missingDir) {
		t.Fatal("无 host.sock 且无存活守护进程的残留目录不应判忙")
	}

	// 2. host.sock 已关闭监听（ECONNREFUSED，对应守护进程 stopAccepting 后收尾窗口）：不应误判为忙
	closedDir := filepath.Join(home, ".cache", "zeta-dev", "hosts", "closed")
	if err := os.MkdirAll(closedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := host.ListenUnixSocket(filepath.Join(closedDir, "host.sock"))
	if err != nil {
		t.Fatal(err)
	}
	// Unix socket Close 会删文件，用硬链保留陈旧 socket 节点复现 ECONNREFUSED
	staleSock := filepath.Join(closedDir, "stale.sock")
	if err := os.Link(filepath.Join(closedDir, "host.sock"), staleSock); err != nil {
		_ = ln.Close()
		t.Skipf("unix socket link unsupported: %v", err)
	}
	_ = ln.Close()
	if err := os.Rename(staleSock, filepath.Join(closedDir, "host.sock")); err != nil {
		t.Fatal(err)
	}
	if b.IsBusy(closedDir) {
		t.Fatal("host.sock 已关闭监听（ECONNREFUSED）且无存活守护进程时不应判忙")
	}

	// 3. host.sock 返回 frameError "exited"（对应 daemon 已置 d.exited=true 尚未关监听）：不应误判为忙
	exitedDir := filepath.Join(home, ".cache", "zeta-dev", "hosts", "exited")
	if err := os.MkdirAll(exitedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ln2, err := host.ListenUnixSocket(filepath.Join(exitedDir, "host.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln2.Close()
	go func() {
		conn, err := ln2.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 256)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte(`{"type":"error","error":"exited"}` + "\n"))
	}()
	if b.IsBusy(exitedDir) {
		t.Fatal("守护进程已答 exited 时不应判忙")
	}
}

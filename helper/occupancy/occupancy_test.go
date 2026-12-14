package occupancy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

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
	sessions  string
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
	sessions := filepath.Join(home, ".claude", "sessions")
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(agyDir, "presence"), 0o755); err != nil {
		t.Fatal(err)
	}
	rig := &testRig{
		t:         t,
		home:      home,
		sessions:  sessions,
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
		Home:              home,
		Package:           pkg,
		ClaudeSessionsDir: sessions,
		AgyDir:            agyDir,
		Host:              rig.host,
		Tailscale:         ts,
		HandoffGrace:      50 * time.Millisecond,
		ReleaseGrace:      50 * time.Millisecond,
		EndGrace:          50 * time.Millisecond,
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

func (r *testRig) writeClaudeReg(pid int, content string) {
	r.t.Helper()
	path := filepath.Join(r.sessions, strconv.Itoa(pid)+".json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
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

	// 1. Claude: 正常存活、僵尸进程、PID 复用（procStart 不匹配）
	rig.proc.add(101, &fakeProcEntry{
		stat:    procStatInfo{Start: "5001", State: 'S'},
		cmdline: []string{"claude", "--resume", testSessA},
	})
	rig.writeClaudeReg(101, `{"pid":101,"sessionId":"`+testSessA+`","procStart":"5001","status":"idle","entrypoint":"cli"}`)

	rig.proc.add(102, &fakeProcEntry{
		stat:    procStatInfo{Start: "5002", State: 'Z'},
		cmdline: []string{"claude"},
	})
	rig.writeClaudeReg(102, `{"pid":102,"sessionId":"`+testSessB+`","procStart":"5002","status":"busy","entrypoint":"cli"}`)

	rig.proc.add(103, &fakeProcEntry{
		stat:    procStatInfo{Start: "9999", State: 'S'},
		cmdline: []string{"claude"},
	})
	rig.writeClaudeReg(103, `{"pid":103,"sessionId":"`+testSessC+`","procStart":"5003","status":"busy","entrypoint":"cli"}`)

	// 2. Agy: 僵尸进程持有 presence 锁应被忽略
	rig.proc.add(201, &fakeProcEntry{
		stat:      procStatInfo{Start: "6001", State: 'Z'},
		cmdline:   []string{"agy"},
		fdTargets: []string{filepath.Join(presenceDir, testSessB+".lock")},
	})

	// 3. Codex: 僵尸进程与短命令应被忽略
	rig.proc.add(301, &fakeProcEntry{
		stat:    procStatInfo{Start: "7001", State: 'Z'},
		cmdline: []string{"codex", "resume", testSessB},
	})
	rig.proc.add(302, &fakeProcEntry{
		stat:    procStatInfo{Start: "7002", State: 'S'},
		cmdline: []string{"codex", "--version", testSessC},
	})

	live, external := rig.mgr.SessionMarks()
	if live[testSessA] != "101/5001" || !external[testSessA] {
		t.Fatalf("存活 Claude 会话应被识别：live=%v external=%v", live, external)
	}
	if live[testSessB] != "" || live[testSessC] != "" {
		t.Fatalf("僵尸进程、PID 复用与短命令不应被算作存活：live=%v", live)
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

	// Claude: 本包托管（不算外部）
	ownClaudeDir := rig.hostDir("zeta", "c-own")
	rig.host.hosts[ownClaudeDir] = HostedProcess{Dir: ownClaudeDir, Package: "zeta", PID: 110, Harness: sessionproto.HarnessClaude, Session: testSessA}
	rig.proc.add(110, &fakeProcEntry{
		cmdline: []string{"claude"},
		env:     map[string]string{HostMark: "zeta/c-own"},
	})
	rig.writeClaudeReg(110, `{"pid":110,"sessionId":"`+testSessA+`","status":"idle","entrypoint":"sdk-cli"}`)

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

	// 本包托管 Claude：对本包不算外部占用，但 live 为真
	if occ := rig.mgr.Query(testSessA); occ.Status != nil || !occ.HandsOver {
		t.Fatalf("本包托管 Claude 不应算外部占用：%+v", occ)
	}
	if rig.mgr.SessionOwners()[testSessA] == "" {
		t.Fatal("SessionOwners 漏掉本包托管 Claude")
	}

	// 终端 Agy 与跨包托管 Agy（去重后仅 1 条）
	assertOccupancy(t, "终端 Agy", rig.mgr.Query(testSessB), sessionproto.StatusIdle, true, sessionproto.AppTerminal, sessionproto.HarnessAgy, "work-pc", false)
	assertOccupancy(t, "跨包托管 Agy", rig.mgr.Query(testSessC), sessionproto.StatusBusy, false, "zeta-dev", sessionproto.HarnessAgy, "work-pc", false)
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
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 120, Harness: sessionproto.HarnessClaude, Session: testSessA}
	rig.proc.add(120, &fakeProcEntry{cmdline: []string{"claude"}, env: map[string]string{HostMark: "zeta/k1"}})
	rig.writeClaudeReg(120, `{"pid":120,"sessionId":"`+testSessA+`","status":"idle"}`)

	// 子进程继承了 ZETA_HOST=zeta/k1 但持有另一个会话 testSessB：不能认成该托管目录的进程
	rig.proc.add(121, &fakeProcEntry{cmdline: []string{"claude"}, env: map[string]string{HostMark: "zeta/k1"}})
	rig.writeClaudeReg(121, `{"pid":121,"sessionId":"`+testSessB+`","status":"idle"}`)

	if occ := rig.mgr.Query(testSessB); occ.Status == nil || *occ.Status != sessionproto.StatusIdle {
		t.Fatalf("嵌套子进程应被识别为外部占用：%+v", occ)
	}
	if released, busy := rig.mgr.ReleaseHosted(testSessB); released != 0 || busy || len(rig.host.released) != 0 {
		t.Fatalf("释放嵌套会话不应触碰父托管进程：released=%d busy=%v", released, busy)
	}

	for _, bad := range []string{"zeta", "zeta/", "zeta/..", "other/k", "zeta/a/b"} {
		rig.proc.add(122, &fakeProcEntry{cmdline: []string{"claude"}, env: map[string]string{HostMark: bad}})
		if got, ok := rig.mgr.HostDirOf(122, testSessA); ok {
			t.Fatalf("非法记号 %q 被误认为 %s", bad, got)
		}
	}
}

func TestStatusRankingAndDeviceAttribution(t *testing.T) {
	rig := newTestRig(t, "zeta")

	rig.proc.add(130, &fakeProcEntry{cmdline: []string{"claude"}})
	rig.writeClaudeReg(130, `{"pid":130,"sessionId":"`+testSessA+`","status":"idle","entrypoint":"claude-vscode"}`)

	rig.proc.add(131, &fakeProcEntry{cmdline: []string{"claude"}})
	rig.writeClaudeReg(131, `{"pid":131,"sessionId":"`+testSessA+`","status":"waiting","waitingFor":"approve Bash","entrypoint":"cli"}`)

	if occ := rig.mgr.Query(testSessA); occ.Status == nil || *occ.Status != sessionproto.StatusWaiting ||
		occ.WaitingFor == nil || *occ.WaitingFor != "approve Bash" || !occ.HandsOver {
		t.Fatalf("waiting 应压过 idle：%+v", occ)
	}

	rig.proc.add(132, &fakeProcEntry{
		cmdline: []string{"claude"},
		env:     map[string]string{"SSH_CONNECTION": "2001:db8::4 51234 2001:db8::2 22"},
	})
	rig.writeClaudeReg(132, `{"pid":132,"sessionId":"`+testSessA+`","status":"busy","entrypoint":"cli"}`)

	if occ := rig.mgr.Query(testSessA); occ.Status == nil || *occ.Status != sessionproto.StatusBusy ||
		occ.HandsOver || occ.App != sessionproto.AppTerminal || occ.Device != "work-pc" || occ.Local {
		t.Fatalf("busy 应压过 waiting 并附带设备名：%+v", occ)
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
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta-dev", PID: 133, Harness: sessionproto.HarnessClaude, Session: testSessB}
	rig.proc.add(133, &fakeProcEntry{
		cmdline: []string{"claude"},
		env:     map[string]string{HostMark: "zeta-dev/k-no-client", "SSH_CONNECTION": "192.0.2.4 1 192.0.2.2 22"},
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
		cmdline:  []string{"claude"},
		onSignal: func(sig syscall.Signal) bool { return sig == syscall.SIGINT },
	})
	rig.writeClaudeReg(140, `{"pid":140,"sessionId":"`+testSessA+`","status":"idle","entrypoint":"cli"}`)
	rig.proc.add(141, &fakeProcEntry{cmdline: []string{"claude"}})
	rig.writeClaudeReg(141, `{"pid":141,"sessionId":"`+testSessB+`","status":"idle","entrypoint":"cli"}`)

	if res := rig.mgr.HandOff(testSessA); !res.Handed {
		t.Fatalf("空闲终端交接失败：%+v", res)
	}
	if !slices.Equal(rig.proc.received(140), []syscall.Signal{syscall.SIGINT}) {
		t.Fatalf("空闲终端应仅收到 SIGINT：%v", rig.proc.received(140))
	}
	if len(rig.proc.received(141)) != 0 {
		t.Fatalf("其他会话不应收到信号：%v", rig.proc.received(141))
	}

	rig.proc.add(142, &fakeProcEntry{cmdline: []string{"claude"}})
	rig.writeClaudeReg(142, `{"pid":142,"sessionId":"`+testSessA+`","status":"busy","entrypoint":"cli"}`)
	if res := rig.mgr.HandOff(testSessA); res.Handed || res.Status == nil || *res.Status != sessionproto.StatusBusy {
		t.Fatalf("忙终端不应交接：%+v", res)
	}
	if len(rig.proc.received(142)) != 0 {
		t.Fatalf("忙终端不应收到信号：%v", rig.proc.received(142))
	}
	rig.proc.remove(142)

	// 忽略 SIGINT 的终端返回 stuck，不升级 SIGKILL
	rig.proc.add(143, &fakeProcEntry{
		cmdline:  []string{"claude"},
		onSignal: func(syscall.Signal) bool { return false },
	})
	rig.writeClaudeReg(143, `{"pid":143,"sessionId":"`+testSessA+`","status":"waiting","entrypoint":"cli"}`)
	if res := rig.mgr.HandOff(testSessA); res.Handed || res.Status == nil || *res.Status != sessionproto.StatusStuck {
		t.Fatalf("不退出的终端应返回 stuck：%+v", res)
	}
	if !slices.Equal(rig.proc.received(143), []syscall.Signal{syscall.SIGINT}) {
		t.Fatalf("交接超时不应升级 SIGKILL：%v", rig.proc.received(143))
	}
	rig.proc.remove(143)

	otherDir := rig.hostDir("zeta-dev", "k-rel")
	rig.host.hosts[otherDir] = HostedProcess{Dir: otherDir, Package: "zeta-dev", PID: 144, Harness: sessionproto.HarnessClaude, Session: testSessA}
	rig.host.onRel = func(dir string) error {
		if dir == otherDir {
			rig.proc.remove(144)
		}
		return nil
	}
	rig.proc.add(144, &fakeProcEntry{
		cmdline: []string{"claude"},
		env:     map[string]string{HostMark: "zeta-dev/k-rel"},
	})
	rig.writeClaudeReg(144, `{"pid":144,"sessionId":"`+testSessA+`","status":"idle","entrypoint":"sdk-cli"}`)
	if res := rig.mgr.HandOff(testSessA); !res.Handed || !slices.Contains(rig.host.released, otherDir) {
		t.Fatalf("跨包托管交接失败：%+v released=%v", res, rig.host.released)
	}
}

func TestReleaseHostedSkipsBusyAncestorsAndEscalates(t *testing.T) {
	rig := newTestRig(t, "zeta")
	dir := rig.hostDir("zeta", "k-wait")
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 150, Harness: sessionproto.HarnessClaude, Session: testSessA}
	rig.host.busy[dir] = true
	rig.proc.add(150, &fakeProcEntry{
		cmdline:  []string{"claude"},
		env:      map[string]string{HostMark: "zeta/k-wait"},
		onSignal: func(sig syscall.Signal) bool { return sig == syscall.SIGKILL },
	})
	rig.writeClaudeReg(150, `{"pid":150,"sessionId":"`+testSessA+`","status":"idle"}`)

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
		stat:     procStatInfo{Start: "8160", State: 'S'},
		cmdline:  []string{"claude"},
		onSignal: func(sig syscall.Signal) bool { return sig == syscall.SIGKILL },
	})
	rig.writeClaudeReg(160, `{"pid":160,"sessionId":"`+testSessA+`","procStart":"8160"}`)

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
	rig.host.hosts[ownDir] = HostedProcess{Dir: ownDir, Package: "zeta", PID: 162, Harness: sessionproto.HarnessClaude, Session: testSessA}
	rig.proc.add(162, &fakeProcEntry{
		stat:    procStatInfo{Start: "8162", State: 'S'},
		cmdline: []string{"claude"},
		env:     map[string]string{HostMark: "zeta/k-own"},
	})
	rig.writeClaudeReg(162, `{"pid":162,"sessionId":"`+testSessA+`","procStart":"8162"}`)

	if ended := rig.mgr.EndElsewhere(testSessA); ended != 2 {
		t.Fatalf("应结束 2 个外部进程，实际 %d", ended)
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
	rig.writeClaudeReg(162, `{"pid":162,"sessionId":"`+testSessA+`","procStart":"8162","status":"busy"}`)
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

func TestListOwnersUseHostedCLIAndNativeCodexWriter(t *testing.T) {
	rig := newTestRig(t, "zeta")
	dir := rig.hostDir("zeta", "agy")
	rig.host.hosts[dir] = HostedProcess{Dir: dir, Package: "zeta", PID: 101, Harness: sessionproto.HarnessAgy, Session: testSessA}
	rig.proc.add(101, &fakeProcEntry{cmdline: []string{"zeta-helper", "host-run", "--harness", "agy", "--"}})
	rig.proc.add(102, &fakeProcEntry{cmdline: []string{"agy"}, env: map[string]string{HostMark: "zeta/agy"}, fdTargets: []string{filepath.Join(rig.agyDir, "presence", testSessA+".lock")}})
	rig.proc.add(203, &fakeProcEntry{cmdline: []string{"codex", "resume", "--last"}})
	locks := filepath.Join(rig.home, ".codex", "thread-writer-locks")
	rig.proc.add(204, &fakeProcEntry{cmdline: []string{"codex", "app-server", "--listen", "unix://", "--managed-daemon"}, fdTargets: []string{filepath.Join(locks, testSessB+".lock"), filepath.Join(locks, ".coordination.lock"), filepath.Join(rig.home, "other", testSessC+".lock")}})
	owners, external := rig.mgr.SessionMarks()
	if len(owners) != 2 || owners[testSessA] != "102/1102" || owners[testSessB] != "204/1204" || !external[testSessB] || external[testSessA] {
		t.Fatalf("会话占用 %v，外部 %v", owners, external)
	}
	if got := rig.mgr.SessionOwners(); got[testSessA] != owners[testSessA] || got[testSessB] != owners[testSessB] {
		t.Fatalf("拖动和订阅使用的身份不同：%v", got)
	}
	if got := rig.mgr.OutsideHolders(false); len(got) != 0 {
		t.Fatalf("不能把共享服务当成可结束的会话进程：%v", got)
	}
	rig.proc.remove(204)
	if rig.mgr.SessionOwners()[testSessB] != "" {
		t.Fatal("写锁消失后仍算活跃")
	}
}

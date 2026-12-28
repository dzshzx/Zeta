// Package host 负责启动、附着与管理独立的 Go 托管守护进程（zeta-helper host-run）。
//
// 每个托管会话拥有独立目录 ~/.cache/<ZETA_NAME>/hosts/<key>/，内含：
//   - host.sock：Unix 套接字，按帧收发 attach 续传、消息输入、stop/release 控制、meta 原子更新与实时 snapshot
//   - out.jsonl：CLI 标准输出日志（stream-json，只追加）
//   - err.log：运行中标准错误输出（退出时转存最后 64 KB 到 ~/.cache/<ZETA_NAME>/stderr/，保留最近 20 份）
//   - meta.json：原子替换写入的元信息（字段见 Meta）
package host

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/filelock"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/ready"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	dialTimeout     = 2 * time.Second
	rpcTimeout      = 5 * time.Second
	startReadyLimit = 10 * time.Second
)

// StartOptions 是启动一个托管进程所需的参数。
type StartOptions struct {
	Key     string
	Cwd     string
	Title   string
	Args    []string
	Harness string
	Env     map[string]string
	OnJoin  [][]byte
	// OnJoinFor 在复用既有托管进程时按该进程当前的 Meta 追加控制帧（排在 OnJoin 之后、首条输入之前）。
	OnJoinFor func(Meta) [][]byte
	// Replace：本包已有进程在跑同一会话时按它的快照决定，为真就不复用，等它退出再起新的；nil 总是复用。
	Replace func(Snapshot) bool
	// HeldElsewhere 检查会话是否正被本包之外的进程占着；非空且返回真时 Start 不起进程并直接回报 ReasonHeldElsewhere。
	HeldElsewhere func(harness, session string) bool
}

// ErrLinkClosed 在连接已关闭或断开后仍尝试发送输入时返回。
var ErrLinkClosed = errors.New("host link closed")

// Event 是连接交给调用方的事件：Attached、Line、InputAck 或 Exit。
type Event interface{ event() }

// Attached 表示连接已附着到托管进程，之后开始按序推送 Line。
type Attached struct {
	BusProtocol int
	From        int
	Key         string
	Joined      bool
}

// Line 表示输出日志中的一行 JSON 对象（不含换行）。
type Line struct {
	N    int
	Data []byte
}

// InputAck 表示一条带序号的输入帧已由 host-run 写入子进程标准输入（Err 为空）或写入失败（Err 非空）。
type InputAck struct {
	Seq uint64
	Err string
}

// ExitDisconnected 是连接意外断开（没收到退出帧）时的 Exit.Code：进程可能还活着。
const ExitDisconnected = -1

// Exit 表示连接的最终结局。
type Exit struct {
	Code   int
	Stderr string
	Reason string
}

func (Attached) event() {}
func (Line) event()     {}
func (InputAck) event() {}
func (Exit) event()     {}

// Exit.Reason 的固定取值。
const (
	ReasonReleased      = "released"
	ReasonHeldElsewhere = "held_elsewhere"
)

// Manager 管理指定包（HOME + ZETA_NAME）下的全部托管守护进程与连接。
type Manager struct {
	Home           string
	Name           string
	HelperBin      string
	SkipLoginShell bool
	// HeldElsewhere 检查会话是否正被本包之外的进程占着；返回真时 Start 不起进程并直接回报 ReasonHeldElsewhere。
	HeldElsewhere func(harness, session string) bool
}

// Start 使用默认 Manager 启动或复用托管进程并建立附着连接。
func Start(opts StartOptions) (*Link, error) {
	return (&Manager{HeldElsewhere: opts.HeldElsewhere}).Start(opts)
}

// Attach 使用默认 Manager 连接到已运行的托管进程 key。
func Attach(key string, from int) (*Link, error) {
	return (&Manager{}).Attach(key, from)
}

// Stop 在后台向托管进程 key 发送优雅停止指令，返回在指令发完时关闭的通道。
func Stop(key string) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = (&Manager{}).Stop(key, false)
	}()
	return done
}

func (m *Manager) home() string { return cmp.Or(m.Home, os.Getenv("HOME")) }
func (m *Manager) name() string { return cmp.Or(m.Name, os.Getenv("ZETA_NAME"), "zeta") }

func (m *Manager) helperBin() (string, error) {
	if m.HelperBin != "" {
		return m.HelperBin, nil
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return exe, nil
	}
	if envBin := os.Getenv("ZETA_HELPER_BIN"); envBin != "" {
		return envBin, nil
	}
	return "", locales.Err("errHelperBinNotFound")
}

func (m *Manager) sockPath(key string) string {
	return filepath.Join(HostDir(m.home(), m.name(), key), SockFile)
}

// Start 启动一个新的 host-run 守护进程（或复用本包已在跑同一会话的进程）并建立附着连接。
func (m *Manager) Start(opts StartOptions) (*Link, error) {
	if !validKey(opts.Key) {
		return nil, errors.New("托管标识无效：" + opts.Key)
	}
	if err := checkWorkDir(opts.Cwd); err != nil {
		return nil, err
	}
	if err := bridgeproto.ValidateHarness(opts.Harness); err != nil {
		return nil, err
	}
	harness := opts.Harness
	parsed := parseLaunchArgs(opts.Args)
	heldCheck := opts.HeldElsewhere
	if heldCheck == nil {
		heldCheck = m.HeldElsewhere
	}

	var replacedKey string
	if opts.Replace != nil && parsed.resume != "" {
		if existing, ok := m.FindRunningSession(parsed.resume); ok && opts.Replace(existing) {
			if err := m.Stop(existing.Key, true); err != nil && DirAlive(HostDir(m.home(), m.name(), existing.Key)) {
				return nil, err
			}
			replacedKey = existing.Key
		}
	}

	// 启动和首次附着共享时限，为附着留出一次拨号的时间。
	deadline := time.Now().Add(startReadyLimit)
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		unlock, err := m.lockHosts()
		if err != nil {
			return nil, err
		}

		if parsed.resume != "" {
			if existing, ok := m.findRunningSessionExcept(parsed.resume, replacedKey); ok {
				unlock()
				onJoin := opts.OnJoin
				if opts.OnJoinFor != nil {
					if extra := opts.OnJoinFor(existing.Meta); len(extra) > 0 {
						onJoin = append(slices.Clone(onJoin), extra...)
					}
				}
				joinDeadline := time.Now().Add(dialTimeout)
				if deadline.Before(joinDeadline) {
					joinDeadline = deadline
				}
				link, err := m.attachConfirmed(existing.Key, existing.Lines+1, true, onJoin, joinDeadline)
				if err == nil {
					return link, nil
				}
				if attempt == 0 && time.Now().Before(deadline) && !errors.Is(err, os.ErrDeadlineExceeded) &&
					(errors.Is(err, errAttachRejected) || !DirAlive(HostDir(m.home(), m.name(), existing.Key))) {
					lastErr = err
					replacedKey = existing.Key
					continue
				}
				return nil, err
			}
			if heldCheck != nil && heldCheck(harness, parsed.resume) {
				unlock()
				return immediateExitLink(opts.Key, Exit{Code: 0, Reason: ReasonHeldElsewhere}), nil
			}
		}

		if err := m.spawnDaemon(opts, harness, deadline.Add(-dialTimeout)); err != nil {
			unlock()
			return nil, err
		}
		unlock()
		return m.attach(opts.Key, 1, false, nil, deadline)
	}
	return nil, lastErr
}

// Attach 连接到已运行的托管进程 key，从输出日志第 from 行（从 1 起）开始读取。
func (m *Manager) Attach(key string, from int) (*Link, error) {
	if !validKey(key) {
		return nil, errors.New("托管标识无效：" + key)
	}
	return m.attach(key, from, false, nil, time.Now().Add(dialTimeout))
}

// Snapshot 经 host.sock 获取托管进程 key 的实时状态快照。
func (m *Manager) Snapshot(key string) (Snapshot, error) {
	return SnapshotDir(HostDir(m.home(), m.name(), key))
}

// SnapshotDir 直接连到指定托管目录的 host.sock 获取实时状态快照（跨包查询可用）。
func SnapshotDir(dir string) (Snapshot, error) {
	resp, err := callSockRPC(filepath.Join(dir, SockFile), sockReq{Type: frameSnapshot}, rpcTimeout)
	if err != nil {
		return Snapshot{}, err
	}
	if resp.Snapshot == nil {
		return Snapshot{}, errors.New("未返回快照")
	}
	return *resp.Snapshot, nil
}

// UpdateMeta 经 host.sock 原子更新托管进程 key 的 meta.json。
func (m *Manager) UpdateMeta(key string, patch MetaPatch) (Meta, error) {
	if !validKey(key) {
		return Meta{}, errors.New("托管标识无效：" + key)
	}
	resp, err := callSockRPC(m.sockPath(key), sockReq{Type: frameMeta, Patch: &patch}, rpcTimeout)
	if err != nil {
		return Meta{}, err
	}
	if resp.Meta == nil {
		return Meta{}, errors.New("未返回元信息")
	}
	return *resp.Meta, nil
}

// Stop 请求托管进程 key 优雅退出；wait 为真时等待进程完全退出后返回。
func (m *Manager) Stop(key string, wait bool) error {
	if !validKey(key) {
		return errors.New("托管标识无效：" + key)
	}
	timeout := rpcTimeout
	if wait {
		timeout = readStopGrace() + termGrace + 5*time.Second
	}
	_, err := callSockRPC(m.sockPath(key), sockReq{Type: frameStop, Wait: wait}, timeout)
	return err
}

// Release 标记会话已交回外部并请求托管进程优雅退出；wait 为真时等待进程完全退出后返回。
func (m *Manager) Release(key string, wait bool) error {
	if !validKey(key) {
		return errors.New("托管标识无效：" + key)
	}
	return ReleaseDir(HostDir(m.home(), m.name(), key), wait)
}

// ReleaseDir 直接向指定托管目录的 host.sock 发送 release 指令（跨包交接可用）。
func ReleaseDir(dir string, wait bool) error {
	timeout := rpcTimeout
	if wait {
		timeout = readStopGrace() + termGrace + 5*time.Second
	}
	_, err := callSockRPC(filepath.Join(dir, SockFile), sockReq{Type: frameRelease, Wait: wait}, timeout)
	return err
}

// List 返回本包全部仍在运行的托管进程快照（按目录修改时间新到旧），并顺手清理无有效套接字的残留目录。
func (m *Manager) List() []Snapshot {
	root := HostsDir(m.home(), m.name())
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	type dirItem struct {
		key string
		dir string
		mod time.Time
	}
	var dirs []dirItem
	for _, e := range entries {
		if !e.IsDir() || !validKey(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		fi, err := e.Info()
		if err != nil {
			continue
		}
		dirs = append(dirs, dirItem{key: e.Name(), dir: dir, mod: fi.ModTime()})
	}
	slices.SortFunc(dirs, func(a, b dirItem) int {
		if a.mod.After(b.mod) {
			return -1
		}
		if a.mod.Before(b.mod) {
			return 1
		}
		return cmp.Compare(a.key, b.key)
	})

	var out []Snapshot
	for _, d := range dirs {
		snap, err := m.Snapshot(d.key)
		if err != nil {
			m.removeStaleDir(d.dir)
			continue
		}
		out = append(out, snap)
	}
	return out
}

// FindRunningSession 找正跑着会话 session 的托管进程；Start 用它决定接上哪个。
func (m *Manager) FindRunningSession(session string) (Snapshot, bool) {
	return m.findRunningSessionExcept(session, "")
}

func (m *Manager) findRunningSessionExcept(session, excludeKey string) (Snapshot, bool) {
	for _, snap := range m.List() {
		if excludeKey != "" && snap.Key == excludeKey {
			continue
		}
		if snap.Meta.Session == session {
			return snap, true
		}
	}
	return Snapshot{}, false
}

// DirAlive 判断托管目录 dir 对应的守护进程是否仍在运行。
// 优先探测 host.sock；连接失败时回退校验 meta.json 中的 PID 与 ZETA_HOST 标记，
// 防止升级切换期仍在运行的旧版 v8 托管目录被误删。
func DirAlive(dir string) bool {
	if _, err := SnapshotDir(dir); err == nil {
		return true
	}
	return metaPIDAlive(dir)
}

func metaPIDAlive(dir string) bool {
	meta, err := ReadMeta(dir)
	if err != nil || meta.PID <= 0 {
		return false
	}
	_, state, ok := fsutil.ProcStat(meta.PID)
	if !ok || state == 'Z' || state == 'X' {
		return false
	}
	cleanDir := filepath.Clean(dir)
	mark := filepath.Base(filepath.Dir(filepath.Dir(cleanDir))) + "/" + filepath.Base(cleanDir)
	return procHasMark(meta.PID, mark)
}

func (m *Manager) removeStaleDir(dir string) {
	unlock, err := filelock.TryLock(filepath.Join(HostsDir(m.home(), m.name()), ".lock"))
	if err != nil {
		return
	}
	defer unlock()
	if !DirAlive(dir) {
		_ = os.RemoveAll(dir)
	}
}

func (m *Manager) lockHosts() (func(), error) {
	root := HostsDir(m.home(), m.name())
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return fsutil.LockFile(filepath.Join(root, ".lock"))
}

func (m *Manager) spawnDaemon(opts StartOptions, harness string, deadline time.Time) error {
	bin, err := m.helperBin()
	if err != nil {
		return err
	}
	daemonArgs := []string{
		"host-run",
		"--key", opts.Key,
		"--cwd", opts.Cwd,
		"--title", opts.Title,
		"--harness", harness,
		"--",
	}
	daemonArgs = append(daemonArgs, opts.Args...)

	// 不在这里给它开新会话：登录 shell 读 profile 时用 & 起的后台进程会落进那个会话，停止时被当成托管的后代一起杀掉。
	// host-run 起来后自己开（detachSession），那时 shell 已经 exec 成它，之后拉起的才算它的。
	cmd := m.buildSpawnCmd(bin, daemonArgs, opts.Env, harness, opts.Key)
	_, err = ready.Start(cmd, deadline)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		if cmd.Process != nil {
			killAbortedSession(cmd.Process.Pid)
		}
		return locales.Err("errHostReadyTimeout")
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		reason := exit.ProcessState.String()
		errTail := readStderrTail(filepath.Join(HostDir(m.home(), m.name(), opts.Key), ErrFile), exitStderrMaxBytes)
		if errTail != "" {
			return locales.Err("errHostExitedOutput", "reason", reason, "output", errTail)
		}
		return locales.Err("errHostExited", "reason", reason)
	}
	return err
}

// buildSpawnCmd 构造起 host-run 的命令。ZETA_HOST=<包>/<托管标识> 在这里就放进 host-run 的环境：桥接（agy、codex）跑在
// host-run 进程里，按 /proc/<pid>/environ 认托管目录的一方（occupancy.HostDirOf、accounts/agy 的进程归属）只看得到进程启动时的环境。
func (m *Manager) buildSpawnCmd(bin string, daemonArgs []string, extraEnv map[string]string, harness, key string) *exec.Cmd {
	if m.SkipLoginShell {
		cmd := exec.Command(bin, daemonArgs...)
		cmd.Env = mergeSpawnEnv(os.Environ(), m.home(), m.name(), harness, key, extraEnv)
		return cmd
	}
	args := []string{"-lc", harnessdef.ShellPath + `exec env "$@"`, "zeta-start"}
	for _, k := range slices.Sorted(maps.Keys(extraEnv)) {
		if envName.MatchString(k) {
			args = append(args, k+"="+extraEnv[k])
		}
	}
	args = append(args, "HOME="+m.home(), "ZETA_NAME="+m.name(), "ZETA_HARNESS="+harness, "ZETA_HOST="+m.name()+"/"+key, bin)
	args = append(args, daemonArgs...)
	cmd := exec.Command("bash", args...)
	if m.Home != "" {
		cmd.Env = append(os.Environ(), "HOME="+m.home())
	}
	return cmd
}

func mergeSpawnEnv(base []string, home, name, harness, key string, extra map[string]string) []string {
	out := append([]string(nil), base...)
	for _, k := range slices.Sorted(maps.Keys(extra)) {
		if envName.MatchString(k) {
			out = append(out, k+"="+extra[k])
		}
	}
	out = append(out, "HOME="+home, "ZETA_NAME="+name, "ZETA_HARNESS="+harness, "ZETA_HOST="+name+"/"+key)
	return out
}

func callSockRPC(sockPath string, req sockReq, timeout time.Duration) (sockResp, error) {
	deadline := time.Now().Add(timeout)
	conn, err := dialUnixSocket(sockPath, deadline)
	if err != nil {
		return sockResp{}, err
	}
	defer conn.Close()
	return exchange(conn, req, deadline)
}

func exchange(conn net.Conn, req sockReq, deadline time.Time) (sockResp, error) {
	_ = conn.SetDeadline(deadline)
	if err := writeFrame(conn, req); err != nil {
		return sockResp{}, err
	}
	r := bufio.NewReaderSize(conn, 64<<10)
	raw, err := r.ReadBytes('\n')
	if err != nil {
		return sockResp{}, err
	}
	var resp sockResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return sockResp{}, err
	}
	if resp.Type == frameError {
		return sockResp{}, errors.New(resp.Error)
	}
	return resp, nil
}

// Link 是客户端到 host-run 守护进程的一条附着连接。
type Link struct {
	mgr    *Manager
	conn   net.Conn
	joined bool
	onJoin [][]byte
	events chan Event

	mu       sync.Mutex
	wake     *sync.Cond
	key      string
	seq      uint64
	queue    []sockReq
	attached bool
	closed   bool
	ended    bool

	deliverMu sync.Mutex
	silenced  bool
	done      chan struct{}
	closeOnce sync.Once
}

var errAttachRejected = errors.New("host attach rejected")

func (m *Manager) attachConfirmed(key string, from int, joined bool, onJoin [][]byte, deadline time.Time) (*Link, error) {
	if from < 1 {
		from = 1
	}
	conn, err := dialUnixSocket(m.sockPath(key), deadline)
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := writeFrame(conn, sockReq{Type: frameAttach, From: from}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Time{})

	r := bufio.NewReaderSize(conn, 64<<10)
	raw, err := r.ReadBytes('\n')
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	var resp sockResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if resp.Type != frameAttached {
		_ = conn.Close()
		if resp.Type == frameError {
			return nil, fmt.Errorf("%w: %s", errAttachRejected, resp.Error)
		}
		return nil, fmt.Errorf("%w: unexpected frame %q", errAttachRejected, resp.Type)
	}
	_ = conn.SetReadDeadline(time.Time{})

	actualFrom := resp.From
	if actualFrom < 1 {
		actualFrom = 1
	}
	actualKey := key
	if resp.Key != "" {
		actualKey = resp.Key
	}
	var queue []sockReq
	if joined && len(onJoin) > 0 {
		queue = make([]sockReq, 0, len(onJoin))
		for _, j := range onJoin {
			queue = append(queue, sockReq{Type: frameInput, Data: cloneRaw(j)})
		}
	}
	s := &Link{
		mgr:      m,
		conn:     conn,
		joined:   joined,
		events:   make(chan Event, 1),
		key:      actualKey,
		attached: true,
		queue:    queue,
		done:     make(chan struct{}),
	}
	s.wake = sync.NewCond(&s.mu)
	s.events <- Attached{BusProtocol: resp.BusProtocol, From: actualFrom, Key: actualKey, Joined: joined}
	go s.writeLoop()
	go s.readLoopFrom(r)
	return s, nil
}

func (m *Manager) attach(key string, from int, joined bool, onJoin [][]byte, deadline time.Time) (*Link, error) {
	if from < 1 {
		from = 1
	}
	conn, err := dialUnixSocket(m.sockPath(key), deadline)
	if err != nil {
		return nil, err
	}
	return m.attachConn(conn, key, from, joined, onJoin, deadline)
}

func (m *Manager) attachConn(conn net.Conn, key string, from int, joined bool, onJoin [][]byte, deadline time.Time) (*Link, error) {
	// 附着要等守护进程确认，收到确认后才是没有读期限的长连接。
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := writeFrame(conn, sockReq{Type: frameAttach, From: from}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Time{})
	s := &Link{
		mgr:    m,
		conn:   conn,
		joined: joined,
		onJoin: onJoin,
		events: make(chan Event),
		key:    key,
		done:   make(chan struct{}),
	}
	s.wake = sync.NewCond(&s.mu)
	go s.writeLoop()
	go s.readLoop()
	return s, nil
}

func immediateExitLink(key string, ev Exit) *Link {
	s := &Link{
		events: make(chan Event, 1),
		key:    key,
		ended:  true,
		done:   make(chan struct{}),
	}
	s.wake = sync.NewCond(&s.mu)
	s.events <- ev
	close(s.events)
	return s
}

// Events 返回按到达顺序投递的连接事件通道（Attached、Line、Exit）。
func (s *Link) Events() <-chan Event { return s.events }

// Key 返回当前连接的托管标识。
func (s *Link) Key() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key
}

// Send 排队发送一行 stream-json 消息给托管进程；连接已关闭或断开时返回 ErrLinkClosed。
func (s *Link) Send(line []byte) error {
	if len(line) == 0 {
		return nil
	}
	_, err := s.enqueue(sockReq{Type: frameInput, Data: cloneRaw(line)}, false)
	return err
}

// SendTracked 排队发送一行带确认序号的消息；host-run 写完子进程标准输入后经 Events() 回推 InputAck。
func (s *Link) SendTracked(line []byte) (uint64, error) {
	if len(line) == 0 {
		return 0, nil
	}
	return s.enqueue(sockReq{Type: frameInput, Data: cloneRaw(line)}, true)
}

// UpdateMeta 经当前连接原子更新托管目录的 meta.json。
func (s *Link) UpdateMeta(patch MetaPatch) {
	p := patch
	_, _ = s.enqueue(sockReq{Type: frameMeta, Patch: &p}, false)
}

func (s *Link) enqueue(req sockReq, track bool) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ended {
		return 0, ErrLinkClosed
	}
	if track {
		s.seq++
		req.Seq = s.seq
	}
	s.queue = append(s.queue, req)
	s.wake.Signal()
	return req.Seq, nil
}

// Stop 关闭连接并请求托管进程优雅退出。
func (s *Link) Stop() <-chan struct{} {
	s.Leave()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if s.mgr != nil {
			_ = s.mgr.Stop(s.Key(), false)
		}
	}()
	return done
}

// Leave 断开附着连接但保持托管进程继续在后台运行。已接上时排队中的消息先写完再关闭连接，尚未接上时不再发送。
func (s *Link) Leave() {
	s.mu.Lock()
	s.closed = true
	s.wake.Broadcast()
	s.mu.Unlock()
	s.closeOnce.Do(func() { close(s.done) })
	s.deliverMu.Lock()
	s.silenced = true
	s.deliverMu.Unlock()
}

func (s *Link) deliver(ev Event) bool {
	s.deliverMu.Lock()
	defer s.deliverMu.Unlock()
	if s.silenced {
		return false
	}
	select {
	case s.events <- ev:
		return true
	case <-s.done:
		return false
	}
}

func (s *Link) writeLoop() {
	for {
		req, ok := s.nextOutgoing()
		if !ok {
			if s.conn != nil {
				if uc, ok := s.conn.(*net.UnixConn); ok {
					_ = uc.CloseWrite()
				}
				_ = s.conn.Close()
			}
			return
		}
		if writeFrame(s.conn, req) != nil {
			s.mu.Lock()
			s.ended = true
			s.wake.Broadcast()
			s.mu.Unlock()
			if s.conn != nil {
				_ = s.conn.Close()
			}
			return
		}
	}
}

func (s *Link) nextOutgoing() (sockReq, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		switch {
		case s.ended:
			return sockReq{}, false
		case s.attached && len(s.queue) > 0:
			req := s.queue[0]
			s.queue = s.queue[1:]
			return req, true
		case s.closed:
			return sockReq{}, false
		}
		s.wake.Wait()
	}
}

func (s *Link) readLoop() {
	s.readLoopFrom(bufio.NewReaderSize(s.conn, 64<<10))
}

func (s *Link) readLoopFrom(r *bufio.Reader) {
	defer func() {
		if s.conn != nil {
			_ = s.conn.Close()
		}
		s.mu.Lock()
		s.ended = true
		s.wake.Broadcast()
		s.mu.Unlock()
		close(s.events)
	}()

	var exitEv *Exit
	for {
		raw, err := r.ReadBytes('\n')
		if err != nil {
			break
		}
		var resp sockResp
		if json.Unmarshal(raw, &resp) != nil {
			continue
		}
		switch resp.Type {
		case frameAttached:
			_ = s.conn.SetReadDeadline(time.Time{})
			s.handleAttached(resp)
		case frameLine:
			s.deliver(Line{N: resp.N, Data: resp.Data})
		case frameInputAck:
			s.deliver(InputAck{Seq: resp.Seq, Err: resp.Error})
		case frameExit:
			ev := Exit{Code: resp.Code, Stderr: resp.Stderr, Reason: resp.Reason}
			exitEv = &ev
		}
	}
	if exitEv != nil {
		s.deliver(*exitEv)
	} else {
		s.deliver(Exit{Code: ExitDisconnected})
	}
}

func (s *Link) handleAttached(resp sockResp) {
	from := resp.From
	if from < 1 {
		from = 1
	}
	s.mu.Lock()
	if resp.Key != "" {
		s.key = resp.Key
	}
	if s.joined && len(s.onJoin) > 0 {
		first := make([]sockReq, 0, len(s.onJoin)+len(s.queue))
		for _, j := range s.onJoin {
			first = append(first, sockReq{Type: frameInput, Data: cloneRaw(j)})
		}
		s.queue = append(first, s.queue...)
	}
	s.attached = true
	ev := Attached{BusProtocol: resp.BusProtocol, From: from, Key: s.key, Joined: s.joined}
	s.wake.Broadcast()
	s.mu.Unlock()
	s.deliver(ev)
}

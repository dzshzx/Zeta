package host

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"maps"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	dialTimeout     = 2 * time.Second
	rpcTimeout      = 5 * time.Second
	startReadyLimit = 10 * time.Second
	startPollStep   = 25 * time.Millisecond
)

// Manager 管理本包（HOME + ZETA_NAME）下的全部托管守护进程与连接。
type Manager struct {
	Home           string
	Name           string
	HelperBin      string
	SkipLoginShell bool
	// HeldElsewhere 检查会话是否正被本包之外的进程占着；返回真时 Start 不起进程并直接回报 ReasonHeldElsewhere。
	HeldElsewhere func(harness, session string) bool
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
	return "", errors.New("无法定位 zeta-helper 可执行文件")
}

func (m *Manager) sockPath(key string) string {
	return filepath.Join(HostDir(m.home(), m.name(), key), SockFile)
}

// Start 启动一个新的 host-run 守护进程（或复用本包已在跑同一会话的进程）并建立附着连接。
func (m *Manager) Start(opts StartOptions) (*Session, error) {
	if !validKey(opts.Key) {
		return nil, errors.New("托管标识无效：" + opts.Key)
	}
	if err := checkWorkDir(opts.Cwd); err != nil {
		return nil, fmt.Errorf("进不去工作目录 %s: %w", opts.Cwd, err)
	}
	harness := sessionproto.NormalizeHarness(opts.Harness)
	parsed := parseLaunchArgs(opts.Args, opts.Env["ANTHROPIC_BASE_URL"])

	unlock, err := m.lockHosts()
	if err != nil {
		return nil, err
	}

	if parsed.resume != "" {
		if existing, ok := m.findRunningSession(parsed.resume); ok {
			unlock()
			return m.attach(existing.Key, existing.Lines+1, true, opts.OnJoin)
		}
		if m.HeldElsewhere != nil && m.HeldElsewhere(harness, parsed.resume) {
			unlock()
			return immediateExitSession(opts.Key, Exit{Code: 0, Reason: ReasonHeldElsewhere}), nil
		}
	}

	if err := m.spawnDaemon(opts, harness); err != nil {
		unlock()
		return nil, err
	}
	unlock()
	return m.attach(opts.Key, 1, false, nil)
}

// Attach 连接到已运行的托管进程 key，从输出日志第 from 行（从 1 起）开始读取。
func (m *Manager) Attach(key string, from int) (*Session, error) {
	if !validKey(key) {
		return nil, errors.New("托管标识无效：" + key)
	}
	return m.attach(key, from, false, nil)
}

// Snapshot 经 host.sock 获取托管进程 key 的实时状态快照。
func (m *Manager) Snapshot(key string) (Snapshot, error) {
	resp, err := m.callRPC(key, sockReq{Type: frameSnapshot}, rpcTimeout)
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
	resp, err := m.callRPC(key, sockReq{Type: frameMeta, Patch: &patch}, rpcTimeout)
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
	timeout := rpcTimeout
	if wait {
		timeout = readStopGrace() + termGrace + 5*time.Second
	}
	_, err := m.callRPC(key, sockReq{Type: frameStop, Wait: wait}, timeout)
	return err
}

// Release 标记会话已交回外部并请求托管进程优雅退出；wait 为真时等待进程完全退出后返回。
func (m *Manager) Release(key string, wait bool) error {
	timeout := rpcTimeout
	if wait {
		timeout = readStopGrace() + termGrace + 5*time.Second
	}
	_, err := m.callRPC(key, sockReq{Type: frameRelease, Wait: wait}, timeout)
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

func (m *Manager) findRunningSession(session string) (Snapshot, bool) {
	for _, snap := range m.List() {
		if snap.Meta.Session == session {
			return snap, true
		}
	}
	return Snapshot{}, false
}

func (m *Manager) removeStaleDir(dir string) {
	f, err := os.OpenFile(filepath.Join(HostsDir(m.home(), m.name()), ".lock"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666)
	if err != nil {
		return
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return
	}
	if _, err := m.Snapshot(filepath.Base(dir)); err != nil {
		_ = os.RemoveAll(dir)
	}
}

func (m *Manager) lockHosts() (func(), error) {
	root := HostsDir(m.home(), m.name())
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(root, ".lock"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func (m *Manager) spawnDaemon(opts StartOptions, harness string) error {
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

	cmd := m.buildSpawnCmd(bin, daemonArgs, opts.Env, harness)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}

	exited := make(chan error, 1)
	go func() {
		exited <- cmd.Wait()
	}()

	sock := m.sockPath(opts.Key)
	deadline := time.Now().Add(startReadyLimit)
	for time.Now().Before(deadline) {
		if c, err := net.DialTimeout("unix", sock, 200*time.Millisecond); err == nil {
			_ = c.Close()
			return nil
		}
		select {
		case waitErr := <-exited:
			errTail := readStderrTail(filepath.Join(HostDir(m.home(), m.name(), opts.Key), ErrFile), exitStderrMaxBytes)
			if errTail != "" {
				return fmt.Errorf("托管进程启动失败: %w: %s", waitErr, errTail)
			}
			return fmt.Errorf("托管进程启动失败: %w", waitErr)
		case <-time.After(startPollStep):
		}
	}
	return errors.New("等待托管进程就绪超时")
}

func (m *Manager) buildSpawnCmd(bin string, daemonArgs []string, extraEnv map[string]string, harness string) *exec.Cmd {
	if m.SkipLoginShell {
		cmd := exec.Command(bin, daemonArgs...)
		cmd.Env = mergeSpawnEnv(os.Environ(), m.home(), m.name(), harness, extraEnv)
		return cmd
	}
	args := []string{"-lc", `PATH="$PATH:$HOME/.local/bin"; exec env "$@"`, "zeta-start"}
	for _, k := range slices.Sorted(maps.Keys(extraEnv)) {
		if envName.MatchString(k) {
			args = append(args, k+"="+extraEnv[k])
		}
	}
	args = append(args, "HOME="+m.home(), "ZETA_NAME="+m.name(), "ZETA_HARNESS="+harness, bin)
	args = append(args, daemonArgs...)
	cmd := exec.Command("bash", args...)
	if m.Home != "" {
		cmd.Env = append(os.Environ(), "HOME="+m.home())
	}
	return cmd
}

func mergeSpawnEnv(base []string, home, name, harness string, extra map[string]string) []string {
	out := append([]string(nil), base...)
	out = append(out, "HOME="+home, "ZETA_NAME="+name, "ZETA_HARNESS="+harness)
	for _, k := range slices.Sorted(maps.Keys(extra)) {
		if envName.MatchString(k) {
			out = append(out, k+"="+extra[k])
		}
	}
	return out
}

func (m *Manager) callRPC(key string, req sockReq, timeout time.Duration) (sockResp, error) {
	if !validKey(key) {
		return sockResp{}, errors.New("托管标识无效：" + key)
	}
	conn, err := net.DialTimeout("unix", m.sockPath(key), dialTimeout)
	if err != nil {
		return sockResp{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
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

// Session 是客户端到 host-run 守护进程的一条附着连接。
type Session struct {
	mgr    *Manager
	conn   net.Conn
	joined bool
	onJoin [][]byte
	events chan Event

	mu       sync.Mutex
	wake     *sync.Cond
	key      string
	queue    []sockReq
	attached bool
	closed   bool
	ended    bool

	deliverMu sync.Mutex
	silenced  bool
	done      chan struct{}
	closeOnce sync.Once
}

func (m *Manager) attach(key string, from int, joined bool, onJoin [][]byte) (*Session, error) {
	if from < 1 {
		from = 1
	}
	conn, err := net.DialTimeout("unix", m.sockPath(key), dialTimeout)
	if err != nil {
		return nil, err
	}
	if err := writeFrame(conn, sockReq{Type: frameAttach, From: from}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	s := &Session{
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

func immediateExitSession(key string, ev Exit) *Session {
	s := &Session{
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
func (s *Session) Events() <-chan Event { return s.events }

// Key 返回当前连接的托管标识。
func (s *Session) Key() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key
}

// Send 排队发送一行 stream-json 消息给托管进程。
func (s *Session) Send(line []byte) {
	if len(line) == 0 {
		return
	}
	s.enqueue(sockReq{Type: frameInput, Data: cloneRaw(line)})
}

// UpdateMeta 经当前连接原子更新托管目录的 meta.json。
func (s *Session) UpdateMeta(patch MetaPatch) {
	p := patch
	s.enqueue(sockReq{Type: frameMeta, Patch: &p})
}

func (s *Session) enqueue(req sockReq) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ended {
		return
	}
	s.queue = append(s.queue, req)
	s.wake.Signal()
}

// Stop 关闭连接并请求托管进程优雅退出。
func (s *Session) Stop() <-chan struct{} {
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
func (s *Session) Leave() {
	s.mu.Lock()
	s.closed = true
	s.wake.Broadcast()
	s.mu.Unlock()
	s.closeOnce.Do(func() { close(s.done) })
	s.deliverMu.Lock()
	s.silenced = true
	s.deliverMu.Unlock()
}

func (s *Session) deliver(ev Event) bool {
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

func (s *Session) writeLoop() {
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
			return
		}
	}
}

func (s *Session) nextOutgoing() (sockReq, bool) {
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

func (s *Session) readLoop() {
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
	r := bufio.NewReaderSize(s.conn, 64<<10)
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
			s.handleAttached(resp)
		case frameLine:
			s.deliver(Line{N: resp.N, Data: resp.Data})
		case frameExit:
			ev := Exit{Code: resp.Code, Stderr: resp.Stderr, Reason: resp.Reason}
			exitEv = &ev
		}
	}
	if exitEv != nil {
		s.deliver(*exitEv)
	} else {
		s.deliver(Exit{Code: -1})
	}
}

func (s *Session) handleAttached(resp sockResp) {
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
	ev := Attached{From: from, Key: s.key, Joined: s.joined}
	s.wake.Broadcast()
	s.mu.Unlock()
	s.deliver(ev)
}

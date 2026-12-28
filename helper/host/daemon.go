package host

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/internal/ready"
)

const (
	termGrace         = 5 * time.Second
	detachGrace       = 3 * time.Second
	unopenedIdleLimit = time.Minute
)

func endSessionPayload(harness string) []byte {
	b, err := bridgeproto.EncodeFrame(bridgeproto.Header{
		Harness:   harness,
		Direction: bridgeproto.DirIn,
	}, bridgeproto.ControlRequestBody{
		RequestID: "zeta-end",
		Action:    bridgeproto.ControlEndSession,
	})
	if err != nil {
		return nil
	}
	return b
}

// DaemonConfig 是 host-run 守护进程的启动参数。
type DaemonConfig struct {
	Home     string
	Name     string
	Key      string
	Cwd      string
	Title    string
	Harness  string
	Args     []string
	Bridges  map[string]BridgeFunc
	UserMode string
	AllowAll bool
	Client   Device
}

// ParseDaemonArgs 解析 `zeta-helper host-run` 的命令行参数。
func ParseDaemonArgs(argv []string) (DaemonConfig, error) {
	fs := flag.NewFlagSet("host-run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var cfg DaemonConfig
	var clientJSON string
	fs.StringVar(&cfg.Key, "key", "", "host key")
	fs.StringVar(&cfg.Cwd, "cwd", "", "working directory")
	fs.StringVar(&cfg.Title, "title", "", "initial title")
	fs.StringVar(&cfg.Harness, "harness", "", "harness name")
	fs.StringVar(&cfg.UserMode, "user-mode", "", "initial user mode")
	fs.BoolVar(&cfg.AllowAll, "allow-all", false, "initial allow all")
	fs.StringVar(&clientJSON, "client", "", "initial client json")
	if err := fs.Parse(argv); err != nil {
		return DaemonConfig{}, err
	}
	cfg.Args = fs.Args()
	if !validKey(cfg.Key) {
		return DaemonConfig{}, errors.New("托管标识无效：" + cfg.Key)
	}
	if cfg.Cwd == "" {
		return DaemonConfig{}, errors.New("缺少工作目录")
	}
	if clientJSON != "" {
		_ = json.Unmarshal([]byte(clientJSON), &cfg.Client)
	}
	return cfg, nil
}

// RunDaemon 运行独立的托管守护进程（host-run），负责托管单个 CLI/桥接进程直至退出并清理托管目录。
func RunDaemon(cfg DaemonConfig) int {
	home := cmp.Or(cfg.Home, os.Getenv("HOME"))
	name := cmp.Or(cfg.Name, os.Getenv("ZETA_NAME"), "zeta")
	harness := cmp.Or(cfg.Harness, os.Getenv("ZETA_HARNESS"))
	if err := bridgeproto.ValidateHarness(harness); err != nil {
		fmt.Fprintf(os.Stderr, "zeta: invalid harness: %v\n", err)
		return 97
	}
	if !validKey(cfg.Key) {
		fmt.Fprintln(os.Stderr, "zeta: 托管标识无效")
		return 97
	}
	if err := os.Chdir(cfg.Cwd); err != nil {
		fmt.Fprintf(os.Stderr, "zeta: %v %s: %v\n", ErrNoWorkDir, cfg.Cwd, err)
		return 97
	}

	detachSession()
	notify, err := ready.Take()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 98
	}
	dir := HostDir(home, name, cfg.Key)
	d, err := newDaemon(home, name, dir, harness, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zeta: 启动托管进程失败: %v\n", err)
		return 98
	}
	return d.run(notify)
}

type queuedInput struct {
	line []byte
	ack  func(error)
}

type daemon struct {
	home           string
	name           string
	cacheDir       string
	dir            string
	key            string
	harness        string
	outPath        string
	errPath        string
	outFile        *os.File
	errFile        *os.File
	child          childProc
	ln             net.Listener
	doneCh         chan struct{}
	stdoutDone     chan struct{}
	stopAcceptOnce sync.Once

	mu         sync.Mutex
	cond       *sync.Cond
	meta       Meta
	tracker    *Tracker
	written    int
	attachers  int
	released   bool
	exited     bool
	exitCode   int
	exitStderr string

	metaWriteMu sync.Mutex

	inMu     sync.Mutex
	inCond   *sync.Cond
	inQueue  []queuedInput
	inClosed bool

	stopStarted  bool
	workers      sync.WaitGroup
	conns        map[net.Conn]struct{}
	acceptDone   chan struct{}
	stopGrace    time.Duration
	termGrace    time.Duration
	unopenedIdle time.Duration
	idleStep     time.Duration
}

func newDaemon(home, name, dir, harness string, cfg DaemonConfig) (*daemon, error) {
	if err := bridgeproto.ValidateHarness(harness); err != nil {
		return nil, err
	}
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	outPath := filepath.Join(dir, OutputFile)
	errPath := filepath.Join(dir, ErrFile)
	outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	errFile, err := os.OpenFile(errPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		_ = outFile.Close()
		return nil, err
	}

	parsed := parseLaunchArgs(cfg.Args)
	mark := name + "/" + cfg.Key
	child, err := launchChild(home, name, cfg.Cwd, harness, mark, parsed, cfg.Bridges, errFile)
	if err != nil {
		_ = outFile.Close()
		_ = errFile.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}

	meta := Meta{
		BusProtocol: bridgeproto.ProtocolVersion,
		PID:         child.PID(),
		Harness:     harness,
		Session:     parsed.resume,
		Cwd:         cfg.Cwd,
		Title:       cfg.Title,
		UserMode:    cfg.UserMode,
		AllowAll:    cfg.AllowAll,
		Client:      cfg.Client,
	}
	if err := WriteMeta(dir, meta); err != nil {
		child.Kill()
		_ = outFile.Close()
		_ = errFile.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}

	sockPath := filepath.Join(dir, SockFile)
	ln, err := ListenUnixSocket(sockPath)
	if err != nil {
		child.Kill()
		_ = outFile.Close()
		_ = errFile.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	_ = os.Chmod(sockPath, 0o600)

	d := &daemon{
		home:         home,
		name:         name,
		cacheDir:     cacheRoot(home, name),
		dir:          dir,
		key:          cfg.Key,
		harness:      harness,
		outPath:      outPath,
		errPath:      errPath,
		outFile:      outFile,
		errFile:      errFile,
		child:        child,
		ln:           ln,
		doneCh:       make(chan struct{}),
		stdoutDone:   make(chan struct{}),
		meta:         meta,
		tracker:      NewTracker(parsed.resume),
		stopGrace:    readStopGrace(),
		termGrace:    termGrace,
		unopenedIdle: unopenedIdleLimit,
		idleStep:     readIdleStep(),
	}
	d.cond = sync.NewCond(&d.mu)
	d.inCond = sync.NewCond(&d.inMu)
	return d, nil
}

func launchChild(home, name, cwd, harness, mark string, parsed parsedLaunchArgs, bridges map[string]BridgeFunc, errLog io.Writer) (childProc, error) {
	lang := resolveHostLang(os.Getenv("ZETA_LANG"), "/etc/default/locale", nil)
	if fn := bridges[harness]; fn != nil {
		_ = os.Setenv("ZETA_HOST", mark)
		_ = os.Setenv("LANG", lang)
		return startBridgeChild(fn, parsed.args, errLog, mark), nil
	}
	bin := harness
	args := parsed.args
	env := buildChildEnv(os.Environ(), home, name, filepath.Base(mark), lang)
	return startExecChild(bin, args, cwd, env, errLog, mark)
}

func (d *daemon) run(notify func()) int {
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigCh)
	d.workers.Go(func() {
		select {
		case <-sigCh:
			d.requestStop(false)
		case <-d.doneCh:
		}
	})

	d.workers.Go(d.stdinLoop)
	d.workers.Go(d.stdoutLoop)
	d.workers.Go(d.idleLoop)
	d.startAccepting()
	notify()

	<-d.stdoutDone
	code := d.child.Wait()
	signalHosted(d.name+"/"+d.key, nil, syscall.SIGKILL)
	d.closeInput()
	_ = d.errFile.Close()
	_ = archiveStderr(d.cacheDir, d.key, d.harness, code, d.errPath, time.Now())
	stderrTail := readStderrTail(d.errPath, exitStderrMaxBytes)

	d.mu.Lock()
	d.exited = true
	d.exitCode = code
	d.exitStderr = stderrTail
	d.mu.Unlock()

	d.stopAccepting()

	d.mu.Lock()
	close(d.doneCh)
	d.cond.Broadcast()
	d.mu.Unlock()

	d.shutdown(detachGrace)
	_ = d.outFile.Close()
	_ = os.RemoveAll(d.dir)
	return 0
}

func (d *daemon) startAccepting() {
	d.acceptDone = make(chan struct{})
	d.conns = make(map[net.Conn]struct{})
	go func() { defer close(d.acceptDone); d.acceptLoop() }()
}

func (d *daemon) stopAccepting() {
	d.stopAcceptOnce.Do(func() {
		if d.ln != nil {
			_ = d.ln.Close()
		}
		if d.acceptDone != nil {
			<-d.acceptDone
		}
	})
}

// 先等 Accept 返回的最后一条连接登记完。给尾帧和停止回执留出时间，
// 到期用连接期限打断读写，等所有处理协程退出后才允许删除托管目录。
func (d *daemon) shutdown(grace time.Duration) {
	d.stopAccepting()
	deadline := time.Now().Add(grace)
	d.mu.Lock()
	for conn := range d.conns {
		_ = conn.SetDeadline(deadline)
	}
	d.mu.Unlock()
	d.workers.Wait()
}

func (d *daemon) enqueueInput(line []byte, priority bool, ack func(error)) {
	if len(line) == 0 {
		if ack != nil {
			ack(nil)
		}
		return
	}
	buf := withNewline(line)
	d.inMu.Lock()
	if d.inClosed {
		d.inMu.Unlock()
		if ack != nil {
			ack(errors.New("child input closed"))
		}
		return
	}
	item := queuedInput{line: buf, ack: ack}
	if priority {
		d.inQueue = append([]queuedInput{item}, d.inQueue...)
	} else {
		d.inQueue = append(d.inQueue, item)
	}
	d.inCond.Signal()
	d.inMu.Unlock()
}

func (d *daemon) closeInput() {
	d.inMu.Lock()
	d.inClosed = true
	d.inCond.Broadcast()
	d.inMu.Unlock()
}

func (d *daemon) stdinLoop() {
	stdin := d.child.Stdin()
	defer stdin.Close()
	for {
		d.inMu.Lock()
		for len(d.inQueue) == 0 && !d.inClosed {
			d.inCond.Wait()
		}
		if len(d.inQueue) == 0 && d.inClosed {
			d.inMu.Unlock()
			return
		}
		item := d.inQueue[0]
		d.inQueue[0] = queuedInput{}
		d.inQueue = d.inQueue[1:]
		if len(d.inQueue) == 0 {
			d.inQueue = d.inQueue[:0]
		}
		d.inMu.Unlock()
		if _, err := stdin.Write(item.line); err != nil {
			if item.ack != nil {
				item.ack(err)
			}
			d.inMu.Lock()
			d.inClosed = true
			rest := d.inQueue
			d.inQueue = nil
			d.inCond.Broadcast()
			d.inMu.Unlock()
			for _, q := range rest {
				if q.ack != nil {
					q.ack(err)
				}
			}
			return
		}
		if item.ack != nil {
			item.ack(nil)
		}
	}
}

func (d *daemon) stdoutLoop() {
	defer close(d.stdoutDone)
	r := bufio.NewReaderSize(d.child.Stdout(), 64<<10)
	for {
		raw, err := r.ReadBytes('\n')
		if len(raw) > 0 && raw[len(raw)-1] == '\n' {
			if _, werr := d.outFile.Write(raw); werr == nil {
				line := raw[:len(raw)-1]
				d.mu.Lock()
				sessionChanged := d.tracker.Observe(line)
				d.written++
				if sessionChanged {
					d.meta.Session = d.tracker.Session()
				}
				d.cond.Broadcast()
				d.mu.Unlock()
				if sessionChanged {
					_, _ = d.persistMeta()
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (d *daemon) idleLoop() {
	ticker := time.NewTicker(d.idleStep)
	defer ticker.Stop()
	idleTicks := 0
	for {
		select {
		case <-d.doneCh:
			return
		case <-ticker.C:
			d.mu.Lock()
			busy := d.attachers > 0 || d.tracker.Active()
			unopenedDone := d.tracker.Session() == "" && d.written > 0
			d.mu.Unlock()
			if busy {
				idleTicks = 0
				continue
			}
			idleTicks++
			limit := ReadIdleLimit(d.home, d.name)
			if limit > 0 && (idleTicks >= limit || (unopenedDone && time.Duration(idleTicks)*d.idleStep >= d.unopenedIdle)) {
				d.requestStop(false)
				return
			}
		}
	}
}

func (d *daemon) requestStop(released bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if released {
		d.released = true
	}
	if d.exited {
		return
	}
	if !d.stopStarted {
		d.stopStarted = true
		d.workers.Go(d.runStopSequence)
	}
}

func (d *daemon) runStopSequence() {
	if frame := endSessionPayload(d.harness); len(frame) > 0 {
		d.enqueueInput(frame, true, nil)
	}
	select {
	case <-d.doneCh:
		return
	case <-time.After(d.stopGrace):
	}
	d.child.Terminate()
	select {
	case <-d.doneCh:
		return
	case <-time.After(d.termGrace):
	}
	d.child.Kill()
}

func (d *daemon) acceptLoop() {
	for {
		conn, err := d.ln.Accept()
		if err != nil {
			return
		}
		d.mu.Lock()
		d.conns[conn] = struct{}{}
		d.mu.Unlock()
		d.workers.Go(func() {
			d.handleConn(conn)
			d.mu.Lock()
			delete(d.conns, conn)
			d.mu.Unlock()
		})
	}
}

func (d *daemon) handleConn(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReaderSize(conn, 64<<10)
	raw, err := r.ReadBytes('\n')
	if err != nil {
		return
	}
	var req sockReq
	if err := json.Unmarshal(raw, &req); err != nil {
		_ = writeFrame(conn, sockResp{Type: frameError, Error: "invalid request"})
		return
	}
	switch req.Type {
	case frameSnapshot:
		d.handleSnapshot(conn)
	case frameMeta:
		d.handleMeta(conn, req.Patch)
	case frameStop:
		d.handleStopReq(conn, false, req.Wait)
	case frameRelease:
		d.handleStopReq(conn, true, req.Wait)
	case frameAttach:
		d.handleAttach(conn, r, req.From)
	default:
		_ = writeFrame(conn, sockResp{Type: frameError, Error: "unknown type"})
	}
}

func (d *daemon) handleSnapshot(conn net.Conn) {
	d.mu.Lock()
	if d.exited {
		d.mu.Unlock()
		_ = writeFrame(conn, sockResp{Type: frameError, Error: "exited"})
		return
	}
	snap := d.tracker.Snapshot(d.key, d.meta, d.attachers)
	d.mu.Unlock()
	_ = writeFrame(conn, sockResp{Type: frameSnapshot, Snapshot: &snap})
}

func (d *daemon) handleMeta(conn net.Conn, patch *MetaPatch) {
	meta, err := d.applyMetaPatch(patch)
	if err != nil {
		_ = writeFrame(conn, sockResp{Type: frameError, Error: err.Error()})
		return
	}
	_ = writeFrame(conn, sockResp{Type: frameOK, Meta: &meta})
}

func (d *daemon) applyMetaPatch(patch *MetaPatch) (Meta, error) {
	if patch != nil {
		d.mu.Lock()
		d.meta.Apply(*patch)
		d.mu.Unlock()
	}
	return d.persistMeta()
}

// persistMeta 在独立写盘锁下串行读取最新 Meta 并原子写入文件，避免并发写入时旧快照覆盖新补丁。
func (d *daemon) persistMeta() (Meta, error) {
	d.metaWriteMu.Lock()
	defer d.metaWriteMu.Unlock()
	d.mu.Lock()
	d.meta.Session = d.tracker.Session()
	metaCopy := d.meta
	d.mu.Unlock()
	if err := WriteMeta(d.dir, metaCopy); err != nil {
		return Meta{}, err
	}
	return metaCopy, nil
}

func (d *daemon) handleStopReq(conn net.Conn, released, wait bool) {
	d.requestStop(released)
	if wait {
		<-d.doneCh
	}
	_ = writeFrame(conn, sockResp{Type: frameOK})
}

func (d *daemon) handleAttach(conn net.Conn, r *bufio.Reader, from int) {
	if from < 1 {
		from = 1
	}
	d.mu.Lock()
	if d.exited {
		d.mu.Unlock()
		_ = writeFrame(conn, sockResp{Type: frameError, Error: "exited"})
		return
	}
	d.attachers++
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.attachers--
		d.mu.Unlock()
	}()

	var writeMu sync.Mutex
	send := func(resp sockResp) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return writeFrame(conn, resp)
	}
	if err := send(sockResp{Type: frameAttached, BusProtocol: bridgeproto.ProtocolVersion, From: from, Key: d.key}); err != nil {
		return
	}

	clientGone := make(chan struct{})
	ackCh := make(chan sockResp, 64)
	ackDone := make(chan struct{})
	go func() {
		defer close(ackDone)
		for {
			select {
			case <-clientGone:
				return
			case resp := <-ackCh:
				if send(resp) != nil {
					return
				}
			}
		}
	}()

	go d.readAttachInput(r, clientGone, ackCh)

	d.streamOutput(from, clientGone, send)
	_ = conn.Close()
	<-clientGone
	<-ackDone
}

func (d *daemon) readAttachInput(r *bufio.Reader, clientGone chan struct{}, ackCh chan<- sockResp) {
	defer func() {
		close(clientGone)
		d.mu.Lock()
		d.cond.Broadcast()
		d.mu.Unlock()
	}()
	for {
		raw, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req sockReq
		if json.Unmarshal(raw, &req) != nil {
			continue
		}
		switch req.Type {
		case frameInput:
			var ack func(error)
			if req.Seq > 0 {
				seq := req.Seq
				ack = func(werr error) {
					var msg string
					if werr != nil {
						msg = werr.Error()
					}
					select {
					case <-clientGone:
						return
					default:
					}
					select {
					case <-clientGone:
					case ackCh <- sockResp{Type: frameInputAck, Seq: seq, Error: msg}:
					default:
						// 慢客户端缓冲满时绝不阻塞 stdinLoop，客户端将按超时走待核实态
					}
				}
			}
			d.enqueueInput(req.Data, false, ack)
		case frameMeta:
			_, _ = d.applyMetaPatch(req.Patch)
		case frameStop:
			d.requestStop(false)
		case frameRelease:
			d.requestStop(true)
		}
	}
}

func (d *daemon) streamOutput(from int, clientGone <-chan struct{}, send func(sockResp) error) {
	f, err := os.Open(d.outPath)
	if err != nil {
		return
	}
	defer f.Close()

	br := bufio.NewReaderSize(f, 64<<10)
	cur := 0
	seen := 0 // 上一次唤醒时观察到的 d.written，防止文件短读时无等待空转
	for {
		total, exited, code, reason, stderr := d.waitForLine(seen, clientGone)
		if isClosed(clientGone) {
			return
		}
		seen = total
		eof := false
		for cur < total {
			line, err := br.ReadBytes('\n')
			if err != nil {
				eof = true
				break
			}
			cur++
			if cur < from {
				continue
			}
			trimmed := line[:len(line)-1]
			if isJSONObject(trimmed) {
				if send(sockResp{Type: frameLine, N: cur, Data: json.RawMessage(trimmed)}) != nil {
					return
				}
			}
		}
		if exited && (cur >= total || eof) {
			_ = send(sockResp{Type: frameExit, Code: code, Reason: reason, Stderr: stderr})
			return
		}
	}
}

func (d *daemon) waitForLine(seen int, clientGone <-chan struct{}) (total int, exited bool, code int, reason, stderr string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for d.written <= seen && !d.exited && !isClosed(clientGone) {
		d.cond.Wait()
	}
	if d.released {
		reason = ReasonReleased
	}
	return d.written, d.exited, d.exitCode, reason, d.exitStderr
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func isJSONObject(line []byte) bool {
	if len(line) == 0 || line[0] != '{' {
		return false
	}
	var head struct{}
	return json.Unmarshal(line, &head) == nil
}

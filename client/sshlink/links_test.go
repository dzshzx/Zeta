package sshlink

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshtest"
)

// device 是测试服务器和一台记好指纹、直连它的设备。
func device(t *testing.T) (*sshtest.Server, KeyAuth, Host) {
	t.Helper()
	key := sshtest.NewKey(t)
	server := sshtest.Start(t, t.TempDir(), key.PublicKey())
	h := Host{ID: "r-1", Target: "zeta@127.0.0.1:" + strconv.Itoa(server.Port), Home: server.Home, DefaultCwd: server.Home,
		Via: ViaDirect, HostKey: EncodeHostKey(server.HostKey.PublicKey())}
	return server, KeyAuth{Signer: key}, h
}

func run(t *testing.T, links *Links, h Host, command string) Result {
	t.Helper()
	p, err := links.Start(h, command)
	if err != nil {
		t.Fatal(err)
	}
	return p.Capture(nil, 10*time.Second)
}

func TestCommandsShareOneConnection(t *testing.T) {
	server, auth, h := device(t)
	links := NewLinks(auth, time.Minute)
	if r := run(t, links, h, "echo $HOME; echo err >&2; exit 3"); r.Code != 3 || r.Stdout != server.Home+"\n" || r.Stderr != "err\n" {
		t.Errorf("result %+v", r)
	}
	p, err := links.Start(h, "cat")
	if err != nil {
		t.Fatal(err)
	}
	if r := p.Capture([]byte("from stdin"), 10*time.Second); r.Stdout != "from stdin" || r.Code != 0 {
		t.Errorf("stdin %+v", r)
	}
	if server.Dialed() != 1 {
		t.Errorf("dialed %d times", server.Dialed())
	}
}

func TestIdleConnectionCloses(t *testing.T) {
	server, auth, h := device(t)
	links := NewLinks(auth, 100*time.Millisecond)
	run(t, links, h, "true")
	waitFor(t, func() bool { return server.Open() == 0 })
	// 下一个命令重新连
	if r := run(t, links, h, "echo again"); r.Stdout != "again\n" || server.Dialed() != 2 {
		t.Errorf("result %+v, dialed %d", r, server.Dialed())
	}
}

// manualIdle 让闲置断开的时限由测试到点：fire 调到现在为止定下的全部（停掉的也调，像时限刚好和开通道撞在一起）。
type manualIdle struct {
	mu    sync.Mutex
	funcs []func()
	armed chan struct{}
}

func newManualIdle(links *Links) *manualIdle {
	m := &manualIdle{armed: make(chan struct{}, 1)}
	links.afterIdle = func(_ time.Duration, f func()) idleTimer {
		m.mu.Lock()
		m.funcs = append(m.funcs, f)
		m.mu.Unlock()
		select {
		case m.armed <- struct{}{}:
		default:
		}
		return noStop{}
	}
	return m
}

// waitArmed 等到又定下了时限（上次 fire 以后）。
func (m *manualIdle) waitArmed() {
	for {
		m.mu.Lock()
		n := len(m.funcs)
		m.mu.Unlock()
		if n > 0 {
			return
		}
		<-m.armed
	}
}

// noStop 停不掉：到不到点由 manualIdle.fire 定。
type noStop struct{}

func (noStop) Stop() bool { return false }

func (m *manualIdle) fire() {
	m.mu.Lock()
	funcs := m.funcs
	m.funcs = nil
	m.mu.Unlock()
	for _, f := range funcs {
		f()
	}
}

func TestBusyConnectionStaysOpen(t *testing.T) {
	server, auth, h := device(t)
	links := NewLinks(auth, time.Hour)
	idle := newManualIdle(links)
	p, err := links.Start(h, "cat")
	if err != nil {
		t.Fatal(err)
	}
	// 连上时定的时限到点：命令还开着，连接不断，cat 照样答
	idle.fire()
	if _, err := io.WriteString(p.Stdin, "ping\n"); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(p.Stdout, buf); err != nil || string(buf) != "ping\n" {
		t.Fatalf("closed while a command was running: %q %v", buf, err)
	}
	if server.Dialed() != 1 || server.Open() != 1 {
		t.Fatalf("dialed %d, open %d", server.Dialed(), server.Open())
	}
	// 命令结束以后再定一次时限，到点断开
	p.Close()
	idle.waitArmed()
	idle.fire()
	waitFor(t, func() bool { return server.Open() == 0 })
}

func TestDroppedConnectionEndsCommandsAndReconnects(t *testing.T) {
	server, auth, h := device(t)
	links := NewLinks(auth, time.Minute)
	p, err := links.Start(h, "cat")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, p.Stdout) }()
	go func() { _, _ = io.Copy(io.Discard, p.Stderr) }()
	server.DropAll()
	if code := p.Wait(); code != ConnectionFailed {
		t.Errorf("exit %d", code)
	}
	if r := run(t, links, h, "echo back"); r.Stdout != "back\n" || server.Dialed() != 2 {
		t.Errorf("result %+v, dialed %d", r, server.Dialed())
	}
}

func TestChangedHostKeyIsRefused(t *testing.T) {
	_, auth, h := device(t)
	other, _, _ := device(t)
	h.HostKey = EncodeHostKey(other.HostKey.PublicKey())
	links := NewLinks(auth, time.Minute)
	var changed *HostKeyChangedError
	if _, err := links.Start(h, "true"); !errors.As(err, &changed) || len(changed.Seen) == 0 {
		t.Errorf("start: %v", err)
	}
	// 重新检查时看得到对方现在的公钥，等用户决定认不认
	_, _, _, err := links.ProbeWithKey(h.Target, "", h.HostKey, "true", 10*time.Second)
	changed = nil
	if !errors.As(err, &changed) || len(changed.Seen) == 0 {
		t.Errorf("probe: %v", err)
	}
}

func TestProbeTrustsAnyKeyAndReportsIt(t *testing.T) {
	server, auth, h := device(t)
	seen, _, r, err := NewLinks(auth, time.Minute).ProbeWithKey(h.Target, "", "", "echo hi", 10*time.Second)
	if err != nil || r.Stdout != "hi\n" || seen != EncodeHostKey(server.HostKey.PublicKey()) {
		t.Errorf("probe %v %+v", err, r)
	}
}

func TestProbeTimesOut(t *testing.T) {
	_, auth, h := device(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	_, _, r, err := NewLinks(auth, time.Minute).ProbeWithKey(h.Target, "", "", "echo $$ > "+Quote(pidFile)+"; exec sleep 30", 200*time.Millisecond)
	if err != nil || !r.TimedOut {
		t.Errorf("probe %v %+v", err, r)
	}
	sshtest.WaitGone(t, pidFile)
}

func TestConnectionProblemsAreDescribed(t *testing.T) {
	_, auth, h := device(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	h.Target = "zeta@127.0.0.1:" + strconv.Itoa(port)
	var sshErr *Error
	if _, err := NewLinks(auth, time.Minute).Start(h, "true"); !errors.As(err, &sshErr) || sshErr.Code != CodeRefused {
		t.Errorf("refused: %v", err)
	}
	stranger := KeyAuth{Signer: sshtest.NewKey(t)}
	_, _, h2 := device(t)
	sshErr = nil
	if _, err := NewLinks(stranger, time.Minute).Start(h2, "true"); !errors.As(err, &sshErr) || sshErr.Code != CodeGivenKeyRejected {
		t.Errorf("rejected: %v", err)
	}
	h2.Via = ViaDebian
	sshErr = nil
	if _, err := NewLinks(auth, time.Minute).Start(h2, "true"); !errors.As(err, &sshErr) || sshErr.Code != CodeViaDebianOnly {
		t.Errorf("debian: %v", err)
	}
}

func TestRetainDropsRemovedHosts(t *testing.T) {
	server, auth, h := device(t)
	links := NewLinks(auth, time.Minute)
	run(t, links, h, "true")
	links.Retain([]string{"r-other"})
	waitFor(t, func() bool { return server.Open() == 0 })
}

func TestRunSafeAndGo(t *testing.T) {
	w := &notifyWriter{ch: make(chan struct{}, 8)}
	prevOut := log.Writer()
	log.SetOutput(w)
	t.Cleanup(func() { log.SetOutput(prevOut) })

	// fn 为 nil 时静默返回，不记 panic 日志
	RunSafe("test.nil", nil)
	if got := w.String(); got != "" {
		t.Fatalf("nil fn logged unexpected output: %q", got)
	}

	// RunSafe 捕获 panic 并记日志
	RunSafe("test.runSafe", func() { panic("sync boom") })
	if got := w.String(); !strings.Contains(got, "zeta: panic in test.runSafe: sync boom") {
		t.Fatalf("unexpected RunSafe log: %q", got)
	}

	// Go 在新 goroutine 捕获 panic 并记日志
	Go("test.go", func() { panic("async boom") })
	deadline := time.After(5 * time.Second)
	for !strings.Contains(w.String(), "zeta: panic in test.go: async boom") {
		select {
		case <-w.ch:
		case <-deadline:
			t.Fatalf("timed out waiting for Go panic log, got: %q", w.String())
		}
	}
}

type notifyWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
	ch  chan struct{}
}

func (w *notifyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.buf.Write(p)
	w.mu.Unlock()
	select {
	case w.ch <- struct{}{}:
	default:
	}
	return n, err
}

func (w *notifyWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// waitFor 等 cond 成立，最多 5 秒。
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

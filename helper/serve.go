package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

// serve：常驻连接。客户端（Zeta 的手机版、桌面版）起一个 zeta-helper serve，经它的标准输入输出说话。
// 协议一行一个 JSON，除 ping 外均原样转发给常驻核心进程 zeta-helper core。

const (
	serveProtocol    = 2
	serveIdle        = 90 * time.Second
	coreWriteTimeout = 30 * time.Second
	handoverWait     = 10 * time.Second
)

type serveRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
}

type serveOut struct {
	mu     sync.Mutex
	w      *bufio.Writer
	broken chan struct{}
	failed bool
}

func newServeOut(w io.Writer) *serveOut {
	return &serveOut{w: bufio.NewWriter(w), broken: make(chan struct{})}
}

func (o *serveOut) send(v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	return o.sendLine(b.Bytes())
}

func (o *serveOut) sendLine(line []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.failed {
		return errServeBroken
	}
	_, err := o.w.Write(line)
	if err == nil {
		err = o.w.Flush()
	}
	if err != nil {
		o.failed = true
		close(o.broken)
	}
	return err
}

var errCoreProtocol = errors.New("主机核心的协议版本不一致，请更新 Zeta")
var errServeBroken = errors.New("client gone")

func (o *serveOut) reply(id json.RawMessage, err error) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	m := fsutil.Obj{"type": "zeta_reply", "id": id, "ok": err == nil}
	if err != nil {
		m["error"] = err.Error()
	}
	_ = o.send(m)
}

type serveSession struct {
	e    *harness.Env
	o    *serveOut
	core *coreLink
}

func cmdServe(e *harness.Env, idle time.Duration, in io.ReadCloser, out io.WriteCloser) error {
	s := &serveSession{e: e, o: newServeOut(out)}
	info := buildInfo()
	link, err := dialCore(e, s.o)
	if errors.Is(err, errCoreProtocol) {
		return s.o.send(fsutil.Obj{"type": "zeta_hello", "protocol": 0, "error": err.Error()})
	}
	s.core = link
	defer s.close(out)
	hostname, _ := os.Hostname()
	hello := fsutil.Obj{"type": "zeta_hello", "protocol": serveProtocol, "build": info.Build, "version": info.Version, "hostname": hostname}
	if err := s.o.send(hello); err != nil {
		return nil
	}
	lines := make(chan []byte)
	stop := make(chan struct{})
	go readRequests(in, lines, stop)
	defer func() {
		close(stop)
		_ = in.Close()
		for range lines {
		}
	}()
	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				return nil
			}
			timer.Reset(idle)
			if !s.handle(line) {
				return nil
			}
		case <-s.coreGone():
			return nil
		case <-timer.C:
			return nil
		case <-s.o.broken:
			return nil
		}
	}
}

func (s *serveSession) close(out io.Closer) {
	// 转发协程可能停在向客户端写数据，关核心连接只能中断另一端的读取。
	_ = out.Close()
	if s.core != nil {
		s.core.close()
	}
}

func (s *serveSession) coreGone() <-chan struct{} {
	if s.core == nil {
		return nil
	}
	return s.core.gone
}

func readRequests(in io.Reader, lines chan<- []byte, stop <-chan struct{}) {
	defer close(lines)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), core.MaxLine)
	for sc.Scan() {
		select {
		case lines <- append([]byte(nil), sc.Bytes()...):
		case <-stop:
			return
		}
	}
}

func (s *serveSession) handle(line []byte) bool {
	var req serveRequest
	if err := json.Unmarshal(line, &req); err != nil {
		s.o.reply(nil, errors.New("not a JSON request"))
		return true
	}
	if req.Method == "ping" {
		s.o.reply(req.ID, nil)
		return true
	}
	if req.Method == "core.client" {
		line = withSSHSource(line, os.Getenv("SSH_CONNECTION"))
	}
	return s.forward(req.ID, line)
}

func withSSHSource(line []byte, ssh string) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(line, &m) != nil || m == nil {
		return line
	}
	delete(m, "ssh")
	if ssh != "" {
		v, _ := json.Marshal(ssh)
		m["ssh"] = v
	}
	out, err := json.Marshal(m)
	if err != nil {
		return line
	}
	return out
}

func (s *serveSession) forward(id json.RawMessage, line []byte) bool {
	if s.core == nil {
		link, err := dialCore(s.e, s.o)
		if err != nil {
			s.o.reply(id, errors.New("core unavailable: "+err.Error()))
			return true
		}
		s.core = link
	}
	return s.core.write(line) == nil
}

type coreLink struct {
	conn net.Conn
	gone chan struct{}
}

func dialCore(e *harness.Env, o *serveOut) (*coreLink, error) {
	exe, err := coreExecutable()
	if err != nil {
		return nil, err
	}
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		return nil, err
	}
	mine := buildInfo().Build
	deadline := time.Now().Add(handoverWait + core.StartWait)
	for range 3 {
		conn, theirs, err := core.ConnectBefore(p, exe, deadline)
		if err != nil {
			return nil, err
		}
		if theirs.Build >= mine {
			if theirs.Protocol != serveProtocol {
				_ = conn.Close()
				return nil, errCoreProtocol
			}
			l := &coreLink{conn: conn, gone: make(chan struct{})}
			go l.relay(o)
			return l, nil
		}
		if err := handOver(conn, p, deadline.Add(-core.StartWait)); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("an older core keeps coming back")
}

func handOver(conn net.Conn, p core.Paths, deadline time.Time) error {
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write([]byte(`{"id":0,"method":"core.handover"}` + "\n")); err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, conn); err != nil {
		return err
	}
	// 断开连接后旧核心还要等待每个客户端收尾，锁释放后才能接班。
	return p.WaitForHandover(deadline)
}

func (l *coreLink) relay(o *serveOut) {
	defer close(l.gone)
	r := bufio.NewReaderSize(l.conn, 64*1024)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		if o.sendLine(line) != nil {
			return
		}
	}
}

func (l *coreLink) write(line []byte) error {
	_ = l.conn.SetWriteDeadline(time.Now().Add(coreWriteTimeout))
	_, err := l.conn.Write(append(line, '\n'))
	return err
}

func (l *coreLink) close() { _ = l.conn.Close(); <-l.gone }

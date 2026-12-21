package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/klauspost/compress/zstd"
)

// serve：常驻连接。客户端（Zeta 的手机版、桌面版）起一个 zeta-helper serve，经它的标准输入输出说话。
// 协议一行一个 JSON，除 ping 外均原样转发给常驻核心进程 zeta-helper core。

const (
	serveProtocol    = core.Protocol
	serveIdle        = 90 * time.Second
	coreWriteTimeout = 30 * time.Second
	handoverWait     = 30 * time.Second
)

type serveRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Conv   string          `json:"conv"`
}

type serveOut struct {
	q  *core.OutboundQueue
	bw *bufio.Writer
	zw *zstd.Encoder

	brokenOnce sync.Once
	broken     chan struct{}
	done       chan struct{}

	mu       sync.Mutex
	failed   bool
	writeErr error
}

func newServeOut(w io.Writer) *serveOut {
	o := &serveOut{
		q: core.NewOutboundQueue(core.OutboundConfig{
			BlockWhenBulkFull: true,
		}),
		bw:     bufio.NewWriterSize(w, 64*1024),
		broken: make(chan struct{}),
		done:   make(chan struct{}),
	}
	go o.writeLoop()
	return o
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
	if len(line) > 0 && line[len(line)-1] != '\n' {
		buf := make([]byte, len(line)+1)
		copy(buf, line)
		buf[len(line)] = '\n'
		line = buf
	}
	o.mu.Lock()
	failed := o.failed
	o.mu.Unlock()
	if failed {
		return errServeBroken
	}
	accepted, _ := o.q.Enqueue(line)
	if !accepted {
		return errServeBroken
	}
	return nil
}

func (o *serveOut) isFailed() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.failed
}

func (o *serveOut) cancelConv(conv string) {
	if conv != "" {
		o.q.CancelConv(conv)
	}
}

// 只在写协程执行。即使客户端不再读取压缩标记，主循环也能处理输入关闭。
func (o *serveOut) enableZstd() error {
	if _, err := o.bw.WriteString(`{"type":"zeta_stream","compress":"zstd"}` + "\n"); err != nil {
		return err
	}
	if err := o.bw.Flush(); err != nil {
		return err
	}
	zw, err := zstd.NewWriter(o.bw,
		zstd.WithEncoderLevel(zstd.SpeedFastest),
		zstd.WithWindowSize(128<<10),
		zstd.WithEncoderConcurrency(1),
	)
	if err != nil {
		return err
	}
	o.zw = zw
	return nil
}

func (o *serveOut) writeLoop() {
	defer close(o.done)
	defer o.finishZstd()
	for {
		item, ok := o.q.Pop()
		if !ok {
			return
		}
		if item.Action != nil {
			if err := item.Action(); err != nil {
				o.markBroken(err)
				return
			}
			continue
		}
		err := o.writeFrame(item.Line)
		if item.IsBulk {
			o.q.FinishBulk(item.Meta.Conv)
		}
		if err != nil {
			o.markBroken(err)
			return
		}
	}
}

func (o *serveOut) writeFrame(line []byte) error {
	if o.zw != nil {
		if _, err := o.zw.Write(line); err != nil {
			return err
		}
		if err := o.zw.Flush(); err != nil {
			return err
		}
		return o.bw.Flush()
	}
	if _, err := o.bw.Write(line); err != nil {
		return err
	}
	return o.bw.Flush()
}

func (o *serveOut) finishZstd() {
	if o.zw == nil {
		return
	}
	if o.isFailed() {
		o.zw.Reset(io.Discard)
		_ = o.zw.Close()
		o.zw = nil
		return
	}
	_ = o.zw.Close()
	_ = o.bw.Flush()
	o.zw = nil
}

func (o *serveOut) markBroken(err error) {
	o.mu.Lock()
	o.failed = true
	if o.writeErr == nil && err != nil {
		o.writeErr = err
	}
	o.mu.Unlock()
	o.brokenOnce.Do(func() { close(o.broken) })
	o.q.Abort()
}

func (o *serveOut) lastErr() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.writeErr
}

func (o *serveOut) drain(timeout time.Duration) {
	o.q.Drain()
	if timeout <= 0 {
		<-o.done
		return
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-o.done:
	case <-o.broken:
	case <-t.C:
	}
}

func (o *serveOut) abort() { o.markBroken(nil) }
func (o *serveOut) wait()  { <-o.done }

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
	o             *serveOut
	core          *coreLink
	zstdRequested bool
}

func cmdServe(e *harness.Env, idle time.Duration, in io.ReadCloser, out io.WriteCloser) error {
	s := &serveSession{o: newServeOut(out)}
	link, err := dialCore(e, s.o)
	if err != nil {
		hello := fsutil.Obj{"type": "zeta_hello", "protocol": 0}
		if errors.Is(err, errCoreProtocol) {
			hello["code"] = core.CodeProtocolMismatch
			hello["error"] = err.Error()
		} else {
			hello["error"] = "无法连接 Zeta 核心：" + err.Error()
		}
		sendErr := s.o.send(hello)
		s.o.drain(time.Second)
		s.o.abort()
		_ = out.Close()
		s.o.wait()
		if sendErr != nil {
			return sendErr
		}
		return s.o.lastErr()
	}
	s.core = link
	return s.run(idle, in, out)
}

func (s *serveSession) run(idle time.Duration, in io.ReadCloser, out io.WriteCloser) error {
	info := buildInfo()
	defer s.close(out)
	hostname, _ := os.Hostname()
	hello := fsutil.Obj{
		"type":     "zeta_hello",
		"protocol": serveProtocol,
		"build":    info.Build,
		"version":  info.Version,
		"hostname": hostname,
		"compress": []string{"zstd"},
	}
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
				s.o.drain(time.Second)
				return nil
			}
			timer.Reset(idle)
			if !s.handle(line) {
				s.o.drain(time.Second)
				return nil
			}
		case <-s.core.gone:
			s.o.drain(time.Second)
			return nil
		case <-timer.C:
			s.o.drain(time.Second)
			return nil
		case <-s.o.broken:
			return nil
		}
	}
}

func (s *serveSession) close(out io.Closer) {
	// 转发协程可能停在向客户端写数据，关输出与中止队列后再关核心连接。
	s.o.abort()
	_ = out.Close()
	s.core.close()
	s.o.wait()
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
	switch req.Method {
	case "ping":
		s.o.reply(req.ID, nil)
		return true
	case "core.client":
		var clientReq struct {
			Compress string `json:"compress"`
		}
		_ = json.Unmarshal(line, &clientReq)
		if clientReq.Compress == "zstd" && !s.zstdRequested {
			if !s.o.q.EnqueueControlAction(s.o.enableZstd) {
				return false
			}
			s.zstdRequested = true
		}
		line = withSSHSource(line, os.Getenv("SSH_CONNECTION"))
	case "conv.open", "conv.fork", "conv.close":
		s.o.q.ObserveRequest(req.ID, req.Method, req.Conv, line)
	}
	return s.core.write(line) == nil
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
	handoverDeadline := deadline.Add(-core.StartWait)
	for range 4 {
		// 另一条 serve 若刚触发旧核心交班，core.sock 已摘除但旧核心仍在排空持锁；
		// 先按交班预算等锁释放或新核心听上，避免 ConnectBefore 按 5s StartWait 提前超时。
		if _, err := os.Lstat(p.Socket); errors.Is(err, os.ErrNotExist) {
			if err := p.WaitForHandover(handoverDeadline); err != nil {
				return nil, err
			}
		}
		conn, theirs, err := core.ConnectBefore(p, exe, deadline)
		if err != nil {
			// Lstat 与 Dial 之间若旧核心刚摘除 core.sock 且仍在持锁排空，ConnectBefore 可能在 StartWait 内超时；
			// 只要仍在交班预算内且核心锁仍被占用，改走交班等锁再重试一次。
			if time.Now().Before(handoverDeadline) && p.HandoverInProgress() {
				if werr := p.WaitForHandover(handoverDeadline); werr != nil {
					return nil, werr
				}
				continue
			}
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
		if err := handOver(conn, p, handoverDeadline); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("an older core keeps coming back")
}

func handOver(conn net.Conn, p core.Paths, deadline time.Time) error {
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write([]byte(`{"id":0,"method":"core.handover"}` + "\n")); err != nil {
		if !isPeerClosed(err) {
			return fmt.Errorf("发送核心交班请求失败：%w", err)
		}
		return p.WaitForHandover(deadline)
	}
	if _, err := io.Copy(io.Discard, conn); err != nil {
		if !isPeerClosed(err) {
			return fmt.Errorf("等待旧核心交班失败：%w", err)
		}
	}
	// 断开连接后旧核心还要等待每个客户端收尾，锁释放后才能接班。
	return p.WaitForHandover(deadline)
}

func isPeerClosed(err error) bool {
	return errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET)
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

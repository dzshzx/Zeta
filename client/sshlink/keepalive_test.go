package sshlink

import (
	"context"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// slowLine 是上行很慢、前面排着发送缓冲的连接：Write 马上返回（内容进缓冲），后台按每秒 rate 字节往外送，
// 像蜂窝网络上内核的发送缓冲里排着几 MB。cut 之后两个方向都不通，像对方没了又没人告诉这一头。
type slowLine struct {
	net.Conn
	rate  int
	queue chan []byte

	mu     sync.Mutex
	dead   chan struct{} // cut 之后关掉
	closed chan struct{} // 这一头 Close 之后关掉
}

func newSlowLine(conn net.Conn, rate int) *slowLine {
	s := &slowLine{Conn: conn, rate: rate, queue: make(chan []byte, 1<<16), dead: make(chan struct{}), closed: make(chan struct{})}
	go s.drain()
	return s
}

func (s *slowLine) drain() {
	const slice = 10 * time.Millisecond
	step := max(s.rate/int(time.Second/slice), 1)
	for {
		var b []byte
		select {
		case <-s.closed:
			return
		case b = <-s.queue:
		}
		for len(b) > 0 {
			n := min(step, len(b))
			select {
			case <-s.dead:
				return
			case <-time.After(slice):
			}
			if _, err := s.Conn.Write(b[:n]); err != nil {
				return
			}
			b = b[n:]
		}
	}
}

func (s *slowLine) Write(p []byte) (int, error) {
	select {
	case <-s.dead:
		return len(p), nil // 不通了：发出去的没人收，这一头不知道
	case s.queue <- append([]byte(nil), p...):
		return len(p), nil
	}
}

// Read：不通之后到的内容不算数，一直等到这一头自己关连接。
func (s *slowLine) Read(p []byte) (int, error) {
	n, err := s.Conn.Read(p)
	select {
	case <-s.dead:
		<-s.closed
		return 0, net.ErrClosed
	default:
		return n, err
	}
}

func (s *slowLine) Close() error {
	s.mu.Lock()
	select {
	case <-s.closed:
	default:
		close(s.closed)
	}
	s.mu.Unlock()
	return s.Conn.Close()
}

func (s *slowLine) cut() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.dead:
	default:
		close(s.dead)
	}
}

// slowLinks 是连到 device 的 Links：连接换成 slowLine，保活的间隔和等回音的时间缩到测试等得起的长短。
func slowLinks(t *testing.T, auth KeyAuth, rate int, pause, wait time.Duration) (*Links, func() *slowLine) {
	t.Helper()
	links := NewLinks(auth, time.Minute)
	links.keepalivePause, links.keepaliveWait = pause, wait
	var mu sync.Mutex
	var line *slowLine
	links.SetDial(func(ctx context.Context, addr string) (net.Conn, error) {
		conn, err := systemDial(ctx, addr)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		line = newSlowLine(conn, rate)
		return line, nil
	})
	t.Cleanup(links.DropAll)
	return links, func() *slowLine {
		mu.Lock()
		defer mu.Unlock()
		return line
	}
}

// 往慢的网络上传大块内容时，保活包的回音排在还没送出去的内容后面，比等回音的时间晚得多才到；这期间对方一直在发窗口更新，
// 连接是好的，不能当成断了（蜂窝网络上装 zeta-helper、传附件传到一半被自己断开）。
func TestKeepaliveToleratesLateReplyWhileBusy(t *testing.T) {
	_, auth, h := device(t)
	// 3 MB 按 1 MB/s 送：保活包排在已经进了发送缓冲的 2 MB（一个通道的窗口）后面，回音约两秒后才到，等动静只等半秒；
	// 对方每收约 100 KB 发一次窗口更新，约十分之一秒一次
	const size = 3 << 20
	links, _ := slowLinks(t, auth, 1<<20, 20*time.Millisecond, 500*time.Millisecond)
	p, err := links.Start(h, "wc -c")
	if err != nil {
		t.Fatal(err)
	}
	r := p.Capture(make([]byte, size), 30*time.Second)
	if r.Code != 0 || strings.TrimSpace(r.Stdout) != strconv.Itoa(size) {
		t.Fatalf("传到一半被断开了：%+v", r)
	}
}

// 对方真没了（什么都收不到）时，保活照样在等回音的时间过后发现，上面的命令以 ConnectionFailed 结束。
func TestKeepaliveDropsSilentConnection(t *testing.T) {
	_, auth, h := device(t)
	links, line := slowLinks(t, auth, 64<<20, 20*time.Millisecond, 200*time.Millisecond)
	p, err := links.Start(h, "echo up; cat")
	if err != nil {
		t.Fatal(err)
	}
	up := make([]byte, 3)
	if _, err := p.Stdout.Read(up); err != nil || string(up) != "up\n" {
		t.Fatalf("没连上：%q %v", up, err)
	}
	line().cut()
	done := make(chan int, 1)
	go func() { done <- p.Wait() }()
	select {
	case code := <-done:
		if code != ConnectionFailed {
			t.Errorf("退出码 %d，要 %d", code, ConnectionFailed)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("对方没了以后保活一直没发现")
	}
}

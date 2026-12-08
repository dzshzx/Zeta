package sshlink

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshtest"
	"golang.org/x/crypto/ssh"
)

// memSSHStub 是进程内 SSH 模拟服务（只经 127.0.0.1 回环建连，不起任何子进程），
// 精确计数公钥认证与命令执行次数，用于验证两步 TOFU 第一步绝不触碰认证或执行。
type memSSHStub struct {
	listener     net.Listener
	hostKey      ssh.Signer
	authorized   [][]byte
	execStdout   string
	authAttempts atomic.Int32
	execCount    atomic.Int32
	dialCount    atomic.Int32

	mu     sync.Mutex
	conns  []net.Conn
	wg     sync.WaitGroup
	closed bool
}

func newMemSSHStub(t *testing.T, execStdout string, authorized ...ssh.PublicKey) *memSSHStub {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &memSSHStub{
		listener:   ln,
		hostKey:    sshtest.NewKey(t),
		execStdout: execStdout,
	}
	for _, pub := range authorized {
		s.authorized = append(s.authorized, pub.Marshal())
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.accept()
	}()
	t.Cleanup(s.close)
	return s
}

func (s *memSSHStub) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns = append(s.conns, conn)
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			s.serve(conn)
		}()
	}
}

func (s *memSSHStub) dial(ctx context.Context, _ string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.dialCount.Add(1)
	var d net.Dialer
	return d.DialContext(ctx, "tcp", s.listener.Addr().String())
}

func (s *memSSHStub) serve(conn net.Conn) {
	defer conn.Close()
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			s.authAttempts.Add(1)
			blob := key.Marshal()
			for _, ok := range s.authorized {
				if bytes.Equal(blob, ok) {
					return nil, nil
				}
			}
			return nil, errors.New("rejected")
		},
	}
	cfg.AddHostKey(s.hostKey)
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for ch := range chans {
		if ch.ChannelType() != "session" {
			_ = ch.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		channel, requests, err := ch.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(channel, requests)
	}
}

func (s *memSSHStub) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" || len(req.Payload) < 4 {
			_ = req.Reply(false, nil)
			continue
		}
		s.execCount.Add(1)
		_ = req.Reply(true, nil)
		_, _ = io.WriteString(ch, s.execStdout)
		status := make([]byte, 4)
		binary.BigEndian.PutUint32(status, 0)
		_, _ = ch.SendRequest("exit-status", false, status)
		return
	}
}

func (s *memSSHStub) close() {
	s.mu.Lock()
	s.closed = true
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	_ = s.listener.Close()
	for _, c := range conns {
		_ = c.Close()
	}
	s.wg.Wait()
}

type targetOnlyResolver struct {
	resolveCalls atomic.Int32
	target       Target
}

func (r *targetOnlyResolver) ResolveTarget(string) (Target, error) {
	return r.target, nil
}

func (r *targetOnlyResolver) Resolve(string, string) (Route, error) {
	r.resolveCalls.Add(1)
	return Route{}, errors.New("Resolve must not be called during FetchHostKey")
}

func (r *targetOnlyResolver) Rejected(Route) error { return errors.New("rejected") }

func TestFetchHostKeyDoesNotAuthenticateOrTouchKeys(t *testing.T) {
	clientKey := sshtest.NewKey(t)
	stub := newMemSSHStub(t, "ok\n", clientKey.PublicKey())

	res := &targetOnlyResolver{target: Target{Host: "stub.local", User: "zeta", Port: 2222}}
	links := NewLinks(res, time.Minute)
	links.SetDial(stub.dial)

	info, err := links.FetchHostKey(context.Background(), "alias-box")
	if err != nil {
		t.Fatalf("FetchHostKey: %v", err)
	}
	wantKey := EncodeHostKey(stub.hostKey.PublicKey())
	_, wantFP, wantAlg := PublicKeyInfo(stub.hostKey.PublicKey())
	if info.HostKey != wantKey || info.Fingerprint != wantFP || info.Algorithm != wantAlg {
		t.Fatalf("HostKeyInfo = %+v, want key=%q fp=%q alg=%q", info, wantKey, wantFP, wantAlg)
	}
	if res.resolveCalls.Load() != 0 {
		t.Fatalf("FetchHostKey called Resolver.Resolve %d times, want 0", res.resolveCalls.Load())
	}
	if stub.authAttempts.Load() != 0 {
		t.Fatalf("FetchHostKey attempted userauth %d times, want 0", stub.authAttempts.Load())
	}
	if stub.execCount.Load() != 0 {
		t.Fatalf("FetchHostKey executed %d commands, want 0", stub.execCount.Load())
	}

	// 已取消的 ctx 立即失败且不拨号。
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	before := stub.dialCount.Load()
	if _, err := links.FetchHostKey(cancelled, "alias-box"); !errors.Is(err, context.Canceled) {
		t.Fatalf("FetchHostKey(canceled) = %v, want context.Canceled", err)
	}
	if stub.dialCount.Load() != before {
		t.Fatalf("cancelled FetchHostKey should not dial")
	}
}

type stubOpenSSHEnv struct {
	stdout string
}

func (e stubOpenSSHEnv) Run(string, ...string) (string, string, error) { return e.stdout, "", nil }
func (stubOpenSSHEnv) IsFile(string) bool                              { return false }
func (stubOpenSSHEnv) ReadFile(string) ([]byte, error)                 { return nil, io.EOF }
func (stubOpenSSHEnv) Glob(string) ([]string, error)                   { return nil, nil }

func TestOpenSSHResolveTargetWithoutKeys(t *testing.T) {
	// 即便没有任何可读私钥，OpenSSH.ResolveTarget 仍可解析配置别名供第一步握手。
	env := stubOpenSSHEnv{
		stdout: "hostname 10.0.0.8\nuser alice\nport 2200\n",
	}
	o := &OpenSSH{Home: "/home/alice", LocalUser: "alice", SSH: "ssh", Env: env}
	target, err := o.ResolveTarget("devbox")
	if err != nil {
		t.Fatalf("ResolveTarget: %v", err)
	}
	if target.User != "alice" || target.Host != "10.0.0.8" || target.Port != 2200 {
		t.Fatalf("target = %+v", target)
	}
}

func TestProbePinnedKeyEnforcesExpectedHostKey(t *testing.T) {
	clientKey := sshtest.NewKey(t)
	otherHostKey := sshtest.NewKey(t)
	stub := newMemSSHStub(t, "hello-pinned\n", clientKey.PublicKey())

	links := NewLinks(KeyAuth{Signer: clientKey}, time.Minute)
	links.SetDial(stub.dial)

	// 1. expected 为空直接拒绝，不拨号、不认证。
	var sshErr *Error
	if _, _, _, err := links.ProbePinnedKey(context.Background(), "zeta@stub", "", "", "echo hi", 5*time.Second); !errors.As(err, &sshErr) || sshErr.Code != CodeMissingHostKey {
		t.Fatalf("empty expected err = %v, want CodeMissingHostKey", err)
	}
	if stub.dialCount.Load() != 0 {
		t.Fatalf("empty expected dialed %d times, want 0", stub.dialCount.Load())
	}

	// 2. expected 格式损坏直接拒绝，不拨号。
	sshErr = nil
	if _, _, _, err := links.ProbePinnedKey(context.Background(), "zeta@stub", "", "not-valid-b64", "echo hi", 5*time.Second); !errors.As(err, &sshErr) || sshErr.Code != CodeCorruptHostKey {
		t.Fatalf("corrupt expected err = %v, want CodeCorruptHostKey", err)
	}
	if stub.dialCount.Load() != 0 {
		t.Fatalf("corrupt expected dialed %d times, want 0", stub.dialCount.Load())
	}

	// 3. expected 与服务端公钥不匹配：返回 HostKeyChangedError 且绝不进入私钥认证。
	var changed *HostKeyChangedError
	_, _, _, err := links.ProbePinnedKey(context.Background(), "zeta@stub", "", EncodeHostKey(otherHostKey.PublicKey()), "echo hi", 5*time.Second)
	if !errors.As(err, &changed) || changed.Seen != EncodeHostKey(stub.hostKey.PublicKey()) {
		t.Fatalf("mismatched expected err = %v", err)
	}
	if stub.authAttempts.Load() != 0 {
		t.Fatalf("mismatched host key should not attempt userauth, got %d", stub.authAttempts.Load())
	}

	// 4. 先 FetchHostKey 再 ProbePinnedKey：端到端两步 TOFU 成功。
	info, err := links.FetchHostKey(context.Background(), "zeta@stub")
	if err != nil {
		t.Fatalf("FetchHostKey: %v", err)
	}
	seen, _, res, err := links.ProbePinnedKey(context.Background(), "zeta@stub", "", info.HostKey, "echo hi", 5*time.Second)
	if err != nil {
		t.Fatalf("ProbePinnedKey: %v", err)
	}
	if seen != info.HostKey || res.Code != 0 || res.Stdout != "hello-pinned\n" {
		t.Fatalf("ProbePinnedKey result: seen=%q res=%+v", seen, res)
	}
	if stub.authAttempts.Load() != 1 || stub.execCount.Load() != 1 {
		t.Fatalf("authAttempts=%d execCount=%d, want 1 and 1", stub.authAttempts.Load(), stub.execCount.Load())
	}
}

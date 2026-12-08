package host

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
	"golang.org/x/crypto/ssh"
)

// memProbeServer 是用于验证 KeyStoreResolver 与两步 TOFU 探测的进程内 SSH 模拟服务（只经 127.0.0.1 回环建连，不起任何子进程）。
type memProbeServer struct {
	listener     net.Listener
	hostKey      ssh.Signer
	authorized   [][]byte
	probeStdout  string
	authAttempts atomic.Int32
	execCount    atomic.Int32

	mu     sync.Mutex
	conns  []net.Conn
	wg     sync.WaitGroup
	closed bool
}

func newMemProbeServer(t *testing.T, probeStdout string, authorized ...ssh.PublicKey) *memProbeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &memProbeServer{
		listener:    ln,
		hostKey:     sshtest.NewKey(t),
		probeStdout: probeStdout,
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

func (s *memProbeServer) accept() {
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

func (s *memProbeServer) dial(ctx context.Context, _ string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", s.listener.Addr().String())
}

func (s *memProbeServer) serve(conn net.Conn) {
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

func (s *memProbeServer) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" || len(req.Payload) < 4 {
			_ = req.Reply(false, nil)
			continue
		}
		s.execCount.Add(1)
		_ = req.Reply(true, nil)
		_, _ = io.WriteString(ch, s.probeStdout)
		status := make([]byte, 4)
		binary.BigEndian.PutUint32(status, 0)
		_, _ = ch.SendRequest("exit-status", false, status)
		return
	}
}

func (s *memProbeServer) close() {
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

// stubKeyStore 记录密钥库读取与 DropKey 调用，以同一接口同时覆盖 iOS 内存库与 Android 回调库两套行为。
type stubKeyStore struct {
	mu          sync.Mutex
	own         ssh.Signer
	ownErr      error
	order       []string
	imported    map[string]ssh.Signer
	dropped     []string
	ownCalls    int
	listCalls   int
	importCalls int
}

func (s *stubKeyStore) OwnSigner() (ssh.Signer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ownCalls++
	if s.ownErr != nil {
		return nil, s.ownErr
	}
	return s.own, nil
}

func (s *stubKeyStore) ImportedSigner(id string) (ssh.Signer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.importCalls++
	signer, ok := s.imported[id]
	if !ok {
		return nil, locales.Err(locales.SshImportedKeyInvalid)
	}
	return signer, nil
}

func (s *stubKeyStore) ImportedIDs() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCalls++
	return slices.Clone(s.order), nil
}

func (s *stubKeyStore) DropKey(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropped = append(s.dropped, id)
	delete(s.imported, id)
	s.order = slices.DeleteFunc(s.order, func(x string) bool { return x == id })
}

func (s *stubKeyStore) totalReads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ownCalls + s.listCalls + s.importCalls
}

type keyStoreProfile struct {
	name             string
	errs             KeyStoreErrors
	wantOwnRejected  func() string
	wantImpRejected  func() string
	wantOwnUnavailFn func(err error) string
}

// 用进程内 SSH 模拟服务一次覆盖 Android 与 iOS 两端共用 KeyStoreResolver 的认证解析、错误文案与两步 TOFU 原语。
func TestKeyStoreResolverAndTwoStepTOFUForAndroidAndIOS(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	profiles := []keyStoreProfile{
		{
			name:             "iOS",
			errs:             KeyStoreErrors{},
			wantOwnRejected:  locales.MobileKeyRejected,
			wantImpRejected:  locales.MobileImportedKeyRejected,
			wantOwnUnavailFn: func(err error) string { return err.Error() },
		},
		{
			name: "Android",
			errs: KeyStoreErrors{
				OwnUnavailable:   func(err error) error { return locales.Wrap(err, locales.AndroidZetaKeyUnavailable) },
				ImportedRejected: func() error { return locales.Err(locales.AndroidImportedKeyRejected) },
				OwnRejected:      func() error { return locales.Err(locales.AndroidZetaKeyRejected) },
			},
			wantOwnRejected:  locales.AndroidZetaKeyRejected,
			wantImpRejected:  locales.AndroidImportedKeyRejected,
			wantOwnUnavailFn: func(err error) string { return locales.AndroidZetaKeyUnavailable(err.Error()) },
		},
	}

	for _, prof := range profiles {
		t.Run(prof.name, func(t *testing.T) {
			runKeyStoreProfileTest(t, prof)
		})
	}
}

func runKeyStoreProfileTest(t *testing.T, prof keyStoreProfile) {
	t.Helper()
	const probeOutput = "zeta_home /home/zeta\nzeta_claude 2.1.330 (Claude Code)\nzeta_system Linux x86_64\nzeta_hostname devbox\n"

	ownKey := sshtest.NewKey(t)
	imp1 := sshtest.NewKey(t)
	imp2 := sshtest.NewKey(t)
	srv := newMemProbeServer(t, probeOutput, imp2.PublicKey())

	store := &stubKeyStore{
		own:      ownKey,
		order:    []string{"k-1", "k-2"},
		imported: map[string]ssh.Signer{"k-1": imp1, "k-2": imp2},
	}
	resolver := &KeyStoreResolver{Store: store, Errors: prof.errs}
	links := sshlink.NewLinks(resolver, time.Minute)
	links.SetDial(srv.dial)
	devices := &Devices{Links: links}

	info := assertTwoStepTOFU(t, devices, srv, store)
	assertKeyStoreErrors(t, devices, resolver, store, info.HostKey, prof)
}

func assertTwoStepTOFU(t *testing.T, devices *Devices, srv *memProbeServer, store *stubKeyStore) sshlink.HostKeyInfo {
	t.Helper()
	// 1. 两步 TOFU 第一步：仅握手取主机公钥与指纹，不触碰 KeyStore、不认证、不执行命令。
	info, err := devices.FetchHostKey(context.Background(), "zeta@mem.local")
	if err != nil {
		t.Fatalf("FetchHostKey: %v", err)
	}
	wantHostKey := sshlink.EncodeHostKey(srv.hostKey.PublicKey())
	if info.HostKey != wantHostKey || info.Fingerprint != sshlink.Fingerprint(wantHostKey) {
		t.Fatalf("HostKeyInfo = %+v, want hostKey=%q", info, wantHostKey)
	}
	if store.totalReads() != 0 {
		t.Fatalf("FetchHostKey read KeyStore %d times, want 0", store.totalReads())
	}
	if srv.authAttempts.Load() != 0 || srv.execCount.Load() != 0 {
		t.Fatalf("FetchHostKey auth=%d exec=%d, want 0/0", srv.authAttempts.Load(), srv.execCount.Load())
	}

	// 2. 两步 TOFU 第二步：拒绝空 expected 与不匹配的主机公钥（不触发私钥认证）。
	if _, err := devices.ProbeVerified(context.Background(), "zeta@mem.local", "", ""); err == nil {
		t.Fatal("ProbeVerified with empty expected must fail")
	}
	otherKey := sshlink.EncodeHostKey(sshtest.NewKey(t).PublicKey())
	var changed *sshlink.HostKeyChangedError
	if _, err := devices.ProbeVerified(context.Background(), "zeta@mem.local", otherKey, ""); !errors.As(err, &changed) || changed.Seen != wantHostKey {
		t.Fatalf("ProbeVerified mismatch = %v, want HostKeyChangedError", err)
	}
	if srv.authAttempts.Load() != 0 {
		t.Fatalf("mismatched ProbeVerified attempted auth %d times", srv.authAttempts.Load())
	}

	// 3. 两步 TOFU 第二步：带已确认 HostKey 自动模式试通 k-2 并返回完整 Found。
	found, err := devices.ProbeVerified(context.Background(), "zeta@mem.local", info.HostKey, "")
	if err != nil {
		t.Fatalf("ProbeVerified: %v", err)
	}
	if found.Home != "/home/zeta" || found.Claude != "2.1.330" || found.Hostname != "devbox" ||
		found.HostKey != wantHostKey || found.MatchedKey != "k-2" {
		t.Fatalf("Found = %+v", found)
	}
	return info
}

func assertKeyStoreErrors(t *testing.T, devices *Devices, resolver *KeyStoreResolver, store *stubKeyStore, hostKey string, prof keyStoreProfile) {
	t.Helper()
	// 4. 指定被拒的导入私钥与自身私钥：按对应平台文案报错。
	if _, err := devices.ProbeVerified(context.Background(), "zeta@mem.local", hostKey, "k-1"); err == nil || err.Error() != prof.wantImpRejected() {
		t.Fatalf("rejected imported err = %v, want %q", err, prof.wantImpRejected())
	}
	if _, err := devices.ProbeVerified(context.Background(), "zeta@mem.local", hostKey, sshlink.KeyZeta); err == nil || err.Error() != prof.wantOwnRejected() {
		t.Fatalf("rejected own err = %v, want %q", err, prof.wantOwnRejected())
	}

	// 5. 指定缺失导入密钥与自身密钥不可用报错。
	store.DropKey("k-1")
	if _, err := resolver.Resolve("zeta@mem.local", "k-1"); err == nil || err.Error() != locales.SshImportedKeyInvalid() {
		t.Fatalf("missing imported key err = %v", err)
	}
	store.ownErr = errors.New("keystore locked")
	if _, err := resolver.Resolve("zeta@mem.local", sshlink.KeyZeta); err == nil || err.Error() != prof.wantOwnUnavailFn(store.ownErr) {
		t.Fatalf("own unavailable err = %v, want %q", err, prof.wantOwnUnavailFn(store.ownErr))
	}

	// 6. 切换英文后，既有 Rejected 错误随语言变化。
	i18n.SetLocaleFunc(func() string { return "en" })
	if got := resolver.Rejected(sshlink.Route{SignerIDs: []string{sshlink.KeyZeta}}).Error(); got != prof.wantOwnRejected() {
		t.Fatalf("en own rejected = %q, want %q", got, prof.wantOwnRejected())
	}
	if got := resolver.Rejected(sshlink.Route{SignerIDs: []string{"k-2"}}).Error(); got != prof.wantImpRejected() {
		t.Fatalf("en imported rejected = %q, want %q", got, prof.wantImpRejected())
	}
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
}

package androidbridge

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/mobile"
	"golang.org/x/crypto/ssh"
)

// 请 Android 应用完成的反向回调方法名。
const (
	callPublicKey   = "public_key"   // 取 Zeta 自身 Keystore 密钥的公钥（SSH 线上格式）
	callSign        = "sign"         // 用 Keystore 私钥对 data 签名
	callResolve     = "resolve"      // 经 Android 系统 DNS 解析域名 host
	callListKeys    = "list_keys"    // 获取已导入密钥编号清单（按优先顺序）
	callImportedKey = "imported_key" // 按编号取导入密钥的明文 PEM（首次使用时取一次并缓存，不写日志）
)

type callMsg struct {
	Type   string `json:"type"`
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Data   []byte `json:"data,omitempty"`
	Host   string `json:"host,omitempty"`
	Key    string `json:"key,omitempty"`
}

type answer struct {
	data  []byte
	addrs []string
	keys  []string
	err   string
}

func (s *server) call(ctx context.Context, msg callMsg) (answer, error) {
	reply := make(chan answer, 1)
	s.mu.Lock()
	s.nextID++
	msg.ID, msg.Type = s.nextID, "call"
	if s.calls == nil {
		s.mu.Unlock()
		return answer{}, locales.Err(locales.AndroidBridgeDisconnected)
	}
	s.calls[msg.ID] = reply
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.calls != nil {
			delete(s.calls, msg.ID)
		}
		s.mu.Unlock()
	}()
	if err := s.send(msg); err != nil {
		return answer{}, err
	}
	timer := time.NewTimer(callWait)
	defer timer.Stop()
	select {
	case a, ok := <-reply:
		if !ok {
			return answer{}, locales.Err(locales.AndroidBridgeDisconnected)
		}
		if a.err != "" {
			return a, errors.New(a.err)
		}
		return a, nil
	case <-timer.C:
		return answer{}, locales.Err(locales.AndroidBridgeNoResponse)
	case <-ctx.Done():
		return answer{}, ctx.Err()
	}
}

func (s *server) answer(r request) {
	s.mu.Lock()
	reply := s.calls[r.ID]
	s.mu.Unlock()
	if reply == nil {
		return
	}
	select {
	case reply <- answer{data: r.Data, addrs: r.Addrs, keys: r.Keys, err: r.Error}:
	default:
	}
}

func (s *server) failCalls() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, reply := range s.calls {
		close(reply)
	}
	s.calls = nil
}

type appSigner struct {
	s   *server
	pub ssh.PublicKey
}

func (k *appSigner) PublicKey() ssh.PublicKey { return k.pub }

func (k *appSigner) Sign(_ io.Reader, data []byte) (*ssh.Signature, error) {
	a, err := k.s.call(context.Background(), callMsg{Method: callSign, Data: data})
	if err != nil {
		return nil, err
	}
	return &ssh.Signature{Format: k.pub.Type(), Blob: a.data}, nil
}

func (s *server) signer() (*appSigner, error) {
	s.mu.Lock()
	key := s.key
	s.mu.Unlock()
	if key != nil {
		return key, nil
	}
	a, err := s.call(context.Background(), callMsg{Method: callPublicKey})
	if err != nil {
		return nil, err
	}
	pub, err := ssh.ParsePublicKey(a.data)
	if err != nil {
		return nil, err
	}
	key = &appSigner{s: s, pub: pub}
	s.mu.Lock()
	s.key = key
	s.mu.Unlock()
	return key, nil
}

func (s *server) importedSigner(keyID string) (ssh.Signer, error) {
	s.mu.Lock()
	if cached := s.imported[keyID]; cached != nil {
		s.mu.Unlock()
		return cached, nil
	}
	s.mu.Unlock()
	a, err := s.call(context.Background(), callMsg{Method: callImportedKey, Key: keyID})
	if err != nil || len(a.data) == 0 {
		return nil, locales.Err(locales.SshImportedKeyInvalid)
	}
	signer, _, err := sshlink.ParseKey(string(a.data), "")
	if err != nil {
		return nil, locales.Err(locales.SshImportedKeyInvalid)
	}
	s.mu.Lock()
	s.imported[keyID] = signer
	s.mu.Unlock()
	return signer, nil
}

func (s *server) hasImportedKey(keyID string) bool {
	if keyID == "" || keyID == sshlink.KeyZeta {
		return true
	}
	list, err := s.call(context.Background(), callMsg{Method: callListKeys})
	if err != nil {
		return false
	}
	return slices.Contains(list.keys, keyID)
}

func (s *server) dropKey(keyID string) {
	if keyID == "" {
		return
	}
	s.mu.Lock()
	delete(s.imported, keyID)
	links := s.links
	s.mu.Unlock()
	if links != nil {
		links.DropKey(keyID)
	}
}

func (s *server) handleDropKey(r request) {
	s.dropKey(r.Key)
	if r.ID != 0 {
		s.sendReply(r.ID, mobile.OKReply{OK: true}, nil)
	}
}

type appAuth struct{ s *server }

func (a appAuth) Resolve(target, key string) (sshlink.Route, error) {
	t, ok := sshlink.ParseTarget(target)
	if !ok {
		return sshlink.Route{}, &sshlink.Error{Code: sshlink.CodeBadDirectTarget}
	}
	if key == sshlink.KeyZeta {
		signer, err := a.s.signer()
		if err != nil {
			return sshlink.Route{}, locales.Wrap(err, locales.AndroidZetaKeyUnavailable)
		}
		return sshlink.Route{
			Target:    t,
			Signers:   []ssh.Signer{signer},
			SignerIDs: []string{sshlink.KeyZeta},
			Keys:      sshlink.KeyZeta,
		}, nil
	}
	if key != "" {
		signer, err := a.s.importedSigner(key)
		if err != nil {
			return sshlink.Route{}, err
		}
		return sshlink.Route{
			Target:    t,
			Signers:   []ssh.Signer{signer},
			SignerIDs: []string{key},
			Keys:      key,
		}, nil
	}
	return a.resolveAuto(t)
}

// storeSigners 取 Android 侧存着的导入密钥（跳过 Zeta 自己的），返回读得出的 id 与签名器，以及读不出的个数。
// list_keys 失败时当作没有导入密钥。
func (s *server) storeSigners() (ids []string, signers []ssh.Signer, invalid int) {
	list, err := s.call(context.Background(), callMsg{Method: callListKeys})
	if err != nil {
		return nil, nil, 0
	}
	for _, id := range list.keys {
		if id == "" || id == sshlink.KeyZeta {
			continue
		}
		signer, err := s.importedSigner(id)
		if err != nil {
			invalid++
			continue
		}
		ids = append(ids, id)
		signers = append(signers, signer)
	}
	return ids, signers, invalid
}

func (a appAuth) resolveAuto(t sshlink.Target) (sshlink.Route, error) {
	ids, signers, invalidCount := a.s.storeSigners()
	own, ownErr := a.s.signer()
	if ownErr == nil {
		signers = append(signers, own)
		ids = append(ids, sshlink.KeyZeta)
	}
	if len(signers) == 0 {
		if invalidCount > 0 {
			return sshlink.Route{}, locales.Err(locales.SshImportedKeyInvalid)
		}
		return sshlink.Route{}, locales.Wrap(ownErr, locales.AndroidZetaKeyUnavailable)
	}
	label := sshlink.KeyZeta
	if len(ids) > 1 || ids[0] != sshlink.KeyZeta {
		label = "auto"
	}
	return sshlink.Route{Target: t, Signers: signers, SignerIDs: ids, Keys: label}, nil
}

func (a appAuth) Rejected(route sshlink.Route) error {
	if len(route.SignerIDs) == 1 && route.SignerIDs[0] != sshlink.KeyZeta {
		return locales.Err(locales.AndroidImportedKeyRejected)
	}
	return locales.Err(locales.AndroidZetaKeyRejected)
}

func (s *server) dial(ctx context.Context, addr string) (net.Conn, error) {
	hostName, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var d net.Dialer
	if net.ParseIP(hostName) != nil {
		return d.DialContext(ctx, "tcp", addr)
	}
	a, err := s.call(ctx, callMsg{Method: callResolve, Host: hostName})
	if err == nil && len(a.addrs) == 0 {
		err = errors.New("no addresses returned")
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &net.DNSError{Err: err.Error(), Name: hostName, IsNotFound: true}
	}
	var last error
	for _, ip := range a.addrs {
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

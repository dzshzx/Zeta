package mobile

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/hub/assets"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

func startCore(t *testing.T) *Core {
	t.Helper()
	return startCoreWithDir(t, t.TempDir())
}

func startCoreWithDir(t *testing.T, dir string) *Core {
	t.Helper()
	assetDir := t.TempDir()
	for _, rel := range []string{
		"zeta-helper/linux-arm64",
		"zeta-helper/linux-amd64",
	} {
		full := filepath.Join(assetDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("stub-"+rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	assets.SetExternalDir(assetDir)
	t.Cleanup(assets.ResetExternal)
	ks, err := NewMemoryKeyStore(make([]byte, ed25519.SeedSize))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Start(Config{Dir: dir, KeyStore: ks})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// callErr 调一个该出错的方法，答出错的原因。
func callErr(t *testing.T, c *Core, method string, params any) string {
	t.Helper()
	raw, _ := json.Marshal(params)
	var failed struct{ Error string }
	if err := json.Unmarshal(c.Call(method, raw), &failed); err != nil || failed.Error == "" {
		t.Fatalf("%s 没出错", method)
	}
	return failed.Error
}

func pemOf(t *testing.T, key any, passphrase string) string {
	t.Helper()
	var block *pem.Block
	var err error
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(key, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(block))
}

func authorized(t *testing.T, key any) string {
	t.Helper()
	return authorizedLine(mustSigner(t, key))
}

func authorizedLine(s ssh.Signer) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.PublicKey())))
}

func mustSigner(t *testing.T, key any) ssh.Signer {
	t.Helper()
	s, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestKeyImportAndUpsert(t *testing.T) {
	c := startCore(t)
	own := call[Key](t, c, "key", nil)
	if len(own.Imported) != 0 || !strings.HasSuffix(own.Public, " zeta-ios") || !strings.HasPrefix(own.Fingerprint, "SHA256:") {
		t.Fatalf("起来时该用自己的密钥：%+v", own)
	}
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	locked := pemOf(t, private, "secret")

	if got := callErr(t, c, "key.import", map[string]string{"name": "k1", "key": locked}); got != locales.MobileKeyNeedsPassphrase() {
		t.Fatalf("没填密码：%s", got)
	}
	if got := callErr(t, c, "key.import", map[string]string{"name": "k1", "key": locked, "passphrase": "wrong"}); got != locales.MobileKeyUnreadable() {
		t.Fatalf("密码错：%s", got)
	}
	if got := callErr(t, c, "key.import", map[string]string{"name": "k1", "key": own.Public}); got != locales.MobileKeyUnreadable() {
		t.Fatalf("给的是公钥：%s", got)
	}
	if len(call[Key](t, c, "key", nil).Imported) != 0 {
		t.Fatal("导入没成时不该加入列表")
	}

	got := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": "工作机", "key": locked, "passphrase": "secret"})
	if !strings.HasPrefix(got.ID, "k-") || len(got.ID) != 10 {
		t.Fatalf("bad ID: %q", got.ID)
	}
	if got.Name != "工作机" || got.Public != authorized(t, private) || got.Algorithm != ssh.KeyAlgoED25519 || got.CreatedAt <= 0 || got.PEM == "" {
		t.Fatalf("导入结果异常：%+v", got)
	}

	// 同指纹再次导入（换名字、不带密码的 PEM）保留原 ID 与 CreatedAt，更新名称。
	again := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": "主工作站", "key": got.PEM})
	if again.ID != got.ID || again.CreatedAt != got.CreatedAt || again.Name != "主工作站" || again.Fingerprint != got.Fingerprint {
		t.Fatalf("同指纹更新异常：want id=%s at=%d, got %+v", got.ID, got.CreatedAt, again)
	}

	// 再导入第二把；空名称退回指纹前缀。
	_, private2, _ := ed25519.GenerateKey(rand.Reader)
	second := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": "   ", "key": pemOf(t, private2, "")})
	if second.ID == got.ID || !strings.HasPrefix(second.Name, "SHA256:") || len(second.Name) != 16 {
		t.Fatalf("第二把密钥：%+v", second)
	}

	status := call[Key](t, c, "key", nil)
	if len(status.Imported) != 2 || status.Imported[0].ID != got.ID || status.Imported[0].Name != "主工作站" || status.Imported[1].ID != second.ID {
		t.Fatalf("key 清单异常：%+v", status.Imported)
	}
}

// RSA、ECDSA 这类常见的私钥也认，包括 PKCS#1、SEC 1 的旧 PEM 格式。
func TestImportOtherKeyTypes(t *testing.T) {
	c := startCore(t)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecDER, err := x509.MarshalECPrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		text string
		key  any
	}{
		"rsa openssh": {pemOf(t, rsaKey, ""), rsaKey},
		"rsa pkcs1":   {string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rsaKey)})), rsaKey},
		"ecdsa sec1":  {string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: ecDER})), ecKey},
	}
	for name, tc := range cases {
		got := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": name, "key": tc.text})
		if got.Public != authorized(t, tc.key) || !strings.HasPrefix(got.Fingerprint, "SHA256:") {
			t.Fatalf("%s：%+v", name, got)
		}
	}
}

func TestKeyLoadPreservesMetadataAndOrder(t *testing.T) {
	c := startCore(t)
	_, p1, _ := ed25519.GenerateKey(rand.Reader)
	_, p2, _ := ed25519.GenerateKey(rand.Reader)
	items := []map[string]any{
		{"id": "k-11111111", "name": "alpha", "pem": pemOf(t, p1, ""), "created_at": int64(1700000001000)},
		{"id": "k-22222222", "name": "beta", "pem": pemOf(t, p2, ""), "created_at": int64(1700000002000)},
	}
	loaded := call[Key](t, c, "key.load", map[string]any{"keys": items})
	if len(loaded.Imported) != 2 ||
		loaded.Imported[0].ID != "k-11111111" || loaded.Imported[0].Name != "alpha" || loaded.Imported[0].CreatedAt != 1700000001000 ||
		loaded.Imported[1].ID != "k-22222222" || loaded.Imported[1].Name != "beta" || loaded.Imported[1].CreatedAt != 1700000002000 {
		t.Fatalf("key.load 未保留顺序或元数据：%+v", loaded.Imported)
	}

	// 混入损坏项时：有效密钥照样加载，同时返回失效错误。
	badItems := []map[string]any{
		{"id": "k-11111111", "name": "alpha", "pem": pemOf(t, p1, ""), "created_at": int64(1700000001000)},
		{"id": "k-bad00000", "name": "broken", "pem": "not a pem", "created_at": int64(1700000003000)},
	}
	if got := callErr(t, c, "key.load", map[string]any{"keys": badItems}); got != locales.SshImportedKeyInvalid() {
		t.Fatalf("坏条目应报失效：%q", got)
	}
	after := call[Key](t, c, "key", nil)
	if len(after.Imported) != 1 || after.Imported[0].ID != "k-11111111" {
		t.Fatalf("有效条目应保留：%+v", after.Imported)
	}
}

func TestKeyResolveAndRejectedPerHost(t *testing.T) {
	c := startCore(t)
	_, p1, _ := ed25519.GenerateKey(rand.Reader)
	_, p2, _ := ed25519.GenerateKey(rand.Reader)
	k1 := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": "k1", "key": pemOf(t, p1, "")})
	k2 := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": "k2", "key": pemOf(t, p2, "")})

	// 自动模式：按导入顺序尝试所有导入密钥，最后是 Zeta 自带密钥。
	autoRoute, err := c.resolver.Resolve("me@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(autoRoute.SignerIDs) != 3 || autoRoute.SignerIDs[0] != k1.ID || autoRoute.SignerIDs[1] != k2.ID || autoRoute.SignerIDs[2] != sshlink.KeyZeta {
		t.Fatalf("auto SignerIDs = %v", autoRoute.SignerIDs)
	}
	if authorizedLine(autoRoute.Signers[0]) != k1.Public || authorizedLine(autoRoute.Signers[1]) != k2.Public {
		t.Fatalf("auto Signers order mismatch")
	}
	if c.resolver.Rejected(autoRoute).Error() != locales.MobileKeyRejected() {
		t.Fatalf("auto rejected = %q", c.resolver.Rejected(autoRoute))
	}

	// 指定 "zeta"：只尝试 Zeta 自己的密钥。
	zetaRoute, err := c.resolver.Resolve("me@example.com", sshlink.KeyZeta)
	if err != nil || len(zetaRoute.SignerIDs) != 1 || zetaRoute.SignerIDs[0] != sshlink.KeyZeta {
		t.Fatalf("zeta route = %+v, err = %v", zetaRoute, err)
	}
	if c.resolver.Rejected(zetaRoute).Error() != locales.MobileKeyRejected() {
		t.Fatalf("zeta rejected = %q", c.resolver.Rejected(zetaRoute))
	}

	// 指定导入密钥：只尝试那一把。
	k2Route, err := c.resolver.Resolve("me@example.com", k2.ID)
	if err != nil || len(k2Route.SignerIDs) != 1 || k2Route.SignerIDs[0] != k2.ID || authorizedLine(k2Route.Signers[0]) != k2.Public {
		t.Fatalf("k2 route = %+v, err = %v", k2Route, err)
	}
	if c.resolver.Rejected(k2Route).Error() != locales.MobileImportedKeyRejected() {
		t.Fatalf("k2 rejected = %q", c.resolver.Rejected(k2Route))
	}

	// 删除 k2 后，已拿到的 k2Route 仍按当时那把报错；再 Resolve k2 报失效。
	call[Key](t, c, "key.delete", map[string]string{"id": k2.ID})
	if c.resolver.Rejected(k2Route).Error() != locales.MobileImportedKeyRejected() {
		t.Fatalf("deleted k2 rejected = %q", c.resolver.Rejected(k2Route))
	}
	if _, err := c.resolver.Resolve("me@example.com", k2.ID); err == nil || err.Error() != locales.SshImportedKeyInvalid() {
		t.Fatalf("missing key Resolve err = %v", err)
	}
}

func newTestSSHServer(t *testing.T, pub ssh.PublicKey) (*sshtest.Server, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("mobile SSH key e2e tests run only in full gate")
	}
	srv := sshtest.Start(t, t.TempDir(), pub)
	binDir := filepath.Join(srv.Home, ".local/bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte("#!/bin/sh\necho '2.1.330'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return srv, "zeta@127.0.0.1:" + strconv.Itoa(srv.Port)
}

func waitForHostKey(t *testing.T, c *Core, hostID, wantKey string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var gotKey string
		c.Do(func() {
			if h, ok := c.hub.Host(hostID); ok {
				gotKey = h.Key
			}
		})
		if gotKey == wantKey {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for Host(%s).Key = %q, got %q", hostID, wantKey, gotKey)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func hostKeyOf(c *Core, hostID string) string {
	var key string
	c.Do(func() {
		if h, ok := c.hub.Host(hostID); ok {
			key = h.Key
		}
	})
	return key
}

func TestOnKeyMatchedPersistsHostKey(t *testing.T) {
	dir := t.TempDir()
	c := startCoreWithDir(t, dir)
	_, p, _ := ed25519.GenerateKey(rand.Reader)
	k := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": "k", "key": pemOf(t, p, "")})
	srv, target := newTestSSHServer(t, mustSigner(t, p).PublicKey())

	var h sshlink.Host
	c.Do(func() {
		var err error
		h, err = c.hub.AddHost(target, "", hostResultForServer(srv))
		if err != nil {
			t.Fatal(err)
		}
	})
	proc, err := c.links.Start(h, "echo matched")
	if err != nil {
		t.Fatalf("links.Start: %v", err)
	}
	if res := proc.Capture(nil, 10*time.Second); res.Code != 0 || res.Stdout != "matched\n" {
		t.Fatalf("capture: %+v", res)
	}
	waitForHostKey(t, c, h.ID, k.ID)

	reloaded, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Hosts(); len(got) != 1 || got[0].Key != k.ID {
		t.Fatalf("persisted hosts = %+v", got)
	}
}

func TestKeyDeleteDisconnectsAndClearsHosts(t *testing.T) {
	dir := t.TempDir()
	c := startCoreWithDir(t, dir)
	_, p1, _ := ed25519.GenerateKey(rand.Reader)
	_, p2, _ := ed25519.GenerateKey(rand.Reader)
	k1 := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": "k1", "key": pemOf(t, p1, "")})
	k2 := call[ImportKeyReply](t, c, "key.import", map[string]string{"name": "k2", "key": pemOf(t, p2, "")})

	_, target1 := newTestSSHServer(t, mustSigner(t, p1).PublicKey())
	srv2, target2 := newTestSSHServer(t, mustSigner(t, p2).PublicKey())

	probed1 := call[Probed](t, c, "probe", map[string]string{"target": target1})
	if probed1.MatchedKey != k1.ID {
		t.Fatalf("probed1.MatchedKey = %q, want %q", probed1.MatchedKey, k1.ID)
	}
	call[OKReply](t, c, "add", map[string]string{"token": probed1.Token})

	var host1, host2 sshlink.Host
	c.Do(func() {
		var err error
		host2, err = c.hub.AddHost(target2, k2.ID, hostResultForServer(srv2))
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range c.hub.Hosts() {
			if h.ID != host2.ID {
				host1 = h
			}
		}
	})
	if host1.Key != k1.ID {
		t.Fatalf("host1.Key = %q, want %q", host1.Key, k1.ID)
	}

	longProc, err := c.links.Start(host1, "cat")
	if err != nil {
		t.Fatalf("links.Start(host1): %v", err)
	}
	defer longProc.Close()
	waitCh := make(chan int, 1)
	go func() { waitCh <- longProc.Wait() }()

	afterDelete := call[Key](t, c, "key.delete", map[string]string{"id": k1.ID})
	if len(afterDelete.Imported) != 1 || afterDelete.Imported[0].ID != k2.ID {
		t.Fatalf("key.delete 后清单：%+v", afterDelete.Imported)
	}
	select {
	case code := <-waitCh:
		if code != sshlink.ConnectionFailed {
			t.Fatalf("DropKey 后进程退出码 = %d, want %d", code, sshlink.ConnectionFailed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("key.delete did not close active SSH connection")
	}

	if h1Key, h2Key := hostKeyOf(c, host1.ID), hostKeyOf(c, host2.ID); h1Key != "" || h2Key != k2.ID {
		t.Fatalf("after key.delete: host1.Key=%q host2.Key=%q", h1Key, h2Key)
	}
	reloaded, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range reloaded.Hosts() {
		want := ""
		if h.ID == host2.ID {
			want = k2.ID
		}
		if h.Key != want {
			t.Fatalf("persisted host %s Key = %q, want %q", h.ID, h.Key, want)
		}
	}
}

func hostResultForServer(srv *sshtest.Server) host.Found {
	return host.Found{
		Home:     srv.Home,
		Claude:   "2.1.330",
		System:   "Linux x86_64",
		Hostname: "srv",
		HostKey:  sshlink.EncodeHostKey(srv.HostKey.PublicKey()),
	}
}

// 界面交来密钥以前就没连上的设备，交来以后重连一次。
func TestKeyLoadReconnectsDevicesThatFailed(t *testing.T) {
	c, d, _ := newWatchedCore(t)
	// 假设备上的核心没有密钥管理（Start 只在连真设备时装）：照 iOS 的样子装一份
	ks, err := NewMemoryKeyStore(make([]byte, ed25519.SeedSize))
	if err != nil {
		t.Fatal(err)
	}
	c.Do(func() {
		c.keys = ks
		c.memKeys = ks
	})
	id := addDevice(t, c, d)
	d.Fail(id, "导入的私钥无效")
	c.Do(func() {})
	if got := fullState(t, c).Problem; got == "" {
		t.Fatal("设备没连上却没有原因")
	}
	opened := d.Opened(id)
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	call[Key](t, c, "key.load", map[string]any{"keys": []map[string]any{
		{"id": "k-11111111", "name": "alpha", "pem": pemOf(t, private, ""), "created_at": int64(1700000001000)},
	}})
	if d.Opened(id) != opened+1 {
		t.Fatalf("交来密钥后没重连：订阅开了 %d 次，原来 %d 次", d.Opened(id), opened)
	}
}

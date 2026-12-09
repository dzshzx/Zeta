package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// testKey 是测试里签清单的私钥；用到清单的测试把 Client.Key 设成它的公钥。
var testKey = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))

func testPub() ed25519.PublicKey { return testKey.Public().(ed25519.PublicKey) }

// sign 是 key 对 body 的签名，写法和发版工具写的 update.json.sig 一样。
func sign(key ed25519.PrivateKey, body string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(body))) + "\n"
}

// signedFiles 是一处发布点上的清单和它的签名（testKey 签的），给 serve 用。
func signedFiles(body string) map[string]string {
	return map[string]string{"/update.json": body, "/update.json.sig": sign(testKey, body)}
}

// 内置的公钥就是仓里登记、发版工具核对私钥用的那一把。
func TestReleaseKeyIsRegistered(t *testing.T) {
	data, err := os.ReadFile("../../../release/update-signing.pub")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != releaseKey {
		t.Errorf("release/update-signing.pub is %q, the desktop app has %q", got, releaseKey)
	}
}

// 签名不对的清单不读：换下一处；每一处都不对时说是签名无效。
func TestManifestNeedsSignature(t *testing.T) {
	body := manifestJSON(nil)
	tampered := manifestJSON(map[string]string{"msiUrl": `"https://example.com/Zeta-v0.7.6.msi"`})
	other := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{8}, ed25519.SeedSize))
	cases := []struct {
		name  string
		files map[string]string
		want  string // 空时是签名无效
	}{
		{"a manifest changed after signing", map[string]string{"/update.json": tampered, "/update.json.sig": sign(testKey, body)}, ""},
		{"a signature by another key", map[string]string{"/update.json": body, "/update.json.sig": sign(other, body)}, ""},
		{"a signature that is not base64", map[string]string{"/update.json": body, "/update.json.sig": "<html>blocked</html>"}, ""},
		{"a truncated signature", map[string]string{"/update.json": body, "/update.json.sig": sign(testKey, body)[:40]}, ""},
		{"a valid signature padded past the size limit", map[string]string{"/update.json": body, "/update.json.sig": sign(testKey, body) + strings.Repeat(" ", maxSigBytes)}, ""},
		{"no signature", map[string]string{"/update.json": body}, "返回 HTTP 404"},
	}
	good := serve(t, signedFiles(body))
	for _, c := range cases {
		bad := serve(t, c.files)
		want := c.want
		if want == "" {
			want = host(bad.URL) + " 返回的更新清单签名无效，已忽略"
		}
		c1 := &Client{Key: testPub(), Mirrors: func(string) []string { return []string{bad.URL + "/update.json"} }}
		if _, err := c1.Manifest(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %s", c.name, err, want)
		}
		c2 := &Client{Key: testPub(), Mirrors: func(string) []string { return []string{bad.URL + "/update.json", good.URL + "/update.json"} }}
		if m, err := c2.Manifest(context.Background()); err != nil || m.MSI == nil || !strings.HasPrefix(m.MSI.URL, "https://github.com/") {
			t.Errorf("%s: the next place is used: %+v, %v", c.name, m, err)
		}
	}
}

// 没设 Key 时用内置的发版公钥：别的钥匙签的清单不认。
func TestManifestDefaultsToReleaseKey(t *testing.T) {
	s := serve(t, signedFiles(manifestJSON(nil)))
	_, err := (&Client{URL: s.URL + "/update.json"}).Manifest(context.Background())
	if err == nil || !strings.Contains(err.Error(), "签名无效") {
		t.Errorf("error %v", err)
	}
}

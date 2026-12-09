package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
)

// releaseKey 是发版时签 update.json 用的 Ed25519 公钥（标准 base64），与仓里 release/update-signing.pub 是同一把
// （TestReleaseKeyIsRegistered 核对）。发版工具把签名写成清单旁边的 update.json.sig，见 docs/release.md「更新清单的签名」。
const releaseKey = "b/Ib2w+QGiS/Kkc8mA/rshMeJ1jQIkNv+DsZyxa+/1k="

// releasePub 是解码好的 releaseKey；常量写坏时程序一加载就 panic，测试一跑就报出来。
var releasePub = func() ed25519.PublicKey {
	key, err := base64.StdEncoding.DecodeString(releaseKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		panic("update: releaseKey is not an Ed25519 public key")
	}
	return key
}()

// maxSigBytes：签名文件只有一行 88 个字符，比这大的不是签名。
const maxSigBytes = 1 << 10

// signedBy 说 sig（update.json.sig 的内容：签名的标准 base64）是不是 key 对 data 的签名。
func signedBy(key ed25519.PublicKey, data, sig []byte) bool {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	return err == nil && len(raw) == ed25519.SignatureSize && ed25519.Verify(key, data, raw)
}

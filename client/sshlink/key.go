package sshlink

import (
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"strings"

	"golang.org/x/crypto/ssh"
)

// KeyZeta 是 Android 端 Host.Key 的保留值：明确只用 Zeta 自己存在 Keystore 里的那把 Ed25519 密钥。
const KeyZeta = "zeta"

// ImportedKeyInvalid 是导入密钥的密文解不开或文件不存在时的统一提示。
const ImportedKeyInvalid = "导入的密钥已失效，请重新导入"

// ErrPassphraseMissing 表示私钥受口令保护，但未提供口令。
var ErrPassphraseMissing = errors.New("ssh key requires passphrase")

// ParseKey 解析 OpenSSH 或 PEM 格式的私钥（支持带口令），返回用于认证的 Signer 和去掉口令后的 OpenSSH PEM 文本。
func ParseKey(text, passphrase string) (ssh.Signer, string, error) {
	raw, err := ssh.ParseRawPrivateKey([]byte(text))
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if passphrase == "" {
			return nil, "", ErrPassphraseMissing
		}
		raw, err = ssh.ParseRawPrivateKeyWithPassphrase([]byte(text), []byte(passphrase))
	}
	if err != nil {
		return nil, "", err
	}
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return nil, "", err
	}
	block, err := ssh.MarshalPrivateKey(raw, "")
	if err != nil {
		return nil, "", err
	}
	return signer, string(pem.EncodeToMemory(block)), nil
}

// wrapSigner 包一层签名器，在成功签名时通知 onSign，用于识别多把候选密钥中哪一把通过了认证。
// 必须按底层签名器的真实接口能力分别实现 ssh.MultiAlgorithmSigner / ssh.AlgorithmSigner，
// 否则 RSA 私钥会退化为 ssh-rsa（SHA-1），在 OpenSSH 8.8+ 上认证失败。
func wrapSigner(s ssh.Signer, onSign func()) ssh.Signer {
	base := trackedSigner{inner: s, onSign: onSign}
	switch inner := s.(type) {
	case ssh.MultiAlgorithmSigner:
		return &trackedMultiAlgorithmSigner{trackedAlgorithmSigner{base, inner}, inner}
	case ssh.AlgorithmSigner:
		return &trackedAlgorithmSigner{base, inner}
	default:
		return &base
	}
}

type trackedSigner struct {
	inner  ssh.Signer
	onSign func()
}

func (t *trackedSigner) PublicKey() ssh.PublicKey { return t.inner.PublicKey() }

func (t *trackedSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	return t.signed(t.inner.Sign(orRand(r), data))
}

// signed 在签名成功时通知 onSign，原样返回签名结果。
func (t *trackedSigner) signed(sig *ssh.Signature, err error) (*ssh.Signature, error) {
	if err == nil && t.onSign != nil {
		t.onSign()
	}
	return sig, err
}

type trackedAlgorithmSigner struct {
	trackedSigner
	alg ssh.AlgorithmSigner
}

func (t *trackedAlgorithmSigner) SignWithAlgorithm(r io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	return t.signed(t.alg.SignWithAlgorithm(orRand(r), data, algorithm))
}

type trackedMultiAlgorithmSigner struct {
	trackedAlgorithmSigner
	multi ssh.MultiAlgorithmSigner
}

func (t *trackedMultiAlgorithmSigner) Algorithms() []string { return t.multi.Algorithms() }

func orRand(r io.Reader) io.Reader {
	if r == nil {
		return rand.Reader
	}
	return r
}

// PublicKeyInfo 返回公钥给人看的三项：authorized_keys 行、SHA256 指纹与算法类型。
func PublicKeyInfo(pub ssh.PublicKey) (authorized, fingerprint, algorithm string) {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))), ssh.FingerprintSHA256(pub), pub.Type()
}

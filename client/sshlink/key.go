package sshlink

import (
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"sync"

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
	switch inner := s.(type) {
	case ssh.MultiAlgorithmSigner:
		return &trackedMultiAlgorithmSigner{inner: inner, onSign: onSign}
	case ssh.AlgorithmSigner:
		return &trackedAlgorithmSigner{inner: inner, onSign: onSign}
	default:
		return &trackedSigner{inner: s, onSign: onSign}
	}
}

type trackedSigner struct {
	inner  ssh.Signer
	onSign func()
}

func (t *trackedSigner) PublicKey() ssh.PublicKey { return t.inner.PublicKey() }

func (t *trackedSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	if r == nil {
		r = rand.Reader
	}
	sig, err := t.inner.Sign(r, data)
	if err == nil && t.onSign != nil {
		t.onSign()
	}
	return sig, err
}

type trackedAlgorithmSigner struct {
	inner  ssh.AlgorithmSigner
	onSign func()
}

func (t *trackedAlgorithmSigner) PublicKey() ssh.PublicKey { return t.inner.PublicKey() }

func (t *trackedAlgorithmSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	if r == nil {
		r = rand.Reader
	}
	sig, err := t.inner.Sign(r, data)
	if err == nil && t.onSign != nil {
		t.onSign()
	}
	return sig, err
}

func (t *trackedAlgorithmSigner) SignWithAlgorithm(r io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	if r == nil {
		r = rand.Reader
	}
	sig, err := t.inner.SignWithAlgorithm(r, data, algorithm)
	if err == nil && t.onSign != nil {
		t.onSign()
	}
	return sig, err
}

type trackedMultiAlgorithmSigner struct {
	inner  ssh.MultiAlgorithmSigner
	onSign func()
}

func (t *trackedMultiAlgorithmSigner) PublicKey() ssh.PublicKey { return t.inner.PublicKey() }

func (t *trackedMultiAlgorithmSigner) Algorithms() []string { return t.inner.Algorithms() }

func (t *trackedMultiAlgorithmSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	if r == nil {
		r = rand.Reader
	}
	sig, err := t.inner.Sign(r, data)
	if err == nil && t.onSign != nil {
		t.onSign()
	}
	return sig, err
}

func (t *trackedMultiAlgorithmSigner) SignWithAlgorithm(r io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	if r == nil {
		r = rand.Reader
	}
	sig, err := t.inner.SignWithAlgorithm(r, data, algorithm)
	if err == nil && t.onSign != nil {
		t.onSign()
	}
	return sig, err
}

type matchedRecorder struct {
	mu  sync.Mutex
	key string
}

func (r *matchedRecorder) set(key string) {
	r.mu.Lock()
	r.key = key
	r.mu.Unlock()
}

func (r *matchedRecorder) get() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.key
}

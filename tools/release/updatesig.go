package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// update.json 的签名：package 用发版环境 release 里的 Ed25519 私钥签 update.json 的原始字节，写成旁边的 update.json.sig
// （签名的标准 base64 一行）；桌面版内置同一把公钥，取清单时先验签再读。公钥登记在 release/update-signing.pub，
// 换钥匙的做法见 docs/release.md「更新清单的签名」。
const (
	sigFile       = updateFile + ".sig"
	updateKeyFile = "release/update-signing.pub"
	// updateKeyEnv 是私钥：32 字节种子的标准 base64，只在发版环境 release 的 Secret 里。
	updateKeyEnv = "ZETA_UPDATE_SIGNING_KEY"
)

// registeredUpdateKey 读 release/update-signing.pub：一行公钥的标准 base64。
func registeredUpdateKey(root string) (ed25519.PublicKey, error) {
	data, err := os.ReadFile(filepath.Join(root, updateKeyFile))
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%s 不是一把 Ed25519 公钥的标准 base64", updateKeyFile)
	}
	return ed25519.PublicKey(raw), nil
}

// updateSigningKey 从环境变量取私钥，并核对它与登记的公钥 pub 是一对：不是一对时签出来的清单桌面版全都不认。
func updateSigningKey(pub ed25519.PublicKey) (ed25519.PrivateKey, error) {
	value := os.Getenv(updateKeyEnv)
	if value == "" {
		return nil, errors.New(updateKeyEnv + " 没设：update.json 的签名私钥只在发版环境 release 里")
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New(updateKeyEnv + " 不是 32 字节种子的标准 base64")
	}
	key := ed25519.NewKeyFromSeed(seed)
	if !pub.Equal(key.Public()) {
		return nil, errors.New(updateKeyEnv + " 与 " + updateKeyFile + " 登记的公钥不是一对")
	}
	return key, nil
}

// signUpdate 给 dir 里的 update.json 签名，写出 update.json.sig。
func signUpdate(dir string, key ed25519.PrivateKey) error {
	data, err := os.ReadFile(filepath.Join(dir, updateFile))
	if err != nil {
		return err
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, data))
	return os.WriteFile(filepath.Join(dir, sigFile), []byte(sig+"\n"), 0o644)
}

// checkUpdateSig 核对 dir 里的 update.json.sig 是 pub 对 update.json 的签名。
func checkUpdateSig(dir string, pub ed25519.PublicKey) error {
	data, err := os.ReadFile(filepath.Join(dir, updateFile))
	if err != nil {
		return err
	}
	text, err := os.ReadFile(filepath.Join(dir, sigFile))
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, data, sig) {
		return fmt.Errorf("%s 不是 %s 登记的公钥对 %s 的签名", sigFile, updateKeyFile, updateFile)
	}
	return nil
}

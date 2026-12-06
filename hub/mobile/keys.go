package mobile

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/hub/locales"
	"golang.org/x/crypto/ssh"
)

// ImportedKey 是已导入 SSH 私钥的元数据（不含私钥明文与口令）。
type ImportedKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Public      string `json:"public"`
	Fingerprint string `json:"fingerprint"`
	Algorithm   string `json:"algorithm"`
	CreatedAt   int64  `json:"created_at"`
}

// Key 是 key、key.load、key.delete 答的：Zeta 自身公钥、指纹、版本名以及已加载的导入密钥元数据清单。
type Key struct {
	Public      string        `json:"public"`
	Fingerprint string        `json:"fingerprint"`
	Version     string        `json:"version"`
	Imported    []ImportedKey `json:"imported"`
}

// ImportKeyReply 是 key.import 答的：含元数据与去掉密码的 OpenSSH 私钥 PEM，界面存进钥匙串。
type ImportKeyReply struct {
	ImportedKey
	PEM string `json:"pem"`
}

type (
	keyLoadItem struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		PEM       string `json:"pem"`
		CreatedAt int64  `json:"created_at"`
	}
	keyLoadParams struct {
		Keys []keyLoadItem `json:"keys"`
	}
	keyImportParams struct {
		Name       string `json:"name"`
		Key        string `json:"key"`
		Passphrase string `json:"passphrase"`
	}
	keyDeleteParams struct {
		ID string `json:"id"`
	}
)

type importedKey struct {
	meta   ImportedKey
	signer ssh.Signer
}

// MemoryKeyStore 是 iOS 端的内存密钥库薄适配器，实现 host.KeyStore：
// 持有 Zeta 自身的 Ed25519 私钥与界面经 key.load / key.import 交入的多把已导入私钥；
// 认证解析统一由共享的 host.KeyStoreResolver 完成。
type MemoryKeyStore struct {
	own ssh.Signer

	mu       sync.Mutex
	order    []string
	imported map[string]importedKey
}

// NewMemoryKeyStore 用 32 字节 Ed25519 种子构造内存密钥库。
func NewMemoryKeyStore(seed []byte) (*MemoryKeyStore, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("key seed must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	signer, err := ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(seed))
	if err != nil {
		return nil, err
	}
	return NewMemoryKeyStoreFromSigner(signer), nil
}

// NewMemoryKeyStoreFromSigner 用已有的 Zeta 自身签名器构造内存密钥库。
func NewMemoryKeyStoreFromSigner(own ssh.Signer) *MemoryKeyStore {
	return &MemoryKeyStore{own: own, imported: map[string]importedKey{}}
}

// OwnSigner 见 host.KeyStore。
func (s *MemoryKeyStore) OwnSigner() (ssh.Signer, error) {
	return s.own, nil
}

// ImportedSigner 见 host.KeyStore。
func (s *MemoryKeyStore) ImportedSigner(id string) (ssh.Signer, error) {
	s.mu.Lock()
	item, found := s.imported[id]
	s.mu.Unlock()
	if !found {
		return nil, locales.Err(locales.SshImportedKeyInvalid)
	}
	return item.signer, nil
}

// ImportedIDs 见 host.KeyStore。
func (s *MemoryKeyStore) ImportedIDs() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.order), nil
}

// DropKey 见 host.KeyStore。
func (s *MemoryKeyStore) DropKey(id string) {
	s.mu.Lock()
	delete(s.imported, id)
	s.order = slices.DeleteFunc(s.order, func(x string) bool { return x == id })
	s.mu.Unlock()
}

func (s *MemoryKeyStore) ownInfo() (public, fingerprint string) {
	authorized, fp, _ := sshlink.PublicKeyInfo(s.own.PublicKey())
	return authorized + " zeta-ios", fp
}

func (s *MemoryKeyStore) snapshot() []ImportedKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ImportedKey, 0, len(s.order))
	for _, id := range s.order {
		if item, ok := s.imported[id]; ok {
			out = append(out, item.meta)
		}
	}
	return out
}

func (s *MemoryKeyStore) upsert(name string, signer ssh.Signer) ImportedKey {
	pub, fp, alg := sshlink.PublicKeyInfo(signer.PublicKey())
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = defaultKeyName(fp)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.order {
		if existing, ok := s.imported[id]; ok && existing.meta.Fingerprint == fp {
			existing.meta.Name = cleanName
			existing.meta.Public = pub
			existing.meta.Algorithm = alg
			existing.signer = signer
			s.imported[id] = existing
			return existing.meta
		}
	}
	id := newKeyID()
	for _, exists := s.imported[id]; exists; _, exists = s.imported[id] {
		id = newKeyID()
	}
	item := ImportedKey{
		ID:          id,
		Name:        cleanName,
		Public:      pub,
		Fingerprint: fp,
		Algorithm:   alg,
		CreatedAt:   time.Now().UnixMilli(),
	}
	s.order = append(s.order, id)
	s.imported[id] = importedKey{meta: item, signer: signer}
	return item
}

func (s *MemoryKeyStore) load(items []keyLoadItem) error {
	var order []string
	loaded := make(map[string]importedKey, len(items))
	seenFP := make(map[string]bool, len(items))
	var hadInvalid bool
	for _, item := range items {
		id := strings.TrimSpace(item.ID)
		if id == "" || id == sshlink.KeyZeta {
			hadInvalid = true
			continue
		}
		signer, _, err := parseKey(item.PEM, "")
		if err != nil {
			hadInvalid = true
			continue
		}
		pub, fp, alg := sshlink.PublicKeyInfo(signer.PublicKey())
		if _, dup := loaded[id]; dup || seenFP[fp] {
			continue
		}
		seenFP[fp] = true
		cleanName := strings.TrimSpace(item.Name)
		if cleanName == "" {
			cleanName = defaultKeyName(fp)
		}
		createdAt := item.CreatedAt
		if createdAt <= 0 {
			createdAt = time.Now().UnixMilli()
		}
		meta := ImportedKey{
			ID:          id,
			Name:        cleanName,
			Public:      pub,
			Fingerprint: fp,
			Algorithm:   alg,
			CreatedAt:   createdAt,
		}
		order = append(order, id)
		loaded[id] = importedKey{meta: meta, signer: signer}
	}
	s.mu.Lock()
	s.order = order
	s.imported = loaded
	s.mu.Unlock()
	if hadInvalid {
		return locales.Err(locales.SshImportedKeyInvalid)
	}
	return nil
}

// parseKey 读导入的私钥（OpenSSH 或 PEM 格式，可以有密码），答签名用的和去掉密码后的 OpenSSH 格式（界面存进钥匙串，
// 以后起核心后用 key.load 原样交回来，不用再问密码）。共用 client/sshlink.ParseKey。
func parseKey(text, passphrase string) (ssh.Signer, string, error) {
	signer, pemText, err := sshlink.ParseKey(text, passphrase)
	if errors.Is(err, sshlink.ErrPassphraseMissing) {
		return nil, "", locales.Err(locales.MobileKeyNeedsPassphrase)
	}
	if err != nil {
		return nil, "", locales.Err(locales.MobileKeyUnreadable)
	}
	return signer, pemText, nil
}

func newKeyID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "k-" + hex.EncodeToString(b)
}

func defaultKeyName(fp string) string {
	const maxLen = 16
	if len(fp) > maxLen {
		return fp[:maxLen]
	}
	return fp
}

func init() {
	blocking("key", func(c *Core, _ none) (any, error) { return c.key() })
	blocking("key.load", func(c *Core, p keyLoadParams) (any, error) { return c.keyLoad(p) })
	blocking("key.import", func(c *Core, p keyImportParams) (any, error) { return c.keyImport(p) })
	blocking("key.delete", func(c *Core, p keyDeleteParams) (any, error) { return c.keyDelete(p) })
}

func (c *Core) key() (Key, error) {
	if c.memKeys == nil {
		return Key{}, errNoKeyMgmt
	}
	public, fp := c.memKeys.ownInfo()
	return Key{
		Public:      public,
		Fingerprint: fp,
		Version:     appversion.Current().Name,
		Imported:    c.memKeys.snapshot(),
	}, nil
}

func (c *Core) keyLoad(p keyLoadParams) (Key, error) {
	if c.memKeys == nil {
		return Key{}, errNoKeyMgmt
	}
	err := c.memKeys.load(p.Keys)
	// 界面在核心起来以后才交来密钥（iOS 从钥匙串读）：这之前就去连、因为找不到指定的密钥没连上的设备，这时重连一次。
	// 会话列表一次都没连上过的不会自己再试。
	c.Do(c.hub.Refresh)
	if err != nil {
		return Key{}, err
	}
	return c.key()
}

func (c *Core) keyImport(p keyImportParams) (ImportKeyReply, error) {
	if c.memKeys == nil {
		return ImportKeyReply{}, errNoKeyMgmt
	}
	signer, pemText, err := parseKey(p.Key, p.Passphrase)
	if err != nil {
		return ImportKeyReply{}, err
	}
	meta := c.memKeys.upsert(p.Name, signer)
	return ImportKeyReply{ImportedKey: meta, PEM: pemText}, nil
}

func (c *Core) keyDelete(p keyDeleteParams) (Key, error) {
	if c.memKeys == nil {
		return Key{}, errNoKeyMgmt
	}
	id := strings.TrimSpace(p.ID)
	if id == "" || id == sshlink.KeyZeta {
		return c.key()
	}
	c.dropDirectKey(id)
	if err := c.clearHostsKey(id); err != nil {
		return Key{}, err
	}
	return c.key()
}

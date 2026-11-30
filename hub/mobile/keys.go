package mobile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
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

// appAuth 用 Zeta 自己的密钥与多把已导入的 SSH 私钥登录：
// 指定 key 时只用那一把（"zeta" 或 "k-xxxxxxxx"）；为空时按导入顺序依次尝试已导入密钥，最后尝试 Zeta 自己的密钥。
// 导入或删除之后新起的连接立即生效；删除会主动断开正在用该密钥的直连。
type appAuth struct {
	own ssh.Signer

	mu       sync.Mutex
	order    []string
	imported map[string]importedKey
}

func newAppAuth(own ssh.Signer) *appAuth {
	return &appAuth{own: own, imported: map[string]importedKey{}}
}

func (a *appAuth) ownInfo() (public, fingerprint string) {
	authorized, fp, _ := sshlink.PublicKeyInfo(a.own.PublicKey())
	return authorized + " zeta-ios", fp
}

func (a *appAuth) snapshot() []ImportedKey {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]ImportedKey, 0, len(a.order))
	for _, id := range a.order {
		if item, ok := a.imported[id]; ok {
			out = append(out, item.meta)
		}
	}
	return out
}

func (a *appAuth) has(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.imported[id]
	return ok
}

func (a *appAuth) upsert(name string, signer ssh.Signer) ImportedKey {
	pub, fp, alg := sshlink.PublicKeyInfo(signer.PublicKey())
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = defaultKeyName(fp)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, id := range a.order {
		if existing, ok := a.imported[id]; ok && existing.meta.Fingerprint == fp {
			existing.meta.Name = cleanName
			existing.meta.Public = pub
			existing.meta.Algorithm = alg
			existing.signer = signer
			a.imported[id] = existing
			return existing.meta
		}
	}
	id := newKeyID()
	for _, exists := a.imported[id]; exists; _, exists = a.imported[id] {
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
	a.order = append(a.order, id)
	a.imported[id] = importedKey{meta: item, signer: signer}
	return item
}

func (a *appAuth) load(items []keyLoadItem) error {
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
	a.mu.Lock()
	a.order = order
	a.imported = loaded
	a.mu.Unlock()
	if hadInvalid {
		return locales.Err(locales.SshImportedKeyInvalid)
	}
	return nil
}

func (a *appAuth) remove(id string) {
	a.mu.Lock()
	delete(a.imported, id)
	a.order = slices.DeleteFunc(a.order, func(x string) bool { return x == id })
	a.mu.Unlock()
}

// Resolve 见 sshlink.Resolver。
func (a *appAuth) Resolve(target, key string) (sshlink.Route, error) {
	t, ok := sshlink.ParseTarget(target)
	if !ok {
		return sshlink.Route{}, &sshlink.Error{Code: sshlink.CodeBadDirectTarget}
	}
	if key == sshlink.KeyZeta {
		return sshlink.Route{
			Target:    t,
			Signers:   []ssh.Signer{a.own},
			SignerIDs: []string{sshlink.KeyZeta},
			Keys:      sshlink.KeyZeta,
		}, nil
	}
	if key != "" {
		a.mu.Lock()
		item, found := a.imported[key]
		a.mu.Unlock()
		if !found {
			return sshlink.Route{}, locales.Err(locales.SshImportedKeyInvalid)
		}
		return sshlink.Route{
			Target:    t,
			Signers:   []ssh.Signer{item.signer},
			SignerIDs: []string{key},
			Keys:      key,
		}, nil
	}
	a.mu.Lock()
	signers := make([]ssh.Signer, 0, len(a.order)+1)
	ids := make([]string, 0, len(a.order)+1)
	for _, id := range a.order {
		if item, ok := a.imported[id]; ok {
			signers = append(signers, item.signer)
			ids = append(ids, id)
		}
	}
	a.mu.Unlock()
	signers = append(signers, a.own)
	ids = append(ids, sshlink.KeyZeta)
	label := sshlink.KeyZeta
	if len(ids) > 1 {
		label = "auto"
	}
	return sshlink.Route{Target: t, Signers: signers, SignerIDs: ids, Keys: label}, nil
}

// Rejected 见 sshlink.Resolver。
// 按这次连接实际送出的密钥集合判断（中途删改导入密钥时，已发出的连接仍按它连接时用的那批说）。
func (a *appAuth) Rejected(route sshlink.Route) error {
	if len(route.SignerIDs) == 1 && route.SignerIDs[0] != sshlink.KeyZeta {
		return locales.Err(locales.MobileImportedKeyRejected)
	}
	return locales.Err(locales.MobileKeyRejected)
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
	if c.auth == nil {
		return Key{}, errNoKeyMgmt
	}
	public, fp := c.auth.ownInfo()
	return Key{
		Public:      public,
		Fingerprint: fp,
		Version:     appversion.Current().Name,
		Imported:    c.auth.snapshot(),
	}, nil
}

func (c *Core) keyLoad(p keyLoadParams) (Key, error) {
	if c.auth == nil {
		return Key{}, errNoKeyMgmt
	}
	if err := c.auth.load(p.Keys); err != nil {
		return Key{}, err
	}
	return c.key()
}

func (c *Core) keyImport(p keyImportParams) (ImportKeyReply, error) {
	if c.auth == nil {
		return ImportKeyReply{}, errNoKeyMgmt
	}
	signer, pemText, err := parseKey(p.Key, p.Passphrase)
	if err != nil {
		return ImportKeyReply{}, err
	}
	meta := c.auth.upsert(p.Name, signer)
	return ImportKeyReply{ImportedKey: meta, PEM: pemText}, nil
}

func (c *Core) keyDelete(p keyDeleteParams) (Key, error) {
	if c.auth == nil {
		return Key{}, errNoKeyMgmt
	}
	id := strings.TrimSpace(p.ID)
	if id == "" || id == sshlink.KeyZeta {
		return c.key()
	}
	c.auth.remove(id)
	if c.links != nil {
		c.links.DropKey(id)
	}
	var updateErr error
	c.Do(func() {
		for _, x := range slices.Clone(c.hub.Hosts()) {
			if x.Via == sshlink.ViaDirect && x.Key == id {
				x.Key = ""
				if err := c.hub.UpdateHost(x); err != nil && updateErr == nil {
					updateErr = err
				}
			}
		}
	})
	if updateErr != nil {
		return Key{}, updateErr
	}
	return c.key()
}

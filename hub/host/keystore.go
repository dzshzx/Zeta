package host

import (
	"github.com/dzshzx/Zeta/client/sshlink"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/hub/locales"
	"golang.org/x/crypto/ssh"
)

// KeyStore 是直连 SSH 认证所需的极窄密钥库接缝：Android 回调密钥库作为薄适配器实现它。
type KeyStore interface {
	// OwnSigner 返回 Zeta 自身密钥的签名器。
	OwnSigner() (ssh.Signer, error)
	// ImportedSigner 按编号返回已导入私钥的签名器。
	ImportedSigner(id string) (ssh.Signer, error)
	// ImportedIDs 按优先顺序列举全部已导入密钥的编号。
	ImportedIDs() ([]string, error)
	// DropKey 通知密钥库释放编号为 id 的已导入密钥缓存或句柄。
	DropKey(id string)
}

// KeyStoreErrors 定义密钥库认证失败时面向用户的错误构造；为空的字段使用通用移动端文案。
type KeyStoreErrors struct {
	OwnUnavailable   func(err error) error
	ImportedInvalid  func() error
	ImportedRejected func() error
	OwnRejected      func() error
}

// KeyStoreResolver 是基于 KeyStore 的移动端直连 SSH 认证解析器（Android 用）。
type KeyStoreResolver struct {
	Store  KeyStore
	Errors KeyStoreErrors
}

// LoadStoreSigners 读取密钥库中全部可用的已导入私钥签名器（跳过空编号与 KeyZeta），返回编号、签名器及失效个数。
func LoadStoreSigners(store KeyStore) (ids []string, signers []ssh.Signer, invalid int) {
	if store == nil {
		return nil, nil, 0
	}
	list, err := store.ImportedIDs()
	if err != nil {
		return nil, nil, 0
	}
	for _, id := range list {
		if id == "" || id == sshlink.KeyZeta {
			continue
		}
		signer, err := store.ImportedSigner(id)
		if err != nil || signer == nil {
			invalid++
			continue
		}
		ids = append(ids, id)
		signers = append(signers, signer)
	}
	return ids, signers, invalid
}

// ResolveTarget 见 sshlink.TargetResolver：仅解析目标地址，不触碰任何私钥。
func (r *KeyStoreResolver) ResolveTarget(target string) (sshlink.Target, error) {
	t, ok := sshlink.ParseTarget(target)
	if !ok {
		return sshlink.Target{}, &sshlink.Error{Code: sshlink.CodeBadDirectTarget}
	}
	return t, nil
}

func (r *KeyStoreResolver) Resolve(target, key string) (sshlink.Route, error) {
	t, err := r.ResolveTarget(target)
	if err != nil {
		return sshlink.Route{}, err
	}
	if r.Store == nil {
		return sshlink.Route{}, r.ownUnavailable(nil)
	}
	if key == sshlink.KeyZeta {
		own, err := r.Store.OwnSigner()
		if err != nil || own == nil {
			return sshlink.Route{}, r.ownUnavailable(err)
		}
		return sshlink.Route{
			Target:    t,
			Signers:   []ssh.Signer{own},
			SignerIDs: []string{sshlink.KeyZeta},
			Keys:      sshlink.KeyZeta,
		}, nil
	}
	if key != "" {
		signer, err := r.Store.ImportedSigner(key)
		if err != nil || signer == nil {
			return sshlink.Route{}, r.importedInvalid()
		}
		return sshlink.Route{
			Target:    t,
			Signers:   []ssh.Signer{signer},
			SignerIDs: []string{key},
			Keys:      key,
		}, nil
	}
	return r.resolveAuto(t)
}

func (r *KeyStoreResolver) resolveAuto(t sshlink.Target) (sshlink.Route, error) {
	ids, signers, invalidCount := LoadStoreSigners(r.Store)
	own, ownErr := r.Store.OwnSigner()
	if ownErr == nil && own != nil {
		signers = append(signers, own)
		ids = append(ids, sshlink.KeyZeta)
	}
	if len(signers) == 0 {
		if invalidCount > 0 {
			return sshlink.Route{}, r.importedInvalid()
		}
		return sshlink.Route{}, r.ownUnavailable(ownErr)
	}
	label := sshlink.KeyZeta
	if len(ids) > 1 || ids[0] != sshlink.KeyZeta {
		label = "auto"
	}
	return sshlink.Route{Target: t, Signers: signers, SignerIDs: ids, Keys: label}, nil
}

// Rejected 见 sshlink.Resolver。按这次连接实际送出的密钥集合判断（中途删改导入密钥不影响已发出连接的报错）。
func (r *KeyStoreResolver) Rejected(route sshlink.Route) error {
	if len(route.SignerIDs) == 1 && route.SignerIDs[0] != sshlink.KeyZeta {
		if r.Errors.ImportedRejected != nil {
			return r.Errors.ImportedRejected()
		}
		return locales.Err(locales.MobileImportedKeyRejected)
	}
	if r.Errors.OwnRejected != nil {
		return r.Errors.OwnRejected()
	}
	return locales.Err(locales.MobileKeyRejected)
}

func (r *KeyStoreResolver) importedInvalid() error {
	if r.Errors.ImportedInvalid != nil {
		return r.Errors.ImportedInvalid()
	}
	return locales.Err(corelocales.SshImportedKeyInvalid)
}

func (r *KeyStoreResolver) ownUnavailable(err error) error {
	if r.Errors.OwnUnavailable != nil {
		return r.Errors.OwnUnavailable(err)
	}
	if err != nil {
		return err
	}
	return &sshlink.Error{Code: sshlink.CodeNoDirectKeys}
}

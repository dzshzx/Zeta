package slotstore

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/locales"
)

// RelayRecord 是持久化在 relays/<name>.json 里的中转记录（不含密钥）。
type RelayRecord struct {
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl,omitempty"`
	Model   string `json:"model,omitempty"`
}

// RelaysDir 返回中转目录路径。
func (s *Store) RelaysDir(home string) string { return filepath.Join(s.StateDir(home), "relays") }

// RelayConfigPath 返回中转配置文件路径。
func (s *Store) RelayConfigPath(home, name string) string {
	return filepath.Join(s.RelaysDir(home), name+".json")
}

// RelayKeyPath 返回中转密钥文件路径。
func (s *Store) RelayKeyPath(home, name string) string {
	return filepath.Join(s.RelaysDir(home), name+"-key")
}

func (s *Store) activeRelayFromState(home string, ds DiskState) string {
	if ds.CurrentRelay == "" {
		return ""
	}
	if _, ok := s.readRelayRecord(home, ds.CurrentRelay); !ok {
		return ""
	}
	return ds.CurrentRelay
}

// CurrentRelay 返回当前启用的中转名；处于账号登录或未登录时返回空串。
func (s *Store) CurrentRelay(home string) string {
	return s.activeRelayFromState(home, s.LoadDiskState(home))
}

// ActiveRelayEnv 返回当前启用中转需注入子进程的环境变量；未启用中转或密钥缺失时返回 nil。
func (s *Store) ActiveRelayEnv(home string) map[string]string {
	name := s.CurrentRelay(home)
	if name == "" {
		return nil
	}
	rec, ok := s.readRelayRecord(home, name)
	if !ok {
		return nil
	}
	key, err := accounts.ReadKeyFile(s.RelayKeyPath(home, name))
	if err != nil || key == "" {
		return nil
	}
	env := map[string]string{s.spec.RelayKeyEnv: key}
	if base := strings.TrimSpace(rec.BaseURL); base != "" && s.spec.RelayBaseURLEnv != "" {
		env[s.spec.RelayBaseURLEnv] = base
	}
	return env
}

// RelayDefaultModel 读取当前生效中转的默认模型；未启用中转或未设模型时返回空串。
func (s *Store) RelayDefaultModel(_ context.Context, home string) (string, error) {
	name := s.CurrentRelay(home)
	if name == "" {
		return "", nil
	}
	rec, _ := s.readRelayRecord(home, name)
	return strings.TrimSpace(rec.Model), nil
}

func (s *Store) syncActiveRelayModelLocked(home string, ds *DiskState, model string) error {
	trimmed := strings.TrimSpace(model)
	if trimmed != "" {
		if s.spec.EnableRelaySettings == nil {
			return nil
		}
		recordPrev := !ds.RelaySetModel
		prevModel, setModel, err := s.spec.EnableRelaySettings(home, trimmed, recordPrev)
		if err != nil {
			return err
		}
		if recordPrev && setModel {
			ds.RelaySetModel = true
			ds.RelayPrevModel = prevModel
			return s.saveDiskState(home, *ds)
		}
		return nil
	}
	if ds.RelaySetModel && s.spec.ClearRelaySettings != nil {
		if err := s.spec.ClearRelaySettings(home, false, true, ds.RelayPrevModel); err != nil {
			return err
		}
		ds.RelaySetModel = false
		ds.RelayPrevModel = ""
		return s.saveDiskState(home, *ds)
	}
	return nil
}

// WithModelLock 让配置更新与账号和中转切换共用状态锁。
func (s *Store) WithModelLock(home string, fn func() error) error { return s.withStateLock(home, fn) }

// changeRelayModel 由已持有状态锁的写入路径调用。
func (s *Store) changeRelayModel(home, previousName, current string, commit func() error) error {
	if s.spec.WithRelayModel == nil {
		return commit()
	}
	previous, _ := s.readRelayRecord(home, previousName)
	return s.spec.WithRelayModel(home, strings.TrimSpace(previous.Model), current, commit)
}

// SetRelayDefaultModel 修改当前生效中转的默认模型；未启用中转时返回 false。
func (s *Store) SetRelayDefaultModel(_ context.Context, home, model string) (bool, error) {
	var active bool
	err := s.withStateLock(home, func() error {
		snap := s.readStateLocked(home)
		name := snap.ds.CurrentRelay
		if name == "" {
			return nil
		}
		model = strings.TrimSpace(model)
		if err := accounts.ValidRelayModel(model); err != nil {
			active = true
			return err
		}
		rec, ok := s.readRelayRecord(home, name)
		if !ok {
			return nil
		}
		active = true
		if s.spec.CheckRelaySettings != nil {
			if err := s.spec.CheckRelaySettings(home); err != nil {
				return err
			}
		}
		return s.changeRelayModel(home, name, model, func() error {
			rec.Model = model
			if err := s.writeRelayRecord(home, rec); err != nil {
				return err
			}
			return s.syncActiveRelayModelLocked(home, &snap.ds, rec.Model)
		})
	})
	return active, err
}

// ReadModelCatalog 读取生效中转的模型目录；未启用中转时 Relay 为空。
func (s *Store) ReadModelCatalog(ctx context.Context, home string) (accounts.ModelCatalog, error) {
	out := accounts.ModelCatalog{Models: []accounts.RelayModel{}}
	name := s.CurrentRelay(home)
	if name == "" {
		return out, nil
	}
	rec, ok := s.readRelayRecord(home, name)
	if !ok {
		return out, nil
	}
	out.Relay = name
	out.Model = strings.TrimSpace(rec.Model)
	key, err := accounts.ReadKeyFile(s.RelayKeyPath(home, name))
	if err != nil || key == "" {
		return out, nil
	}
	base := cmp.Or(strings.TrimSpace(rec.BaseURL), s.spec.DefaultRelayBaseURL)
	if accounts.ValidBaseURL(base) != nil || s.spec.FetchModels == nil {
		return out, nil
	}
	if models, err := s.spec.FetchModels(ctx, base, key); err == nil {
		out.Models = models
	}
	return out, nil
}

// SaveRelay 添加或修改一个中转。
func (h *Host) SaveRelay(ctx context.Context, in accounts.RelayInput) error {
	in.BaseURL = strings.TrimSpace(in.BaseURL)
	in.Key = strings.TrimSpace(in.Key)
	in.Model = strings.TrimSpace(in.Model)
	if err := h.Store.validRelay(in); err != nil {
		return err
	}
	_, done, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	return h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		existing := slices.IndexFunc(snap.Relays, func(r accounts.Relay) bool { return r.Name == in.Name }) >= 0
		switch {
		case in.Create && snap.taken[in.Name]:
			return locales.Err("errRelayNameTaken")
		case in.Create && in.Key == "":
			return locales.Err("errRelayKeyRequired")
		case !in.Create && !existing:
			return accounts.ErrRelayMissing
		}
		if snap.ds.CurrentRelay == in.Name && h.Store.spec.CheckRelaySettings != nil {
			if err := h.Store.spec.CheckRelaySettings(h.Home); err != nil {
				return err
			}
		}
		save := func() error {
			if in.Key != "" {
				kp := h.Store.RelayKeyPath(h.Home, in.Name)
				if err := atomicfile.Write(kp, []byte(in.Key+"\n"), 0o600); err != nil {
					return locales.Err("errRelayWrite", "path", kp)
				}
			}
			rec := RelayRecord{Name: in.Name, BaseURL: in.BaseURL, Model: in.Model}
			if err := h.Store.writeRelayRecord(h.Home, rec); err != nil {
				return err
			}
			if snap.ds.CurrentRelay == in.Name {
				return h.Store.syncActiveRelayModelLocked(h.Home, &snap.ds, rec.Model)
			}
			return nil
		}
		if snap.ds.CurrentRelay == in.Name {
			return h.Store.changeRelayModel(h.Home, in.Name, in.Model, save)
		}
		return save()
	})
}

// RemoveRelay 删除一个未在使用中的中转。
func (h *Host) RemoveRelay(ctx context.Context, name string) error {
	_, done, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	return h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		i := slices.IndexFunc(snap.Relays, func(r accounts.Relay) bool { return r.Name == name })
		switch {
		case i < 0:
			return accounts.ErrRelayMissing
		case snap.Relays[i].Current:
			return accounts.ErrRelayInUse
		}
		for _, p := range []string{h.Store.RelayConfigPath(h.Home, name), h.Store.RelayKeyPath(h.Home, name)} {
			if !accounts.Removed(p) {
				return locales.Err("errRelayWrite", "path", p)
			}
		}
		return nil
	})
}

// RelayModels 拉取中转上游的可用模型列表。
func (h *Host) RelayModels(ctx context.Context, q accounts.ModelsQuery) ([]accounts.RelayModel, error) {
	q.BaseURL = strings.TrimSpace(q.BaseURL)
	q.Key = strings.TrimSpace(q.Key)
	q.Name = strings.TrimSpace(q.Name)
	if q.Name != "" && !ValidAccountName(q.Name) {
		return nil, accounts.ErrRelayMissing
	}
	if q.BaseURL == "" && q.Name != "" {
		if rec, ok := h.Store.readRelayRecord(h.Home, q.Name); ok {
			q.BaseURL = strings.TrimSpace(rec.BaseURL)
		}
	}
	base := cmp.Or(q.BaseURL, h.Store.spec.DefaultRelayBaseURL)
	if err := accounts.ValidBaseURL(base); err != nil {
		return nil, err
	}
	key := q.Key
	if key == "" {
		if q.Name == "" {
			return nil, locales.Err("errModelsNoKey")
		}
		var err error
		key, err = accounts.ReadKeyFile(h.Store.RelayKeyPath(h.Home, q.Name))
		if err != nil || key == "" {
			return nil, locales.Err("errModelsNoKey")
		}
	}
	return h.Store.spec.FetchModels(ctx, base, key)
}

func (s *Store) isReservedRelayName(name string) bool {
	return name == s.spec.Builtin || name == acctlog.FirstSlot(s.spec.Builtin)
}

func (s *Store) validRelay(in accounts.RelayInput) error {
	if !ValidAccountName(in.Name) || s.isReservedRelayName(in.Name) {
		return s.spec.RelayNameErr
	}
	if in.BaseURL != "" {
		if err := accounts.ValidBaseURL(in.BaseURL); err != nil {
			return err
		}
	}
	if strings.ContainsAny(in.Key, " \t\r\n") {
		return locales.Err("errRelayKey")
	}
	return accounts.ValidRelayModel(in.Model)
}

func (s *Store) listRelayNames(home string) []string {
	entries, err := os.ReadDir(s.RelaysDir(home))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if ok && ValidAccountName(name) && !s.isReservedRelayName(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (s *Store) readRelayRecord(home, name string) (RelayRecord, bool) {
	if !ValidAccountName(name) || s.isReservedRelayName(name) {
		return RelayRecord{}, false
	}
	data, err := os.ReadFile(s.RelayConfigPath(home, name))
	if err != nil {
		return RelayRecord{}, false
	}
	var rec RelayRecord
	if json.Unmarshal(data, &rec) != nil {
		return RelayRecord{}, false
	}
	rec.Name = name
	return rec, true
}

func (s *Store) writeRelayRecord(home string, rec RelayRecord) error {
	path := s.RelayConfigPath(home, rec.Name)
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicfile.Write(path, append(data, '\n'), 0o600); err != nil {
		return locales.Err("errRelayWrite", "path", path)
	}
	return nil
}

func (s *Store) loadRelays(home string, names []string, active string) []accounts.Relay {
	out := make([]accounts.Relay, 0, len(names))
	for _, name := range names {
		rec, _ := s.readRelayRecord(home, name)
		info, err := os.Stat(s.RelayKeyPath(home, name))
		hasKey := err == nil && info.Mode().IsRegular() && info.Size() > 0
		out = append(out, accounts.Relay{
			Name:        name,
			BaseURL:     rec.BaseURL,
			Model:       rec.Model,
			HasKey:      hasKey,
			KeyEditable: true,
			Current:     name == active,
		})
	}
	return out
}

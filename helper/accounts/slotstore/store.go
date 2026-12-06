// Package slotstore 实现基于单文件 0600 凭据副本槽位、SHA-256 指纹、flock 状态锁、中转配置与双槽额度缓存的
// 共享账号状态机，供 Antigravity（helper/accounts/agy）与 Codex（helper/accounts/codex）共用。
package slotstore

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/locales"
)

var accountNamePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$`)

// ValidAccountName 校验账号或中转名称格式（小写字母、数字与连字符，首尾为字母或数字，最长 32 字符）。
func ValidAccountName(name string) bool { return accountNamePattern.MatchString(name) }

// PlanKey 取指纹前 16 位十六进制字符作为套餐与额度槽位键。
func PlanKey(fp string) string {
	if len(fp) > 16 {
		return fp[:16]
	}
	return fp
}

// CredInfo 描述活跃凭据文件的安全摘要（不含任何令牌或密钥原文）。
type CredInfo struct {
	Valid         bool
	QuotaEligible bool
	AuthMode      string
	DisplayName   string
	DefaultPlan   string
}

// Spec 定义单引擎在磁盘布局、文案键名、凭据检查、配置钩子与进程扫描上的差异。
type Spec struct {
	StateRelDir     string
	LockFile        string
	SlotsDir        string
	SlotExt         string
	Builtin         string
	QuotaPrefix     string
	Subscription    string
	DefaultPlan     string
	DefaultDisplay  string
	TrimFingerprint bool

	RelayNameErr     error
	AccountInUseErr  error
	LoginMissingErr  error
	BlockedElsewhere func(others, othersBusy int) locales.Msg
	BlockedBoth      func(apps []locales.Msg, count, busy, others, othersBusy int) locales.Msg

	DefaultRelayBaseURL string
	RelayKeyEnv         string
	RelayBaseURLEnv     string
	FetchModels         func(ctx context.Context, baseURL, key string) ([]accounts.RelayModel, error)

	ActiveCredPath func(home string) string
	InspectCred    func(home string) CredInfo
	MetaDefaults   func(authMode string) (displayName, planLabel string)

	CheckRelaySettings  func(home string) error
	EnableRelaySettings func(home, model string, recordPrev bool) (prevModel string, setModel bool, err error)
	ClearRelaySettings  func(home string, clearMode, clearModel bool, prevModel string) error
	OnAuthChanged       func(home string)

	ScanProcs func(home string) []accounts.Proc
}

// SavedMeta 是持久化在 state.json 里的账号元数据（不含凭据原文）。
type SavedMeta struct {
	DisplayName string `json:"displayName,omitempty"`
	Email       string `json:"email,omitempty"`
	AuthMode    string `json:"authMode,omitempty"`
}

// DiskState 是持久化在 state.json 里的槽位与中转状态，字段与老版本 100% 兼容。
type DiskState struct {
	Current        string               `json:"current,omitempty"`
	CurrentRelay   string               `json:"currentRelay,omitempty"`
	PendingLogin   string               `json:"pendingLogin,omitempty"`
	PrevAccount    string               `json:"prevAccount,omitempty"`
	PrevRelay      string               `json:"prevRelay,omitempty"`
	RelaySetMode   bool                 `json:"relaySetMode,omitempty"`
	RelaySetModel  bool                 `json:"relaySetModel,omitempty"`
	RelayPrevModel string               `json:"relayPrevModel,omitempty"`
	Accounts       map[string]SavedMeta `json:"accounts,omitempty"`
	Plans          map[string]string    `json:"plans,omitempty"`
}

// Store 持有一个引擎的规格与进程内锁，同时实现 accounts.RelayProvider。
type Store struct {
	spec     Spec
	changing sync.Mutex
	quotaMu  sync.Mutex
}

// New 按 spec 创建槽位存储实例。
func New(spec Spec) *Store {
	if spec.LockFile == "" {
		spec.LockFile = "state.lock"
	}
	if spec.QuotaPrefix == "" {
		spec.QuotaPrefix = spec.Builtin
	}
	if spec.AccountInUseErr == nil {
		spec.AccountInUseErr = locales.Err("errAgyAccountInUse")
	}
	if spec.LoginMissingErr == nil {
		spec.LoginMissingErr = locales.Err("errLoginFailed")
	}
	return &Store{spec: spec}
}

// Host 是指定家目录上的账号与中转操作入口，负责闸门、进程阻断与文件槽位状态机。
type Host struct {
	Store   *Store
	Home    string
	Lang    string
	Package string
	Gate    *accounts.Gate
	Wait    time.Duration
	EndIdle func()
}

// FreeName 挑第一个不在 taken 里的账号名（builtin、builtin-b……）。
func (s *Store) FreeName(taken map[string]bool) string {
	return accounts.FreeNameWith(s.spec.Builtin, taken)
}

// StateDir 返回 home 下的状态根目录。
func (s *Store) StateDir(home string) string { return filepath.Join(home, s.spec.StateRelDir) }

// StateFilePath 返回 state.json 路径。
func (s *Store) StateFilePath(home string) string {
	return filepath.Join(s.StateDir(home), "state.json")
}

// SlotsDirPath 返回归档凭据槽位目录。
func (s *Store) SlotsDirPath(home string) string {
	return filepath.Join(s.StateDir(home), s.spec.SlotsDir)
}

// SlotPath 返回账号 name 的归档凭据路径。
func (s *Store) SlotPath(home, name string) string {
	return filepath.Join(s.SlotsDirPath(home), name+s.spec.SlotExt)
}

// FileFingerprint 计算文件内容的 SHA-256 十六进制指纹，绝不返回原文。
func (s *Store) FileFingerprint(path string) (string, bool) {
	if s.spec.TrimFingerprint {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", false
		}
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) == 0 {
			return "", false
		}
		sum := sha256.Sum256(trimmed)
		return hex.EncodeToString(sum[:]), true
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil || n == 0 {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

// LoadDiskState 读取 state.json；不存在或损坏时返回初始化好的空状态。
func (s *Store) LoadDiskState(home string) DiskState {
	var ds DiskState
	if data, err := os.ReadFile(s.StateFilePath(home)); err == nil {
		_ = json.Unmarshal(data, &ds)
	}
	if ds.Accounts == nil {
		ds.Accounts = map[string]SavedMeta{}
	}
	return ds
}

func (s *Store) saveDiskState(home string, ds DiskState) error {
	data, err := json.MarshalIndent(ds, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(s.StateFilePath(home), append(data, '\n'), 0o600)
}

func (s *Store) lockState(home string) (func(), error) {
	path := filepath.Join(s.StateDir(home), s.spec.LockFile)
	writeErr := locales.Err("errRelayWrite", "path", path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, writeErr
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, writeErr
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, writeErr
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func (s *Store) withFileLock(home string, fn func() error) error {
	unlock, err := s.lockState(home)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

func (s *Store) withStateLock(home string, fn func() error) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	return s.withFileLock(home, fn)
}

func (h *Host) begin(ctx context.Context) (context.Context, func(), error) {
	ctx, leave, err := h.Gate.Enter(ctx)
	if err != nil {
		return nil, nil, err
	}
	h.Store.changing.Lock()
	return ctx, func() {
		h.Store.changing.Unlock()
		leave()
	}, nil
}

func (s *Store) inspectActiveCred(home string) (fp string, info CredInfo) {
	path := s.spec.ActiveCredPath(home)
	if s.spec.InspectCred != nil {
		info = s.spec.InspectCred(home)
		if !info.Valid {
			return "", info
		}
		var ok bool
		fp, ok = s.FileFingerprint(path)
		if !ok {
			info.Valid = false
			info.QuotaEligible = false
			return "", info
		}
		return fp, info
	}
	var ok bool
	fp, ok = s.FileFingerprint(path)
	if !ok {
		return "", CredInfo{}
	}
	return fp, CredInfo{
		Valid:         true,
		QuotaEligible: true,
		DisplayName:   s.spec.DefaultDisplay,
		DefaultPlan:   s.spec.DefaultPlan,
	}
}

func (s *Store) metaDefaults(authMode string) (display, plan string) {
	if s.spec.MetaDefaults != nil {
		d, p := s.spec.MetaDefaults(authMode)
		return cmp.Or(d, s.spec.DefaultDisplay), cmp.Or(p, s.spec.DefaultPlan)
	}
	return s.spec.DefaultDisplay, s.spec.DefaultPlan
}

func (s *Store) makeAccount(name string, meta SavedMeta, plan string, current, parked bool) accounts.Account {
	defDisplay, defPlan := s.metaDefaults(meta.AuthMode)
	return accounts.Account{
		Name:         name,
		Email:        meta.Email,
		DisplayName:  cmp.Or(meta.DisplayName, defDisplay),
		Subscription: s.spec.Subscription,
		Plan:         cmp.Or(plan, defPlan),
		Current:      current,
		Parked:       parked,
	}
}

type stateSnapshot struct {
	accounts.State
	ds    DiskState
	taken map[string]bool
	slots map[string]string // name -> sha256 hex
}

func (s *Store) readSlots(home string) map[string]string {
	entries, err := os.ReadDir(s.SlotsDirPath(home))
	if err != nil {
		return map[string]string{}
	}
	slots := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name, ok := strings.CutSuffix(e.Name(), s.spec.SlotExt)
		if !ok || !ValidAccountName(name) {
			continue
		}
		if fp, ok := s.FileFingerprint(filepath.Join(s.SlotsDirPath(home), e.Name())); ok {
			slots[name] = fp
		}
	}
	return slots
}

func matchSlot(fp, preferred string, slots map[string]string) string {
	if preferred != "" && slots[preferred] == fp {
		return preferred
	}
	var names []string
	for name, sfp := range slots {
		if sfp == fp {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

func (s *Store) readStateLocked(home string) stateSnapshot {
	ds := s.LoadDiskState(home)
	slots := s.readSlots(home)
	relayNames := s.listRelayNames(home)
	taken := make(map[string]bool, len(slots)+len(relayNames))
	for name := range slots {
		taken[name] = true
	}
	for _, name := range relayNames {
		taken[name] = true
	}
	activeRelay := ""
	if slices.Contains(relayNames, ds.CurrentRelay) {
		activeRelay = ds.CurrentRelay
	}
	if activeRelay == "" {
		s.syncRefreshedCredLocked(home, &ds, slots)
	}
	relays := s.loadRelays(home, relayNames, activeRelay)
	cur, list := s.buildAccountList(home, ds, slots, activeRelay != "")
	return stateSnapshot{
		State: accounts.State{
			Current:  cur,
			Accounts: list,
			Procs:    []accounts.Proc{},
			Relays:   relays,
		},
		ds:    ds,
		taken: taken,
		slots: slots,
	}
}

func (s *Store) buildAccountList(home string, ds DiskState, slots map[string]string, onRelay bool) (*accounts.Account, []accounts.Account) {
	var cur *accounts.Account
	if !onRelay {
		if fp, info := s.inspectActiveCred(home); info.Valid {
			plan := ds.Plans[PlanKey(fp)]
			if matched := matchSlot(fp, ds.Current, slots); matched != "" {
				meta := ds.Accounts[matched]
				if meta.AuthMode == "" {
					meta.AuthMode = info.AuthMode
				}
				live := s.makeAccount(matched, meta, plan, true, true)
				cur = &live
			} else {
				defDisplay, defPlan := s.metaDefaults(info.AuthMode)
				live := accounts.Account{
					Name:         "",
					DisplayName:  cmp.Or(info.DisplayName, defDisplay),
					Subscription: s.spec.Subscription,
					Plan:         cmp.Or(plan, info.DefaultPlan, defPlan),
					Current:      true,
				}
				cur = &live
			}
		}
	}
	var saved []accounts.Account
	for name, sfp := range slots {
		if cur != nil && cur.Name == name {
			continue
		}
		saved = append(saved, s.makeAccount(name, ds.Accounts[name], ds.Plans[PlanKey(sfp)], false, true))
	}
	slices.SortStableFunc(saved, func(a, b accounts.Account) int {
		return strings.Compare(strings.ToLower(a.Title()), strings.ToLower(b.Title()))
	})
	out := []accounts.Account{}
	if cur != nil {
		out = append(out, *cur)
	}
	out = append(out, saved...)
	return cur, out
}

// syncRefreshedCredLocked 在活跃凭据被引擎自动刷新后保留原账号身份：覆盖原槽位并迁移套餐键与额度槽位。
func (s *Store) syncRefreshedCredLocked(home string, ds *DiskState, slots map[string]string) {
	if ds.Current == "" || ds.PendingLogin != "" {
		return
	}
	oldFP, hasSlot := slots[ds.Current]
	if !hasSlot {
		return
	}
	fp, info := s.inspectActiveCred(home)
	if !info.Valid || matchSlot(fp, ds.Current, slots) != "" {
		return
	}
	data, err := os.ReadFile(s.spec.ActiveCredPath(home))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return
	}
	if err := atomicfile.Write(s.SlotPath(home, ds.Current), data, 0o600); err != nil {
		return
	}
	slots[ds.Current] = fp
	oldKey, newKey := PlanKey(oldFP), PlanKey(fp)
	if plan := ds.Plans[oldKey]; plan != "" && oldKey != newKey {
		if ds.Plans == nil {
			ds.Plans = map[string]string{}
		}
		ds.Plans[newKey] = plan
		delete(ds.Plans, oldKey)
		_ = s.saveDiskState(home, *ds)
	}
	s.migrateQuotaSlot(home, oldFP, fp)
	s.syncQuotaCache(home)
}

// SaveCurrentMeta 将上游报出的真实邮箱与套餐名按活跃凭据指纹持久化到 state.json。
func (s *Store) SaveCurrentMeta(home, email, plan string) {
	email = strings.TrimSpace(email)
	plan = strings.TrimSpace(plan)
	if home == "" || (email == "" && plan == "") {
		return
	}
	ds := s.LoadDiskState(home)
	if s.activeRelayFromState(home, ds) != "" {
		return
	}
	fp, ok := s.FileFingerprint(s.spec.ActiveCredPath(home))
	if !ok {
		return
	}
	key := PlanKey(fp)
	if (plan == "" || ds.Plans[key] == plan) && (email == "" || ds.Current == "" || ds.Accounts[ds.Current].Email == email) {
		return
	}
	_ = s.withStateLock(home, func() error {
		cur := s.LoadDiskState(home)
		if s.activeRelayFromState(home, cur) != "" {
			return nil
		}
		changed := false
		if plan != "" && cur.Plans[key] != plan {
			if cur.Plans == nil {
				cur.Plans = map[string]string{}
			}
			cur.Plans[key] = plan
			changed = true
		}
		if email != "" && cur.Current != "" {
			if cur.Accounts == nil {
				cur.Accounts = map[string]SavedMeta{}
			}
			meta := cur.Accounts[cur.Current]
			if meta.Email != email {
				meta.Email = email
				cur.Accounts[cur.Current] = meta
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return s.saveDiskState(home, cur)
	})
}

// List 列出当前主机上的账号、中转、运行中进程与换号阻碍。
func (h *Host) List(_ context.Context) (accounts.State, error) {
	procs := h.Procs()
	var snap stateSnapshot
	if err := h.Store.withFileLock(h.Home, func() error {
		snap = h.Store.readStateLocked(h.Home)
		return nil
	}); err != nil {
		return accounts.State{}, err
	}
	if procs != nil {
		snap.Procs = procs
	}
	if b := h.Store.Blocker(procs, h.Package); b.Key != "" {
		snap.Blocker = b.In(h.Lang)
	}
	return snap.State, nil
}

// Save 将当前未命名的活跃登录归档为一个新账号名；未登录时返回空串。
func (h *Host) Save(ctx context.Context) (string, error) {
	_, done, err := h.begin(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	var name string
	err = h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		if snap.Current == nil {
			return nil
		}
		if snap.Current.Name != "" {
			name = snap.Current.Name
			return nil
		}
		var err error
		name, err = h.Store.archiveActiveCredLocked(h.Home, &snap, "")
		return err
	})
	return name, err
}

func (s *Store) archiveActiveCredLocked(home string, snap *stateSnapshot, preferred string) (string, error) {
	fp, info := s.inspectActiveCred(home)
	if !info.Valid {
		return "", nil
	}
	if matched := matchSlot(fp, snap.ds.Current, snap.slots); matched != "" {
		snap.ds.Current = matched
		_ = s.saveDiskState(home, snap.ds)
		return matched, nil
	}
	data, err := os.ReadFile(s.spec.ActiveCredPath(home))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return "", err
	}
	name := preferred
	if name == "" || snap.taken[name] {
		name = s.FreeName(snap.taken)
	}
	if err := atomicfile.Write(s.SlotPath(home, name), data, 0o600); err != nil {
		return "", err
	}
	snap.taken[name] = true
	snap.slots[name] = fp
	if snap.ds.Accounts == nil {
		snap.ds.Accounts = map[string]SavedMeta{}
	}
	if _, exists := snap.ds.Accounts[name]; !exists {
		defDisplay, _ := s.metaDefaults(info.AuthMode)
		snap.ds.Accounts[name] = SavedMeta{
			DisplayName: cmp.Or(info.DisplayName, defDisplay),
			AuthMode:    info.AuthMode,
		}
	}
	snap.ds.Current = name
	if err := s.saveDiskState(home, snap.ds); err != nil {
		return "", err
	}
	return name, nil
}

// Switch 切换到已保存的账号或中转 name。
func (h *Host) Switch(ctx context.Context, name string) error {
	if name == "" {
		return accounts.ErrMissing
	}
	ctx, done, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	if err := h.waitAndCheckIdle(ctx); err != nil {
		return err
	}
	return h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		_, isAcct := snap.slots[name]
		relayIdx := slices.IndexFunc(snap.Relays, func(r accounts.Relay) bool { return r.Name == name })
		if !isAcct && relayIdx < 0 {
			return accounts.ErrMissing
		}
		if _, err := h.Store.archiveActiveCredLocked(h.Home, &snap, ""); err != nil {
			return err
		}
		if isAcct {
			return h.Store.activateAccountLocked(h.Home, name, &snap.ds)
		}
		return h.Store.activateRelayLocked(h.Home, snap.Relays[relayIdx], &snap.ds)
	})
}

func (s *Store) activateAccountLocked(home, name string, ds *DiskState) error {
	data, err := os.ReadFile(s.SlotPath(home, name))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return accounts.ErrMissing
		}
		return err
	}
	if err := atomicfile.Write(s.spec.ActiveCredPath(home), data, 0o600); err != nil {
		return err
	}
	if s.spec.ClearRelaySettings != nil {
		if err := s.spec.ClearRelaySettings(home, ds.RelaySetMode, ds.RelaySetModel, ds.RelayPrevModel); err != nil {
			return err
		}
	}
	ds.Current = name
	ds.CurrentRelay = ""
	ds.PendingLogin = ""
	ds.PrevAccount = ""
	ds.PrevRelay = ""
	ds.RelaySetMode = false
	ds.RelaySetModel = false
	ds.RelayPrevModel = ""
	if err := s.saveDiskState(home, *ds); err != nil {
		return err
	}
	if s.spec.OnAuthChanged != nil {
		s.spec.OnAuthChanged(home)
	}
	s.syncQuotaCache(home)
	return nil
}

func (s *Store) activateRelayLocked(home string, r accounts.Relay, ds *DiskState) error {
	if s.spec.CheckRelaySettings != nil {
		if err := s.spec.CheckRelaySettings(home); err != nil {
			return err
		}
	}
	activePath := s.spec.ActiveCredPath(home)
	if !accounts.Removed(activePath) {
		return locales.Err("errRelayWrite", "path", activePath)
	}
	if s.spec.EnableRelaySettings != nil {
		prevModel, setModel, err := s.spec.EnableRelaySettings(home, r.Model, !ds.RelaySetModel)
		if err != nil {
			return err
		}
		ds.RelaySetMode = true
		if setModel {
			if !ds.RelaySetModel {
				ds.RelayPrevModel = prevModel
			}
			ds.RelaySetModel = true
		}
	}
	ds.Current = ""
	ds.CurrentRelay = r.Name
	ds.PendingLogin = ""
	ds.PrevAccount = ""
	ds.PrevRelay = ""
	if err := s.saveDiskState(home, *ds); err != nil {
		return err
	}
	if s.spec.OnAuthChanged != nil {
		s.spec.OnAuthChanged(home)
	}
	s.syncQuotaCache(home)
	return nil
}

// PrepareLogin 为登录新账号做准备：归档在用凭据、移走活跃凭据、清除中转，返回新账号将使用的名字。
func (h *Host) PrepareLogin(ctx context.Context) (string, error) {
	ctx, done, err := h.begin(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	if err := h.waitAndCheckIdle(ctx); err != nil {
		return "", err
	}
	var name string
	err = h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		archived, err := h.Store.archiveActiveCredLocked(h.Home, &snap, "")
		if err != nil {
			return err
		}
		prevAcct := cmp.Or(archived, snap.ds.Current)
		prevRelay := h.Store.activeRelayFromState(h.Home, snap.ds)
		if h.Store.spec.CheckRelaySettings != nil && (snap.ds.RelaySetMode || snap.ds.RelaySetModel) {
			if err := h.Store.spec.CheckRelaySettings(h.Home); err != nil {
				return err
			}
		}
		activePath := h.Store.spec.ActiveCredPath(h.Home)
		origCred, readErr := os.ReadFile(activePath)
		hadCred := readErr == nil
		restoreCred := func() {
			if hadCred {
				_ = atomicfile.Write(activePath, origCred, 0o600)
			}
		}
		if !accounts.Removed(activePath) {
			return locales.Err("errRelayWrite", "path", activePath)
		}
		if h.Store.spec.ClearRelaySettings != nil {
			if err := h.Store.spec.ClearRelaySettings(h.Home, snap.ds.RelaySetMode, snap.ds.RelaySetModel, snap.ds.RelayPrevModel); err != nil {
				restoreCred()
				return err
			}
		}
		name = h.Store.FreeName(snap.taken)
		snap.ds.Current = ""
		snap.ds.CurrentRelay = ""
		snap.ds.PendingLogin = name
		snap.ds.PrevAccount = prevAcct
		snap.ds.PrevRelay = prevRelay
		snap.ds.RelaySetMode = false
		snap.ds.RelaySetModel = false
		snap.ds.RelayPrevModel = ""
		if err := h.Store.saveDiskState(h.Home, snap.ds); err != nil {
			restoreCred()
			return err
		}
		if h.Store.spec.OnAuthChanged != nil {
			h.Store.spec.OnAuthChanged(h.Home)
		}
		h.Store.syncQuotaCache(h.Home)
		return nil
	})
	return name, err
}

// RestorePendingLogin 在登录取消或失败且未生成新凭据时，恢复登录前活跃的账号或中转。
func (h *Host) RestorePendingLogin() {
	_ = h.Store.withStateLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		if snap.ds.PendingLogin == "" {
			return nil
		}
		if _, info := h.Store.inspectActiveCred(h.Home); info.Valid {
			return nil
		}
		prevAcct, prevRelay := snap.ds.PrevAccount, snap.ds.PrevRelay
		snap.ds.PendingLogin = ""
		snap.ds.PrevAccount = ""
		snap.ds.PrevRelay = ""
		if prevRelay != "" {
			if idx := slices.IndexFunc(snap.Relays, func(r accounts.Relay) bool { return r.Name == prevRelay }); idx >= 0 {
				return h.Store.activateRelayLocked(h.Home, snap.Relays[idx], &snap.ds)
			}
		}
		if prevAcct != "" {
			if _, ok := snap.slots[prevAcct]; ok {
				return h.Store.activateAccountLocked(h.Home, prevAcct, &snap.ds)
			}
		}
		return h.Store.saveDiskState(h.Home, snap.ds)
	})
}

// FinishLogin 归档登录刚生成的活跃凭据并清理挂起状态。
func (h *Host) FinishLogin(ctx context.Context, preferred string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	_, done, err := h.begin(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	var name string
	err = h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		if _, info := h.Store.inspectActiveCred(h.Home); !info.Valid {
			return h.Store.spec.LoginMissingErr
		}
		archived, err := h.Store.archiveActiveCredLocked(h.Home, &snap, cmp.Or(preferred, snap.ds.PendingLogin))
		if err != nil {
			return err
		}
		if archived == "" {
			return h.Store.spec.LoginMissingErr
		}
		snap.ds.Current = archived
		snap.ds.CurrentRelay = ""
		snap.ds.PendingLogin = ""
		snap.ds.PrevAccount = ""
		snap.ds.PrevRelay = ""
		if err := h.Store.saveDiskState(h.Home, snap.ds); err != nil {
			return err
		}
		if h.Store.spec.OnAuthChanged != nil {
			h.Store.spec.OnAuthChanged(h.Home)
		}
		h.Store.syncQuotaCache(h.Home)
		name = archived
		return nil
	})
	return name, err
}

// Logout 退出当前活跃的登录或中转，移除活跃凭据并恢复中转前的配置。
func (h *Host) Logout(ctx context.Context) error {
	ctx, done, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	if err := h.waitAndCheckIdle(ctx); err != nil {
		return err
	}
	return h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		activePath := h.Store.spec.ActiveCredPath(h.Home)
		if !accounts.Removed(activePath) {
			return locales.Err("errRelayWrite", "path", activePath)
		}
		if h.Store.spec.ClearRelaySettings != nil {
			if err := h.Store.spec.ClearRelaySettings(h.Home, snap.ds.RelaySetMode, snap.ds.RelaySetModel, snap.ds.RelayPrevModel); err != nil {
				return err
			}
		}
		snap.ds.Current = ""
		snap.ds.CurrentRelay = ""
		snap.ds.PendingLogin = ""
		snap.ds.PrevAccount = ""
		snap.ds.PrevRelay = ""
		snap.ds.RelaySetMode = false
		snap.ds.RelaySetModel = false
		snap.ds.RelayPrevModel = ""
		if err := h.Store.saveDiskState(h.Home, snap.ds); err != nil {
			return err
		}
		if h.Store.spec.OnAuthChanged != nil {
			h.Store.spec.OnAuthChanged(h.Home)
		}
		h.Store.syncQuotaCache(h.Home)
		return nil
	})
}

// Remove 删除一个未在使用中的已保存账号。
func (h *Host) Remove(ctx context.Context, name string) error {
	if !ValidAccountName(name) {
		return accounts.ErrMissing
	}
	_, done, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	return h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		if _, ok := snap.slots[name]; !ok {
			return accounts.ErrMissing
		}
		if snap.Current != nil && snap.Current.Name == name {
			return h.Store.spec.AccountInUseErr
		}
		slot := h.Store.SlotPath(h.Home, name)
		if !accounts.Removed(slot) {
			return locales.Err("errRelayWrite", "path", slot)
		}
		delete(snap.ds.Accounts, name)
		if snap.ds.Current == name {
			snap.ds.Current = ""
		}
		return h.Store.saveDiskState(h.Home, snap.ds)
	})
}

// ---------- 进程检测与换号阻碍 ----------

type procID struct {
	pid   int
	start string
}

// Procs 返回当前家目录下活跃的本引擎进程列表。
func (h *Host) Procs() []accounts.Proc {
	if h.Store.spec.ScanProcs == nil {
		return nil
	}
	return h.Store.spec.ScanProcs(h.Home)
}

// Blocker 构造挡住换号的本地化提示；无阻碍时 Key 为空。
func (s *Store) Blocker(procs []accounts.Proc, mine string) locales.Msg {
	return accounts.BlockerFor(procs, mine, s.spec.BlockedBoth, s.spec.BlockedElsewhere)
}

func (h *Host) waitAndCheckIdle(ctx context.Context) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	var mine []procID
	for _, p := range h.Procs() {
		if start, _, ok := accounts.ReadProcStat(p.PID); ok && p.Owner == h.Package {
			mine = append(mine, procID{p.PID, start})
		}
	}
	if h.EndIdle != nil {
		h.EndIdle()
	}
	wait := cmp.Or(h.Wait, 8*time.Second)
	deadline := time.Now().Add(wait)
	for worthWaiting(h.Procs(), mine, h.Package) && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(50 * time.Millisecond):
		}
	}
	procs := h.Procs()
	if len(procs) == 0 {
		return nil
	}
	return &accounts.BusyError{
		Blocker: h.Store.Blocker(procs, h.Package),
		Own:     !slices.ContainsFunc(procs, func(p accounts.Proc) bool { return p.Owner != h.Package }),
	}
}

func worthWaiting(procs []accounts.Proc, before []procID, pkg string) bool {
	if slices.ContainsFunc(procs, func(p accounts.Proc) bool { return p.Owner != pkg }) {
		return false
	}
	return len(procs) > 0 || slices.ContainsFunc(before, func(p procID) bool {
		return accounts.ProcAlive(p.pid, p.start)
	})
}

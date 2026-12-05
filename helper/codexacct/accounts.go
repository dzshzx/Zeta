// Package codexacct 管理一台主机上的 OpenAI Codex CLI（codex）账号、ChatGPT OAuth 登录、OpenAI API 中转与订阅额度。
//
// 状态保存在 ~/.local/state/zeta-codex-accounts/：
//   - state.json：当前选中的账号或中转记录（不含任何令牌或密钥）
//   - auths/<name>.json：已归档的 ~/.codex/auth.json 副本（0600），只按字节级 SHA-256 指纹与活跃凭据比对，绝不输出原文
//   - relays/<name>.json 与 relays/<name>-key（0600）：OpenAI API Key 中转配置与密钥
package codexacct

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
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

const (
	// StateRelDir 是 codex 账号与中转状态目录（相对家目录）。
	StateRelDir = ".local/state/zeta-codex-accounts"
	builtin     = "codex"
)

var (
	changing    sync.Mutex
	accountName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$`)
)

func stateDir(home string) string      { return filepath.Join(home, StateRelDir) }
func stateFilePath(home string) string { return filepath.Join(stateDir(home), "state.json") }
func authsDir(home string) string      { return filepath.Join(stateDir(home), "auths") }
func authSlotPath(home, name string) string {
	return filepath.Join(authsDir(home), name+".json")
}

type savedMeta struct {
	DisplayName string   `json:"displayName,omitempty"`
	Email       string   `json:"email,omitempty"`
	AuthMode    AuthMode `json:"authMode,omitempty"`
}

type diskState struct {
	Current      string               `json:"current,omitempty"`
	CurrentRelay string               `json:"currentRelay,omitempty"`
	PendingLogin string               `json:"pendingLogin,omitempty"`
	PrevAccount  string               `json:"prevAccount,omitempty"`
	PrevRelay    string               `json:"prevRelay,omitempty"`
	Accounts     map[string]savedMeta `json:"accounts,omitempty"`
	Plans        map[string]string    `json:"plans,omitempty"`
}

// Host 是一台主机上的 Codex 账号与中转管理器。
type Host struct {
	Home    string
	Lang    string
	Package string
	Wait    time.Duration
	EndIdle func()
	Login   *LoginFlow
}

// NewAccountHost 创建一台主机上的 Codex 账号管理器（对标 agyacct.Host，并直接提供登录流方法）。
func NewAccountHost(home, lang, pkg string, endIdle func()) *Host {
	return &Host{
		Home:    home,
		Lang:    lang,
		Package: pkg,
		EndIdle: endIdle,
		Login:   &LoginFlow{},
	}
}

func (h *Host) loginFlow() *LoginFlow {
	if h.Login == nil {
		h.Login = &LoginFlow{}
	}
	return h.Login
}

// LoginStart 启动 Codex 登录流程。
func (h *Host) LoginStart(ctx context.Context) (any, error) {
	return h.loginFlow().Start(ctx, h)
}

// LoginSubmit 向进行中的 Codex 登录流程提交授权码或回调地址。
func (h *Host) LoginSubmit(ctx context.Context, code string) (any, error) {
	return h.loginFlow().Submit(ctx, h, code)
}

// LoginCancel 取消进行中的 Codex 登录流程。
func (h *Host) LoginCancel() { h.loginFlow().Cancel() }

// LoginActive 判断是否有正在等待输入的 Codex 登录流程。
func (h *Host) LoginActive() bool { return h.loginFlow().Active() }

// FreeName 挑第一个不在 taken 里的账号名：codex、codex-b……
func FreeName(taken map[string]bool) string { return accounts.FreeNameWith(builtin, taken) }

func validAccountName(name string) bool { return accountName.MatchString(name) }

// List 列出这台主机上的 Codex 账号、中转和登录状态。
func (h *Host) List(_ context.Context) (accounts.State, error) {
	unlock, err := lockState(h.Home)
	if err != nil {
		return accounts.State{}, err
	}
	defer unlock()
	st := h.readStateLocked()
	return st.State, nil
}

type stateSnapshot struct {
	accounts.State
	ds    diskState
	taken map[string]bool
	slots map[string]string // name -> sha256 hex
}

func (h *Host) readStateLocked() stateSnapshot {
	ds := loadDiskState(h.Home)
	slots := readAuthSlots(h.Home)
	relayNames := listRelayNames(h.Home)
	taken := map[string]bool{}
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
		h.syncRefreshedAuthLocked(&ds, slots)
	}
	relays := loadRelays(h.Home, relayNames, activeRelay)
	cur, list := buildAccountList(h.Home, ds, slots, activeRelay != "")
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

func buildAccountList(home string, ds diskState, slots map[string]string, onRelay bool) (*accounts.Account, []accounts.Account) {
	var cur *accounts.Account
	if !onRelay {
		status := ReadAuthStatus(home)
		if fp, ok := fileFingerprint(authFilePath(home)); ok && status.LoggedIn {
			plan := ds.Plans[planKey(fp)]
			matched := matchSlot(fp, ds.Current, slots)
			if matched != "" {
				meta := ds.Accounts[matched]
				if meta.AuthMode == AuthNone {
					meta.AuthMode = status.Mode
				}
				live := makeAccount(matched, meta, plan, true, true)
				cur = &live
			} else {
				live := accounts.Account{
					Name:         "",
					DisplayName:  defaultDisplayName(status.Mode),
					Subscription: "codex",
					Plan:         cmp.Or(plan, defaultPlanLabel(status.Mode)),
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
		saved = append(saved, makeAccount(name, ds.Accounts[name], ds.Plans[planKey(sfp)], false, true))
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

func defaultDisplayName(mode AuthMode) string {
	if mode == AuthAPIKey {
		return "OpenAI API Key"
	}
	return "ChatGPT OAuth"
}

func defaultPlanLabel(mode AuthMode) string {
	if mode == AuthAPIKey {
		return "API Key"
	}
	return "Codex"
}

func makeAccount(name string, meta savedMeta, plan string, current, parked bool) accounts.Account {
	return accounts.Account{
		Name:         name,
		Email:        meta.Email,
		DisplayName:  cmp.Or(meta.DisplayName, defaultDisplayName(meta.AuthMode)),
		Subscription: "codex",
		Plan:         cmp.Or(plan, defaultPlanLabel(meta.AuthMode)),
		Current:      current,
		Parked:       parked,
	}
}

func (h *Host) syncRefreshedAuthLocked(ds *diskState, slots map[string]string) {
	if ds.Current == "" || ds.PendingLogin != "" {
		return
	}
	oldFP, hasSlot := slots[ds.Current]
	if !hasSlot {
		return
	}
	activePath := authFilePath(h.Home)
	fp, ok := fileFingerprint(activePath)
	if !ok || matchSlot(fp, ds.Current, slots) != "" {
		return
	}
	data, err := os.ReadFile(activePath)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return
	}
	if err := atomicfile.Write(authSlotPath(h.Home, ds.Current), data, 0o600); err != nil {
		return
	}
	slots[ds.Current] = fp
	oldKey, newKey := planKey(oldFP), planKey(fp)
	if plan := ds.Plans[oldKey]; plan != "" && oldKey != newKey {
		if ds.Plans == nil {
			ds.Plans = map[string]string{}
		}
		ds.Plans[newKey] = plan
		delete(ds.Plans, oldKey)
		_ = saveDiskState(h.Home, *ds)
	}
	migrateQuotaSlot(h.Home, oldFP, fp)
	syncQuotaCache(h.Home)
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

func planKey(fp string) string {
	if len(fp) > 16 {
		return fp[:16]
	}
	return fp
}

func activeRelayFromState(home string, ds diskState) string {
	if ds.CurrentRelay == "" {
		return ""
	}
	if _, ok := readRelayRecord(home, ds.CurrentRelay); !ok {
		return ""
	}
	return ds.CurrentRelay
}

// SaveCurrentMeta 将 account/read 报出的真实邮箱与套餐名按凭据指纹持久化到 state.json。
func SaveCurrentMeta(home, email, plan string) {
	email = strings.TrimSpace(email)
	plan = strings.TrimSpace(plan)
	if home == "" || (email == "" && plan == "") {
		return
	}
	ds := loadDiskState(home)
	if activeRelayFromState(home, ds) != "" {
		return
	}
	fp, ok := fileFingerprint(authFilePath(home))
	if !ok {
		return
	}
	key := planKey(fp)
	_ = withStateLock(home, func() error {
		cur := loadDiskState(home)
		if activeRelayFromState(home, cur) != "" {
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
				cur.Accounts = map[string]savedMeta{}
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
		return saveDiskState(home, cur)
	})
}

func withFileLock(home string, fn func() error) error {
	unlock, err := lockState(home)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

func withStateLock(home string, fn func() error) error {
	changing.Lock()
	defer changing.Unlock()
	return withFileLock(home, fn)
}

// Save 将当前未命名的 Codex 登录归档为一个新账号名（codex、codex-b…）。未登录时返回空串。
func (h *Host) Save(_ context.Context) (string, error) {
	var name string
	err := withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		if snap.Current == nil {
			return nil
		}
		if snap.Current.Name != "" {
			name = snap.Current.Name
			return nil
		}
		var err error
		name, err = h.archiveActiveAuthLocked(&snap, "")
		return err
	})
	return name, err
}

func (h *Host) archiveActiveAuthLocked(snap *stateSnapshot, preferred string) (string, error) {
	activePath := authFilePath(h.Home)
	status := ReadAuthStatus(h.Home)
	fp, ok := fileFingerprint(activePath)
	if !ok || !status.LoggedIn {
		return "", nil
	}
	if matched := matchSlot(fp, snap.ds.Current, snap.slots); matched != "" {
		snap.ds.Current = matched
		_ = saveDiskState(h.Home, snap.ds)
		return matched, nil
	}
	data, err := os.ReadFile(activePath)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return "", err
	}
	name := preferred
	if name == "" || snap.taken[name] {
		name = FreeName(snap.taken)
	}
	if err := atomicfile.Write(authSlotPath(h.Home, name), data, 0o600); err != nil {
		return "", err
	}
	snap.taken[name] = true
	snap.slots[name] = fp
	if snap.ds.Accounts == nil {
		snap.ds.Accounts = map[string]savedMeta{}
	}
	if _, exists := snap.ds.Accounts[name]; !exists {
		snap.ds.Accounts[name] = savedMeta{
			DisplayName: defaultDisplayName(status.Mode),
			AuthMode:    status.Mode,
		}
	}
	snap.ds.Current = name
	if err := saveDiskState(h.Home, snap.ds); err != nil {
		return "", err
	}
	return name, nil
}

// Switch 切换到已保存的 Codex 账号或中转 name。
func (h *Host) Switch(_ context.Context, name string) error {
	if name == "" {
		return accounts.ErrMissing
	}
	if h.EndIdle != nil {
		h.EndIdle()
	}
	return withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		_, isAcct := snap.slots[name]
		relayIdx := slices.IndexFunc(snap.Relays, func(r accounts.Relay) bool { return r.Name == name })
		if !isAcct && relayIdx < 0 {
			return accounts.ErrMissing
		}
		if _, err := h.archiveActiveAuthLocked(&snap, ""); err != nil {
			return err
		}
		if isAcct {
			return h.activateAccountLocked(name, &snap.ds)
		}
		return h.activateRelayLocked(snap.Relays[relayIdx], &snap.ds)
	})
}

func (h *Host) activateAccountLocked(name string, ds *diskState) error {
	data, err := os.ReadFile(authSlotPath(h.Home, name))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return accounts.ErrMissing
		}
		return err
	}
	if err := atomicfile.Write(authFilePath(h.Home), data, 0o600); err != nil {
		return err
	}
	ds.Current = name
	ds.CurrentRelay = ""
	ds.PendingLogin = ""
	ds.PrevAccount = ""
	ds.PrevRelay = ""
	if err := saveDiskState(h.Home, *ds); err != nil {
		return err
	}
	syncQuotaCache(h.Home)
	return nil
}

func (h *Host) activateRelayLocked(r accounts.Relay, ds *diskState) error {
	if !accounts.Removed(authFilePath(h.Home)) {
		return locales.Err("errRelayWrite", "path", authFilePath(h.Home))
	}
	ds.Current = ""
	ds.CurrentRelay = r.Name
	ds.PendingLogin = ""
	ds.PrevAccount = ""
	ds.PrevRelay = ""
	if err := saveDiskState(h.Home, *ds); err != nil {
		return err
	}
	syncQuotaCache(h.Home)
	return nil
}

// PrepareLogin 为登录新 Codex 账号做准备：归档在用凭据、移走活跃 auth.json、清除中转，返回新账号将使用的名字。
func (h *Host) PrepareLogin(_ context.Context) (string, error) {
	if h.EndIdle != nil {
		h.EndIdle()
	}
	var name string
	err := withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		archived, err := h.archiveActiveAuthLocked(&snap, "")
		if err != nil {
			return err
		}
		prevAcct := cmp.Or(archived, snap.ds.Current)
		prevRelay := activeRelayFromState(h.Home, snap.ds)
		if !accounts.Removed(authFilePath(h.Home)) {
			return locales.Err("errRelayWrite", "path", authFilePath(h.Home))
		}
		name = FreeName(snap.taken)
		snap.ds.Current = ""
		snap.ds.CurrentRelay = ""
		snap.ds.PendingLogin = name
		snap.ds.PrevAccount = prevAcct
		snap.ds.PrevRelay = prevRelay
		if err := saveDiskState(h.Home, snap.ds); err != nil {
			return err
		}
		syncQuotaCache(h.Home)
		return nil
	})
	return name, err
}

func (h *Host) restorePendingLogin() {
	_ = withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		if snap.ds.PendingLogin == "" {
			return nil
		}
		if ReadAuthStatus(h.Home).LoggedIn {
			return nil
		}
		prevAcct, prevRelay := snap.ds.PrevAccount, snap.ds.PrevRelay
		snap.ds.PendingLogin = ""
		snap.ds.PrevAccount = ""
		snap.ds.PrevRelay = ""
		if prevAcct != "" {
			if _, ok := snap.slots[prevAcct]; ok {
				return h.activateAccountLocked(prevAcct, &snap.ds)
			}
		}
		if prevRelay != "" {
			if i := slices.IndexFunc(snap.Relays, func(r accounts.Relay) bool { return r.Name == prevRelay }); i >= 0 {
				return h.activateRelayLocked(snap.Relays[i], &snap.ds)
			}
		}
		return saveDiskState(h.Home, snap.ds)
	})
}

func (h *Host) finishLogin(preferred string) (string, error) {
	var name string
	err := withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		if !ReadAuthStatus(h.Home).LoggedIn {
			return locales.Err("errLoginIncomplete")
		}
		var err error
		name, err = h.archiveActiveAuthLocked(&snap, preferred)
		if err != nil {
			return err
		}
		snap.ds.PendingLogin = ""
		snap.ds.PrevAccount = ""
		snap.ds.PrevRelay = ""
		if err := saveDiskState(h.Home, snap.ds); err != nil {
			return err
		}
		syncQuotaCache(h.Home)
		return nil
	})
	return name, err
}

// Remove 删除一个未在使用中的已保存 Codex 账号。
func (h *Host) Remove(_ context.Context, name string) error {
	if !validAccountName(name) {
		return accounts.ErrMissing
	}
	return withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		if _, ok := snap.slots[name]; !ok {
			return accounts.ErrMissing
		}
		if snap.Current != nil && snap.Current.Name == name {
			return locales.Err("errAgyAccountInUse")
		}
		if !accounts.Removed(authSlotPath(h.Home, name)) {
			return locales.Err("errRelayWrite", "path", authSlotPath(h.Home, name))
		}
		delete(snap.ds.Accounts, name)
		return saveDiskState(h.Home, snap.ds)
	})
}

// Logout 退出当前在用的 Codex 登录（移走 ~/.codex/auth.json 并清除中转选中态）。
func (h *Host) Logout(_ context.Context) error {
	if h.EndIdle != nil {
		h.EndIdle()
	}
	return withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		if !accounts.Removed(authFilePath(h.Home)) {
			return locales.Err("errRelayWrite", "path", authFilePath(h.Home))
		}
		snap.ds.Current = ""
		snap.ds.CurrentRelay = ""
		snap.ds.PendingLogin = ""
		snap.ds.PrevAccount = ""
		snap.ds.PrevRelay = ""
		if err := saveDiskState(h.Home, snap.ds); err != nil {
			return err
		}
		syncQuotaCache(h.Home)
		return nil
	})
}

func loadDiskState(home string) diskState {
	data, err := os.ReadFile(stateFilePath(home))
	if err != nil {
		return diskState{}
	}
	var ds diskState
	if json.Unmarshal(data, &ds) != nil {
		return diskState{}
	}
	return ds
}

func saveDiskState(home string, ds diskState) error {
	data, err := json.MarshalIndent(ds, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicfile.Write(stateFilePath(home), data, 0o600)
}

func readAuthSlots(home string) map[string]string {
	entries, err := os.ReadDir(authsDir(home))
	if err != nil {
		return map[string]string{}
	}
	slots := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validAccountName(name) {
			continue
		}
		if fp, ok := fileFingerprint(filepath.Join(authsDir(home), e.Name())); ok {
			slots[name] = fp
		}
	}
	return slots
}

func lockState(home string) (func(), error) {
	dir := stateDir(home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

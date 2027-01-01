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
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

var accountNamePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$`)

// ValidAccountName 校验账号或中转名称格式（小写字母、数字与连字符，首尾为字母或数字，最长 32 字符）。
func ValidAccountName(name string) bool { return accountNamePattern.MatchString(name) }

// PlanKey 取指纹前 16 位十六进制字符作为历史套餐与额度槽位键（也是缺少稳定账号标识时的回退键）。
func PlanKey(fp string) string {
	if len(fp) > 16 {
		return fp[:16]
	}
	return fp
}

// AccountKey 对稳定账号标识做 16 位十六进制 SHA-256 短哈希，作为槽位匹配键、套餐键、额度缓存键与跨机账号 ID。
// 凭据未提供稳定账号标识时回退到完整文件指纹的前 16 位。
func AccountKey(accountID, fileFP string) string {
	if id := strings.TrimSpace(accountID); id != "" {
		sum := sha256.Sum256([]byte(id))
		return hex.EncodeToString(sum[:8])
	}
	return PlanKey(fileFP)
}

// CredInfo 描述凭据文件的安全摘要（不含任何令牌或密钥原文）。
type CredInfo struct {
	Valid         bool
	QuotaEligible bool
	AccountID     string
	Email         string
	AuthMode      string
	DisplayName   string
	DefaultPlan   string
}

// Spec 定义单引擎在磁盘布局、文案键名、凭据检查、配置钩子与进程扫描上的差异。
type Spec struct {
	StateRelDir  string
	LockFile     string
	SlotsDir     string
	SlotExt      string
	Builtin      string
	QuotaPrefix  string
	Subscription string
	// DefaultPlan 是还不知道套餐时占位的套餐名：账号和额度的套餐名是它时带 accounts.PlanUnknown。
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
	RelayAccountID      func(name, baseURL, keyFP string) string
	NonQuotaAccountID   func(accountKey string) string
	FetchModels         func(ctx context.Context, baseURL, key string) ([]accounts.RelayModel, error)

	ActiveCredPath func(home string) string
	ParseCred      func(data []byte) CredInfo
	InspectCred    func(home string) CredInfo
	MetaDefaults   func(authMode string) (displayName, planLabel string)

	WithRelayModel      func(home, previous, current string, commit func() error) error
	CheckRelaySettings  func(home string) error
	EnableRelaySettings func(home, model string, recordPrev bool) (prevModel string, setModel bool, err error)
	ClearRelaySettings  func(home string, clearMode, clearModel bool, prevModel string) error
	// OnAuthChanged 在账号锁里、登录或中转变动后调用，做必须和变动一起完成的事（清缓存）。
	OnAuthChanged func(home string)
	// AfterAuthChanged 在同一次操作放开账号锁之后调用，做耗时的收尾（重启常驻服务），免得挡住别的账号操作；
	// 改登录的操作仍等它做完才开始（见 lockRestart）。期间若 ctx 取消（如核心热交班排空），应立即中止等待。
	AfterAuthChanged func(ctx context.Context, home string)

	ScanProcs func(ctx context.Context, home string) []accounts.Proc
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
	Emails         map[string]string    `json:"emails,omitempty"`
	Plans          map[string]string    `json:"plans,omitempty"`
	LoginEnded     map[string]string    `json:"loginEnded,omitempty"`
}

// Store 持有一个引擎的规格与进程内锁，同时实现 accounts.RelayProvider。
type Store struct {
	spec     Spec
	changing sync.Mutex
	quotaMu  sync.Mutex

	// afterAuth 由 changing 保护：这次持锁期间登录变动过的家目录，放开 changing 后对其做 AfterAuthChanged（见 unlockChanging）
	afterAuth string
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

// FreeName 挑第一个不在 taken 里的账号名（builtin-a、builtin-b……）。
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
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return s.fingerprintBytes(data)
}

func (s *Store) fingerprintBytes(data []byte) (string, bool) {
	if s.spec.TrimFingerprint {
		data = bytes.TrimSpace(data)
	}
	if len(data) == 0 {
		return "", false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), true
}

// ActiveAccountID 返回当前活跃非中转登录的稳定账号身份键；处于中转或未登录时返回空串。
func (s *Store) ActiveAccountID(home string) string {
	ds := s.LoadDiskState(home)
	if s.activeRelayFromState(home, ds) != "" {
		return ""
	}
	ref, info := s.inspectActiveCred(home)
	if !info.Valid {
		return ""
	}
	return ref.key
}

// SlotAccountID 返回归档槽位 name 的稳定账号身份键；槽位不存在或无效时返回空串。
func (s *Store) SlotAccountID(home, name string) string {
	if !ValidAccountName(name) {
		return ""
	}
	ref, info := s.inspectCredFile(s.SlotPath(home, name))
	if !info.Valid {
		return ""
	}
	return ref.key
}

// CurrentAccount 返回当前活跃账号或中转的名字、稳定账号身份键与是否为中转；未登录且未启用中转时均为空。
func (s *Store) CurrentAccount(home string) (name, accountID string, isRelay bool) {
	ds := s.LoadDiskState(home)
	if relay := s.activeRelayFromState(home, ds); relay != "" {
		return relay, "", true
	}
	ref, info := s.inspectActiveCred(home)
	if !info.Valid {
		return "", "", false
	}
	return s.resolveAccountName(home, ds, ref), ref.key, false
}

// CurrentAttribution 返回写入会话与切换归属日志的当前名称、匿名账号键与是否为非订阅目标（中转或非额度凭据）。
func (s *Store) CurrentAttribution(home string) (name, accountID string, isTarget bool) {
	ds := s.LoadDiskState(home)
	if ds.CurrentRelay != "" {
		if rec, ok := s.readRelayRecord(home, ds.CurrentRelay); ok {
			if s.spec.RelayAccountID != nil {
				keyFP, _ := s.FileFingerprint(s.RelayKeyPath(home, ds.CurrentRelay))
				accountID = s.spec.RelayAccountID(ds.CurrentRelay, rec.BaseURL, keyFP)
			}
			return ds.CurrentRelay, accountID, true
		}
	}
	ref, info := s.inspectActiveCred(home)
	if !info.Valid {
		return "", "", false
	}
	slot := s.resolveAccountName(home, ds, ref)
	if !info.QuotaEligible {
		id := ref.key
		if s.spec.NonQuotaAccountID != nil {
			id = s.spec.NonQuotaAccountID(ref.key)
		}
		return cmp.Or(slot, "apikey"), id, true
	}
	return slot, ref.key, false
}

// IsNonQuotaSlot 判断已归档槽位 name 是否为不含订阅额度的凭据槽位。
func (s *Store) IsNonQuotaSlot(home, name string) bool {
	if s.spec.ParseCred == nil || !ValidAccountName(name) {
		return false
	}
	path := s.SlotPath(home, name)
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	info := s.spec.ParseCred(data)
	return info.Valid && !info.QuotaEligible
}

// resolveAccountName 先检验 ds.Current 对应单个槽位，未命中时再回退扫描 slots/ 目录；
// 若当前活跃账号未匹配到任何已归档槽位，且默认槽位已被其他账号占用，返回空串以避免同名异号污染。
func (s *Store) resolveAccountName(home string, ds DiskState, activeRef slotRef) string {
	if ValidAccountName(ds.Current) {
		slotRef, info := s.inspectCredFile(s.SlotPath(home, ds.Current))
		if info.Valid && slotRef.key == activeRef.key {
			return ds.Current
		}
	}
	slots, ok := s.readSlots(home)
	if !ok {
		return ""
	}
	if matched := matchSlot(activeRef.key, ds.Current, slots); matched != "" {
		return matched
	}
	first := acctlog.FirstSlot(s.spec.Builtin)
	if _, exists := slots[first]; exists {
		return ""
	}
	if _, hasBare := slots[s.spec.Builtin]; hasBare || ds.Current == s.spec.Builtin {
		return ""
	}
	return first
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

// lockRestart 拿重启锁：改登录的操作从开始一直拿到做完收尾（AfterAuthChanged，重启常驻服务）。前一次重启做完之前，
// 下一次（同一进程或别的进程，如 zeta switch）不改登录文件、不起它的重启，重启看到的登录不会在中途被换走；
// 不改登录的（List、额度、模型设置）不拿它，不被重启挡住。拿的顺序在 changing 之前。
func (s *Store) lockRestart(home string) (func(), error) {
	path := filepath.Join(s.StateDir(home), s.spec.LockFile+".restart")
	unlock, err := fsutil.LockFile(path)
	if err != nil {
		return nil, locales.Err("errRelayWrite", "path", path)
	}
	return unlock, nil
}

func (s *Store) withFileLock(home string, fn func() error) error {
	return accounts.WithFileLock(filepath.Join(s.StateDir(home), s.spec.LockFile), fn)
}

func (s *Store) withStateLock(home string, fn func() error) error {
	return s.withStateLockContext(context.Background(), home, fn)
}

func (s *Store) withStateLockContext(ctx context.Context, home string, fn func() error) error {
	s.changing.Lock()
	defer s.unlockChanging(ctx)
	return s.withFileLock(home, fn)
}

// authChanged 在账号锁里登录或中转变动后调用：先做 OnAuthChanged，再记下放开锁后要做的 AfterAuthChanged。
// 调用方还要拿着 lockRestart。
func (s *Store) authChanged(home string) {
	if s.spec.OnAuthChanged != nil {
		s.spec.OnAuthChanged(home)
	}
	if s.spec.AfterAuthChanged == nil {
		return
	}
	s.afterAuth = home
}

// unlockChanging 放开 changing；这次持锁期间登录变动过的，放开之后再做 AfterAuthChanged，耗时的重启不挡住别的账号操作。
// 调用方拿着 lockRestart，各次重启依次执行，最后一次总在最后一次变动之后。
func (s *Store) unlockChanging(ctx context.Context) {
	pending := s.afterAuth
	s.afterAuth = ""
	s.changing.Unlock()
	if pending != "" {
		if ctx == nil {
			ctx = context.Background()
		}
		s.spec.AfterAuthChanged(ctx, pending)
	}
}

// begin 进入不改活跃登录文件的操作（如 Save/Remove/SaveRelay/RemoveRelay）：只拿 Gate 与 changing，不被常驻服务重启挡住。
func (h *Host) begin(ctx context.Context) (context.Context, func(), error) {
	ctx, leave, err := h.Gate.Enter(ctx)
	if err != nil {
		return nil, nil, err
	}
	h.Store.changing.Lock()
	return ctx, func() {
		defer leave()
		h.Store.unlockChanging(ctx)
	}, nil
}

// beginAuthChange 进入会改活跃登录文件的操作（Switch/PrepareLogin/FinishLogin/Logout）：先拿重启锁，再拿 changing。
func (h *Host) beginAuthChange(ctx context.Context) (context.Context, func(), error) {
	ctx, leave, err := h.Gate.Enter(ctx)
	if err != nil {
		return nil, nil, err
	}
	unlockRestart, err := h.Store.lockRestart(h.Home)
	if err != nil {
		leave()
		return nil, nil, err
	}
	h.Store.changing.Lock()
	return ctx, func() {
		defer leave()
		defer unlockRestart()
		h.Store.unlockChanging(ctx)
	}, nil
}

type slotRef struct {
	key          string
	fileFP       string // 完整凭据文件 SHA-256（用于检测令牌刷新等文件内容变更）
	hasAccountID bool   // 身份键是否源自稳定的 CredInfo.AccountID（而非文件指纹回退）
	email        string // 从凭据文件只读提取的安全邮箱摘要（不含任何令牌原文）
}

func (s *Store) inspectCredFile(path string) (slotRef, CredInfo) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return slotRef{}, CredInfo{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return slotRef{}, CredInfo{}
	}
	fileFP, ok := s.fingerprintBytes(data)
	if !ok {
		return slotRef{}, CredInfo{}
	}
	var info CredInfo
	if s.spec.ParseCred != nil {
		info = s.spec.ParseCred(data)
		if !info.Valid {
			return slotRef{}, info
		}
	} else {
		info = CredInfo{
			Valid:         true,
			QuotaEligible: true,
			DisplayName:   s.spec.DefaultDisplay,
			DefaultPlan:   s.spec.DefaultPlan,
		}
	}
	id := strings.TrimSpace(info.AccountID)
	return slotRef{
		key:          AccountKey(id, fileFP),
		fileFP:       fileFP,
		hasAccountID: id != "",
		email:        strings.TrimSpace(info.Email),
	}, info
}

func (s *Store) inspectActiveCred(home string) (slotRef, CredInfo) {
	path := s.spec.ActiveCredPath(home)
	if s.spec.ParseCred != nil {
		return s.inspectCredFile(path)
	}
	if s.spec.InspectCred != nil {
		info := s.spec.InspectCred(home)
		if !info.Valid {
			return slotRef{}, info
		}
		fileFP, ok := s.FileFingerprint(path)
		if !ok {
			info.Valid = false
			info.QuotaEligible = false
			return slotRef{}, info
		}
		id := strings.TrimSpace(info.AccountID)
		return slotRef{
			key:          AccountKey(id, fileFP),
			fileFP:       fileFP,
			hasAccountID: id != "",
		}, info
	}
	return s.inspectCredFile(path)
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
	plan, code := s.resolvePlan(plan, defPlan)
	return accounts.Account{
		Name:         name,
		Email:        meta.Email,
		DisplayName:  cmp.Or(meta.DisplayName, defDisplay),
		Subscription: s.spec.Subscription,
		Plan:         plan,
		PlanCode:     code,
		Current:      current,
		Parked:       parked,
	}
}

// resolvePlan 定下账号的套餐名与种类码：存过的套餐名 plan 不为空就用它；否则用兜底名 def（登录方式自带的，如
// API Key），兜底名是占位的 DefaultPlan 时还不知道套餐，种类码为 accounts.PlanUnknown。
// 上游明说不认识这个套餐时，存的套餐名就是 accounts.PlanUnknown，换回占位名。
func (s *Store) resolvePlan(plan, def string) (string, string) {
	if plan == accounts.PlanUnknown {
		return s.spec.DefaultPlan, accounts.PlanUnknown
	}
	if plan != "" {
		return plan, ""
	}
	if def == s.spec.DefaultPlan {
		return def, accounts.PlanUnknown
	}
	return def, ""
}

type stateSnapshot struct {
	accounts.State
	ds    DiskState
	taken map[string]bool
	slots map[string]slotRef
}

func (s *Store) readSlots(home string) (map[string]slotRef, bool) {
	entries, err := os.ReadDir(s.SlotsDirPath(home))
	if err != nil {
		return map[string]slotRef{}, errors.Is(err, fs.ErrNotExist)
	}
	slots := make(map[string]slotRef, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name, ok := strings.CutSuffix(e.Name(), s.spec.SlotExt)
		if !ok || !ValidAccountName(name) {
			continue
		}
		if ref, info := s.inspectCredFile(filepath.Join(s.SlotsDirPath(home), e.Name())); info.Valid && ref.key != "" {
			slots[name] = ref
		}
	}
	return slots, true
}

func matchSlot(key, preferred string, slots map[string]slotRef) string {
	if key == "" {
		return ""
	}
	if preferred != "" && slots[preferred].key == key {
		return preferred
	}
	var names []string
	for name, ref := range slots {
		if ref.key == key {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

func collectValidKeys(slots map[string]slotRef, activeRef slotRef, activeValid bool) map[string]bool {
	keys := make(map[string]bool, len(slots)+1)
	for _, ref := range slots {
		if ref.key != "" {
			keys[ref.key] = true
		}
	}
	if activeValid && activeRef.key != "" {
		keys[activeRef.key] = true
	}
	return keys
}

func (s *Store) readStateLocked(home string) stateSnapshot {
	ds := s.LoadDiskState(home)
	slots, slotsOK := s.readSlots(home)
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
	var activeRef slotRef
	var activeInfo CredInfo
	if activeRelay == "" {
		activeRef, activeInfo = s.inspectActiveCred(home)
	}
	s.migrateLegacyIdentityLocked(home, &ds, slots, activeRef, activeInfo.Valid)
	if activeRelay == "" {
		s.syncRefreshedCredLocked(home, &ds, slots, activeRef, activeInfo)
	}
	if slotsOK {
		s.cleanOrphanQuotaCache(home, collectValidKeys(slots, activeRef, activeInfo.Valid))
		s.cleanStaleLoginEndedLocked(home, &ds, slots, activeRef, activeInfo.Valid)
	}
	relays := s.loadRelays(home, relayNames, activeRelay)
	cur, list := s.buildAccountList(ds, slots, activeRelay != "", activeRef, activeInfo)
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

func (s *Store) isRefLoginEnded(ds DiskState, ref slotRef) bool {
	return ref.key != "" && ref.fileFP != "" && ds.LoginEnded[ref.key] == ref.fileFP
}

func (s *Store) cleanStaleLoginEndedLocked(home string, ds *DiskState, slots map[string]slotRef, activeRef slotRef, activeValid bool) {
	if len(ds.LoginEnded) == 0 {
		return
	}
	changed := false
	for k, fp := range ds.LoginEnded {
		keep := activeValid && activeRef.key == k && activeRef.fileFP == fp
		if !keep {
			for _, ref := range slots {
				if ref.key == k && ref.fileFP == fp {
					keep = true
					break
				}
			}
		}
		if !keep {
			delete(ds.LoginEnded, k)
			changed = true
		}
	}
	if len(ds.LoginEnded) == 0 {
		ds.LoginEnded = nil
	}
	if changed {
		_ = s.saveDiskState(home, *ds)
	}
}

func (s *Store) buildAccountList(ds DiskState, slots map[string]slotRef, onRelay bool, activeRef slotRef, activeInfo CredInfo) (*accounts.Account, []accounts.Account) {
	var cur *accounts.Account
	if !onRelay && activeInfo.Valid {
		plan := ds.Plans[activeRef.key]
		activeEmail := cmp.Or(strings.TrimSpace(activeInfo.Email), ds.Emails[activeRef.key])
		if matched := matchSlot(activeRef.key, ds.Current, slots); matched != "" {
			meta := ds.Accounts[matched]
			if meta.AuthMode == "" {
				meta.AuthMode = activeInfo.AuthMode
			}
			if meta.Email == "" {
				meta.Email = activeEmail
			}
			live := s.makeAccount(matched, meta, plan, true, true)
			cur = &live
		} else {
			defDisplay, defPlan := s.metaDefaults(activeInfo.AuthMode)
			plan, code := s.resolvePlan(plan, cmp.Or(activeInfo.DefaultPlan, defPlan))
			live := accounts.Account{
				Name:         "",
				Email:        activeEmail,
				DisplayName:  cmp.Or(activeInfo.DisplayName, defDisplay),
				Subscription: s.spec.Subscription,
				Plan:         plan,
				PlanCode:     code,
				Current:      true,
			}
			cur = &live
		}
		cur.AccountKey = activeRef.key
		cur.LoginEnded = s.isRefLoginEnded(ds, activeRef)
	}
	var saved []accounts.Account
	for name, ref := range slots {
		if cur != nil && cur.Name == name {
			continue
		}
		meta := ds.Accounts[name]
		if meta.Email == "" {
			meta.Email = cmp.Or(ref.email, ds.Emails[ref.key])
		}
		acct := s.makeAccount(name, meta, ds.Plans[ref.key], false, true)
		acct.LoginEnded = s.isRefLoginEnded(ds, ref)
		saved = append(saved, acct)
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

type legacyKeyPair struct {
	oldKey string
	newKey string
}

func migrateStringMapKey(m *map[string]string, p legacyKeyPair, validKeys map[string]bool) bool {
	val := (*m)[p.oldKey]
	if val == "" {
		return false
	}
	if *m == nil {
		*m = map[string]string{}
	}
	if (*m)[p.newKey] == "" {
		(*m)[p.newKey] = val
	}
	if !validKeys[p.oldKey] {
		delete(*m, p.oldKey)
	}
	return true
}

func collectLegacyPairs(slots map[string]slotRef, activeRef slotRef, activeValid bool) []legacyKeyPair {
	slotNames := make([]string, 0, len(slots))
	for name := range slots {
		slotNames = append(slotNames, name)
	}
	slices.Sort(slotNames)

	var pairs []legacyKeyPair
	seen := make(map[legacyKeyPair]bool, len(slots)+1)
	addPair := func(ref slotRef) {
		oldKey := PlanKey(ref.fileFP)
		if oldKey == "" || ref.key == "" || oldKey == ref.key {
			return
		}
		p := legacyKeyPair{oldKey: oldKey, newKey: ref.key}
		if !seen[p] {
			seen[p] = true
			pairs = append(pairs, p)
		}
	}
	for _, name := range slotNames {
		addPair(slots[name])
	}
	if activeValid {
		addPair(activeRef)
	}
	return pairs
}

// migrateLegacyIdentityLocked 将旧文件指纹键下的套餐记录、邮箱记录与额度缓存迁至稳定身份键。
func (s *Store) migrateLegacyIdentityLocked(home string, ds *DiskState, slots map[string]slotRef, activeRef slotRef, activeValid bool) {
	pairs := collectLegacyPairs(slots, activeRef, activeValid)
	if len(pairs) == 0 {
		return
	}

	validKeys := collectValidKeys(slots, activeRef, activeValid)
	dsChanged := false
	for _, p := range pairs {
		if migrateStringMapKey(&ds.Plans, p, validKeys) {
			dsChanged = true
		}
		if migrateStringMapKey(&ds.Emails, p, validKeys) {
			dsChanged = true
		}
		if migrateStringMapKey(&ds.LoginEnded, p, validKeys) {
			dsChanged = true
		}
	}
	if dsChanged {
		_ = s.saveDiskState(home, *ds)
	}

	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	q := QuotaStore{Store: s, Home: home}
	for _, p := range pairs {
		migrateQuotaKeyLocked(q, p.oldKey, p.newKey, !validKeys[p.oldKey])
		if activeValid && p.newKey == activeRef.key {
			migrateActiveQuotaMirrorLocked(q, p.oldKey, activeRef.key)
		}
	}
}

func (s *Store) ensureMigrated(home string) {
	_, _, _, _ = s.ensureMigratedInspect(home)
}

func (s *Store) ensureMigratedInspect(home string) (ds DiskState, ref slotRef, info CredInfo, isRelay bool) {
	if home == "" {
		return DiskState{}, slotRef{}, CredInfo{}, false
	}
	ds = s.LoadDiskState(home)
	if s.activeRelayFromState(home, ds) != "" {
		return ds, slotRef{}, CredInfo{}, true
	}
	ref, info = s.inspectActiveCred(home)
	if !info.Valid || ref.key == "" {
		return ds, ref, info, false
	}
	q := QuotaStore{Store: s, Home: home}
	needsOldKey := func(oldKey string) bool {
		if oldKey == "" || oldKey == ref.key {
			return false
		}
		if ds.Plans[oldKey] != "" || ds.Emails[oldKey] != "" {
			return true
		}
		if _, err := os.Stat(q.slotPathByKey(oldKey)); err == nil {
			return true
		}
		return activeMirrorHasAccount(q.activePath(), oldKey)
	}
	need := needsOldKey(PlanKey(ref.fileFP))
	if !need && ds.Current != "" {
		if slotFP, ok := s.FileFingerprint(s.SlotPath(home, ds.Current)); ok {
			need = needsOldKey(PlanKey(slotFP))
		}
	}
	if !need {
		return ds, ref, info, false
	}
	_ = s.withStateLock(home, func() error {
		_ = s.readStateLocked(home)
		return nil
	})
	ds = s.LoadDiskState(home)
	return ds, ref, info, s.activeRelayFromState(home, ds) != ""
}

func (s *Store) writeActiveCredToSlot(home, name string) (bool, error) {
	data, err := os.ReadFile(s.spec.ActiveCredPath(home))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return false, err
	}
	if err := atomicfile.Write(s.SlotPath(home, name), data, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// syncRefreshedCredLocked 在活跃凭据被引擎自动刷新后保留原账号身份：将刷新后的凭据写回对应槽位，
// 并在文件指纹回退模式下同步迁移套餐键与额度槽位。
func (s *Store) syncRefreshedCredLocked(home string, ds *DiskState, slots map[string]slotRef, activeRef slotRef, activeInfo CredInfo) {
	if ds.PendingLogin != "" || !activeInfo.Valid {
		return
	}
	// 身份键已命中归档槽位：仅当完整文件内容变化（如 OAuth access token 刷新）时写回新令牌。
	if matched := matchSlot(activeRef.key, ds.Current, slots); matched != "" {
		if slots[matched].fileFP == activeRef.fileFP {
			return
		}
		if ok, _ := s.writeActiveCredToSlot(home, matched); ok {
			slots[matched] = activeRef
		}
		return
	}
	if ds.Current == "" {
		return
	}
	oldSlot, hasSlot := slots[ds.Current]
	if !hasSlot {
		return
	}
	// 双方均具备稳定的 AccountID 且身份键不同，属于另一账号而非令牌刷新，不覆盖原槽位。
	if oldSlot.hasAccountID && activeRef.hasAccountID {
		return
	}
	if ok, _ := s.writeActiveCredToSlot(home, ds.Current); !ok {
		return
	}
	slots[ds.Current] = activeRef
	oldKey, newKey := oldSlot.key, activeRef.key
	if oldKey != newKey {
		pair := legacyKeyPair{oldKey: oldKey, newKey: newKey}
		plansMoved := migrateStringMapKey(&ds.Plans, pair, nil)
		emailsMoved := migrateStringMapKey(&ds.Emails, pair, nil)
		if plansMoved || emailsMoved {
			_ = s.saveDiskState(home, *ds)
		}
	}
	s.migrateQuotaSlot(home, oldKey, newKey)
	s.syncQuotaCache(home)
}

func (s *Store) matchedSlotForKey(home, current, key string) string {
	if key == "" {
		return ""
	}
	if current != "" {
		if slotRef, slotInfo := s.inspectCredFile(s.SlotPath(home, current)); slotInfo.Valid && slotRef.key == key {
			return current
		}
	}
	slots, ok := s.readSlots(home)
	if !ok {
		return ""
	}
	return matchSlot(key, current, slots)
}

// SaveCurrentMeta 将上游报出的真实邮箱与套餐名按活跃凭据的稳定身份键持久化到 state.json。
func (s *Store) SaveCurrentMeta(home, email, plan string) {
	s.saveMeta(home, "", email, plan)
}

// SaveMetaForAccount 只在查询时的账号仍然在用时写入。
func (s *Store) SaveMetaForAccount(home, account, email, plan string) {
	if account != "" {
		s.saveMeta(home, account, email, plan)
	}
}

func (s *Store) saveMeta(home, account, email, plan string) {
	email = strings.TrimSpace(email)
	plan = strings.TrimSpace(plan)
	if home == "" || (email == "" && plan == "") {
		return
	}
	s.ensureMigrated(home)
	ds := s.LoadDiskState(home)
	if s.activeRelayFromState(home, ds) != "" {
		return
	}
	ref, info := s.inspectActiveCred(home)
	if !info.Valid || ref.key == "" || (account != "" && account != ref.key) {
		return
	}
	matched := ""
	if email != "" {
		matched = s.matchedSlotForKey(home, ds.Current, ref.key)
	}
	if !metaNeedsUpdate(ds, ref.key, matched, email, plan) {
		return
	}
	_ = s.withStateLock(home, func() error {
		return s.saveCurrentMetaLocked(home, ref.key, email, plan)
	})
}

func metaNeedsUpdate(ds DiskState, key, matched, email, plan string) bool {
	planChanged := plan != "" && ds.Plans[key] != plan
	emailChanged := email != "" && (ds.Emails[key] != email || (matched != "" && ds.Accounts[matched].Email != email))
	return planChanged || emailChanged
}

func (s *Store) saveCurrentMetaLocked(home, account, email, plan string) error {
	cur := s.LoadDiskState(home)
	if s.activeRelayFromState(home, cur) != "" {
		return nil
	}
	ref, info := s.inspectActiveCred(home)
	if !info.Valid || ref.key != account {
		return nil
	}
	matched := ""
	if email != "" {
		matched = s.matchedSlotForKey(home, cur.Current, ref.key)
	}
	changed := applyPlanMeta(&cur, ref, plan)
	if applyEmailMeta(&cur, ref, matched, email) {
		changed = true
	}
	if !changed {
		return nil
	}
	return s.saveDiskState(home, cur)
}

func applyPlanMeta(cur *DiskState, ref slotRef, plan string) bool {
	if plan == "" || cur.Plans[ref.key] == plan {
		return false
	}
	if cur.Plans == nil {
		cur.Plans = map[string]string{}
	}
	cur.Plans[ref.key] = plan
	if oldKey := PlanKey(ref.fileFP); oldKey != "" && oldKey != ref.key {
		delete(cur.Plans, oldKey)
	}
	return true
}

func applyEmailMeta(cur *DiskState, ref slotRef, matched, email string) bool {
	if email == "" {
		return false
	}
	changed := false
	if cur.Emails[ref.key] != email {
		if cur.Emails == nil {
			cur.Emails = map[string]string{}
		}
		cur.Emails[ref.key] = email
		if oldKey := PlanKey(ref.fileFP); oldKey != "" && oldKey != ref.key {
			delete(cur.Emails, oldKey)
		}
		changed = true
	}
	if matched != "" {
		if cur.Accounts == nil {
			cur.Accounts = map[string]SavedMeta{}
		}
		meta := cur.Accounts[matched]
		if meta.Email != email {
			meta.Email = email
			cur.Accounts[matched] = meta
			changed = true
		}
	}
	return changed
}

// List 列出当前主机上的账号、中转、运行中进程与换号阻碍。
func (h *Host) List(ctx context.Context) (accounts.State, error) {
	if ctx != nil && ctx.Err() != nil {
		return accounts.State{}, context.Cause(ctx)
	}
	procs := h.procsContext(ctx)
	if ctx != nil && ctx.Err() != nil {
		return accounts.State{}, context.Cause(ctx)
	}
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
	ref, info := s.inspectActiveCred(home)
	if !info.Valid {
		return "", nil
	}
	email := cmp.Or(strings.TrimSpace(info.Email), snap.ds.Emails[ref.key])
	if matched := matchSlot(ref.key, snap.ds.Current, snap.slots); matched != "" {
		// 身份键命中同一槽位但凭据文件内容已变化（令牌刷新或重新登录同一账号）时，仍须将新凭据写回槽位。
		if snap.slots[matched].fileFP != ref.fileFP {
			ok, err := s.writeActiveCredToSlot(home, matched)
			if !ok {
				return "", err
			}
			snap.slots[matched] = ref
		}
		if email != "" {
			if snap.ds.Accounts == nil {
				snap.ds.Accounts = map[string]SavedMeta{}
			}
			meta := snap.ds.Accounts[matched]
			if meta.Email == "" {
				meta.Email = email
				snap.ds.Accounts[matched] = meta
			}
		}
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
	snap.slots[name] = ref
	if snap.ds.Accounts == nil {
		snap.ds.Accounts = map[string]SavedMeta{}
	}
	if _, exists := snap.ds.Accounts[name]; !exists {
		defDisplay, _ := s.metaDefaults(info.AuthMode)
		snap.ds.Accounts[name] = SavedMeta{
			DisplayName: cmp.Or(info.DisplayName, defDisplay),
			Email:       email,
			AuthMode:    info.AuthMode,
		}
	} else if email != "" && snap.ds.Accounts[name].Email == "" {
		meta := snap.ds.Accounts[name]
		meta.Email = email
		snap.ds.Accounts[name] = meta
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
	ctx, done, err := h.beginAuthChange(ctx)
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
	return s.changeRelayModel(home, ds.CurrentRelay, "", func() error {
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
		s.authChanged(home)
		s.syncQuotaCache(home)
		return nil
	})
}

func (s *Store) activateRelayLocked(home string, r accounts.Relay, ds *DiskState) error {
	return s.changeRelayModel(home, ds.CurrentRelay, r.Model, func() error {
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
		s.authChanged(home)
		s.syncQuotaCache(home)
		return nil
	})
}

// PrepareLogin 为登录新账号做准备：归档在用凭据、移走活跃凭据、清除中转，返回新账号将使用的名字。
func (h *Host) PrepareLogin(ctx context.Context) (string, error) {
	ctx, done, err := h.beginAuthChange(ctx)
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
		return h.Store.changeRelayModel(h.Home, snap.ds.CurrentRelay, "", func() error {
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
			h.Store.authChanged(h.Home)
			h.Store.syncQuotaCache(h.Home)
			return nil
		})
	})
	return name, err
}

// RestorePendingLogin 在登录取消或失败且未生成新凭据时，恢复登录前活跃的账号或中转。
func (h *Host) RestorePendingLogin() {
	unlockRestart, err := h.Store.lockRestart(h.Home)
	if err != nil {
		return
	}
	defer unlockRestart()
	_ = h.Store.withStateLockContext(h.Gate.StopContext(), h.Home, func() error {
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
	_, done, err := h.beginAuthChange(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	var name string
	err = h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		return h.Store.changeRelayModel(h.Home, snap.ds.CurrentRelay, "", func() error {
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
			h.Store.authChanged(h.Home)
			h.Store.syncQuotaCache(h.Home)
			name = archived
			return nil
		})
	})
	return name, err
}

// Logout 退出当前活跃的登录或中转，移除活跃凭据并恢复中转前的配置。
func (h *Host) Logout(ctx context.Context) error {
	ctx, done, err := h.beginAuthChange(ctx)
	if err != nil {
		return err
	}
	defer done()
	if err := h.waitAndCheckIdle(ctx); err != nil {
		return err
	}
	return h.Store.withFileLock(h.Home, func() error {
		snap := h.Store.readStateLocked(h.Home)
		return h.Store.changeRelayModel(h.Home, snap.ds.CurrentRelay, "", func() error {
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
			h.Store.authChanged(h.Home)
			h.Store.syncQuotaCache(h.Home)
			return nil
		})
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
		removed := snap.slots[name]
		delete(snap.slots, name)
		delete(snap.ds.Accounts, name)
		if snap.ds.Current == name {
			snap.ds.Current = ""
		}
		if err := h.Store.saveDiskState(h.Home, snap.ds); err != nil {
			return err
		}
		if removed.key != "" {
			var activeRef slotRef
			var activeInfo CredInfo
			if h.Store.activeRelayFromState(h.Home, snap.ds) == "" {
				activeRef, activeInfo = h.Store.inspectActiveCred(h.Home)
			}
			valid := collectValidKeys(snap.slots, activeRef, activeInfo.Valid)
			if !valid[removed.key] {
				h.Store.removeQuotaSlot(h.Home, removed.key)
			}
		}
		return nil
	})
}

type procID struct {
	pid   int
	start string
}

// Procs 返回当前家目录下活跃的本引擎进程列表。
func (h *Host) Procs() []accounts.Proc {
	return h.procsContext(context.Background())
}

func (h *Host) procsContext(ctx context.Context) []accounts.Proc {
	if h.Store.spec.ScanProcs == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return h.Store.spec.ScanProcs(ctx, h.Home)
}

// Blocker 构造挡住换号的本地化提示；无阻碍时 Key 为空。
func (s *Store) Blocker(procs []accounts.Proc, mine string) locales.Msg {
	return accounts.BlockerFor(procs, mine, s.spec.BlockedBoth, s.spec.BlockedElsewhere)
}

func (h *Host) waitAndCheckIdle(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	var mine []procID
	for _, p := range h.procsContext(ctx) {
		if start, _, ok := accounts.ReadProcStat(p.PID); ok && p.Owner == h.Package {
			mine = append(mine, procID{p.PID, start})
		}
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if h.EndIdle != nil {
		h.EndIdle()
	}
	wait := cmp.Or(h.Wait, 8*time.Second)
	deadline := time.Now().Add(wait)
	for worthWaiting(h.procsContext(ctx), mine, h.Package) && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(50 * time.Millisecond):
		}
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	procs := h.procsContext(ctx)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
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

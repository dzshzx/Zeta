package slotstore

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/reading"
)

const quotaRelDir = ".cache/zeta-quota"

// QuotaStore 读写一台主机上单引擎账号的双槽额度缓存：
// ~/.cache/zeta-quota/<prefix>.json（活跃镜像）与 ~/.cache/zeta-quota/<prefix>-<accountKey>.json（按稳定账号键）。
type QuotaStore struct {
	Store *Store
	Home  string
}

type cachedQuota struct {
	Account string `json:"account,omitempty"`
	accounts.Snapshot
}

func (q QuotaStore) activePath() string {
	return filepath.Join(q.Home, quotaRelDir, q.Store.spec.QuotaPrefix+".json")
}

func (q QuotaStore) slotPathByKey(key string) string {
	return filepath.Join(q.Home, quotaRelDir, q.Store.spec.QuotaPrefix+"-"+key+".json")
}

// LoginStamp 返回当前在用可查询额度登录的稳定标识；在中转、未登录或非订阅认证时为空。
func (q QuotaStore) LoginStamp() string {
	key, _, ok := q.activeEligible()
	if !ok {
		return ""
	}
	return key
}

// ActiveCredStamp 返回当前在用可查询额度登录的稳定标识与凭据文件完整 SHA-256 指纹；在中转、未登录或非订阅认证时为空。
func (q QuotaStore) ActiveCredStamp() (key, fileFP string) {
	ds := q.Store.LoadDiskState(q.Home)
	if q.Store.activeRelayFromState(q.Home, ds) != "" {
		return "", ""
	}
	ref, info := q.Store.inspectActiveCred(q.Home)
	if !info.Valid || !info.QuotaEligible || ref.key == "" {
		return "", ""
	}
	return ref.key, ref.fileFP
}

// IsLoginEnded 报告当前活跃可查询额度登录的凭据指纹是否已被证实失效。
func (q QuotaStore) IsLoginEnded() bool {
	ds := q.Store.LoadDiskState(q.Home)
	if q.Store.activeRelayFromState(q.Home, ds) != "" {
		return false
	}
	ref, info := q.Store.inspectActiveCred(q.Home)
	if !info.Valid || !info.QuotaEligible {
		return false
	}
	return q.Store.isRefLoginEnded(ds, ref)
}

// MarkLoginEnded 在账号锁内核对当前活跃凭据未变后，记录该账号当前文件指纹已失效。
func (q QuotaStore) MarkLoginEnded(accountKey, fileFP string) {
	if q.Home == "" || accountKey == "" || fileFP == "" {
		return
	}
	_ = q.Store.withStateLock(q.Home, func() error {
		cur := q.Store.LoadDiskState(q.Home)
		if q.Store.activeRelayFromState(q.Home, cur) != "" {
			return nil
		}
		ref, info := q.Store.inspectActiveCred(q.Home)
		if !info.Valid || !info.QuotaEligible || ref.key != accountKey || ref.fileFP != fileFP {
			return nil
		}
		if cur.LoginEnded[accountKey] == fileFP {
			return nil
		}
		if cur.LoginEnded == nil {
			cur.LoginEnded = map[string]string{}
		}
		cur.LoginEnded[accountKey] = fileFP
		return q.Store.saveDiskState(q.Home, cur)
	})
}

// ClearLoginEnded 清除指定账号的失效记录（无记录时直接无锁返回）。
func (q QuotaStore) ClearLoginEnded(accountKey string) {
	if q.Home == "" || accountKey == "" {
		return
	}
	if q.Store.LoadDiskState(q.Home).LoginEnded[accountKey] == "" {
		return
	}
	_ = q.Store.withStateLock(q.Home, func() error {
		cur := q.Store.LoadDiskState(q.Home)
		if cur.LoginEnded[accountKey] == "" {
			return nil
		}
		delete(cur.LoginEnded, accountKey)
		if len(cur.LoginEnded) == 0 {
			cur.LoginEnded = nil
		}
		return q.Store.saveDiskState(q.Home, cur)
	})
}

// SyncActiveCred 将引擎在运行期间刷新后的活跃凭据立即同步回对应归档槽位。
func (q QuotaStore) SyncActiveCred() {
	if q.Home == "" {
		return
	}
	_ = q.Store.withStateLock(q.Home, func() error {
		_ = q.Store.readStateLocked(q.Home)
		return nil
	})
}

func (q QuotaStore) activeEligible() (key, plan string, ok bool) {
	ds := q.Store.LoadDiskState(q.Home)
	if q.Store.activeRelayFromState(q.Home, ds) != "" {
		return "", "", false
	}
	ref, info := q.Store.inspectActiveCred(q.Home)
	return q.eligibleFrom(ds, ref, info, false)
}

func (q QuotaStore) eligibleFrom(ds DiskState, ref slotRef, info CredInfo, isRelay bool) (key, plan string, ok bool) {
	if isRelay || !info.Valid || !info.QuotaEligible || ref.key == "" {
		return "", "", false
	}
	return ref.key, ds.Plans[ref.key], true
}

func (q QuotaStore) getForKey(key, fallbackPlan string) (*accounts.Snapshot, error) {
	if snap, err := q.loadCachedQuota(q.activePath(), key, fallbackPlan); snap != nil || err != nil {
		return snap, err
	}
	return q.loadCachedQuota(q.slotPathByKey(key), key, fallbackPlan)
}

// Get 读取当前在用账号最近一次缓存的额度；在中转、未登录或尚无读数时返回 nil。
func (q QuotaStore) Get() (*accounts.Snapshot, error) {
	ds, ref, info, isRelay := q.Store.ensureMigratedInspect(q.Home)
	key, plan, ok := q.eligibleFrom(ds, ref, info, isRelay)
	if !ok {
		return nil, nil
	}
	return q.getForKey(key, plan)
}

func (q QuotaStore) loadCachedQuota(path, wantAccount, fallbackPlan string) (*accounts.Snapshot, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c cachedQuota
	if json.Unmarshal(data, &c) != nil || c.UpdatedAt.IsZero() {
		return nil, nil
	}
	if c.Account != "" && wantAccount != "" && c.Account != wantAccount {
		return nil, nil
	}
	snap := q.normalizeSnapshot(c.Snapshot, fallbackPlan)
	snap.AccountKey = wantAccount
	return &snap, nil
}

func (q QuotaStore) normalizeSnapshot(s accounts.Snapshot, fallbackPlan string) accounts.Snapshot {
	s.Subscription = cmp.Or(s.Subscription, q.Store.spec.Subscription)
	// 存过的套餐名优先；没有时用快照里的（升级前存下的快照可能写着占位名，同样算不知道）
	if fallbackPlan == "" && s.Plan == q.Store.spec.DefaultPlan {
		s.Plan = ""
	}
	s.Plan, s.PlanCode = q.Store.resolvePlan(cmp.Or(fallbackPlan, s.Plan), q.Store.spec.DefaultPlan)
	// v0.8.1 之前的缓存把剩余积分存在 limitMinor，读盘时挪到 balanceMinor；本机积分缓存刷新过一次后即不再命中，各主机都升到 v0.8.1 及以上后可删。
	if s.Extra != nil && accounts.IsCredits(s.Extra.Currency) &&
		s.Extra.BalanceMin == nil && s.Extra.LimitMin != nil {
		s.Extra.BalanceMin, s.Extra.LimitMin = s.Extra.LimitMin, nil
	}
	return s
}

// Usage 保存一次强类型额度快照，并同步写入结构化读数日志。
func (q QuotaStore) Usage(parsed accounts.Snapshot, now time.Time) (accounts.Snapshot, bool, error) {
	stamp := parsed.AccountKey
	parsed.ResetKey = ""
	parsed.UpdatedAt = now
	accounts.NormalizeSnapshot(&parsed)
	ds, ref, info, isRelay := q.Store.ensureMigratedInspect(q.Home)
	q.Store.quotaMu.Lock()
	key, plan, ok := q.eligibleFrom(ds, ref, info, isRelay)
	// get_usage 的请求可能跨过账号切换，包括经中枢交回的应答。
	if stamp != "" && stamp != key {
		q.Store.quotaMu.Unlock()
		current, err := q.Get()
		if current == nil {
			return accounts.Snapshot{}, false, err
		}
		return current.At(now), false, err
	}
	parsed = q.normalizeSnapshot(parsed, plan)
	parsed.AccountKey = key
	if !ok {
		q.Store.quotaMu.Unlock()
		return parsed.At(now), true, nil
	}
	prev, err := q.getForKey(key, plan)
	if err != nil {
		q.Store.quotaMu.Unlock()
		return accounts.Snapshot{}, false, err
	}
	// 同一份读数上的重复确认共用一个幂等键。只在核心核对账号后生成，不接受客户端指定的键。
	if q.Store.spec.Subscription != "codex" || stamp == "" {
		parsed.ResetCredits = nil
	}
	if parsed.ResetCredits != nil && *parsed.ResetCredits > 0 {
		parsed.ResetKey = rand.Text()
	}
	merged, fresh := accounts.MergeUsage(prev, parsed, now)
	if !fresh {
		q.Store.quotaMu.Unlock()
		return merged, false, nil
	}
	if err := q.save(key, merged); err != nil {
		q.Store.quotaMu.Unlock()
		return accounts.Snapshot{}, false, err
	}
	q.Store.quotaMu.Unlock()
	if ds.LoginEnded[key] != "" {
		q.ClearLoginEnded(key)
	}
	q.recordReadings(q.Store.resolveAccountName(q.Home, ds, ref), key, merged, now)
	return merged, true, nil
}

// WithResetCredit 在账号切换锁内核对确认时的读数，防止旧弹窗用掉另一个账号的卡。
func (q QuotaStore) WithResetCredit(key string, consume func(account string) (string, error)) (string, error) {
	var outcome string
	err := q.Store.withStateLock(q.Home, func() error {
		account, plan, ok := q.activeEligible()
		if !ok || key == "" {
			return errors.New("no active subscription")
		}
		// 先撤销本次确认键。即使消费请求超时，其他窗口也不能再次提交旧读数。
		if err := q.claimResetCredit(account, plan, key); err != nil {
			return err
		}
		var err error
		outcome, err = consume(account)
		if err == nil && outcome == "reset" {
			// 完整额度查询会保留拒绝标志。收到明确的重置成功后，旧的拒绝才失效。
			q.Store.quotaMu.Lock()
			defer q.Store.quotaMu.Unlock()
			if s, readErr := q.getForKey(account, plan); readErr == nil && s != nil && s.Blocked {
				s.Blocked, s.BlockedUntil = false, time.Time{}
				if saveErr := q.save(account, *s); saveErr != nil {
					log.Printf("清除额度限制失败：%v", saveErr)
				}
			}
		}
		return err
	})
	return outcome, err
}

func (q QuotaStore) claimResetCredit(account, plan, key string) error {
	q.Store.quotaMu.Lock()
	defer q.Store.quotaMu.Unlock()
	s, err := q.getForKey(account, plan)
	if err != nil {
		return err
	}
	if s == nil || s.Unavailable || s.ResetKey != key || s.ResetCredits == nil || *s.ResetCredits <= 0 {
		return errors.New("reset credit snapshot changed")
	}
	s.ResetKey = ""
	return q.save(account, *s)
}

// Event 将一条强类型限流增量更新并入当前账号额度，并同步写入结构化读数日志。
func (q QuotaStore) Event(update accounts.RateLimitUpdate, now time.Time) (accounts.Snapshot, bool, error) {
	ds, ref, credInfo, isRelay := q.Store.ensureMigratedInspect(q.Home)
	q.Store.quotaMu.Lock()
	key, plan, ok := q.eligibleFrom(ds, ref, credInfo, isRelay)
	if !ok {
		q.Store.quotaMu.Unlock()
		return accounts.Snapshot{}, false, nil
	}
	prev, err := q.getForKey(key, plan)
	if err != nil {
		q.Store.quotaMu.Unlock()
		return accounts.Snapshot{}, false, err
	}
	snap, changed := accounts.ApplyRateLimit(prev, update, now)
	snap = q.normalizeSnapshot(snap, plan)
	snap.AccountKey = key
	if !changed || (prev != nil && snapshotUnchanged(*prev, snap)) {
		q.Store.quotaMu.Unlock()
		if prev != nil {
			return *prev, false, nil
		}
		return snap, false, nil
	}
	saveErr := q.save(key, snap)
	q.Store.quotaMu.Unlock()
	if saveErr == nil {
		if ds.LoginEnded[key] != "" {
			q.ClearLoginEnded(key)
		}
		q.recordReadings(q.Store.resolveAccountName(q.Home, ds, ref), key, snap, now)
	}
	return snap, true, saveErr
}

func (q QuotaStore) recordReadings(acctName, accountID string, snap accounts.Snapshot, now time.Time) {
	if q.Home == "" || acctName == "" || snap.Unavailable || len(snap.Windows) == 0 {
		return
	}
	tool := q.Store.spec.QuotaPrefix
	dir := reading.Dir(q.Home)
	for _, entry := range accounts.SnapshotReadingEntries(tool, acctName, accountID, snap) {
		if _, err := reading.Append(dir, entry, now); err != nil {
			log.Printf("写入 %s 额度读数日志失败：%v", tool, err)
		}
	}
}

func snapshotUnchanged(a, b accounts.Snapshot) bool {
	return a.Subscription == b.Subscription &&
		a.Plan == b.Plan &&
		a.Unavailable == b.Unavailable &&
		a.Blocked == b.Blocked &&
		a.BlockedUntil.Equal(b.BlockedUntil) &&
		slices.EqualFunc(a.Windows, b.Windows, accounts.Window.Equal) &&
		a.Extra.Equal(b.Extra)
}

func (q QuotaStore) save(key string, snap accounts.Snapshot) error {
	snap.AccountKey = "" // 缓存已有独立的账号字段，读取时按所属槽位还原。
	data, err := json.Marshal(cachedQuota{Account: key, Snapshot: snap})
	if err != nil {
		return err
	}
	if err := atomicfile.Write(q.slotPathByKey(key), data, 0o600); err != nil {
		return err
	}
	return atomicfile.Write(q.activePath(), data, 0o600)
}

func (s *Store) migrateQuotaSlot(home, oldKey, newKey string) {
	if oldKey == "" || newKey == "" || oldKey == newKey {
		return
	}
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	q := QuotaStore{Store: s, Home: home}
	migrateQuotaKeyLocked(q, oldKey, newKey, true)
}

// migrateQuotaKeyLocked 将旧键对应的槽位缓存迁至新键；若新键已有更新的有效快照则保留新键并清理旧键。
func migrateQuotaKeyLocked(q QuotaStore, oldKey, newKey string, removeOld bool) {
	oldPath := q.slotPathByKey(oldKey)
	oldData, err := os.ReadFile(oldPath)
	if err != nil {
		return
	}
	var oldC cachedQuota
	if json.Unmarshal(oldData, &oldC) != nil || oldC.UpdatedAt.IsZero() {
		if removeOld {
			_ = accounts.Removed(oldPath)
		}
		return
	}
	newPath := q.slotPathByKey(newKey)
	var newC cachedQuota
	hasValidNew := false
	if newData, err := os.ReadFile(newPath); err == nil {
		if json.Unmarshal(newData, &newC) == nil && !newC.UpdatedAt.IsZero() {
			hasValidNew = true
		}
	}
	if !hasValidNew || oldC.UpdatedAt.After(newC.UpdatedAt) {
		oldC.Account = newKey
		updated, err := json.Marshal(oldC)
		if err != nil || atomicfile.Write(newPath, updated, 0o600) != nil {
			return
		}
	} else if newC.Account != newKey {
		newC.Account = newKey
		if updated, err := json.Marshal(newC); err == nil {
			_ = atomicfile.Write(newPath, updated, 0o600)
		}
	}
	if removeOld {
		_ = accounts.Removed(oldPath)
	}
}

func migrateActiveQuotaMirrorLocked(q QuotaStore, oldKey, newKey string) {
	activePath := q.activePath()
	data, err := os.ReadFile(activePath)
	if err != nil {
		return
	}
	var activeC cachedQuota
	if json.Unmarshal(data, &activeC) != nil || activeC.UpdatedAt.IsZero() || activeC.Account != oldKey {
		return
	}
	slotPath := q.slotPathByKey(newKey)
	chosen := activeC
	if slotData, err := os.ReadFile(slotPath); err == nil {
		var slotC cachedQuota
		if json.Unmarshal(slotData, &slotC) == nil && !slotC.UpdatedAt.IsZero() && !activeC.UpdatedAt.After(slotC.UpdatedAt) {
			chosen = slotC
		}
	}
	chosen.Account = newKey
	if updated, err := json.Marshal(chosen); err == nil {
		_ = atomicfile.Write(slotPath, updated, 0o600)
		_ = atomicfile.Write(activePath, updated, 0o600)
	}
}

func activeMirrorHasAccount(path, want string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var c cachedQuota
	return json.Unmarshal(data, &c) == nil && !c.UpdatedAt.IsZero() && c.Account == want
}

func (s *Store) removeQuotaSlot(home, key string) {
	if key == "" {
		return
	}
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	q := QuotaStore{Store: s, Home: home}
	_ = accounts.Removed(q.slotPathByKey(key))
}

// cleanOrphanQuotaCache 清理同前缀下已不属于任何归档槽位或活跃凭据的历史 16 位十六进制缓存文件。
func (s *Store) cleanOrphanQuotaCache(home string, validKeys map[string]bool) {
	dir := filepath.Join(home, quotaRelDir)
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := s.spec.QuotaPrefix + "-"
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		stem, ok := strings.CutPrefix(e.Name(), prefix)
		if !ok {
			continue
		}
		stem, ok = strings.CutSuffix(stem, ".json")
		if !ok || !isShortHexKey(stem) || validKeys[stem] {
			continue
		}
		_ = accounts.Removed(filepath.Join(dir, e.Name()))
	}
}

func isShortHexKey(s string) bool {
	if len(s) != 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func (s *Store) syncQuotaCache(home string) {
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	q := QuotaStore{Store: s, Home: home}
	if key, _, ok := q.activeEligible(); ok {
		if data, err := os.ReadFile(q.slotPathByKey(key)); err == nil {
			_ = atomicfile.Write(q.activePath(), data, 0o600)
			return
		}
	}
	_ = accounts.Removed(q.activePath())
}

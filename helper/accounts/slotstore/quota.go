package slotstore

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/atomicfile"
)

const quotaRelDir = ".cache/zeta-quota"

// QuotaStore 读写一台主机上单引擎账号的双槽额度缓存：
// ~/.cache/zeta-quota/<prefix>.json（活跃镜像）与 ~/.cache/zeta-quota/<prefix>-<fp>.json（按账号槽位）。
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

func (q QuotaStore) slotPath(fp string) string {
	return filepath.Join(q.Home, quotaRelDir, q.Store.spec.QuotaPrefix+"-"+PlanKey(fp)+".json")
}

// LoginStamp 返回当前在用可查询额度登录的稳定标识；在中转、未登录或非订阅认证时为空。
func (q QuotaStore) LoginStamp() string {
	fp, _, ok := q.activeEligible()
	if !ok {
		return ""
	}
	return PlanKey(fp)
}

func (q QuotaStore) activeEligible() (fp, plan string, ok bool) {
	ds := q.Store.LoadDiskState(q.Home)
	if q.Store.activeRelayFromState(q.Home, ds) != "" {
		return "", "", false
	}
	fp, info := q.Store.inspectActiveCred(q.Home)
	if !info.Valid || !info.QuotaEligible {
		return "", "", false
	}
	return fp, ds.Plans[PlanKey(fp)], true
}

func (q QuotaStore) getForFP(fp, fallbackPlan string) (*accounts.Snapshot, error) {
	key := PlanKey(fp)
	if snap, err := q.loadCachedQuota(q.activePath(), key, fallbackPlan); snap != nil || err != nil {
		return snap, err
	}
	return q.loadCachedQuota(q.slotPath(fp), key, fallbackPlan)
}

// Get 读取当前在用账号最近一次缓存的额度；在中转、未登录或尚无读数时返回 nil。
func (q QuotaStore) Get() (*accounts.Snapshot, error) {
	fp, plan, ok := q.activeEligible()
	if !ok {
		return nil, nil
	}
	return q.getForFP(fp, plan)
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
	return &snap, nil
}

func (q QuotaStore) normalizeSnapshot(s accounts.Snapshot, fallbackPlan string) accounts.Snapshot {
	s.Subscription = cmp.Or(s.Subscription, q.Store.spec.Subscription)
	s.Plan = cmp.Or(fallbackPlan, s.Plan, q.Store.spec.DefaultPlan)
	return s
}

// Usage 解析并保存一次额度应答（兼容 accounts.ParseUsage 输入格式）。
func (q QuotaStore) Usage(raw []byte, now time.Time) (accounts.Snapshot, bool, error) {
	parsed, err := accounts.ParseUsage(raw, now)
	if err != nil {
		return accounts.Snapshot{}, false, err
	}
	q.Store.quotaMu.Lock()
	defer q.Store.quotaMu.Unlock()
	fp, plan, ok := q.activeEligible()
	parsed = q.normalizeSnapshot(parsed, plan)
	if !ok {
		return parsed.At(now), true, nil
	}
	prev, err := q.getForFP(fp, plan)
	if err != nil {
		return accounts.Snapshot{}, false, err
	}
	merged, fresh := accounts.MergeUsage(prev, parsed, now)
	if !fresh {
		return merged, false, nil
	}
	if err := q.save(fp, merged); err != nil {
		return accounts.Snapshot{}, false, err
	}
	return merged, true, nil
}

// Event 将一条 rate_limit_event 并入当前账号额度。
func (q QuotaStore) Event(info []byte, now time.Time) (accounts.Snapshot, bool, error) {
	q.Store.quotaMu.Lock()
	defer q.Store.quotaMu.Unlock()
	fp, plan, ok := q.activeEligible()
	if !ok {
		return accounts.Snapshot{}, false, nil
	}
	prev, err := q.getForFP(fp, plan)
	if err != nil {
		return accounts.Snapshot{}, false, err
	}
	snap, changed, err := accounts.ApplyEvent(prev, info, now)
	if err != nil {
		return snap, changed, err
	}
	snap = q.normalizeSnapshot(snap, plan)
	if !changed {
		return snap, false, nil
	}
	return snap, true, q.save(fp, snap)
}

func (q QuotaStore) save(fp string, snap accounts.Snapshot) error {
	data, err := json.Marshal(cachedQuota{Account: PlanKey(fp), Snapshot: snap})
	if err != nil {
		return err
	}
	if err := atomicfile.Write(q.slotPath(fp), data, 0o600); err != nil {
		return err
	}
	return atomicfile.Write(q.activePath(), data, 0o600)
}

func (s *Store) migrateQuotaSlot(home, oldFP, newFP string) {
	oldKey, newKey := PlanKey(oldFP), PlanKey(newFP)
	if oldKey == "" || newKey == "" || oldKey == newKey {
		return
	}
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	q := QuotaStore{Store: s, Home: home}
	oldPath := q.slotPath(oldFP)
	data, err := os.ReadFile(oldPath)
	if err != nil {
		return
	}
	var c cachedQuota
	if json.Unmarshal(data, &c) != nil || c.UpdatedAt.IsZero() {
		return
	}
	c.Account = newKey
	if updated, err := json.Marshal(c); err == nil {
		if atomicfile.Write(q.slotPath(newFP), updated, 0o600) == nil {
			_ = accounts.Removed(oldPath)
		}
	}
}

func (s *Store) syncQuotaCache(home string) {
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	q := QuotaStore{Store: s, Home: home}
	if fp, _, ok := q.activeEligible(); ok {
		if data, err := os.ReadFile(q.slotPath(fp)); err == nil {
			_ = atomicfile.Write(q.activePath(), data, 0o600)
			return
		}
	}
	_ = accounts.Removed(q.activePath())
}

package phonehub

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
)

const (
	// maxNotificationPayloadBytes 是单次 phone.sync_notifications 原始请求体的最大字节数（256 KiB）。
	maxNotificationPayloadBytes = 256 << 10
	// maxNotificationBatchItems 是单次 phone.sync_notifications 允许同步的最大条数。
	maxNotificationBatchItems = 100
	// notificationDedupWindow 是 dedup_key 去重窗口（48 小时）。
	notificationDedupWindow = 48 * time.Hour
	// maxNotificationRecentKeys 是 sync-state.json 中保留的去重键上限。
	maxNotificationRecentKeys = 10000
)

// NotificationItem 是手机端同步到主机的单条完整通知记录。
type NotificationItem struct {
	Seq      int64  `json:"seq"`
	DedupKey string `json:"dedup_key"`
	SbnKey   string `json:"sbn_key"`
	Pkg      string `json:"pkg"`
	PostTime int64  `json:"post_time"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Ongoing  bool   `json:"ongoing"`
	Category string `json:"category"`
}

type syncNotificationsRequest struct {
	DeviceID  string             `json:"device_id"`
	Device    string             `json:"device"`
	ArchiveID string             `json:"archive_id,omitempty"`
	Items     []NotificationItem `json:"items"`
}

// SyncNotificationsResult 是 phone.sync_notifications 的应答。
type SyncNotificationsResult struct {
	AckedMaxSeq int64 `json:"acked_max_seq"`
	Accepted    int   `json:"accepted"`
	Deduped     int   `json:"deduped"`
}

type notifDeviceMeta struct {
	DeviceID  string `json:"device_id"`
	Device    string `json:"device"`
	UpdatedAt int64  `json:"updated_at"`
}

type notifSyncState struct {
	ArchiveID    string           `json:"archive_id,omitempty"`
	LastAckedSeq int64            `json:"last_acked_seq"`
	UpdatedAt    int64            `json:"updated_at"`
	RecentKeys   map[string]int64 `json:"recent_keys"`
}

func (h *Hub) handleSyncNotifications(raw []byte) (any, error) {
	if len(raw) > maxNotificationPayloadBytes {
		return nil, fmt.Errorf("notification sync payload too large: %d bytes (max %d)", len(raw), maxNotificationPayloadBytes)
	}
	var req syncNotificationsRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	if len(req.Items) > maxNotificationBatchItems {
		return nil, fmt.Errorf("too many notification items: %d (max %d)", len(req.Items), maxNotificationBatchItems)
	}
	if h.dataDir == "" {
		return nil, errors.New("notification storage directory not configured")
	}

	h.notifMu.Lock()
	defer h.notifMu.Unlock()

	now := h.now()
	nowMs := now.UnixMilli()

	notifRoot := filepath.Join(h.dataDir, "notifications")
	devDir := filepath.Join(notifRoot, SanitizeDeviceID(req.DeviceID))
	if err := ensurePrivateDir(notifRoot); err != nil {
		return nil, err
	}
	if err := ensurePrivateDir(devDir); err != nil {
		return nil, err
	}

	devMetaBytes, err := json.Marshal(notifDeviceMeta{
		DeviceID:  req.DeviceID,
		Device:    req.Device,
		UpdatedAt: nowMs,
	})
	if err != nil {
		return nil, err
	}
	if err := atomicfile.Write(filepath.Join(devDir, "device.json"), append(devMetaBytes, '\n'), 0o600); err != nil {
		return nil, err
	}

	statePath := filepath.Join(devDir, "sync-state.json")
	state, err := loadNotifSyncState(statePath)
	if err != nil {
		return nil, err
	}
	cutoff := nowMs - notificationDedupWindow.Milliseconds()
	for k, ts := range state.RecentKeys {
		if ts < cutoff {
			delete(state.RecentKeys, k)
		}
	}

	var maxBatchSeq int64
	for _, item := range req.Items {
		if item.Seq > maxBatchSeq {
			maxBatchSeq = item.Seq
		}
	}
	if req.ArchiveID != "" {
		if state.ArchiveID != "" && state.ArchiveID != req.ArchiveID {
			state.LastAckedSeq = 0
		} else if state.ArchiveID == "" && state.LastAckedSeq > 0 && len(req.Items) > 0 && maxBatchSeq < state.LastAckedSeq {
			state.LastAckedSeq = 0
		}
		state.ArchiveID = req.ArchiveID
	}

	watermark := state.LastAckedSeq
	maxSeq := state.LastAckedSeq
	accepted := 0
	deduped := 0
	byDate := map[string][]byte{}
	keysByDate := map[string][]string{}
	seenInBatch := map[string]struct{}{}
	var dateOrder []string

	for _, item := range req.Items {
		if item.Seq > maxSeq {
			maxSeq = item.Seq
		}
		if item.Seq <= watermark {
			deduped++
			continue
		}
		key := notificationDedupKey(item)
		if _, exists := state.RecentKeys[key]; exists {
			deduped++
			continue
		}
		if _, dup := seenInBatch[key]; dup {
			deduped++
			continue
		}

		line, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		day := notificationDay(item.PostTime, now)
		if _, ok := byDate[day]; !ok {
			dateOrder = append(dateOrder, day)
		}
		buf := append(byDate[day], line...)
		byDate[day] = append(buf, '\n')
		keysByDate[day] = append(keysByDate[day], key)
		seenInBatch[key] = struct{}{}
		accepted++
	}

	slices.Sort(dateOrder)
	for _, day := range dateOrder {
		if err := appendPrivateFile(filepath.Join(devDir, day+".jsonl"), byDate[day]); err != nil {
			return nil, err
		}
		for _, k := range keysByDate[day] {
			state.RecentKeys[k] = nowMs
		}
		capRecentKeys(state.RecentKeys, maxNotificationRecentKeys)
		state.UpdatedAt = nowMs
		if err := saveNotifSyncState(statePath, state); err != nil {
			return nil, err
		}
	}

	capRecentKeys(state.RecentKeys, maxNotificationRecentKeys)
	state.LastAckedSeq = maxSeq
	state.UpdatedAt = nowMs
	if err := saveNotifSyncState(statePath, state); err != nil {
		return nil, err
	}

	return SyncNotificationsResult{
		AckedMaxSeq: state.LastAckedSeq,
		Accepted:    accepted,
		Deduped:     deduped,
	}, nil
}

func notificationDedupKey(item NotificationItem) string {
	if item.DedupKey != "" {
		return item.DedupKey
	}
	sum := sha256.New()
	fmt.Fprintf(sum, "%s\x00%s\x00%d\x00%s\x00%s\x00%t\x00%s",
		item.SbnKey, item.Pkg, item.PostTime, item.Title, item.Body, item.Ongoing, item.Category)
	return "fallback:" + hex.EncodeToString(sum.Sum(nil))
}

func capRecentKeys(keys map[string]int64, limit int) {
	if limit <= 0 || len(keys) <= limit {
		return
	}
	type entry struct {
		key string
		ts  int64
	}
	all := make([]entry, 0, len(keys))
	for k, ts := range keys {
		all = append(all, entry{key: k, ts: ts})
	}
	slices.SortFunc(all, func(a, b entry) int {
		if c := cmp.Compare(a.ts, b.ts); c != 0 {
			return c
		}
		return cmp.Compare(a.key, b.key)
	})
	for i := range len(all) - limit {
		delete(keys, all[i].key)
	}
}

func saveNotifSyncState(path string, state notifSyncState) error {
	stateBytes, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(stateBytes, '\n'), 0o600)
}

func notificationDay(postTimeMs int64, now time.Time) string {
	if postTimeMs > 0 {
		return time.UnixMilli(postTimeMs).Local().Format("2006-01-02")
	}
	return now.Local().Format("2006-01-02")
}

func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return ensurePrivateMode(dir, 0o700)
}

func ensurePrivateMode(path string, mode os.FileMode) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm() != mode {
		return os.Chmod(path, mode)
	}
	return nil
}

func loadNotifSyncState(path string) (notifSyncState, error) {
	st := notifSyncState{RecentKeys: map[string]int64{}}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return notifSyncState{}, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return st, nil
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return notifSyncState{}, err
	}
	if st.RecentKeys == nil {
		st.RecentKeys = map[string]int64{}
	}
	return st, nil
}

func appendPrivateFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	if info.Mode().Perm() != 0o600 {
		if err := f.Chmod(0o600); err != nil {
			_ = f.Close()
			return err
		}
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

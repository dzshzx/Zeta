package phonehub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
)

func TestToolCacheV2PerDeviceSlotsAndCompatPointer(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"0123456789AB", "0123456789ab"},
		{"../Evil/Device_ID-1!", "evildevice_id-1"},
		{"   ", "default"},
		{"!!!", "default"},
	}
	for _, tc := range cases {
		if got := SanitizeDeviceID(tc.in); got != tc.want {
			t.Errorf("SanitizeDeviceID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	coreDir := t.TempDir()
	cachePath := CachePath(coreDir)
	hub := New(Options{ZetaName: "zeta", CachePath: cachePath})
	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)

	provider := dialTestCore(t, p)
	provider.send(t, map[string]any{
		"id":           "r1",
		"method":       "phone.register",
		"tools":        []map[string]any{{"name": "screen"}, {"name": "release_gui"}},
		"instructions": "instr-1",
		"device":       "Xiaomi 17",
		"device_id":    "AABBCC001122",
	})
	if ok, _ := provider.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register device 1 failed")
	}

	dev1Path := DeviceCachePath(coreDir, "AABBCC001122")
	if info, err := os.Stat(filepath.Dir(dev1Path)); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("device cache dir mode = %v err=%v, want 0700", info, err)
	}
	if info, err := os.Stat(dev1Path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("device cache file mode = %v err=%v, want 0600", info, err)
	}
	if info, err := os.Stat(cachePath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("compat cache file mode = %v err=%v, want 0600", info, err)
	}

	// Register a second device; compat pointer moves to device 2, while device 1 slot remains intact.
	provider.send(t, map[string]any{
		"id":           "r2",
		"method":       "phone.register",
		"tools":        []map[string]any{{"name": "tap"}},
		"instructions": "instr-2",
		"device":       "Pixel 9",
		"device_id":    "ddeeff334455",
	})
	if ok, _ := provider.readMap(t)["ok"].(bool); !ok {
		t.Fatal("register device 2 failed")
	}

	c1, err := ReadCacheForDevice(coreDir, "AABBCC001122")
	if err != nil {
		t.Fatalf("ReadCacheForDevice dev1: %v", err)
	}
	if c1.DeviceID != "AABBCC001122" || c1.Device != "Xiaomi 17" || len(c1.Tools) != 2 || c1.Instructions != "instr-1" {
		t.Fatalf("unexpected dev1 cache: %+v", c1)
	}

	c2, err := ReadCacheForDevice(coreDir, "ddeeff334455")
	if err != nil {
		t.Fatalf("ReadCacheForDevice dev2: %v", err)
	}
	if c2.DeviceID != "ddeeff334455" || c2.Device != "Pixel 9" || len(c2.Tools) != 1 {
		t.Fatalf("unexpected dev2 cache: %+v", c2)
	}

	// Missing device slot or empty deviceID falls back to compat pointer (device 2).
	fallback, err := ReadCacheForDevice(coreDir, "nonexistent")
	if err != nil || fallback.DeviceID != "ddeeff334455" {
		t.Fatalf("fallback nonexistent = %+v err=%v", fallback, err)
	}
	emptyFallback, err := ReadCacheForDevice(coreDir, "")
	if err != nil || emptyFallback.DeviceID != "ddeeff334455" {
		t.Fatalf("fallback empty = %+v err=%v", emptyFallback, err)
	}
}

func TestPhoneSyncNotifications(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.Local)
	hub := New(Options{
		ZetaName: "zeta",
		DataDir:  dataDir,
	})
	hub.now = func() time.Time { return now }

	var mux core.Mux
	mux.Handle("phone.", hub)
	p, _, _ := startTestCore(t, &mux, time.Minute)
	cl := dialTestCore(t, p)

	postTime1 := time.Date(2026, 6, 14, 22, 30, 0, 0, time.Local).UnixMilli()
	postTime2 := time.Date(2026, 6, 15, 9, 15, 0, 0, time.Local).UnixMilli()

	// 1. First batch: 3 items, one with duplicate dedup_key inside same batch, one with post_time=0 (uses now).
	cl.send(t, map[string]any{
		"id":        "s1",
		"method":    "phone.sync_notifications",
		"device_id": "0123456789AB",
		"device":    "Xiaomi 17",
		"items": []NotificationItem{
			{
				Seq: 10, DedupKey: "k-1", SbnKey: "0|com.chat|1|tag|1000",
				Pkg: "com.chat", PostTime: postTime1, Title: "Alice",
				Body: "Verification code 123456", Ongoing: false, Category: "msg",
			},
			{
				Seq: 11, DedupKey: "k-1", SbnKey: "0|com.chat|1|tag|1000",
				Pkg: "com.chat", PostTime: postTime1, Title: "Alice",
				Body: "Verification code 123456", Ongoing: false, Category: "msg",
			},
			{
				Seq: 12, DedupKey: "k-2", SbnKey: "0|com.bank|2||1001",
				Pkg: "com.bank", PostTime: 0, Title: "Bank",
				Body: "Card ending 8899 charged $12.34", Ongoing: true, Category: "status",
			},
		},
	})
	rep := cl.readMap(t)
	if ok, _ := rep["ok"].(bool); !ok {
		t.Fatalf("sync batch 1 failed: %v", rep)
	}
	res := rep["result"].(map[string]any)
	if res["acked_max_seq"] != float64(12) || res["accepted"] != float64(2) || res["deduped"] != float64(1) {
		t.Fatalf("unexpected batch 1 result: %v", res)
	}
	if !hub.Idle() {
		t.Fatal("hub must remain idle after phone.sync_notifications")
	}

	// Verify directory and file permissions + contents.
	notifRoot := filepath.Join(dataDir, "notifications")
	devDir := filepath.Join(notifRoot, "0123456789ab")
	for _, dir := range []string{notifRoot, devDir} {
		if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("dir %s mode = %v err=%v, want 0700", dir, info, err)
		}
	}
	for _, f := range []string{
		filepath.Join(devDir, "device.json"),
		filepath.Join(devDir, "sync-state.json"),
		filepath.Join(devDir, "2026-06-14.jsonl"),
		filepath.Join(devDir, "2026-06-15.jsonl"),
	} {
		if info, err := os.Stat(f); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("file %s mode = %v err=%v, want 0600", f, info, err)
		}
	}

	devBytes, err := os.ReadFile(filepath.Join(devDir, "device.json"))
	if err != nil {
		t.Fatal(err)
	}
	var devMeta notifDeviceMeta
	if err := json.Unmarshal(devBytes, &devMeta); err != nil {
		t.Fatal(err)
	}
	if devMeta.DeviceID != "0123456789AB" || devMeta.Device != "Xiaomi 17" || devMeta.UpdatedAt != now.UnixMilli() {
		t.Fatalf("unexpected device.json: %+v", devMeta)
	}

	day1Bytes, err := os.ReadFile(filepath.Join(devDir, "2026-06-14.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(day1Bytes), "Verification code 123456") || !strings.Contains(string(day1Bytes), `"ongoing":false`) {
		t.Fatalf("2026-06-14.jsonl missing unredacted content: %s", day1Bytes)
	}
	day2Bytes, err := os.ReadFile(filepath.Join(devDir, "2026-06-15.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(day2Bytes), "Card ending 8899 charged $12.34") || !strings.Contains(string(day2Bytes), `"ongoing":true`) {
		t.Fatalf("2026-06-15.jsonl missing unredacted content: %s", day2Bytes)
	}

	// 2. Watermark idempotency + dedup_key within 48h.
	now = now.Add(24 * time.Hour)
	cl.send(t, map[string]any{
		"id":        "s2",
		"method":    "phone.sync_notifications",
		"device_id": "0123456789AB",
		"device":    "Xiaomi 17",
		"items": []NotificationItem{
			{Seq: 12, DedupKey: "k-new-but-old-seq", Pkg: "com.a", PostTime: postTime2, Title: "OldSeq"},
			{Seq: 13, DedupKey: "k-1", Pkg: "com.chat", PostTime: postTime2, Title: "DupKeyWithin48h"},
			{Seq: 14, DedupKey: "k-3", Pkg: "com.mail", PostTime: postTime2, Title: "Fresh", Body: "Hello"},
		},
	})
	rep2 := cl.readMap(t)
	if ok, _ := rep2["ok"].(bool); !ok {
		t.Fatalf("sync batch 2 failed: %v", rep2)
	}
	res2 := rep2["result"].(map[string]any)
	if res2["acked_max_seq"] != float64(14) || res2["accepted"] != float64(1) || res2["deduped"] != float64(2) {
		t.Fatalf("unexpected batch 2 result: %v", res2)
	}

	// 3. After > 48h from batch 1, k-1 is pruned and accepted again with a new seq.
	now = now.Add(25 * time.Hour) // total 49h after batch 1
	cl.send(t, map[string]any{
		"id":        "s3",
		"method":    "phone.sync_notifications",
		"device_id": "0123456789AB",
		"device":    "Xiaomi 17",
		"items": []NotificationItem{
			{Seq: 15, DedupKey: "k-1", Pkg: "com.chat", PostTime: now.UnixMilli(), Title: "Reappeared"},
		},
	})
	rep3 := cl.readMap(t)
	if ok, _ := rep3["ok"].(bool); !ok {
		t.Fatalf("sync batch 3 failed: %v", rep3)
	}
	res3 := rep3["result"].(map[string]any)
	if res3["acked_max_seq"] != float64(15) || res3["accepted"] != float64(1) || res3["deduped"] != float64(0) {
		t.Fatalf("expected k-1 accepted after 48h prune, got %v", res3)
	}

	// 4. Reject > 100 items.
	tooMany := make([]NotificationItem, 101)
	for i := range tooMany {
		tooMany[i] = NotificationItem{Seq: int64(100 + i), Pkg: "com.x"}
	}
	cl.send(t, map[string]any{
		"id":        "s4",
		"method":    "phone.sync_notifications",
		"device_id": "0123456789AB",
		"items":     tooMany,
	})
	rep4 := cl.readMap(t)
	if ok, _ := rep4["ok"].(bool); ok {
		t.Fatalf("expected error for >100 items, got %v", rep4)
	}

	// 5. Reject payload > 256 KiB.
	cl.send(t, map[string]any{
		"id":        "s5",
		"method":    "phone.sync_notifications",
		"device_id": "0123456789AB",
		"items": []NotificationItem{
			{Seq: 200, Pkg: "com.huge", Body: strings.Repeat("x", maxNotificationPayloadBytes+100)},
		},
	})
	rep5 := cl.readMap(t)
	if ok, _ := rep5["ok"].(bool); ok {
		t.Fatalf("expected error for >256 KiB payload, got %v", rep5)
	}
}

func TestPhoneSyncNotificationsArchiveResetFallbackKeyCapAndPartialFailure(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.Local)
	hub := New(Options{ZetaName: "zeta", DataDir: dataDir})
	hub.now = func() time.Time { return now }

	sync := func(req map[string]any) (SyncNotificationsResult, error) {
		b, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		v, err := hub.handleSyncNotifications(b)
		if err != nil {
			return SyncNotificationsResult{}, err
		}
		return v.(SyncNotificationsResult), nil
	}

	// 1. Archive reset & migration: empty DedupKey uses deterministic fallback key; ArchiveID change resets watermark but keeps 48h RecentKeys.
	res1, err := sync(map[string]any{
		"device_id": "dev-1",
		"device":    "Phone",
		"items": []NotificationItem{
			{Seq: 50, DedupKey: "k-keep", Pkg: "com.a", PostTime: now.UnixMilli(), Title: "T1", Body: "B1"},
			{Seq: 51, DedupKey: "", SbnKey: "sbn-1", Pkg: "com.a", PostTime: now.UnixMilli(), Title: "NoKey", Body: "Body"},
		},
	})
	if err != nil || res1.AckedMaxSeq != 51 || res1.Accepted != 2 || res1.Deduped != 0 {
		t.Fatalf("res1 = %+v err=%v", res1, err)
	}

	// Migration from empty ArchiveID -> "arch-2" with maxBatchSeq(5) < LastAckedSeq(51) resets watermark while preserving dedup keys.
	res2, err := sync(map[string]any{
		"device_id":  "dev-1",
		"device":     "Phone",
		"archive_id": "arch-2",
		"items": []NotificationItem{
			{Seq: 1, DedupKey: "k-keep", Pkg: "com.a", PostTime: now.UnixMilli(), Title: "T1", Body: "B1"},
			{Seq: 2, DedupKey: "", SbnKey: "sbn-1", Pkg: "com.a", PostTime: now.UnixMilli(), Title: "NoKey", Body: "Body"},
			{Seq: 3, DedupKey: "k-new", Pkg: "com.a", PostTime: now.UnixMilli(), Title: "Fresh", Body: "B3"},
		},
	})
	if err != nil || res2.AckedMaxSeq != 3 || res2.Accepted != 1 || res2.Deduped != 2 {
		t.Fatalf("migration res2 = %+v err=%v", res2, err)
	}

	// Explicit ArchiveID change ("arch-2" -> "arch-3") resets watermark even when seq is small.
	res3, err := sync(map[string]any{
		"device_id":  "dev-1",
		"device":     "Phone",
		"archive_id": "arch-3",
		"items": []NotificationItem{
			{Seq: 1, DedupKey: "k-arch3", Pkg: "com.a", PostTime: now.UnixMilli(), Title: "A3", Body: "B"},
		},
	})
	if err != nil || res3.AckedMaxSeq != 1 || res3.Accepted != 1 || res3.Deduped != 0 {
		t.Fatalf("archive change res3 = %+v err=%v", res3, err)
	}

	// 2. Partial multi-day failure: make day-2 path a directory so append fails after day-1 succeeds.
	devDir := filepath.Join(dataDir, "notifications", "dev-1")
	day1 := time.Date(2026, 6, 16, 12, 0, 0, 0, time.Local)
	day2 := time.Date(2026, 6, 17, 12, 0, 0, 0, time.Local)
	day2Path := filepath.Join(devDir, day2.Format("2006-01-02")+".jsonl")
	if err := os.Mkdir(day2Path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := sync(map[string]any{
		"device_id":  "dev-1",
		"device":     "Phone",
		"archive_id": "arch-3",
		"items": []NotificationItem{
			{Seq: 10, DedupKey: "k-day1", Pkg: "com.a", PostTime: day1.UnixMilli(), Title: "Day1", Body: "One"},
			{Seq: 11, DedupKey: "k-day2", Pkg: "com.a", PostTime: day2.UnixMilli(), Title: "Day2", Body: "Two"},
		},
	}); err == nil {
		t.Fatal("expected partial multi-day failure when day2 is a directory")
	}

	// Repair day2 path and retry exact same batch: day1 must NOT be duplicated, LastAckedSeq must advance to 11.
	if err := os.Remove(day2Path); err != nil {
		t.Fatal(err)
	}
	resRetry, err := sync(map[string]any{
		"device_id":  "dev-1",
		"device":     "Phone",
		"archive_id": "arch-3",
		"items": []NotificationItem{
			{Seq: 10, DedupKey: "k-day1", Pkg: "com.a", PostTime: day1.UnixMilli(), Title: "Day1", Body: "One"},
			{Seq: 11, DedupKey: "k-day2", Pkg: "com.a", PostTime: day2.UnixMilli(), Title: "Day2", Body: "Two"},
		},
	})
	if err != nil || resRetry.AckedMaxSeq != 11 || resRetry.Accepted != 1 || resRetry.Deduped != 1 {
		t.Fatalf("retry res = %+v err=%v", resRetry, err)
	}
	day1Bytes, err := os.ReadFile(filepath.Join(devDir, day1.Format("2006-01-02")+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(day1Bytes), "\n"); got != 1 {
		t.Fatalf("day1 jsonl duplicated on retry: %d lines (%s)", got, day1Bytes)
	}

	// 3. RecentKeys cap at 10,000 entries evicts oldest timestamps.
	keys := make(map[string]int64, maxNotificationRecentKeys+50)
	for i := range maxNotificationRecentKeys + 50 {
		keys[string(rune('a'+(i%26)))+strings.Repeat("k", 1)+time.UnixMilli(int64(i)).UTC().Format("150405.000")] = int64(i)
	}
	capRecentKeys(keys, maxNotificationRecentKeys)
	if len(keys) != maxNotificationRecentKeys {
		t.Fatalf("capRecentKeys left %d entries, want %d", len(keys), maxNotificationRecentKeys)
	}
	oldestKey := string(rune('a')) + "k" + time.UnixMilli(0).UTC().Format("150405.000")
	if _, still := keys[oldestKey]; still {
		t.Fatalf("expected oldest key to be evicted")
	}
}

func TestPhoneHubHandleRegisterGenerationGuard(t *testing.T) {
	// 1. Back-to-back registers from two DIFFERENT phones A and B:
	// both must persist their own per-device slot files, while only the latest updates the compat pointer.
	t.Run("distinct-devices-both-persist-slots", func(t *testing.T) {
		cachePath := CachePath(t.TempDir())
		hub := New(Options{ZetaName: "zeta", CachePath: cachePath})
		hub.cacheMu.Lock()

		doneA := make(chan struct{})
		doneB := make(chan struct{})
		go func() {
			defer close(doneA)
			_, _ = hub.handleRegister(nil, []byte(`{"device":"Phone A","device_id":"dev-a","tools":[{"name":"tool_a"}],"instructions":"instr-a"}`))
		}()
		for range 1000 {
			hub.mu.Lock()
			g := hub.cachePtrGen
			hub.mu.Unlock()
			if g == 1 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		go func() {
			defer close(doneB)
			_, _ = hub.handleRegister(nil, []byte(`{"device":"Phone B","device_id":"dev-b","tools":[{"name":"tool_b"}],"instructions":"instr-b"}`))
		}()
		for range 1000 {
			hub.mu.Lock()
			g := hub.cachePtrGen
			hub.mu.Unlock()
			if g == 2 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		hub.cacheMu.Unlock()
		<-doneA
		<-doneB

		compat, err := ReadCache(cachePath)
		if err != nil {
			t.Fatal(err)
		}
		if compat.DeviceID != "dev-b" || compat.Device != "Phone B" || compat.Instructions != "instr-b" {
			t.Fatalf("compat pointer should hold latest device dev-b: %+v", compat)
		}
		slotA, err := ReadCache(DeviceCachePath(filepath.Dir(cachePath), "dev-a"))
		if err != nil || slotA.DeviceID != "dev-a" || slotA.Device != "Phone A" || slotA.Instructions != "instr-a" {
			t.Fatalf("dev-a slot must still be persisted: %+v err=%v", slotA, err)
		}
		slotB, err := ReadCache(DeviceCachePath(filepath.Dir(cachePath), "dev-b"))
		if err != nil || slotB.DeviceID != "dev-b" || slotB.Device != "Phone B" || slotB.Instructions != "instr-b" {
			t.Fatalf("dev-b slot must be persisted: %+v err=%v", slotB, err)
		}
	})

	// 2. Back-to-back registers from the SAME device:
	// stale registration must overwrite neither the per-device slot nor the compat pointer.
	t.Run("same-device-stale-dropped", func(t *testing.T) {
		cachePath := CachePath(t.TempDir())
		hub := New(Options{ZetaName: "zeta", CachePath: cachePath})
		hub.cacheMu.Lock()

		done1 := make(chan struct{})
		done2 := make(chan struct{})
		go func() {
			defer close(done1)
			_, _ = hub.handleRegister(nil, []byte(`{"device":"Old","device_id":"dev-a","tools":[{"name":"old"}],"instructions":"old"}`))
		}()
		for range 1000 {
			hub.mu.Lock()
			g := hub.slotGen["dev-a"]
			hub.mu.Unlock()
			if g == 1 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		go func() {
			defer close(done2)
			_, _ = hub.handleRegister(nil, []byte(`{"device":"New","device_id":"dev-a","tools":[{"name":"new"}],"instructions":"new"}`))
		}()
		for range 1000 {
			hub.mu.Lock()
			g := hub.slotGen["dev-a"]
			hub.mu.Unlock()
			if g == 2 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		hub.cacheMu.Unlock()
		<-done1
		<-done2

		compat, err := ReadCache(cachePath)
		if err != nil {
			t.Fatal(err)
		}
		if compat.Device != "New" || compat.Instructions != "new" {
			t.Fatalf("stale register overwrote compat cache: %+v", compat)
		}
		slot, err := ReadCache(DeviceCachePath(filepath.Dir(cachePath), "dev-a"))
		if err != nil {
			t.Fatal(err)
		}
		if slot.Device != "New" || slot.Instructions != "new" {
			t.Fatalf("stale register overwrote dev-a slot: %+v", slot)
		}
	})
}

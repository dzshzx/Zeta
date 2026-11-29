package hub

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 回归测试：id == "local" 时 settings.PinKey("local", "") 返回空前缀，
// migratePins 只迁移无 "/" 的本机置顶键，不能把远程设备的 "r-xxxx/sid" 误迁到 local。
func TestMigratePinsLocalSkipsRemotePrefixedKeys(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }

	h := New(s, d, syncRun, syncRun)
	r1, err := h.AddHost("me@srv1", "", d.Found("srv1"))
	if err != nil {
		t.Fatal(err)
	}
	r2, err := h.AddHost("me@srv2", "", d.Found("srv2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPins([]string{
		settings.PinKey(settings.Local, "local-1"),
		settings.PinKey(settings.Local, "local-2"),
		settings.PinKey(r1.ID, "remote-1"),
		settings.PinKey(r2.ID, "remote-2"),
	}); err != nil {
		t.Fatal(err)
	}

	// 重新加载 Hub 以加载预置的本地置顶键，并启用 local 与全部设备列表
	h = New(s, d, syncRun, syncRun)
	h.SetLocal(hostlink.DebianConfig{
		Rootfs: hostlink.DebianOwnRootfs,
		User:   "zeta",
		Home:   "/home/zeta",
	})
	h.ListAll()
	h.Start()

	// 置顶的请求每台设备同时发几个（fanOut），回调在各自的 goroutine 上
	var mu sync.Mutex
	var localPinned, r1Pinned []string
	var pinnedMu sync.Mutex // 迁移时各个键并发地发 sessions.pin
	d.OnSessions = func(hostID string, c hubtest.Call) {
		if c.Method != "sessions.pin" {
			return
		}
		pinnedMu.Lock()
		defer pinnedMu.Unlock()
		var p struct {
			Session string `json:"session"`
		}
		_ = json.Unmarshal([]byte(c.JSON()), &p)
		mu.Lock()
		defer mu.Unlock()
		switch hostID {
		case settings.Local:
			localPinned = append(localPinned, p.Session)
		case r1.ID:
			r1Pinned = append(r1Pinned, p.Session)
		}
	}

	// local 收到招呼：只迁移 local-1、local-2，绝不碰 r1/r2 的键
	d.Greet(settings.Local, "phone")
	slices.Sort(localPinned)
	if !slices.Equal(localPinned, []string{"local-1", "local-2"}) {
		t.Fatalf("local migrated pins = %v, want [local-1 local-2]", localPinned)
	}
	remaining := s.Pins()
	slices.Sort(remaining)
	wantAfterLocal := []string{settings.PinKey(r1.ID, "remote-1"), settings.PinKey(r2.ID, "remote-2")}
	slices.Sort(wantAfterLocal)
	if !slices.Equal(remaining, wantAfterLocal) {
		t.Fatalf("settings.Pins after local migrate = %v, want %v", remaining, wantAfterLocal)
	}

	// r1 收到招呼：只迁移 remote-1，r2 的键仍留着
	d.Greet(r1.ID, "srv1")
	if !slices.Equal(r1Pinned, []string{"remote-1"}) {
		t.Fatalf("r1 migrated pins = %v, want [remote-1]", r1Pinned)
	}
	remaining = s.Pins()
	wantAfterR1 := []string{settings.PinKey(r2.ID, "remote-2")}
	if !slices.Equal(remaining, wantAfterR1) {
		t.Fatalf("settings.Pins after r1 migrate = %v, want %v", remaining, wantAfterR1)
	}
}

func TestSyncPinsPersistsAndMigratesAlreadyGreetedDevice(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }

	h := New(s, d, syncRun, syncRun)
	r1, err := h.AddHost("me@srv1", "", d.Found("srv1"))
	if err != nil {
		t.Fatal(err)
	}
	h.Start()
	d.Greet(r1.ID, "srv1")

	var migrated []string
	d.OnSessions = func(hostID string, c hubtest.Call) {
		if hostID == r1.ID && c.Method == "sessions.pin" {
			var p struct {
				Session string `json:"session"`
			}
			_ = json.Unmarshal([]byte(c.JSON()), &p)
			migrated = append(migrated, p.Session)
		}
	}

	if err := h.SyncPins([]string{"local-a", settings.PinKey(r1.ID, "s-restored"), "local-a", " "}); err != nil {
		t.Fatalf("SyncPins: %v", err)
	}
	if !slices.Equal(migrated, []string{"s-restored"}) {
		t.Fatalf("already-greeted host migrated = %v, want [s-restored]", migrated)
	}
	if got := s.Pins(); !slices.Equal(got, []string{"local-a"}) {
		t.Fatalf("remaining pins = %v, want [local-a]", got)
	}
}

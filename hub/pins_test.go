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

func TestMigratePinsLocalSkipsRemotePrefixedKeys(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }

	h := New(s, testPorts(d), syncRun, syncRun)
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

	h = New(s, testPorts(d), syncRun, syncRun)
	h.SetLocal(hostlink.DebianConfig{
		Rootfs: hostlink.DebianOwnRootfs,
		User:   "zeta",
		Home:   "/home/zeta",
	})
	h.ListAll()
	h.Start()

	var mu sync.Mutex
	var localPinned, r1Pinned []string
	d.Handle("sessions.pin", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		switch l.Host {
		case settings.Local:
			localPinned = append(localPinned, c.Str("session"))
		case r1.ID:
			r1Pinned = append(r1Pinned, c.Str("session"))
		}
		return json.RawMessage(`{}`), nil
	})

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

	h := New(s, testPorts(d), syncRun, syncRun)
	r1, err := h.AddHost("me@srv1", "", d.Found("srv1"))
	if err != nil {
		t.Fatal(err)
	}
	h.Start()
	d.Greet(r1.ID, "srv1")

	var migrated []string
	d.Handle("sessions.pin", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if l.Host == r1.ID {
			migrated = append(migrated, c.Str("session"))
		}
		return json.RawMessage(`{}`), nil
	})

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

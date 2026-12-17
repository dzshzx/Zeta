package hub

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func TestMigratePinsSkipsOtherHostKeys(t *testing.T) {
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
		"legacy-no-prefix",
		settings.PinKey(r1.ID, "remote-1"),
		settings.PinKey(r2.ID, "remote-2"),
	}); err != nil {
		t.Fatal(err)
	}

	h = New(s, testPorts(d), syncRun, syncRun)
	h.ListAll()
	h.Start()

	var mu sync.Mutex
	var r1Pinned []string
	d.Handle("sessions.pin", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		if l.Host == r1.ID {
			r1Pinned = append(r1Pinned, c.Str("session"))
		}
		return json.RawMessage(`{}`), nil
	})

	d.Greet(r1.ID, "srv1")
	if !slices.Equal(r1Pinned, []string{"remote-1"}) {
		t.Fatalf("r1 migrated pins = %v, want [remote-1]", r1Pinned)
	}
	remaining := s.Pins()
	slices.Sort(remaining)
	wantAfterR1 := []string{"legacy-no-prefix", settings.PinKey(r2.ID, "remote-2")}
	slices.Sort(wantAfterR1)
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

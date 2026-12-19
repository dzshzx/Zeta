package mobile

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestPhoneSyncNotificationsRouteAndProviderReadyEvent(t *testing.T) {
	c, _, l, _ := openChat(t, nil)
	id := fullState(t, c).Devices[0].ID

	readyCh := make(chan Event, 4)
	c.SetEventHandler(func(ev Event) {
		if ev.Type == hub.EventPhoneProviderReady {
			readyCh <- ev
		}
	})

	// Missing backend rejected.
	if errMsg := failure(c, "phone.sync_notifications", `{"items":[]}`); !strings.Contains(errMsg, "missing backend") {
		t.Fatalf("missing backend error = %q", errMsg)
	}
	// Disconnected/unknown backend returns error.
	if errMsg := failure(c, "phone.sync_notifications", `{"backend":"no-such-host","items":[]}`); !strings.Contains(errMsg, "host not connected") {
		t.Fatalf("unknown backend error = %q", errMsg)
	}

	// Registering phone provider emits EventPhoneProviderReady on connected host.
	call[OKReply](t, c, "phone.set_config", map[string]any{
		"enabled":      true,
		"tools":        []map[string]any{{"name": "screen"}},
		"instructions": "phone instr",
		"device":       "Xiaomi 17",
		"device_id":    "0123456789ab",
	})
	select {
	case ev := <-readyCh:
		if ev.Backend != id {
			t.Fatalf("EventPhoneProviderReady backend = %q, want %q", ev.Backend, id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not receive EventPhoneProviderReady after phone.set_config(enabled=true)")
	}

	// Stub core reply for phone.sync_notifications and verify full round-trip.
	var sawDeviceID, sawDevice, sawArchiveID string
	var sawItemCount int
	l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
		if req.Method == "phone.sync_notifications" {
			sawDeviceID = req.Str("device_id")
			sawDevice = req.Str("device")
			sawArchiveID = req.Str("archive_id")
			var payload struct {
				Items []coreapi.PhoneNotificationItem `json:"items"`
			}
			_ = json.Unmarshal([]byte(req.JSON()), &payload)
			sawItemCount = len(payload.Items)
			return json.RawMessage(`{"acked_max_seq":42,"accepted":2,"deduped":1}`), nil
		}
		return nil, nil
	})

	res := call[coreapi.PhoneSyncNotificationsResult](t, c, "phone.sync_notifications", map[string]any{
		"backend":    id,
		"device_id":  "0123456789ab",
		"device":     "Xiaomi 17",
		"archive_id": "arch-1",
		"items": []coreapi.PhoneNotificationItem{
			{Seq: 41, DedupKey: "d1", Pkg: "com.chat", Title: "Hi", Body: "Body 1"},
			{Seq: 42, DedupKey: "d2", Pkg: "com.chat", Title: "Hi", Body: "Body 2"},
		},
	})
	if res.AckedMaxSeq != 42 || res.Accepted != 2 || res.Deduped != 1 {
		t.Fatalf("unexpected sync result: %+v", res)
	}
	if sawDeviceID != "0123456789ab" || sawDevice != "Xiaomi 17" || sawArchiveID != "arch-1" || sawItemCount != 2 {
		t.Fatalf("forwarded params mismatch: device_id=%q device=%q archive_id=%q items=%d", sawDeviceID, sawDevice, sawArchiveID, sawItemCount)
	}
}

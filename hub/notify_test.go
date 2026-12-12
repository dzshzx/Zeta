package hub

import (
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestAlertCarriesPreviewAndSuppressesStopped(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, _ := h.AddHost("a", "", d.Found("a"))

	var got []Alert
	h.OnAlert(func(al Alert) { got = append(got, al) })

	d.PushActivity(a.ID, map[string]hostlink.Activity{"s1": {State: "answering"}})
	if len(got) != 0 {
		t.Fatalf("unexpected initial alerts: %+v", got)
	}

	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 10, TurnOutcome: chat.OutcomeDone, TurnPreview: "已完成通知正文优化"},
	})
	if len(got) != 1 || got[0].Kind != AlertFinished || got[0].Outcome != chat.OutcomeDone || got[0].Preview != "已完成通知正文优化" {
		t.Fatalf("finished alert = %+v", got)
	}

	got = nil
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 20, TurnOutcome: chat.OutcomeStopped},
	})
	if len(got) != 0 {
		t.Fatalf("stopped turn should not alert: %+v", got)
	}

	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "waiting", TurnEnd: 20},
	})
	got = nil
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 30, TurnOutcome: chat.OutcomeStopped},
	})
	if len(got) != 1 || got[0].Kind != AlertSettled {
		t.Fatalf("stopped while waiting should settle: %+v", got)
	}
}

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

	// 首次见到该会话不发提醒
	d.PushActivity(a.ID, map[string]hostlink.Activity{"s1": {State: "answering"}})
	if len(got) != 0 {
		t.Fatalf("unexpected initial alerts: %+v", got)
	}

	// 正常答完一轮：透传结局与回复预览
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 10, TurnOutcome: chat.OutcomeDone, TurnPreview: "已完成通知正文优化"},
	})
	if len(got) != 1 || got[0].Kind != AlertFinished || got[0].Outcome != chat.OutcomeDone || got[0].Preview != "已完成通知正文优化" {
		t.Fatalf("finished alert = %+v", got)
	}

	// 用户手动叫停（非 waiting）：不弹完成提醒
	got = nil
	d.PushActivity(a.ID, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 20, TurnOutcome: chat.OutcomeStopped},
	})
	if len(got) != 0 {
		t.Fatalf("stopped turn should not alert: %+v", got)
	}

	// 等待确认期间被用户叫停：撤掉等待通知，不弹完成通知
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

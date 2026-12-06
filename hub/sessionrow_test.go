package hub

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func TestSessionRowAndGroupsRules(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	h := New(s, testPorts(d), func(f func()) { f() }, func(f func()) { f() })
	h.Start()

	found, err := h.Probe("me@box", "", "")
	if err != nil {
		t.Fatal(err)
	}
	host, err := h.AddHost("me@box", "", found)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)
	todayMS := now.Add(-time.Hour).UnixMilli()
	earlierMS := now.Add(-48 * time.Hour).UnixMilli()

	d.Push(host.ID, hostlink.SessionsUpdate{
		Full: true,
		Upsert: []hostlink.Session{
			{ID: "s1", Backend: host.ID, Title: "活跃会话", Cwd: "/home/me/proj", Updated: todayMS, Replied: todayMS, Created: todayMS},
			{ID: "s2", Backend: host.ID, Title: "更早会话", Cwd: "/home/me/old", Updated: earlierMS, Replied: earlierMS, Created: earlierMS},
		},
	})
	d.PushActivity(host.ID, map[string]hostlink.Activity{
		"s1": {State: "waiting", Tasks: 1},
		"s2": {State: "waiting", Tasks: 2},
	})

	current := hostlink.Session{Backend: host.ID, ID: "s1"}
	local := LocalFromState(chat.State{
		Busy:    true,
		Prompts: []prompt.Prompt{{RequestID: "r1"}},
		Tasks:   []tasks.Task{{ID: "t1", State: tasks.StateRunning}},
	})

	rows := h.SessionRows(now, current, local, "zh-Hans", func(id string) string {
		if id == "s2" {
			return "未发草稿"
		}
		return ""
	})
	if len(rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2", len(rows))
	}
	// s1 是当前会话：保留 waiting，不降级为持续旋转的 answering
	if rows[0].ID != "s1" || !rows[0].Current || rows[0].Status.Activity != Waiting || rows[0].Activity != "waiting" || rows[0].Tasks != 1 {
		t.Fatalf("current row mismatch: %+v", rows[0])
	}
	// s2 不是当前会话：保留 waiting 与草稿
	if rows[1].ID != "s2" || rows[1].Current || rows[1].Status.Activity != Waiting || rows[1].Activity != "waiting" || rows[1].Tasks != 2 || rows[1].Draft != "未发草稿" {
		t.Fatalf("other row mismatch: %+v", rows[1])
	}

	groups := h.VisibleGroups(now, current)
	if len(groups) != 2 || groups[0].Kind != GroupToday || groups[1].Kind != GroupEarlier {
		t.Fatalf("VisibleGroups = %+v", groups)
	}
}

func TestHubSafeRunRecoversPanic(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	h := New(s, testPorts(d), func(f func()) { f() }, func(f func()) { f() })

	// 直接通过 hub 内部 run / post 触发 panic，必须被 recover 隔离而不崩
	h.run(func() { panic("hub run boom") })
	h.post(func() { panic("hub post boom") })

	ran := false
	h.run(func() { ran = true })
	if !ran {
		t.Fatal("hub.run stopped working after panic")
	}
}

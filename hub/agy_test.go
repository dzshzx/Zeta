package hub

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestAddHostDefaultsToAgy(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","harness":"agy"}`)
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	found := d.Found("agybox")
	found.Agy = "0.2.0"
	x, err := h.AddHost("agybox", "", found)
	if err != nil {
		t.Fatal(err)
	}
	h.Start()
	// 核心按主机已安装 CLI 推荐 agy 并经 system.settings 推送给中枢
	d.PushSettings(x.ID, sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		IdleMinutes:    10,
	})
	if h.DefaultHarness(x.ID) != "agy" {
		t.Fatalf("DefaultHarness = %q, want agy", h.DefaultHarness(x.ID))
	}
	convID := h.NewChat()
	calls := d.Chat(x.ID).Took()
	if len(calls) != 1 || calls[0].Method != "conv.open" || calls[0].Str("harness") != "agy" {
		t.Fatalf("NewChat calls: %+v", calls)
	}
	if h.Conv(convID).Harness() != "agy" {
		t.Fatalf("Chat.Harness = %q", h.Conv(convID).Harness())
	}
}

func TestChatHarnessSwitchAndOpenSession(t *testing.T) {
	f := newChatFixture(t)
	convID := f.hub.NewChat()
	f.take()
	if !f.hub.Conv(convID).Conv.CanSwitchHarness() || f.state.Harness != "agy" {
		t.Fatalf("initial state: %+v", f.state)
	}
	f.link().Took()
	f.run(func(conv *chat.Conversation) error {
		return conv.SetHarness(context.Background(), "codex")
	})
	calls := f.link().Took()
	if len(calls) != 1 || calls[0].Method != "conv.harness" || calls[0].Str("value") != "codex" {
		t.Fatalf("SetHarness calls: %+v", calls)
	}
	if f.hub.Conv(convID).Harness() != "codex" {
		t.Fatalf("Harness after switch = %q", f.hub.Conv(convID).Harness())
	}

	f.hub.OpenSession(hostlink.Session{ID: "s-agy", File: "/home/box/.gemini/antigravity/s-agy.pb", Cwd: "/w", Harness: "agy", Backend: f.id})
	calls = f.link().Took()
	if len(calls) != 2 || calls[1].Method != "conv.open" || calls[1].Str("harness") != "agy" {
		t.Fatalf("OpenSession calls: %+v", calls)
	}
	f.link().Push(`{"type":"conv.state","conv":"` + calls[1].Conv() + `","session":"s-agy","harness":"agy"}`)
	f.take()
	if f.state.CanSwitchHarness() || f.state.Harness != "agy" {
		t.Fatalf("reopened state: %+v", f.state)
	}
}

func TestRemoteDualAccountsAndQuotaPush(t *testing.T) {
	f, until := queuedFixture(t)
	r := f.hub.Remote(f.id)
	watches := f.link().QuotaWatches()
	if len(watches) != 2 || watches[0].Str("harness") != "agy" || watches[1].Str("harness") != "codex" {
		t.Fatalf("quota.watch: %+v", watches)
	}
	f.link().Push(`{"type":"quota.snapshot","harness":"agy","snapshot":{"windows":[{"kind":"model_pool","label":"Gemini Pro","used":0.25,"severity":"normal"}],"updatedAt":"2099-01-01T00:00:00Z"},"relay":""}`)
	until("agy 额度推送", func() bool { _, ok := r.QuotaFor(sessionproto.HarnessAgy).Snapshot(); return ok })
	if _, ok := r.QuotaFor(sessionproto.HarnessCodex).Snapshot(); ok {
		t.Fatal("agy 额度推送污染了 codex 额度")
	}

	var gotCode hubtest.Call
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		switch c.Method {
		case "accounts.login_start":
			return json.RawMessage(`{"url":"https://accounts.google.com/o/oauth2/v2/auth?x=1"}`), nil
		case "accounts.login_code":
			gotCode = c
			return json.RawMessage(`{"current":{"name":"agy","email":"agy@example.com","current":true},"accounts":[]}`), nil
		case "quota.get":
			return json.RawMessage(`{"snapshot":null,"fresh":true}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	r.AccountsFor(sessionproto.HarnessAgy).StartLogin()
	until("agy 开始登录", func() bool {
		_, ok := r.AccountsFor(sessionproto.HarnessAgy).Login()
		return ok && r.AccountsFor(sessionproto.HarnessAgy).Working() == ""
	})
	r.AccountsFor(sessionproto.HarnessAgy).SubmitCode("http://localhost:43115/oauth-callback?code=4/0Axyz")
	until("agy 提交回调链接", func() bool { _, ok := r.AccountsFor(sessionproto.HarnessAgy).Login(); return !ok })
	if gotCode.Str("harness") != "agy" || gotCode.Str("code") == "" {
		t.Fatalf("agy login_code: %s", gotCode.JSON())
	}
}

// 登录在浏览器里完成时手机版在后台（静默，额度已退订），账号推送照样收尾登录；别的工具、别的登录的推送不理。
func TestLoginSavedPushFinishesLoginWhileSilent(t *testing.T) {
	f, until := queuedFixture(t)
	r := f.hub.Remote(f.id)
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		switch c.Method {
		case "accounts.login_start":
			return json.RawMessage(`{"url":"https://example.com/auth","id":"boot-7"}`), nil
		case "accounts.list":
			return json.RawMessage(`{"current":{"name":"agy-b","current":true},"accounts":[{"name":"agy-b","current":true}]}`), nil
		case "quota.get":
			return json.RawMessage(`{"snapshot":null}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	svc := r.AccountsFor(sessionproto.HarnessAgy)
	svc.StartLogin()
	until("开始登录", func() bool { _, ok := svc.Login(); return ok && svc.Working() == "" })

	f.hub.SetSilent(true)
	seq := f.hub.QuotaSeq()
	f.link().Push(`{"type":"accounts.login_saved","harness":"codex","login":{"id":"boot-7","name":"codex-b"}}`)
	f.link().Push(`{"type":"accounts.login_saved","harness":"agy","login":{"id":"boot-6","name":"agy-a"}}`)
	until("别的登录的推送处理完", func() bool { return f.hub.QuotaSeq() == seq+2 })
	if _, ok := svc.Login(); !ok {
		t.Fatal("别的登录不该结束这次登录")
	}
	f.link().Push(`{"type":"accounts.login_saved","harness":"agy","login":{"id":"boot-7","name":"agy-b"}}`)
	until("登录收尾", func() bool { _, ok := svc.Login(); return !ok && svc.Working() == "" })
	if svc.LoginSaved() != "agy-b" {
		t.Fatalf("记下的新号 = %q", svc.LoginSaved())
	}
}

func TestAgyQuotaQueriesCoreDirectlyWhenIdle(t *testing.T) {
	f, until := queuedFixture(t)
	r := f.hub.Remote(f.id)
	f.link().Took()
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		switch c.Method {
		case "quota.get":
			return json.RawMessage(`{"snapshot":null,"fresh":false}`), nil
		case "quota.usage":
			return json.RawMessage(`{"fresh":true,"snapshot":{"windows":[{"kind":"model_pool","label":"Gemini Pro","used":0.2,"severity":"normal"}],"updatedAt":"2099-01-01T00:00:00Z"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	r.QuotaFor(sessionproto.HarnessAgy).Refresh(true)
	until("取完 agy 额度", func() bool { return !r.QuotaFor(sessionproto.HarnessAgy).Refreshing() })
	want := []string{"quota.get", "quota.usage"}
	if got := f.link().Methods(); !slices.Equal(got, want) {
		t.Fatalf("methods = %v, want %v", got, want)
	}
	if snap, ok := r.QuotaFor(sessionproto.HarnessAgy).Snapshot(); !ok || len(snap.Windows) != 1 {
		t.Fatalf("snapshot: %+v %v", snap, ok)
	}
}

func TestSessionHarnessNormalizedOnEntry(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	h.received(x.ID, hostlink.SessionsUpdate{
		Full: true,
		Upsert: []hostlink.Session{
			{ID: "s-empty", Backend: x.ID, File: "/f1", Updated: 3},
			{ID: "s-agy", Backend: x.ID, File: "/f2", Harness: " AGY ", Updated: 2},
			{ID: "s-odd", Backend: x.ID, File: "/f3", Harness: "unknown", Updated: 1},
		},
	})
	got := map[string]string{}
	for _, s := range h.Sessions() {
		got[s.ID] = s.Harness
	}
	if got["s-agy"] != sessionproto.HarnessAgy {
		t.Fatalf("received sessions harness = %v", got)
	}
	if _, ok := got["s-empty"]; ok {
		t.Fatalf("empty harness session should be ignored: %v", got)
	}
	if _, ok := got["s-odd"]; ok {
		t.Fatalf("unknown harness session should be ignored: %v", got)
	}

	cur := MergeCurrentSession(&Chat{Backend: x.ID, Session: hostlink.Session{ID: "s-new", Backend: x.ID, Harness: " AGY "}}, nil)
	if cur.Harness != sessionproto.HarnessAgy {
		t.Fatalf("MergeCurrentSession = %q, want agy", cur.Harness)
	}
	row := h.SessionRow(hostlink.Session{ID: "s-raw", Backend: x.ID, Harness: " AGY "}, hostlink.Session{}, Local{}, "zh-Hans", "")
	if row.Harness != sessionproto.HarnessAgy || row.Session.Harness != sessionproto.HarnessAgy {
		t.Fatalf("SessionRow harness = %q / %q", row.Harness, row.Session.Harness)
	}
	ordered := h.Ordered(time.Now(), hostlink.Session{ID: "s-unlisted", Backend: x.ID, Harness: " codex "})
	idx := slices.IndexFunc(ordered, func(s hostlink.Session) bool { return s.ID == "s-unlisted" })
	if idx < 0 || ordered[idx].Harness != sessionproto.HarnessCodex {
		t.Fatalf("withCurrent harness = %+v", ordered)
	}
}

package mobile

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

type fakeAccounts struct {
	mu        sync.Mutex
	current   string
	calls     []hubtest.Call
	ended     bool
	logoutErr error
}

func (f *fakeAccounts) answer(call hubtest.Call) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	switch call.Method {
	case "accounts.switch":
		f.current = call.Str("name")
	case "accounts.logout":
		if f.logoutErr != nil {
			return nil, f.logoutErr
		}
		f.current = ""
	case "accounts.login_start":
		return json.RawMessage(`{"url":"https://accounts.google.com/o/oauth2/v2/auth?x=1"}`), nil
	case "accounts.relay_models":
		return json.RawMessage(`{"models":[{"id":"m1"},{"id":"m2","displayName":"M2"}]}`), nil
	case "quota.get", "quota.usage":
		if f.current == "r1" {
			return quotaAnswer("r1"), nil
		}
		if f.ended {
			return json.RawMessage(`{"snapshot":null,"relay":"","loginEnded":true}`), nil
		}
		return quotaAnswer(""), nil
	case "accounts.list":
		acct := func(name string) map[string]any {
			return map[string]any{"name": name, "email": name + "@x", "plan": "Max", "current": f.current == name, "parked": true,
				"loginEnded": f.ended && f.current == name}
		}
		list := map[string]any{"accounts": []any{acct("a"), acct("b")},
			"relays": []any{map[string]any{"name": "r1", "baseUrl": "https://r1", "hasKey": true, "keyEditable": false,
				"current": f.current == "r1"}}}
		if f.current != "r1" && f.current != "" {
			list["current"] = acct(f.current)
		}
		return json.Marshal(list)
	}
	return json.RawMessage(`{}`), nil
}

func (f *fakeAccounts) called(method string) []hubtest.Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []hubtest.Call
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func accountsCore(t *testing.T) (*Core, string, chan struct{}, *fakeAccounts) {
	t.Helper()
	return accountsCoreWith(t, nil)
}

func accountsCoreWith(t *testing.T, onCall func(f *fakeAccounts, req hubtest.Call) (json.RawMessage, error, bool)) (*Core, string, chan struct{}, *fakeAccounts) {
	t.Helper()
	c, d, changed := newWatchedCore(t)
	f := &fakeAccounts{current: "a"}
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if onCall != nil {
				if res, err, handled := onCall(f, req); handled {
					return res, err
				}
			}
			return f.answer(req)
		})
	}
	id := addBareDevice(t, c)
	call[map[string]bool](t, c, "accounts.open", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool {
		r := c.hub.Remote(id)
		_, loaded := r.AccountsFor("agy").State()
		return loaded && !r.QuotaFor("agy").Refreshing() && r.QuotaFor("agy").Shown()
	})
	return c, id, changed, f
}

func TestAccountsSwitch(t *testing.T) {
	c, id, changed, f := accountsCore(t)
	v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"})
	if !v.Loaded || len(v.Accounts) != 2 || !v.Accounts[0].Current || v.Accounts[1].Current || v.Quota == nil ||
		len(v.Quota.Windows) != 1 || v.Quota.Windows[0].Percent != "已用 42%" || v.Quota.Windows[0].Severity != "warning" {
		t.Fatalf("打开时 %+v", v)
	}
	wantHeadline := v.Quota.Windows[0]
	wantHeadline.Percent = "42%"
	if h := v.Quota.Headline; h == nil || !reflect.DeepEqual(*h, wantHeadline) {
		t.Fatalf("只能显示一个时 %+v", h)
	}
	if len(v.Relays) != 1 || v.Relays[0].KeyEditable || v.Relay != "" {
		t.Fatalf("中转 %+v", v.Relays)
	}

	call[map[string]bool](t, c, "accounts.switch", map[string]string{"id": id, "harness": "agy", "name": "b"})
	until(t, c, changed, func() bool {
		return c.hub.Remote(id).AccountsFor("agy").Working() == "" && len(f.called("accounts.switch")) == 1
	})
	until(t, c, changed, func() bool { return !c.hub.Remote(id).QuotaFor("agy").Refreshing() })
	if v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"}); !v.Accounts[1].Current || v.Problem != "" {
		t.Fatalf("换到 b 后 %+v", v)
	}
	failed(t, c, "accounts.switch", map[string]string{"id": id, "harness": "agy", "name": "nobody"})

	call[map[string]bool](t, c, "relay.switch", map[string]string{"id": id, "harness": "agy", "name": "r1"})
	until(t, c, changed, func() bool {
		return c.hub.Remote(id).AccountsFor("agy").Working() == "" && len(f.called("accounts.switch")) == 2
	})
	until(t, c, changed, func() bool {
		r := c.hub.Remote(id)
		return !r.QuotaFor("agy").Refreshing() && r.QuotaFor("agy").Relay() == "r1"
	})
	if v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"}); v.Relay != "r1" || v.Quota != nil {
		t.Fatalf("在用中转时 relay %q，额度 %+v", v.Relay, v.Quota)
	}
}

func TestAccountsLogin(t *testing.T) {
	c, id, changed, f := accountsCore(t)
	call[map[string]bool](t, c, "accounts.login", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool {
		a := c.hub.Remote(id).AccountsFor("agy")
		_, ok := a.Login()
		return ok && a.Working() == ""
	})
	v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"})
	if v.Login == nil || v.Login.URL != "https://accounts.google.com/o/oauth2/v2/auth?x=1" {
		t.Fatalf("登录 %+v", v.Login)
	}
	call[map[string]bool](t, c, "accounts.code", map[string]string{"id": id, "harness": "agy", "code": "   "})
	if v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"}); v.Login == nil || v.Login.Notice == "" {
		t.Fatalf("空白码 %+v", v.Login)
	}
	call[map[string]bool](t, c, "accounts.code", map[string]string{"id": id, "harness": "agy", "code": "http://localhost:43115/oauth-callback?code=4/0Axyz"})
	until(t, c, changed, func() bool { _, ok := c.hub.Remote(id).AccountsFor("agy").Login(); return !ok })
	if got := f.called("accounts.login_code"); len(got) != 1 || got[0].Str("code") != "http://localhost:43115/oauth-callback?code=4/0Axyz" {
		t.Fatalf("交给设备的 %+v", got)
	}
}

func TestAccountsCancelLoginBeforeURL(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var starts atomic.Int32
	c, id, changed, f := accountsCoreWith(t, func(_ *fakeAccounts, req hubtest.Call) (json.RawMessage, error, bool) {
		if req.Method == "accounts.login_start" && starts.Add(1) == 1 {
			close(started)
			<-release
			return json.RawMessage(`{"url":"https://accounts.google.com/o/oauth2/v2/auth?x=1","id":"boot-1"}`), nil, true
		}
		return nil, nil, false
	})

	call[map[string]bool](t, c, "accounts.login", map[string]string{"id": id, "harness": "agy"})
	<-started
	call[map[string]bool](t, c, "accounts.cancel", map[string]string{"id": id, "harness": "agy"})
	if v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"}); v.Login != nil || v.Working == "" {
		t.Fatalf("取消中不应出现 Login 且 Working 应非空：%+v", v)
	}

	close(release)
	until(t, c, changed, func() bool {
		a := c.hub.Remote(id).AccountsFor("agy")
		return a.Working() == "" && len(f.called("accounts.login_cancel")) == 1
	})
	v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"})
	if v.Login != nil || v.Problem != "" || v.Working != "" {
		t.Fatalf("晚到网址后不应弹出登录：%+v", v)
	}

	call[map[string]bool](t, c, "accounts.login", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool {
		a := c.hub.Remote(id).AccountsFor("agy")
		_, ok := a.Login()
		return ok && a.Working() == ""
	})
	if v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"}); v.Login == nil || v.Login.URL == "" {
		t.Fatalf("取消后再次登录失败：%+v", v)
	}
}

func TestRelayDraft(t *testing.T) {
	c, id, changed, f := accountsCore(t)
	call[map[string]bool](t, c, "relay.edit", map[string]string{"id": id, "harness": "agy", "name": "r1"})
	call[map[string]bool](t, c, "relay.draft", map[string]string{"id": id, "harness": "agy", "name": "改名", "base_url": "https://r2", "model": "m2"})
	v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"})
	if d := v.Draft; d == nil || !d.Ready || !d.CanFetch {
		t.Fatalf("草稿 %+v", v.Draft)
	}
	if r := c.relay.d; r.Create || r.Name != "r1" || r.BaseURL != "https://r2" || r.KeyEditable {
		t.Fatalf("草稿源状态 %+v", r)
	}
	call[map[string]bool](t, c, "relay.fetch", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool { m, ok := c.relay.d.Models(); return ok && len(m) == 2 })
	call[map[string]bool](t, c, "relay.save", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool { return c.relay.saved })
	saved := f.called("accounts.relay_save")
	if len(saved) != 1 || saved[0].Str("name") != "r1" || saved[0].Str("baseUrl") != "https://r2" {
		t.Fatalf("保存的 %+v", saved)
	}
	if v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"}); v.Draft == nil || !v.Draft.Saved ||
		!slices.ContainsFunc(v.Draft.Models, func(m coreapi.RelayModel) bool { return m.ID == "m2" }) {
		t.Fatalf("保存后 %+v", v.Draft)
	}
	call[map[string]bool](t, c, "relay.close", nil)
	failed(t, c, "relay.save", map[string]string{"id": id, "harness": "agy"})
}

func TestAccountsReadingUntilListAnswered(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	f := &fakeAccounts{current: "a"}
	release := make(chan struct{})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "accounts.list" {
				<-release
			}
			return f.answer(call)
		})
	}
	id := addBareDevice(t, c)
	call[map[string]bool](t, c, "accounts.open", map[string]string{"id": id, "harness": "agy"})
	if v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"}); !v.Reading || v.Loaded {
		t.Fatalf("重读还没答回来时 %+v", v)
	}
	close(release)
	until(t, c, changed, func() bool { return !c.hub.Remote(id).AccountsFor("agy").Reading() })
	if v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"}); v.Reading || !v.Loaded || len(v.Accounts) != 2 {
		t.Fatalf("重读答回来后 %+v", v)
	}
}

func TestAccountsLoginEnded(t *testing.T) {
	c, id, changed, f := accountsCore(t)
	f.mu.Lock()
	f.ended = true
	f.mu.Unlock()
	call[map[string]bool](t, c, "accounts.refresh", map[string]any{"id": id, "harness": "agy", "force": true})
	until(t, c, changed, func() bool {
		r := c.hub.Remote(id)
		return !r.AccountsFor("agy").Reading() && !r.QuotaFor("agy").Refreshing() && r.QuotaFor("agy").LoginEnded()
	})
	v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"})
	if a := v.Accounts[0]; !a.Current || !a.Expired || v.Accounts[1].Expired {
		t.Fatalf("账号 %+v", v.Accounts)
	}
	if q := v.Quota; q == nil || !q.LoginEnded || q.Footnote != "登录已失效" || len(q.Windows) != 0 || q.Unavailable {
		t.Fatalf("额度 %+v", v.Quota)
	}
}

func TestAccountsLogout(t *testing.T) {
	c, id, changed, f := accountsCore(t)
	call[map[string]bool](t, c, "accounts.logout", map[string]string{"id": id, "harness": "agy"})
	if got := f.called("accounts.logout"); len(got) != 1 {
		t.Fatalf("交给核心的退出登录：%v", got)
	}
	until(t, c, changed, func() bool {
		st, loaded := c.hub.Remote(id).AccountsFor("agy").State()
		return loaded && st.Current == nil
	})

	f.mu.Lock()
	f.logoutErr = errors.New("disk full")
	f.mu.Unlock()
	failed(t, c, "accounts.logout", map[string]string{"id": id, "harness": "agy"})
	failed(t, c, "accounts.logout", map[string]string{"id": id, "harness": "claude"})
}

// 重置时间按设备设置的 IANA 时区格式化，避免 Android 上 Go 默认 time.Local=UTC 导致偏差 8 小时。
func TestAccountsResetTimeUsesDeviceTimeZone(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	resetUTC := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Hour)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Method == "quota.get" || req.Method == "quota.usage" {
				return json.Marshal(map[string]any{
					"relay": "",
					"snapshot": map[string]any{
						"windows": []map[string]any{{
							"kind":      "weekly_all",
							"group":     "weekly",
							"used":      0.12,
							"resetsAt":  resetUTC.Format(time.RFC3339),
							"severity":  "normal",
							"label":     "每周 · 全部模型",
							"labelCode": "quotaWeeklyAll",
						}},
						"updatedAt": time.Now().UTC().Format(time.RFC3339),
					},
				})
			}
			return json.RawMessage(`{}`), nil
		})
	}
	id := addBareDevice(t, c)
	call[map[string]bool](t, c, "accounts.open", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool {
		r := c.hub.Remote(id)
		return !r.QuotaFor("agy").Refreshing() && r.QuotaFor("agy").Shown()
	})

	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v", err)
	}
	call[map[string]bool](t, c, "app.set_timezone", map[string]string{"timezone": "Asia/Shanghai"})
	v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"})
	wantCST := resetUTC.In(shanghai).Format("15:04")
	if v.Quota == nil || len(v.Quota.Windows) != 1 || !strings.Contains(v.Quota.Windows[0].Reset, wantCST) {
		t.Fatalf("Asia/Shanghai 重置时间应含 %s，实际 %+v", wantCST, v.Quota)
	}

	call[map[string]bool](t, c, "app.set_timezone", map[string]string{"timezone": "UTC"})
	vUTC := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"})
	wantUTC := resetUTC.UTC().Format("15:04")
	if vUTC.Quota == nil || len(vUTC.Quota.Windows) != 1 || !strings.Contains(vUTC.Quota.Windows[0].Reset, wantUTC) {
		t.Fatalf("UTC 重置时间应含 %s，实际 %+v", wantUTC, vUTC.Quota)
	}
}

func TestMobileResetCredit(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Str("harness") != "codex" {
				return json.RawMessage(`{}`), nil
			}
			switch req.Method {
			case "accounts.list":
				return json.RawMessage(`{"current":{"name":"codex","accountKey":"a","current":true}}`), nil
			case "quota.get":
				return json.RawMessage(`{"snapshot":{"accountKey":"a","resetCredits":2,"resetKey":"confirm","windows":[{"kind":"session","used":1}],"updatedAt":"2099-01-01T00:00:00Z"}}`), nil
			case "quota.consumeResetCredit":
				if req.Str("key") != "confirm" {
					return nil, errors.New("确认键丢失")
				}
				return json.RawMessage(`"reset"`), nil
			case "quota.usage":
				return json.RawMessage(`{"fresh":true,"snapshot":{"accountKey":"a","resetCredits":1,"resetKey":"next","windows":[{"kind":"session","used":0}],"updatedAt":"2099-01-02T00:00:00Z"}}`), nil
			}
			return json.RawMessage(`{}`), nil
		})
	}
	id := addBareDevice(t, c)
	target := map[string]string{"id": id, "harness": "codex"}
	call[map[string]bool](t, c, "accounts.open", target)
	until(t, c, changed, func() bool {
		v := c.hub.Remote(id).QuotaFor("codex").ResetCredit()
		return v != nil && v.Key != ""
	})
	v := call[Accounts](t, c, "accounts", target)
	if v.Quota == nil || v.Quota.ResetCredit == nil || v.Quota.ResetCredit.Key != "confirm" {
		t.Fatalf("卡数不可用：%+v", v.Quota)
	}
	target["key"] = v.Quota.ResetCredit.Key
	call[map[string]bool](t, c, "accounts.consumeResetCredit", target)
	until(t, c, changed, func() bool { return !c.hub.Remote(id).QuotaFor("codex").Refreshing() })
	delete(target, "key")
	v = call[Accounts](t, c, "accounts", target)
	if v.Quota.ResetCredit.Key != "next" || v.Quota.ResetCredit.Note == "" || v.Quota.Windows[0].Percent != "已用 0%" {
		t.Fatalf("重置后未刷新：%+v", v.Quota)
	}
}

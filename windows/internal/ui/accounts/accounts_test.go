package accounts

// 界面测试：账号页和额度明细在无窗口的 ui.Tester 里画，点、看字。主机上的 serve 是假的，照 docs/core.md「账号与额度」
// 回 JSON（方法本身在 helper 的测试里对着真的登录状态跑）。邮箱都是 example.com 的假数据。

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	acct "github.com/dzshzx/Zeta/hub/accounts"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fakeServe struct {
	mu       sync.Mutex
	accounts []coreapi.Account
	current  string
	unknown  *coreapi.Account
	quota    bool // 主机上存着额度
	// ended：在用的登录已经结束（账号带 loginEnded，额度答 loginEnded）；登录成同一个号后清掉。
	ended bool
	calls []string
	// 中转（relay_test.go）：在用的是 relay 时 current 为空；models 是 relay_models 回的；params 记下 relay_* 的参数。
	relays  []coreapi.Relay
	relay   string
	models  []coreapi.RelayModel
	params  []map[string]any
	blocker string
}

func (h *fakeServe) Call(_ context.Context, method string, p map[string]any) (json.RawMessage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	name, _ := p["name"].(string)
	h.calls = append(h.calls, strings.TrimSpace(method+" "+name))
	var out any = struct{}{}
	switch method {
	case "accounts.list":
		out = h.state()
	case "accounts.switch":
		h.current, h.relay = name, ""
		if slices.ContainsFunc(h.relays, func(r coreapi.Relay) bool { return r.Name == name }) {
			h.current, h.relay = "", name
		}
	case "accounts.relay_save", "accounts.relay_remove", "accounts.relay_models":
		h.params = append(h.params, p)
		return h.relayCall(method, name, p)
	case "accounts.save":
		h.unknown.Name = "claude-c"
		h.accounts = append(h.accounts, *h.unknown)
		h.current, h.unknown = "claude-c", nil
	case "accounts.remove":
		h.accounts = slices.DeleteFunc(h.accounts, func(a coreapi.Account) bool { return a.Name == name })
	case "accounts.login_start":
		h.current = ""
		out = map[string]any{"url": "https://claude.ai/oauth/authorize?state=fake", "name": "claude-c", "id": "boot-7"}
	case "accounts.login_code":
		switch code, _ := p["code"].(string); code {
		case "good#code":
			if h.ended { // 重新登录失效的号：登回同一个号，记在原来的名字下
				h.ended, h.current = false, "claude"
				out = map[string]any{"name": "claude"}
				break
			}
			h.accounts = append(h.accounts, coreapi.Account{Name: "claude-c", Email: "c@example.com", Subscription: "pro"})
			h.current = "claude-c"
			out = map[string]any{"name": "claude-c"}
		case "half#":
			return nil, replyErr{coreapi.CodeLoginIncomplete, "授权码不完整：要连中间的 # 和它后面的部分一起复制"}
		default:
			return nil, errors.New("授权码没有被接受")
		}
	case "accounts.login_cancel":
	case "quota.get":
		if h.relay != "" {
			return json.RawMessage(`{"snapshot":null,"relay":"` + h.relay + `"}`), nil
		}
		if h.ended {
			return json.RawMessage(`{"snapshot":null,"relay":"","loginEnded":true}`), nil
		}
		if !h.quota {
			return json.RawMessage(`{"snapshot":null}`), nil
		}
		out = map[string]any{"snapshot": snapshot()}
	case "quota.usage":
		h.quota = true
		out = map[string]any{"snapshot": snapshot(), "fresh": true}
	default:
		return nil, errors.New("unknown method: " + method)
	}
	return json.Marshal(out)
}

type replyErr struct{ code, msg string }

func (e replyErr) Error() string { return e.msg }
func (e replyErr) Code() string  { return e.code }

func (h *fakeServe) state() coreapi.AccountList {
	st := coreapi.AccountList{Current: h.unknown, Blocker: h.blocker}
	for _, r := range h.relays {
		r.Current = r.Name == h.relay
		st.Relays = append(st.Relays, r)
	}
	if h.unknown != nil {
		st.Accounts = append(st.Accounts, *h.unknown)
	}
	for _, a := range h.accounts {
		if a.Name == h.current {
			a.LoginEnded = h.ended
			live := a
			st.Current = &live
			st.Accounts = append([]coreapi.Account{a}, st.Accounts...)
		} else {
			st.Accounts = append(st.Accounts, a)
		}
	}
	return st
}

func (h *fakeServe) called(call string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Contains(h.calls, call)
}

// 模拟主机、额度服务和窗口按同一时刻计算缓存是否新鲜及多久后重置。
var fixtureTime = time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)

func snapshot() map[string]any {
	reset := fixtureTime.Add(2*time.Hour - 30*time.Second)
	return map[string]any{
		"windows": []map[string]any{
			{"kind": "weekly_all", "label": "每周 · 全部模型", "labelCode": "quotaWeeklyAll", "used": 0.86, "resetsAt": reset, "severity": "warning", "active": true},
			{"kind": "weekly_scoped", "label": "每周 · Fable", "labelCode": "quotaWeeklyScoped", "scope": "Fable", "used": 0.40, "resetsAt": reset, "severity": "normal"},
		},
		"subscription": "max", "updatedAt": fixtureTime,
	}
}

type convs struct{ busy bool }

func (c *convs) Busy() bool      { return c.busy }
func (c *convs) CloseIdle() bool { return !c.busy }

type source struct{ asked atomic.Int32 }

func (s *source) Usage(context.Context) (json.RawMessage, error) {
	s.asked.Add(1) // 在用中转时 Quota 不该来问（relay_test.go 断言）
	return json.RawMessage(`{"rate_limits_available":true}`), nil
}

type fixture struct {
	host  *fakeServe
	convs *convs
	src   *source
	posts chan func()
	page  *Page
}

func newFixture() *fixture {
	f := &fixture{
		host: &fakeServe{current: "claude", accounts: []coreapi.Account{
			{Name: "claude", Email: "a@example.com", Organization: "Org A", Subscription: "max"},
			{Name: "claude-b", Email: "b@example.com", Subscription: "pro"},
		}},
		convs: &convs{},
		src:   &source{},
		posts: make(chan func(), 64),
	}
	loop := acct.Loop{Run: func(fn func()) { go fn() }, Post: func(fn func()) { f.posts <- fn }}
	q := acct.NewQuota(coreapi.New(f.host), f.src, loop, func() time.Time { return fixtureTime })
	f.page = &Page{Accounts: acct.NewServiceFor("", coreapi.New(f.host), f.convs, q, loop), Quota: q, Harness: builtinDefault()}
	return f
}

func (f *fixture) window(t testing.TB, width, height int) *ui.Tester {
	t.Helper()
	return tester.NewWith(t, f.page.View, width, height, ui.TesterOptions{Now: fixtureTime})
}

func (f *fixture) until(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	uitest.Until(t, tt, f.posts, what, 30*time.Second, cond)
}

func (f *fixture) loaded() bool {
	_, ok := f.page.Accounts.State()
	_, quota := f.page.Quota.Snapshot()
	return ok && quota && !f.page.Quota.Refreshing()
}

func click(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	if err := tt.Click(text); err != nil {
		t.Fatalf("点「%s」：%v；界面上：%q", text, err, tt.Texts())
	}
}

func hasAll(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !tt.HasText(s) {
			t.Errorf("没有「%s」；界面上：%q", s, tt.Texts())
		}
	}
}

func TestPageShowsQuotaAndAccounts(t *testing.T) {
	f := newFixture()
	tt := f.window(t, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	hasAll(t, tt, "订阅额度", "每周 · 全部模型", "已用 86%", "每周 · Fable", "已用 40%", "2 小时后重置", "刚刚更新",
		"账号", "a@example.com", "claude · Org A · Max", "当前", "b@example.com", "claude-b · Pro", "切换", "移除")
	if shows(tt, "正在读取") || shows(tt, "保存") {
		t.Errorf("读完以后：%q", tt.Texts())
	}
	if f.src.asked.Load() != 1 {
		t.Errorf("打开页面问了 %d 次额度", f.src.asked.Load())
	}
	tt.Advance(2 * time.Minute)
	hasAll(t, tt, "2 分钟前更新", "1 小时 58 分钟后重置")
}

func TestSwitchAsksFirst(t *testing.T) {
	f := newFixture()
	tt := f.window(t, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "切换")
	hasAll(t, tt, "切换到 b@example.com？")
	click(t, tt, "取消")
	if f.page.Accounts.Working() != "" || f.host.called("accounts.switch claude-b") {
		t.Fatal("取消了还在换")
	}
	click(t, tt, "切换")
	click(t, tt, "切换")
	hasAll(t, tt, "正在切换到 b@example.com")
	f.until(t, tt, "换好", func() bool {
		st, _ := f.page.Accounts.State()
		return f.page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude-b"
	})
	if !f.host.called("accounts.switch claude-b") {
		t.Fatalf("没换：%q", f.host.calls)
	}
	// 换了号额度清掉重取
	f.until(t, tt, "重取额度", func() bool { return f.src.asked.Load() == 2 && !f.page.Quota.Refreshing() })
}

func TestRemoveAsksFirst(t *testing.T) {
	f := newFixture()
	tt := f.window(t, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "移除")
	hasAll(t, tt, "移除 b@example.com？")
	click(t, tt, "移除")
	f.until(t, tt, "移除做完", func() bool { return f.host.called("accounts.remove claude-b") && f.page.Accounts.Working() == "" })
}

func TestProblemIsShown(t *testing.T) {
	f := newFixture()
	f.convs.busy = true
	tt := f.window(t, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "切换")
	click(t, tt, "切换")
	hasAll(t, tt, "当前窗口仍有对话正在进行")
}

func TestUnknownLoginCanBeSaved(t *testing.T) {
	f := newFixture()
	f.host.current = ""
	f.host.unknown = &coreapi.Account{Email: "x@example.com", Subscription: "pro"}
	tt := f.window(t, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	hasAll(t, tt, "x@example.com", "Pro · 未保存名称", "保存")
	click(t, tt, "保存")
	f.until(t, tt, "记下", func() bool {
		st, _ := f.page.Accounts.State()
		return f.page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude-c"
	})
	if shows(tt, "保存") {
		t.Fatal("记下以后不该再有这个按钮")
	}
}

func shows(tt *ui.Tester, s string) bool { return slices.Contains(tt.Texts(), s) }

func showsPrefix(tt *ui.Tester, prefix string) bool {
	return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, prefix) })
}

// 添加账号：点「添加」后主机把在用的号存档、给出授权网址；缺 # 的码不发，不完整的码退回、登录接着等，对的码登录成新号。
func TestAddAccount(t *testing.T) {
	f := newFixture()
	tt := f.window(t, 560, 1200)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "添加")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })
	hasAll(t, tt, "登录新账号", "打开授权网页", "复制网址")
	if l, _ := f.page.Accounts.Login(); l.URL != "https://claude.ai/oauth/authorize?state=fake" {
		t.Fatalf("授权网址：%q", l.URL)
	}

	f.page.code = "abc"
	tester.Refresh(tt)
	click(t, tt, "登录")
	hasAll(t, tt, "授权码不完整")
	if f.host.called("accounts.login_code") {
		t.Fatal("缺 # 的码不该发")
	}

	f.page.code = "half#"
	tester.Refresh(tt)
	click(t, tt, "登录")
	f.until(t, tt, "退回", func() bool {
		l, _ := f.page.Accounts.Login()
		return l.Notice != nil && f.page.Accounts.Working() == ""
	})
	if _, ok := f.page.Accounts.Login(); !ok {
		t.Fatal("不完整的码退回后登录该接着等")
	}
	if showsPrefix(tt, "已登录") {
		t.Fatalf("未登录完成时不该出现已登录提示：%q", tt.Texts())
	}

	f.page.code = "good#code"
	tester.Refresh(tt)
	click(t, tt, "登录")
	f.until(t, tt, "登录成", func() bool {
		st, _ := f.page.Accounts.State()
		_, logging := f.page.Accounts.Login()
		return !logging && f.page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude-c"
	})
	hasAll(t, tt, "c@example.com", "添加", "已登录 c@example.com")

	tt.SetLocale("en")
	tt.Frame()
	hasAll(t, tt, "Signed in as c@example.com")
	if shows(tt, "已登录 c@example.com") {
		t.Errorf("切到英文后不应保留中文提示：%q", tt.Texts())
	}
	tt.SetLocale("zh-Hans")
	tt.Frame()
	hasAll(t, tt, "已登录 c@example.com")
}

func TestAddAccountCallbackAutoFinish(t *testing.T) {
	f := newFixture()
	logoutCalls := 0
	f.page.Logout = func(done func(error)) {
		logoutCalls++
		f.host.mu.Lock()
		f.host.current = ""
		f.host.mu.Unlock()
		done(nil)
	}
	tt := f.window(t, 560, 1200)
	f.until(t, tt, "读完", f.loaded)

	click(t, tt, "添加")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })

	f.host.mu.Lock()
	f.host.accounts = append(f.host.accounts, coreapi.Account{Name: "claude-c", Email: "c@example.com", Subscription: "pro"})
	f.host.current = "claude-c"
	f.host.mu.Unlock()

	tester.Update(tt, func() {
		f.page.Quota.ApplyState(coreapi.QuotaState{
			Login:     &coreapi.SavedLogin{ID: "boot-7", Name: "claude-c"},
			LoginOnly: true,
		})
	})
	f.until(t, tt, "回调登录完成", func() bool {
		st, _ := f.page.Accounts.State()
		_, logging := f.page.Accounts.Login()
		return !logging && f.page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude-c"
	})
	if shows(tt, "登录新账号") {
		t.Fatalf("回调完成后登录卡片应关闭：%q", tt.Texts())
	}
	hasAll(t, tt, "c@example.com", "已登录 c@example.com")

	// 无邮箱/显示名时回落到账号槽位名；开始下一次登录时先清掉上一次提示。
	click(t, tt, "添加")
	if showsPrefix(tt, "已登录") {
		t.Fatalf("开始新登录时应清掉上次成功提示：%q", tt.Texts())
	}
	f.until(t, tt, "再次拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })

	f.host.mu.Lock()
	f.host.accounts = append(f.host.accounts, coreapi.Account{Name: "claude-d", Subscription: "pro"})
	f.host.current = "claude-d"
	f.host.mu.Unlock()

	tester.Update(tt, func() {
		f.page.Quota.ApplyState(coreapi.QuotaState{
			Login:     &coreapi.SavedLogin{ID: "boot-7", Name: "claude-d"},
			LoginOnly: true,
		})
	})
	f.until(t, tt, "无邮箱回调登录完成", func() bool {
		st, _ := f.page.Accounts.State()
		_, logging := f.page.Accounts.Login()
		return !logging && f.page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude-d"
	})
	hasAll(t, tt, "已登录 claude-d")

	// 退出登录应清掉登录成功提示。
	tester.Update(tt, f.page.runLogout)
	if logoutCalls != 1 || showsPrefix(tt, "已登录") {
		t.Fatalf("退出登录后不应保留已登录提示：calls=%d texts=%q", logoutCalls, tt.Texts())
	}
}

func TestAddAccountFailedCodeHasNoLoginSuccess(t *testing.T) {
	f := newFixture()
	tt := f.window(t, 560, 1200)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "添加")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })

	f.page.code = "bad#code"
	tester.Refresh(tt)
	click(t, tt, "登录")
	f.until(t, tt, "登录失败", func() bool {
		_, logging := f.page.Accounts.Login()
		return !logging && f.page.Accounts.Working() == "" && f.page.Accounts.Problem() != ""
	})
	if showsPrefix(tt, "已登录") {
		t.Fatalf("登录失败不应显示已登录：%q", tt.Texts())
	}
}

func TestAddAccountLoginSuccessDoesNotLeakAcrossPages(t *testing.T) {
	f := newFixture()
	page := f.page
	show := true
	tt := tester.NewWith(t, func() {
		ui.Show(viewstate.Bind(func() bool { return show }), func() { page.View() })
	}, 560, 1200, ui.TesterOptions{Now: fixtureTime})
	f.until(t, tt, "读完", f.loaded)

	click(t, tt, "添加")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := page.Accounts.Login(); return ok && page.Accounts.Working() == "" })
	page.code = "good#code"
	tester.Refresh(tt)
	click(t, tt, "登录")
	f.until(t, tt, "登录成", func() bool {
		st, _ := page.Accounts.State()
		_, logging := page.Accounts.Login()
		return !logging && page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude-c"
	})
	hasAll(t, tt, "已登录 c@example.com")

	// 进入中转编辑页再取消返回，不应残留上次登录成功提示。
	click(t, tt, "添加中转")
	click(t, tt, "取消")
	if showsPrefix(tt, "已登录") {
		t.Fatalf("从中转编辑页返回后不应残留已登录提示：%q", tt.Texts())
	}

	// 再次登录成功后离开账号页再重新进入，新页面不应残留上次登录成功提示。
	click(t, tt, "添加")
	f.until(t, tt, "再次拿到授权网址", func() bool { _, ok := page.Accounts.Login(); return ok && page.Accounts.Working() == "" })
	f.host.mu.Lock()
	f.host.accounts = append(f.host.accounts, coreapi.Account{Name: "claude-d", Email: "d@example.com", Subscription: "pro"})
	f.host.current = "claude-d"
	f.host.mu.Unlock()
	tester.Update(tt, func() {
		page.Quota.ApplyState(coreapi.QuotaState{
			Login:     &coreapi.SavedLogin{ID: "boot-7", Name: "claude-d"},
			LoginOnly: true,
		})
	})
	f.until(t, tt, "第二次回调登录成", func() bool {
		st, _ := page.Accounts.State()
		_, logging := page.Accounts.Login()
		return !logging && page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude-d"
	})
	hasAll(t, tt, "已登录 d@example.com")

	show = false
	tester.Refresh(tt)
	page = &Page{Accounts: f.page.Accounts, Quota: f.page.Quota, Harness: builtinDefault()}
	f.page = page
	show = true
	tester.Refresh(tt)
	f.until(t, tt, "重新打开读完", f.loaded)
	if showsPrefix(tt, "已登录") {
		t.Fatalf("重进账号页后不应残留已登录提示：%q", tt.Texts())
	}
}

func TestAddAccountCancel(t *testing.T) {
	f := newFixture()
	tt := f.window(t, 560, 1200)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "添加")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })
	click(t, tt, "取消")
	f.until(t, tt, "取消做完", func() bool { return f.host.called("accounts.login_cancel") && f.page.Accounts.Working() == "" })
	if _, ok := f.page.Accounts.Login(); ok || shows(tt, "登录新账号") {
		t.Fatalf("取消后还在登录：%q", tt.Texts())
	}
	if showsPrefix(tt, "已登录") {
		t.Fatalf("取消登录后不应出现已登录提示：%q", tt.Texts())
	}
}

type interceptedServe struct {
	base *fakeServe
	call func(ctx context.Context, method string, p map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error)
}

func (s *interceptedServe) Call(ctx context.Context, method string, p map[string]any) (json.RawMessage, error) {
	next := func() (json.RawMessage, error) { return s.base.Call(ctx, method, p) }
	if s.call != nil {
		return s.call(ctx, method, p, next)
	}
	return next()
}

func TestAddAccountCancelBeforeURL(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var starts atomic.Int32
	base := &fakeServe{current: "claude", accounts: []coreapi.Account{
		{Name: "claude", Email: "a@example.com", Organization: "Org A", Subscription: "max"},
	}}
	src := &source{}
	posts := make(chan func(), 64)
	loop := acct.Loop{Run: func(fn func()) { go fn() }, Post: func(fn func()) { posts <- fn }}
	caller := &interceptedServe{
		base: base,
		call: func(_ context.Context, method string, _ map[string]any, next func() (json.RawMessage, error)) (json.RawMessage, error) {
			switch method {
			case "accounts.login_start":
				if starts.Add(1) == 1 {
					close(started)
					<-release
					return next()
				}
			case "accounts.login_cancel":
				base.mu.Lock()
				base.current = "claude"
				base.mu.Unlock()
			}
			return next()
		},
	}
	q := acct.NewQuota(coreapi.New(caller), src, loop, func() time.Time { return fixtureTime })
	f := &fixture{
		host:  base,
		convs: &convs{},
		src:   src,
		posts: posts,
		page:  &Page{Accounts: acct.NewServiceFor("", coreapi.New(caller), &convs{}, q, loop), Quota: q, Harness: builtinDefault()},
	}
	tt := f.window(t, 560, 1200)
	f.until(t, tt, "读完", f.loaded)

	click(t, tt, locales.CommonAdd())
	f.until(t, tt, "准备登录显示取消", func() bool {
		select {
		case <-started:
		default:
			return false
		}
		return shows(tt, clientlocales.AccountsPreparingLogin()) && shows(tt, locales.CommonCancel())
	})
	click(t, tt, locales.CommonCancel())
	if shows(tt, locales.AccountsLoginTitle()) {
		t.Fatalf("未拿到网址前取消不应出现登录框：%q", tt.Texts())
	}

	close(release)
	f.until(t, tt, "取消做完", func() bool {
		return base.called("accounts.login_cancel") && f.page.Accounts.Working() == ""
	})
	if _, ok := f.page.Accounts.Login(); ok || shows(tt, locales.AccountsLoginTitle()) {
		t.Fatalf("晚到网址后不应弹出登录新账号：%q", tt.Texts())
	}

	click(t, tt, locales.CommonAdd())
	f.until(t, tt, "再次登录拿到网址", func() bool {
		_, ok := f.page.Accounts.Login()
		return ok && f.page.Accounts.Working() == "" && shows(tt, locales.AccountsLoginTitle())
	})
}

func TestLoginEnded(t *testing.T) {
	f := newFixture()
	f.host.ended, f.host.quota = true, true
	tt := f.window(t, 560, 1200)
	f.until(t, tt, "读完", func() bool {
		_, ok := f.page.Accounts.State()
		return ok && f.page.Quota.LoginEnded() && !f.page.Quota.Refreshing()
	})
	hasAll(t, tt, "订阅额度", "登录已失效", "claude · Org A · Max · 登录已失效", "重新登录", "claude-b · Pro")
	for _, s := range []string{"当前", "刷新", "已用 86%", "该登录方式没有订阅额度"} {
		if shows(tt, s) {
			t.Errorf("登录结束时不该有「%s」：%q", s, tt.Texts())
		}
	}
	if f.src.asked.Load() != 0 || f.host.called("quota.usage") {
		t.Errorf("登录结束时问了额度：%d 次", f.src.asked.Load())
	}
	details := tester.NewWith(t, func() { QuotaDetails(f.page.Quota) }, 360, 400, ui.TesterOptions{Now: fixtureTime})
	details.Frame()
	if !details.HasText("登录已失效") || details.HasText("刷新") {
		t.Errorf("用量弹出框的额度：%q", details.Texts())
	}

	click(t, tt, "重新登录")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })
	f.page.code = "good#code"
	tester.Refresh(tt)
	click(t, tt, "登录")
	f.until(t, tt, "登回来", func() bool {
		st, _ := f.page.Accounts.State()
		_, logging := f.page.Accounts.Login()
		return !logging && f.page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude" &&
			!st.Current.LoginEnded && f.loaded()
	})
	hasAll(t, tt, "当前", "已用 86%", "刷新", "已登录 a@example.com")
	if shows(tt, "登录已失效") || shows(tt, "重新登录") {
		t.Errorf("登回来以后：%q", tt.Texts())
	}
}

func TestUsageBarZeroHasNoFill(t *testing.T) {
	fill := style.RGB(0x25, 0x63, 0xeb)
	tt := tester.New(t, func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(16, 16, 16, 16)).Children(func() {
			widget.ProgressBar(0, fill, "零进度")
		})
	}, 240, 60)
	tt.Frame()
	r, ok := tt.Find("零进度")
	if !ok {
		t.Fatalf("没有找到进度条")
	}
	img := tt.Image()
	y := int(r.Y + r.H/2)
	for x := int(r.X); x < int(r.X+r.W); x++ {
		got := img.RGBAAt(x, y)
		if got.R == fill.R && got.G == fill.G && got.B == fill.B {
			t.Fatalf("0%% 进度条在 x=%d 处不应出现填充色 %v", x, fill)
		}
	}
}

func TestBlockerAndLogout(t *testing.T) {
	f := newFixture()
	f.host.blocker = "终端里正开着 claude"
	logoutCalls := 0
	var logoutErr error
	f.page.Logout = func(done func(error)) {
		logoutCalls++
		done(logoutErr)
	}
	tt := f.window(t, 560, 1200)
	f.until(t, tt, "读完", f.loaded)
	hasAll(t, tt, "终端里正开着 claude", "退出登录")

	// 只有行尾按钮可点：点行标题不弹确认框，点按钮才弹。
	uitest.ClickRole(t, tt, ui.RoleText, "退出登录")
	tt.Frame()
	if f.page.askLogout {
		t.Fatalf("点退出登录那一行的标题不应弹出确认框")
	}
	if n := len(uitest.Buttons(tt, "退出登录")); n != 1 {
		t.Fatalf("退出登录应只有一个按钮，got %d", n)
	}
	uitest.ClickButton(t, tt, "退出登录", 0)
	tt.Frame()
	if !f.page.askLogout {
		t.Fatalf("点击退出登录按钮后未弹出确认框")
	}
	tester.Update(tt, f.page.runLogout)
	if logoutCalls != 1 || f.page.logoutProblem != "" {
		t.Fatalf("退出登录结果不符：calls=%d problem=%q", logoutCalls, f.page.logoutProblem)
	}

	logoutErr = errors.New("退出失败")
	tester.Update(tt, f.page.runLogout)
	hasAll(t, tt, "退出失败")
}

func builtinDefault() sessionproto.HarnessInfo {
	info, _ := sessionproto.FindHarness(hub.BuiltinHarnesses(), "")
	return info
}

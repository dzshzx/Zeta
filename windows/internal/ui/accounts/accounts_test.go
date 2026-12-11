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
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// fakeServe 回答 accounts.* 和 quota.*：账号是 accounts，在用的是 current（为空时是认不出的 unknown）。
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
		out = map[string]any{"url": "https://claude.ai/oauth/authorize?state=fake", "name": "claude-c"}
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

// replyErr 是核心答的带 code 的出错（同 hostlink.ReplyError）。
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

// snapshot 是 serve 回的额度：两个每周窗口，两小时后重置。
func snapshot() map[string]any {
	reset := time.Now().Add(2*time.Hour - 30*time.Second).UTC()
	return map[string]any{
		"windows": []map[string]any{
			{"kind": "weekly_all", "label": "每周 · 全部模型", "labelCode": "quotaWeeklyAll", "used": 0.86, "resetsAt": reset, "severity": "warning", "active": true},
			{"kind": "weekly_scoped", "label": "每周 · Fable", "labelCode": "quotaWeeklyScoped", "scope": "Fable", "used": 0.40, "resetsAt": reset, "severity": "normal"},
		},
		"subscription": "max", "updatedAt": time.Now().UTC(),
	}
}

type convs struct{ busy bool }

func (c *convs) Busy() bool      { return c.busy }
func (c *convs) CloseIdle() bool { return !c.busy }

// source 是 conv.quota：回一份 get_usage 的应答（内容由假的 serve 读）。
type source struct{ asked atomic.Int32 }

func (s *source) Usage(context.Context) (json.RawMessage, error) {
	s.asked.Add(1) // 在用中转时 Quota 不该来问（relay_test.go 断言）
	return json.RawMessage(`{"rate_limits_available":true}`), nil
}

// fixture 是页面要的一套：界面线程上的队列、假的 serve、额度。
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
	q := acct.NewQuota(coreapi.New(f.host), f.src, loop, nil)
	f.page = &Page{Accounts: acct.NewServiceFor("", coreapi.New(f.host), f.convs, q, loop), Quota: q, Harness: builtinDefault()}
	return f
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
	tt := tester.New(f.page.View, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	hasAll(t, tt, "订阅额度", "每周 · 全部模型", "86%", "每周 · Fable", "40%", "2 小时后重置", "刚刚更新",
		"账号", "a@example.com", "claude · Org A · Max", "当前", "b@example.com", "claude-b · Pro", "切换", "移除")
	if shows(tt, "正在读取") || shows(tt, "保存") {
		t.Errorf("读完以后：%q", tt.Texts())
	}
	if f.src.asked.Load() != 1 {
		t.Errorf("打开页面问了 %d 次额度", f.src.asked.Load())
	}
}

func TestSwitchAsksFirst(t *testing.T) {
	f := newFixture()
	tt := tester.New(f.page.View, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "切换")
	hasAll(t, tt, "切换到 b@example.com？")
	click(t, tt, "取消")
	if f.page.Accounts.Working() != "" || f.host.called("accounts.switch claude-b") {
		t.Fatal("取消了还在换")
	}
	click(t, tt, "切换")
	click(t, tt, "切换") // 对话框里的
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
	tt := tester.New(f.page.View, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "移除")
	hasAll(t, tt, "移除 b@example.com？")
	click(t, tt, "移除") // 对话框里的
	f.until(t, tt, "移除做完", func() bool { return f.host.called("accounts.remove claude-b") && f.page.Accounts.Working() == "" })
}

func TestProblemIsShown(t *testing.T) {
	f := newFixture()
	f.convs.busy = true
	tt := tester.New(f.page.View, 560, 900)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "切换")
	click(t, tt, "切换")
	hasAll(t, tt, "当前窗口仍有对话正在进行")
}

func TestUnknownLoginCanBeSaved(t *testing.T) {
	f := newFixture()
	f.host.current = ""
	f.host.unknown = &coreapi.Account{Email: "x@example.com", Subscription: "pro"}
	tt := tester.New(f.page.View, 560, 900)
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

// shows 报告界面上有没有正好是 s 的一段字（HasText 也认包含它的长句）。
func shows(tt *ui.Tester, s string) bool { return slices.Contains(tt.Texts(), s) }

// 添加账号：点「添加」后主机把在用的号存档、给出授权网址；缺 # 的码不发，不完整的码退回、登录接着等，对的码登录成新号。
func TestAddAccount(t *testing.T) {
	f := newFixture()
	tt := tester.New(f.page.View, 560, 1200)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "添加")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })
	hasAll(t, tt, "登录新账号", "打开授权网页", "复制网址")
	if l, _ := f.page.Accounts.Login(); l.URL != "https://claude.ai/oauth/authorize?state=fake" {
		t.Fatalf("授权网址：%q", l.URL)
	}

	f.page.code = "abc"
	tt.Frame()
	click(t, tt, "登录")
	hasAll(t, tt, "授权码不完整")
	if f.host.called("accounts.login_code") {
		t.Fatal("缺 # 的码不该发")
	}

	f.page.code = "half#"
	tt.Frame()
	click(t, tt, "登录")
	f.until(t, tt, "退回", func() bool {
		l, _ := f.page.Accounts.Login()
		return l.Notice != nil && f.page.Accounts.Working() == ""
	})
	if _, ok := f.page.Accounts.Login(); !ok {
		t.Fatal("不完整的码退回后登录该接着等")
	}

	f.page.code = "good#code"
	tt.Frame()
	click(t, tt, "登录")
	f.until(t, tt, "登录成", func() bool {
		st, _ := f.page.Accounts.State()
		_, logging := f.page.Accounts.Login()
		return !logging && f.page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude-c"
	})
	hasAll(t, tt, "c@example.com", "添加")
}

// 登录中途取消：登录结束，回到能再添加的样子。
func TestAddAccountCancel(t *testing.T) {
	f := newFixture()
	tt := tester.New(f.page.View, 560, 1200)
	f.until(t, tt, "读完", f.loaded)
	click(t, tt, "添加")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })
	click(t, tt, "取消")
	f.until(t, tt, "取消做完", func() bool { return f.host.called("accounts.login_cancel") && f.page.Accounts.Working() == "" })
	if _, ok := f.page.Accounts.Login(); ok || shows(tt, "登录新账号") {
		t.Fatalf("取消后还在登录：%q", tt.Texts())
	}
}

// 在用的登录已经结束：额度一组只有「登录已失效」（没有窗口和「刷新」），在用那一行说明末尾标「登录已失效」、右边是「重新登录」
// 不是「当前」；点了走登录流程，登回同一个号后回到平常的样子。用量弹出框的额度明细也只有这一句。
func TestLoginEnded(t *testing.T) {
	f := newFixture()
	f.host.ended, f.host.quota = true, true
	tt := tester.New(f.page.View, 560, 1200)
	f.until(t, tt, "读完", func() bool {
		_, ok := f.page.Accounts.State()
		return ok && f.page.Quota.LoginEnded() && !f.page.Quota.Refreshing()
	})
	hasAll(t, tt, "订阅额度", "登录已失效", "claude · Org A · Max · 登录已失效", "重新登录", "claude-b · Pro")
	for _, s := range []string{"当前", "刷新", "86%", "该登录方式没有订阅额度"} {
		if shows(tt, s) {
			t.Errorf("登录结束时不该有「%s」：%q", s, tt.Texts())
		}
	}
	if f.src.asked.Load() != 0 || f.host.called("quota.usage") {
		t.Errorf("登录结束时问了额度：%d 次", f.src.asked.Load())
	}
	details := tester.New(func(c *ui.Context) { QuotaDetails(c, f.page.Quota) }, 360, 400)
	details.Frame()
	if !details.HasText("登录已失效") || details.HasText("刷新") {
		t.Errorf("用量弹出框的额度：%q", details.Texts())
	}

	click(t, tt, "重新登录")
	f.until(t, tt, "拿到授权网址", func() bool { _, ok := f.page.Accounts.Login(); return ok && f.page.Accounts.Working() == "" })
	f.page.code = "good#code"
	tt.Frame()
	click(t, tt, "登录")
	f.until(t, tt, "登回来", func() bool {
		st, _ := f.page.Accounts.State()
		_, logging := f.page.Accounts.Login()
		return !logging && f.page.Accounts.Working() == "" && st.Current != nil && st.Current.Name == "claude" &&
			!st.Current.LoginEnded && f.loaded()
	})
	hasAll(t, tt, "当前", "86%", "刷新")
	if shows(tt, "登录已失效") || shows(tt, "重新登录") {
		t.Errorf("登回来以后：%q", tt.Texts())
	}
}

func TestUsageBarZeroHasNoFill(t *testing.T) {
	fill := ui.RGB(0x25, 0x63, 0xeb)
	tt := tester.New(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(16, 16, 16, 16).Children(func() {
			widget.ProgressBar(c, 0, fill, "零进度")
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
	tt := tester.New(f.page.View, 560, 1200)
	f.until(t, tt, "读完", f.loaded)
	hasAll(t, tt, "终端里正开着 claude", "退出登录")

	// 只有行尾按钮可点：点行标题不弹确认框，点按钮才弹。
	click(t, tt, "退出登录")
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
	f.page.runLogout()
	tt.Frame()
	if logoutCalls != 1 || f.page.logoutProblem != "" {
		t.Fatalf("退出登录结果不符：calls=%d problem=%q", logoutCalls, f.page.logoutProblem)
	}

	logoutErr = errors.New("退出失败")
	f.page.runLogout()
	tt.Frame()
	hasAll(t, tt, "退出失败")
}

// builtinDefault 是中枢自带描述里的默认工具（fixture 的账号服务管的就是它）；中枢按界面名排序，不能取第一个。
func builtinDefault() sessionproto.HarnessInfo {
	info, _ := sessionproto.FindHarness(hub.BuiltinHarnesses(), "")
	return info
}

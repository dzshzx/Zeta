package accounts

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
)

type fakeServe struct {
	mu              sync.Mutex
	accounts        []coreapi.Account
	current         string
	unknown         *coreapi.Account
	blocker         string
	quota           string
	calls           []string
	relays          []coreapi.Relay
	relay           string
	models          []coreapi.RelayModel
	modelsErr       error
	params          []map[string]any
	failQuota       bool
	loginEnded      bool
	loginCode       string
	loginIncomplete bool
	loginErr        error
}

type codeErr struct{ code, msg string }

func (e codeErr) Error() string { return e.msg }
func (e codeErr) Code() string  { return e.code }

func (f *fakeServe) Call(_ context.Context, method string, p map[string]any) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name, _ := p["name"].(string)
	f.calls = append(f.calls, strings.TrimSpace(method+" "+name))
	var out any = struct{}{}
	switch method {
	case "accounts.list":
		out = f.state()
	case "accounts.switch":
		f.current, f.relay = name, ""
		if slices.ContainsFunc(f.relays, func(r coreapi.Relay) bool { return r.Name == name }) {
			f.current, f.relay = "", name
		}
	case "accounts.relay_save", "accounts.relay_remove", "accounts.relay_models":
		f.params = append(f.params, p)
		return f.relayCall(method, name, p)
	case "accounts.save":
		f.unknown.Name = "claude-c"
		f.accounts = append(f.accounts, *f.unknown)
		f.current, f.unknown = "claude-c", nil
	case "accounts.login_start":
		out = map[string]string{"url": "https://example.com/auth", "name": "claude-c", "id": "boot-7"}
	case "accounts.login_cancel":
	case "accounts.login_code":
		if f.loginIncomplete {
			return nil, codeErr{coreapi.CodeLoginIncomplete, "授权码不完整"}
		}
		if f.loginErr != nil {
			return nil, f.loginErr
		}
		out = map[string]string{"name": f.loginCode}
	case "accounts.remove":
		if name == f.current {
			return nil, errors.New("claude-b 是在用的账号，未改动")
		}
		f.accounts = slices.DeleteFunc(f.accounts, func(a coreapi.Account) bool { return a.Name == name })
	case "quota.get":
		if f.failQuota {
			return nil, errors.New("连不上")
		}
		if f.relay != "" {
			return json.RawMessage(`{"snapshot":null,"relay":"` + f.relay + `"}`), nil
		}
		if f.loginEnded {
			return json.RawMessage(`{"snapshot":null,"relay":"","loginEnded":true}`), nil
		}
		return json.RawMessage(`{"snapshot":` + or(f.quota, "null") + `}`), nil
	case "quota.usage":
		if f.loginEnded {
			return json.RawMessage(`{"snapshot":null,"relay":"","loginEnded":true,"fresh":false}`), nil
		}
		raw, _ := json.Marshal(p["response"])
		if string(raw) == "null" {
			f.calls = append(f.calls, "quota.usage(自己问)")
		} else if !strings.Contains(string(raw), "rate_limits_available") {
			return nil, errors.New("不是额度的应答")
		}
		f.quota = snapshotJSON(86)
		return json.RawMessage(`{"snapshot":` + f.quota + `,"fresh":true}`), nil

	default:
		return nil, errors.New("unknown method: " + method)
	}
	return json.Marshal(out)
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func (f *fakeServe) state() coreapi.AccountList {
	st := coreapi.AccountList{Current: f.unknown, Blocker: f.blocker, Relays: []coreapi.Relay{}}
	for _, r := range f.relays {
		r.Current = r.Name == f.relay
		st.Relays = append(st.Relays, r)
	}
	if f.unknown != nil {
		st.Accounts = append(st.Accounts, *f.unknown)
	}
	for _, a := range f.accounts {
		if a.Name == f.current {
			a.LoginEnded = f.loginEnded
			live := a
			st.Current = &live
			st.Accounts = append([]coreapi.Account{a}, st.Accounts...)
		} else {
			st.Accounts = append(st.Accounts, a)
		}
	}
	return st
}

func (f *fakeServe) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.calls, call)
}

func snapshotJSON(percent int) string {
	b, _ := json.Marshal(map[string]any{
		"windows": []map[string]any{{"kind": "weekly_all", "label": "每周 · 全部模型", "used": float64(percent) / 100,
			"resetsAt": time.Now().Add(2 * time.Hour).UTC(), "severity": map[bool]string{true: "critical", false: "warning"}[percent >= 95], "active": true}},
		"subscription": "max", "updatedAt": time.Now().UTC(),
	})
	return string(b)
}

func newServe() *fakeServe {
	return &fakeServe{current: "claude", accounts: []coreapi.Account{
		{Name: "claude", Email: "a@example.com", Subscription: "max"},
		{Name: "claude-b", Email: "b@example.com", Subscription: "pro"},
	}}
}

type fakeConvs struct {
	busy, refuse bool
	closed       int
}

func (f *fakeConvs) Busy() bool { return f.busy }
func (f *fakeConvs) CloseIdle() bool {
	if f.refuse {
		return false
	}
	f.closed++
	return true
}

type source struct {
	asked atomic.Int32
	err   error
	none  bool
	serve *fakeServe
}

func (s *source) Usage(context.Context) (json.RawMessage, error) {
	if s.serve != nil {
		s.serve.mu.Lock()
		relay, loginEnded := s.serve.relay, s.serve.loginEnded
		s.serve.calls = append(s.serve.calls, "conv.quota")
		s.serve.mu.Unlock()
		if relay != "" || loginEnded {
			return nil, codeErr{coreapi.CodeNoSubscription, "这台设备正在用中转或登录已失效，没有订阅额度"}
		}
	}
	s.asked.Add(1)
	if s.none {
		return nil, nil
	}
	if s.err != nil {
		return nil, s.err
	}
	return json.RawMessage(`{"rate_limits_available":true}`), nil
}

type loop struct{ ch chan func() }

func newLoop() *loop          { return &loop{ch: make(chan func(), 64)} }
func (l *loop) post(f func()) { l.ch <- f }

func (l *loop) accounts() Loop { return Loop{Run: func(f func()) { go f() }, Post: l.post} }
func (l *loop) until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !cond() {
		select {
		case f := <-l.ch:
			f()
		case <-deadline:
			t.Fatalf("等不到%s", what)
		}
	}
}

type fixture struct {
	serve *fakeServe
	convs *fakeConvs
	src   *source
	loop  *loop
	quota *Quota
	svc   *Service
}

func newFixture() *fixture {
	serve := newServe()
	return newFixtureWith(serve, serve)
}

func newFixtureWith(serve *fakeServe, caller coreapi.Caller) *fixture {
	f := &fixture{serve: serve, convs: &fakeConvs{}, src: &source{serve: serve}, loop: newLoop()}
	f.quota = NewQuota(coreapi.New(caller), f.src, f.loop.accounts(), nil)
	f.svc = NewServiceFor("", coreapi.New(caller), f.convs, f.quota, f.loop.accounts())
	return f
}

func current(s *Service) string {
	st, ok := s.State()
	if !ok || st.Current == nil {
		return ""
	}
	return st.Current.Name
}

func TestSwitch(t *testing.T) {
	f := newFixture()
	f.svc.Switch(coreapi.Account{Name: "claude-b", Email: "b@example.com"})
	if f.svc.Working() != "正在切换到 b@example.com" {
		t.Fatalf("%q", f.svc.Working())
	}
	f.svc.Switch(coreapi.Account{Name: "claude"})
	if f.svc.Problem() != "上一项操作尚未完成" {
		t.Fatalf("%q", f.svc.Problem())
	}
	f.loop.until(t, "换好", func() bool { return f.svc.Working() == "" && current(f.svc) == "claude-b" })
	if f.svc.Problem() != "" || f.convs.closed != 1 {
		t.Fatalf("%q，收掉 %d 次", f.svc.Problem(), f.convs.closed)
	}
	f.loop.until(t, "重取额度", func() bool { _, ok := f.quota.Snapshot(); return ok && !f.quota.Refreshing() })
	if f.src.asked.Load() != 1 || !f.serve.called("quota.usage") {
		t.Fatalf("问了 %d 次，%q", f.src.asked.Load(), f.serve.calls)
	}
}

func TestSwitchRefused(t *testing.T) {
	f := newFixture()
	f.convs.busy = true
	f.svc.Switch(coreapi.Account{Name: "claude-b"})
	if f.svc.Problem() != errOwnBusy.Error() || f.svc.Working() != "" {
		t.Fatalf("本客户端有对话在进行：%q", f.svc.Problem())
	}

	f.convs.busy, f.convs.refuse = false, true
	f.svc.Switch(coreapi.Account{Name: "claude-b"})
	f.loop.until(t, "做完", func() bool { return f.svc.Working() == "" })
	if f.svc.Problem() != errOwnBusy.Error() || f.serve.called("accounts.switch claude-b") {
		t.Fatalf("查进程时有对话开始了：%q", f.svc.Problem())
	}

	f.convs.refuse = false
	f.serve.blocker = "另一个 Zeta（测试版）开着 1 个对话"
	f.svc.Switch(coreapi.Account{Name: "claude-b"})
	f.loop.until(t, "做完", func() bool { return f.svc.Working() == "" })
	if f.svc.Problem() != f.serve.blocker || f.convs.closed != 0 || f.serve.called("accounts.switch claude-b") {
		t.Fatalf("别处挡着：%q，收掉 %d 次", f.svc.Problem(), f.convs.closed)
	}
}

func TestSaveAndRemove(t *testing.T) {
	f := newFixture()
	f.serve.current, f.serve.unknown = "", &coreapi.Account{Email: "x@example.com"}
	f.svc.Save()
	f.loop.until(t, "记下", func() bool { return f.svc.Working() == "" && current(f.svc) == "claude-c" })

	f.svc.Remove(coreapi.Account{Name: "claude-b", Email: "b@example.com"})
	if f.svc.Working() != "正在移除 b@example.com" {
		t.Fatalf("%q", f.svc.Working())
	}
	f.loop.until(t, "移除", func() bool { return f.svc.Working() == "" })
	st, _ := f.svc.State()
	if f.svc.Problem() != "" || len(st.Accounts) != 2 {
		t.Fatalf("%q %+v", f.svc.Problem(), st.Accounts)
	}
	f.svc.Remove(coreapi.Account{Name: "claude-c"})
	f.loop.until(t, "移除", func() bool { return f.svc.Working() == "" })
	if !strings.HasPrefix(f.svc.Problem(), "移除失败：") {
		t.Fatalf("删在用的号：%q", f.svc.Problem())
	}
}

func TestUnreachableHost(t *testing.T) {
	l := newLoop()
	svc := NewServiceFor("", coreapi.New(callerFunc(func() error { return errors.New("连不上") })), &fakeConvs{}, nil, l.accounts())
	svc.Refresh()
	l.until(t, "读完", func() bool { return svc.Problem() != "" })
	if svc.Problem() != "无法读取账号：连不上" {
		t.Fatalf("%q", svc.Problem())
	}
}

func TestReadingUntilRefreshAnswered(t *testing.T) {
	f := newFixture()
	f.svc.Refresh()
	f.svc.Refresh()
	if !f.svc.Reading() {
		t.Fatal("发出重读后 Reading 应为真")
	}
	f.loop.until(t, "两次重读都答回来", func() bool { return !f.svc.Reading() })
	if _, ok := f.svc.State(); !ok {
		t.Fatal("Reading 变假时应已读到账号")
	}

	l := newLoop()
	svc := NewServiceFor("", coreapi.New(callerFunc(func() error { return errors.New("连不上") })), &fakeConvs{}, nil, l.accounts())
	svc.Refresh()
	l.until(t, "读失败", func() bool { return !svc.Reading() })
	if svc.Problem() == "" {
		t.Fatal("读失败时 Reading 变假，原因在 Problem 里")
	}
}

type callerFunc func() error

func (f callerFunc) Call(context.Context, string, map[string]any) (json.RawMessage, error) {
	return nil, f()
}

func TestQuotaRefreshRules(t *testing.T) {
	clock := time.Now()
	f := newFixture()
	f.quota.now = func() time.Time { return clock }
	q := f.quota
	if q.Footnote(clock) != "暂无额度数据" {
		t.Fatalf("%q", q.Footnote(clock))
	}
	q.Refresh(false)
	if q.Footnote(clock) != "正在获取额度" {
		t.Fatalf("%q", q.Footnote(clock))
	}
	f.loop.until(t, "取到", func() bool { return !q.Refreshing() })
	if f.src.asked.Load() != 1 || q.Footnote(clock) != "刚刚更新" {
		t.Fatalf("没有数时要问：%d，%q", f.src.asked.Load(), q.Footnote(clock))
	}

	q.Refresh(true)
	f.loop.until(t, "读完", func() bool { return !q.Refreshing() })
	q.Refresh(false)
	f.loop.until(t, "读完", func() bool { return !q.Refreshing() })
	if f.src.asked.Load() != 1 || !f.serve.called("quota.get") {
		t.Fatalf("问了 %d 次，%q", f.src.asked.Load(), f.serve.calls)
	}

	clock = clock.Add(20 * time.Second)
	f.src.err = errors.New("Claude Code 起不来")
	q.Refresh(true)
	f.loop.until(t, "问完", func() bool { return !q.Refreshing() })
	if f.src.asked.Load() != 2 || q.Footnote(clock) != "刚刚更新。未能获取最新额度：Claude Code 起不来" {
		t.Fatalf("%d %q", f.src.asked.Load(), q.Footnote(clock))
	}
	if _, ok := q.Snapshot(); !ok {
		t.Fatal("没取到时留着已有的")
	}
}

func TestQuotaWithoutSource(t *testing.T) {
	l := newLoop()
	serve := newServe()
	serve.quota = snapshotJSON(40)
	q := NewQuota(coreapi.New(serve), nil, l.accounts(), nil)
	q.Refresh(true)
	l.until(t, "读完", func() bool { return !q.Refreshing() })
	s, ok := q.Snapshot()
	if h, _ := s.Headline(); !ok || h.PercentText() != "40" || h.Label != "每周 · 全部模型" {
		t.Fatalf("%+v", s)
	}
	if serve.called("quota.usage") {
		t.Fatal("没有 UsageSource 时不该要")
	}
}

func TestQuotaAsksCoreWhenNoProcessToBorrow(t *testing.T) {
	clock := time.Now()
	f := newFixture()
	f.quota.now = func() time.Time { return clock }
	f.src.none = true
	f.quota.Refresh(true)
	f.loop.until(t, "取到", func() bool { return !f.quota.Refreshing() })
	s, ok := f.quota.Snapshot()
	if h, _ := s.Headline(); !ok || h.PercentText() != "86" || !f.serve.called("quota.usage(自己问)") {
		t.Fatalf("%+v %v %q", s, ok, f.serve.calls)
	}
	if f.quota.Footnote(clock) != "刚刚更新" {
		t.Fatalf("%q", f.quota.Footnote(clock))
	}
}

func TestQuotaNilStateClearsOldSnapshotAndFreshCacheSkipsProbe(t *testing.T) {
	clock := time.Now()
	f := newFixture()
	f.quota.now = func() time.Time { return clock }
	f.serve.quota = snapshotJSON(42)
	f.quota.Refresh(false)
	f.loop.until(t, "首读新鲜缓存", func() bool { return !f.quota.Refreshing() })
	if f.src.asked.Load() != 0 {
		t.Fatalf("新鲜缓存不应问 source.Usage，实际问了 %d 次", f.src.asked.Load())
	}
	if _, ok := f.quota.Snapshot(); !ok {
		t.Fatal("期望拿到主机缓存快照")
	}
	f.quota.ApplyState(coreapi.QuotaState{
		Login:     &coreapi.SavedLogin{ID: "login-only-1", Name: "acct-x"},
		LoginOnly: true,
	})
	if _, ok := f.quota.Snapshot(); !ok {
		t.Fatal("ApplyState(LoginOnly=true) 不应清空现有账号额度")
	}
	f.quota.ApplyState(coreapi.QuotaState{})
	if _, ok := f.quota.Snapshot(); ok {
		t.Fatal("ApplyState(Snapshot=nil) 应清空旧账号额度")
	}
}

func TestQuotaSwitchedDuringInFlightRefreshDropsStaleResult(t *testing.T) {
	f := newFixture()
	release := make(chan struct{})
	started := make(chan struct{})
	staleReturned := make(chan struct{})
	var calls atomic.Int32
	q := NewQuota(coreapi.New(f.serve), usageSourceFunc(func(ctx context.Context) (json.RawMessage, error) {
		if calls.Add(1) == 1 {
			defer close(staleReturned)
			close(started)
			<-release
			return nil, errors.New("stale error from previous account")
		}
		return json.RawMessage(`{"rate_limits_available":true}`), nil
	}), f.loop.accounts(), nil)
	q.Refresh(true)
	<-started
	q.switched()
	f.loop.until(t, "新号刷新完成", func() bool { return !q.Refreshing() })
	close(release)
	<-staleReturned
	f.loop.until(t, "排空旧回调", func() bool { return len(f.loop.ch) == 0 })
	if _, ok := q.Snapshot(); !ok || q.err != nil {
		t.Fatalf("旧请求结果污染了新号状态：ok=%v err=%v", ok, q.err)
	}
}

type usageSourceFunc func(context.Context) (json.RawMessage, error)

func (fn usageSourceFunc) Usage(ctx context.Context) (json.RawMessage, error) { return fn(ctx) }

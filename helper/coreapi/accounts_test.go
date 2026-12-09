package coreapi

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

// accountsCaller 记下发出的方法名和参数，回 reply。
type accountsCaller struct {
	method string
	params map[string]any
	reply  string
}

func (f *accountsCaller) Call(_ context.Context, method string, p map[string]any) (json.RawMessage, error) {
	f.method, f.params = method, p
	if f.reply == "" {
		return nil, nil
	}
	return json.RawMessage(f.reply), nil
}

// TestAccountsMethods 核对每个函数发的方法名、参数，和解出来的结果（结果照 helper/accounts.go 的实际写法）。
func TestAccountsMethods(t *testing.T) {
	reset := time.Date(2026, 11, 23, 5, 0, 0, 0, time.UTC)
	snap := `{"windows":[{"kind":"session","group":"session","used":0.86,"resetsAt":"2026-11-23T05:00:00Z","severity":"warning","active":true,"label":"5 小时"}],"updatedAt":"2026-11-23T03:00:00Z"}`
	wantSnap := &QuotaSnapshot{
		Windows:   []QuotaWindow{{Kind: "session", Group: "session", Used: 0.86, ResetsAt: reset, Severity: SeverityWarning, Active: true, Label: "5 小时"}},
		UpdatedAt: time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC),
	}
	usage := json.RawMessage(`{"rate_limits_available":true}`)
	info := json.RawMessage(`{"status":"allowed"}`)
	cases := []struct {
		name       string
		reply      string
		run        func(*Client) (any, error)
		method     string
		params     map[string]any
		wantResult any
	}{
		{
			name:  "列账号",
			reply: `{"current":{"name":"claude","email":"a@example.com","subscription":"max","plan":"Ultra","current":true,"parked":true},"accounts":[{"name":"claude","email":"a@example.com","subscription":"max","plan":"Ultra","current":true,"parked":true},{"name":"claude-b","refreshExpiresAt":1700000000000,"loginEnded":true,"parked":true}],"procs":[{"pid":42,"owner":"zeta","status":"idle","kind":"interactive"}],"blocker":"终端里有 Claude Code 开着"}`,
			run: func(cl *Client) (any, error) {
				return cl.ListAccounts(context.Background())
			},
			method: "accounts.list",
			params: map[string]any{},
			wantResult: AccountList{
				Current: &Account{Name: "claude", Email: "a@example.com", Subscription: "max", Plan: "Ultra", Current: true, Parked: true},
				Accounts: []Account{
					{Name: "claude", Email: "a@example.com", Subscription: "max", Plan: "Ultra", Current: true, Parked: true},
					{Name: "claude-b", RefreshExpiresAt: 1700000000000, LoginEnded: true, Parked: true},
				},
				Procs:   []ClaudeProcess{{PID: 42, Owner: "zeta", Status: "idle", Kind: "interactive"}},
				Blocker: "终端里有 Claude Code 开着",
			},
		},
		{
			name:  "换号",
			reply: `{}`,
			run: func(cl *Client) (any, error) {
				return nil, cl.SwitchAccount(context.Background(), "claude-b")
			},
			method: "accounts.switch",
			params: map[string]any{"name": "claude-b"},
		},
		{
			name:  "记下",
			reply: `{"name":"claude-c"}`,
			run: func(cl *Client) (any, error) {
				return cl.SaveAccount(context.Background())
			},
			method:     "accounts.save",
			params:     map[string]any{},
			wantResult: "claude-c",
		},
		{
			name:  "登录前",
			reply: `{"name":"claude-d"}`,
			run: func(cl *Client) (any, error) {
				return cl.PrepareLogin(context.Background())
			},
			method:     "accounts.prepare_login",
			params:     map[string]any{},
			wantResult: "claude-d",
		},
		{
			name:  "开始登录",
			reply: `{"url":"https://claude.ai/oauth/authorize?x=1","name":"claude-d"}`,
			run: func(cl *Client) (any, error) {
				return cl.LoginStart(context.Background())
			},
			method:     "accounts.login_start",
			params:     map[string]any{},
			wantResult: LoginStart{URL: "https://claude.ai/oauth/authorize?x=1", Name: "claude-d"},
		},
		{
			name:  "交授权码",
			reply: `{"name":"claude-d"}`,
			run: func(cl *Client) (any, error) {
				return cl.LoginCode(context.Background(), "a#b")
			},
			method:     "accounts.login_code",
			params:     map[string]any{"code": "a#b"},
			wantResult: "claude-d",
		},
		{
			name:  "取消登录",
			reply: `{}`,
			run: func(cl *Client) (any, error) {
				return nil, cl.LoginCancel(context.Background())
			},
			method: "accounts.login_cancel",
			params: map[string]any{},
		},
		{
			name:  "删号",
			reply: `{}`,
			run: func(cl *Client) (any, error) {
				return nil, cl.RemoveAccount(context.Background(), "claude-b")
			},
			method: "accounts.remove",
			params: map[string]any{"name": "claude-b"},
		},
		{
			name:  "退出登录",
			reply: `{}`,
			run: func(cl *Client) (any, error) {
				return nil, cl.Logout(context.Background())
			},
			method: "accounts.logout",
			params: map[string]any{},
		},
		{
			name:  "列中转",
			reply: `{"current":null,"accounts":[],"procs":[],"relays":[{"name":"gw","baseUrl":"https://relay.example.com","model":"claude-opus-5-5","auth":"bearer","hasKey":true,"keyEditable":true,"current":true}]}`,
			run: func(cl *Client) (any, error) {
				l, err := cl.ListAccounts(context.Background())
				return l.CurrentRelay(), err
			},
			method: "accounts.list",
			params: map[string]any{},
			wantResult: &Relay{Name: "gw", BaseURL: "https://relay.example.com", Model: "claude-opus-5-5",
				HasKey: true, KeyEditable: true, Current: true},
		},
		{
			name:  "存中转",
			reply: `{}`,
			run: func(cl *Client) (any, error) {
				return nil, cl.SaveRelay(context.Background(), RelayInput{Name: "gw", BaseURL: "https://r", Key: "k",
					Model: "m", Create: true})
			},
			method: "accounts.relay_save",
			params: map[string]any{"name": "gw", "baseUrl": "https://r", "key": "k", "model": "m",
				"create": true},
		},
		{
			name:  "删中转",
			reply: `{}`,
			run: func(cl *Client) (any, error) {
				return nil, cl.RemoveRelay(context.Background(), "gw")
			},
			method: "accounts.relay_remove",
			params: map[string]any{"name": "gw"},
		},
		{
			name:  "拉模型列表",
			reply: `{"models":[{"id":"claude-opus-5-5","displayName":"Claude Opus 5.5"},{"id":"gpt-5"}]}`,
			run: func(cl *Client) (any, error) {
				return cl.RelayModels(context.Background(), "gw", "https://r", "")
			},
			method:     "accounts.relay_models",
			params:     map[string]any{"name": "gw", "baseUrl": "https://r", "key": ""},
			wantResult: []RelayModel{{ID: "claude-opus-5-5", DisplayName: "Claude Opus 5.5"}, {ID: "gpt-5"}},
		},
		{
			name:  "读额度",
			reply: `{"snapshot":` + snap + `}`,
			run: func(cl *Client) (any, error) {
				return cl.Quota(context.Background())
			},
			method:     "quota.get",
			params:     map[string]any{},
			wantResult: QuotaState{Snapshot: wantSnap},
		},
		{
			name:  "还没有额度",
			reply: `{"snapshot":null}`,
			run: func(cl *Client) (any, error) {
				return cl.Quota(context.Background())
			},
			method:     "quota.get",
			params:     map[string]any{},
			wantResult: QuotaState{},
		},
		{
			name:  "在用中转",
			reply: `{"snapshot":null,"relay":"gw"}`,
			run: func(cl *Client) (any, error) {
				s, err := cl.Quota(context.Background())
				return s.Subscribed(), err
			},
			method:     "quota.get",
			params:     map[string]any{},
			wantResult: false,
		},
		{
			name:  "登录已失效",
			reply: `{"harness":"claude","snapshot":null,"relay":"","loginEnded":true}`,
			run: func(cl *Client) (any, error) {
				return cl.Quota(context.Background())
			},
			method:     "quota.get",
			params:     map[string]any{},
			wantResult: QuotaState{Harness: "claude", LoginEnded: true},
		},
		{
			name: "订阅额度",
			run: func(cl *Client) (any, error) {
				return nil, cl.WatchQuota(context.Background(), true)
			},
			method: "quota.watch",
			params: map[string]any{"watch": true},
		},
		{
			name: "退订额度",
			run: func(cl *Client) (any, error) {
				return nil, cl.WatchQuota(context.Background(), false)
			},
			method: "quota.watch",
			params: map[string]any{"watch": false},
		},
		{
			name:  "交 get_usage",
			reply: `{"snapshot":` + snap + `,"fresh":false}`,
			run: func(cl *Client) (any, error) {
				return cl.SubmitQuotaUsage(context.Background(), usage)
			},
			method:     "quota.usage",
			params:     map[string]any{"response": usage},
			wantResult: QuotaUsage{Snapshot: wantSnap, Fresh: false},
		},
		{
			name:  "交 rate_limit_event",
			reply: `{"snapshot":` + snap + `,"changed":true}`,
			run: func(cl *Client) (any, error) {
				return cl.SubmitQuotaEvent(context.Background(), info)
			},
			method:     "quota.event",
			params:     map[string]any{"info": info},
			wantResult: QuotaEvent{Snapshot: wantSnap, Changed: true},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &accountsCaller{reply: c.reply}
			got, err := c.run(New(f))
			if err != nil {
				t.Fatal(err)
			}
			if f.method != c.method || !reflect.DeepEqual(f.params, c.params) {
				t.Errorf("发的是 %s %v，要的是 %s %v", f.method, f.params, c.method, c.params)
			}
			if !reflect.DeepEqual(got, c.wantResult) {
				t.Errorf("结果是 %#v，要的是 %#v", got, c.wantResult)
			}
		})
	}
}

// TestAccountsSnapshotAt 核对按客户端时钟看额度和挑头条：被拒时是最满的，过了重置、解除时刻后从零算、是服务器挑的。
func TestAccountsSnapshotAt(t *testing.T) {
	now := time.Now()
	s := QuotaSnapshot{Blocked: true, BlockedUntil: now.Add(time.Minute), Windows: []QuotaWindow{
		{Kind: "session", Used: 1, ResetsAt: now.Add(time.Minute), Severity: SeverityCritical},
		{Kind: "weekly_all", Used: 0.5, Active: true},
	}}
	if h, _ := s.Headline(); h.Kind != "session" {
		t.Fatalf("被拒时头条是最满的：%+v", h)
	}
	later := s.At(now.Add(2 * time.Minute))
	if later.Blocked || later.Windows[0].Used != 0 || later.Windows[0].Severity != SeverityNormal || s.Windows[0].Used != 1 {
		t.Fatalf("%+v", later)
	}
	if h, _ := later.Headline(); h.Kind != "weekly_all" {
		t.Fatalf("解除后回落到周限：%+v", h)
	}
}

func TestQuotaHeadlinePrefersWeeklyAndClearsExpiredActive(t *testing.T) {
	t.Parallel()
	// Claude：即便 5 小时窗口更高且带 Active，头条仍固定取全部模型周限
	claude := QuotaSnapshot{Windows: []QuotaWindow{
		{Kind: "session", Group: "session", Used: 0.85, Active: true},
		{Kind: "weekly_all", Group: "weekly", Used: 0.12},
		{Kind: "weekly_scoped", Group: "weekly", Scope: "Fable", Used: 0.10},
	}}
	if h, ok := claude.Headline(); !ok || h.Kind != "weekly_all" || h.PercentText() != "12" {
		t.Fatalf("Claude 头条应取全部模型周限：%+v %v", h, ok)
	}

	// Antigravity：即便 Claude / GPT 周限更高且带旧缓存的 Active，头条仍固定取 Gemini 周限
	agy := QuotaSnapshot{Windows: []QuotaWindow{
		{Kind: "weekly_scoped", Group: "weekly", Scope: "Gemini", Used: 0.19},
		{Kind: "session_scoped", Group: "session", Scope: "Gemini", Used: 0.07},
		{Kind: "weekly_scoped", Group: "weekly", Scope: "Claude / GPT", Used: 0.50, Active: true},
		{Kind: "session_scoped", Group: "session", Scope: "Claude / GPT", Used: 0},
	}}
	if h, ok := agy.Headline(); !ok || h.Scope != "Gemini" || h.Group != "weekly" || h.PercentText() != "19" {
		t.Fatalf("Antigravity 头条应取 Gemini 周限：%+v %v", h, ok)
	}

	// 仅非周限窗口时，过期窗口的 Active 须随 At 清除，避免已归零的窗口抢占头条
	now := time.Now()
	sessions := QuotaSnapshot{Windows: []QuotaWindow{
		{Kind: "session_scoped", Group: "session", Scope: "A", Used: 0.9, ResetsAt: now.Add(time.Minute), Active: true},
		{Kind: "session_scoped", Group: "session", Scope: "B", Used: 0.4, ResetsAt: now.Add(time.Hour)},
	}}
	after := sessions.At(now.Add(2 * time.Minute))
	if after.Windows[0].Active {
		t.Fatalf("过期窗口的 Active 应被清除：%+v", after.Windows[0])
	}
	if h, ok := after.Headline(); !ok || h.Scope != "B" || h.PercentText() != "40" {
		t.Fatalf("过期后头条应落到剩余非零窗口：%+v %v", h, ok)
	}
}

// 套餐的显示名：核心给了展示名（Ultra）就用它，没有时（旧存档、还没拉到资料）才由订阅类型写成。
func TestPlanLabel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		plan, subscription, want string
	}{
		{"Ultra", "max", "Ultra"},
		{" Max ", "max", "Max"},
		{"", "max", "Max"},
		{"", "pro", "Pro"},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := (Account{Plan: c.plan, Subscription: c.subscription}).PlanLabelIn("zh-Hans"); got != c.want {
			t.Errorf("账号 plan=%q subscription=%q：%q，期望 %q", c.plan, c.subscription, got, c.want)
		}
		if got := (QuotaSnapshot{Plan: c.plan, Subscription: c.subscription}).PlanLabelIn("zh-Hans"); got != c.want {
			t.Errorf("额度 plan=%q subscription=%q：%q，期望 %q", c.plan, c.subscription, got, c.want)
		}
	}
}

// 百分数按上游读数精度显示：步长有几位小数就显示几位，最多 2 位；连续浮点（步长 0）取 2 位；末尾的 0 和小数点都去掉。
// 用例的读数取自各家实际缓存：Claude 的 percent_precise（步长 0.1）、Codex 的整数（步长 1）、Antigravity 的剩余比例（连续浮点）。
func TestFormatPercent(t *testing.T) {
	cases := []struct {
		name      string
		pct, step float64
		want      string
	}{
		{"Claude 0.1 精度", 0.011000000000000001 * 100, 0.1, "1.1"},
		{"Claude 0.1 精度整数省小数", 12.0, 0.1, "12"},
		{"Codex 整数精度不受浮点误差影响", 0.13 * 100, 1, "13"},
		{"Codex 整数精度四舍五入", 0.29 * 100, 1, "29"},
		{"Antigravity 连续浮点取 2 位", 0.9955381560139358 * 100, 0, "99.55"},
		{"连续浮点末尾 0 去掉", 76.7, 0, "76.7"},
		{"连续浮点整数", 50, 0, "50"},
		{"步长 0.25 取 2 位", 12.5, 0.25, "12.5"},
		{"步长细于 0.01 仍最多 2 位", 1.23456, 0.001, "1.23"},
		{"极小步长不当成整数", 33.3333, 1e-12, "33.33"},
		{"零", 0, 0.1, "0"},
		{"负数归零", -3, 1, "0"},
		{"NaN 归零", math.NaN(), 1, "0"},
		{"整数精度 0.57、0.58 不被浮点截断", 0.57 * 100, 1, "57"},
		{"整数精度 0.58", 0.58 * 100, 1, "58"},
		{"超出上限照实显示", 104.4, 1, "104"},
	}
	for _, tc := range cases {
		if got := FormatPercent(tc.pct, tc.step); got != tc.want {
			t.Errorf("%s: FormatPercent(%v, %v) = %q，要 %q", tc.name, tc.pct, tc.step, got, tc.want)
		}
	}
	// 精度从核心的 JSON 一路带到窗口上。
	var w QuotaWindow
	if err := json.Unmarshal([]byte(`{"kind":"weekly_all","step":0.1,"used":0.011000000000000001}`), &w); err != nil {
		t.Fatal(err)
	}
	if got := w.PercentText(); got != "1.1" {
		t.Fatalf("PercentText = %q，要 1.1", got)
	}
}

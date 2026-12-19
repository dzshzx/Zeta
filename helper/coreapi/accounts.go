package coreapi

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 账号与额度：accounts.* 和 quota.*（docs/core.md「账号与额度」，核心里的实现在 helper/accounts.go 与 helper/accounts）。
// 本文件分三段：账号（列、换、记下、删）、登录、额度。出错的 code 见 docs/core.md。

// CodeNoSubscription 是 conv.quota（Conversation.Quota）出错时的 code：这台主机在用中转或登录已经结束，没有订阅额度可问（Quota 分得清是哪种）。
const CodeNoSubscription = sessionproto.CodeNoSubscription

// CodeNoProcess 是 conv.quota 出错时的 code：这个对话没有进程可借，或借的进程没等到应答就结束了。
const CodeNoProcess = "errNoProcess"

// Account 是记下的一个账号：身份和套餐，没有令牌（同 helper/accounts 的 Account）。
type Account struct {
	// AccountKey 是当前账号的匿名标识，供账号列表与额度读数核对归属。
	AccountKey string `json:"accountKey,omitempty"`
	// Name 是账号名（claude、claude-b…）；在用的登录还没记过、认不出是哪个号时为空。
	Name         string `json:"name"`
	Email        string `json:"email,omitempty"`
	Organization string `json:"organization,omitempty"`
	DisplayName  string `json:"displayName,omitempty"`
	// Subscription 是订阅类型（pro、max、team…）；Max 与 Ultra 都是 max，分不开。
	Subscription string `json:"subscription,omitempty"`
	// Plan 是套餐的展示名（Pro、Max、Ultra…）；旧的存档里没有时为空。显示用 PlanLabelIn。
	Plan string `json:"plan,omitempty"`
	// PlanCode 是套餐名的种类码（planUnknown：还不知道套餐，Plan 只是占位名）；没有时为空。
	PlanCode string `json:"planCode,omitempty"`
	// RefreshExpiresAt 是续期凭证的到期时刻（Unix 毫秒），过了只能重新登录；不知道时为 0。
	RefreshExpiresAt int64 `json:"refreshExpiresAt,omitempty"`
	// LoginEnded 是 Claude Code 已经结束了这个号的登录（凭据里的续期令牌是空字符串），只能重新登录。
	LoginEnded bool `json:"loginEnded,omitempty"`
	// Current、Parked：在用的、存着档的。
	Current bool `json:"current"`
	Parked  bool `json:"parked"`
}

// Title 是给人看的名字：邮箱，没有时是显示名，再没有是账号名。
func (a Account) Title() string {
	for _, s := range []string{a.Email, a.DisplayName} {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return a.Name
}

// PlanLabelIn 是套餐名用界面语言 locale 说出来的文字，见 PlanText。
func (a Account) PlanLabelIn(locale string) string {
	return PlanText(locale, a.PlanCode, a.Plan, a.Subscription)
}

// Expired 报告这个号在 now 时只能重新登录：Claude Code 结束了它的登录（LoginEnded），或续期凭证过了期。两种对用户是一回事，
// 界面都说「登录已失效」；在用的号是这样时额度那里也只说这一句，「当前」换成「重新登录」。
func (a Account) Expired(now time.Time) bool {
	return a.LoginEnded || (a.RefreshExpiresAt > 0 && a.RefreshExpiresAt <= now.UnixMilli())
}

// PlanText 是套餐名用界面语言 locale 说出来的文字：有种类码 code（planUnknown：还不知道套餐）时按它说；
// 否则展示名 plan 不为空就用它，再否则把订阅类型（pro、max…）首字符大写。各端显示套餐名都经它。
func PlanText(locale, code, plan, subscription string) string {
	return locales.Msg{Key: code}.InOr(locale, planLabel(plan, subscription))
}

func planLabel(plan, subscription string) string {
	if plan = strings.TrimSpace(plan); plan != "" {
		return plan
	}
	if subscription == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(subscription)
	return string(unicode.ToUpper(r)) + subscription[size:]
}

// ClaudeProcess 是 ~/.claude/sessions 登记的一个还开着的 Claude Code 进程。Owner 是托管它的 Zeta 包（zeta、zeta-dev…），别处起的为空。
type ClaudeProcess struct {
	PID    int    `json:"pid"`
	Owner  string `json:"owner"`
	Status string `json:"status"`
	Kind   string `json:"kind"`
}

// AccountList 是一台主机上的账号，accounts.list 的结果。
type AccountList struct {
	// Current 是在用的登录，未登录时为 nil；认不出是哪个号时 Name 为空。
	Current *Account `json:"current"`
	// Accounts 是要列的账号：在用的在前，再是存着的其他账号。
	Accounts []Account `json:"accounts"`
	// Procs 是开着的 Claude Code 进程。
	Procs []ClaudeProcess `json:"procs"`
	// Blocker 说明别的包或终端里的 Claude Code 挡着换号，没有时为空。
	Blocker string `json:"blocker,omitempty"`
	// Relays 是中转（claude-switch 的非账号目标），按名字排；在用中转时 Current 为 nil，那一项的 Current 为真。
	Relays []Relay `json:"relays"`
}

// IsCurrent 报告 a 是不是在用的那个。
func (l AccountList) IsCurrent(a Account) bool { return l.Current != nil && a.Name == l.Current.Name }

// CurrentRelay 是在用的中转；在用账号（或未登录）时为 nil。
func (l AccountList) CurrentRelay() *Relay {
	for i := range l.Relays {
		if l.Relays[i].Current {
			return &l.Relays[i]
		}
	}
	return nil
}

// ListAccounts 列这台主机上的账号、开着的 Claude Code 和挡着换号的原因（accounts.list）。
func (cl *Client) ListAccounts(ctx context.Context) (AccountList, error) {
	return get[AccountList](ctx, cl.c, "accounts.list", params{})
}

// SwitchAccount 换成存着的账号或中转 name（accounts.switch）。
func (cl *Client) SwitchAccount(ctx context.Context, name string) error {
	return call(ctx, cl.c, "accounts.switch", params{"name": name})
}

// SaveAccount 给还没记过的在用登录起个空闲的名字记下，返回这个名字（accounts.save）。
func (cl *Client) SaveAccount(ctx context.Context) (string, error) {
	r, err := get[accountName](ctx, cl.c, "accounts.save", params{})
	return r.Name, err
}

// RemoveAccount 删掉不在用的 name 在这台主机上的存档与记录（accounts.remove）；服务端仍是登录状态。
func (cl *Client) RemoveAccount(ctx context.Context, name string) error {
	return call(ctx, cl.c, "accounts.remove", params{"name": name})
}

//
// 中转是 claude-switch 的非账号目标：一份 Claude Code 设置（地址、读密钥的 apiKeyHelper、默认模型），换过去同换号，用
// SwitchAccount。协议只有 Anthropic Messages，不用选鉴权方式：Claude Code 用密钥文件时 x-api-key 和 Authorization: Bearer 两个头都发，
// 核心拉模型列表时也两个都带。

// Relay 是一个中转（同 helper/accounts 的 Relay），没有密钥的值。
type Relay struct {
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl"`
	// Model 是这个中转上新对话的默认模型，没设时为空。
	Model string `json:"model"`
	// HasKey 是配了密钥；KeyEditable 是 Zeta 能改它的密钥（用户自己放的、密钥不是从家目录里的文件读的中转只读）。
	HasKey      bool `json:"hasKey"`
	KeyEditable bool `json:"keyEditable"`
	Current     bool `json:"current"`
}

// RelayInput 是添加、修改中转的参数。Key 在修改时为空表示不改；Model 为空是不设默认模型。
type RelayInput struct {
	Name, BaseURL, Key, Model string
	Create                    bool
}

// SaveRelay 添加（in.Create）或修改一个中转（accounts.relay_save）。
func (cl *Client) SaveRelay(ctx context.Context, in RelayInput) error {
	return call(ctx, cl.c, "accounts.relay_save", params{"name": in.Name, "baseUrl": in.BaseURL,
		"key": in.Key, "model": in.Model, "create": in.Create})
}

// RemoveRelay 删掉一个不在用的中转（accounts.relay_remove）。
func (cl *Client) RemoveRelay(ctx context.Context, name string) error {
	return call(ctx, cl.c, "accounts.relay_remove", params{"name": name})
}

// RelayModel 是中转或模型目录报的一个模型。
type RelayModel = sessionproto.RelayModel

// RelayModels 用地址、密钥拉中转的模型列表（accounts.relay_models）；key 为空时用已保存的中转 name 的密钥。
func (cl *Client) RelayModels(ctx context.Context, name, baseURL, key string) ([]RelayModel, error) {
	r, err := get[struct {
		Models []RelayModel `json:"models"`
	}](ctx, cl.c, "accounts.relay_models", params{"name": name, "baseUrl": baseURL, "key": key})
	return r.Models, err
}

type accountName struct {
	Name string `json:"name"`
}

//
// 登录另一个号：客户端用 LoginStart 拿到授权网址、让用户打开，再用 LoginCode 交回授权码；登录命令由核心跑。
// 自己跑登录命令的调用方（契约测试）先调 PrepareLogin。

// 交授权码出错时的 code（docs/core.md「账号与额度」）。
const (
	CodeLoginIncomplete = "login_incomplete" // 授权码不完整，登录还在等：改了再交
	CodeNoLogin         = "no_login"         // 没有在等的登录：重新开始
)

// LoginStart 是开始登录的结果：授权网址，和登录后新号会记成的名字（没登录过时为空）；ID 是这次登录的编号，
// 额度推送的 Login 报到它时登录已经完成。
type LoginStart struct {
	URL  string `json:"url"`
	Name string `json:"name"`
	ID   string `json:"id,omitempty"`
}

// LoginStart 把在用的号存档并退出登录，在主机上起 claude auth login，返回授权网址（accounts.login_start）。
func (cl *Client) LoginStart(ctx context.Context) (LoginStart, error) {
	return get[LoginStart](ctx, cl.c, "accounts.login_start", params{})
}

// LoginCode 把授权码交给在等的登录命令，成功时返回记下的新号的名字（accounts.login_code）。
// 出错的 code 是 CodeLoginIncomplete 时登录还在等；其余情况登录已结束，要重新开始。
func (cl *Client) LoginCode(ctx context.Context, code string) (string, error) {
	r, err := get[accountName](ctx, cl.c, "accounts.login_code", params{"code": code})
	return r.Name, err
}

// LoginCancel 结束正在进行的登录（accounts.login_cancel）。
func (cl *Client) LoginCancel(ctx context.Context) error {
	return call(ctx, cl.c, "accounts.login_cancel", nil)
}

// PrepareLogin 为登录另一个号做准备：起好新号的名字、把在用的号存档并退出登录，返回新号的名字（accounts.prepare_login）。
func (cl *Client) PrepareLogin(ctx context.Context) (string, error) {
	r, err := get[accountName](ctx, cl.c, "accounts.prepare_login", params{})
	return r.Name, err
}

// Severity 是一个额度窗口有多紧张。
type Severity int

const (
	SeverityNormal Severity = iota
	SeverityWarning
	SeverityCritical
)

var severityNames = []string{"normal", "warning", "critical"}

// String 返回 normal、warning 或 critical；越界值回落到 normal。
func (s Severity) String() string {
	if s < 0 || int(s) >= len(severityNames) {
		return severityNames[0]
	}
	return severityNames[s]
}

// MarshalText 写出 normal、warning、critical，与 UnmarshalText 对称。
func (s Severity) MarshalText() ([]byte, error) {
	return []byte(s.String()), nil
}

// UnmarshalText 认 normal、warning、critical；不认识的当 normal。
func (s *Severity) UnmarshalText(b []byte) error {
	*s = Severity(max(slices.Index(severityNames, string(b)), 0))
	return nil
}

// QuotaWindow 是订阅额度的一个窗口：5 小时、每周、每周里按模型分的……种类和次序都照服务器给的。
type QuotaWindow struct {
	// 次数与比例互斥。次数为零仍有读数，Unavailable 表示两者都没有。
	Remaining   *int64 `json:"remaining,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`

	Kind  string `json:"kind"`
	Group string `json:"group"`
	// Scope 是按模型或入口分的窗口的显示名，不分的为空。
	Scope string `json:"scope,omitempty"`
	// Step 是上游读数精度步长（百分点）：1% 整数为 1、0.1% 精确读数为 0.1、连续浮点或不知道时为 0。
	Step float64 `json:"step,omitempty"`
	// Used 是已用比例，通常 0～1。
	Used float64 `json:"used"`
	// ResetsAt 是重置时刻，不知道时为零值。
	ResetsAt time.Time `json:"resetsAt,omitzero"`
	Severity Severity  `json:"severity"`
	// Active：服务器挑的「只能显示一个时显示这个」。
	Active bool `json:"active,omitempty"`
	// Label 是界面上的名字（源语言）；LabelCode 是它的种类码（核心文字表的键，参数 scope 就是 Scope），按界面语言出字用 LabelIn。
	Label     string `json:"label"`
	LabelCode string `json:"labelCode,omitempty"`
}

// LabelIn 是窗口的名字用界面语言 locale 说出来的文字：服务器给的原文没有种类码，取字规则见 `locales.Msg.InOr`。
func (w QuotaWindow) LabelIn(locale string) string {
	return locales.Msg{Key: w.LabelCode, Args: map[string]any{"scope": w.Scope}}.InOr(locale, w.Label)
}

// Ratio 仅在上游提供比例时返回进度条的值。
func (w QuotaWindow) Ratio() *float64 {
	if w.Unavailable || w.Remaining != nil {
		return nil
	}
	return &w.Used
}

// PercentText 是界面上显示的已用百分数（不带百分号），按上游读数精度取小数位，见 FormatPercent。
func (w QuotaWindow) PercentText() string {
	if ratio := w.Ratio(); ratio != nil {
		return FormatPercent(*ratio*100, w.Step)
	}
	return ""
}

func percentDigits(step float64) int {
	if !(step >= 0.01) || math.IsInf(step, 0) {
		return maxPercentDigits
	}
	for d := range maxPercentDigits {
		scaled := step * math.Pow10(d)
		if math.Abs(scaled-math.Round(scaled)) < 1e-9 {
			return d
		}
	}
	return maxPercentDigits
}

const maxPercentDigits = 2

func roundPercent(pct, step float64) float64 {
	if math.IsNaN(pct) || pct <= 0 {
		return 0
	}
	scale := math.Pow10(percentDigits(step))
	return math.Round(pct*scale) / scale
}

// FormatPercent 是百分数 pct 的显示文字（不带百分号）：按 roundPercent 取位后去掉末尾的 0，整数不带小数点
// （精度 0.1 的 12.0 显示 12，连续浮点的 99.5538 显示 99.55）。
func FormatPercent(pct, step float64) string {
	// 值已按位数舍入，最短表示自然没有末尾的 0。
	return strconv.FormatFloat(roundPercent(pct, step), 'f', -1, 64)
}

// QuotaExtra 是额外用量（超出套餐后按量付费或积分余额），金额按 Currency 的最小单位计（默认 2 位小数；DecimalPlaces 给定精度）。
type QuotaExtra struct {
	Enabled       bool     `json:"enabled"`
	UsedMin       *float64 `json:"usedMinor,omitempty"`
	LimitMin      *float64 `json:"limitMinor,omitempty"`
	BalanceMin    *float64 `json:"balanceMinor,omitempty"`
	Unlimited     bool     `json:"unlimited,omitempty"`
	Currency      string   `json:"currency,omitempty"`
	Used          *float64 `json:"used,omitempty"`
	DecimalPlaces *int     `json:"decimalPlaces,omitempty"`
}

// PlanLabelIn 同 Account.PlanLabelIn。
func (s QuotaSnapshot) PlanLabelIn(locale string) string {
	return PlanText(locale, s.PlanCode, s.Plan, s.Subscription)
}

// QuotaSnapshot 是一个账号的订阅额度（quota.* 结果里的 snapshot，同 helper/accounts 的 Snapshot）。
type QuotaSnapshot struct {
	// AccountKey 是当前账号的匿名标识，供账号列表与额度读数核对归属。
	AccountKey string `json:"accountKey,omitempty"`
	// ResetCredits 是 Codex 返回的可用重置卡数，未提供时为 nil。ResetKey 只对这次读取的账号和额度有效。
	ResetCredits *int          `json:"resetCredits,omitempty"`
	ResetKey     string        `json:"resetKey,omitempty"`
	Windows      []QuotaWindow `json:"windows"`
	Extra        *QuotaExtra   `json:"extra,omitempty"`
	// Subscription 是订阅类型；Max 与 Ultra 都是 max，分不开。
	Subscription string `json:"subscription,omitempty"`
	// Plan 是套餐的展示名（Pro、Max、Ultra…）；旧的快照里没有时为空。显示用 PlanLabelIn。
	Plan string `json:"plan,omitempty"`
	// PlanCode 同 Account.PlanCode。
	PlanCode string `json:"planCode,omitempty"`
	// Unavailable：这种登录没有订阅额度。
	Unavailable  bool      `json:"unavailable,omitempty"`
	Blocked      bool      `json:"blocked,omitempty"`
	BlockedUntil time.Time `json:"blockedUntil,omitzero"`
	// UpdatedAt 是核心收到这份数的时刻。
	UpdatedAt time.Time `json:"updatedAt"`
}

// At 是按 now 看的额度：过了重置时刻的窗口从零算起，过了解除时刻的拒绝不再算数。核心给的是收到时的数，客户端按自己的时钟看。
func (s QuotaSnapshot) At(now time.Time) QuotaSnapshot {
	expired := slices.ContainsFunc(s.Windows, func(w QuotaWindow) bool {
		return !w.ResetsAt.IsZero() && !w.ResetsAt.After(now)
	})
	unblocked := s.Blocked && !s.BlockedUntil.IsZero() && !s.BlockedUntil.After(now)
	if !expired && !unblocked {
		return s
	}
	out := s
	if expired {
		out.Windows = make([]QuotaWindow, len(s.Windows))
		for i, w := range s.Windows {
			if !w.ResetsAt.IsZero() && !w.ResetsAt.After(now) {
				if w.Remaining != nil {
					w.Remaining = nil
					w.Unavailable = true
				}
				w.Used, w.ResetsAt, w.Severity, w.Active = 0, time.Time{}, SeverityNormal, false
			}
			out.Windows[i] = w
		}
	}
	if unblocked {
		out.Blocked, out.BlockedUntil = false, time.Time{}
	}
	return out
}

// Headline 是只能显示一个时显示的窗口：被拒时是最满的；否则优先展示周限（全部模型周限，其次 Gemini 周限，
// 其次其他周限中服务器标出或最满的）；没有周限时才退回服务器标出或最满的窗口。没有窗口时 ok 为 false。
func (s QuotaSnapshot) Headline() (w QuotaWindow, ok bool) {
	if len(s.Windows) == 0 {
		return QuotaWindow{}, false
	}
	if slices.ContainsFunc(s.Windows, func(w QuotaWindow) bool { return w.Unavailable }) {
		available := slices.DeleteFunc(slices.Clone(s.Windows), func(w QuotaWindow) bool { return w.Unavailable })
		if len(available) > 0 {
			s.Windows = available
		}
	}
	if s.Blocked {
		return slices.MaxFunc(s.Windows, func(a, b QuotaWindow) int {
			return cmp.Compare(a.Used, b.Used)
		}), true
	}
	if i := slices.IndexFunc(s.Windows, func(w QuotaWindow) bool { return w.Kind == "weekly_all" }); i >= 0 {
		return s.Windows[i], true
	}
	if i := slices.IndexFunc(s.Windows, func(w QuotaWindow) bool {
		return isWeeklyWindow(w) && strings.EqualFold(w.Scope, "Gemini")
	}); i >= 0 {
		return s.Windows[i], true
	}
	if w, ok := pickWindow(s.Windows, isWeeklyWindow); ok {
		return w, true
	}
	return pickWindow(s.Windows, nil)
}

func isWeeklyWindow(w QuotaWindow) bool {
	return w.Group == "weekly" || strings.HasPrefix(w.Kind, "weekly")
}

func pickWindow(windows []QuotaWindow, match func(QuotaWindow) bool) (QuotaWindow, bool) {
	best := -1
	for i, w := range windows {
		if match != nil && !match(w) {
			continue
		}
		if w.Active {
			return w, true
		}
		if best < 0 || cmp.Compare(w.Used, windows[best].Used) > 0 {
			best = i
		}
	}
	if best < 0 {
		return QuotaWindow{}, false
	}
	return windows[best], true
}

// QuotaState 是 quota.get 的结果，也是推送 quota.snapshot 的样子：在用账号存着的额度（还没有时 Snapshot 为 nil）。Relay 不空时
// 这台设备在用中转（claude-switch 的非账号目标），没有订阅额度，Snapshot 一定为 nil：客户端据 Subscribed 决定显不显示额度，
// 不在各个界面自己猜。LoginEnded 为真时 Claude Code 已经结束了在用的登录，Snapshot 同样为 nil：额度那里只说「登录已失效」（和「这种登录
// 没有订阅额度」的 QuotaSnapshot.Unavailable 是两回事）。
type QuotaState struct {
	Harness    string         `json:"harness,omitempty"`
	Snapshot   *QuotaSnapshot `json:"snapshot"`
	Relay      string         `json:"relay"`
	LoginEnded bool           `json:"loginEnded"`
}

// LoginSavedPush 是推送 accounts.login_saved 的类型名。
const LoginSavedPush = "accounts.login_saved"

// LoginSaved 是推送 accounts.login_saved 的样子：工具 Harness 最近一次收尾记下了新号的登录。
type LoginSaved struct {
	Harness string     `json:"harness"`
	Login   SavedLogin `json:"login"`
}

// WatchAccounts 订阅（on 为真）或退订这台主机上全部工具的账号推送 accounts.login_saved（accounts.watch）；订阅时先补推各工具
// 最近一次的。推送由客户端自己解。
func (cl *Client) WatchAccounts(ctx context.Context, on bool) error {
	return call(ctx, cl.c, "accounts.watch", params{"watch": on})
}

// SavedLogin 是一次收尾记下了新号的登录，ID 同 LoginStart.ID。
type SavedLogin struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Subscribed 是在用订阅账号（不是中转）：只有这时才有订阅额度一节（登录失效时这一节只说「登录已失效」）。
func (s QuotaState) Subscribed() bool { return s.Relay == "" }

// Quota 读在用账号存着的额度（quota.get）。
func (cl *Client) Quota(ctx context.Context) (QuotaState, error) {
	return get[QuotaState](ctx, cl.c, "quota.get", nil)
}

// WatchQuota 订阅（on 为真）或退订额度的推送 quota.snapshot（quota.watch）；推送由客户端自己解。
func (cl *Client) WatchQuota(ctx context.Context, on bool) error {
	return call(ctx, cl.c, "quota.watch", params{"watch": on})
}

// ConsumeResetCredit 只提交确认时的幂等键，回传 Codex 的操作结果。
func (cl *Client) ConsumeResetCredit(ctx context.Context, key string) (string, error) {
	return get[string](ctx, cl.c, "quota.consumeResetCredit", params{"key": key})
}

// QuotaUsage 是 quota.usage 的结果。
type QuotaUsage struct {
	Snapshot *QuotaSnapshot `json:"snapshot"`
	// Fresh 为假：Claude Code 这次没取到服务器的数，留着的是已有的窗口。
	Fresh bool `json:"fresh"`
	// Relay 不空时在用中转：没读没存，Snapshot 为 nil。
	Relay string `json:"relay"`
	// LoginEnded：在用的登录已经结束，没读没存，Snapshot 为 nil。
	LoginEnded bool `json:"loginEnded"`
}

// SubmitQuotaUsage 把 get_usage 的应答（control_response 的 response.response）交给核心读成额度并存起来（quota.usage）。
func (cl *Client) SubmitQuotaUsage(ctx context.Context, response json.RawMessage) (QuotaUsage, error) {
	return get[QuotaUsage](ctx, cl.c, "quota.usage", params{"response": response})
}

// QuotaEvent 是 quota.event 的结果。
type QuotaEvent struct {
	Snapshot *QuotaSnapshot `json:"snapshot"`
	// Changed：存着的额度因这次事件变了。
	Changed bool `json:"changed"`
	// Relay 不空时在用中转：没并没存，Snapshot 为 nil。
	Relay string `json:"relay"`
	// LoginEnded：在用的登录已经结束，没并没存，Snapshot 为 nil。
	LoginEnded bool `json:"loginEnded"`
}

// SubmitQuotaEvent 把对话里 rate_limit_event 的 rate_limit_info 并进存着的额度（quota.event）。核心接着的对话里的事件核心已经存了，不用再交。
func (cl *Client) SubmitQuotaEvent(ctx context.Context, info json.RawMessage) (QuotaEvent, error) {
	return get[QuotaEvent](ctx, cl.c, "quota.event", params{"info": info})
}

// Logout 退出这台主机上在用的登录（accounts.logout）：Claude Code 是 claude auth logout，Antigravity 删掉在用的令牌、
// 撤下在用的中转。
func (cl *Client) Logout(ctx context.Context) error {
	return call(ctx, cl.c, "accounts.logout", nil)
}

package accounts

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/reading"
)

// Severity 是一个额度窗口有多紧张。
type Severity int

const (
	Normal Severity = iota
	Warning
	Critical
)

var severityNames = []string{"normal", "warning", "critical"}

func (s Severity) MarshalText() ([]byte, error) {
	if s < Normal || s > Critical {
		return nil, fmt.Errorf("不认识的紧张程度 %d", int(s))
	}
	return []byte(severityNames[s]), nil
}

func (s *Severity) UnmarshalText(b []byte) error {
	i := slices.Index(severityNames, string(b))
	if i < 0 {
		*s = Normal
		return nil
	}
	*s = Severity(i)
	return nil
}

// 服务器没给紧张程度时，自己按比例折算的门槛。
const (
	WarnAt     = 0.8
	CriticalAt = 0.95
)

// SeverityOf 按已用比例折算紧张程度。
func SeverityOf(used float64) Severity {
	switch {
	case used >= CriticalAt:
		return Critical
	case used >= WarnAt:
		return Warning
	}
	return Normal
}

// Window 是订阅额度的一个窗口：5 小时、每周、每周里按模型分的……账号的套餐有哪些就有哪些，种类和次序都照服务器给的。
type Window struct {
	// 次数与比例互斥。次数为零仍有读数，Unavailable 表示两者都没有。
	Remaining   *int64 `json:"remaining,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`

	// Kind 是服务器的分类（session、weekly_all、weekly_scoped，以后可能有新的），Group 是它的大类。
	Kind  string `json:"kind"`
	Group string `json:"group"`
	// Scope 是按模型或入口分的窗口的显示名，不分的为空。
	Scope string `json:"scope,omitempty"`
	// LimitID 是额度池标识（如 seven_day、five_hour、codex、codex_bengalfox、gemini、claude_gpt）。
	LimitID string `json:"limitId,omitempty"`
	// WindowMinutes 是窗口时长（分钟，如 5h 为 300、7d 为 10080）；未知时为 0。
	WindowMinutes int `json:"windowMinutes,omitempty"`
	// Step 是上游读数精度步长（百分点）：1% 整数为 1、0.1% 精确读数为 0.1、连续浮点为 0。
	Step float64 `json:"step,omitempty"`
	// Used 是已用比例，通常 0～1，超过上限后偶尔大于 1。
	Used float64 `json:"used"`
	// ResetsAt 是重置时刻，不知道时为零值。
	ResetsAt time.Time `json:"resetsAt,omitzero"`
	Severity Severity  `json:"severity"`
	// Active：服务器挑的「只能显示一个时显示这个」。
	Active bool `json:"active,omitempty"`
	// Label 是窗口的名字（labelOf，源语言）。LabelCode 是它的种类码（docs/i18n.md），
	// 参数只有 scope（就是 Scope），客户端按自己的语言出字（LabelIn）；名字是服务器给的原文（按模型分的窗口的显示名）时为空。
	// 不另带 args：Window 要能用 == 比较（Event 据此判断变没变）。
	Label     string `json:"label"`
	LabelCode string `json:"labelCode,omitempty"`
}

// MarshalJSON 在 RPC 和额度缓存里明确区分零用量与没有比例的窗口。
func (w Window) MarshalJSON() ([]byte, error) {
	type fields Window
	if w.Remaining == nil && !w.Unavailable {
		return json.Marshal(fields(w))
	}
	return json.Marshal(struct {
		fields
		Used *float64 `json:"used"`
	}{fields: fields(w)})
}

// LabelIn 是窗口的名字在语言 lang 里怎么说，取字规则见 `locales.Msg.InOr`。
func (w Window) LabelIn(lang string) string {
	return locales.Msg{Key: w.LabelCode, Args: map[string]any{"scope": w.Scope}}.InOr(lang, w.Label)
}

func labelOf(w Window) (said locales.Msg, raw string) {
	switch {
	case (w.Group == "session" || strings.HasPrefix(w.Kind, "session")) && w.Scope != "":
		return locales.M("quotaSessionScoped", "scope", w.Scope), ""
	case w.Kind == "session" || (w.Group == "session" && w.Scope == ""):
		return locales.M("quotaSession"), ""
	case w.Kind == "weekly_all":
		return locales.M("quotaWeeklyAll"), ""
	case (w.Group == "weekly" || strings.HasPrefix(w.Kind, "weekly")) && w.Scope != "":
		return locales.M("quotaWeeklyScoped", "scope", w.Scope), ""
	case w.Group == "weekly" || strings.HasPrefix(w.Kind, "weekly"):
		return locales.M("quotaWeekly"), ""
	case w.Scope != "":
		return locales.Msg{}, w.Scope
	}
	return locales.Msg{}, w.Kind
}

func (w *Window) setLabel() {
	said, raw := labelOf(*w)
	w.Label, w.LabelCode = raw, said.Key
	if said.Key != "" {
		w.Label = said.String()
	}
}

// ExtraWindow 是额外用量的按日/按周子限额窗口（extra_usage.daily / weekly）。
type ExtraWindow struct {
	UsedMin  *float64  `json:"usedMinor,omitempty"`
	LimitMin *float64  `json:"limitMinor,omitempty"`
	Used     *float64  `json:"used,omitempty"`
	ResetsAt time.Time `json:"resetsAt,omitzero"`
}

// Equal 比较两个额外用量时间窗口是否语义相同。
func (w *ExtraWindow) Equal(other *ExtraWindow) bool {
	if w == nil || other == nil {
		return w == other
	}
	return equalPtr(w.UsedMin, other.UsedMin) &&
		equalPtr(w.LimitMin, other.LimitMin) &&
		equalPtr(w.Used, other.Used) &&
		w.ResetsAt.Equal(other.ResetsAt)
}

// Extra 是额外用量（超出套餐后按量付费或积分余额）。金额按 Currency 的最小单位计（默认 2 位小数，美元是分；若服务端给了
// DecimalPlaces 按其精度，如 credits 为 0 位整数），不知道时为 nil。
type Extra struct {
	Enabled           bool         `json:"enabled"`
	UsedMin           *float64     `json:"usedMinor,omitempty"`
	LimitMin          *float64     `json:"limitMinor,omitempty"`
	BalanceMin        *float64     `json:"balanceMinor,omitempty"`
	Unlimited         bool         `json:"unlimited,omitempty"`
	Currency          string       `json:"currency,omitempty"`
	Used              *float64     `json:"used,omitempty"`
	DecimalPlaces     *int         `json:"decimalPlaces,omitempty"`
	DisabledReason    string       `json:"disabledReason,omitempty"`
	UserDisabled      bool         `json:"userDisabled,omitempty"`
	SpendLimitReached bool         `json:"spendLimitReached,omitempty"`
	Daily             *ExtraWindow `json:"daily,omitempty"`
	Weekly            *ExtraWindow `json:"weekly,omitempty"`
}

// Equal 比较两份额外用量信息是否语义相同。
func (e *Extra) Equal(other *Extra) bool {
	if e == nil || other == nil {
		return e == other
	}
	return e.Enabled == other.Enabled &&
		equalPtr(e.UsedMin, other.UsedMin) &&
		equalPtr(e.LimitMin, other.LimitMin) &&
		equalPtr(e.BalanceMin, other.BalanceMin) &&
		e.Unlimited == other.Unlimited &&
		e.Currency == other.Currency &&
		equalPtr(e.Used, other.Used) &&
		equalPtr(e.DecimalPlaces, other.DecimalPlaces) &&
		e.DisabledReason == other.DisabledReason &&
		e.UserDisabled == other.UserDisabled &&
		e.SpendLimitReached == other.SpendLimitReached &&
		e.Daily.Equal(other.Daily) &&
		e.Weekly.Equal(other.Weekly)
}

func equalPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Snapshot 是一个账号的订阅额度。
type Snapshot struct {
	// AccountKey 是当前账号的匿名标识，供账号列表与额度读数核对归属。
	AccountKey string `json:"accountKey,omitempty"`
	// ResetCredits 是 Codex 返回的可用重置卡数，未提供时为 nil。ResetKey 只对这次读取的账号和额度有效。
	ResetCredits *int     `json:"resetCredits,omitempty"`
	ResetKey     string   `json:"resetKey,omitempty"`
	Windows      []Window `json:"windows"`
	Extra        *Extra   `json:"extra,omitempty"`
	// Subscription 是 Claude Code 报的订阅类型（pro、max…）；Max 与 Ultra 都是 max，分不开。
	Subscription string `json:"subscription,omitempty"`
	// Plan 是套餐的展示名（Pro、Max、Ultra…），由 QuotaStore 取在用登录的资料（见 QuotaStore.login）；没有时省略，界面回落到
	// Subscription。
	Plan string `json:"plan,omitempty"`
	// PlanCode 同 Account.PlanCode。
	PlanCode string `json:"planCode,omitempty"`
	// Unavailable：这种登录方式没有订阅额度（API key、Bedrock、Vertex，或登录缺 profile 权限）。
	Unavailable bool `json:"unavailable,omitempty"`
	// Blocked：请求已经被拒，到了上限，BlockedUntil 解除（不知道时为零值）。
	Blocked      bool      `json:"blocked,omitempty"`
	BlockedUntil time.Time `json:"blockedUntil,omitzero"`
	// UpdatedAt 是收到这份数的时刻。
	UpdatedAt time.Time `json:"updatedAt"`
}

// At 是按 now 看的额度：过了重置时刻的窗口从零算起，过了解除时刻的拒绝不再算数。
func (s Snapshot) At(now time.Time) Snapshot {
	expired := slices.ContainsFunc(s.Windows, func(w Window) bool {
		return !w.ResetsAt.IsZero() && !w.ResetsAt.After(now)
	})
	unblocked := s.Blocked && !s.BlockedUntil.IsZero() && !s.BlockedUntil.After(now)
	if !expired && !unblocked {
		return s
	}
	out := s
	if expired {
		out.Windows = make([]Window, len(s.Windows))
		for i, w := range s.Windows {
			if !w.ResetsAt.IsZero() && !w.ResetsAt.After(now) {
				if w.Remaining != nil {
					w.Remaining = nil
					w.Unavailable = true
				}
				w.Used, w.ResetsAt, w.Severity, w.Active = 0, time.Time{}, Normal, false
			}
			out.Windows[i] = w
		}
	}
	if unblocked {
		out.Blocked, out.BlockedUntil = false, time.Time{}
	}
	return out
}

// usage 是控制请求 get_usage 的应答（control_response 的 response.response，Claude Code 2.1.328 实测）。
type usage struct {
	ResetCredits *int   `json:"reset_credits"`
	LoginStamp   string `json:"login_stamp"`
	Available    *bool  `json:"rate_limits_available"`
	Subscription string `json:"subscription_type"`
	Limits       *struct {
		// Rows 是服务器的额度行；没有时（Claude Code 只拿到了响应头里的数）退回固定的几项。
		Rows           *[]usageRow   `json:"limits"`
		FiveHour       *usageWindow  `json:"five_hour"`
		SevenDay       *usageWindow  `json:"seven_day"`
		SevenDayOpus   *usageWindow  `json:"seven_day_opus"`
		SevenDaySonnet *usageWindow  `json:"seven_day_sonnet"`
		ModelScoped    []usageWindow `json:"model_scoped"`
		Extra          *usageExtra   `json:"extra_usage"`
		Spend          *usageSpend   `json:"spend"`
	} `json:"rate_limits"`
}

type usageExtra struct {
	Enabled           bool              `json:"is_enabled"`
	UsedCredits       *float64          `json:"used_credits"`
	Monthly           *float64          `json:"monthly_limit"`
	BalanceCredits    *float64          `json:"balance_credits"`
	Unlimited         bool              `json:"unlimited"`
	Currency          string            `json:"currency"`
	Utilization       *float64          `json:"utilization"`
	DecimalPlaces     *int              `json:"decimal_places"`
	DisabledReason    string            `json:"disabled_reason"`
	UserDisabled      bool              `json:"user_disabled"`
	SpendLimitReached bool              `json:"spend_limit_reached"`
	Daily             *usageExtraWindow `json:"daily"`
	Weekly            *usageExtraWindow `json:"weekly"`
}

type usageSpendMoney struct {
	AmountMinor *float64 `json:"amount_minor"`
	Currency    string   `json:"currency"`
	Exponent    *int     `json:"exponent"`
}

type usageSpend struct {
	Used           *usageSpendMoney `json:"used"`
	Limit          *usageSpendMoney `json:"limit"`
	Cap            *usageSpendMoney `json:"cap"`
	Balance        *usageSpendMoney `json:"balance"`
	Percent        *float64         `json:"percent"`
	Enabled        bool             `json:"enabled"`
	DisabledReason string           `json:"disabled_reason"`
}

type usageExtraWindow struct {
	UsedCredits *float64 `json:"used_credits"`
	Limit       *float64 `json:"limit"`
	Utilization *float64 `json:"utilization"`
	ResetsAt    string   `json:"resets_at"`
}

type usageRow struct {
	Remaining   *int64 `json:"remaining,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`

	Kind           string   `json:"kind"`
	Group          string   `json:"group"`
	LimitID        string   `json:"limit_id"`
	WindowSeconds  int      `json:"window_seconds"`
	Percent        *float64 `json:"percent"`
	PercentPrecise *float64 `json:"percent_precise"`
	Step           *float64 `json:"step"`
	Severity       string   `json:"severity"`
	ResetsAt       string   `json:"resets_at"`
	Active         bool     `json:"is_active"`
	Scope          *struct {
		Model *struct {
			DisplayName string `json:"display_name"`
		} `json:"model"`
		Surface *struct {
			DisplayName string `json:"display_name"`
		} `json:"surface"`
	} `json:"scope"`
}

type usageWindow struct {
	Utilization        *float64 `json:"utilization"`
	UtilizationPrecise *float64 `json:"utilization_precise"`
	ResetsAt           string   `json:"resets_at"`
	DisplayName        string   `json:"display_name"`
}

// ErrNotUsage 是交来的 JSON 不是 get_usage 的应答。
var ErrNotUsage = errors.New("不是额度的应答")

// ParseUsage 读 get_usage 的应答（control_response 里 response.response 那个对象）。有服务器的额度行时照它显示：
// 有哪些窗口、叫什么、多紧张都是服务器定的；没有时退回 Claude Code 的 /usage 文字版那几项。
func ParseUsage(raw []byte, now time.Time) (Snapshot, error) {
	snap, _, err := ParseStampedUsage(raw, now)
	return snap, err
}

// ParseStampedUsage 同时返回桥接查询时的账号标识，避免换号后把旧额度写入新账号。
func ParseStampedUsage(raw []byte, now time.Time) (Snapshot, string, error) {
	var u usage
	if err := json.Unmarshal(raw, &u); err != nil || u.Available == nil {
		return Snapshot{}, "", ErrNotUsage
	}
	s := Snapshot{ResetCredits: u.ResetCredits, Subscription: u.Subscription, Unavailable: !*u.Available, UpdatedAt: now}
	l := u.Limits
	if l == nil {
		return s, u.LoginStamp, nil
	}
	if l.Rows != nil {
		s.Windows = serverRows(*l.Rows)
	} else {
		s.Windows = fixedWindows(l.FiveHour, l.SevenDay, l.SevenDayOpus, l.SevenDaySonnet, l.ModelScoped)
	}
	label(s.Windows)
	s.Extra = parseExtra(l.Extra, l.Spend)
	return s, u.LoginStamp, nil
}

func parseExtra(e *usageExtra, sp *usageSpend) *Extra {
	if e == nil && sp == nil {
		return nil
	}
	out := &Extra{}
	if e != nil {
		out.Enabled = e.Enabled
		out.UsedMin = e.UsedCredits
		out.LimitMin = e.Monthly
		out.BalanceMin = e.BalanceCredits
		out.Unlimited = e.Unlimited
		out.Currency = e.Currency
		out.DecimalPlaces = e.DecimalPlaces
		out.DisabledReason = e.DisabledReason
		out.UserDisabled = e.UserDisabled
		out.SpendLimitReached = e.SpendLimitReached
		out.Daily = parseExtraWindow(e.Daily)
		out.Weekly = parseExtraWindow(e.Weekly)
		if e.Utilization != nil {
			v := *e.Utilization / 100
			out.Used = &v
		}
	}
	if sp != nil {
		mergeSpendIntoExtra(out, sp)
	}
	return out
}

func mergeSpendIntoExtra(out *Extra, sp *usageSpend) {
	if sp.Enabled {
		out.Enabled = true
	}
	if out.DisabledReason == "" {
		out.DisabledReason = sp.DisabledReason
	}
	if out.UsedMin == nil && sp.Used != nil {
		out.UsedMin = sp.Used.AmountMinor
	}
	if out.LimitMin == nil {
		switch {
		case sp.Limit != nil && sp.Limit.AmountMinor != nil:
			out.LimitMin = sp.Limit.AmountMinor
		case sp.Cap != nil && sp.Cap.AmountMinor != nil:
			out.LimitMin = sp.Cap.AmountMinor
		}
	}
	if out.BalanceMin == nil && sp.Balance != nil {
		out.BalanceMin = sp.Balance.AmountMinor
	}
	for _, m := range []*usageSpendMoney{sp.Balance, sp.Limit, sp.Cap, sp.Used} {
		if m == nil {
			continue
		}
		if out.Currency == "" && m.Currency != "" {
			out.Currency = m.Currency
		}
		if out.DecimalPlaces == nil && m.Exponent != nil {
			out.DecimalPlaces = m.Exponent
		}
	}
	if out.Used == nil && out.LimitMin != nil && *out.LimitMin > 0 {
		switch {
		case sp.Percent != nil:
			v := *sp.Percent / 100
			out.Used = &v
		case out.UsedMin != nil:
			v := *out.UsedMin / *out.LimitMin
			out.Used = &v
		}
	}
}

func parseExtraWindow(w *usageExtraWindow) *ExtraWindow {
	if w == nil {
		return nil
	}
	out := &ExtraWindow{
		UsedMin:  w.UsedCredits,
		LimitMin: w.Limit,
		ResetsAt: parseTime(w.ResetsAt),
	}
	if w.Utilization != nil {
		v := *w.Utilization / 100
		out.Used = &v
	}
	return out
}

func serverRows(rows []usageRow) []Window {
	var out []Window
	for _, r := range rows {
		pct, step := resolveRowPercent(r)
		if pct == nil && r.Remaining == nil && !r.Unavailable {
			continue
		}
		w := Window{
			Kind:          r.Kind,
			Group:         r.Group,
			Step:          step,
			Remaining:     r.Remaining,
			Unavailable:   r.Unavailable,
			ResetsAt:      parseTime(r.ResetsAt),
			Active:        r.Active,
			WindowMinutes: windowMinutesFromRow(r),
		}
		if r.Scope != nil {
			switch {
			case r.Scope.Model != nil:
				w.Scope = r.Scope.Model.DisplayName
			case r.Scope.Surface != nil:
				w.Scope = r.Scope.Surface.DisplayName
			}
		}
		w.LimitID = cmp.Or(strings.TrimSpace(r.LimitID), inferLimitID(w.Kind, w.Group, w.Scope))
		if pct != nil {
			w.Used = *pct / 100
			w.Severity = parseSeverity(r.Severity, w.Used)
		} else if w.Remaining != nil && *w.Remaining == 0 {
			w.Severity = Critical
		}
		out = append(out, w)
	}
	return out
}

func resolveRowPercent(r usageRow) (pct *float64, step float64) {
	if r.PercentPrecise != nil {
		pct = r.PercentPrecise
		step = 0.1
	} else if r.Percent != nil {
		pct = r.Percent
		step = 1
	}
	if r.Step != nil {
		step = *r.Step
	}
	return pct, step
}

func windowMinutesFromRow(r usageRow) int {
	if r.WindowSeconds > 0 {
		return r.WindowSeconds / 60
	}
	return defaultWindowMinutes(r.Kind, r.Group)
}

func defaultWindowMinutes(kind, group string) int {
	switch {
	case group == "session" || strings.HasPrefix(kind, "session"):
		return reading.FiveHourMinutes
	case group == "weekly" || strings.HasPrefix(kind, "weekly"):
		return reading.WeeklyMinutes
	default:
		return 0
	}
}

func inferLimitID(kind, group, scope string) string {
	switch {
	case kind == "weekly_all" && scope == "":
		return reading.Window
	case kind == "session" && scope == "":
		return "five_hour"
	case (group == "weekly" || strings.HasPrefix(kind, "weekly")) && scope != "":
		return "seven_day_" + NormalizeIDToken(scope)
	case (group == "session" || strings.HasPrefix(kind, "session")) && scope != "":
		return "five_hour_" + NormalizeIDToken(scope)
	default:
		return cmp.Or(strings.TrimSpace(kind), strings.TrimSpace(group))
	}
}

// NormalizeIDToken 将模型或额度组名称规范化为小写字母数字与单下划线标识。
func NormalizeIDToken(s string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnderscore = false
		} else if !prevUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	return strings.TrimRight(b.String(), "_")
}

func parseSeverity(raw string, used float64) Severity {
	switch raw {
	case "critical":
		return Critical
	case "warning":
		return Warning
	case "normal":
		return Normal
	default:
		return SeverityOf(used)
	}
}

func fixedWindows(five, seven, opus, sonnet *usageWindow, scoped []usageWindow) []Window {
	var out []Window
	add := func(u *usageWindow, kind, group, scope, limitID string, winMins int) {
		if u == nil {
			return
		}
		var pct *float64
		step := 1.0
		if u.UtilizationPrecise != nil {
			pct = u.UtilizationPrecise
			step = 0.1
		} else if u.Utilization != nil {
			pct = u.Utilization
		}
		if pct == nil {
			return
		}
		used := *pct / 100
		out = append(out, Window{
			Kind:          kind,
			Group:         group,
			Scope:         scope,
			LimitID:       limitID,
			WindowMinutes: winMins,
			Step:          step,
			Used:          used,
			ResetsAt:      parseTime(u.ResetsAt),
			Severity:      SeverityOf(used),
		})
	}
	add(five, "session", "session", "", "five_hour", reading.FiveHourMinutes)
	add(seven, "weekly_all", "weekly", "", reading.Window, reading.WeeklyMinutes)
	add(opus, "weekly_scoped", "weekly", "Opus", "seven_day_opus", reading.WeeklyMinutes)
	add(sonnet, "weekly_scoped", "weekly", "Sonnet", "seven_day_sonnet", reading.WeeklyMinutes)
	for _, m := range scoped {
		if m.DisplayName == "" || slices.ContainsFunc(out, func(w Window) bool { return w.Scope == m.DisplayName }) {
			continue
		}
		add(&m, "weekly_scoped", "weekly", m.DisplayName, "seven_day_"+NormalizeIDToken(m.DisplayName), reading.WeeklyMinutes)
	}
	return out
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// rateLimitInfo 是 stream-json 里 rate_limit_event 的 rate_limit_info：
//   - Claude Code 发出 unifiedWindows（five_hour / seven_day 为 0～1 比例）与顶层 status（rejected 表示请求被拒）；
//   - Codex 等多桶工具发出 limits（与 get_usage 的 rate_limits.limits 同构，可携带多桶及 Scope），外层 status 可为空。
type rateLimitInfo struct {
	Status         string   `json:"status"`
	ResetsAt       *float64 `json:"resetsAt"`
	UsingOverage   bool     `json:"isUsingOverage"`
	Plan           string   `json:"plan_name"`
	UnifiedWindows *struct {
		FiveHour *eventWindow `json:"five_hour"`
		SevenDay *eventWindow `json:"seven_day"`
	} `json:"unifiedWindows"`
	Limits []usageRow  `json:"limits"`
	Extra  *usageExtra `json:"extra_usage"`
}

type eventWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *float64 `json:"resetsAt"`
	Status      string   `json:"status"`
}

// ApplyEvent 把一条 rate_limit_event 的 rate_limit_info 并进 prev（nil 是还没有数）：只更新事件里带的窗口，别的
// （其他桶、按模型分的窗口、额外用量）照旧。没有变化时 changed 为 false。
func ApplyEvent(prev *Snapshot, info []byte, now time.Time) (next Snapshot, changed bool, err error) {
	var ev rateLimitInfo
	if err := json.Unmarshal(info, &ev); err != nil {
		return Snapshot{}, false, ErrNotUsage
	}
	base := Snapshot{UpdatedAt: now}
	if prev != nil {
		base = *prev
	}
	windows := base.Windows
	cloned := false
	hasWindow := false
	if u := ev.UnifiedWindows; u != nil {
		for _, it := range []struct {
			w           *eventWindow
			kind, group string
			limitID     string
			winMins     int
		}{
			{u.FiveHour, "session", "session", "five_hour", reading.FiveHourMinutes},
			{u.SevenDay, "weekly_all", "weekly", reading.Window, reading.WeeklyMinutes},
		} {
			if w, ok := eventToWindow(it.w, it.kind, it.group, it.limitID, it.winMins); ok {
				hasWindow = true
				windows, cloned = mergeWindow(windows, w, cloned)
			}
		}
	}
	if len(ev.Limits) > 0 {
		for _, w := range serverRows(ev.Limits) {
			w.setLabel()
			hasWindow = true
			windows, cloned = mergeWindow(windows, w, cloned)
		}
	}
	extraChanged := false
	nextExtra := base.Extra
	if ev.Extra != nil {
		parsedExtra := carryBalance(parseExtra(ev.Extra, nil), base.Extra)
		if !base.Extra.Equal(parsedExtra) {
			nextExtra = parsedExtra
			extraChanged = true
		}
	}
	hasExtra := ev.Extra != nil && ev.Extra.Enabled
	clearedUnavailable := (hasWindow || hasExtra) && base.Unavailable
	if !cloned && !extraChanged && !clearedUnavailable && ev.Status == "" {
		return base, false, nil
	}
	base.Windows = windows
	base.Extra = nextExtra
	if clearedUnavailable {
		base.Unavailable = false
	}
	if base.Plan == "" && ev.Plan != "" {
		base.Plan = ev.Plan
	}
	if ev.Status != "" {
		base.Blocked = ev.Status == "rejected" && !ev.UsingOverage
		base.BlockedUntil = time.Time{}
		if base.Blocked {
			base.BlockedUntil = seconds(ev.ResetsAt)
		}
	}
	base.UpdatedAt = now
	return base, true, nil
}

func eventToWindow(w *eventWindow, kind, group, limitID string, winMins int) (Window, bool) {
	if w == nil || w.Utilization == nil {
		return Window{}, false
	}
	used := *w.Utilization
	sev := SeverityOf(used)
	switch w.Status {
	case "rejected":
		sev = Critical
	case "allowed_warning":
		sev = max(sev, Warning)
	}
	nw := Window{
		Kind:          kind,
		Group:         group,
		LimitID:       limitID,
		WindowMinutes: winMins,
		Step:          1,
		Used:          used,
		ResetsAt:      seconds(w.ResetsAt),
		Severity:      sev,
	}
	nw.setLabel()
	return nw, true
}

// ParseQuotaPayload 统一解析 get_usage 应答、rate_limit_event 整行或裸 rate_limit_info JSON 为 Snapshot。
// 非额度 JSON（如普通消息、null、数组或空对象）返回 ErrNotUsage。
func ParseQuotaPayload(raw []byte, now time.Time) (Snapshot, error) {
	obj, ok := parseJSONObject(raw)
	if !ok {
		return Snapshot{}, ErrNotUsage
	}
	if infoRaw, has := obj["rate_limit_info"]; has {
		inner, ok := parseJSONObject(infoRaw)
		if !ok {
			return Snapshot{}, ErrNotUsage
		}
		raw, obj = infoRaw, inner
	}
	if avail, has := obj["rate_limits_available"]; has && !isJSONNull(avail) {
		return ParseUsage(raw, now)
	}
	if !isQuotaEventObject(obj) {
		return Snapshot{}, ErrNotUsage
	}
	snap, _, err := ApplyEvent(nil, raw, now)
	return snap, err
}

func parseJSONObject(raw []byte) (map[string]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(trimmed, &obj) != nil || obj == nil {
		return nil, false
	}
	return obj, true
}

func isJSONNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func isQuotaEventObject(obj map[string]json.RawMessage) bool {
	if uw, has := obj["unifiedWindows"]; has && !isJSONNull(uw) {
		_, ok := parseJSONObject(uw)
		return ok
	}
	if limits, has := obj["limits"]; has && !isJSONNull(limits) {
		trimmed := bytes.TrimSpace(limits)
		return len(trimmed) > 0 && trimmed[0] == '['
	}
	if extra, has := obj["extra_usage"]; has && !isJSONNull(extra) {
		_, ok := parseJSONObject(extra)
		return ok
	}
	if status, has := obj["status"]; has && !isJSONNull(status) {
		var s string
		if json.Unmarshal(status, &s) != nil {
			return false
		}
		switch s {
		case "allowed", "allowed_warning", "rejected":
			return true
		}
	}
	return false
}

// SnapshotReadingEntries 将快照中的有效额度窗口转换为结构化 reading.Entry 列表。
func SnapshotReadingEntries(tool, acctName, acctID string, snap Snapshot) []reading.Entry {
	if len(snap.Windows) == 0 {
		return nil
	}
	out := make([]reading.Entry, 0, len(snap.Windows))
	for _, w := range snap.Windows {
		if w.Remaining != nil || w.Unavailable || w.ResetsAt.IsZero() || math.IsNaN(w.Used) || math.IsInf(w.Used, 0) {
			continue
		}
		limitID := cmp.Or(strings.TrimSpace(w.LimitID), inferLimitID(w.Kind, w.Group, w.Scope))
		if limitID == "" {
			continue
		}
		winMins := w.WindowMinutes
		if winMins <= 0 {
			winMins = defaultWindowMinutes(w.Kind, w.Group)
		}
		out = append(out, reading.Entry{
			Tool:          tool,
			Account:       acctName,
			AccountID:     acctID,
			LimitID:       limitID,
			WindowMinutes: winMins,
			Used:          reading.CleanPercent(w.Used * 100),
			ResetsAt:      w.ResetsAt.Unix(),
			Step:          w.Step,
		})
	}
	return out
}

// mergeWindow 用 w 换掉 windows 里同 Kind 且同 Scope 的窗口，保留它的 Active；还没有就加上（默认 5 小时窗口放最前，
// 已有活跃窗口时不让新窗口抢占 Active）。cloned 表示 windows 已是独立拷贝，无需再克隆；窗口与已有值语义相同时不克隆。
func mergeWindow(windows []Window, w Window, cloned bool) ([]Window, bool) {
	if i := slices.IndexFunc(windows, func(o Window) bool { return o.Kind == w.Kind && o.Scope == w.Scope }); i >= 0 {
		w.Active = windows[i].Active
		if windows[i].Equal(w) {
			return windows, cloned
		}
		if !cloned {
			windows = slices.Clone(windows)
		}
		windows[i] = w
		return windows, true
	}
	if w.Active && slices.ContainsFunc(windows, func(o Window) bool { return o.Active }) {
		w.Active = false
	}
	if !cloned {
		windows = slices.Clone(windows)
	}
	if w.Kind == "session" && w.Scope == "" {
		return append([]Window{w}, windows...), true
	}
	return append(windows, w), true
}

// Equal 比较两个额度窗口的全部导出字段是否语义相同。
func (w Window) Equal(other Window) bool {
	return w.Kind == other.Kind && w.Group == other.Group && w.Scope == other.Scope &&
		w.LimitID == other.LimitID && w.WindowMinutes == other.WindowMinutes && w.Step == other.Step &&
		equalPtr(w.Remaining, other.Remaining) && w.Unavailable == other.Unavailable &&
		w.Used == other.Used && w.ResetsAt.Equal(other.ResetsAt) && w.Severity == other.Severity &&
		w.Active == other.Active && w.Label == other.Label && w.LabelCode == other.LabelCode
}

func seconds(v *float64) time.Time {
	if v == nil || *v <= 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return time.Time{}
	}
	return time.UnixMilli(int64(*v * 1000)).UTC()
}

func label(windows []Window) {
	for i := range windows {
		windows[i].setLabel()
	}
}

func carryBalance(next, prev *Extra) *Extra {
	if prev == nil {
		return next
	}
	if next == nil {
		if IsCredits(prev.Currency) {
			return prev
		}
		return nil
	}
	if next.BalanceMin != nil || prev.BalanceMin == nil || IsCredits(prev.Currency) != IsCredits(next.Currency) {
		return next
	}
	out := *next
	out.BalanceMin = prev.BalanceMin
	if out.DecimalPlaces == nil {
		out.DecimalPlaces = prev.DecimalPlaces
	}
	return &out
}

func hasQuotaData(s Snapshot) bool {
	return len(s.Windows) > 0 || (s.Extra != nil && s.Extra.Enabled)
}

// MergeUsage 将新解析的额度快照 parsed 与旧快照 prev 合并，沿用被拒状态并按 now 归零过期窗口：
//   - 新应答没有窗口而旧快照有时，窗口留着旧的、fresh 为 false（新应答带的 Extra 照样换上）；
//   - 新应答既无窗口也无启用的 Extra 而旧快照有额度时，整份保留旧的；
//   - 余额按 carryBalance 沿用：新应答未带 Extra 时只沿用旧的积分余额（积分查询偶发失败），金额型 Extra 跟着每次应答走，
//     但应答里没有的预付余额留着旧的。
func MergeUsage(prev *Snapshot, parsed Snapshot, now time.Time) (Snapshot, bool) {
	if prev != nil {
		if !parsed.Unavailable {
			if len(parsed.Windows) == 0 && len(prev.Windows) > 0 {
				kept := *prev
				if parsed.Extra != nil {
					kept.Extra = carryBalance(parsed.Extra, prev.Extra)
				}
				return kept, false
			}
			if !hasQuotaData(parsed) && hasQuotaData(*prev) {
				return *prev, false
			}
			parsed.Extra = carryBalance(parsed.Extra, prev.Extra)
		}
		parsed.Blocked, parsed.BlockedUntil = prev.Blocked, prev.BlockedUntil
	}
	return parsed.At(now), true
}

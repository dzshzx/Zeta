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

	"github.com/dzshzx/Zeta/helper/bridgeproto"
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

func (s Severity) String() string {
	if s < Normal || s > Critical {
		return severityNames[Normal]
	}
	return severityNames[s]
}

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

// ClampPercent 将百分比钳位到 [0, 100]（NaN 归零），保留原始浮点精度不做小数位截断。
func ClampPercent(p float64) float64 {
	if math.IsNaN(p) || p <= 0 {
		return 0
	}
	if p >= 100 {
		return 100
	}
	return p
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

// NewPercentWindow 构造一条百分比型额度窗口，钳位百分比到 [0, 100]、补全默认元数据并生成展示标签。
func NewPercentWindow(kind, group, scope, limitID string, windowMinutes int, step, percent float64, resetsAt time.Time) Window {
	used := ClampPercent(percent) / 100
	w := Window{
		Kind:          kind,
		Group:         group,
		Scope:         scope,
		LimitID:       limitID,
		WindowMinutes: windowMinutes,
		Step:          step,
		Used:          used,
		ResetsAt:      resetsAt,
		Severity:      SeverityOf(used),
	}
	return NormalizeWindow(w)
}

// NormalizeWindow 规整单个额度窗口的时区、默认 LimitID/WindowMinutes、紧张程度与标签。
func NormalizeWindow(w Window) Window {
	if !w.ResetsAt.IsZero() {
		w.ResetsAt = w.ResetsAt.UTC()
	}
	w.LimitID = cmp.Or(strings.TrimSpace(w.LimitID), inferLimitID(w.Kind, w.Group, w.Scope))
	if w.WindowMinutes <= 0 {
		w.WindowMinutes = defaultWindowMinutes(w.Kind, w.Group)
	}
	if w.Remaining == nil && !w.Unavailable {
		if sev := SeverityOf(w.Used); sev > w.Severity {
			w.Severity = sev
		}
	} else {
		w.Used = 0
		w.Step = 0
		if w.Remaining != nil && *w.Remaining == 0 {
			w.Severity = Critical
		}
	}
	w.setLabel()
	return w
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

// Equal 比较两个额度窗口的全部导出字段是否语义相同。
func (w Window) Equal(other Window) bool {
	return w.Kind == other.Kind && w.Group == other.Group && w.Scope == other.Scope &&
		w.LimitID == other.LimitID && w.WindowMinutes == other.WindowMinutes && w.Step == other.Step &&
		equalPtr(w.Remaining, other.Remaining) && w.Unavailable == other.Unavailable &&
		w.Used == other.Used && w.ResetsAt.Equal(other.ResetsAt) && w.Severity == other.Severity &&
		w.Active == other.Active && w.Label == other.Label && w.LabelCode == other.LabelCode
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

// CurrencyCredits 是积分余额型额外额度的币种名。
const CurrencyCredits = "credits"

// IsCredits 判断币种是否为积分（忽略大小写与首尾空白）。
func IsCredits(currency string) bool {
	return strings.EqualFold(strings.TrimSpace(currency), CurrencyCredits)
}

// NewCreditsExtra 构造积分余额型 Extra；balance 为 NaN、Inf 或负数时返回 nil。
func NewCreditsExtra(balance float64) *Extra {
	if math.IsNaN(balance) || math.IsInf(balance, 0) || balance < 0 {
		return nil
	}
	rounded := math.Round(balance)
	if rounded == 0 {
		rounded = 0
	}
	dp := 0
	return &Extra{
		Enabled:       true,
		BalanceMin:    &rounded,
		Currency:      CurrencyCredits,
		DecimalPlaces: &dp,
	}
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

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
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
	// Subscription 是订阅类型（pro、max…）；Max 与 Ultra 都是 max，分不开。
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

// NormalizeSnapshot 规整快照内各窗口的元数据与标签，避免原地修改调用方传入的切片或 Extra 指针。
func NormalizeSnapshot(s *Snapshot) {
	if s == nil {
		return
	}
	if len(s.Windows) > 0 {
		wins := make([]Window, len(s.Windows))
		for i, w := range s.Windows {
			wins[i] = NormalizeWindow(w)
		}
		s.Windows = wins
	}
	if s.Extra != nil {
		cp := *s.Extra
		s.Extra = &cp
	}
	if !s.BlockedUntil.IsZero() {
		s.BlockedUntil = s.BlockedUntil.UTC()
	}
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

// RateLimitUpdate 是强类型的实时额度/限流增量更新，供 ApplyRateLimit 并入已有 Snapshot。
// 只更新携带的窗口、额外额度、套餐名或被拒状态；未携带字段（含其他额度桶与既有 Blocked 标记）保持不变。
type RateLimitUpdate struct {
	Windows      []Window  `json:"windows,omitempty"`
	Extra        *Extra    `json:"extra,omitempty"`
	Plan         string    `json:"plan,omitempty"`
	Blocked      *bool     `json:"blocked,omitempty"`
	BlockedUntil time.Time `json:"blockedUntil,omitzero"`
}

// IsEmpty 报告本次增量更新是否不含任何有效字段。
func (u RateLimitUpdate) IsEmpty() bool {
	return len(u.Windows) == 0 && u.Extra == nil && u.Plan == "" && u.Blocked == nil
}

// ApplyRateLimit 将强类型增量更新 u 并入 prev（nil 表示尚无快照）：
// 只更新 u 携带的窗口与额外额度，保留其他桶与按模型分窗口；无实质变化时 changed 为 false。
func ApplyRateLimit(prev *Snapshot, u RateLimitUpdate, now time.Time) (next Snapshot, changed bool) {
	base := Snapshot{UpdatedAt: now}
	if prev != nil {
		base = *prev
	}
	windows := base.Windows
	cloned := false
	hasWindow := false
	for _, w := range u.Windows {
		w = NormalizeWindow(w)
		hasWindow = true
		windows, cloned = mergeWindow(windows, w, cloned)
	}
	extraChanged := false
	nextExtra := base.Extra
	if u.Extra != nil {
		mergedExtra := carryBalance(u.Extra, base.Extra)
		if !base.Extra.Equal(mergedExtra) {
			nextExtra = mergedExtra
			extraChanged = true
		}
	}
	hasExtra := u.Extra != nil && u.Extra.Enabled
	clearedUnavailable := (hasWindow || hasExtra) && base.Unavailable

	blockedChanged := false
	nextBlocked := base.Blocked
	nextBlockedUntil := base.BlockedUntil
	if u.Blocked != nil {
		nextBlocked = *u.Blocked
		nextBlockedUntil = time.Time{}
		if nextBlocked && !u.BlockedUntil.IsZero() {
			nextBlockedUntil = u.BlockedUntil.UTC()
		}
		blockedChanged = nextBlocked != base.Blocked || !nextBlockedUntil.Equal(base.BlockedUntil)
	}

	planChanged := base.Plan == "" && u.Plan != ""
	if !cloned && !extraChanged && !clearedUnavailable && !blockedChanged && !planChanged {
		return base, false
	}
	base.Windows = windows
	base.Extra = nextExtra
	if clearedUnavailable {
		base.Unavailable = false
	}
	if planChanged {
		base.Plan = u.Plan
	}
	if u.Blocked != nil {
		base.Blocked = nextBlocked
		base.BlockedUntil = nextBlockedUntil
	}
	base.UpdatedAt = now
	return base, true
}

// RateLimitBodyFromUpdate 将强类型增量更新转换为 bridgeproto v3 的 RateLimitBody。
func RateLimitBodyFromUpdate(u RateLimitUpdate) bridgeproto.RateLimitBody {
	body := bridgeproto.RateLimitBody{
		Plan:         u.Plan,
		Blocked:      clonePtr(u.Blocked),
		BlockedUntil: u.BlockedUntil,
	}
	if len(u.Windows) > 0 {
		body.Windows = make([]bridgeproto.RateLimitWindow, len(u.Windows))
		for i, w := range u.Windows {
			body.Windows[i] = bridgeproto.RateLimitWindow{
				Remaining:     clonePtr(w.Remaining),
				Unavailable:   w.Unavailable,
				Kind:          w.Kind,
				Group:         w.Group,
				Scope:         w.Scope,
				LimitID:       w.LimitID,
				WindowMinutes: w.WindowMinutes,
				Step:          w.Step,
				Used:          w.Used,
				ResetsAt:      w.ResetsAt,
				Severity:      w.Severity.String(),
				Active:        w.Active,
			}
		}
	}
	if u.Extra != nil {
		body.Extra = extraToBus(u.Extra)
	}
	return body
}

// RateLimitUpdateFromBody 将 bridgeproto v3 的 RateLimitBody 还原为强类型 RateLimitUpdate。
func RateLimitUpdateFromBody(b bridgeproto.RateLimitBody) RateLimitUpdate {
	u := RateLimitUpdate{
		Plan:         b.Plan,
		Blocked:      clonePtr(b.Blocked),
		BlockedUntil: b.BlockedUntil,
	}
	if len(b.Windows) > 0 {
		u.Windows = make([]Window, len(b.Windows))
		for i, rw := range b.Windows {
			var sev Severity
			if rw.Severity != "" {
				_ = sev.UnmarshalText([]byte(rw.Severity))
			}
			u.Windows[i] = NormalizeWindow(Window{
				Remaining:     clonePtr(rw.Remaining),
				Unavailable:   rw.Unavailable,
				Kind:          rw.Kind,
				Group:         rw.Group,
				Scope:         rw.Scope,
				LimitID:       rw.LimitID,
				WindowMinutes: rw.WindowMinutes,
				Step:          rw.Step,
				Used:          rw.Used,
				ResetsAt:      rw.ResetsAt,
				Severity:      sev,
				Active:        rw.Active,
			})
		}
	}
	if b.Extra != nil {
		u.Extra = extraFromBus(b.Extra)
	}
	return u
}

func extraToBus(e *Extra) *bridgeproto.RateLimitExtra {
	return &bridgeproto.RateLimitExtra{
		Enabled:       e.Enabled,
		UsedMinor:     clonePtr(e.UsedMin),
		LimitMinor:    clonePtr(e.LimitMin),
		BalanceMinor:  clonePtr(e.BalanceMin),
		Unlimited:     e.Unlimited,
		Currency:      e.Currency,
		Used:          clonePtr(e.Used),
		DecimalPlaces: clonePtr(e.DecimalPlaces),
	}
}

func extraFromBus(e *bridgeproto.RateLimitExtra) *Extra {
	return &Extra{
		Enabled:       e.Enabled,
		UsedMin:       clonePtr(e.UsedMinor),
		LimitMin:      clonePtr(e.LimitMinor),
		BalanceMin:    clonePtr(e.BalanceMinor),
		Unlimited:     e.Unlimited,
		Currency:      e.Currency,
		Used:          clonePtr(e.Used),
		DecimalPlaces: clonePtr(e.DecimalPlaces),
	}
}

// ErrNotUsage 是交来的 JSON 不是认得的额度结构。
var ErrNotUsage = errors.New("不是额度的应答")

var snapshotKeys = []string{
	"windows", "extra", "subscription", "plan", "planCode",
	"unavailable", "blocked", "blockedUntil", "accountKey", "resetCredits", "updatedAt",
}

// UnmarshalSnapshot 解析经总线或核心 RPC 传输的强类型 Snapshot JSON；非额度对象返回 ErrNotUsage。
func UnmarshalSnapshot(raw []byte) (Snapshot, error) {
	obj, ok := parseJSONObject(raw)
	if !ok || !hasAnyKey(obj, snapshotKeys) {
		return Snapshot{}, ErrNotUsage
	}
	var s Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return Snapshot{}, ErrNotUsage
	}
	s.ResetKey = ""
	NormalizeSnapshot(&s)
	return s, nil
}

// UnmarshalRateLimitUpdate 解析经核心 RPC（quota.event）提交的强类型 RateLimitUpdate JSON。
func UnmarshalRateLimitUpdate(raw []byte) (RateLimitUpdate, error) {
	if _, ok := parseJSONObject(raw); !ok {
		return RateLimitUpdate{}, ErrNotUsage
	}
	var u RateLimitUpdate
	if err := json.Unmarshal(raw, &u); err != nil {
		return RateLimitUpdate{}, ErrNotUsage
	}
	return u, nil
}

func hasAnyKey(obj map[string]json.RawMessage, keys []string) bool {
	for _, k := range keys {
		if _, ok := obj[k]; ok {
			return true
		}
	}
	return false
}

// ParseQuotaPayload 供 `zeta-helper usage record`（helper/usagestats/record.go）从 stdin 读取外部额度 JSON。
// 优先识别强类型 Snapshot，并对历史 CLI stdin 格式（rate_limits / unifiedWindows）做最小兼容；
// 非额度 JSON 返回 ErrNotUsage。内部额度链路不经此函数。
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
	if hasAnyKey(obj, snapshotKeys) {
		if snap, err := UnmarshalSnapshot(raw); err == nil {
			if snap.UpdatedAt.IsZero() {
				snap.UpdatedAt = now
			}
			return snap, nil
		}
	}
	if avail, has := obj["rate_limits_available"]; has && !isJSONNull(avail) {
		var in struct {
			Available    *bool  `json:"rate_limits_available"`
			Subscription string `json:"subscription_type"`
			Limits       *struct {
				FiveHour *cliWindow `json:"five_hour"`
				SevenDay *cliWindow `json:"seven_day"`
			} `json:"rate_limits"`
		}
		if json.Unmarshal(raw, &in) != nil || in.Available == nil {
			return Snapshot{}, ErrNotUsage
		}
		s := Snapshot{Subscription: in.Subscription, Unavailable: !*in.Available, UpdatedAt: now}
		if l := in.Limits; l != nil {
			appendCLIWindow(&s.Windows, l.FiveHour, "session", "session", "five_hour", reading.FiveHourMinutes)
			appendCLIWindow(&s.Windows, l.SevenDay, "weekly_all", "weekly", reading.Window, reading.WeeklyMinutes)
		}
		return s, nil
	}
	if !isCLIEventObject(obj) {
		return Snapshot{}, ErrNotUsage
	}
	var ev struct {
		Status         string   `json:"status"`
		ResetsAt       *float64 `json:"resetsAt"`
		UsingOverage   bool     `json:"isUsingOverage"`
		UnifiedWindows *struct {
			FiveHour *cliEventWindow `json:"five_hour"`
			SevenDay *cliEventWindow `json:"seven_day"`
		} `json:"unifiedWindows"`
	}
	if json.Unmarshal(raw, &ev) != nil {
		return Snapshot{}, ErrNotUsage
	}
	var u RateLimitUpdate
	if uw := ev.UnifiedWindows; uw != nil {
		appendCLIEventWindow(&u.Windows, uw.FiveHour, "session", "session", "five_hour", reading.FiveHourMinutes)
		appendCLIEventWindow(&u.Windows, uw.SevenDay, "weekly_all", "weekly", reading.Window, reading.WeeklyMinutes)
	}
	if ev.Status != "" {
		blocked := ev.Status == "rejected" && !ev.UsingOverage
		u.Blocked = &blocked
		if blocked {
			u.BlockedUntil = unixSeconds(ev.ResetsAt)
		}
	}
	snap, _ := ApplyRateLimit(nil, u, now)
	return snap, nil
}

type cliWindow struct {
	Utilization        *float64 `json:"utilization"`
	UtilizationPrecise *float64 `json:"utilization_precise"`
	ResetsAt           string   `json:"resets_at"`
}

type cliEventWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *float64 `json:"resetsAt"`
	Status      string   `json:"status"`
}

func appendCLIWindow(dst *[]Window, w *cliWindow, kind, group, id string, winMins int) {
	if w == nil {
		return
	}
	pct, step := w.Utilization, 1.0
	if w.UtilizationPrecise != nil {
		pct, step = w.UtilizationPrecise, 0.1
	}
	if pct != nil {
		*dst = append(*dst, NewPercentWindow(kind, group, "", id, winMins, step, *pct, parseRFC3339(w.ResetsAt)))
	}
}

func appendCLIEventWindow(dst *[]Window, w *cliEventWindow, kind, group, id string, winMins int) {
	if w == nil || w.Utilization == nil {
		return
	}
	nw := NewPercentWindow(kind, group, "", id, winMins, 1, *w.Utilization*100, unixSeconds(w.ResetsAt))
	switch w.Status {
	case "rejected":
		nw.Severity = Critical
	case "allowed_warning":
		nw.Severity = max(nw.Severity, Warning)
	}
	*dst = append(*dst, nw)
}

func isCLIEventObject(obj map[string]json.RawMessage) bool {
	if uw, has := obj["unifiedWindows"]; has && !isJSONNull(uw) {
		_, ok := parseJSONObject(uw)
		return ok
	}
	if status, has := obj["status"]; has && !isJSONNull(status) {
		var s string
		return json.Unmarshal(status, &s) == nil && (s == "allowed" || s == "allowed_warning" || s == "rejected")
	}
	return false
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

func parseRFC3339(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func unixSeconds(v *float64) time.Time {
	if v == nil || *v <= 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return time.Time{}
	}
	return time.UnixMilli(int64(*v * 1000)).UTC()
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
	if !next.Enabled || next.BalanceMin != nil || prev.BalanceMin == nil || IsCredits(prev.Currency) != IsCredits(next.Currency) {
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

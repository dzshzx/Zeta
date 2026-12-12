package accounts

import (
	"encoding/json"
	"math"
	"strings"
)

// UsageRow 是各工具构造 get_usage 兼容载荷与多桶 rate_limit_event 时共用的单条额度窗口行，
// JSON 结构与 ParseUsage / ApplyEvent 读取的 rate_limits.limits 对齐。
type UsageRow struct {
	Remaining   *int64 `json:"remaining,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`

	Kind          string         `json:"kind"`
	Group         string         `json:"group"`
	LimitID       string         `json:"limit_id,omitempty"`
	WindowSeconds int            `json:"window_seconds,omitempty"`
	Percent       *float64       `json:"percent"`
	Step          *float64       `json:"step,omitempty"`
	ResetsAt      string         `json:"resets_at"`
	Active        bool           `json:"is_active,omitempty"`
	Scope         *UsageRowScope `json:"scope,omitempty"`
}

// UsageRowScope 是额度行的模型范围。
type UsageRowScope struct {
	Model *UsageRowScopeName `json:"model,omitempty"`
}

// UsageRowScopeName 是额度行模型范围的展示名。
type UsageRowScopeName struct {
	DisplayName string `json:"display_name"`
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

// NewUsageRow 构造一条兼容 ParseUsage 的额度行，将百分比钳位到 [0, 100] 并保留完整浮点精度。
func NewUsageRow(kind, group, scope string, windowSeconds int, percent float64, resetsAt string) UsageRow {
	row := UsageRow{
		Kind:          kind,
		Group:         group,
		WindowSeconds: windowSeconds,
		Percent:       new(ClampPercent(percent)),
		ResetsAt:      resetsAt,
	}
	if scope != "" {
		row.Scope = &UsageRowScope{Model: &UsageRowScopeName{DisplayName: scope}}
	}
	return row
}

// WithMeta 为额度行补充额度池标识 LimitID 与显式读数精度步长 Step（连续浮点为 0）。
func (r UsageRow) WithMeta(limitID string, step float64) UsageRow {
	r.LimitID = limitID
	r.Step = &step
	return r
}

// ScopeName 返回额度行的模型范围名，未分范围时为空。
func (r UsageRow) ScopeName() string {
	if r.Scope == nil || r.Scope.Model == nil {
		return ""
	}
	return r.Scope.Model.DisplayName
}

// UsageExtra 是构造 get_usage 兼容载荷或多桶 rate_limit_event 时附带的额外用量/积分余额。
type UsageExtra struct {
	Enabled        bool     `json:"is_enabled"`
	UsedCredits    *float64 `json:"used_credits,omitempty"`
	MonthlyLimit   *float64 `json:"monthly_limit,omitempty"`
	BalanceCredits *float64 `json:"balance_credits,omitempty"`
	Unlimited      bool     `json:"unlimited,omitempty"`
	Currency       string   `json:"currency,omitempty"`
	Utilization    *float64 `json:"utilization,omitempty"`
	DecimalPlaces  *int     `json:"decimal_places,omitempty"`
}

// CurrencyCredits 是积分余额型额外额度的币种名。
const CurrencyCredits = "credits"

// IsCredits 判断币种是否为积分（忽略大小写与首尾空白）。
func IsCredits(currency string) bool {
	return strings.EqualFold(strings.TrimSpace(currency), CurrencyCredits)
}

// NewCreditsExtra 构造积分余额型 UsageExtra；balance 为 NaN、Inf 或负数时返回 nil。
func NewCreditsExtra(balance float64) *UsageExtra {
	if math.IsNaN(balance) || math.IsInf(balance, 0) || balance < 0 {
		return nil
	}
	rounded := math.Round(balance)
	if rounded == 0 {
		rounded = 0 // 归一化 -0.0
	}
	dp := 0
	return &UsageExtra{
		Enabled:        true,
		BalanceCredits: &rounded,
		Currency:       CurrencyCredits,
		DecimalPlaces:  &dp,
	}
}

// MarshalUsagePayload 将额度行列表与可选额外用量序列化为 ParseUsage 兼容的 get_usage 应答 JSON。
func MarshalUsagePayload(subscriptionType, planName string, rows []UsageRow, extra *UsageExtra) (json.RawMessage, error) {
	return MarshalUsageForAccount(subscriptionType, planName, rows, extra, "")
}

// MarshalUsageForAccount 给经过桥接和中枢转交的额度附上查询时的账号标识，供写缓存时核对。
func MarshalUsageForAccount(subscriptionType, planName string, rows []UsageRow, extra *UsageExtra, stamp string) (json.RawMessage, error) {
	return MarshalQuota(subscriptionType, planName, rows, extra, stamp, nil)
}

// MarshalQuota 生成按账号归属的额度应答。重置卡与额外积分是两种独立的余额。
func MarshalQuota(subscriptionType, planName string, rows []UsageRow, extra *UsageExtra, stamp string, resetCredits *int) (json.RawMessage, error) {
	if rows == nil {
		rows = []UsageRow{}
	}
	limits := map[string]any{"limits": rows}
	if extra != nil {
		limits["extra_usage"] = extra
	}
	payload := map[string]any{
		"rate_limits_available": true,
		"subscription_type":     subscriptionType,
		"rate_limits":           limits,
	}
	if resetCredits != nil {
		payload["reset_credits"] = *resetCredits
	}
	if stamp != "" {
		payload["login_stamp"] = stamp
	}
	if planName != "" {
		payload["plan_name"] = planName
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

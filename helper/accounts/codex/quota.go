package codex

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	usageQueryTimeout = 20 * time.Second
	defaultBucketID   = "codex"
)

// AppServerSnapshot 是经 `codex app-server` 只读查询 account/read 与 account/rateLimits/read 的结构化结果。
type AppServerSnapshot struct {
	AccountID    string
	AccountType  string
	Email        string
	PlanType     string
	Primary      *RateLimitWindow
	Secondary    *RateLimitWindow
	ResetCredits *int
	Credits      *CreditsSnapshot
	Buckets      []RateLimitBucket
}

// CreditsSnapshot 对应 app-server `account/rateLimits/read` 中的额外积分余额快照。
type CreditsSnapshot struct {
	HasCredits bool `json:"hasCredits"`
	Unlimited  bool `json:"unlimited"`
	Balance    any  `json:"balance,omitempty"`
}

// RateLimitBucket 对应 app-server 中的单个额度桶（默认桶 codex 或独立模型桶如 codex_bengalfox）。
type RateLimitBucket struct {
	LimitID   string           `json:"limitId,omitempty"`
	LimitName string           `json:"limitName,omitempty"`
	Primary   *RateLimitWindow `json:"primary,omitempty"`
	Secondary *RateLimitWindow `json:"secondary,omitempty"`
	Credits   *CreditsSnapshot `json:"credits,omitempty"`
	PlanType  string           `json:"planType,omitempty"`
}

// RateLimitWindow 对应 app-server `account/rateLimits/read` 中的 primary / secondary 限额窗口。
type RateLimitWindow struct {
	UsedPercent        float64 `json:"usedPercent"`
	ResetsAt           any     `json:"resetsAt,omitempty"`
	WindowDurationMins int     `json:"windowDurationMins,omitempty"`
}

// AppServerQueryFunc 执行一次隔离的 `codex app-server` 只读查询；单元测试可替换。
var AppServerQueryFunc = queryCodexAppServer

var errCodexLoginEnded = errors.New("codex login ended")

// IsAuthError 判断 Codex 返回的错误是否为明确的认证过期或失效（网络超时、5xx 或路由发现异常返回 false）。
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{
		"401 unauthorized",
		`"status": 401`,
		`"status":401`,
		"token_expired",
		"refresh_token_expired",
		"refresh_token_reused",
		"refresh_token_invalidated",
		"invalid_grant",
		"authentication token has expired",
		"access token could not be refreshed",
		"authentication required",
		"please log out and sign in again",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// QueryUsage 通过隔离的 `codex app-server` 查询账号与限额（account/read + account/rateLimits/read），
// 直接返回强类型 accounts.Snapshot；未登录、使用 API Key 或 CLI 不可用时优雅降级。
func QueryUsage(ctx context.Context, home string) (accounts.Snapshot, error) {
	if CurrentRelay(home) != "" {
		return accounts.Snapshot{}, locales.Err("errNoSubscription")
	}
	st := ReadAuthStatus(home)
	if !st.LoggedIn || st.Mode == AuthAPIKey {
		return accounts.Snapshot{}, locales.Err("errNoSubscription")
	}
	qs := NewQuotaStore(home)
	stamp, beforeFP := qs.ActiveCredStamp()
	if stamp == "" {
		return accounts.Snapshot{}, locales.Err("errNoSubscription")
	}
	ctx, cancel := context.WithTimeout(ctx, usageQueryTimeout)
	defer cancel()

	snap, err := AppServerQueryFunc(ctx, home)
	if err != nil {
		if errors.Is(err, errCodexLoginEnded) {
			qs.MarkLoginEnded(stamp, beforeFP)
			return accounts.Snapshot{}, locales.Err("errNoSubscription")
		}
		return accounts.Snapshot{}, err
	}
	if snap.AccountID != "" && !snap.matchesAccount(stamp) {
		return accounts.Snapshot{}, locales.Err("errNoSubscription")
	}
	afterStamp, afterFP := qs.ActiveCredStamp()
	if afterStamp == stamp && beforeFP != "" && afterFP != "" && afterFP != beforeFP {
		qs.SyncActiveCred()
	}
	qs.ClearLoginEnded(stamp)
	if snap.Email != "" || snap.PlanType != "" {
		SaveCurrentMeta(home, stamp, snap.Email, formatPlanType(snap.PlanType))
	}
	return buildUsageSnapshot(snap, stamp)
}

func (snap AppServerSnapshot) matchesAccount(stamp string) bool {
	return stamp != "" && slotstore.AccountKey(snap.AccountID, "") == stamp && (snap.AccountType == "" || snap.AccountType == "chatgpt")
}

// buildUsageSnapshot 将 AppServerSnapshot 直接构造为强类型 accounts.Snapshot；
// 既无窗口也无启用的额外额度时判定无订阅额度。
func buildUsageSnapshot(snap AppServerSnapshot, stamp string) (accounts.Snapshot, error) {
	windows := buildUsageWindows(snap, true)
	extra := buildUsageExtra(snap.Credits)
	if len(windows) == 0 && (extra == nil || !extra.Enabled) {
		return accounts.Snapshot{}, locales.Err("errNoSubscription")
	}
	if windows == nil {
		windows = []accounts.Window{}
	}
	return accounts.Snapshot{
		AccountKey:   stamp,
		ResetCredits: snap.ResetCredits,
		Windows:      windows,
		Extra:        extra,
		Subscription: "codex",
		Plan:         formatPlanType(snap.PlanType),
	}, nil
}

// UsageAndMetaFromRaw 一次解析 account/read 与 account/rateLimits/read 原始 JSON，
// 直接返回强类型 accounts.Snapshot 与规范化后的邮箱、套餐名。
func UsageAndMetaFromRaw(stamp string, accountRaw, rateLimitsRaw json.RawMessage) (out accounts.Snapshot, email, plan string, err error) {
	snap, err := parseRawUsageSnapshot(accountRaw, rateLimitsRaw)
	if err != nil {
		return accounts.Snapshot{}, "", "", err
	}
	if stamp != "" && !snap.matchesAccount(stamp) {
		return accounts.Snapshot{}, "", "", locales.Err("errNoSubscription")
	}
	out, err = buildUsageSnapshot(snap, stamp)
	if err != nil {
		return accounts.Snapshot{}, "", "", err
	}
	return out, strings.TrimSpace(snap.Email), formatPlanType(snap.PlanType), nil
}

func parseRawUsageSnapshot(accountRaw, rateLimitsRaw json.RawMessage) (AppServerSnapshot, error) {
	var snap AppServerSnapshot
	if len(accountRaw) > 0 {
		applyAccountReadResult(&snap, accountRaw)
	}
	if len(rateLimitsRaw) > 0 {
		if err := applyRateLimitsResult(&snap, rateLimitsRaw); err != nil {
			return snap, err
		}
	}
	return snap, nil
}

// ParseRateLimitUpdate 将 codex app-server `account/rateLimits/updated` 通知的参数直接转为
// 强类型 `accounts.RateLimitUpdate`（不设置外层 Blocked 标记，保留既有被拒态）。
// 通知里不含有效窗口与积分余额时返回零值且无错误。
func ParseRateLimitUpdate(rateLimitsRaw json.RawMessage) (accounts.RateLimitUpdate, error) {
	var snap AppServerSnapshot
	if err := applyRateLimitsResult(&snap, rateLimitsRaw); err != nil {
		return accounts.RateLimitUpdate{}, err
	}
	windows := buildUsageWindows(snap, false)
	extra := buildUsageExtra(snap.Credits)
	if len(windows) == 0 && extra == nil {
		return accounts.RateLimitUpdate{}, nil
	}
	return accounts.RateLimitUpdate{
		Windows: windows,
		Extra:   extra,
		Plan:    formatPlanType(snap.PlanType),
	}, nil
}

func applyRateLimitsResult(snap *AppServerSnapshot, raw json.RawMessage) error {
	var rlResp struct {
		AccountID    string `json:"accountId"`
		ResetCredits *struct {
			AvailableCount *int `json:"availableCount"`
		} `json:"rateLimitResetCredits"`
		RateLimits          *RateLimitBucket            `json:"rateLimits"`
		RateLimitsByLimitID map[string]*RateLimitBucket `json:"rateLimitsByLimitId"`
	}
	if err := json.Unmarshal(raw, &rlResp); err != nil {
		return err
	}
	snap.AccountID = rlResp.AccountID
	if summary := rlResp.ResetCredits; summary != nil && summary.AvailableCount != nil && *summary.AvailableCount >= 0 {
		snap.ResetCredits = summary.AvailableCount
	}
	byID := map[string]RateLimitBucket{}
	addBucket := func(mapKey string, b *RateLimitBucket) {
		if b == nil || (b.Primary == nil && b.Secondary == nil) {
			return
		}
		id := canonicalBucketID(cmp.Or(strings.TrimSpace(b.LimitID), strings.TrimSpace(mapKey)))
		cp := *b
		cp.LimitID = id
		byID[id] = cp
	}
	if rlResp.RateLimits != nil {
		addBucket("", rlResp.RateLimits)
	}
	if len(rlResp.RateLimitsByLimitID) > 0 {
		keys := make([]string, 0, len(rlResp.RateLimitsByLimitID))
		for k := range rlResp.RateLimitsByLimitID {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			addBucket(k, rlResp.RateLimitsByLimitID[k])
		}
	}
	snap.Buckets = orderedBuckets(byID)
	if def, ok := byID[defaultBucketID]; ok {
		snap.Primary = def.Primary
		snap.Secondary = def.Secondary
		snap.Credits = def.Credits
	} else if rlResp.RateLimits != nil {
		snap.Primary = rlResp.RateLimits.Primary
		snap.Secondary = rlResp.RateLimits.Secondary
		snap.Credits = rlResp.RateLimits.Credits
	}
	if snap.Credits == nil {
		snap.Credits = pickCreditsSnapshot(rlResp.RateLimits, rlResp.RateLimitsByLimitID)
	}
	// 账号接口的套餐取自登录令牌，认不出时（unknown）改用额度接口由服务端报的。
	if snap.PlanType == "" || snap.PlanType == "unknown" {
		if rlResp.RateLimits != nil && rlResp.RateLimits.PlanType != "" {
			snap.PlanType = rlResp.RateLimits.PlanType
		} else {
			for _, b := range snap.Buckets {
				if b.PlanType != "" {
					snap.PlanType = b.PlanType
					break
				}
			}
		}
	}
	return nil
}

func pickCreditsSnapshot(top *RateLimitBucket, byID map[string]*RateLimitBucket) *CreditsSnapshot {
	if top != nil && top.Credits != nil {
		return top.Credits
	}
	if len(byID) == 0 {
		return nil
	}
	keys := make([]string, 0, len(byID))
	for k := range byID {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var fallback *CreditsSnapshot
	for _, k := range keys {
		b := byID[k]
		if b == nil || b.Credits == nil {
			continue
		}
		if b.Credits.HasCredits {
			return b.Credits
		}
		if fallback == nil {
			fallback = b.Credits
		}
	}
	return fallback
}

func buildUsageExtra(c *CreditsSnapshot) *accounts.Extra {
	if c == nil {
		return nil
	}
	if !c.HasCredits {
		return &accounts.Extra{Enabled: false}
	}
	if c.Unlimited {
		return &accounts.Extra{
			Enabled:   true,
			Unlimited: true,
			Currency:  accounts.CurrencyCredits,
		}
	}
	if bal, ok := parseCreditBalance(c.Balance); ok {
		if extra := accounts.NewCreditsExtra(bal); extra != nil {
			return extra
		}
	}
	return &accounts.Extra{
		Enabled:  true,
		Currency: accounts.CurrencyCredits,
	}
}

// parseCreditBalance 把 json.Unmarshal 解出的 balance（数字或数字字符串）转成 float64；取值是否合法由 NewCreditsExtra 判定。
func parseCreditBalance(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func isDefaultBucket(limitID string) bool {
	id := strings.TrimSpace(limitID)
	return id == "" || strings.EqualFold(id, defaultBucketID)
}

func canonicalBucketID(limitID string) string {
	if isDefaultBucket(limitID) {
		return defaultBucketID
	}
	return strings.TrimSpace(limitID)
}

func bucketScope(limitID, limitName string) string {
	if isDefaultBucket(limitID) {
		return ""
	}
	return cmp.Or(strings.TrimSpace(limitName), strings.TrimSpace(limitID))
}

func orderedBuckets(byID map[string]RateLimitBucket) []RateLimitBucket {
	if len(byID) == 0 {
		return nil
	}
	out := make([]RateLimitBucket, 0, len(byID))
	for _, b := range byID {
		out = append(out, b)
	}
	return sortBuckets(out)
}

func sortBuckets(in []RateLimitBucket) []RateLimitBucket {
	out := slices.Clone(in)
	slices.SortStableFunc(out, func(a, b RateLimitBucket) int {
		aDef, bDef := isDefaultBucket(a.LimitID), isDefaultBucket(b.LimitID)
		if aDef != bDef {
			if aDef {
				return -1
			}
			return 1
		}
		return cmp.Compare(canonicalBucketID(a.LimitID), canonicalBucketID(b.LimitID))
	})
	return out
}

// formatPlanType 把 Codex 的套餐代号换成 OpenAI 对外用的名称，与 Codex 自己 /status 的叫法一致
// （openai/codex 的 codex-rs/tui/src/subscription.rs）。没收录的代号原样返回；
// 本机 Codex 不认识的套餐一律报成 unknown，换成 accounts.PlanUnknown 存下，界面说「套餐未知」，不留着上一个套餐名。
func formatPlanType(raw string) string {
	s := strings.TrimSpace(raw)
	switch strings.ToLower(s) {
	case "free":
		return "ChatGPT Free"
	case "go":
		return "ChatGPT Go"
	case "plus":
		return "ChatGPT Plus"
	case "prolite":
		return "ChatGPT Pro 100"
	case "pro":
		return "ChatGPT Pro 200"
	case "promax":
		return "ChatGPT Pro 500"
	case "team", "self_serve_business_usage_based":
		return "ChatGPT Business"
	case "self_serve_business_prolite":
		return "ChatGPT Business Premium"
	case "business", "enterprise", "ent26", "enterprise_cbp_usage_based", "hc_consumption", "law", "finserv":
		return "ChatGPT Enterprise"
	case "enterprise_cbp_automation":
		return "ChatGPT Enterprise (Automation)"
	case "edu":
		return "ChatGPT Edu"
	case "edu_plus":
		return "ChatGPT Edu Plus"
	case "edu_pro":
		return "ChatGPT Edu Pro"
	case "sci":
		return "ChatGPT Academic Researchers"
	case "sci_plus":
		return "ChatGPT Academic Researchers Plus"
	case "unknown":
		return accounts.PlanUnknown
	default:
		return s
	}
}

func buildUsageWindows(snap AppServerSnapshot, markActive bool) []accounts.Window {
	buckets := snap.Buckets
	if len(buckets) == 0 && (snap.Primary != nil || snap.Secondary != nil) {
		buckets = []RateLimitBucket{{
			LimitID:   defaultBucketID,
			Primary:   snap.Primary,
			Secondary: snap.Secondary,
			PlanType:  snap.PlanType,
		}}
	} else if len(buckets) > 1 {
		buckets = sortBuckets(buckets)
	}
	var windows []accounts.Window
	for _, b := range buckets {
		limitID := canonicalBucketID(b.LimitID)
		scope := bucketScope(limitID, b.LimitName)
		if b.Primary != nil {
			windows = append(windows, windowToAccountWindow(*b.Primary, "session", 300, scope, limitID))
		}
		if b.Secondary != nil {
			windows = append(windows, windowToAccountWindow(*b.Secondary, "weekly", 10080, scope, limitID))
		}
	}
	if markActive {
		markDefaultActive(windows)
	}
	return windows
}

func markDefaultActive(windows []accounts.Window) {
	if len(windows) == 0 {
		return
	}
	bestDefault, bestWeekly := -1, -1
	for i := range windows {
		if windows[i].Kind == "weekly_all" && windows[i].Scope == "" {
			windows[i].Active = true
			return
		}
		if windows[i].Scope == "" && bestDefault < 0 {
			bestDefault = i
		}
		if windows[i].Group == "weekly" && bestWeekly < 0 {
			bestWeekly = i
		}
	}
	if bestDefault >= 0 {
		windows[bestDefault].Active = true
		return
	}
	if bestWeekly >= 0 {
		windows[bestWeekly].Active = true
		return
	}
	windows[0].Active = true
}

func windowToAccountWindow(w RateLimitWindow, fallbackGroup string, defaultMins int, scope, limitID string) accounts.Window {
	winMins := defaultMins
	if w.WindowDurationMins > 0 {
		winMins = w.WindowDurationMins
	}
	kind, group := classifyWindow(winMins*60, fallbackGroup, scope != "")
	// Codex 接口 usedPercent 固定按 1% 整数步进回报，显式标为步长 1。
	return accounts.NewPercentWindow(kind, group, scope, limitID, winMins, 1, w.UsedPercent, parseResetAt(w.ResetsAt))
}

func classifyWindow(sec int, fallbackGroup string, scoped bool) (kind, group string) {
	isWeekly := false
	switch {
	case sec >= 5*24*3600:
		isWeekly = true
	case sec > 0 && sec <= 24*3600:
		isWeekly = false
	default:
		isWeekly = fallbackGroup == "weekly"
	}
	if isWeekly {
		if scoped {
			return "weekly_scoped", "weekly"
		}
		return "weekly_all", "weekly"
	}
	if scoped {
		return "session_scoped", "session"
	}
	return "session", "session"
}

func parseUnixReset(sec int64) time.Time {
	if sec <= 0 {
		return time.Time{}
	}
	if sec > 1e12 {
		sec /= 1000
	}
	t := time.Unix(sec, 0).UTC()
	if t.Year() <= 1971 {
		return time.Time{}
	}
	return t
}

func parseResetAt(v any) time.Time {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil && t.Year() > 1971 {
			return t.UTC()
		}
		return time.Time{}
	case float64:
		if x <= 0 {
			return time.Time{}
		}
		return parseUnixReset(int64(x))
	case int64:
		return parseUnixReset(x)
	default:
		return time.Time{}
	}
}

// queryCodexAppServer 启动隔离的 `codex app-server --listen stdio://`，执行握手并只读查询 account/read 与 account/rateLimits/read。
func queryCodexAppServer(ctx context.Context, home string) (AppServerSnapshot, error) {
	return withAppServer(ctx, home, runAppServerQuery)
}

func withAppServer[T any](ctx context.Context, home string, run func(context.Context, io.Writer, io.Reader) (T, error)) (T, error) {
	var zero T
	if home == "" {
		home = "/"
	}
	cmd := exec.CommandContext(ctx, "bash", "-lc",
		harnessdef.ShellPath+`exec `+harnessdef.CodexBin+` app-server --listen stdio://`)
	cmd.Dir = accounts.EnsureQuotaProbeDir(home)
	fsutil.SetProcessGroupKill(cmd, time.Second)
	cmd.Env = fsutil.ReplaceEnv(os.Environ(), "HOME="+home, "CODEX_HOME="+CodexDir(home), codexQuotaProbeEnv+"=1")

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return zero, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return zero, err
	}
	if err := cmd.Start(); err != nil {
		return zero, err
	}
	defer func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		_ = cmd.Wait()
	}()

	return run(ctx, stdin, stdout)
}

func sendAppServerMsg(w io.Writer, msg any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}

func readAppServerResp(ctx context.Context, scanner *bufio.Scanner, wantID int) (json.RawMessage, error) {
	for scanner.Scan() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var env struct {
			ID     *int            `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(scanner.Bytes(), &env) != nil || env.ID == nil || *env.ID != wantID {
			continue
		}
		if env.Error != nil {
			return nil, errors.New(cmp.Or(env.Error.Message, "app-server error"))
		}
		return env.Result, nil
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, io.ErrUnexpectedEOF
}

type accountReadState struct {
	hasAccount         bool
	requiresOpenAIAuth bool
}

func parseAccountReadResult(snap *AppServerSnapshot, raw json.RawMessage) accountReadState {
	var accResp struct {
		Account *struct {
			Type     string `json:"type"`
			Email    string `json:"email"`
			PlanType string `json:"planType"`
		} `json:"account"`
		RequiresOpenAIAuth bool `json:"requiresOpenaiAuth"`
	}
	if json.Unmarshal(raw, &accResp) != nil {
		return accountReadState{}
	}
	if accResp.Account != nil {
		snap.AccountType = accResp.Account.Type
		snap.Email = accResp.Account.Email
		snap.PlanType = accResp.Account.PlanType
	}
	return accountReadState{
		hasAccount:         accResp.Account != nil,
		requiresOpenAIAuth: accResp.RequiresOpenAIAuth,
	}
}

func applyAccountReadResult(snap *AppServerSnapshot, raw json.RawMessage) {
	_ = parseAccountReadResult(snap, raw)
}

func startAccountSession(ctx context.Context, w io.Writer, r io.Reader) (*bufio.Scanner, AppServerSnapshot, int, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	if err := sendAppServerMsg(w, map[string]any{
		"id":     1,
		"method": "initialize",
		"params": map[string]any{
			"clientInfo":   map[string]any{"name": "zeta", "version": "0.1"},
			"capabilities": map[string]any{"experimentalApi": true},
		},
	}); err != nil {
		return nil, AppServerSnapshot{}, 0, err
	}
	if _, err := readAppServerResp(ctx, scanner, 1); err != nil {
		return nil, AppServerSnapshot{}, 0, err
	}
	if err := sendAppServerMsg(w, map[string]any{"method": "initialized"}); err != nil {
		return nil, AppServerSnapshot{}, 0, err
	}

	var snap AppServerSnapshot
	var res2 accountReadState
	err2 := sendAppServerMsg(w, map[string]any{
		"id":     2,
		"method": "account/read",
		"params": map[string]any{"refreshToken": false},
	})
	if err2 == nil {
		var raw2 json.RawMessage
		if raw2, err2 = readAppServerResp(ctx, scanner, 2); err2 == nil {
			res2 = parseAccountReadResult(&snap, raw2)
		}
	}

	if err := sendAppServerMsg(w, map[string]any{
		"id":     3,
		"method": "account/rateLimits/read",
		"params": map[string]any{"excludeResetCreditDetails": true},
	}); err != nil {
		return nil, snap, 4, err
	}
	raw, err3 := readAppServerResp(ctx, scanner, 3)
	if err3 == nil {
		if err := applyRateLimitsResult(&snap, raw); err != nil {
			return nil, snap, 4, err
		}
		return scanner, snap, 4, nil
	}
	if !IsAuthError(err3) && !IsAuthError(err2) && !(err2 == nil && !res2.hasAccount && res2.requiresOpenAIAuth) {
		return nil, snap, 4, err3
	}

	var res4 accountReadState
	err4 := sendAppServerMsg(w, map[string]any{
		"id":     4,
		"method": "account/read",
		"params": map[string]any{"refreshToken": true},
	})
	if err4 == nil {
		var raw4 json.RawMessage
		if raw4, err4 = readAppServerResp(ctx, scanner, 4); err4 == nil {
			res4 = parseAccountReadResult(&snap, raw4)
			if !res4.hasAccount && res4.requiresOpenAIAuth {
				return nil, snap, 5, errCodexLoginEnded
			}
		}
	}

	if err := sendAppServerMsg(w, map[string]any{
		"id":     5,
		"method": "account/rateLimits/read",
		"params": map[string]any{"excludeResetCreditDetails": true},
	}); err != nil {
		return nil, snap, 6, err
	}
	raw5, err5 := readAppServerResp(ctx, scanner, 5)
	if err5 == nil {
		if err := applyRateLimitsResult(&snap, raw5); err != nil {
			return nil, snap, 6, err
		}
		return scanner, snap, 6, nil
	}
	if IsAuthError(err5) || IsAuthError(err4) {
		return nil, snap, 6, errCodexLoginEnded
	}
	return nil, snap, 6, err5
}

func runAppServerQuery(ctx context.Context, w io.Writer, r io.Reader) (AppServerSnapshot, error) {
	_, snap, _, err := startAccountSession(ctx, w, r)
	return snap, err
}

// ConsumeResetCredit 仅由用户确认后的请求调用。由 Codex 选择下一张可用卡。
func ConsumeResetCredit(ctx context.Context, home, key string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, usageQueryTimeout)
	defer cancel()
	return NewQuotaStore(home).WithResetCredit(key, func(stamp string) (string, error) {
		return withAppServer(ctx, home, func(ctx context.Context, w io.Writer, r io.Reader) (string, error) {
			return runResetCredit(ctx, w, r, key, stamp)
		})
	})
}

func runResetCredit(ctx context.Context, w io.Writer, r io.Reader, key, stamp string) (string, error) {
	scanner, snap, nextID, err := startAccountSession(ctx, w, r)
	if err != nil {
		return "", err
	}
	// 工作区资料缺失时 account/read 可能失败，额度响应本身也能核对账号。
	if !snap.matchesAccount(stamp) || key == "" || snap.ResetCredits == nil {
		return "", locales.Err("errNoSubscription")
	}
	if *snap.ResetCredits == 0 {
		return "noCredit", nil
	}
	if err := sendAppServerMsg(w, map[string]any{
		"id": nextID, "method": "account/rateLimitResetCredit/consume",
		"params": map[string]string{"idempotencyKey": key},
	}); err != nil {
		return "", err
	}
	raw, err := readAppServerResp(ctx, scanner, nextID)
	if err != nil {
		return "", err
	}
	var result struct {
		Outcome string `json:"outcome"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", err
	}
	return result.Outcome, nil
}

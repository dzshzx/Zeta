package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// 预付余额（usage credits，额外用量从它扣）：get_usage 的应答不带余额（Claude Code 2.1.339 实测 rate_limits.spend.balance 为
// null，extra_usage 里也没有），Claude Code 的设置页另调 /api/oauth/organizations/<组织>/prepaid/credits 取。这里照样用在用登录的
// 令牌只读问一次：令牌只在本进程里用来发这一个请求，不存、不记日志；令牌过期时不续期（续期会换掉 Claude Code 手里的令牌），
// 等 Claude Code 下次自己续上再问。

// prepaidBaseURL 是 Anthropic 接口的地址；测试换成本地服务器。
var prepaidBaseURL = "https://api.anthropic.com"

// Prepaid 是预付余额，金额按 Currency 的最小单位计，DecimalPlaces 是小数位数。
type Prepaid struct {
	AmountMinor   float64
	Currency      string
	DecimalPlaces int
}

// prepaidResponse 是 prepaid/credits 应答里用到的部分（2026-12 实测）：balance.money 或 balance.credits 是
// {amount_minor, currency, exponent}，amount 与 currency 是同一笔余额的旧写法（按分计）。
type prepaidResponse struct {
	Amount   *float64 `json:"amount"`
	Currency string   `json:"currency"`
	Balance  *struct {
		Money   *usageSpendMoney `json:"money"`
		Credits *usageSpendMoney `json:"credits"`
	} `json:"balance"`
}

// parsePrepaid 读 prepaid/credits 的应答；没有余额数时 ok 为假。
func parsePrepaid(raw []byte) (p Prepaid, ok bool) {
	var r prepaidResponse
	if json.Unmarshal(raw, &r) != nil {
		return Prepaid{}, false
	}
	p = Prepaid{Currency: r.Currency, DecimalPlaces: 2}
	var m *usageSpendMoney
	if r.Balance != nil {
		m = r.Balance.Money
		if m == nil || m.AmountMinor == nil {
			m = r.Balance.Credits
		}
	}
	switch {
	case m != nil && m.AmountMinor != nil:
		p.AmountMinor = *m.AmountMinor
		if m.Currency != "" {
			p.Currency = m.Currency
		}
		if m.Exponent != nil {
			p.DecimalPlaces = *m.Exponent
		}
	case r.Amount != nil:
		p.AmountMinor = *r.Amount
	default:
		return Prepaid{}, false
	}
	return p, true
}

// oauthToken 读在用登录的访问令牌；没有订阅登录（凭据不在文件里、用 API key）或令牌已过期时为空。
func oauthToken(home string, now time.Time) (string, error) {
	data, err := os.ReadFile(filepath.Join(home, credentialsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var creds struct {
		OAuth *struct {
			AccessToken string `json:"accessToken"`
			ExpiresAt   int64  `json:"expiresAt"`
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(data, &creds) != nil || creds.OAuth == nil {
		return "", nil
	}
	if creds.OAuth.ExpiresAt > 0 && now.UnixMilli() >= creds.OAuth.ExpiresAt {
		return "", nil
	}
	return creds.OAuth.AccessToken, nil
}

// fetchPrepaid 问一次组织 org 的预付余额，用 home 下在用登录的令牌。令牌已过期或应答里没有余额时 ok 为假、err 为 nil。
// 等多久由 ctx 定（调用方 acctrpc 给了超时）。
func fetchPrepaid(ctx context.Context, home, org string, now time.Time) (p Prepaid, ok bool, err error) {
	token, err := oauthToken(home, now)
	if err != nil || token == "" {
		return Prepaid{}, false, err
	}
	u := prepaidBaseURL + "/api/oauth/organizations/" + url.PathEscape(org) + "/prepaid/credits"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Prepaid{}, false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Prepaid{}, false, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Prepaid{}, false, err
	}
	if resp.StatusCode != http.StatusOK {
		return Prepaid{}, false, fmt.Errorf("预付余额接口答 HTTP %d", resp.StatusCode)
	}
	p, ok = parsePrepaid(body)
	return p, ok, nil
}

// withPrepaid 把预付余额写进额外用量：余额、币种（这次的额外用量没写时）与小数位。
func withPrepaid(e *Extra, p Prepaid) *Extra {
	out := Extra{}
	if e != nil {
		out = *e
	}
	out.BalanceMin = &p.AmountMinor
	if out.Currency == "" {
		out.Currency = p.Currency
	}
	if out.DecimalPlaces == nil {
		out.DecimalPlaces = &p.DecimalPlaces
	}
	return &out
}

// carryBalance：这次的额外用量没带余额时沿用上次的。Claude Code 的余额只从预付余额接口来（RefreshPrepaid），get_usage 与
// rate_limit_event 都不带；积分型（agy、Codex）是积分查询偶发失败时整份沿用。金额型这次整份没带时跟着这次的应答走。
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

// RefreshPrepaid 问一次预付余额，并进在用账号已存的额度。还没有额度、这种登录没有订阅额度时不联网；没问到余额、余额没变
// 或问的时候换了号时 changed 为假。
func (s QuotaStore) RefreshPrepaid(ctx context.Context, now time.Time) (snap Snapshot, changed bool, err error) {
	in, err := s.login()
	if err != nil || in.UUID == "" || in.Org == "" {
		return Snapshot{}, false, err
	}
	if prev, err := s.load(in.UUID); err != nil || prev == nil || prev.Unavailable {
		return Snapshot{}, false, err
	}
	p, ok, err := fetchPrepaid(ctx, s.Home, in.Org, now)
	if err != nil || !ok {
		return Snapshot{}, false, err
	}
	quotaMu.Lock()
	defer quotaMu.Unlock()
	return s.mergePrepaid(in.UUID, p)
}

// mergePrepaid 把为账号 account 问到的余额 p 并进它已存的额度（调用方拿着 quotaMu）；在用的已不是这个号时不写。
func (s QuotaStore) mergePrepaid(account string, p Prepaid) (Snapshot, bool, error) {
	in, err := s.login()
	if err != nil || in.UUID != account {
		return Snapshot{}, false, err
	}
	prev, err := s.load(account)
	if err != nil || prev == nil || prev.Unavailable {
		return Snapshot{}, false, err
	}
	next := *prev
	next.Extra = withPrepaid(prev.Extra, p)
	if next.Extra.Equal(prev.Extra) {
		return Snapshot{}, false, nil
	}
	if err := s.save(account, next); err != nil {
		return Snapshot{}, false, err
	}
	return next.withPlan(in.Plan), true, nil
}

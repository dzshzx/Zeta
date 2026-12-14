package accounts

import (
	"context"
	"errors"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

const (
	staleAfter = 2 * time.Minute
	// askGap：两次向 Claude Code 要之间至少隔这么久，它取额度的接口会限流。
	askGap     = 15 * time.Second
	askTimeout = time.Minute
)

// Quota 是一台主机上登录着的账号的订阅额度。数有两个来源，都经主机上的 serve 存成同一份（按账号分开）：
//   - quota.get：主机上存着的上一次的数（核心接着的对话里的 rate_limit_event 核心自己并进去），不用起 Claude Code；
//   - UsageSource（conv.quota）：向 Claude Code 要一次 get_usage，应答交给 quota.usage 读成额度、存起来。
//
// 这台在用中转（不是订阅账号）时没有订阅额度：桌面版各处显不显示额度只看这里的 Shown。依据只取核心给的状态——
// quota.get、quota.usage 结果里的 relay，accounts.list 读到的在用中转（Service 经 follow 告诉这里）。在用中转时只读
// quota.get（看换没换回账号），不发 conv.quota、quota.usage；还不知道时先读一次 quota.get，是订阅再决定要不要问 Claude Code。
//
// 方法和读状态都在界面线程上；后台的事（loop.Run）做完经 loop.Post 回到界面线程改状态。
type Quota struct {
	core   *coreapi.Client
	source UsageSource
	loop   Loop
	now    func() time.Time

	sourceKey      string
	sourceRevision uint64

	known      bool
	relay      string
	loginEnded bool

	snapshot        *coreapi.QuotaSnapshot
	refreshing      bool
	resetting       bool
	resetOutcome    string
	usedKey         string
	gen             uint64
	err             error
	stale           bool
	lastAsked       time.Time
	onLogin         func(coreapi.SavedLogin)
	account         *coreapi.Account
	refreshAccounts func()
}

// NewQuota 返回一台主机的额度。source 为 nil 时只读主机上存着的数；now 为 nil 时用 time.Now。
func NewQuota(core *coreapi.Client, source UsageSource, loop Loop, now func() time.Time) *Quota {
	if now == nil {
		now = time.Now
	}
	return &Quota{core: core, source: source, loop: loop, now: now}
}

// Snapshot 是收到的额度，界面按自己的时刻看（Snapshot.At）；还没有、不是订阅账号、登录已经结束时 ok 为 false。
func (q *Quota) Snapshot() (s coreapi.QuotaSnapshot, ok bool) {
	if q.snapshot == nil || !q.usable() {
		return coreapi.QuotaSnapshot{}, false
	}
	return *q.snapshot, true
}

func (q *Quota) Refreshing() bool { return q.refreshing || q.resetting }

// Subscribed 报告核心说过这台在用订阅账号（或未登录），不是中转；还不知道时为假。
func (q *Quota) Subscribed() bool { return q.known && q.relay == "" }

// Shown 报告界面显不显示订阅额度（账号页的额度一组、用量弹出框的额度一节、设置侧栏的已用百分比）：核心说了在用订阅
// 账号时显示；还不知道时不显示，免得在用中转的设备先闪一下额度，只有读失败时显示（让原因和刷新按钮看得见）。
func (q *Quota) Shown() bool { return q.Subscribed() || (!q.known && q.err != nil) }

// Relay 是在用的中转名；在用订阅账号、还不知道时为空。
func (q *Quota) Relay() string { return q.relay }

func (q *Quota) usable() bool { return q.relay == "" && !q.loginEnded }

// LoginEnded 报告核心说过在用的登录已经结束：额度那里只说「登录已失效」（Footnote），没有窗口和「刷新」。
func (q *Quota) LoginEnded() bool { return q.loginEnded }

// Refresh 取一次额度。数够新、force 为 false（页面打开、小控件展开）时只读主机上存着的；数旧了或点了刷新（force）时
// 向 Claude Code 要（两次至少隔 15 秒，没有 UsageSource 时也只读存着的）。不是订阅账号、登录已经结束、还不知道时只读 quota.get
// （看重新登录、换号没有）。
func (q *Quota) Refresh(force bool) {
	if q.Refreshing() {
		return
	}
	if force {
		q.resetOutcome = ""
	}
	now := q.now()
	stale := q.snapshot == nil || now.Sub(q.snapshot.UpdatedAt) >= staleAfter
	ask := q.source != nil && q.usable() && (force || stale) && (q.lastAsked.IsZero() || now.Sub(q.lastAsked) >= askGap)
	known := q.known
	q.gen++
	reqGen := q.gen
	q.refreshing = true
	q.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
		defer cancel()
		r := q.fetch(ctx, ask, known, force)
		q.loop.Post(func() { q.received(reqGen, now, r) })
	})
}

type fetched struct {
	coreapi.QuotaUsage
	asked bool
	err   error
}

func (q *Quota) fetch(ctx context.Context, ask, known, force bool) fetched {
	var got *coreapi.QuotaState
	get := func() fetched {
		if got == nil {
			st, err := q.core.Quota(ctx)
			if err != nil {
				return fetched{err: err}
			}
			got = &st
		}
		return fetched{QuotaUsage: coreapi.QuotaUsage{Snapshot: got.Snapshot, Fresh: true, Relay: got.Relay, LoginEnded: got.LoginEnded}}
	}
	if !known || !ask {
		r := get()
		if r.err != nil || !ask || r.Relay != "" || r.LoginEnded {
			return r
		}
		if !force && r.Snapshot != nil && q.now().Sub(r.Snapshot.UpdatedAt) < staleAfter {
			return r
		}
	}
	raw, err := q.source.Usage(ctx)
	switch code, _ := hostlink.ReplyCode(err); {
	case code == coreapi.CodeNoSubscription:
		got = nil
		return get()
	case errors.Is(err, context.DeadlineExceeded):
		return fetched{asked: true, err: errTimedOut}
	case err != nil:
		return fetched{asked: true, err: err}
	}
	r, err := q.core.SubmitQuotaUsage(ctx, raw)
	return fetched{QuotaUsage: r, asked: true, err: err}
}

func (q *Quota) received(reqGen uint64, reqAt time.Time, r fetched) {
	if reqGen != q.gen {
		return
	}
	q.refreshing = false
	if r.asked {
		q.lastAsked = reqAt
	}
	if r.err != nil {
		q.err = r.err
		return
	}
	q.follow(r.Relay, r.LoginEnded)
	if r.Relay != "" || r.LoginEnded {
		q.lastAsked = time.Time{}
		return
	}
	if r.Snapshot != nil {
		if q.snapshot == nil || r.Snapshot.AccountKey != q.snapshot.AccountKey || !r.Snapshot.UpdatedAt.Before(q.snapshot.UpdatedAt) {
			q.setSnapshot(r.Snapshot)
		}
	} else if r.Fresh {
		q.setSnapshot(nil)
	}
	q.err, q.stale = nil, !r.Fresh && r.Snapshot != nil
}

func (q *Quota) observeAccount(key string) {
	if q.sourceKey != key {
		q.sourceKey = key
		q.sourceRevision++
	}
}

func (q *Quota) follow(relay string, loginEnded bool) {
	if q.relay != relay || q.loginEnded != loginEnded {
		q.sourceRevision++
	}
	q.known = true
	if (relay != "" && relay != q.relay) || (loginEnded && !q.loginEnded) {
		q.resetOutcome, q.usedKey, q.resetting = "", "", false
		q.snapshot, q.err, q.stale = nil, nil, false
	}
	q.relay, q.loginEnded = relay, loginEnded
}

func (q *Quota) switched() {
	q.resetOutcome, q.usedKey, q.resetting = "", "", false
	q.gen++
	q.refreshing = false
	q.snapshot, q.err, q.stale, q.lastAsked = nil, nil, false, time.Time{}
	q.Refresh(true)
}

// ApplyState 收下核心推送的 quota.snapshot（界面线程上）。
func (q *Quota) ApplyState(st coreapi.QuotaState) {
	if st.Login != nil && q.onLogin != nil {
		q.onLogin(*st.Login)
	}
	if st.LoginOnly {
		return
	}
	q.follow(st.Relay, st.LoginEnded)
	if st.Relay != "" || st.LoginEnded {
		q.gen++
		q.refreshing = false
		return
	}
	q.setSnapshot(st.Snapshot)
	q.err, q.stale = nil, false
}

// 另一端可以直接推来新账号的非空缓存。换号时旧请求、旧确认和结果都不能沿用。
func (q *Quota) setSnapshot(next *coreapi.QuotaSnapshot) {
	if next != nil && next.AccountKey != "" {
		q.observeAccount(next.AccountKey)
	}
	// 初次读数尚未返回时，推送也可能已经带来另一个账号的第一份快照。
	changed := next != nil && ((q.refreshing && q.snapshot == nil && next.AccountKey != "") ||
		(q.snapshot != nil && q.snapshot.AccountKey != next.AccountKey))
	if changed {
		q.lastAsked = time.Time{}
	}
	if next == nil || changed {
		q.resetOutcome, q.usedKey, q.resetting = "", "", false
		q.gen++
		q.refreshing = false
	}
	q.snapshot = next
	if next != nil && next.AccountKey != "" && (q.account == nil || next.AccountKey != q.account.AccountKey) &&
		(q.account != nil || next.ResetCredits != nil) && q.refreshAccounts != nil {
		q.refreshAccounts()
	}
}

var errTimedOut = locales.Err(locales.AccountsQuotaTimedOut)

// Problem 返回最近一次刷新失败或数据陈旧的说明（没有时为空），按界面现在的语言出字。
func (q *Quota) Problem(now time.Time) string {
	switch {
	case q.err != nil:
		return locales.AccountsQuotaFailed(locales.ErrorText(q.err))
	case q.stale && q.snapshot != nil && q.usable():
		return locales.AccountsQuotaStale(AgeText(q.snapshot.UpdatedAt, now))
	}
	return ""
}

// Footnote 是额度的一句说明：多久以前的数、有没有在刷新、上次为什么没取到；登录已经结束时只有「登录已失效」。按界面现在的
// 语言出字。
func (q *Quota) Footnote(now time.Time) string {
	if q.loginEnded {
		return locales.AccountsLoginExpired()
	}
	s, ok := q.Snapshot()
	var text string
	switch {
	case !ok && q.refreshing:
		text = locales.AccountsQuotaFetching()
	case !ok:
		text = locales.AccountsQuotaNoData()
	case s.Unavailable:
		text = locales.AccountsQuotaUnavailable()
	case len(s.Windows) == 0 && (s.Extra == nil || !s.Extra.Enabled):
		text = locales.AccountsQuotaNotYet()
	case q.refreshing:
		text = locales.AccountsQuotaUpdatedRefreshing(AgeText(s.UpdatedAt, now))
	default:
		text = locales.AccountsQuotaUpdated(AgeText(s.UpdatedAt, now))
	}
	if problem := q.Problem(now); problem != "" {
		text = locales.AccountsQuotaNoteProblem(text, problem)
	}
	return text
}

package accounts

import (
	"context"
	"time"

	"github.com/dzshzx/Zeta/hub/locales"
)

// ResetCreditView 只给可操作的读数附上确认键，未返回卡数与零张分开显示。
type ResetCreditView struct {
	Label   string `json:"label"`
	Action  string `json:"action"`
	Title   string `json:"title"`
	Confirm string `json:"confirm"`
	Key     string `json:"key"`
	Note    string `json:"note"`
}

func (q *Quota) ResetCredit() *ResetCreditView {
	s, ok := q.Snapshot()
	if !ok || s.Unavailable {
		return nil
	}
	v := &ResetCreditView{}
	if s.ResetCredits != nil {
		v.Label = locales.ResetCreditCount(*s.ResetCredits)
		if *s.ResetCredits > 0 && s.ResetKey != "" && !q.Refreshing() && s.ResetKey != q.usedKey &&
			q.account != nil && s.AccountKey != "" && s.AccountKey == q.account.AccountKey && q.account.Title() != "" {
			v.Key, v.Action = s.ResetKey, locales.ResetCreditUse()
			v.Title, v.Confirm = locales.ResetCreditTitle(), locales.ResetCreditConfirm(q.account.Title())
		}
	}
	switch {
	case q.resetting:
		v.Note = locales.ResetCreditBusy()
	case q.resetOutcome == "reset":
		v.Note = locales.ResetCreditSuccess()
	case q.resetOutcome == "nothingToReset":
		v.Note = locales.ResetCreditUnused()
	case q.resetOutcome == "noCredit":
		v.Note = locales.ResetCreditNone()
	case q.resetOutcome == "alreadyRedeemed":
		v.Note = locales.ResetCreditRedeemed()
	case q.resetOutcome != "":
		v.Note = locales.ResetCreditUnknown()
	}
	if v.Label == "" && v.Note == "" {
		return nil
	}
	return v
}

// ConsumeResetCredit 只处理确认过的那次读取。即使请求超时也只重查额度，不重发消费请求。
func (q *Quota) ConsumeResetCredit(key string) {
	if v := q.ResetCredit(); key == "" || v == nil || v.Key != key {
		return
	}
	q.resetting, q.usedKey, q.resetOutcome = true, key, ""
	q.gen++
	gen := q.gen
	q.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
		outcome, err := q.core.ConsumeResetCredit(ctx, key)
		cancel()
		if err != nil || outcome == "" {
			outcome = "unknown"
		}
		refresh, stop := context.WithTimeout(context.Background(), askTimeout)
		defer stop()
		usage, refreshErr := q.core.SubmitQuotaUsage(refresh, nil)
		q.loop.Post(func() {
			if q.gen != gen {
				return
			}
			q.resetting, q.resetOutcome = false, outcome
			q.received(gen, q.now(), fetched{QuotaUsage: usage, asked: true, err: refreshErr})
			if refreshErr != nil || !usage.Fresh {
				q.lastAsked = time.Time{}
			}
		})
	})
}

package accounts

import (
	"reflect"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	acct "github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// QuotaDetails 是额度的明细：标题和套餐、各个窗口、多久以前的数、刷新。聊天页的用量弹出框里用；不是订阅账号
// （q.Subscribed 为假）时调用方不画它。在用的登录已经结束时只有标题和一句「登录已失效」。
func QuotaDetails(q *acct.Quota) {
	watchQuota(q, func() { quotaDetails(q) })
}

// watchQuota 只在读数、刷新状态、重置卡或相对时间的显示变化时更新这一组。
func watchQuota(q *acct.Quota, draw func()) {
	type status struct {
		snapshot                         coreapi.QuotaSnapshot
		loaded, shown, ended, refreshing bool
		footnote                         string
		credit                           *acct.ResetCreditView
		minute                           int64
	}
	c := ui.Current()
	tick := ui.NewSignal(int64(0))
	model := ui.NewMemoFunc(viewstate.Bind(func() status {
		tick.Get()
		now := c.Now()
		snapshot, loaded := q.Snapshot()
		return status{snapshot, loaded, q.Shown(), q.LoginEnded(), q.Refreshing(), q.Footnote(now), q.ResetCredit(), now.Unix() / 60}
	}), func(a, b status) bool { return reflect.DeepEqual(a, b) })
	ui.Dynamic(func() {
		st := model.Get()
		if st.loaded && st.shown && !st.ended {
			ui.OnCleanup(c.After(time.Minute, func() { tick.Set(c.Now().Unix()) }))
		}
		draw()
	})
}

func quotaDetails(q *acct.Quota) {
	c := ui.Current()
	k := widget.Of()
	if q.LoginEnded() {
		ui.Text(locales.AccountsQuotaTitle()).Style(style.FontSize(widget.SizeHeadlineXS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text))
		note(q.Footnote(c.Now()))
		return
	}
	s, ok := q.Snapshot()
	ui.Row().Style(style.Align(style.Center)).Children(func() {
		ui.Text(locales.AccountsQuotaTitle()).Style(style.FontSize(widget.SizeHeadlineXS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.Grow(1))
		if plan := s.PlanLabelIn(c.Locale()); ok && plan != "" {
			ui.Text(plan).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Tertiary))
		}
	})
	if ok && !s.Unavailable && (len(s.Windows) > 0 || (s.Extra != nil && s.Extra.Enabled)) {
		Windows(s, c.Now())
		if credit := q.ResetCredit(); credit != nil && credit.Label != "" {
			note(credit.Label)
		}
	}
	label := locales.CommonRefresh()
	if q.Refreshing() {
		label = locales.AccountsRefreshing()
	}
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
		note(q.Footnote(c.Now())).Style(style.Grow(1), style.MinWidth(0))
		widget.SmallButton(label).Key("quota-refresh").Disabled(q.Refreshing()).Style(style.NoShrink(true)).
			OnClick(viewstate.Action(func() { q.Refresh(true) }))
	})
}

func resetCreditRow(v *acct.ResetCreditView, onReset func(string)) {
	ui.Divider()
	if v.Label != "" {
		row := ui.Row().Key("reset-credit:"+v.Key).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center))
		open := false
		row.Children(func() {
			ui.Text(v.Label).Style(style.FontSize(widget.SizeBodyS), style.TextColor(widget.Of().Text), style.Grow(1), style.MinWidth(0))
			if v.Key != "" {
				widget.SmallButton(v.Action).OnClick(viewstate.Action(func() { open = true }))
			}
		})
		if v.Key != "" {
			widget.Alert(&open, v.Title, v.Confirm, widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: v.Action, Style: widget.Recommend, Run: func() { onReset(v.Key) }})
		}
	}
	if v.Note != "" {
		note(v.Note)
	}
}

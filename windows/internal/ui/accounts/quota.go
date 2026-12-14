package accounts

import (
	acct "github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// QuotaDetails 是额度的明细：标题和套餐、各个窗口、多久以前的数、刷新。聊天页的用量弹出框里用；不是订阅账号
// （q.Subscribed 为假）时调用方不画它。在用的登录已经结束时只有标题和一句「登录已失效」。
func QuotaDetails(c *ui.Context, q *acct.Quota) {
	k := widget.Of(c)
	if q.LoginEnded() {
		ui.Text(c, locales.AccountsQuotaTitle()).FontSize(widget.SizeHeadlineXS).FontWeight(widget.WeightSectionTitle).TextColor(k.Text)
		note(c, q.Footnote(c.Now()))
		return
	}
	s, ok := q.Snapshot()
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.AccountsQuotaTitle()).FontSize(widget.SizeHeadlineXS).FontWeight(widget.WeightSectionTitle).TextColor(k.Text).Grow(1)
		if plan := s.PlanLabelIn(c.Locale()); ok && plan != "" {
			ui.Text(c, plan).FontSize(widget.SizeBodyM).TextColor(k.Tertiary)
		}
	})
	if ok && !s.Unavailable && (len(s.Windows) > 0 || (s.Extra != nil && s.Extra.Enabled)) {
		Windows(c, s, c.Now())
		if credit := q.ResetCredit(); credit != nil && credit.Label != "" {
			note(c, credit.Label)
		}
	}
	note(c, q.Footnote(c.Now()))
	label := locales.CommonRefresh()
	if q.Refreshing() {
		label = locales.AccountsRefreshing()
	}
	widget.SmallButton(c.Key("quota-refresh"), label).Disabled(q.Refreshing()).AlignSelf(ui.Start).
		OnClick(func() { q.Refresh(true) })
}

func resetCreditRow(c *ui.Context, v *acct.ResetCreditView, onReset func(string)) {
	ui.Divider(c)
	if v.Label != "" {
		row := ui.Row(c.Key("reset-credit:" + v.Key)).FillWidth().Gap(8).AlignItems(ui.Center)
		open := ui.Local(row, "confirm", func() bool { return false })
		row.Children(func() {
			ui.Text(c, v.Label).FontSize(widget.SizeBodyS).TextColor(widget.Of(c).Text).Grow(1).MinWidth(0)
			if v.Key != "" {
				widget.SmallButton(c, v.Action).OnClick(func() { *open = true })
			}
		})
		if v.Key != "" && widget.Alert(c, open, v.Title, v.Confirm,
			widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: v.Action, Style: widget.Recommend}) == 1 {
			onReset(v.Key)
		}
	}
	if v.Note != "" {
		note(c, v.Note)
	}
}

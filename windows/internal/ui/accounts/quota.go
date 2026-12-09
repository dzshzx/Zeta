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
		ui.Text(c, locales.AccountsQuotaTitle()).FontSize(widget.SizeHeadlineXS).FontWeight(widget.Medium).TextColor(k.Text)
		note(c, q.Footnote(c.Now()))
		return
	}
	s, ok := q.Snapshot()
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.AccountsQuotaTitle()).FontSize(widget.SizeHeadlineXS).FontWeight(widget.Medium).TextColor(k.Text).Grow(1)
		if plan := s.PlanLabelIn(c.Locale()); ok && plan != "" {
			ui.Text(c, plan).FontSize(widget.SizeBodyM).TextColor(k.Tertiary)
		}
	})
	if ok && !s.Unavailable && (len(s.Windows) > 0 || (s.Extra != nil && s.Extra.Enabled)) {
		Windows(c, s, c.Now())
	}
	note(c, q.Footnote(c.Now()))
	label := locales.CommonRefresh()
	if q.Refreshing() {
		label = locales.AccountsRefreshing()
	}
	widget.SmallButton(c.Key("quota-refresh"), label).Disabled(q.Refreshing()).AlignSelf(ui.Start).
		OnClick(func() { q.Refresh(true) })
}

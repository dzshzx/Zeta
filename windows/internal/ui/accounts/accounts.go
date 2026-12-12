// Package accounts 是设置里一台主机的「账号与额度」页，和聊天页用量弹出框里的额度明细。只画，状态在 hub/accounts。
// 页面画在设置窗口给它的位置里，不管窗口、标题和滚动。
package accounts

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	acct "github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// Page 是一台主机的「账号与额度」页：那台上当前账号的订阅额度，记着的几个账号，切换、记下、移除；
// 中转（relay.go）的切换、添加、编辑、删除。
// 切换改的是那台上 Linux 用户的这种工具的登录状态，两个 Zeta 和终端里的命令行工具用的都是这一份；各台设备各管各的。
// 叫法、登录时粘贴什么、中转讲的接口和地址能否留空都照工具描述（Harness）。
// 添加账号：主机上跑登录命令，这里打开授权网页、收授权码（login.go）；在终端里登录的号也能在这里「记下」。
type Page struct {
	Accounts *acct.Service
	Quota    *acct.Quota
	Harness  sessionproto.HarnessInfo // 这一页是哪种工具的（那台设备的工具描述）；零值是默认工具、什么能力都没有
	Logout   func(done func(error))   // 退出当前在用的登录（核心 accounts.logout）；为 nil 时不显示退出入口

	code        string    // 登录时输入框里的授权码
	copiedURLAt time.Time // 最近一次复制授权网址的时间

	switching, removing  coreapi.Account
	askSwitch, askRemove bool
	askLogout            bool
	loggingOut           bool
	logoutProblem        string

	// 中转：要换过去的、在编辑的（草稿开着时整页换成编辑页）、编辑页上的模型筛选和密钥显不显示、要删的。
	switchingRelay coreapi.Relay
	askSwitchRelay bool
	edit           *acct.RelayDraft
	modelFilter    string
	showKey        bool
	removingRelay  string
	askRemoveRelay bool
}

// View 画这一页（照手机版的账号与额度页：订阅额度、账号、中转三组卡片；在用中转时没有订阅额度一组），编辑中转时是编辑页。第一次画时读一遍账号、
// 数不够新就问一次额度；离开页面时上一次没做成的原因不再挂着。
func (p *Page) View(c *ui.Context) {
	page := ui.Column(c.Key("accounts-page")).FillWidth()
	ui.Local(page, "opened", func() bool {
		p.Accounts.Refresh()
		p.Quota.Refresh(false)
		return true
	})
	page.OnUnmount(func() {
		p.logoutProblem = ""
		p.Accounts.DismissProblem()
	})
	page.Children(func() {
		if p.edit != nil {
			p.editor(c, p.edit)
			return
		}
		if st, loaded := p.Accounts.State(); loaded && st.Blocker != "" {
			ui.Column(c).Padding(8, 16, 8, 16).Children(func() { widget.Notice(c, st.Blocker, widget.Caution) })
		}
		p.quota(c)
		p.accounts(c)
		p.relays(c)
		problem := p.Accounts.Problem()
		if problem == "" {
			problem = p.logoutProblem
		}
		if problem != "" {
			ui.Column(c).Padding(0, 16, 16, 16).Children(func() { widget.Notice(c, problem, widget.Failure) })
		}
	})
	if widget.Alert(c, &p.askSwitch, locales.AccountsSwitchTitle(p.switching.Title()), locales.AccountsSwitchMessage(p.Harness.Names.Command),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.AccountsSwitch(), Style: widget.Recommend}) == 1 {
		p.Accounts.Switch(p.switching)
	}
	if widget.Alert(c, &p.askRemove, locales.AccountsRemoveTitle(p.removing.Title()), locales.AccountsRemoveMessage(),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonRemove(), Style: widget.Destructive}) == 1 {
		p.Accounts.Remove(p.removing)
	}
	if widget.Alert(c, &p.askLogout, locales.AccountsLogout(), locales.AccountsLogoutMessage(p.Harness.Names.CLI),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.AccountsLogout(), Style: widget.Destructive}) == 1 {
		p.runLogout()
	}
	p.relayAlerts(c)
}

func (p *Page) quota(c *ui.Context) {
	q := p.Quota
	if !q.Shown() { // 在用中转（在用的那个在中转一组里写着「当前」）、还不知道时没有这一组
		return
	}
	if q.LoginEnded() { // 在用的登录已经结束：只有一句「登录已失效」，没有窗口和「刷新」（重新登录在账号那一行）
		widget.Group(c, locales.AccountsQuotaTitle(), "", func(l *widget.List) { l.Message(q.Footnote(c.Now())) })
		return
	}
	s, ok := q.Snapshot()
	hasWindows := ok && !s.Unavailable && (len(s.Windows) > 0 || (s.Extra != nil && s.Extra.Enabled))
	note := q.Footnote(c.Now())
	footer := note
	if !hasWindows {
		footer = ""
	}
	refresh := func() {
		label := locales.CommonRefresh()
		if q.Refreshing() {
			label = locales.AccountsRefreshing()
		}
		widget.SmallButton(c, label).Disabled(q.Refreshing()).OnClick(func() { q.Refresh(true) })
	}
	widget.GroupWith(c, locales.AccountsQuotaTitle(), footer, refresh, func(l *widget.List) {
		if hasWindows {
			l.Custom(func() {
				ui.Column(c).Grow(1).Padding(4, 0).Gap(12).Children(func() {
					Windows(c, s, c.Now())
					if credit := q.ResetCredit(); credit != nil {
						resetCreditRow(c, credit, q.ConsumeResetCredit)
					}
				})
			})
			return
		}
		if note != "" {
			l.Message(note)
		}
	})
}

func (p *Page) accounts(c *ui.Context) {
	svc := p.Accounts
	st, loaded := svc.State()
	widget.Group(c, locales.AccountsTitle(), locales.AccountsFooter(p.Harness.Names.Command), func(l *widget.List) {
		switch {
		case !loaded:
			widget.LoadingRow(l, locales.CommonLoading())
		case st.Current == nil && len(st.Accounts) == 0 && st.CurrentRelay() == nil:
			l.Message(locales.AccountsNotSignedIn())
		}
		for _, a := range st.Accounts {
			p.row(l, a, st.IsCurrent(a), c.Now())
		}
		busy := svc.Working() != "" || p.loggingOut
		if _, logging := svc.Login(); loaded && !logging {
			l.Row(widget.Row{
				Key:   "account-add",
				Title: locales.AccountsAdd(),
				End: func() {
					widget.SmallButton(c, locales.CommonAdd()).Disabled(busy).OnClick(p.startLogin)
				},
			})
			if p.Logout != nil && st.Current != nil && st.CurrentRelay() == nil {
				l.Row(widget.Row{
					Key:   "account-logout",
					Title: locales.AccountsLogout(),
					// 只有行尾按钮可点：整行再绑一遍就是同一入口出现两次
					End: func() {
						widget.SmallDangerButton(c, locales.AccountsLogout()).Disabled(busy).OnClick(func() { p.askLogout = true })
					},
				})
			}
		}
		if w := svc.Working(); w != "" {
			widget.LoadingRow(l, w)
		} else if p.loggingOut {
			widget.LoadingRow(l, locales.AccountsLoggingOut())
		}
	})
	if l, ok := svc.Login(); ok {
		p.login(c, l)
	}
}

// row 是一个账号：在用的右边写「当前」（还没记下名字的给「记下」，登录已失效的换成「重新登录」），别的给「切换」「移除」。
func (p *Page) row(l *widget.List, a coreapi.Account, current bool, now time.Time) {
	c := l.Context()
	idle := p.Accounts.Working() == ""
	row := widget.Row{Key: "account:" + a.Name, Title: a.Title(), Summary: summary(a, c.Locale(), now)}
	_, logging := p.Accounts.Login()
	switch {
	case current && a.Name == "":
		row.Value = locales.AccountsCurrent()
		row.End = func() { widget.SmallPrimaryButton(c, locales.AccountsSave()).Disabled(!idle).OnClick(p.Accounts.Save) }
	case current && a.Expired(now):
		// 走添加账号同一条登录流程：在用的号先存档，同一个号登回来时核心把它记回原来的名字
		row.End = func() {
			widget.SmallPrimaryButton(c, locales.AccountsRelogin()).Disabled(!idle || logging).OnClick(p.startLogin)
		}
	case current:
		row.Value = locales.AccountsCurrent()
	default:
		row.End = func() {
			widget.SmallButton(c, locales.AccountsSwitch()).Disabled(!idle).OnClick(func() { p.switching, p.askSwitch = a, true })
			widget.SmallDangerButton(c, locales.CommonRemove()).Disabled(!idle).OnClick(func() { p.removing, p.askRemove = a, true })
		}
	}
	l.Row(row)
}

// startLogin 开始登录（添加账号、重新登录失效的号）：清掉上次输入的授权码，请主机起登录命令。
func (p *Page) startLogin() {
	p.code = ""
	p.logoutProblem = ""
	p.Accounts.StartLogin()
}

// runLogout 退出当前在用的登录：退完由外层刷新账号与额度，出错时留在页面底部显示原因。
func (p *Page) runLogout() {
	if p.Logout == nil || p.loggingOut {
		return
	}
	p.loggingOut = true
	p.logoutProblem = ""
	p.Logout(func(err error) {
		p.loggingOut = false
		if err != nil {
			p.logoutProblem = err.Error()
		}
	})
}

// summary 是账号一行的说明：名字（和终端里 claude-switch 列的一样）、组织、套餐，末尾是登录失效了没有。
func summary(a coreapi.Account, locale string, now time.Time) string {
	var parts []string
	for _, s := range []string{a.Name, a.Organization, a.PlanLabelIn(locale)} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if a.Name == "" {
		parts = append(parts, locales.AccountsUnnamed())
	}
	if a.Expired(now) {
		parts = append(parts, locales.AccountsExpired())
	}
	return strings.Join(parts, " · ")
}

// note 是额度下面的一句小字（12，次要文字色）。
func note(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(widget.SizeBodyXS).LineHeight(1.35).TextColor(widget.Of(c).Secondary)
}

// Windows 画各个额度窗口（同手机版 QuotaControls 的 QuotaWindows）：名字、已用比例、细进度条、什么时候重置；
// 被拒时先说一句，开了额外用量时最后一行。页面和小控件共用。
func Windows(c *ui.Context, s coreapi.QuotaSnapshot, now time.Time) {
	s = s.At(now)
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		if s.Blocked {
			text := locales.AccountsBlocked()
			if r := acct.ResetText(s.BlockedUntil, now); r != "" {
				text = locales.AccountsBlockedUntil(r)
			}
			widget.InlineError(c, text)
		}
		for _, w := range s.Windows {
			line(c, w.LabelIn(c.Locale()), acct.WindowLabel(w), w.Ratio(), w.Severity, acct.ResetText(w.ResetsAt, now))
		}
		if e := s.Extra; e != nil && e.Enabled {
			d := acct.FormatExtra(*e, s.Subscription)
			line(c, d.Label, d.Value, d.Used, coreapi.SeverityNormal, d.Detail)
		}
	})
}

func line(c *ui.Context, label, value string, used *float64, sev coreapi.Severity, detail string) {
	k := widget.Of(c)
	ui.Column(c).FillWidth().Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(widget.SizeBodyS).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			ui.Text(c, value).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).FontFeatures("tnum").TextColor(Color(k, sev, k.Text)).SingleLine().Shrink(0)
		})
		if used != nil {
			widget.ProgressBar(c, float32(*used), Color(k, sev, k.Primary), label).Margin(5, 0, 0, 0)
		}
		if detail != "" {
			note(c, detail).Margin(3, 0, 0, 0)
		}
	})
}

// Color 是紧张程度的颜色：紧张用 StatusError，要注意用 StatusWarning，平时用 normal（未传时用 StatusNeutral）。
func Color(k *widget.Colors, sev coreapi.Severity, normal ui.Color) ui.Color {
	switch sev {
	case coreapi.SeverityCritical:
		return widget.StatusColor(k, widget.StatusError)
	case coreapi.SeverityWarning:
		return widget.StatusColor(k, widget.StatusWarning)
	}
	if normal.A > 0 {
		return normal
	}
	return widget.StatusColor(k, widget.StatusNeutral)
}

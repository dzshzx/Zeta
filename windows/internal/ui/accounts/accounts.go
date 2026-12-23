// Package accounts 是设置里一台主机的「账号与额度」页，和聊天页用量弹出框里的额度明细。只画，状态在 hub/accounts。
// 页面画在设置窗口给它的位置里，不管窗口、标题和滚动。
package accounts

import (
	"reflect"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	acct "github.com/dzshzx/Zeta/hub/accounts"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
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
	signedIn    string    // 当前页已消费并展示的登录成功账号槽位名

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
func (p *Page) View() {
	page := ui.Column().Key("accounts-page").Style(style.Width(style.Fill))
	p.Accounts.Refresh()
	p.Quota.Refresh(false)
	ui.OnCleanup(func() {
		p.logoutProblem = ""
		p.Accounts.DismissProblem()
	})
	page.Children(func() {
		ui.DynamicOn(viewstate.Bind(func() *acct.RelayDraft { return p.edit }), func(d *acct.RelayDraft) {
			if d != nil {
				p.editor(d)
				return
			}
			p.contents()
		})
		ui.DynamicOn(viewstate.Bind(p.dialogTitles), func(dialogTitles) { p.dialogs() })
	})
}

func (p *Page) contents() {
	rows := ui.NewMemoFunc(viewstate.Bind(p.accountRows), func(a, b accountRows) bool { return reflect.DeepEqual(a, b) })
	ui.DynamicOn(func() string { return rows.Get().accounts.Blocker }, func(message string) {
		if message != "" {
			ui.Column().Style(style.Padding(8, 16, 8, 16)).Children(func() { widget.Notice(message, widget.Caution) })
		}
	})
	watchQuota(p.Quota, p.quota)
	ui.Dynamic(func() { p.accounts(rows.Get()) })
	// 登录框只在登录状态变化时重新挂载，额度回包和输入授权码均保留编辑位置。
	ui.DynamicOn(viewstate.Bind(p.loginState), func(st loginState) {
		if st.url != "" {
			l, _ := p.Accounts.Login()
			p.login(l)
		}
	})
	ui.DynamicOn(viewstate.Bind(p.loginSuccess), func(message string) {
		if message != "" {
			ui.Column().Style(style.Padding(0, 16, 12, 16)).Children(func() { widget.Notice(message, widget.Success) })
		}
	})
	ui.Dynamic(func() { p.relays(rows.Get()) })
	ui.DynamicOn(viewstate.Bind(func() string {
		if s := p.Accounts.Problem(); s != "" {
			return s
		}
		return p.logoutProblem
	}), func(problem string) {
		if problem != "" {
			ui.Column().Style(style.Padding(0, 16, 16, 16)).Children(func() { widget.Notice(problem, widget.Failure) })
		}
	})
}

type accountRows struct {
	accounts                               coreapi.AccountList
	loaded, logging, preparing, loggingOut bool
	working                                string
}

func (p *Page) accountRows() accountRows {
	accounts, loaded := p.Accounts.State()
	_, logging := p.Accounts.Login()
	return accountRows{
		accounts:   accounts,
		loaded:     loaded,
		logging:    logging,
		preparing:  p.Accounts.PreparingLogin(),
		loggingOut: p.loggingOut,
		working:    p.Accounts.Working(),
	}
}

type loginState struct {
	url, notice, working string
}

func (p *Page) loginState() loginState {
	l, _ := p.Accounts.Login()
	return loginState{l.URL, clientlocales.ErrorText(l.Notice), p.Accounts.Working()}
}

func (p *Page) clearLoginSuccess() {
	p.signedIn = ""
	_ = p.Accounts.TakeSaved()
}

func (p *Page) loginSuccess() string {
	if p.Accounts.Working() != "" {
		p.signedIn = ""
		return ""
	}
	if p.Accounts.Problem() != "" || p.logoutProblem != "" {
		p.clearLoginSuccess()
		return ""
	}
	if saved := p.Accounts.TakeSaved(); saved != "" {
		p.signedIn = saved
	}
	if p.signedIn == "" {
		return ""
	}
	return locales.AccountsSignedIn(p.signedInName(p.signedIn))
}

func (p *Page) signedInName(saved string) string {
	if st, ok := p.Accounts.State(); ok && st.Current != nil && st.Current.Name == saved {
		if title := st.Current.Title(); title != "" {
			return title
		}
	}
	return saved
}

type dialogTitles struct {
	switchAccount, removeAccount, switchRelay, removeRelay string
}

func (p *Page) dialogTitles() dialogTitles {
	return dialogTitles{p.switching.Title(), p.removing.Title(), p.switchingRelay.Name, p.removingRelay}
}

func (p *Page) dialogs() {
	widget.Confirm(&p.askSwitch, locales.AccountsSwitchTitle(p.switching.Title()), locales.AccountsSwitchMessage(p.Harness.Names.Command),
		widget.Action{Label: locales.AccountsSwitch(), Style: widget.Recommend, Run: func() {
			p.Accounts.Switch(p.switching)
		}})

	widget.Confirm(&p.askRemove, locales.AccountsRemoveTitle(p.removing.Title()), locales.AccountsRemoveMessage(),
		widget.Action{Label: locales.CommonRemove(), Style: widget.Destructive, Run: func() {
			p.Accounts.Remove(p.removing)
		}})

	widget.Confirm(&p.askLogout, locales.AccountsLogout(), locales.AccountsLogoutMessage(p.Harness.Names.CLI),
		widget.Action{Label: locales.AccountsLogout(), Style: widget.Destructive, Run: p.runLogout})

	p.relayAlerts()
}

func (p *Page) quota() {
	c := ui.Current()
	q := p.Quota
	if !q.Shown() { // 在用中转（在用的那个在中转一组里写着「当前」）、还不知道时没有这一组
		return
	}
	if q.LoginEnded() { // 在用的登录已经结束：只有一句「登录已失效」，没有窗口和「刷新」（重新登录在账号那一行）
		widget.Group(locales.AccountsQuotaTitle(), "", func(l *widget.List) { l.Message(q.Footnote(c.Now())) })
		return
	}
	s, ok := q.Snapshot()
	hasWindows := ok && !s.Unavailable && (len(s.Windows) > 0 || (s.Extra != nil && s.Extra.Enabled))
	note := q.Footnote(c.Now())
	footer := note
	if !hasWindows {
		footer = ""
	}
	refresh := func() { refreshQuotaButton(q) }
	widget.GroupWith(locales.AccountsQuotaTitle(), footer, refresh, func(l *widget.List) {
		if hasWindows {
			l.Custom(func() {
				ui.Column().Style(style.Grow(1), style.Padding(4, 0), style.Gap(12)).Children(func() {
					Windows(s, c.Now())
					if credit := q.ResetCredit(); credit != nil {
						resetCreditRow(credit, q.ConsumeResetCredit)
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

func (p *Page) accounts(rows accountRows) {
	c := ui.Current()
	st, loaded := rows.accounts, rows.loaded
	widget.Group(locales.AccountsTitle(), locales.AccountsFooter(p.Harness.Names.Command), func(l *widget.List) {
		switch {
		case !loaded:
			widget.LoadingRow(l, locales.CommonLoading())
		case st.Current == nil && len(st.Accounts) == 0 && st.CurrentRelay() == nil:
			l.Message(locales.AccountsNotSignedIn())
		}
		for _, a := range st.Accounts {
			p.row(l, a, st.IsCurrent(a), c.Now())
		}
		busy := rows.working != "" || rows.loggingOut
		if loaded && !rows.logging {
			l.Row(widget.Row{
				Key:   "account-add",
				Title: locales.AccountsAdd(),
				End: func() {
					widget.SmallButton(locales.CommonAdd()).Disabled(busy).OnClick(viewstate.Action(p.startLogin))
				},
			})
			if p.Logout != nil && st.Current != nil && st.CurrentRelay() == nil {
				l.Row(widget.Row{
					Key:   "account-logout",
					Title: locales.AccountsLogout(),
					// 只有行尾按钮可点：整行再绑一遍就是同一入口出现两次
					End: func() {
						widget.SmallDangerButton(locales.AccountsLogout()).Disabled(busy).OnClick(viewstate.Action(func() { p.askLogout = true }))
					},
				})
			}
		}
		if w := rows.working; w != "" {
			if rows.preparing {
				l.Row(widget.Row{
					Key:   "account-working",
					Title: w,
					End: func() {
						widget.Spinner().Style(style.Width(widget.SpinnerSM), style.Height(widget.SpinnerSM)).Label(w)
						widget.SmallButton(locales.CommonCancel()).OnClick(viewstate.Action(p.Accounts.CancelLogin))
					},
				})
			} else {
				widget.LoadingRow(l, w)
			}
		} else if rows.loggingOut {
			widget.LoadingRow(l, locales.AccountsLoggingOut())
		}
	})
}

func (p *Page) row(l *widget.List, a coreapi.Account, current bool, now time.Time) {
	c := l.Context()
	idle := p.Accounts.Working() == ""
	row := widget.Row{Key: "account:" + a.Name, Title: a.Title(), Summary: summary(a, c.Locale(), now)}
	_, logging := p.Accounts.Login()
	switch {
	case current && a.Name == "":
		row.Value = locales.AccountsCurrent()
		row.End = func() {
			widget.SmallPrimaryButton(locales.AccountsSave()).Disabled(!idle).OnClick(viewstate.Action(p.Accounts.Save))
		}
	case current && a.Expired(now):
		// 走添加账号同一条登录流程：在用的号先存档，同一个号登回来时核心把它记回原来的名字
		row.End = func() {
			widget.SmallPrimaryButton(locales.AccountsRelogin()).Disabled(!idle || logging).OnClick(viewstate.Action(p.startLogin))
		}
	case current:
		row.Value = locales.AccountsCurrent()
	default:
		row.End = func() {
			widget.SmallButton(locales.AccountsSwitch()).Disabled(!idle).OnClick(viewstate.Action(func() { p.switching, p.askSwitch = a, true }))
			widget.SmallDangerButton(locales.CommonRemove()).Disabled(!idle).OnClick(viewstate.Action(func() { p.removing, p.askRemove = a, true }))
		}
	}
	l.Row(row)
}

// startLogin 开始登录（添加账号、重新登录失效的号）：清掉上次输入的授权码，请主机起登录命令。
func (p *Page) startLogin() {
	p.code = ""
	p.logoutProblem = ""
	p.clearLoginSuccess()
	p.Accounts.StartLogin()
}

func (p *Page) runLogout() {
	if p.Logout == nil || p.loggingOut {
		return
	}
	p.loggingOut = true
	p.logoutProblem = ""
	p.clearLoginSuccess()
	p.Logout(func(err error) {
		p.loggingOut = false
		if err != nil {
			p.logoutProblem = err.Error()
		}
	})
}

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

func note(text string) ui.Element {
	return widget.Footnote(text).Style(style.LineHeight(1.35))
}

// Windows 画各个额度窗口（同手机版 QuotaControls 的 QuotaWindows）：名字、已用比例、细进度条、什么时候重置；
// 被拒时先说一句，开了额外用量时最后一行。页面和小控件共用。
func Windows(s coreapi.QuotaSnapshot, now time.Time) {
	c := ui.Current()
	s = s.At(now)
	ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		if s.Blocked {
			text := locales.AccountsBlocked()
			if r := acct.ResetText(s.BlockedUntil, now); r != "" {
				text = locales.AccountsBlockedUntil(r)
			}
			widget.InlineError(text)
		}
		for _, w := range s.Windows {
			line(w.LabelIn(c.Locale()), acct.WindowUsageLabel(w), w.Ratio(), w.Severity, acct.ResetText(w.ResetsAt, now))
		}
		if e := s.Extra; e != nil && e.Enabled {
			d := acct.FormatExtra(*e, s.Subscription)
			line(d.Label, d.Value, d.Used, coreapi.SeverityNormal, d.Detail)
		}
	})
}

func line(label, value string, used *float64, sev coreapi.Severity, detail string) {
	k := widget.Of()
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			widget.RowLabel(label, widget.SizeBodyS, k.Text)
			widget.NumericValue(value, textColor(k, sev, k.Text)).Style(style.FontWeight(style.Weight(widget.WeightItemTitle)))
		})
		if used != nil {
			widget.ProgressBar(float32(*used), Color(k, sev, k.Primary), label).Style(style.Margin(5, 0, 0, 0))
		}
		if detail != "" {
			note(detail).Style(style.Margin(3, 0, 0, 0))
		}
	})
}

// Color 是紧张程度的图形色（进度条、图标）：紧张用 StatusError，要注意用 StatusWarning，平时用 normal（未传时用 StatusNeutral）。
func Color(k *widget.Colors, sev coreapi.Severity, normal style.Color) style.Color {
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

// textColor 是紧张程度的文字色（确保浅色白底满足 ≥ 4.5:1 正文对比度）。
func textColor(k *widget.Colors, sev coreapi.Severity, normal style.Color) style.Color {
	switch sev {
	case coreapi.SeverityCritical:
		return widget.StatusTextColor(k, widget.StatusError)
	case coreapi.SeverityWarning:
		return widget.StatusTextColor(k, widget.StatusWarning)
	}
	if normal.A > 0 {
		return normal
	}
	return widget.StatusTextColor(k, widget.StatusNeutral)
}

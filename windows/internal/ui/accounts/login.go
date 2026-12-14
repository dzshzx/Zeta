package accounts

import (
	"github.com/dzshzx/Zeta/helper/sessionproto"
	acct "github.com/dzshzx/Zeta/hub/accounts"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// loginText 是添加账号那一组的说明和输入框的名字，照工具描述 h：登录哪家的账号看 names.provider（没有时只说要添加的账号）；
// 粘贴的是授权码，还是回调网址与授权码都行，看登录格式（login）。
func loginText(h sessionproto.HarnessInfo) (footer, codeLabel string) {
	account := locales.AccountsLoginAccount()
	if h.Names.Provider != "" {
		account = locales.AccountsLoginProviderAccount(h.Names.Provider)
	}
	if h.Login == sessionproto.LoginCodeOrURL {
		return locales.AccountsLoginUrlFooter(account), locales.AccountsCodeOrUrl()
	}
	return locales.AccountsLoginFooter(account), locales.AccountsCode()
}

func (p *Page) login(l acct.Login) {
	c := ui.Current()
	svc := p.Accounts
	idle := svc.Working() == ""
	footer, codeLabel := loginText(p.Harness)
	widget.Group(locales.AccountsLoginTitle(), footer, func(list *widget.List) {
		list.Custom(func() {
			ui.Column().Style(s.Grow(1), s.Gap(10), s.Padding(4, 0)).Children(func() {
				ui.Row().Style(s.Gap(8)).Children(func() {
					widget.SmallPrimaryButton(locales.AccountsOpenAuthPage()).OnClick(viewstate.Action(func() { c.OpenURL(l.URL) }))
					widget.CopyButton(&p.copiedURLAt, locales.AccountsCopyUrl(), l.URL, true)
				})
				in := widget.Input(&p.code).Placeholder(codeLabel).OnSubmit(viewstate.Action(func() { svc.SubmitCode(p.code) }))
				in.Label(codeLabel).Disabled(!idle)
				if l.Notice != nil {
					widget.Notice(clientlocales.ErrorText(l.Notice), widget.Failure)
				}
				ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
					widget.SmallButton(locales.CommonCancel()).Disabled(!idle).OnClick(viewstate.Action(svc.CancelLogin))
					widget.SmallPrimaryButton(locales.AccountsSignIn()).Disabled(viewstate.Bind(func() bool { return svc.Working() != "" || p.code == "" })).OnClick(viewstate.Action(func() { svc.SubmitCode(p.code) }))
				})
			})
		})
	})
}

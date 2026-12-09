package accounts

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

// 添加账号：在那台主机上登录一个新号。登录命令由核心跑（accounts.login_start、accounts.login_code，见 docs/core.md
// 「账号与额度」），这里只管拿到授权网址给用户打开、把用户贴回来的授权码交回去。手机版走的是同一组方法。
// 登录命令也可能不等授权码自己完成登录（浏览器把回调直接送到了主机上的登录命令）：核心这时推一行额度，带着记下了
// 新号的那次登录（coreapi.QuotaState.Login），这里认出是自己开始的那次就当登录成功收尾（loginSaved）。

// Login 是一次正在进行的登录：授权网址，和上一次交的授权码为什么被退回（没有时为 nil；显示时用 locales.ErrorText 说）。
type Login struct {
	URL    string
	Notice error
	id     string // 核心给这次登录编的号（coreapi.LoginStart.ID），旧核心不给时为空
}

// errIncompleteCode 是授权码少了 # 和后半段时说的话（核心对同样的码也这么说）。
var (
	errIncompleteCode = locales.Err(locales.AccountsCodeIncomplete)
	errEmptyCode      = locales.Err(locales.AccountsCodeEmpty)
)

// Login 是正在进行的登录；没有时 ok 为 false。
func (s *Service) Login() (l Login, ok bool) {
	if s.login == nil {
		return Login{}, false
	}
	return *s.login, true
}

// StartLogin 开始登录一个新号：和换号一样先看能不能动登录状态、收掉本客户端闲着的对话进程，再请主机把在用的号存档、
// 起登录命令。拿到授权网址后 Login 有值。
func (s *Service) StartLogin() {
	s.change(locales.AccountsPreparingLogin, func(ctx context.Context) error {
		start, err := s.core.LoginStart(ctx)
		if err == nil {
			s.loop.Post(func() { s.setLogin(&Login{URL: start.URL, id: start.ID}) })
		}
		return err
	})
}

// SubmitCode 把授权码交给主机上在等的登录命令。授权码不完整时退回，登录接着等；登录成功或彻底失败时登录结束，
// 账号和额度重读。
func (s *Service) SubmitCode(code string) {
	l := s.login
	if l == nil || s.working != nil {
		return
	}
	code = strings.TrimSpace(code)
	if code == "" {
		l.Notice = errEmptyCode
		return
	}
	if s.requireHash && !strings.Contains(code, "#") {
		l.Notice = errIncompleteCode
		return
	}
	l.Notice, s.problem, s.working = nil, nil, locales.AccountsLoggingIn
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		name, err := s.core.LoginCode(ctx, code)
		if code, _ := hostlink.ReplyCode(err); code == coreapi.CodeLoginIncomplete {
			s.loop.Post(func() {
				s.working, l.Notice = nil, err
				// 交码的这会儿登录命令可能已经自己完成了登录（推送因为在交码被搁下）
				s.claimPushed()
			})
			return
		}
		switched := err == nil
		s.loop.Post(func() {
			if s.login == l {
				s.setLogin(nil)
				if switched {
					s.saved = name
				} else {
					s.ended = l.id
				}
			}
		})
		if err != nil {
			err = locales.Wrap(err, locales.AccountsLoginFailed)
		}
		s.finish(ctx, err, switched, nil)
	})
}

// CancelLogin 结束正在进行的登录。在用的号开始登录时已经存档，切换能换回去。
func (s *Service) CancelLogin() {
	if s.login == nil {
		return
	}
	// 取消收尾前推来的这次登录先记着（working 挡住），收尾后再认，免得两次收尾交错清掉之后那件事的 working
	id := s.login.id
	s.setLogin(nil)
	s.ended, s.working = id, locales.AccountsCancellingLogin
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		_ = s.core.LoginCancel(ctx)
		s.finish(ctx, nil, false, nil)
	})
}

// LoginSaved 是刚结束的那次登录记下的新号名：贴码完成或登录命令自己完成时有，界面据此说登录成功；没有时为空。
func (s *Service) LoginSaved() string { return s.saved }

// loginSaved 收下额度推送里报的「记下了新号的登录」（界面线程上），能认就认（claimPushed）。
func (s *Service) loginSaved(l coreapi.SavedLogin) {
	s.pushed = &l
	s.claimPushed()
}

// claimPushed 认 pushed（界面线程上）：报的是本客户端正在进行的那次，或刚没等到新号就结束的那次（ended），
// 登录已在主机上完成，结束这次登录、说登录成功，账号和额度重读。正在做别的事（含交码）时先不认，
// 那件事收尾（finish、交码答「码不完整」）后再认一次。
func (s *Service) claimPushed() {
	p := s.pushed
	if p == nil || p.ID == "" || s.working != nil {
		return
	}
	switch {
	case s.login != nil && s.login.id == p.ID:
		s.setLogin(nil)
	case s.login == nil && s.ended == p.ID:
	default:
		return
	}
	s.ended, s.saved, s.pushed = "", p.Name, nil
	s.problem, s.working = nil, locales.AccountsLoggingIn
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		s.finish(ctx, nil, true, nil)
	})
}

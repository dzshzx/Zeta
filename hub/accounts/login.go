package accounts

import (
	"context"
	"errors"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

// Login 是一次正在进行的登录：授权网址，和上一次交的授权码为什么被退回（没有时为 nil；显示时用 locales.ErrorText 说）。
type Login struct {
	URL    string
	Notice error
	id     string
}

type loginAttempt struct {
	cancel   context.CancelFunc
	canceled bool
}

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

// PreparingLogin 报告是否正在准备登录（尚未拿到授权网址，也尚未收到取消请求）。
func (s *Service) PreparingLogin() bool {
	return s.loginStart != nil && !s.loginStart.canceled
}

// StartLogin 开始登录一个新号：和换号一样先看能不能动登录状态、收掉本客户端闲着的对话进程，再请主机把在用的号存档、
// 起登录命令。拿到授权网址后 Login 有值。
func (s *Service) StartLogin() {
	switch {
	case s.working != nil:
		s.problem = errBusy
		return
	case s.convs.Busy():
		s.problem = errOwnBusy
		return
	}
	gen := s.begin(locales.AccountsPreparingLogin)
	attempt := &loginAttempt{}
	s.loginStart = attempt

	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	attempt.cancel = cancel
	s.loop.Run(func() {
		st, err := s.core.ListAccounts(ctx)
		cancel()
		s.loop.Post(func() {
			if gen != s.opGen {
				return
			}
			if attempt.canceled {
				if s.loginStart == attempt {
					s.loginStart = nil
				}
				if err == nil {
					s.setState(st)
				}
				s.working, s.problem = nil, nil
				s.claimPushed()
				return
			}
			switch {
			case err != nil:
				if s.loginStart == attempt {
					s.loginStart = nil
				}
				s.working, s.problem = nil, locales.Wrap(err, locales.AccountsReadFailed)
			case st.Blocker != "":
				if s.loginStart == attempt {
					s.loginStart = nil
				}
				s.working, s.problem = nil, errors.New(st.Blocker)
				s.setState(st)
			default:
				s.startLoginChecked(attempt, gen)
			}
		})
	})
}

func (s *Service) startLoginChecked(attempt *loginAttempt, gen uint64) {
	if !s.convs.CloseIdle() {
		if s.loginStart == attempt {
			s.loginStart = nil
		}
		s.working, s.problem = nil, errOwnBusy
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	attempt.cancel = cancel
	s.loop.Run(func() {
		start, err := s.core.LoginStart(ctx)
		cancel()
		s.loop.Post(func() {
			if gen != s.opGen {
				return
			}
			if s.loginStart == attempt {
				s.loginStart = nil
			}
			if attempt.canceled {
				s.cancelStartedLogin(gen, start, err)
				return
			}
			if err == nil {
				s.login = &Login{URL: start.URL, id: start.ID}
			}
			s.loop.Run(func() {
				finishCtx, done := context.WithTimeout(context.Background(), opTimeout)
				defer done()
				s.finish(gen, finishCtx, err, err == nil, nil)
			})
		})
	})
}

func (s *Service) cancelStartedLogin(gen uint64, start coreapi.LoginStart, err error) {
	// 远端已经起好登录拿到结果，或只是本地放弃了 RPC 等待（远端可能仍在推进）时，
	// 补发 LoginCancel 避免主机残留孤儿登录进程，并重读账号列表恢复界面状态。
	if err == nil || errors.Is(err, context.Canceled) {
		if err == nil && start.ID != "" {
			s.ended = start.ID
		}
		s.loop.Run(func() {
			ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
			defer cancel()
			_ = s.core.LoginCancel(ctx)
			s.finish(gen, ctx, nil, false, nil)
		})
		return
	}
	s.working, s.problem = nil, nil
	s.claimPushed()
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
	s.opGen++
	gen := s.opGen
	l.Notice, s.problem, s.working = nil, nil, locales.AccountsLoggingIn
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		name, err := s.core.LoginCode(ctx, code)
		if code, _ := hostlink.ReplyCode(err); code == coreapi.CodeLoginIncomplete {
			s.loop.Post(func() {
				if gen != s.opGen {
					return
				}
				s.working, l.Notice = nil, err
				s.claimPushed()
			})
			return
		}
		switched := err == nil
		s.loop.Post(func() {
			if gen != s.opGen {
				return
			}
			if s.login == l {
				s.login = nil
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
		s.finish(gen, ctx, err, switched, nil)
	})
}

// CancelLogin 结束正在进行的登录。在用的号开始登录时已经存档，切换能换回去。
func (s *Service) CancelLogin() {
	if s.login == nil {
		attempt := s.loginStart
		if attempt == nil || attempt.canceled {
			return
		}
		attempt.canceled = true
		s.working = locales.AccountsCancellingLogin
		if attempt.cancel != nil {
			attempt.cancel()
		}
		return
	}
	s.opGen++
	gen := s.opGen
	s.login, s.ended, s.working = nil, s.login.id, locales.AccountsCancellingLogin
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		_ = s.core.LoginCancel(ctx)
		s.finish(gen, ctx, nil, false, nil)
	})
}

// LoginSaved 是刚结束的那次登录记下的新号名：贴码完成或登录命令自己完成时有，界面据此说登录成功；没有时为空。
func (s *Service) LoginSaved() string { return s.saved }

// TakeSaved 取出并清掉刚结束的那次登录记下的新号名，避免离开页面或重建视图后重复提示。
func (s *Service) TakeSaved() string {
	saved := s.saved
	s.saved = ""
	return saved
}

func (s *Service) loginSaved(l coreapi.SavedLogin) {
	s.pushed = &l
	s.claimPushed()
}

func (s *Service) claimPushed() {
	p := s.pushed
	if p == nil || p.ID == "" || s.working != nil {
		return
	}
	switch {
	case s.login != nil && s.login.id == p.ID:
		s.login = nil
	case s.login == nil && s.ended == p.ID:
	default:
		return
	}
	s.opGen++
	gen := s.opGen
	s.ended, s.saved, s.pushed = "", p.Name, nil
	s.problem, s.working = nil, locales.AccountsLoggingIn
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		s.finish(gen, ctx, nil, true, nil)
	})
}

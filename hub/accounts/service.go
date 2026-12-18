package accounts

import (
	"context"
	"errors"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

const opTimeout = 2 * time.Minute

var errOwnBusy = locales.Err(locales.AccountsOwnBusy)

var errBusy = locales.Err(locales.AccountsBusy)

// Service 是一台主机的账号页背后的状态：那台上记着哪些账号和中转（relays.go）、当前是哪个、正在做什么、
// 上一件事为什么没做成。
// 换号和记下账号都改那台上 Linux 用户的 Claude Code 登录状态，两个 Zeta 和终端里的 claude 共用这一份，所以只在没有
// 别的 Claude Code 进程开着时做（accounts.list 的 blocker）。
//
// 方法和读状态都在界面线程上；后台的事（loop.Run）做完经 loop.Post 回到界面线程改状态。
type Service struct {
	core        *coreapi.Client
	convs       Conversations
	quota       *Quota
	loop        Loop
	requireHash bool

	state         *coreapi.AccountList
	login         *Login
	loginStart    *loginAttempt
	saved         string
	pushed        *coreapi.SavedLogin
	ended         string
	modelRevision uint64
	opGen         uint64
	working       func() string
	problem       error
	reads         int
	readGen       uint64
}

// NewServiceFor 返回一台主机上工具 harness（空串是默认工具）的账号状态，core 是对这种工具发请求的（coreapi.Client.WithHarness）；
// 登录时粘贴的码要不要带 # 照工具描述。convs 是本客户端在那台上的对话；quota 是那台的额度（换号后重取，可以为 nil，
// 读到的在用中转也告诉它）；loop 是界面线程的两头（见 Loop）。
func NewServiceFor(harness string, core *coreapi.Client, convs Conversations, quota *Quota, loop Loop) *Service {
	requireHash := harnessdef.For(harness).Info().Login == sessionproto.LoginCodeWithState
	s := &Service{core: core, convs: convs, quota: quota, loop: loop, requireHash: requireHash}
	if quota != nil {
		quota.onLogin = s.loginSaved
		quota.refreshAccounts = s.Refresh
	}
	return s
}

func (s *Service) setState(st coreapi.AccountList) {
	s.readGen++
	s.state = &st
	if s.quota != nil {
		q := s.quota
		q.account = st.Current
		key := ""
		if st.Current != nil {
			key = st.Current.AccountKey
		}
		if q.sourceKey != key {
			if q.sourceKey != "" {
				q.setSnapshot(nil)
			}
			q.observeAccount(key)
		}
		name := ""
		if r := st.CurrentRelay(); r != nil {
			name = r.Name
		}
		q.follow(name, st.Current != nil && st.Current.LoginEnded)
	}
}

// State 是读到的账号；还没读到时 ok 为 false。
func (s *Service) State() (st coreapi.AccountList, ok bool) {
	if s.state == nil {
		return coreapi.AccountList{}, false
	}
	return *s.state, true
}

// ModelRevision 标识这台设备的有效模型来源。切换来源或保存中转后，客户端用它作废旧清单。
func (s *Service) ModelRevision() uint64 {
	if s.quota != nil {
		return s.modelRevision + s.quota.sourceRevision
	}
	return s.modelRevision
}

// Reading 报告是不是还有发出去的重读（Refresh）没答回来：要等重读完的界面看它（读完时 State 已是重读到的，读失败时是原来的）。
func (s *Service) Reading() bool { return s.reads > 0 }

// Working 是正在做的事（「正在切换到 …」），没有时为空。
func (s *Service) Working() string {
	if s.working == nil {
		return ""
	}
	return s.working()
}

// Problem 是上一件事为什么没做成，没有时为空。
func (s *Service) Problem() string {
	if s.problem == nil {
		return ""
	}
	return locales.ErrorText(s.problem)
}

// DismissProblem 清掉 Problem（离开页面时）。
func (s *Service) DismissProblem() { s.problem = nil }

// Refresh 重读一遍账号；答回来之前 Reading 为真。
func (s *Service) Refresh() {
	s.reads++
	s.readGen++
	gen := s.readGen
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		st, err := s.core.ListAccounts(ctx)
		s.loop.Post(func() {
			s.reads--
			if gen != s.readGen {
				return
			}
			switch {
			case err == nil:
				s.setState(st)
			case s.working == nil:
				s.problem = locales.Wrap(err, locales.AccountsReadFailed)
			}
		})
	})
}

// Switch 换成存着的 target：先看有没有别的 Claude Code 进程开着，再收掉本客户端闲着的对话进程，然后在主机上换。
func (s *Service) Switch(target coreapi.Account) {
	s.change(func() string { return locales.AccountsSwitching(target.Title()) }, func(ctx context.Context) error {
		return s.core.SwitchAccount(ctx, target.Name)
	})
}

// Save 给还没记过的在用登录起个名字记下（在终端里 /login 了一个新号之后），之后就能在这里切换。
func (s *Service) Save() {
	s.change(locales.AccountsSaving, func(ctx context.Context) error {
		_, err := s.core.SaveAccount(ctx)
		return err
	})
}

// Remove 删掉一个不在用的号的存档与记录（只删这台主机上的一份，那个账号在服务端仍是登录状态）。
func (s *Service) Remove(target coreapi.Account) {
	if s.working != nil {
		s.problem = errBusy
		return
	}
	gen := s.begin(func() string { return locales.AccountsRemoving(target.Title()) })
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		err := s.core.RemoveAccount(ctx, target.Name)
		if err != nil {
			err = locales.Wrap(err, locales.AccountsRemoveFailed)
		}
		s.finish(gen, ctx, err, false, nil)
	})
}

func (s *Service) begin(working func() string) uint64 {
	s.opGen++
	s.problem, s.working, s.saved, s.ended = nil, working, "", ""
	return s.opGen
}

func (s *Service) change(working func() string, op func(ctx context.Context) error) {
	s.precheck(working, nil, func(gen uint64) {
		s.loop.Run(func() {
			ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
			defer cancel()
			err := op(ctx)
			s.finish(gen, ctx, err, err == nil, nil)
		})
	})
}

func (s *Service) precheck(working func() string, attempt *loginAttempt, ready func(gen uint64)) {
	switch {
	case s.working != nil:
		s.problem = errBusy
		return
	case s.convs.Busy():
		s.problem = errOwnBusy
		return
	}
	gen := s.begin(working)
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	if attempt != nil {
		s.loginStart = attempt
		attempt.cancel = cancel
	}
	s.loop.Run(func() {
		st, err := s.core.ListAccounts(ctx)
		cancel()
		s.loop.Post(func() {
			if gen != s.opGen {
				return
			}
			clearAttempt := func() {
				if attempt != nil && s.loginStart == attempt {
					s.loginStart = nil
				}
			}
			if attempt != nil && attempt.canceled {
				clearAttempt()
				if err == nil {
					s.setState(st)
				}
				s.working, s.problem = nil, nil
				s.claimPushed()
				return
			}
			switch {
			case err != nil:
				clearAttempt()
				s.working, s.problem = nil, locales.Wrap(err, locales.AccountsReadFailed)
			case st.Blocker != "":
				clearAttempt()
				s.working, s.problem = nil, errors.New(st.Blocker)
				s.setState(st)
			case !s.convs.CloseIdle():
				clearAttempt()
				s.working, s.problem = nil, errOwnBusy
			default:
				ready(gen)
			}
		})
	})
}

func (s *Service) finish(gen uint64, ctx context.Context, err error, switched bool, done func()) {
	st, listErr := s.core.ListAccounts(ctx)
	s.loop.Post(func() {
		if gen != s.opGen {
			return
		}
		s.working = nil
		if listErr == nil {
			s.setState(st)
		}
		s.problem = err
		defer s.claimPushed()
		if switched {
			s.modelRevision++
			if s.quota != nil {
				s.quota.switched()
			}
		}
		if err == nil && done != nil {
			done()
		}
	})
}

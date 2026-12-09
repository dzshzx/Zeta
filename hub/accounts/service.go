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

// opTimeout 是一件事（读账号、换号、记下、移除）最多等多久：换号前主机那边还要等进程退出（约 8 秒）。
const opTimeout = 2 * time.Minute

// errOwnBusy 是本客户端还有对话在进行、不能动登录状态。
var errOwnBusy = locales.Err(locales.AccountsOwnBusy)

// errBusy 是上一件事还没做完。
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
	login         *Login // 正在进行的登录，见 login.go
	onLoginActive func(bool)
	// saved 是刚结束的登录记下的新号名（贴码完成或登录命令自己完成），界面据此说登录成功；开始下一件事时清掉。
	// 只在 login 为空时写入，所以 login 有值时 saved 必为空。
	saved string
	// pushed 是额度推送最近报的「记下了新号的登录」：正在做别的事时推来的先记着，那件事收尾后再认（claimPushed）。
	pushed *coreapi.SavedLogin
	// ended 是本客户端最近一次没等到新号就结束的登录（取消、交码失败）的编号：核心随后仍可能把新号存下
	// （取消时已在保存、交码等不及保存完就超时），推送报到它时照样当登录成功收尾。开始下一件事时清掉（begin）。
	ended         string
	modelRevision uint64 // 影响有效模型来源的操作成功后递增
	// working 是正在做的事怎么说，没有时为 nil；problem 是上一件事为什么没做成。都在显示时按界面的语言出字。
	working func() string
	problem error
	// reads 是发出去还没答回来的重读（Refresh）次数。
	reads int
}

// NewServiceFor 返回一台主机上工具 harness（空串是默认工具）的账号状态，core 是对这种工具发请求的（coreapi.Client.WithHarness）；
// 登录时粘贴的码要不要带 # 照工具描述。convs 是本客户端在那台上的对话；quota 是那台的额度（换号后重取，可以为 nil，
// 读到的在用中转也告诉它）；loop 是界面线程的两头（见 Loop）。
func NewServiceFor(harness string, core *coreapi.Client, convs Conversations, quota *Quota, loop Loop) *Service {
	requireHash := harnessdef.For(harness).Info().Login == sessionproto.LoginCodeWithState
	s := &Service{core: core, convs: convs, quota: quota, loop: loop, requireHash: requireHash}
	if quota != nil {
		quota.onLogin = s.loginSaved
	}
	return s
}

// SetOnLoginActive 设置登录进行中状态变化时的回调（在主线程调用）。
func (s *Service) SetOnLoginActive(fn func(bool)) {
	s.onLoginActive = fn
}

func (s *Service) setLogin(l *Login) {
	was := s.login != nil
	s.login = l
	now := s.login != nil
	if was != now && s.onLoginActive != nil {
		s.onLoginActive(now)
	}
}

// setState 收下读到的账号（界面线程上），告诉额度在用的是不是中转、在用的登录结束了没有。
func (s *Service) setState(st coreapi.AccountList) {
	s.state = &st
	if s.quota != nil {
		name := ""
		if r := st.CurrentRelay(); r != nil {
			name = r.Name
		}
		s.quota.follow(name, st.Current != nil && st.Current.LoginEnded)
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
func (s *Service) ModelRevision() uint64 { return s.modelRevision }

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
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		st, err := s.core.ListAccounts(ctx)
		s.loop.Post(func() {
			s.reads--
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
	s.begin(func() string { return locales.AccountsRemoving(target.Title()) })
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		err := s.core.RemoveAccount(ctx, target.Name)
		if err != nil {
			err = locales.Wrap(err, locales.AccountsRemoveFailed)
		}
		s.finish(ctx, err, false, nil)
	})
}

// begin 开始做一件改登录状态的事（界面线程上）：working 说正在做什么，清掉上一件事的报错和登录结果；
// 也忘掉刚没等到新号就结束的登录（ended），之后晚到的推送不再当成登录成功盖掉这件事。
func (s *Service) begin(working func() string) {
	s.problem, s.working, s.saved, s.ended = nil, working, "", ""
}

// change 做一件改登录状态的事：本客户端有对话在进行、别的 Claude Code 开着时不做，说清原因；能做时先收掉本客户端闲着的
// 对话进程，再请主机去做。做成了账号和额度都重读。
func (s *Service) change(working func() string, op func(ctx context.Context) error) {
	switch {
	case s.working != nil:
		s.problem = errBusy
		return
	case s.convs.Busy():
		s.problem = errOwnBusy
		return
	}
	s.begin(working)
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		st, err := s.core.ListAccounts(ctx)
		cancel()
		switch {
		case err != nil:
			s.loop.Post(func() { s.working, s.problem = nil, locales.Wrap(err, locales.AccountsReadFailed) })
		case st.Blocker != "":
			s.loop.Post(func() {
				s.working, s.problem = nil, errors.New(st.Blocker)
				s.setState(st)
			})
		default:
			s.loop.Post(func() { s.closeAndChange(op) })
		}
	})
}

// closeAndChange 在界面线程上收掉本客户端闲着的对话进程，收得掉就请主机去改。
func (s *Service) closeAndChange(op func(ctx context.Context) error) {
	// 这一刻再看一次：查进程的这会儿可能有对话开始了
	if !s.convs.CloseIdle() {
		s.working, s.problem = nil, errOwnBusy
		return
	}
	s.loop.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		err := op(ctx)
		s.finish(ctx, err, err == nil, nil)
	})
}

// finish 收下一件事的结果（err 为 nil 是做成了），重读账号。switched：登录状态换了，额度在读完账号（知道在用的是不是
// 中转）以后重取；done 在做成时最后调（可以为 nil）。
func (s *Service) finish(ctx context.Context, err error, switched bool, done func()) {
	st, listErr := s.core.ListAccounts(ctx)
	s.loop.Post(func() {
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

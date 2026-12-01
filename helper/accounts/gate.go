package accounts

import (
	"context"
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
)

// Gate 是一个核心改登录状态的闸门。换号在核心进程里做，做到一半进程被结束会留下没做完的 pending.json，之后每次换号都被拒绝；
// 所以核心退出、换核心之前关上它（Close）：等手上的做完，之后到的一律拒绝（ErrClosing）。零值可用，nil 时不拦也不等。
type Gate struct {
	mu     sync.Mutex
	closed bool
	busy   sync.WaitGroup
	stop   context.Context
	cancel context.CancelFunc
}

// ErrClosing 是核心正在退出，没有动登录状态。
var ErrClosing = locales.Err("errAccountsClosing")

// Enter 开始一个改登录状态的操作，做完调 leave。返回的 ctx 在 Close 开始时取消：还在等进程退出的不再等，已经交给账号逻辑的
// 照常做完。已经关上时是 ErrClosing。
func (g *Gate) Enter(ctx context.Context) (_ context.Context, leave func(), _ error) {
	if g == nil {
		return ctx, func() {}, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, nil, ErrClosing
	}
	g.init()
	g.busy.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	unhook := context.AfterFunc(g.stop, cancel)
	return ctx, func() {
		unhook()
		cancel()
		g.busy.Done()
	}, nil
}

// Close 关上闸门，等手上的操作都做完再返回。可以调多次。
func (g *Gate) Close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.closed = true
	g.init()
	g.cancel()
	g.mu.Unlock()
	g.busy.Wait()
}

// init 建好 stop；调用方持着 mu。
func (g *Gate) init() {
	if g.stop == nil {
		g.stop, g.cancel = context.WithCancel(context.Background())
	}
}

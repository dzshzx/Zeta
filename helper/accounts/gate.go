package accounts

import (
	"context"
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
)

// Gate 是一个核心改登录状态的闸门。换号在核心进程里做，做到一半进程被结束会留下没做完的 pending.json，之后每次换号都被拒绝；
// 所以核心退出、换核心之前关上它（Close）：等手上的做完，之后到的一律拒绝（ErrClosing）。用 NewGate 建。
type Gate struct {
	mu   sync.Mutex
	busy sync.WaitGroup
	// stop 在 Close 开始时取消：之后闸门就是关上的。
	stop   context.Context
	cancel context.CancelFunc
}

func NewGate() *Gate {
	g := &Gate{}
	g.stop, g.cancel = context.WithCancel(context.Background())
	return g
}

// ErrClosing 是核心正在退出，没有动登录状态。
var ErrClosing = locales.Err("errAccountsClosing")

// Enter 开始一个改登录状态的操作，做完调 leave。返回的 ctx 在 Close 开始时取消（context.Cause 是 ErrClosing）：还在等进程
// 退出的不再等，已经交给账号逻辑的照常做完。已经关上时是 ErrClosing。g 为 nil 时直接放行。
func (g *Gate) Enter(ctx context.Context) (_ context.Context, leave func(), _ error) {
	if g == nil {
		return ctx, func() {}, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stop.Err() != nil {
		return nil, nil, ErrClosing
	}
	g.busy.Add(1)
	ctx, cancel := context.WithCancelCause(ctx)
	unhook := context.AfterFunc(g.stop, func() { cancel(ErrClosing) })
	return ctx, func() {
		unhook()
		cancel(nil)
		g.busy.Done()
	}, nil
}

// StopContext 返回仅在 Gate.Close() 时取消的上下文（g 为 nil 时返回 context.Background()），
// 供不受单客户端断连影响的收尾/回滚逻辑在核心退出时提前中止耗时等待。
func (g *Gate) StopContext() context.Context {
	if g == nil {
		return context.Background()
	}
	return g.stop
}

// Close 关上闸门，等手上的操作都做完再返回。可以调多次。
func (g *Gate) Close() {
	g.mu.Lock()
	g.cancel()
	g.mu.Unlock()
	g.busy.Wait()
}

package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"sync"
)

// Mux 按方法名的前缀（比如 "conv."、"config."）把请求分给各处理器，自己也是一个 Handler：核心上挂的就是它。
// 断开时每个处理器都收到 Gone；全部处理器都闲着才算闲着。
type Mux struct {
	routes []route
}

type route struct {
	prefix string
	h      Handler
}

// Handle 把以 prefix 开头的方法交给 h。在 Serve 之前注册完；前缀有包含关系时长的优先。
func (m *Mux) Handle(prefix string, h Handler) {
	m.routes = append(m.routes, route{prefix, h})
}

// HandleAsync 同 Handle，只是这些请求各在自己的 goroutine 里跑、做完再答，不挡同一个客户端后面的请求（要等外部程序的慢请求用）。
// 应答的先后因此不一定和请求一样。
// 若 h 同时实现 ContextHandler，会为每个异步请求派生按连接跟踪的上下文，在客户端断开（Gone）或核心排空（Drain）时取消。
func (m *Mux) HandleAsync(prefix string, h Handler) {
	m.Handle(prefix, &async{Handler: h})
}

type async struct {
	Handler
	mu       sync.Mutex
	draining bool
	inFlight int
	nextID   uint64
	byClient map[*Client]map[uint64]context.CancelFunc
	wg       sync.WaitGroup
}

func (a *async) Request(c *Client, r Request) (any, error) {
	ch, withCtx := a.Handler.(ContextHandler)
	a.mu.Lock()
	if a.draining {
		a.mu.Unlock()
		if withCtx {
			return nil, context.Canceled
		}
		return a.call(c, r)
	}
	var (
		ctx    context.Context
		cancel context.CancelFunc
		reqID  uint64
	)
	if withCtx {
		if c != nil && c.Closed() {
			a.mu.Unlock()
			return nil, context.Canceled
		}
		ctx, cancel = context.WithCancel(context.Background())
		a.nextID++
		reqID = a.nextID
		if a.byClient == nil {
			a.byClient = map[*Client]map[uint64]context.CancelFunc{}
		}
		m := a.byClient[c]
		if m == nil {
			m = map[uint64]context.CancelFunc{}
			a.byClient[c] = m
		}
		m[reqID] = cancel
		// 先登记再复检 c.Closed()，与 serveClient 先 hangUp 再 Gone(c) 形成发布-检查屏障，
		// 避免已断连客户的请求漏取消并残留在 byClient 中。
		if c != nil && c.Closed() {
			delete(m, reqID)
			if len(m) == 0 {
				delete(a.byClient, c)
			}
			a.mu.Unlock()
			cancel()
			return nil, context.Canceled
		}
	}
	a.inFlight++
	a.wg.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.wg.Done()
		defer func() {
			a.mu.Lock()
			a.inFlight--
			if withCtx {
				if m := a.byClient[c]; m != nil {
					delete(m, reqID)
					if len(m) == 0 {
						delete(a.byClient, c)
					}
				}
			}
			a.mu.Unlock()
			if cancel != nil {
				cancel()
			}
		}()
		var result any
		var err error
		if withCtx {
			result, err = a.callContext(ctx, ch, c, r)
		} else {
			result, err = a.call(c, r)
		}
		if c != nil {
			c.Reply(r.ID, result, err)
		}
	}()
	return Later, nil
}

func (a *async) call(c *Client, r Request) (result any, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("%s panic: %v\n%s", r.Method, p, debug.Stack())
			result, err = nil, fmt.Errorf("核心处理 %s 时出错：%v", r.Method, p)
		}
	}()
	return a.Handler.Request(c, r)
}

func (a *async) callContext(ctx context.Context, ch ContextHandler, c *Client, r Request) (result any, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("%s panic: %v\n%s", r.Method, p, debug.Stack())
			result, err = nil, fmt.Errorf("核心处理 %s 时出错：%v", r.Method, p)
		}
	}()
	return ch.RequestContext(ctx, c, r)
}

func (a *async) Gone(c *Client) {
	if c != nil {
		a.mu.Lock()
		m := a.byClient[c]
		delete(a.byClient, c)
		var cancels []context.CancelFunc
		for _, fn := range m {
			cancels = append(cancels, fn)
		}
		a.mu.Unlock()
		for _, fn := range cancels {
			fn()
		}
	}
	a.Handler.Gone(c)
}

func (a *async) Idle() bool {
	a.mu.Lock()
	busy := a.inFlight > 0
	a.mu.Unlock()
	if busy {
		return false
	}
	return a.Handler.Idle()
}

func (m *Mux) Request(c *Client, r Request) (any, error) {
	var best *route
	for i, rt := range m.routes {
		if strings.HasPrefix(r.Method, rt.prefix) && (best == nil || len(rt.prefix) > len(best.prefix)) {
			best = &m.routes[i]
		}
	}
	if best == nil {
		return nil, errors.New("核心不认识的方法 " + r.Method)
	}
	return best.h.Request(c, r)
}

func (m *Mux) Gone(c *Client) {
	for _, rt := range m.routes {
		rt.h.Gone(c)
	}
}

// Release：交班时让各处理器放开它们接着的东西。
func (m *Mux) Release() {
	for _, rt := range m.routes {
		if r, ok := rt.h.(Releaser); ok {
			r.Release()
		}
	}
}

func (m *Mux) Idle() bool {
	for _, rt := range m.routes {
		if !rt.h.Idle() {
			return false
		}
	}
	return true
}

// Drain：退出前等各处理器手上的事做完。
func (m *Mux) Drain() {
	for _, rt := range m.routes {
		if d, ok := rt.h.(Drainer); ok {
			d.Drain()
		}
	}
}

// Drain：不再为新请求另起 goroutine，先取消所有在途上下文请求并让底层处理器收尾，再等所有在途异步请求做完。
func (a *async) Drain() {
	a.mu.Lock()
	a.draining = true
	var cancels []context.CancelFunc
	for _, m := range a.byClient {
		for _, fn := range m {
			cancels = append(cancels, fn)
		}
	}
	clear(a.byClient)
	a.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
	if d, ok := a.Handler.(Drainer); ok {
		d.Drain()
	}
	a.wg.Wait()
}

func (a *async) Release() {
	if r, ok := a.Handler.(Releaser); ok {
		r.Release()
	}
}

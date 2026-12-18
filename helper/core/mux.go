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
// 若 h 同时实现 ContextHandler，会为每个异步请求派生上下文，在客户端断开（Client.Context）或核心排空（Drain）时取消。
func (m *Mux) HandleAsync(prefix string, h Handler) {
	ch, _ := h.(ContextHandler)
	a := &async{Handler: h, ctxHandler: ch}
	a.base, a.stop = context.WithCancel(context.Background())
	m.Handle(prefix, a)
}

type async struct {
	Handler
	ctxHandler ContextHandler
	base       context.Context // 在途请求的上下文都从它派生，Drain 时取消
	stop       context.CancelFunc
	mu         sync.Mutex
	draining   bool
	inFlight   int
	wg         sync.WaitGroup
}

func (a *async) Request(c *Client, r Request) (any, error) {
	a.mu.Lock()
	if a.ctxHandler != nil && (a.draining || c.Context().Err() != nil) {
		a.mu.Unlock()
		return nil, context.Canceled
	}
	if a.draining {
		a.mu.Unlock()
		return a.call(a.base, c, r)
	}
	a.inFlight++
	a.wg.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.wg.Done()
		defer func() {
			a.mu.Lock()
			a.inFlight--
			a.mu.Unlock()
		}()
		ctx, cancel := context.WithCancel(a.base)
		defer cancel()
		defer context.AfterFunc(c.Context(), cancel)()
		result, err := a.call(ctx, c, r)
		if c != nil {
			c.Reply(r.ID, result, err)
		}
	}()
	return Later, nil
}

func (a *async) call(ctx context.Context, c *Client, r Request) (result any, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("%s panic: %v\n%s", r.Method, p, debug.Stack())
			result, err = nil, fmt.Errorf("核心处理 %s 时出错：%v", r.Method, p)
		}
	}()
	if a.ctxHandler != nil {
		return a.ctxHandler.RequestContext(ctx, c, r)
	}
	return a.Handler.Request(c, r)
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
	a.mu.Unlock()
	a.stop()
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

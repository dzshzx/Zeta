package main

import "sync"

// poster 在窗口就绪前按到达顺序暂存回调，就绪后排空队列并切换为直接转发。
type poster struct {
	mu       sync.Mutex
	target   func(func())
	pending  []func()
	draining bool
}

// post 投递一个在界面主线程执行的回调；忽略 nil，窗口未就绪或正在排空时先入队保序，就绪后在锁外直接转发。
func (p *poster) post(f func()) {
	if f == nil {
		return
	}
	p.mu.Lock()
	if p.target == nil || p.draining {
		p.pending = append(p.pending, f)
		p.mu.Unlock()
		return
	}
	target := p.target
	p.mu.Unlock()
	target(f)
}

// attach 绑定窗口的调度函数，并按原顺序分批在锁外排空已暂存及排空期间新到达的回调；忽略 nil 与重复绑定。
func (p *poster) attach(fn func(func())) {
	if fn == nil {
		return
	}
	p.mu.Lock()
	if p.target != nil {
		p.mu.Unlock()
		return
	}
	p.target = fn
	p.draining = true
	for len(p.pending) > 0 {
		batch := p.pending
		p.pending = nil
		p.mu.Unlock()
		for _, f := range batch {
			fn(f)
		}
		p.mu.Lock()
	}
	p.draining = false
	p.mu.Unlock()
}

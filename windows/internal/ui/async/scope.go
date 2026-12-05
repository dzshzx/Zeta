// Package async 提供绑定界面生命周期的异步作用域（Scope）与单飞请求槽（Slot）：
// 页面或弹窗关闭时自动取消关联的上下文并丢弃晚到的主线程回调；同一槽内发起新请求时自动取消旧请求，
// 并支持可取消的防抖等待。已提交的写/删操作可挂在父作用域上继续完成，仅用子作用域的 Alive 守卫详情页状态。
package async

import (
	"context"
	"sync"
	"time"
)

// Runner 在后台执行 work，并把返回的非 nil 回调交回主线程执行。
type Runner func(work func() func())

// FromRunPost 把常见的 (run, post) 一对调度函数适配为 Runner。
func FromRunPost(run, post func(func())) Runner {
	return func(work func() func()) {
		run(func() {
			if apply := work(); apply != nil {
				post(apply)
			}
		})
	}
}

// Scope 绑定一个页面、子页或弹窗的生命周期。关闭后取消其上下文及全部子作用域与槽，并丢弃未执行的主线程回调。
type Scope struct {
	runner Runner
	parent *Scope
	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	closed   bool
	children map[*Scope]struct{}
	slots    map[*Slot]struct{}
}

// NewScope 创建一个根作用域。
func NewScope(runner Runner) *Scope {
	ctx, cancel := context.WithCancel(context.Background())
	return &Scope{runner: runner, ctx: ctx, cancel: cancel}
}

// Child 派生一个子作用域，继承调度器并在父作用域关闭时自动级联关闭。
func (s *Scope) Child() *Scope {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		return &Scope{runner: s.runner, ctx: ctx, cancel: cancel, closed: true}
	}
	ctx, cancel := context.WithCancel(s.ctx)
	c := &Scope{runner: s.runner, parent: s, ctx: ctx, cancel: cancel}
	if s.children == nil {
		s.children = map[*Scope]struct{}{}
	}
	s.children[c] = struct{}{}
	s.mu.Unlock()
	return c
}

// Alive 报告作用域是否尚未关闭。nil 接收者返回 false。
func (s *Scope) Alive() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	alive := !s.closed
	s.mu.Unlock()
	return alive
}

// Close 关闭作用域（幂等，nil 安全），取消关联上下文、级联关闭子作用域并取消所有槽。
func (s *Scope) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	children := s.children
	slots := s.slots
	s.children, s.slots = nil, nil
	parent := s.parent
	s.parent = nil
	s.mu.Unlock()

	s.cancel()
	if parent != nil {
		parent.mu.Lock()
		delete(parent.children, s)
		parent.mu.Unlock()
	}
	for sl := range slots {
		sl.Cancel()
	}
	for c := range children {
		c.Close()
	}
}

// Go 在作用域内执行一次异步任务；作用域关闭后取消其上下文并丢弃回调。
func (s *Scope) Go(work func(ctx context.Context) func()) {
	s.GoTimeout(0, work)
}

// GoTimeout 在作用域内执行一次带超时的异步任务；超时仅取消本次工作上下文，不丢弃回调。
func (s *Scope) GoTimeout(timeout time.Duration, work func(ctx context.Context) func()) {
	if !s.Alive() || s.runner == nil {
		return
	}
	s.runner(func() func() {
		ctx := s.ctx
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		apply := work(ctx)
		if apply == nil {
			return nil
		}
		return func() {
			if s.Alive() {
				apply()
			}
		}
	})
}

// Slot 创建一个绑定在此作用域上的单飞请求槽。
func (s *Scope) Slot() *Slot {
	if s == nil {
		return nil
	}
	sl := &Slot{scope: s}
	s.mu.Lock()
	if !s.closed {
		if s.slots == nil {
			s.slots = map[*Slot]struct{}{}
		}
		s.slots[sl] = struct{}{}
	}
	s.mu.Unlock()
	return sl
}

// Slot 是单飞异步请求槽：同一槽发起新请求时自动取消旧请求的上下文，并丢弃旧请求的晚到回调。
type Slot struct {
	scope *Scope
	// Wait 可选，替换防抖等待以便测试确定性控制；返回 false 表示已取消，跳过后续执行。
	Wait func(ctx context.Context, d time.Duration) bool

	mu     sync.Mutex
	gen    uint64
	cancel context.CancelFunc
}

// Go 在槽内发起一次异步请求，自动取消同槽的旧请求。
func (sl *Slot) Go(work func(ctx context.Context) func()) {
	sl.GoTimeout(0, work)
}

// GoTimeout 在槽内发起一次带超时的异步请求；超时仅作用于 work 的 ctx，不丢弃回调。
func (sl *Slot) GoTimeout(timeout time.Duration, work func(ctx context.Context) func()) {
	if sl == nil || sl.scope == nil || sl.scope.runner == nil {
		return
	}
	ctx, gen, cancel, ok := sl.start()
	if !ok {
		return
	}
	sl.scope.runner(func() func() {
		defer cancel()
		wctx := ctx
		if timeout > 0 {
			var wcancel context.CancelFunc
			wctx, wcancel = context.WithTimeout(ctx, timeout)
			defer wcancel()
		}
		apply := work(wctx)
		if apply == nil {
			return nil
		}
		return func() {
			if sl.isCurrent(gen) {
				apply()
			}
		}
	})
}

// Debounce 在等待 delay 后发起请求；等待期间若槽收到新请求或作用域关闭，则立即唤醒并跳过 work。
func (sl *Slot) Debounce(delay time.Duration, work func(ctx context.Context) func()) {
	if sl == nil || sl.scope == nil || sl.scope.runner == nil {
		return
	}
	ctx, gen, cancel, ok := sl.start()
	if !ok {
		return
	}
	wait := sl.Wait
	sl.scope.runner(func() func() {
		defer cancel()
		if wait != nil {
			if !wait(ctx, delay) || ctx.Err() != nil {
				return nil
			}
		} else if delay > 0 {
			if !waitTimer(ctx, delay) || ctx.Err() != nil {
				return nil
			}
		}
		apply := work(ctx)
		if apply == nil {
			return nil
		}
		return func() {
			if sl.isCurrent(gen) {
				apply()
			}
		}
	})
}

// Cancel 取消槽内当前在途请求，并使其晚到回调失效。nil 安全。
func (sl *Slot) Cancel() {
	if sl == nil {
		return
	}
	sl.mu.Lock()
	sl.gen++
	prev := sl.cancel
	sl.cancel = nil
	sl.mu.Unlock()
	if prev != nil {
		prev()
	}
}

// Pin 记下槽的当前代数，返回判定函数：在此槽发起新请求、被取消或所属作用域关闭前返回 true。
// 适用于与槽互斥但不随槽取消的已提交写操作。
func (sl *Slot) Pin() func() bool {
	if sl == nil || !sl.scope.Alive() {
		return func() bool { return false }
	}
	sl.mu.Lock()
	gen := sl.gen
	sl.mu.Unlock()
	return func() bool { return sl.isCurrent(gen) }
}

// Begin 为外部自定义调度器（如 hub.RunChatThen）开启一次槽占用：取消旧请求并返回新 ctx、有效判定与释放函数。
func (sl *Slot) Begin() (ctx context.Context, current func() bool, release func()) {
	ctx, gen, cancel, ok := sl.start()
	if !ok {
		c, done := context.WithCancel(context.Background())
		done()
		return c, func() bool { return false }, func() {}
	}
	return ctx, func() bool { return sl.isCurrent(gen) }, cancel
}

func (sl *Slot) start() (context.Context, uint64, context.CancelFunc, bool) {
	if sl == nil || !sl.scope.Alive() {
		return nil, 0, nil, false
	}
	sl.mu.Lock()
	sl.gen++
	gen := sl.gen
	prev := sl.cancel
	ctx, cancel := context.WithCancel(sl.scope.ctx)
	sl.cancel = cancel
	sl.mu.Unlock()
	if prev != nil {
		prev()
	}
	if !sl.scope.Alive() {
		cancel()
		return nil, 0, nil, false
	}
	return ctx, gen, cancel, true
}

func (sl *Slot) isCurrent(gen uint64) bool {
	if sl == nil || !sl.scope.Alive() {
		return false
	}
	sl.mu.Lock()
	ok := sl.gen == gen
	sl.mu.Unlock()
	return ok
}

func waitTimer(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

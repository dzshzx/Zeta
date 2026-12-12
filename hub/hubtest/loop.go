package hubtest

import "sync"

// LoopT 是 Loop 要用的那部分 testing.TB。
type LoopT interface {
	Helper()
	Cleanup(func())
	FailNow()
}

// Loop 用独立的 goroutine 扮手机核心、桌面窗口的主线程：交来的函数按先后一个个跑，测试结束时停掉。
type Loop struct {
	t      LoopT
	mu     sync.Mutex
	closed bool
	fns    chan func()
}

func NewLoop(t LoopT) *Loop {
	t.Helper()
	l := &Loop{t: t, fns: make(chan func(), 256)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for fn := range l.fns {
			fn()
		}
	}()
	t.Cleanup(func() {
		l.mu.Lock()
		l.closed = true
		close(l.fns)
		l.mu.Unlock()
		<-done
	})
	return l
}

// Post 把 fn 排进主线程的队列；已经停掉时丢开。
func (l *Loop) Post(fn func()) { l.post(fn) }

func (l *Loop) post(fn func()) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	l.fns <- fn
	return true
}

// Do 在主线程上跑 fn 并等它跑完。fn 里可以用 t.Fatal：它只结束 fn 自己的 goroutine，这边随后让测试停下，
// 主线程继续跑，收尾不会卡住。
func (l *Loop) Do(fn func()) {
	l.t.Helper()
	ran := make(chan struct{})
	finished := false
	if !l.post(func() {
		go func() {
			defer close(ran)
			fn()
			finished = true
		}()
		<-ran
	}) {
		return
	}
	<-ran
	if !finished {
		l.t.FailNow()
	}
}

package async

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// queuedRunner 收集后台任务与主线程回调，供测试按任意顺序确定性驱动。
type queuedRunner struct {
	mu      sync.Mutex
	works   []func()
	applies []func()
}

func (q *queuedRunner) runner() Runner {
	return FromRunPost(
		func(fn func()) {
			q.mu.Lock()
			q.works = append(q.works, fn)
			q.mu.Unlock()
		},
		func(fn func()) {
			q.mu.Lock()
			q.applies = append(q.applies, fn)
			q.mu.Unlock()
		},
	)
}

func (q *queuedRunner) drainApplies() {
	for {
		q.mu.Lock()
		if len(q.applies) == 0 {
			q.mu.Unlock()
			return
		}
		fn := q.applies[0]
		q.applies = q.applies[1:]
		q.mu.Unlock()
		fn()
	}
}

func TestSlotSingleFlightCancelsPreviousAndDropsLateCallback(t *testing.T) {
	var wg sync.WaitGroup
	applies := make(chan func(), 4)
	sc := NewScope(FromRunPost(
		func(fn func()) { wg.Go(fn) },
		func(fn func()) { applies <- fn },
	))
	defer sc.Close()

	sl := sc.Slot()
	firstStarted := make(chan struct{})
	firstCtxCanceled := make(chan struct{})
	releaseFirst := make(chan struct{})

	var applied []string
	sl.Go(func(ctx context.Context) func() {
		close(firstStarted)
		<-ctx.Done()
		close(firstCtxCanceled)
		<-releaseFirst
		return func() { applied = append(applied, "first") }
	})
	<-firstStarted

	// 同槽发起第二次请求：应立刻取消第一次的 ctx
	sl.Go(func(ctx context.Context) func() {
		if ctx.Err() != nil {
			t.Errorf("新请求的 ctx 不应已取消: %v", ctx.Err())
		}
		return func() { applied = append(applied, "second") }
	})

	<-firstCtxCanceled
	(<-applies)() // 第二次回调先到并生效

	close(releaseFirst)
	(<-applies)() // 第一次回调晚到，应被丢弃
	wg.Wait()

	if len(applied) != 1 || applied[0] != "second" {
		t.Fatalf("applied = %v, want [second]", applied)
	}
}

func TestScopeCloseCancelsContextAndDropsQueuedCallback(t *testing.T) {
	var wg sync.WaitGroup
	applies := make(chan func(), 4)
	sc := NewScope(FromRunPost(
		func(fn func()) { wg.Go(fn) },
		func(fn func()) { applies <- fn },
	))
	sl := sc.Slot()

	started := make(chan struct{})
	canceled := make(chan struct{})
	var called atomic.Bool

	// 任务 1：已在后台返回、回调排队待主线程执行
	sl2 := sc.Slot()
	sl2.Go(func(ctx context.Context) func() {
		return func() { called.Store(true) }
	})
	queuedApply := <-applies

	// 任务 2：正在后台运行
	sl.Go(func(ctx context.Context) func() {
		close(started)
		<-ctx.Done()
		close(canceled)
		return func() { called.Store(true) }
	})
	<-started

	sc.Close()
	<-canceled
	wg.Wait()

	// 执行关闭前已排队的回调与关闭后排队的回调，均应被丢弃
	queuedApply()
	close(applies)
	for fn := range applies {
		fn()
	}

	if sc.Alive() {
		t.Fatal("Close 后 Alive 应为 false")
	}
	if called.Load() {
		t.Fatal("Close 后回调不应被执行")
	}

	// 关闭后再发起的新请求应直接忽略
	var ran atomic.Bool
	sl.Go(func(ctx context.Context) func() {
		ran.Store(true)
		return nil
	})
	sc.Go(func(ctx context.Context) func() {
		ran.Store(true)
		return nil
	})
	if ran.Load() {
		t.Fatal("已关闭的 Scope 不应启动新任务")
	}
}

func TestSlotDebounceCancelsPendingWait(t *testing.T) {
	var wg sync.WaitGroup
	applies := make(chan func(), 4)
	sc := NewScope(FromRunPost(
		func(fn func()) { wg.Go(fn) },
		func(fn func()) { applies <- fn },
	))
	defer sc.Close()

	sl := sc.Slot()
	firstWaiting := make(chan struct{})
	firstWaitCanceled := make(chan struct{})
	secondWaitRelease := make(chan struct{})
	var waitCalls atomic.Int32
	sl.wait = func(ctx context.Context, _ time.Duration) bool {
		if waitCalls.Add(1) == 1 {
			close(firstWaiting)
			<-ctx.Done()
			close(firstWaitCanceled)
			return false
		}
		<-secondWaitRelease
		return ctx.Err() == nil
	}

	var mu sync.Mutex
	var worked []string
	var applied []string

	sl.Debounce(time.Hour, func(ctx context.Context) func() {
		mu.Lock()
		worked = append(worked, "old")
		mu.Unlock()
		return func() { applied = append(applied, "old") }
	})
	<-firstWaiting

	// 防抖期间发起新请求：旧等待应立刻被 ctx 取消，绝不执行 old 的 work
	sl.Debounce(time.Hour, func(ctx context.Context) func() {
		mu.Lock()
		worked = append(worked, "new")
		mu.Unlock()
		return func() { applied = append(applied, "new") }
	})
	<-firstWaitCanceled
	close(secondWaitRelease)
	(<-applies)()
	wg.Wait()

	mu.Lock()
	gotWorked := append([]string(nil), worked...)
	mu.Unlock()
	if len(gotWorked) != 1 || gotWorked[0] != "new" {
		t.Fatalf("worked = %v, want [new]", gotWorked)
	}
	if len(applied) != 1 || applied[0] != "new" {
		t.Fatalf("applied = %v, want [new]", applied)
	}
}

func TestParentChildScopeIsolationAndCascade(t *testing.T) {
	var q queuedRunner
	parent := NewScope(q.runner())
	child := parent.Child()
	childSlot := child.Slot()

	var childReadApplied, parentWriteCompleted, detailTouched bool
	var writeCtxErr error

	// 子页只读加载挂在 child 上
	childSlot.Go(func(ctx context.Context) func() {
		return func() { childReadApplied = true }
	})

	// 已提交写操作挂在 parent 上，仅用 child.Alive() 守卫详情页状态
	stay := child
	parent.Go(func(ctx context.Context) func() {
		writeCtxErr = ctx.Err()
		return func() {
			parentWriteCompleted = true
			if stay.Alive() {
				detailTouched = true
			}
		}
	})

	// 关闭子页：子页只读被取消、回调丢弃；父作用域写操作不受影响继续完成，且不触碰已关闭详情页
	child.Close()
	if child.Alive() || !parent.Alive() {
		t.Fatalf("child.Alive=%v parent.Alive=%v, want false/true", child.Alive(), parent.Alive())
	}

	for _, w := range q.works {
		w()
	}
	q.drainApplies()

	if childReadApplied {
		t.Fatal("子页关闭后其只读回调应被丢弃")
	}
	if writeCtxErr != nil || !parentWriteCompleted {
		t.Fatalf("父作用域写操作应正常完成: err=%v completed=%v", writeCtxErr, parentWriteCompleted)
	}
	if detailTouched {
		t.Fatal("详情页关闭后写操作不应再触碰详情页字段")
	}

	// 父作用域关闭时级联关闭尚未关闭的子作用域
	child2 := parent.Child()
	if !child2.Alive() {
		t.Fatal("child2 初始应存活")
	}
	parent.Close()
	if child2.Alive() {
		t.Fatal("父作用域关闭后 child2 应级联关闭")
	}
	if parent.Child().Alive() {
		t.Fatal("从已关闭的父作用域派生的子作用域应立即为关闭态")
	}
}

func TestTimeoutDoesNotDropCallback(t *testing.T) {
	var gotErr error
	sc := NewScope(FromRunPost(func(fn func()) { fn() }, func(fn func()) { fn() }))
	defer sc.Close()

	sl := sc.Slot()
	sl.GoTimeout(time.Nanosecond, func(ctx context.Context) func() {
		<-ctx.Done()
		err := ctx.Err()
		return func() { gotErr = err }
	})
	if !errors.Is(gotErr, context.DeadlineExceeded) {
		t.Fatalf("超时错误应正常送达回调，got %v", gotErr)
	}
}

func TestSlotPinAndBegin(t *testing.T) {
	sc := NewScope(nil)
	sl := sc.Slot()

	pinned := sl.Pin()
	if !pinned() {
		t.Fatal("初始 Pin 应有效")
	}

	ctx1, cur1, rel1 := sl.Begin()
	defer rel1()
	if pinned() {
		t.Fatal("Begin 后旧 Pin 应失效")
	}
	if !cur1() || ctx1.Err() != nil {
		t.Fatal("Begin 返回的第一次占用应有效")
	}

	ctx2, cur2, rel2 := sl.Begin()
	defer rel2()
	if cur1() || ctx1.Err() == nil {
		t.Fatal("第二次 Begin 应取消第一次 ctx 并使其失效")
	}
	if !cur2() || ctx2.Err() != nil {
		t.Fatal("第二次 Begin 应有效")
	}

	sl.Cancel()
	if cur2() || ctx2.Err() == nil {
		t.Fatal("Cancel 后第二次 Begin 应失效")
	}

	sc.Close()
	ctx3, cur3, rel3 := sl.Begin()
	defer rel3()
	if cur3() || ctx3.Err() == nil {
		t.Fatal("Scope 关闭后 Begin 应返回已失效状态")
	}
}

func TestConcurrentCloseAndSlotOperations(t *testing.T) {
	var wg sync.WaitGroup
	sc := NewScope(FromRunPost(
		func(fn func()) { wg.Go(fn) },
		func(fn func()) { fn() },
	))
	child := sc.Child()
	sl := child.Slot()

	for range 16 {
		wg.Go(func() {
			sl.Go(func(ctx context.Context) func() {
				return func() {}
			})
		})
	}
	wg.Go(func() { child.Close() })
	wg.Go(func() { sc.Close() })
	wg.Wait()
}

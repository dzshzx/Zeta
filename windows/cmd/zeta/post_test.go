package main

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPosterQueuesBeforeAttachAndIgnoresNil(t *testing.T) {
	var p poster
	var got []int

	p.post(nil)
	p.post(func() { got = append(got, 1) })
	p.post(nil)
	p.post(func() { got = append(got, 2) })
	p.post(func() { got = append(got, 3) })

	if len(got) != 0 {
		t.Fatalf("got callbacks before attach: %v", got)
	}

	p.attach(func(f func()) { f() })
	if !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("after attach got %v, want [1 2 3]", got)
	}

	p.post(nil)
	p.post(func() { got = append(got, 4) })
	if !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Fatalf("after direct post got %v, want [1 2 3 4]", got)
	}
}

func TestPosterReentrantAndConcurrentDuringDrain(t *testing.T) {
	var p poster
	var mu sync.Mutex
	var got []int
	record := func(v int) {
		mu.Lock()
		got = append(got, v)
		mu.Unlock()
	}

	inSecond := make(chan struct{})
	releaseSecond := make(chan struct{})

	// 回调 1 在排空途中重入投递 3；回调 2 阻塞时，外部 goroutine 并发投递 4。
	// 两路新投递都必须排在 2 之后按 FIFO 执行，且不因锁重入死锁。
	p.post(func() {
		record(1)
		p.post(func() { record(3) })
	})
	p.post(func() {
		record(2)
		close(inSecond)
		<-releaseSecond
	})

	attachDone := make(chan struct{})
	go func() {
		p.attach(func(f func()) { f() })
		close(attachDone)
	}()

	<-inSecond
	postFourDone := make(chan struct{})
	go func() {
		p.post(func() { record(4) })
		close(postFourDone)
	}()
	<-postFourDone
	close(releaseSecond)
	<-attachDone

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Fatalf("got %v, want [1 2 3 4]", got)
	}
}

func TestPosterConcurrentStress(t *testing.T) {
	const workers = 32
	const perWorker = 100

	var p poster
	var mu sync.Mutex
	seen := make([][]int, workers)
	var wg sync.WaitGroup
	wg.Add(workers * perWorker)

	dispatch := func(f func()) {
		f()
		wg.Done()
	}

	var ready atomic.Int32
	halfReady := make(chan struct{})
	var once sync.Once

	var senders sync.WaitGroup
	for g := range workers {
		senders.Add(1)
		go func(id int) {
			defer senders.Done()
			for seq := range perWorker {
				p.post(func() {
					mu.Lock()
					seen[id] = append(seen[id], seq)
					mu.Unlock()
				})
				if seq == perWorker/2 && ready.Add(1) == workers/2 {
					once.Do(func() { close(halfReady) })
				}
			}
		}(g)
	}

	<-halfReady
	p.attach(dispatch)
	senders.Wait()
	wg.Wait()

	verifyWorkerOrder(t, seen, workers, perWorker)
}

func verifyWorkerOrder(t *testing.T, seen [][]int, workers, perWorker int) {
	t.Helper()
	want := make([]int, perWorker)
	for i := range want {
		want[i] = i
	}
	for id := range workers {
		if !slices.Equal(seen[id], want) {
			t.Fatalf("worker %d got %d items (first few: %v), want 0..%d", id, len(seen[id]), seen[id], perWorker-1)
		}
	}
}

func TestPosterAttachBoundaries(t *testing.T) {
	var p poster
	var first, second []int

	p.attach(nil)
	p.post(func() { first = append(first, 1) })
	if len(first) != 0 {
		t.Fatalf("attach(nil) must not drain: %v", first)
	}

	p.attach(func(f func()) { f() })
	p.attach(func(f func()) {
		second = append(second, 99)
		f()
	})
	p.attach(nil)
	p.post(func() { first = append(first, 2) })

	if !slices.Equal(first, []int{1, 2}) || len(second) != 0 {
		t.Fatalf("first=%v second=%v, want first=[1 2] second=[]", first, second)
	}

	// 并发竞态调用 attach 时，所有回调仅会由胜出方精确投递一次
	var racePoster poster
	var total atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			racePoster.attach(func(f func()) { f() })
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			racePoster.post(func() { total.Add(1) })
		}()
	}
	wg.Wait()
	if got := total.Load(); got != 8 {
		t.Fatalf("concurrent attach delivered %d callbacks, want 8", got)
	}
}

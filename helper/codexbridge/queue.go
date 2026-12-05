package codexbridge

import "sync"

// eventQueue 是无界先进先出队列，由单个 goroutine 按入队先后逐条执行。
// 入队永不阻塞调用方，确保 stdin/JSON-RPC 读循环与阻塞 RPC 之间不会互相卡死。
type eventQueue struct {
	mu      sync.Mutex
	cond    *sync.Cond
	items   []func()
	running bool
	closed  bool
	done    chan struct{}
}

func newEventQueue() *eventQueue {
	q := &eventQueue{done: make(chan struct{})}
	q.cond = sync.NewCond(&q.mu)
	go q.loop()
	return q
}

func (q *eventQueue) loop() {
	defer close(q.done)
	for {
		q.mu.Lock()
		q.running = false
		for len(q.items) == 0 && !q.closed {
			q.cond.Wait()
		}
		if len(q.items) == 0 && q.closed {
			q.mu.Unlock()
			return
		}
		batch := q.items
		q.items = nil
		q.running = true
		q.mu.Unlock()

		for _, fn := range batch {
			fn()
		}
	}
}

func (q *eventQueue) post(fn func()) bool {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return false
	}
	q.items = append(q.items, fn)
	q.cond.Signal()
	q.mu.Unlock()
	return true
}

func (q *eventQueue) do(fn func()) bool {
	done := make(chan struct{})
	if !q.post(func() {
		defer close(done)
		fn()
	}) {
		return false
	}
	select {
	case <-done:
		return true
	case <-q.done:
		return false
	}
}

func (q *eventQueue) barrier() <-chan struct{} {
	q.mu.Lock()
	if q.closed || (len(q.items) == 0 && !q.running) {
		q.mu.Unlock()
		return nil
	}
	ch := make(chan struct{})
	q.items = append(q.items, func() { close(ch) })
	q.cond.Signal()
	q.mu.Unlock()
	return ch
}

func (q *eventQueue) close() {
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		q.cond.Broadcast()
	}
	q.mu.Unlock()
	<-q.done
}

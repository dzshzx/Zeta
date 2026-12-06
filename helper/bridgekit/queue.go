// Package bridgekit 提供 agybridge 与 codexbridge 共用的协议桥接内核：
// 串行事件队列、双向 JSON-RPC stdio 传输（含超时、迟到应答回收与进程组优雅强杀）、
// TurnStream 块帧合成器与 structuredPatch 包装、标准 stream-json 运行时与入站/提示骨架、
// Unix 套接字手机工具 MCP 中继（含 mcp-sock）与通用选项解析。
package bridgekit

import "sync"

// EventQueue 是无界先进先出队列，由单个 goroutine 按入队先后逐条执行。
// 入队永不阻塞调用方，确保 stdin/RPC 读循环与阻塞 RPC 之间不会互相卡死。
type EventQueue struct {
	mu      sync.Mutex
	cond    *sync.Cond
	items   []func()
	running bool
	closed  bool
	done    chan struct{}
}

// NewEventQueue 创建并启动一个串行事件队列。
func NewEventQueue() *EventQueue {
	q := &EventQueue{done: make(chan struct{})}
	q.cond = sync.NewCond(&q.mu)
	go q.loop()
	return q
}

func (q *EventQueue) loop() {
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

// Post 把 fn 放入队尾并立即返回；队列已关闭时返回 false。
func (q *EventQueue) Post(fn func()) bool {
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

// Do 把 fn 放入队尾并等它执行完；队列已关闭时返回 false。
func (q *EventQueue) Do(fn func()) bool {
	done := make(chan struct{})
	if !q.Post(func() {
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

// Barrier 在队列当前有待执行或执行中的任务时，在队尾挂一个栅栏并返回其完成通道；
// 队列空闲或已关闭时返回 nil。
func (q *EventQueue) Barrier() <-chan struct{} {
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

// Close 停止接收新任务，等已入队任务跑完后结束循环。
func (q *EventQueue) Close() {
	if q == nil {
		return
	}
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		q.cond.Broadcast()
	}
	q.mu.Unlock()
	<-q.done
}

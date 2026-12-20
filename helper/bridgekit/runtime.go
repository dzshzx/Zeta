package bridgekit

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// Runtime 是 agybridge 与 codexbridge 共用的协议运行时骨架：
// 双队列调度（Events / ConfigRPC）、标准输出写入、上下文附注与退出协调。
type Runtime struct {
	Ctx       context.Context
	Out       *Emitter
	Events    *EventQueue
	ConfigRPC *EventQueue
	Closing   atomic.Bool

	exitCh   chan int
	exitOnce sync.Once

	sessionID    string
	contextNotes []string
	nowFunc      func() time.Time
}

// NewRuntime 创建运行时骨架（尚未启动双队列，调用 StartQueues 后进入并发事件调度）。
func NewRuntime(ctx context.Context, stdout io.Writer) Runtime {
	if ctx == nil {
		ctx = context.Background()
	}
	return Runtime{
		Ctx:    ctx,
		Out:    NewEmitter(stdout),
		exitCh: make(chan int, 1),
	}
}

// StartQueues 启动 Events 与 ConfigRPC 两条串行事件队列。
func (r *Runtime) StartQueues() {
	if r.Events == nil {
		r.Events = NewEventQueue()
	}
	if r.ConfigRPC == nil {
		r.ConfigRPC = NewEventQueue()
	}
}

// CloseQueues 先关闭 ConfigRPC 再关闭 Events，确保已排队的配置任务收尾后再结束主事件循环。
func (r *Runtime) CloseQueues() {
	if r.ConfigRPC != nil {
		r.ConfigRPC.Close()
	}
	if r.Events != nil {
		r.Events.Close()
	}
}

// SessionID 返回当前会话 ID（应在事件循环上调用）。
func (r *Runtime) SessionID() string {
	return r.sessionID
}

// SetSessionID 设置当前会话 ID（应在事件循环上调用）。
func (r *Runtime) SetSessionID(sid string) {
	r.sessionID = sid
}

// AddContextNote 记录一条将在下一轮对话中前置注入的附加上下文（应在事件循环上调用）。
func (r *Runtime) AddContextNote(note string) {
	r.contextNotes = append(r.contextNotes, note)
}

// TakeContextNotes 取出并清空当前积攒的附加上下文（应在事件循环上调用）。
func (r *Runtime) TakeContextNotes() []string {
	notes := r.contextNotes
	r.contextNotes = nil
	return notes
}

// ResetContextNotes 清空附加上下文（应在事件循环上调用）。
func (r *Runtime) ResetContextNotes() {
	r.contextNotes = nil
}

// SetNowFunc 允许测试替换时钟来源。
func (r *Runtime) SetNowFunc(fn func() time.Time) {
	r.nowFunc = fn
}

// Now 返回当前时间。
func (r *Runtime) Now() time.Time {
	if r.nowFunc != nil {
		return r.nowFunc()
	}
	return time.Now()
}

// RunOnLoop 在主事件队列上同步执行 fn；未启动事件队列的单元测试直接同步执行。
func (r *Runtime) RunOnLoop(fn func()) bool {
	if r.Events == nil {
		fn()
		return true
	}
	return r.Events.Do(fn)
}

// PostToLoop 把 fn 投递到主事件队列；未启动事件队列的单元测试直接同步执行。
func (r *Runtime) PostToLoop(fn func()) bool {
	if r.Events == nil {
		fn()
		return true
	}
	return r.Events.Post(fn)
}

// PostConfigRPC 把需要发起后端配置 RPC 的任务投递到串行配置队列；未启动队列时直接执行。
func (r *Runtime) PostConfigRPC(fn func()) {
	if r.ConfigRPC == nil {
		fn()
		return
	}
	r.ConfigRPC.Post(fn)
}

// AfterConfigOnLoop 等配置队列上此前已排队的 RPC 完成后，回到主事件循环执行 fn；桥接正在关闭时跳过。
func (r *Runtime) AfterConfigOnLoop(fn func()) {
	r.PostConfigRPC(func() {
		r.RunOnLoop(func() {
			if r.Closing.Load() {
				return
			}
			fn()
		})
	})
}

// ConfigBarrier 在配置队列忙时返回一个屏障通道，空闲或未启动时返回 nil。
func (r *Runtime) ConfigBarrier() <-chan struct{} {
	if r.ConfigRPC == nil {
		return nil
	}
	return r.ConfigRPC.Barrier()
}

// WaitBarrier 等待配置屏障放行；若 backendDone 先关闭则返回 false。
func (r *Runtime) WaitBarrier(waitCh, backendDone <-chan struct{}) bool {
	if waitCh == nil {
		return true
	}
	select {
	case <-waitCh:
		return true
	case <-backendDone:
		return false
	}
}

// Emit 写出一条 JSON 帧，自动为 map[string]any 补齐 session_id（事件循环上调用）。
func (r *Runtime) Emit(v any) {
	if r.Out != nil {
		r.Out.Emit(r.sessionID, v)
	}
}

// EmitPromptCancel 收回弹给用户的确认 reqID；reason 非空时随通知带上。
func (r *Runtime) EmitPromptCancel(reqID, reason string) {
	ev := map[string]any{"type": "control_cancel_request", "request_id": reqID}
	if reason != "" {
		ev["reason"] = reason
	}
	r.Emit(ev)
}

// EmitRaw 写出原始 JSON 行（事件循环上调用）。
func (r *Runtime) EmitRaw(data []byte) {
	if r.Out != nil {
		r.Out.EmitRaw(data)
	}
}

// RequestExit 记录桥接退出码（只生效一次）。
func (r *Runtime) RequestExit(code int) {
	if r.exitCh == nil {
		return
	}
	r.exitOnce.Do(func() {
		r.exitCh <- code
	})
}

// WaitExit 等待正常退出请求、上下文取消或后端子进程退出，返回最终退出码。
func (r *Runtime) WaitExit(backendDone <-chan struct{}) int {
	var ctxDone <-chan struct{}
	if r.Ctx != nil {
		ctxDone = r.Ctx.Done()
	}
	select {
	case code := <-r.exitCh:
		return code
	case <-ctxDone:
		return 0
	case <-backendDone:
		if r.Closing.Load() {
			return <-r.exitCh
		}
		select {
		case code := <-r.exitCh:
			return code
		default:
			return 1
		}
	}
}

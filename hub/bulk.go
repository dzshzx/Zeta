package hub

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/host"
)

const (
	bulkIdle           = time.Minute
	fastGUITestTimeout = sessionproto.FastGUITestTimeout
)

var errBulkClosed = errors.New("bulk link closed")

type bulkLink struct {
	open   func() host.ChatLink
	idle   time.Duration
	onIdle func()

	mu     sync.Mutex
	link   host.ChatLink
	busy   int
	timer  *time.Timer
	gen    int
	closed bool
}

func (b *bulkLink) isBusy() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.busy > 0
}

// Call 见 host.ChatLink。没连上（不是核心答的出错，也不是时限到了）时连接丢掉，下次重新连。
// 已 Close 的实例直接返回错误，不再重连。
func (b *bulkLink) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, errBulkClosed
	}
	if b.link == nil {
		b.link = b.open()
	}
	link := b.link
	b.busy++
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.mu.Unlock()

	raw, err := link.Call(ctx, method, params)

	b.mu.Lock()
	b.busy--
	becameIdle := b.busy == 0
	if !b.closed {
		if _, replied := hostlink.ReplyCode(err); err != nil && ctx.Err() == nil && !replied && b.link == link {
			b.link = nil
			go link.Close()
		}
		if becameIdle && b.link != nil {
			b.gen++
			gen := b.gen
			b.timer = time.AfterFunc(b.idle, func() { b.closeIdle(gen) })
		}
	}
	onIdle := b.onIdle
	b.mu.Unlock()
	if becameIdle && onIdle != nil {
		onIdle()
	}
	return raw, err
}

func (b *bulkLink) closeIdle(gen int) {
	b.mu.Lock()
	link := b.link
	if b.gen != gen || b.busy > 0 {
		b.mu.Unlock()
		return
	}
	b.link, b.timer = nil, nil
	b.mu.Unlock()
	if link != nil {
		_ = link.Close()
	}
}

// closeIdleNow 仅在当前空闲时原子关闭底层连接（不置 closed 终态），供 away/silent 空闲回收使用。
func (b *bulkLink) closeIdleNow() {
	b.mu.Lock()
	if b.busy > 0 {
		b.mu.Unlock()
		return
	}
	link := b.link
	b.link = nil
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.mu.Unlock()
	if link != nil {
		_ = link.Close()
	}
}

// Close 关掉连接并标记为终态（设备删了、连法改了）。之后不再重连。
func (b *bulkLink) Close() {
	b.mu.Lock()
	b.closed = true
	link := b.link
	b.link = nil
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.mu.Unlock()
	if link != nil {
		_ = link.Close()
	}
}

// BulkCaller 返回通过设备 serve[bulk] 连接调用核心 RPC 的线程安全客户端。
// 仅限 Hub 主线程调用；设备离线或已删除时直接返回不可用原因，避免对零值 sshlink.Host 建链或在 h.bulks 残留脏键。
func (h *Hub) BulkCaller(backend string) (*coreapi.Client, error) {
	if !h.Usable(backend) {
		return nil, errors.New(h.Unavailable(backend))
	}
	return h.bulkCall(backend), nil
}

func newBulkCaller[Req, Res any](h *Hub, backend string, timeout time.Duration, call func(*coreapi.Client, context.Context, Req) (Res, error)) (func(context.Context, Req) (Res, error), error) {
	core, err := h.BulkCaller(backend)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, req Req) (Res, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return call(core, ctx, req)
	}, nil
}

// FastGUITestCaller 经 serve[bulk] 在后台调用远端主机的 system.test_fastgui。
// 须在 Hub 主线程通过 Hub.FastGUITestCaller 构造，之后可在后台 goroutine 并发安全调用，单次请求受 45s 超时约束。
type FastGUITestCaller func(ctx context.Context, req coreapi.FastGUITestRequest) (coreapi.FastGUITestResult, error)

// FastGUITestCaller 构造针对指定主机的 FastGUI 端点连通性测试线程安全调用器（经 serve[bulk] + 45s 超时）。
// 仅限 Hub 主线程调用；设备离线或已删除时返回不可用错误，不在 h.bulks 留下脏键。
func (h *Hub) FastGUITestCaller(backend string) (FastGUITestCaller, error) {
	return newBulkCaller(h, backend, fastGUITestTimeout, (*coreapi.Client).TestFastGUI)
}

func (h *Hub) bulkCall(backend string) *coreapi.Client {
	b := h.bulks[backend]
	if b == nil {
		x, _ := h.Host(backend)
		conn := h.conn
		b = &bulkLink{
			open: func() host.ChatLink { return conn.OpenBulk(x) },
			idle: h.bulkIdle,
			onIdle: func() {
				h.post(func() { h.reconcileHost(backend) })
			},
		}
		h.bulks[backend] = b
	}
	return coreapi.New(b)
}

func (h *Hub) bulkBusy(id string) bool {
	b := h.bulks[id]
	return b != nil && b.isBusy()
}

func (h *Hub) closeIdleBulk(id string) {
	if b := h.bulks[id]; b != nil {
		b.closeIdleNow()
	}
}

func (h *Hub) closeBulk(id string) {
	if b := h.bulks[id]; b != nil {
		delete(h.bulks, id)
		b.Close()
	}
}

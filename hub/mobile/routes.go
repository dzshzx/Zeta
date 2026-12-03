package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

// 强类型通用应答，替代散落的 map[string]string / map[string]bool。
type (
	// ErrorReply 是 Call 出错时的统一应答。
	ErrorReply struct {
		Error string `json:"error"`
	}
	// OKReply 是只报告成功与否的方法应答。
	OKReply struct {
		OK bool `json:"ok"`
	}
	// OpenReply 是 open、new、fork 的应答：立即带回预分配或已有的 conv_id，不阻塞等待远端 conv.open/conv.fork 完成。
	OpenReply struct {
		OK     bool   `json:"ok"`
		ConvID string `json:"conv_id,omitempty"`
	}
	// TextReply 是返回单段文本的方法应答（如 license、math.source）。
	TextReply struct {
		Text string `json:"text"`
	}
	// PathReply 是返回文件路径的方法应答（如 diag.export）。
	PathReply struct {
		Path string `json:"path"`
	}
)

// RegisteredMethods 返回所有已注册的核心桥方法名（按字典序排序），供契约测试与文档校验使用。
func RegisteredMethods() []string {
	return slices.Sorted(maps.Keys(routes))
}

// 方法表：每个领域在自己的文件里用 init 登记自己的方法（会话 sessions.go、设置 settings_*.go……），参数各自解，
// 不往一个共用的 switch 和参数结构里加。方法名不能重复，重了在 init 时 panic，测试一跑就报。
//
// 三种跑法：
//   - onLoop：在核心 goroutine 上跑（读写中枢都在这里），很快返回。
//   - inChat：对聊天页里的对话做的事，在后台做，没成的原因放进下一次 state 的 chat.failed。
//   - blocking：在调用方的线程上跑，可以等网络（Swift 在后台线程上调）；要碰中枢时自己 c.Do。
var routes = map[string]route{}

// convDo 是 inChat 的方法算出来、要对聊天页里的对话做的事。
type convDo = func(ctx context.Context, conv *chat.Conversation) error

type route struct {
	loop     func(c *Core, raw json.RawMessage) (any, error)
	chat     func(raw json.RawMessage) (convDo, error)
	blocking func(c *Core, raw json.RawMessage) (any, error)
	quiet    bool // 只读：跑完不算有变化（见 job.quiet）
	// awaitDone：聊天页上的这件事（chat）做完才回、没做成时回原因（见 runChatRoute）；不设的照旧排上就回、没做成只进 chat.failed
	awaitDone bool
}

func register(name string, r route) {
	if _, dup := routes[name]; dup {
		panic("mobile: method registered twice: " + name)
	}
	routes[name] = r
}

// onLoop 登记一个在核心 goroutine 上跑的方法，参数解成 P。
func onLoop[P any](name string, f func(c *Core, p P) (any, error)) {
	register(name, route{loop: func(c *Core, raw json.RawMessage) (any, error) {
		p, err := decode[P](raw)
		if err != nil {
			return nil, err
		}
		return f(c, p)
	}})
}

// reading 同 onLoop，只是只读、不算有变化。
func reading[P any](name string, f func(c *Core, p P) (any, error)) {
	onLoop(name, f)
	r := routes[name]
	r.quiet = true
	routes[name] = r
}

// awaitingDone 让 inChat 方法 name 做完才回（见 route.awaitDone）。只给调用方在后台线程上等的方法用：
// Android 的 chat.send 走 HubConversationBridge 的 submitRpc（后台线程、有超时）；iOS 在主线程上调的方法不要设。
func awaitingDone(name string) {
	r := routes[name]
	r.awaitDone = true
	routes[name] = r
}

// inChat 登记一个对聊天页里的对话做的事：f 由参数算出要做的事，返回 nil 是什么都不做（比如空消息）。
// 参数带 conv_id 时改对那个编号的活跃对话做（不在聊天页上的对话用它，聊天窗格不换），出错直接交回调用方。
func inChat[P any](name string, f func(p P) (convDo, error)) {
	register(name, route{chat: func(raw json.RawMessage) (convDo, error) {
		p, err := decode[P](raw)
		if err != nil {
			return nil, err
		}
		return f(p)
	}})
}

// convIDOf 取 inChat 方法参数里的 conv_id；没有或解不出时为空。
func convIDOf(raw json.RawMessage) string {
	var ref struct {
		ConvID string `json:"conv_id"`
	}
	if json.Unmarshal(raw, &ref) != nil {
		return ""
	}
	return ref.ConvID
}

// blocking 登记一个在调用方线程上跑、可以等的方法。
func blocking[P any](name string, f func(c *Core, p P) (any, error)) {
	register(name, route{blocking: func(c *Core, raw json.RawMessage) (any, error) {
		p, err := decode[P](raw)
		if err != nil {
			return nil, err
		}
		return f(c, p)
	}})
}

// convBlocking 登记一个对聊天页里打开成的对话做的请求：在调用方线程上等结果，最多 timeout。
func convBlocking[P any](name string, timeout time.Duration, f func(ctx context.Context, conv *chat.Conversation, p P) (any, error)) {
	blocking(name, func(c *Core, p P) (any, error) {
		conv, err := c.chatConv()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		return f(ctx, conv, p)
	})
}

func decode[P any](raw json.RawMessage) (P, error) {
	var p P
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("params are not a JSON object: %w", err)
	}
	return p, nil
}

// none 是没有参数的方法的参数。
type none struct{}

// dispatchWith 按方法表跑 method，并在完成时把 (result, err) 交给 deliver。
// 对 onLoop/reading 及已就绪的 inChat 方法，deliver 在核心 goroutine 上当场调用，严格早于本批结束的 changed 通知和后续推送。
func (c *Core) dispatchWith(method string, raw json.RawMessage, deliver func(any, error)) {
	r, found := routes[method]
	if !found {
		deliver(nil, fmt.Errorf("%w: %s", errUnknown, method))
		return
	}
	if r.blocking != nil {
		res, err := r.blocking(c, raw)
		deliver(res, err)
		return
	}
	if r.chat != nil {
		do, err := r.chat(raw)
		if err != nil || do == nil {
			deliver(ok, err)
			return
		}
		if id := convIDOf(raw); id != "" {
			_, err := c.await(func(done func(error)) { c.hub.RunOnConv(id, do, done) })
			deliver(ok, err)
			return
		}
		c.runChatRoute(do, r.awaitDone, deliver)
		return
	}
	ran := false
	if p := c.wait(func() {
		ran = true
		res, err := r.loop(c, raw)
		deliver(res, err)
	}, r.quiet); p != nil {
		deliver(nil, fmt.Errorf("internal panic: %v", p))
		return
	}
	if !ran {
		deliver(nil, nil)
	}
}

type chatReadyResult struct {
	conv *chat.Conversation
	err  error
}

// awaitChatReady 在核心 goroutine 上等待当前聊天窗格对话就绪（正在打开或分支时在调用方线程上等至 OpenTimeout）。
// 若当场就绪（或已出错），onSync 在核心 goroutine 上同步调用；handled 为真表示已由 onSync 交付结果。
func (c *Core) awaitChatReady(
	quiet bool,
	onLoopReady func(conv *chat.Conversation) error,
	onSync func(conv *chat.Conversation, err error),
	closedErr error,
) (*chat.Conversation, error, bool) {
	ch := make(chan chatReadyResult, 1)
	started := false
	syncDone := false
	var timedOut atomic.Bool
	panicked := c.wait(func() {
		started = true
		c.hub.WaitChatReady(func(conv *chat.Conversation, err error) {
			if timedOut.Load() {
				return
			}
			if err == nil && conv != nil && onLoopReady != nil {
				err = onLoopReady(conv)
			}
			select {
			case ch <- chatReadyResult{conv: conv, err: err}:
			default:
			}
		})
		if onSync != nil {
			select {
			case r := <-ch:
				syncDone = true
				onSync(r.conv, r.err)
			default:
			}
		}
	}, quiet)
	if panicked != nil {
		return nil, fmt.Errorf("internal panic: %v", panicked), false
	}
	if !started {
		return nil, closedErr, false
	}
	if syncDone {
		return nil, nil, true
	}
	timer := time.NewTimer(chat.OpenTimeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.conv, r.err, false
	case <-c.loopDone:
		select {
		case r := <-ch:
			return r.conv, r.err, false
		default:
			return nil, closedErr, false
		}
	case <-timer.C:
		timedOut.Store(true)
		select {
		case r := <-ch:
			return r.conv, r.err, false
		default:
			return nil, locales.Err(locales.MobileChatNotOpen), false
		}
	}
}

// runChatRoute 对聊天窗格里的对话做 do（等它打开好）。默认排上就回成功，没做成的原因进 chat.failed；[route.awaitDone] 的
// （chat.send）在调用方的线程上等 do 做完才回，没做成时调用方拿到原因：对话断线、正在重连时发的消息被拒
// （chat.errNotConnected），Android 的输入框靠这个错误把字放回去，先回成功的话消息就丢了。原因同时照旧进 chat.failed。
func (c *Core) runChatRoute(do convDo, wait bool, deliver func(any, error)) {
	done := make(chan error, 1)
	var waiting atomic.Bool
	_, err, handled := c.awaitChatReady(
		false,
		func(conv *chat.Conversation) error {
			if cur := c.hub.Chat(); cur == nil || cur.Conv != conv {
				return locales.Err(locales.MobileChatNotOpen)
			}
			c.problem = ""
			if !wait {
				c.hub.RunChat(do, func(err error) { c.problem = locales.ErrorText(err) })
				return nil
			}
			waiting.Store(true)
			c.hub.RunChatThen(func(ctx context.Context, conv *chat.Conversation) func() {
				finished := false
				defer func() { // do 里 panic 了（由 hub.run 接住）也要交回，调用方不能一直等
					if !finished {
						done <- errors.New("internal panic")
					}
				}()
				err := do(ctx, conv)
				finished = true
				done <- err
				if err != nil {
					return func() { c.problem = locales.ErrorText(err) }
				}
				return nil
			})
			return nil
		},
		func(_ *chat.Conversation, err error) {
			switch {
			case err != nil:
				deliver(nil, err)
			case !waiting.Load():
				deliver(ok, nil)
			}
		},
		nil,
	)
	switch {
	case waiting.Load():
		err = <-done
	case handled:
		return
	}
	if err != nil {
		deliver(nil, err)
		return
	}
	deliver(ok, nil)
}

// 转给一台设备核心的方法（docs/core.md 的 config.*、diag.*、system.*、storage.*、images.* 及只读的 sessions.image、sessions.export、conv.image）：
// 结果原样交给界面，界面自己解。对话与会话写操作、账号等有中枢自己的状态，仍经中枢的方法，不从这里绕过去。
var forwarded = []string{"config.", "diag.", "system.", "storage.", "images."}

var forwardedExact = map[string]bool{
	"sessions.image":  true,
	"sessions.export": true,
	"sessions.lookup": true,
	"conv.image":      true,
}

// coreTimeout 是转发一个请求最多等多久（同桌面版设置页的请求）；slowMethods 是要跑 claude 或连 MCP 服务器的
// （docs/core.md 标「慢」的，和 claude update），各自等得更久（同桌面版配置页的 3 分钟；claude update 核心自己最多 5 分钟）。
const coreTimeout = 60 * time.Second

var slowMethods = map[string]time.Duration{
	"config.mcp.status":        3 * time.Minute,
	"config.mcp.tools":         3 * time.Minute,
	"config.mcp.addHttp":       3 * time.Minute,
	"config.mcp.addStdio":      3 * time.Minute,
	"config.mcp.remove":        3 * time.Minute,
	"config.mcp.setToken":      3 * time.Minute,
	"config.plugins.install":   3 * time.Minute,
	"config.plugins.uninstall": 3 * time.Minute,
	"sessions.export":          2 * time.Minute,
	"system.claude_update":     6 * time.Minute,
	"system.claude_install":    6 * time.Minute,
	"system.agy_update":        6 * time.Minute,
	"system.agy_install":       6 * time.Minute,
}

type coreParams struct {
	Backend string         `json:"backend"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

func init() {
	blocking("core", func(c *Core, p coreParams) (any, error) {
		if !forwardable(p.Method) {
			return nil, fmt.Errorf("%w: %s", errUnknown, p.Method)
		}
		timeout, slow := slowMethods[p.Method]
		if !slow {
			timeout = coreTimeout
		}
		return c.forward(p.Backend, p.Method, p.Params, timeout)
	})
}

// remote 是设备 backend 的核心请求和那几样（核心 goroutine 上取），连不上时出错。
func (c *Core) remote(backend string) (*hub.Remote, error) {
	var r *hub.Remote
	var name string
	c.Do(func() {
		name = c.hub.Name(backend)
		r = c.hub.Remote(backend)
	})
	if r == nil {
		return nil, locales.Err(func() string { return locales.HubOffline(name) })
	}
	return r, nil
}

// forward 把 method 转给设备 backend 的核心，最多等 timeout，结果原样交回。
func (c *Core) forward(backend, method string, params map[string]any, timeout time.Duration) (any, error) {
	r, err := c.remote(backend)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if params == nil {
		params = map[string]any{}
	}
	raw, err := r.Core.Caller().Call(ctx, method, params)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return json.RawMessage("null"), nil
	}
	return raw, nil
}

func forwardable(method string) bool {
	if forwardedExact[method] {
		return true
	}
	for _, prefix := range forwarded {
		if strings.HasPrefix(method, prefix) {
			return true
		}
	}
	return false
}

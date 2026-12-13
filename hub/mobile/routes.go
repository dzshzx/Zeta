package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/locales"
)

type (
	// ErrorReply 是 Call 出错时的统一应答。
	ErrorReply struct {
		Error string `json:"error"`
	}
	// OKReply 是只报告成功与否的方法应答。
	OKReply struct {
		OK bool `json:"ok"`
	}
	// ActionReply 是可能需要二次确认的写操作应答（end、archive、chat.end、chat.send）：
	// Confirm 非空时操作未执行，界面按 Confirm 弹出确认框，确认后带 confirmed: true 重发；
	// Confirm 为空时 OK 为真表示操作已受理或完成。
	ActionReply struct {
		OK      bool               `json:"ok"`
		Confirm *hub.ActionConfirm `json:"confirm,omitempty"`
	}
	// OpenReply 是 open、new、fork 的应答：携带稳定 conv_id。
	OpenReply struct {
		OK     bool   `json:"ok"`
		ConvID string `json:"conv_id,omitempty"`
	}
	// TextReply 是返回单段文本的方法应答（如 license、math.source）。
	TextReply struct {
		Text string `json:"text"`
	}
	// ToolDetailReply 是 tool.detail 的应答：携带文本详情与（可选）完整 Diff。
	ToolDetailReply struct {
		Text string      `json:"text"`
		Diff *items.Diff `json:"diff,omitempty"`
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

var routes = map[string]route{}

type convDo = func(ctx context.Context, conv *chat.Conversation) error

type route struct {
	loop     func(c *Core, raw json.RawMessage) (any, error)
	chat     func(raw json.RawMessage) (convDo, error)
	blocking func(c *Core, raw json.RawMessage) (any, error)
	deliver  func(c *Core, raw json.RawMessage, deliver func(any, error))
	quiet    bool
}

func register(name string, r route) {
	if _, dup := routes[name]; dup {
		panic("mobile: method registered twice: " + name)
	}
	routes[name] = r
}

func onLoop[P any](name string, f func(c *Core, p P) (any, error)) {
	register(name, route{loop: func(c *Core, raw json.RawMessage) (any, error) {
		p, err := decode[P](raw)
		if err != nil {
			return nil, err
		}
		return f(c, p)
	}})
}

func reading[P any](name string, f func(c *Core, p P) (any, error)) {
	onLoop(name, f)
	r := routes[name]
	r.quiet = true
	routes[name] = r
}

func inChat[P any](name string, f func(p P) (convDo, error)) {
	register(name, route{chat: func(raw json.RawMessage) (convDo, error) {
		p, err := decode[P](raw)
		if err != nil {
			return nil, err
		}
		return f(p)
	}})
}

func convIDOf(raw json.RawMessage) string {
	var ref struct {
		ConvID string `json:"conv_id"`
	}
	if json.Unmarshal(raw, &ref) != nil {
		return ""
	}
	return ref.ConvID
}

func blocking[P any](name string, f func(c *Core, p P) (any, error)) {
	register(name, route{blocking: func(c *Core, raw json.RawMessage) (any, error) {
		p, err := decode[P](raw)
		if err != nil {
			return nil, err
		}
		return f(c, p)
	}})
}

func blockingDeliver[P any](name string, f func(c *Core, p P, deliver func(any, error))) {
	register(name, route{deliver: func(c *Core, raw json.RawMessage, deliver func(any, error)) {
		p, err := decode[P](raw)
		if err != nil {
			deliver(nil, err)
			return
		}
		f(c, p, deliver)
	}})
}

func convBlocking[P any](name string, timeout time.Duration, f func(ctx context.Context, conv *chat.Conversation, p P) (any, error)) {
	register(name, route{blocking: func(c *Core, raw json.RawMessage) (any, error) {
		p, err := decode[P](raw)
		if err != nil {
			return nil, err
		}
		return c.runConvBlocking(convIDOf(raw), timeout, false, nil, func(ctx context.Context, conv *chat.Conversation) (any, error) {
			return f(ctx, conv, p)
		})
	}})
}

func convReading[P any](name string, f func(c *Core, conv *chat.Conversation, p P) (any, error)) {
	register(name, route{blocking: func(c *Core, raw json.RawMessage) (any, error) {
		p, err := decode[P](raw)
		if err != nil {
			return nil, err
		}
		return c.runConvSync(convIDOf(raw), chat.OpenTimeout, true, func(conv *chat.Conversation) (any, error) {
			return f(c, conv, p)
		})
	}})
}

func decode[P any](raw json.RawMessage) (P, error) {
	var p P
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("params are not a JSON object: %w", err)
	}
	return p, nil
}

type none struct{}

func (c *Core) dispatchWith(method string, raw json.RawMessage, deliver func(any, error)) {
	r, found := routes[method]
	if !found {
		deliver(nil, fmt.Errorf("%w: %s", errUnknown, method))
		return
	}
	if r.deliver != nil {
		r.deliver(c, raw, deliver)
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
		res, rerr := c.runConvBlocking(convIDOf(raw), chat.OpenTimeout, false, nil, func(ctx context.Context, conv *chat.Conversation) (any, error) {
			if err := do(ctx, conv); err != nil {
				return nil, err
			}
			return ok, nil
		})
		deliver(res, rerr)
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

type convCallResult struct {
	res any
	err error
}

func (c *Core) runConvBlocking(
	convID string,
	timeout time.Duration,
	quiet bool,
	onLoopSetup func(resolvedID string),
	do func(ctx context.Context, conv *chat.Conversation) (any, error),
) (any, error) {
	return c.runConvCall(convID, timeout, quiet, true, onLoopSetup, do)
}

func (c *Core) runConvSync(
	convID string,
	timeout time.Duration,
	quiet bool,
	read func(conv *chat.Conversation) (any, error),
) (any, error) {
	return c.runConvCall(convID, timeout, quiet, false, nil, func(_ context.Context, conv *chat.Conversation) (any, error) {
		return read(conv)
	})
}

func (c *Core) runConvCall(
	convID string,
	timeout time.Duration,
	quiet bool,
	async bool,
	onLoopSetup func(resolvedID string),
	do func(ctx context.Context, conv *chat.Conversation) (any, error),
) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	resCh := make(chan convCallResult, 1)
	sendRes := func(res any, err error) {
		select {
		case resCh <- convCallResult{res: res, err: err}:
		default:
		}
	}

	started := false
	panicked := c.wait(func() {
		started = true
		resolvedID := convID
		if resolvedID == "" {
			resolvedID = c.hub.ForegroundID()
		}
		if onLoopSetup != nil && resolvedID != "" {
			onLoopSetup(resolvedID)
		}
		c.hub.WaitReady(ctx, resolvedID, func(conv *chat.Conversation, err error) {
			if err != nil {
				sendRes(nil, err)
				return
			}
			if ctx.Err() != nil {
				sendRes(nil, ctx.Err())
				return
			}
			run := func() {
				res, rerr := do(ctx, conv)
				sendRes(res, rerr)
			}
			if async {
				sshlink.Go("mobile.conv", run)
				return
			}
			run()
		})
	}, quiet)
	if panicked != nil {
		return nil, fmt.Errorf("internal panic: %v", panicked)
	}
	if !started {
		return nil, errClosed
	}

	select {
	case r := <-resCh:
		return r.res, r.err
	case <-c.loopDone:
		select {
		case r := <-resCh:
			return r.res, r.err
		default:
			return nil, errClosed
		}
	}
}

var forwarded = []string{"config.", "diag.", "system.", "storage.", "images."}

var forwardedExact = map[string]bool{
	"sessions.image":  true,
	"sessions.export": true,
	"sessions.lookup": true,
	"conv.image":      true,
}

const coreTimeout = 60 * time.Second

var slowMethods = map[string]time.Duration{
	"config.skills.import":       cfg.SlowCallTimeout,
	"config.mcp.status":          cfg.SlowCallTimeout,
	"config.mcp.tools":           cfg.SlowCallTimeout,
	"config.mcp.addHttp":         cfg.SlowCallTimeout,
	"config.mcp.addStdio":        cfg.SlowCallTimeout,
	"config.mcp.remove":          cfg.SlowCallTimeout,
	"config.mcp.setToken":        cfg.SlowCallTimeout,
	"config.phone_mcp.install":   cfg.SlowCallTimeout,
	"config.phone_mcp.uninstall": cfg.SlowCallTimeout,
	"config.peer_mcp.install":    cfg.SlowCallTimeout,
	"config.peer_mcp.uninstall":  cfg.SlowCallTimeout,
	"config.plugins.install":     cfg.SlowCallTimeout,
	"config.plugins.uninstall":   cfg.SlowCallTimeout,
	"config.plugins.update":      cfg.SlowCallTimeout,
	"sessions.export":            2 * time.Minute,
	"system.cli_update":          cfg.CLIActionTimeout,
	"system.cli_install":         cfg.CLIActionTimeout,
	"system.claude_update":       cfg.CLIActionTimeout,
	"system.claude_install":      cfg.CLIActionTimeout,
	"system.agy_update":          cfg.CLIActionTimeout,
	"system.agy_install":         cfg.CLIActionTimeout,
	"system.codex_update":        cfg.CLIActionTimeout,
	"system.codex_install":       cfg.CLIActionTimeout,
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

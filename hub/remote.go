package hub

import (
	"context"
	"encoding/json"
	"log"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Remote 是设置里一台设备上经它的 serve 做的几样：核心的请求（Claude Code / Antigravity 配置 config.*、闲置超时 system.* 等）、
// 账号与额度（accounts.*、quota.*）。请求走这台给对话用的那条 serve 连接（chatConn），不另开。
type Remote struct {
	// Core 是这台的核心，发不针对哪种工具的请求（system.*、diag.*、转发的 core 方法）。
	Core     *coreapi.Client
	Settings CoreSettingsBinding
	tools    map[string]remoteTool

	conn *chatConn
}

type remoteTool struct {
	core     *coreapi.Client
	accounts *accounts.Service
	quota    *accounts.Quota
}

func (r *Remote) tool(harness string) remoteTool {
	parsed, err := sessionproto.ParseHarness(harness)
	if err != nil {
		return remoteTool{}
	}
	return r.tools[parsed]
}

// CoreFor 是这台设备上对工具 harness 发请求的核心。
func (r *Remote) CoreFor(harness string) *coreapi.Client { return r.tool(harness).core }

// AccountsFor 是这台设备上工具 harness 的账号。
func (r *Remote) AccountsFor(harness string) *accounts.Service { return r.tool(harness).accounts }

// QuotaFor 是这台设备上工具 harness 的额度。
func (r *Remote) QuotaFor(harness string) *accounts.Quota { return r.tool(harness).quota }

// AccountsSeq 返回账号与中转异步状态变更的累计序号（可在任意 goroutine 调用）。
func (h *Hub) AccountsSeq() uint64 { return h.accountsSeq.Load() }

// QuotaSeq 返回额度快照异步推送的累计序号（可在任意 goroutine 调用）。
func (h *Hub) QuotaSeq() uint64 { return h.quotaSeq.Load() }

// Remote 是设备 id 的那几样；没有这台或它的「连接」关着时是 nil。连接换过（第一次就没连上被丢掉）时按新的连接重建。主线程上调用。
func (h *Hub) Remote(id string) *Remote {
	x, ok := h.Host(id)
	if !ok || x.Off {
		return nil
	}
	if r := h.remotes[id]; r != nil && h.conns[id] == r.conn {
		return r
	}
	conn := h.chatConn(id)
	caller := &remoteCaller{
		conn: conn,
		dead: func() { h.post(func() { h.dropDeadConn(id, conn) }) },
		done: func() {
			if h.away.Load() {
				h.post(func() { h.reconcileAllHosts() })
			}
		},
	}
	core := coreapi.New(caller)
	loop := accounts.Loop{
		Run: h.run,
		Post: func(f func()) {
			h.post(func() {
				h.accountsSeq.Add(1)
				f()
			})
		},
	}
	r := &Remote{Core: core, Settings: h.BindCoreSettings(id), tools: map[string]remoteTool{}, conn: conn}
	for _, d := range harnessdef.All {
		name := d.Name()
		c := core.WithHarness(name)
		q := accounts.NewQuota(c, usageSource{conn: conn, harness: name}, loop, nil)
		r.tools[name] = remoteTool{core: c, accounts: accounts.NewServiceFor(c, deviceConvs{conn, h.run, name}, q, loop), quota: q}
	}
	h.remotes[id] = r
	return r
}

type remoteCaller struct {
	conn *chatConn
	dead func()
	done func()
}

func (c *remoteCaller) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	c.conn.remoteInFlight.Add(1)
	defer func() {
		if c.conn.remoteInFlight.Add(-1) == 0 && c.done != nil {
			c.done()
		}
	}()
	raw, err := c.conn.Call(ctx, method, params)
	if _, replied := hostlink.ReplyCode(err); err != nil && !replied && ctx.Err() == nil {
		c.dead()
	}
	return raw, err
}

type usageSource struct {
	conn    *chatConn
	harness string
}

func (s usageSource) Usage(ctx context.Context) (json.RawMessage, error) {
	target, err := sessionproto.ParseHarness(s.harness)
	if err != nil {
		return nil, nil
	}
	for _, conv := range s.conn.client.Conversations() {
		st := conv.State()
		if h, herr := sessionproto.ParseHarness(st.Harness); st.Process && herr == nil && h == target {
			raw, err := conv.Quota(ctx)
			if code, _ := hostlink.ReplyCode(err); code == coreapi.CodeNoProcess {
				return nil, nil
			}
			return raw, err
		}
	}
	return nil, nil
}

type deviceConvs struct {
	conn    *chatConn
	run     func(func())
	harness string
}

func (d deviceConvs) matches(st chat.State) bool {
	if d.harness == "" {
		return true
	}
	h1, err1 := sessionproto.ParseHarness(st.Harness)
	h2, err2 := sessionproto.ParseHarness(d.harness)
	return err1 == nil && err2 == nil && h1 == h2
}

func (d deviceConvs) Busy() bool {
	for _, conv := range d.conn.client.Conversations() {
		st := conv.State()
		if d.matches(st) && isConvActive(conv) {
			return true
		}
	}
	return false
}

func (d deviceConvs) CloseIdle() bool {
	if d.Busy() {
		return false
	}
	for _, conv := range d.conn.client.Conversations() {
		st := conv.State()
		if !d.matches(st) || !st.Process || isConvActive(conv) {
			continue
		}
		d.run(func() {
			if isConvActive(conv) {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
			defer cancel()
			if err := conv.End(ctx); err != nil {
				log.Printf("zeta: 换号前结束对话进程：%v", err)
			}
		})
	}
	return true
}

func (h *Hub) options(_ string, _ string) coreapi.Options {
	return coreapi.Options{
		ImageRefs: true,
		LeanSteps: true,
		StateRefs: true,
		Away:      h.effectiveAway(),
		Silent:    h.silent.Load(),
	}
}

// Settings 是设置（外观、更新这些不归中枢管的项，界面直接读写）。
func (h *Hub) Settings() *settings.Settings { return h.settings }

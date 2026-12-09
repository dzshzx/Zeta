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
	"github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Remote 是设置里一台设备上经它的 serve 做的几样：核心的请求（Claude Code / Antigravity 配置 config.*、闲置超时 system.* 等）、
// 账号与额度（accounts.*、quota.*）。请求走这台给对话用的那条 serve 连接（chatConn），不另开。
type Remote struct {
	// Core 是这台的核心，发不针对哪种工具的请求（system.*、diag.*、转发的 core 方法）。
	Core *coreapi.Client
	// tools 是每种工具的那几样，键是工具名（harnessdef.Harness 的 Name）。
	tools map[string]remoteTool

	conn *chatConn
}

// remoteTool 是一台设备上一种工具的：对它发请求的核心（coreapi.Client.WithHarness）、账号、额度。
type remoteTool struct {
	core     *coreapi.Client
	accounts *accounts.Service
	quota    *accounts.Quota
}

// tool 是工具 harness 的那几样；空串和不认识的名字是默认工具（harnessdef.For）。
func (r *Remote) tool(harness string) remoteTool { return r.tools[harnessdef.For(harness).Name()] }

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

// Remote 是设备 id 的那几样；没有这台、它的「连接」关着、或依赖的本机 Debian 未就绪时是 nil。连接换过（改了连法、第一次就没连上被丢掉）时按新的连接重建。主线程上调用。
func (h *Hub) Remote(id string) *Remote {
	x, ok := h.Host(id)
	if !ok || x.Off || !h.Usable(id) {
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
				h.post(func() { h.closeIdleConnsIfAway() })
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
	r := &Remote{Core: core, tools: map[string]remoteTool{}, conn: conn}
	for _, d := range harnessdef.All {
		name := d.Name()
		c := core.WithHarness(name)
		q := accounts.NewQuota(c, usageSource{conn: conn, harness: name}, loop, nil)
		svc := accounts.NewServiceFor(name, c, deviceConvs{conn, h.run, name}, q, loop)
		svc.SetOnLoginActive(func(active bool) {
			if active {
				conn.loginActive.Add(1)
			} else {
				conn.loginActive.Add(-1)
			}
			h.syncConnQuotaWatch(conn)
		})
		r.tools[name] = remoteTool{core: c, accounts: svc, quota: q}
	}
	h.remotes[id] = r
	return r
}

// remoteCaller 把设置的请求交给对话连接（coreapi.Caller）。不是 serve 答的出错（连不上）时，
// 一次都没连上的连接丢掉，下次打开设置页时重新连。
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
	if _, replied := hostlink.ReplyCode(err); err != nil && !replied {
		c.dead()
	}
	return raw, err
}

// usageSource 借这台上本客户端开着进程的对话问额度（conv.quota）；没有可借的进程、借的进程没等到应答就结束了时
// 返回空，由核心的 quota.usage 自己问。
type usageSource struct {
	conn    *chatConn
	harness string
}

func (s usageSource) Usage(ctx context.Context) (json.RawMessage, error) {
	target := sessionproto.NormalizeHarness(s.harness)
	for _, conv := range s.conn.client.Conversations() {
		st := conv.State()
		if st.Process && sessionproto.NormalizeHarness(st.Harness) == target {
			raw, err := conv.Quota(ctx)
			if code, _ := hostlink.ReplyCode(err); code == coreapi.CodeNoProcess {
				return nil, nil
			}
			return raw, err
		}
	}
	return nil, nil
}

// deviceConvs 是本客户端在这台上对应 harness 的对话（accounts.Conversations）：换号、记下账号前看忙不忙，闲着的进程收掉。
type deviceConvs struct {
	conn    *chatConn
	run     func(func())
	harness string
}

func (d deviceConvs) matches(st chat.State) bool {
	if d.harness == "" {
		return true
	}
	return sessionproto.NormalizeHarness(st.Harness) == sessionproto.NormalizeHarness(d.harness)
}

func (d deviceConvs) Busy() bool {
	for _, conv := range d.conn.client.Conversations() {
		st := conv.State()
		if d.matches(st) && (st.Busy || len(st.Prompts) > 0 || st.ActiveBackgroundCount() > 0) {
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
		if !d.matches(st) || !st.Process {
			continue
		}
		d.run(func() {
			ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
			defer cancel()
			if err := conv.End(ctx); err != nil {
				log.Printf("zeta: 换号前结束对话进程：%v", err)
			}
		})
	}
	return true
}

// DefaultHarness 是设备 backend 上新对话默认用的 CLI 工具（"claude" 或 "agy"）。
func (h *Hub) DefaultHarness(backend string) string {
	return claudecfg.DeviceSettings(h.settings.Store(), backend).DefaultHarness()
}

// HasDefaultHarness 返回设备 backend 是否已显式保存过默认 CLI 工具。
func (h *Hub) HasDefaultHarness(backend string) bool {
	return claudecfg.DeviceSettings(h.settings.Store(), backend).HasDefaultHarness()
}

// SetDefaultHarness 设设备 backend 上新对话默认用的 CLI 工具（"claude" 或 "agy"）。
func (h *Hub) SetDefaultHarness(backend, harness string) error {
	err := claudecfg.DeviceSettings(h.settings.Store(), backend).SetDefaultHarness(harness)
	h.revs.Devices++
	return err
}

// options 是在设备 backend 上起进程用的设置：那台的自动标题、自动压缩和压缩时机（设置里各台各设各的，
// 自动压缩的环境变量只给工具描述里有自动压缩的工具）。
func (h *Hub) options(backend, harness string) coreapi.Options {
	d := claudecfg.DeviceSettings(h.settings.Store(), backend)
	// 条目里实时收到的图只要 key，画到时经 conv.image 取（InlineImageLoader）：带图的对话整份推一次就是几十 MB；
	// 声明 item_append 接收流式文本追加增量，避免长回答/思考反复重发全文；
	// 声明 lean_steps + step_patch 精简工具步骤和确认负载并改为单步增量推送。
	o := coreapi.Options{
		AutoTitle:  d.AutoTitle(),
		ImageRefs:  true,
		ItemAppend: true,
		LeanSteps:  true,
		StepPatch:  true,
		Away:       h.effectiveAway(),
		Silent:     h.silent.Load(),
	}
	o.Env, o.CompactPercent = d.CompactEnv(h.Harness(backend, harness).Caps.AutoCompact)
	return o
}

// ApplyOptions 扫单表把设备 backend 改过的自动标题、自动压缩交给该设备上所有已打开的对话（conv.options），下次起进程时生效。离开设备页时调。
func (h *Hub) ApplyOptions(backend string) {
	for _, e := range h.convs.forBackend(backend) {
		if e.conv == nil {
			continue
		}
		o := h.options(backend, e.conv.State().Harness)
		h.RunOnConv(context.Background(), e.id, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.SetBaseOptions(ctx, o)
		}, func(err error) {
			if err != nil {
				log.Printf("zeta: 对话的设置没改成：%v", err)
			}
		})
	}
}

// Settings 是设置（外观、更新这些不归中枢管的项，界面直接读写）。
func (h *Hub) Settings() *settings.Settings { return h.settings }

package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
)

// PrepareSetConnected 在主线程上切换设备 id 的「连接」开关并同步更新连接与对话状态，
// 返回可在主循环外执行的清理函数以关闭不再保留的经 Debian OpenSSH 主连接。
func (h *Hub) PrepareSetConnected(id string, on bool) (func(), error) {
	i := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id })
	if i < 0 || h.hosts[i].Off == !on {
		return func() {}, nil
	}
	hosts := slices.Clone(h.hosts)
	hosts[i].Off = !on
	err := h.setHosts(hosts)
	fg := h.convs.foreground()
	here := fg != nil && fg.backend == id
	if !on {
		h.releaseChatsForDisconnect(id)
	}
	var dropDebian []string
	if !on && hosts[i].Via == sshlink.ViaDebian && hosts[i].Target != "" {
		dropDebian = append(dropDebian, hosts[i].Target)
	}
	// 两个方向都换掉连接：开着时连着的要断开，关着时留下的是答已断开的假连接
	closeMasters := h.dropLinksAsync(id, dropDebian...)
	h.Refresh()
	if here && on {
		h.reopenEntry(fg)
	}
	if closeMasters == nil {
		closeMasters = func() {}
	}
	return closeMasters, err
}

// SetConnected 是设备页的「连接」开关：设备 id 连不连（sshlink.Host.Off）。
//
// 关掉时断开这台的会话列表订阅、给对话用的和取大块数据的 serve 连接、SSH 连接，之后不再自动重连：要连它的请求都答已断开
// （offline）。聊天窗格里这台的对话 Zeta 放手（连接一断核心就当这个客户端离开了，进程在那边照样跑），窗格说已断开。
// 打开时马上连回去：会话列表重新订阅，聊天窗格里这台的对话按会话号重新打开（接上还在跑的进程）。
// 存不上时内存里照样改（这次运行里有效），把原因交回去。主线程上调用。
func (h *Hub) SetConnected(id string, on bool) error {
	closeMasters, err := h.PrepareSetConnected(id, on)
	if closeMasters != nil {
		closeMasters()
	}
	return err
}

// releaseChatsForDisconnect 扫单表放开设备 id 上的全部对话：前台对话留作离线占位（保留原 convID 与会话/key 供重连恢复），其余直接关闭。
func (h *Hub) releaseChatsForDisconnect(id string) {
	for _, e := range h.convs.forBackend(id) {
		if e.id != h.convs.foregroundID {
			h.closeEntry(e, "host_disconnected", nil)
			continue
		}
		if e.opening != nil {
			e.opening.abandoned = true
			e.opening = nil
		}
		werr := locales.Err(locales.MobileChatNotOpen)
		notifyReadyWaiters(e, nil, werr)
		notifyOpenWaiters(e, nil, "", werr)

		s := e.session
		key := e.key
		if e.conv != nil {
			st := e.conv.State()
			if sid := e.conv.Session(); sid != "" {
				s.ID = sid
			}
			key = cmp.Or(e.conv.Key(), key)
			h.handleConvClosed(e.backend, e.conv, st.Key, e.conv.Session(), "host_disconnected")
			h.convs.unbindConv(e.conv)
		}
		s.Harness = e.harness()
		e.session = s
		e.key = key
		e.conv = nil
		e.status = convFailed
		e.problem = nil
		e.cwdProblem = nil
		e.handoff = Handoff{}
	}
}

// dropLinksAsync 同步关掉设备 id 上给对话用的和取大块数据的 serve 连接，丢掉它的设置缓存，只保留「连接」开着的直连 SSH，
// 并返回可在主循环外执行的清理函数，用于关闭 dropDebian 中不再被任何已保留经 Debian 设备使用的 OpenSSH 主连接。
func (h *Hub) dropLinksAsync(id string, dropDebian ...string) func() {
	h.closeConn(id)
	h.closeBulk(id)
	delete(h.remotes, id)
	keep := h.connectedIDs()
	return h.devices.PrepareRetain(keep, h.unretainedDebianTargets(keep, dropDebian)...)
}

// unretainedDebianTargets 从候选经 Debian 目标中去掉空串与仍在 keep 里保持连接的其它 ViaDebian 设备目标，去重后返回。
func (h *Hub) unretainedDebianTargets(keep, candidates []string) []string {
	var out []string
	for _, target := range candidates {
		if target == "" || slices.Contains(out, target) {
			continue
		}
		stillUsed := slices.ContainsFunc(h.hosts, func(x sshlink.Host) bool {
			return x.Via == sshlink.ViaDebian && x.Target == target && slices.Contains(keep, x.ID)
		})
		if !stillUsed {
			out = append(out, target)
		}
	}
	return out
}

// Working：设备 id 上本客户端开着的对话有在进行的（在回答、等确认、有后台任务），断开前要问一声。
func (h *Hub) Working(id string) bool {
	c := h.conns[id]
	return c != nil && deviceConvs{conn: c}.Busy()
}

// Off：设备 id 的「连接」关着。
func (h *Hub) Off(id string) bool {
	x, ok := h.Host(id)
	return ok && x.Off
}

// connectedIDs 是「连接」开着的各台设备（SSH 连接只留它们的）。
func (h *Hub) connectedIDs() []string {
	var ids []string
	for _, x := range h.hosts {
		if !x.Off {
			ids = append(ids, x.ID)
		}
	}
	return ids
}

// offline 是「连接」关着的设备 x 上要连设备的请求得到的错误。
func offline(x sshlink.Host) error { return errors.New(locales.HubOffline(x.Name())) }

// gated 是中枢实际用的 Devices：「连接」关着的设备（sshlink.Host.Off）不去连，要连它的都答已断开。
// 要连设备的入口都带着那台的 Host，在这里拦一次，中枢里取连接、传附件、查路径的地方不用各自判断。
type gated struct{ Devices }

func (g gated) OpenChat(x sshlink.Host, push func(line []byte), hello func(hostlink.Hello), problem func(why string)) host.ChatLink {
	if x.Off {
		return offLink{offline(x)}
	}
	return g.Devices.OpenChat(x, push, hello, problem)
}

func (g gated) OpenBulk(x sshlink.Host) host.ChatLink {
	if x.Off {
		return offLink{offline(x)}
	}
	return g.Devices.OpenBulk(x)
}

func (g gated) CheckDir(x sshlink.Host, path string) (error, error) {
	if x.Off {
		return nil, offline(x)
	}
	return g.Devices.CheckDir(x, path)
}

func (g gated) Upload(ctx context.Context, x sshlink.Host, u host.Upload, progress func(int64)) (string, error) {
	if x.Off {
		return "", offline(x)
	}
	return g.Devices.Upload(ctx, x, u, progress)
}

func (g gated) CheckPath(x sshlink.Host, path string) (hostlink.PathKind, error) {
	if x.Off {
		return 0, offline(x)
	}
	return g.Devices.CheckPath(x, path)
}

// offLink 是「连接」关着的设备上的假连接：不连设备，每个请求都答已断开。
type offLink struct{ err error }

func (l offLink) Call(context.Context, string, map[string]any) (json.RawMessage, error) {
	return nil, l.err
}

func (offLink) Close() error { return nil }

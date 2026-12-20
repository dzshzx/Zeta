package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
)

// SetConnected 是设备页的「连接」开关：设备 id 连不连（sshlink.Host.Off）。
//
// 关掉时断开这台的会话列表订阅、给对话用的和取大块数据的 serve 连接、SSH 连接，之后不再自动重连：要连它的请求都答已断开
// （offline）。聊天窗格里这台的对话 Zeta 放手（连接一断核心就当这个客户端离开了，进程在那边照样跑），窗格说已断开。
// 打开时马上连回去：会话列表重新订阅，聊天窗格里这台的对话按会话号重新打开（接上还在跑的进程）。
// 存不上时内存里照样改（这次运行里有效），把原因交回去。主线程上调用。
func (h *Hub) SetConnected(id string, on bool) error {
	i := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id })
	if i < 0 || h.hosts[i].Off == !on {
		return nil
	}
	hosts := slices.Clone(h.hosts)
	hosts[i].Off = !on
	err := h.setHosts(hosts)
	h.revs.Devices++
	h.revs.Side++
	fg := h.convs.foreground()
	here := fg != nil && fg.backend == id
	if !on {
		h.releaseChatsForDisconnect(id)
	}
	h.dropLinks(id)
	h.Refresh()
	if on && h.phoneKeepAliveEnabled() && h.Usable(id) {
		h.chatConn(id)
	}
	if here && on {
		h.reopenEntry(fg)
	}
	return err
}

func (h *Hub) releaseChatsForDisconnect(id string) {
	for _, e := range h.convs.forBackend(id) {
		if e.id != h.convs.foregroundID {
			h.closeEntry(e, "host_disconnected", nil)
			continue
		}
		wasReady := e.status == convReady
		if e.opening != nil {
			att := e.opening
			e.opening = nil
			h.convs.unbindConv(att.conv.Load())
			h.abandonOpenAttempt(att, false)
		}
		werr := locales.Err(locales.MobileChatNotOpen)
		notifyReadyWaiters(e, nil, werr)
		notifyOpenWaiters(e, nil, "", werr)

		s := e.session
		key := e.key
		if e.conv != nil {
			if wasReady {
				st := e.conv.State()
				if sid := e.conv.Session(); sid != "" {
					s.ID = sid
				}
				key = cmp.Or(e.conv.Key(), key)
				h.handleConvClosed(e.backend, e.conv, st.Key, e.conv.Session(), "host_disconnected")
			}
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
		e.touchUrgent(h.convs)
		h.notifyForegroundChange()
	}
}

func (h *Hub) dropLinks(id string) {
	h.closeConn(id)
	h.closeBulk(id)
	delete(h.remotes, id)
	h.conn.Retain(h.connectedIDs())
}

// Usable 报告设备 id 当前是否可用（存在且连接开关开着）。
func (h *Hub) Usable(id string) bool {
	x, ok := h.Host(id)
	return ok && !x.Off
}

// Unavailable 返回设备 id 当前不可用的明确原因；可用时返回空串。
func (h *Hub) Unavailable(id string) string {
	x, ok := h.Host(id)
	switch {
	case id == "":
		return locales.HubNoDevice()
	case !ok:
		return locales.MobileDeviceGone()
	case x.Off:
		return locales.HubOffline(x.Name())
	}
	return ""
}

// Working：设备 id 上本客户端开着的对话有在进行的（在回答、等确认、有后台任务），断开前要问一声。
func (h *Hub) Working(id string) bool {
	c := h.conns[id]
	return c != nil && deviceConvs{conn: c}.Busy()
}

func (h *Hub) Off(id string) bool {
	x, ok := h.Host(id)
	return ok && x.Off
}

func (h *Hub) connectedIDs() []string {
	var ids []string
	for _, x := range h.hosts {
		if !x.Off {
			ids = append(ids, x.ID)
		}
	}
	return ids
}

func offline(x sshlink.Host) error { return errors.New(locales.HubOffline(x.Name())) }

type gatedConn struct{ Connector }

func (g gatedConn) OpenChat(x sshlink.Host, push func(kind string, line []byte), hello func(hostlink.Hello), problem func(why string)) host.ChatLink {
	if x.Off {
		return offLink{offline(x)}
	}
	return g.Connector.OpenChat(x, push, hello, problem)
}

func (g gatedConn) OpenBulk(x sshlink.Host) host.ChatLink {
	if x.Off {
		return offLink{offline(x)}
	}
	return g.Connector.OpenBulk(x)
}

type gatedFiles struct{ Files }

func (g gatedFiles) CheckDir(x sshlink.Host, path string) (error, error) {
	if x.Off {
		return nil, offline(x)
	}
	return g.Files.CheckDir(x, path)
}

func (g gatedFiles) Upload(ctx context.Context, x sshlink.Host, u host.Upload, progress func(int64)) (string, error) {
	if x.Off {
		return "", offline(x)
	}
	return g.Files.Upload(ctx, x, u, progress)
}

func (g gatedFiles) CheckPath(x sshlink.Host, path string) (hostlink.PathKind, error) {
	if x.Off {
		return 0, offline(x)
	}
	return g.Files.CheckPath(x, path)
}

func (g gatedFiles) Download(ctx context.Context, x sshlink.Host, path, document string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	if x.Off {
		return 0, offline(x)
	}
	return g.Files.Download(ctx, x, path, document, dst, limit, progress)
}

func (g gatedFiles) DownloadArchiveEntry(ctx context.Context, x sshlink.Host, archive, entry string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	if x.Off {
		return 0, offline(x)
	}
	return g.Files.DownloadArchiveEntry(ctx, x, archive, entry, dst, limit, progress)
}

type offLink struct{ err error }

func (l offLink) Call(context.Context, string, map[string]any) (json.RawMessage, error) {
	return nil, l.err
}

func (offLink) Close() error { return nil }

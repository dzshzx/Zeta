package hub

import (
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// NeedsDebian 报告设备 id 是否依赖手机本机 Debian 环境（local 本身或经 Debian 连接的远程主机）。
func (h *Hub) NeedsDebian(id string) bool {
	if id == settings.Local {
		return true
	}
	i := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id })
	return i >= 0 && h.hosts[i].Via == sshlink.ViaDebian
}

// Usable 报告设备 id 当前是否可用：
//   - 依赖 Debian 的设备（local 与 ViaDebian 远程主机）在 Debian 未就绪时不可用；
//   - 直连远程主机（ViaDirect）只要存在且连接开关开着就随时可用，不受 Debian 状态影响。
func (h *Hub) Usable(id string) bool {
	if id == settings.Local {
		return h.local != nil
	}
	x, ok := h.Host(id)
	if !ok || x.Off {
		return false
	}
	if x.Via == sshlink.ViaDebian {
		return h.local != nil
	}
	return true
}

// Unavailable 返回设备 id 当前不可用的明确原因；可用时返回空串。
func (h *Hub) Unavailable(id string) string {
	if h.Usable(id) {
		return ""
	}
	if id == settings.Local {
		return locales.HubLocalNotReady()
	}
	x, ok := h.Host(id)
	if !ok {
		return locales.HubDeletedDevice()
	}
	if x.Off {
		return locales.HubOffline(x.Name())
	}
	return locales.HubHostNeedsDebian(x.Name())
}

// DropDebianConversations 在换环境或重新探测手机 Debian 时关闭并放开所有依赖 Debian 的对话与连接
// （backend == "local" 或 via == "debian"），绝不影响直连远程主机（via == "direct"）上正在进行或开着的对话。
// 主线程上调用。
func (h *Hub) DropDebianConversations() {
	debianIDs := []string{settings.Local}
	for _, x := range h.hosts {
		if x.Via == sshlink.ViaDebian {
			debianIDs = append(debianIDs, x.ID)
		}
	}

	if h.chat != nil && h.NeedsDebian(h.chat.Backend) {
		h.closeChatWithReason("debian_env_changed")
	}
	for _, id := range debianIDs {
		h.closeBackgroundForBackend(id, "debian_env_changed")
		h.unwatch(id)
		h.closeConn(id)
		h.closeBulk(id)
		delete(h.remotes, id)
		delete(h.problems, id)
		delete(h.activity, id)
	}
	h.sessions = slices.DeleteFunc(h.sessions, func(s hostlink.Session) bool {
		return h.NeedsDebian(s.Backend)
	})
	h.changed()
}

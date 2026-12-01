package hub

import (
	"cmp"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/chat"
)

// SessionLink 是设备 backend 上一个会话的「复制会话链接」文字（chat.Link）：主机名取中枢给这台设备记着的（远程设备是它报的 uname -n），没记着时不写。
// 没有会话号时为空，界面不显示这一项。
func (h *Hub) SessionLink(backend string, l chat.Link) string {
	if x, ok := h.Host(backend); ok {
		l.Host = x.Hostname
	}
	return l.String()
}

// RowLink 是侧栏一行会话的会话链接。
func (h *Hub) RowLink(s hostlink.Session) string {
	return h.SessionLink(s.Backend, chat.Link{Harness: s.Harness, Session: s.ID, Cwd: s.Cwd, Title: s.Title})
}

// ChatLink 是聊天页里对话 ch 的会话链接：会话号、工作目录、标题以核心推来的为准，还没推来的用点开时的会话行；ch 为 nil 时为空。
func (h *Hub) ChatLink(ch *Chat) string {
	if ch == nil {
		return ""
	}
	l := chat.Link{Harness: ch.Harness(), Session: ch.Session.ID, Cwd: ch.Session.Cwd, Title: ch.Session.Title}
	if ch.Conv != nil {
		s := ch.Conv.State().Link()
		l.Session, l.Cwd, l.Title = cmp.Or(s.Session, l.Session), cmp.Or(s.Cwd, l.Cwd), cmp.Or(s.Title, l.Title)
	}
	return h.SessionLink(ch.Backend, l)
}

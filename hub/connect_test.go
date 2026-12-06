package hub

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 「连接」开关：关掉时这台的会话列表订阅、对话连接、SSH 连接都断开，之后要连它的都答已断开、不去连；聊天窗格留着那个会话、
// 没有打开着的对话。开关存进设置。打开时会话列表重新订阅，聊天窗格里的会话在新连接上按会话号重新打开。
func TestDisconnectingADeviceStopsConnectingUntilReconnected(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.NewChat()
	f.take()
	f.replay("turn")
	session := f.state.Session
	first := f.link()
	if err := h.SetConnected(id, false); err != nil {
		t.Fatal(err)
	}
	if !first.Closed() || slices.Contains(d.Watching(), id) || slices.Contains(d.Retained(), id) {
		t.Fatalf("断开后连接还在：对话连接关了 %v，订阅 %v，SSH 留着 %v", first.Closed(), d.Watching(), d.Retained())
	}
	if c := h.Conv(h.ForegroundID()); c == nil || c.Conv != nil || c.Opening || c.Session.ID != session || c.Backend != id {
		t.Fatalf("断开后的聊天窗格：%+v", c)
	}
	if !h.Off(id) || h.Problem() != "" || h.Remote(id) != nil {
		t.Fatalf("断开后：Off %v，问题 %q", h.Off(id), h.Problem())
	}
	chats := d.Chats()
	_, err := h.sessionsCall(id).RenameSession(context.Background(), "s1", "新名字")
	h.OpenSession(hostlink.Session{ID: "s2", Backend: id})
	h.Refresh()
	if err == nil || !strings.Contains(err.Error(), "已断开") || d.Chats() != chats || slices.Contains(d.Watching(), id) {
		t.Fatalf("断开后又去连了：%v，对话连接 %d → %d，订阅 %v", err, chats, d.Chats(), d.Watching())
	}
	if c := h.Conv(h.ForegroundID()); c.Opening || c.Conv != nil {
		t.Fatalf("断开的设备上打开会话：%+v", c)
	}

	h.OpenSession(hostlink.Session{ID: session, Backend: id})
	if err := h.SetConnected(id, true); err != nil {
		t.Fatal(err)
	}
	calls := f.link().Took()
	if d.Chats() != chats+1 || len(calls) == 0 || calls[0].Method != "conv.open" || calls[0].Str("session") != session {
		t.Fatalf("连上后没重新打开：%d 条连接，%+v", d.Chats(), calls)
	}
	if c := h.Conv(h.ForegroundID()); c.Conv == nil || h.Off(id) || h.Problem() != "" || !slices.Contains(d.Watching(), id) {
		t.Fatalf("连上后：%+v，问题 %q，订阅 %v", c, h.Problem(), d.Watching())
	}
}

// 开关存在设置里：重新读设置还是关着。
func TestConnectSwitchIsSaved(t *testing.T) {
	f := newChatFixture(t)
	dir := t.TempDir()
	s, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetHosts(f.hub.Hosts()); err != nil {
		t.Fatal(err)
	}
	h := New(s, testPorts(f.devices), func(fn func()) { fn() }, func(fn func()) { fn() })
	if err := h.SetConnected(f.id, false); err != nil {
		t.Fatal(err)
	}
	again, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if hosts := again.Hosts(); len(hosts) != 1 || !hosts[0].Off {
		t.Fatalf("重读设置：%+v", hosts)
	}
}

// SetConnected(id, false) 关掉某台设备时，同时放开它的聊天窗格对话并关闭全部后台对话，不再监听该设备。
func TestSetConnectedOffReleasesChatAndBackground(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	fgID := h.NewChatOn(remote.ID)
	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: remote.ID, SessionID: "sid-bg"})
	if fg := h.Conv(fgID); fg == nil || fg.Conv == nil || h.Conv(bgID) == nil || len(h.Convs()) != 2 {
		t.Fatalf("setup failed: fg=%+v convs=%d", h.Conv(fgID), len(h.Convs()))
	}
	var closedIDs []string
	h.OnConvEvent(func(ev ConvEvent) {
		if ev.Type == EventConvClosed && ev.Reason == "host_disconnected" {
			closedIDs = append(closedIDs, ev.ConvID)
		}
	})
	link := d.Chat(remote.ID)
	link.Took()

	if err := h.SetConnected(remote.ID, false); err != nil {
		t.Fatalf("SetConnected false: %v", err)
	}

	if ch := h.Conv(h.ForegroundID()); ch == nil || ch.Conv != nil || ch.Opening || ch.Backend != remote.ID {
		t.Fatalf("chat after SetConnected false: %+v", ch)
	}
	if h.Conv(bgID) != nil || len(h.Convs()) != 1 {
		t.Fatalf("background sessions still active: %+v", h.Convs())
	}
	if slices.Contains(d.Watching(), remote.ID) {
		t.Fatalf("still watching %s after Off=true", remote.ID)
	}
	if !slices.Contains(closedIDs, bgID) || len(closedIDs) != 2 {
		t.Fatalf("closed convs = %v, want fg and %s", closedIDs, bgID)
	}
	if !link.Closed() {
		t.Fatal("chat link should be closed after host turned off")
	}
}

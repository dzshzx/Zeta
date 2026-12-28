package hub

import (
	"context"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
)

func TestAnotherClientsTurnShowsAsAnsweringThenUnread(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"前半"},{"waitMark":"go","waitMs":20000},{"text":"后半"}]}`+"\n")
	h := e.hub
	const id = "aaaaaaaa-0000-4000-8000-000000000021"
	seedAgySession(t, e.server.Home, id, e.server.Home, "", "别处的")
	h.Start()
	e.untilConnect(t, "侧栏列出它", func() bool { return find(h, id).ID != "" })
	session := hostlink.Session{ID: id, Backend: h.Hosts()[0].ID, Harness: "agy"}
	if got := h.Status(session, Local{}); got.Activity != Quiet {
		t.Fatalf("还没人开着时：%+v", got)
	}

	peer := e.another(t)
	peer.Start()
	e.until(t, "另一个客户端列出它", func() bool { return find(peer, id).ID != "" })
	peerID := peer.OpenSession(find(peer, id))
	e.until(t, "另一个客户端打开它", func() bool { c := peer.Conv(peerID); return c != nil && !c.Opening && c.Conv != nil })
	sent := make(chan error, 1)
	conv := peer.Conv(peerID).Conv
	go func() { sent <- conv.Send(context.Background(), coreapi.Outgoing{Text: "别处发的一条"}) }()
	e.until(t, "侧栏显示回答中", func() bool { return h.Status(session, Local{}).Activity == Answering })
	if err := <-sent; err != nil {
		t.Fatal(err)
	}

	writeFakeAgyMark(t, e.server.Home, "go")
	e.until(t, "侧栏显示新回答", func() bool { return h.Status(session, Local{}).Activity == Unread })
}

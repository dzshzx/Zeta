package hub

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
)

// 会话列表跟着核心报的忙闲变（conv.activity），走真的 serve 和核心：这个中枢的侧栏开着，另一个客户端经同一个核心
// 接着一个会话发一条，假 Claude 答到一半停住，侧栏里那个会话是「回答中」；放它答完，变成「新回答」（不是这边开的、也不在眼前）。
func TestAnotherClientsTurnShowsAsAnsweringThenUnread(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"前半"},{"wait":"go","ms":20000},{"text":"后半"}]}`+"\n")
	h := e.hub
	const id = "aaaaaaaa-0000-4000-8000-000000000021"
	dir := filepath.Join(e.server.Home, ".claude/projects/-w")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"),
		[]byte(`{"type":"user","cwd":"`+e.server.Home+`","sessionId":"`+id+`","message":{"role":"user","content":"别处的"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.Start()
	e.until(t, "侧栏列出它", func() bool { return find(h, id).ID != "" })
	session := hostlink.Session{ID: id, Backend: h.Hosts()[0].ID}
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

	// 放行：假 Claude 等的是剧本旁边 marks/ 下的文件
	marks := filepath.Join(e.server.Home, ".local/bin/marks")
	if err := os.MkdirAll(marks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marks, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	e.until(t, "侧栏显示新回答", func() bool { return h.Status(session, Local{}).Activity == Unread })
}

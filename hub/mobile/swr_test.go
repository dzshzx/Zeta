package mobile

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestStateDeltaDeliversSWRItemsImmediatelyWhileOpening(t *testing.T) {
	c, d, changed, backend := setupDeltaCore(t)

	var mu sync.Mutex
	var gate chan struct{}
	var openMode string
	setGate := func(g chan struct{}, mode string) {
		mu.Lock()
		gate = g
		openMode = mode
		mu.Unlock()
	}

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method != "conv.open" {
				return nil, nil
			}
			mu.Lock()
			g := gate
			mode := openMode
			mu.Unlock()
			if g != nil {
				<-g
			}
			name := call.Conv()
			switch call.Params["session"] {
			case "sA":
				if mode == "unchanged" {
					l.Push(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"sA","title":"A 标题","items_sync":"unchanged","items_epoch":"eA1","items_digest":"dA2","items_prev_digest":"dA1"}`)
				} else {
					l.Push(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"sA","title":"A 标题"}`)
					l.Push(`{"type":"conv.items","conv":"` + name + `","full":true,"at":0,"remove":0,"epoch":"eA1","digest":"dA2","prev_digest":"dA1","items":[{"kind":"user","id":"a1","text":"手机缓存首条"},{"kind":"answer","id":"a2","text":"手机缓存回复"}]}`)
				}
			case "sB":
				l.Push(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"sB","title":"B 标题"}`)
				l.Push(`{"type":"conv.items","conv":"` + name + `","full":true,"at":0,"remove":0,"epoch":"eB1","digest":"dB1","items":[{"kind":"user","id":"b1","text":"另一会话"}]}`)
			}
			return nil, nil
		})
	}

	sA := hostlink.Session{ID: "sA", Backend: backend, File: "/sA.jsonl", Cwd: "/w", Title: "A 标题"}
	sB := hostlink.Session{ID: "sB", Backend: backend, File: "/sB.jsonl", Cwd: "/w", Title: "B 标题"}
	d.Push(backend, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{sA, sB}})

	dc := newDeltaClient(t, c)

	// 1. 打开 A 并切到 B
	call[OpenReply](t, c, "open", map[string]string{"backend": backend, "id": "sA"})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	_ = dc.pull(t, c)
	call[OpenReply](t, c, "open", map[string]string{"backend": backend, "id": "sB"})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	_ = dc.pull(t, c)

	// 2. 阻塞 conv.open 切回 A，立马拉 state.delta 验证移动端在 Opening=true 阶段就能收到 SWR 缓存条目
	openGate := make(chan struct{})
	setGate(openGate, "unchanged")
	c.Call("open", mustJSON(map[string]string{"backend": backend, "id": "sA"}))

	dOpening := dc.pull(t, c)
	fg := dc.state.ConvByID(dc.state.ForegroundConvID)
	if fg == nil || !fg.Opening || fg.Connected {
		close(openGate)
		t.Fatalf("后台校验期间前景应处于 Opening=true, Connected=false，实际 fg=%+v delta=%+v", fg, dOpening)
	}
	if len(fg.Items) != 1 || !fg.Items[0].Full || len(fg.Items[0].Items) != 2 || fg.Items[0].Items[0].Text != "手机缓存首条" {
		close(openGate)
		t.Fatalf("SWR 阶段未向移动端推送缓存条目：%v", fg.Items)
	}

	// 3. 放行 unchanged 校验 -> Opening 归 false，Connected 转 true，条目完好无闪烁
	setGate(nil, "unchanged")
	close(openGate)
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	dReady := dc.pull(t, c)
	fgReady := dc.state.ConvByID(dc.state.ForegroundConvID)
	if fgReady == nil || fgReady.Opening || !fgReady.Connected {
		t.Fatalf("校验完成后应连接就绪：fg=%+v delta=%+v", fgReady, dReady)
	}
	if len(fgReady.Items) != 1 || len(fgReady.Items[0].Items) != 2 {
		t.Fatalf("unchanged 后移动端条目应保留：%v", fgReady.Items)
	}
}

package hub

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestHubSWRSwitchCacheFlow(t *testing.T) {
	d := hubtest.NewDevices()
	var mu sync.Mutex
	var gate chan struct{}
	var openEntered chan struct{}
	var onOpen func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error)
	var sentParams map[string]any

	setHandlers := func(g, entered chan struct{}, fn func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error)) {
		mu.Lock()
		gate = g
		openEntered = entered
		onOpen = fn
		mu.Unlock()
	}

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				mu.Lock()
				g := gate
				entered := openEntered
				fn := onOpen
				sentParams = c.Params
				openEntered = nil
				mu.Unlock()
				if entered != nil {
					close(entered)
				}
				if g != nil {
					<-g
				}
				if fn != nil {
					return fn(l, c)
				}
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))

	var backendID string
	var sessA, sessB hostlink.Session
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		ah.hub.Start()
		sessA = hostlink.Session{ID: "sA", Backend: backendID, File: "/sA.jsonl", Cwd: "/w", Title: "会话 A"}
		sessB = hostlink.Session{ID: "sB", Backend: backendID, File: "/sB.jsonl", Cwd: "/w", Title: "会话 B"}
	})
	d.Push(backendID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{sessA, sessB}})

	setHandlers(nil, nil, func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		switch c.Params["session"] {
		case "sA":
			l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sA","title":"会话 A","earlier":2}`)
			l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","full":true,"at":0,"remove":0,"epoch":"eA1","digest":"dA2","prev_digest":"dA1","items":[{"kind":"user","id":"a1","text":"A 问题"},{"kind":"answer","id":"a2","text":"A 回答"}]}`)
		case "sB":
			l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sB","title":"会话 B"}`)
			l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","full":true,"at":0,"remove":0,"epoch":"eB1","digest":"dB1","items":[{"kind":"user","id":"b1","text":"B 问题"}]}`)
		}
		return nil, nil
	})

	// 1. 打开 A 并切到 B（A 释放时存入 convCache）
	ah.do(func() { ah.hub.OpenSession(sessA) })
	ah.waitFor(t, 5*time.Second, "首次打开 A", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		return c != nil && !c.Opening && c.Conv != nil && len(c.Conv.Items()) == 2
	})
	ah.do(func() { ah.hub.OpenSession(sessB) })
	ah.waitFor(t, 5*time.Second, "切到 B 并缓存 A", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		_, cached := ah.hub.snapshotCache().Get(backendID, "sA")
		return c != nil && !c.Opening && c.Session.ID == "sB" && cached
	})

	// 2. 切回 A：阻塞后台 conv.open，验证 0ms SWR 立即可见 + 携带 SyncHint
	openGate := make(chan struct{})
	entered := make(chan struct{})
	setHandlers(openGate, entered, func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sA","title":"会话 A","earlier":2,"items_sync":"unchanged","items_epoch":"eA1","items_digest":"dA2","items_prev_digest":"dA1"}`)
		return nil, nil
	})

	var (
		muDone   sync.Mutex
		doneConv *chat.Conversation
		doneErr  error
		doneOK   bool
		convID   string
		swrConv  *chat.Conversation
	)
	ah.do(func() {
		convID = ah.hub.openConv(openRequest{
			foreground: true,
			backend:    backendID,
			session:    sessA,
			done: func(conv *chat.Conversation, _ string, err error) {
				muDone.Lock()
				doneConv, doneErr, doneOK = conv, err, true
				muDone.Unlock()
			},
		})
		swrChat := ah.hub.Conv(convID)
		if swrChat == nil || !swrChat.Opening || swrChat.Conv == nil || !swrChat.Conv.Seeded() {
			t.Fatalf("切回 A 时应同步提供 Seeded Conversation 且 Opening=true：%v", swrChat)
		}
		swrConv = swrChat.Conv
		if got := swrConv.Items(); len(got) != 2 || got[0].Text != "A 问题" {
			t.Fatalf("0ms SWR 条目未预填：%v", got)
		}
		u0 := swrConv.ReadSince(0, 0, false)
		if len(u0.Items) != 1 || len(u0.Items[0].Items) != 2 {
			t.Fatalf("0ms ReadSince 应立即可读缓存条目：%v", u0.Items)
		}
	})
	<-entered

	// 放行 conv.open（命中 unchanged）
	close(openGate)
	ah.waitFor(t, 5*time.Second, "unchanged 校验完成", func() bool {
		muDone.Lock()
		ok := doneOK
		muDone.Unlock()
		c := ah.hub.Conv(convID)
		return ok && c != nil && !c.Opening
	})
	muDone.Lock()
	if doneErr != nil || doneConv != swrConv {
		muDone.Unlock()
		t.Fatalf("切回校验完成状态异常：err=%v convMatch=%v", doneErr, doneConv == swrConv)
	}
	muDone.Unlock()
	mu.Lock()
	paramsCopy := sentParams
	mu.Unlock()
	syncHint, _ := paramsCopy["sync"].(*coreapi.SyncHint)
	if syncHint == nil || syncHint.Epoch != "eA1" || syncHint.Count != 2 || syncHint.Digest != "dA2" {
		t.Fatalf("conv.open 未携带缓存 sync hint：%v (%T)", paramsCopy, paramsCopy["sync"])
	}
	if got := swrConv.Items(); len(got) != 2 {
		t.Fatalf("unchanged 应保留原有 2 条消息，实际 %d", len(got))
	}

	// 3. 切到 B 再切回 A：核心推来 tail append
	setHandlers(nil, nil, func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Params["session"] == "sB" {
			l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sB","title":"会话 B"}`)
			l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","full":true,"at":0,"remove":0,"epoch":"eB1","digest":"dB1","items":[{"kind":"user","id":"b1","text":"B 问题"}]}`)
			return nil, nil
		}
		l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sA","title":"会话 A","earlier":2}`)
		l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","at":2,"remove":0,"epoch":"eA1","digest":"dA3","prev_digest":"dA2","items":[{"kind":"user","id":"a3","text":"A 新问"}]}`)
		return nil, nil
	})
	ah.do(func() { ah.hub.OpenSession(sessB) })
	ah.waitFor(t, 5*time.Second, "第二次切到 B", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		return c != nil && !c.Opening && c.Session.ID == "sB"
	})
	ah.do(func() { ah.hub.OpenSession(sessA) })
	ah.waitFor(t, 5*time.Second, "tail append 完成", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		return c != nil && !c.Opening && c.Conv != nil && len(c.Conv.Items()) == 3
	})
	ah.do(func() {
		reChat := ah.hub.Conv(ah.hub.ForegroundID())
		if got := reChat.Conv.Items(); got[2].Text != "A 新问" || reChat.Conv.SyncCursor().Digest != "dA3" {
			t.Fatalf("tail append 拼接或游标不对：items=%v cur=%+v", got, reChat.Conv.SyncCursor())
		}
	})

	// 4. 切到 B 再切回 A：epoch 改变，核心回退 Full: true 整份替换
	ah.do(func() { ah.hub.OpenSession(sessB) })
	ah.waitFor(t, 5*time.Second, "第三次切到 B", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		return c != nil && !c.Opening && c.Session.ID == "sB"
	})
	setHandlers(nil, nil, func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sA","title":"会话 A","earlier":0}`)
		l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","full":true,"at":0,"remove":0,"epoch":"eA2","digest":"dA_new","items":[{"kind":"user","id":"r1","text":"剪后重来"}]}`)
		return nil, nil
	})
	ah.do(func() { ah.hub.OpenSession(sessA) })
	ah.waitFor(t, 5*time.Second, "epoch 变更全量替换", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		return c != nil && !c.Opening && c.Conv != nil && c.Conv.SyncCursor().Epoch == "eA2"
	})
	ah.do(func() {
		epChat := ah.hub.Conv(ah.hub.ForegroundID())
		if got := epChat.Conv.Items(); len(got) != 1 || got[0].Text != "剪后重来" {
			t.Fatalf("epoch 改变未全量替换：items=%v", got)
		}
	})

	// 5. 打开失败不得破坏/覆盖原有有效缓存
	setHandlers(nil, nil, func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sB","title":"会话 B"}`)
		l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","full":true,"at":0,"remove":0,"epoch":"eB1","digest":"dB1","items":[{"kind":"user","id":"b1","text":"B 问题"}]}`)
		return nil, nil
	})
	ah.do(func() { ah.hub.OpenSession(sessB) })
	ah.waitFor(t, 5*time.Second, "第五步切到 B", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		_, ok := ah.hub.snapshotCache().Get(backendID, "sA")
		return c != nil && !c.Opening && c.Session.ID == "sB" && ok
	})

	setHandlers(nil, nil, func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		return nil, errors.New("network drop")
	})
	ah.do(func() { ah.hub.OpenSession(sessA) })
	ah.waitFor(t, 5*time.Second, "打开失败进入错误态", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		return c != nil && !c.Opening && c.Problem != nil
	})
	ah.do(func() {
		failedChat := ah.hub.Conv(ah.hub.ForegroundID())
		if failedChat.Conv != nil {
			t.Fatalf("打开失败后应清空 Conv：%v", failedChat)
		}
		afterFailSnap, ok := ah.hub.snapshotCache().Get(backendID, "sA")
		if !ok || afterFailSnap.Cursor.Epoch != "eA2" {
			t.Fatalf("失败重开不得污染原有有效快照：ok=%v cur=%+v", ok, afterFailSnap.Cursor)
		}
	})

	// 6. 删除会话后必须清理对应缓存
	deletedDone := make(chan struct{})
	ah.do(func() {
		ah.hub.Delete([]hostlink.Session{sessA}, func([]hostlink.Session) func() {
			return func() { close(deletedDone) }
		}, func(error) {})
	})
	<-deletedDone
	ah.waitFor(t, 5*time.Second, "删除清理缓存", func() bool {
		_, ok := ah.hub.snapshotCache().Get(backendID, "sA")
		return !ok
	})
}

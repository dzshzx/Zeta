package mobile

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
)

func TestBackgroundRPCsGoToTheirConvID(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	st := fullState(t, c)
	fgID, id := st.ForegroundConvID, st.Devices[0].ID
	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{"backend": id, "session_id": "sid-bg", "text": "hello bg"})
	if bg.ConvID == "" || bg.ConvID == fgID {
		t.Fatalf("unexpected bg conv_id=%q fg=%q", bg.ConvID, fgID)
	}
	var bgName string
	c.Do(func() {
		bgName = c.hub.Conv(bg.ConvID).Conv.Name()
	})
	l.Took()

	for _, removed := range []string{"bg.send", "bg.stop", "bg.reply_prompt", "bg.list", "bg.watch"} {
		if got := failure(c, removed, `{"conv_id":"`+bg.ConvID+`"}`); !strings.Contains(got, "unknown method") {
			t.Fatalf("%s should be removed, got %q", removed, got)
		}
	}

	wantNotOpen := locales.Err(locales.MobileChatNotOpen).Error()
	if got := failure(c, "interrupt", `{"conv_id":"stale"}`); !strings.Contains(got, wantNotOpen) {
		t.Fatalf("interrupt stale conv_id = %q, want %q", got, wantNotOpen)
	}

	call[map[string]bool](t, c, "answer", map[string]any{"conv_id": bg.ConvID, "request_id": "p1", "reply": map[string]string{"kind": "allow"}})
	if x := tookCall(t, c, changed, l, "conv.answer"); x.Conv() != bgName || x.Str("request_id") != "p1" {
		t.Fatalf("answer with conv_id = %s, want on %q", x.JSON(), bgName)
	}
	call[map[string]bool](t, c, "interrupt", map[string]any{"conv_id": bg.ConvID})
	if x := tookCall(t, c, changed, l, "conv.interrupt"); x.Conv() != bgName {
		t.Fatalf("interrupt with conv_id went to %q, want %q", x.Conv(), bgName)
	}
	call[map[string]bool](t, c, "phone.reply", map[string]any{"backend": id, "request_id": "mcp-bg", "response": map[string]bool{"ok": true}})
	if x := tookCall(t, c, changed, l, "phone.reply"); x.Str("request_id") != "mcp-bg" {
		t.Fatalf("phone.reply = %s, want request_id mcp-bg", x.JSON())
	}
	call[map[string]bool](t, c, "bg.leave", map[string]string{"conv_id": bg.ConvID})
	if x := tookCall(t, c, changed, l, "conv.close"); x.Conv() != bgName {
		t.Fatalf("bg.leave closed %q, want %q", x.Conv(), bgName)
	}
	stAfter := fullState(t, c)
	if stAfter.ConvByID(bg.ConvID) != nil {
		t.Fatalf("bg conv still present after leave: %+v", stAfter.Conversations)
	}
	if cur := stAfter.ForegroundChat(); cur == nil || cur.ConvID != fgID {
		t.Fatalf("foreground chat disturbed: %+v", cur)
	}
}

func TestAllowAllPassedInBackgroundAndChatSend(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	id := fullState(t, c).Devices[0].ID
	l.Took()

	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{
		"backend":    id,
		"session_id": "sid-agy-bg",
		"harness":    "agy",
		"text":       "定时巡检",
		"mode":       "default",
		"allow_all":  true,
	})
	openSend := tookCall(t, c, changed, l, "conv.send")
	if openSend.Str("mode") != "default" || !strings.Contains(openSend.JSON(), `"allow_all":true`) {
		t.Fatalf("bg.open_and_send conv.send = %s", openSend.JSON())
	}

	l.Took()
	call[map[string]bool](t, c, "chat.send", map[string]any{
		"conv_id":   bg.ConvID,
		"text":      "再次巡检",
		"mode":      "plan",
		"allow_all": true,
	})
	bgSend := tookCall(t, c, changed, l, "conv.send")
	if bgSend.Str("mode") != "plan" || !strings.Contains(bgSend.JSON(), `"allow_all":true`) {
		t.Fatalf("chat.send(conv_id) conv.send = %s", bgSend.JSON())
	}

	l.Took()
	call[map[string]bool](t, c, "chat.send", map[string]any{
		"text":      "前台运行",
		"mode":      "auto",
		"allow_all": true,
	})
	chatSend := tookCall(t, c, changed, l, "conv.send")
	if chatSend.Str("mode") != "auto" || !strings.Contains(chatSend.JSON(), `"allow_all":true`) {
		t.Fatalf("chat.send conv.send = %s", chatSend.JSON())
	}
}

func TestChatMethodsWithConvIDTargetThatConv(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	st := fullState(t, c)
	fgID, id := st.ForegroundConvID, st.Devices[0].ID
	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{"backend": id, "session_id": "sid-other"})
	l.Took()
	var fgName, bgName string
	c.Do(func() {
		fgName = c.hub.Conv(fgID).Conv.Name()
		bgName = c.hub.Conv(bg.ConvID).Conv.Name()
	})

	call[map[string]bool](t, c, "chat.prepare", map[string]any{"conv_id": bg.ConvID})
	if x := tookCall(t, c, changed, l, "conv.prepare"); x.Conv() != bgName {
		t.Fatalf("chat.prepare with conv_id went to %q, want %q", x.Conv(), bgName)
	}
	call[map[string]bool](t, c, "chat.send", map[string]any{
		"conv_id": bg.ConvID,
		"text":    "问一句",
		"images":  []map[string]any{{"media_type": "image/png", "data": []byte("png")}},
	})
	send := tookCall(t, c, changed, l, "conv.send")
	if send.Conv() != bgName || !strings.Contains(send.JSON(), `"images"`) {
		t.Fatalf("chat.send with conv_id = %s, want on %q with images", send.JSON(), bgName)
	}
	if cur := fullState(t, c).ForegroundChat(); cur == nil || cur.ConvID != fgID {
		t.Fatalf("foreground chat disturbed: %+v", cur)
	}

	call[map[string]bool](t, c, "chat.send", map[string]any{"text": "前台"})
	if x := tookCall(t, c, changed, l, "conv.send"); x.Conv() != fgName {
		t.Fatalf("chat.send without conv_id went to %q, want %q", x.Conv(), fgName)
	}

	wantNotOpen := locales.Err(locales.MobileChatNotOpen).Error()
	if got := failure(c, "chat.send", `{"conv_id":"stale","text":"hi"}`); !strings.Contains(got, wantNotOpen) {
		t.Fatalf("chat.send stale conv_id = %q, want %q", got, wantNotOpen)
	}
}

func TestChatSendUnattendedMarksKeepAlive(t *testing.T) {
	c, _, _, changed := openChat(t, nil)
	st := fullState(t, c)
	fgID, id := st.ForegroundConvID, st.Devices[0].ID

	call[OKReply](t, c, "chat.send", map[string]any{
		"conv_id": fgID,
		"text":    "定时续发",
		"unattended": map[string]any{
			"run_id":         "run-42",
			"name":           "每日巡检",
			"source":         "schedule",
			"only_on_change": true,
		},
	})

	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && !ch.Opening && ch.ConvID != fgID
	})

	var keepAlive bool
	var runID string
	c.Do(func() {
		if ch := c.hub.Conv(fgID); ch != nil {
			keepAlive = ch.KeepAlive
			if ch.Unattended != nil {
				runID = ch.Unattended.RunID
			}
		}
	})
	if !keepAlive || runID != "run-42" {
		t.Fatalf("expected keepAlive=true runID=run-42, got keepAlive=%v runID=%q", keepAlive, runID)
	}
	if stNow := fullState(t, c); stNow.ConvByID(fgID) == nil {
		t.Fatalf("conversations missing kept-alive %q: %+v", fgID, stNow.Conversations)
	}

	call[OKReply](t, c, "bg.leave", map[string]string{"conv_id": fgID})
	if stNow := fullState(t, c); stNow.ConvByID(fgID) != nil {
		t.Fatalf("conversations still has %q after bg.leave: %+v", fgID, stNow.Conversations)
	}
}

func TestChatSendFailureReturnsRPCErrorDirectly(t *testing.T) {
	c, _, _, _ := openChat(t, func(x hubtest.Call) (json.RawMessage, error) {
		if x.Method == "conv.send" {
			return nil, errors.New("reconnecting rejected")
		}
		return nil, nil
	})
	got := failure(c, "chat.send", `{"text":"发不出去的消息"}`)
	if !strings.Contains(got, "reconnecting rejected") {
		t.Fatalf("chat.send error = %q, want reconnecting rejected", got)
	}
	rawState := string(c.Call("state.delta", []byte(`{"since":0}`)))
	if strings.Contains(rawState, `"failed"`) && strings.Contains(rawState, "reconnecting rejected") {
		t.Fatalf("chat.send failure leaked into state JSON: %s", rawState)
	}
}

func TestConcurrentChatCallsDoNotBlockCrossConvOrUrgentOps(t *testing.T) {
	sendEntered := make(chan struct{})
	releaseSend := make(chan struct{})
	var mu sync.Mutex
	seenOtherSend := false
	seenInterrupt := false
	seenAnswer := false
	var fgName, bgName string

	c, _, _, _ := openChat(t, func(x hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		fn, bn := fgName, bgName
		mu.Unlock()
		switch x.Method {
		case "conv.send":
			if x.Conv() == fn && x.Str("text") == "slow-a" {
				close(sendEntered)
				<-releaseSend
			} else if x.Conv() == bn && x.Str("text") == "fast-b" {
				mu.Lock()
				seenOtherSend = true
				mu.Unlock()
			}
		case "conv.interrupt":
			if x.Conv() == fn {
				mu.Lock()
				seenInterrupt = true
				mu.Unlock()
			}
		case "conv.answer":
			if x.Conv() == fn && x.Str("request_id") == "p-urgent" {
				mu.Lock()
				seenAnswer = true
				mu.Unlock()
			}
		}
		return nil, nil
	})
	st := fullState(t, c)
	fgID, id := st.ForegroundConvID, st.Devices[0].ID
	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{"backend": id, "session_id": "sid-b"})
	c.Do(func() {
		mu.Lock()
		fgName = c.hub.Conv(fgID).Conv.Name()
		bgName = c.hub.Conv(bg.ConvID).Conv.Name()
		mu.Unlock()
	})

	slowDone := make(chan string, 1)
	go func() {
		slowDone <- failure(c, "chat.send", `{"conv_id":"`+fgID+`","text":"slow-a"}`)
	}()

	select {
	case <-sendEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("slow-a conv.send did not start")
	}

	call[OKReply](t, c, "chat.send", map[string]any{"conv_id": bg.ConvID, "text": "fast-b"})
	call[OKReply](t, c, "interrupt", map[string]any{"conv_id": fgID})
	call[OKReply](t, c, "answer", map[string]any{
		"conv_id":    fgID,
		"request_id": "p-urgent",
		"reply":      map[string]string{"kind": "allow"},
	})

	mu.Lock()
	ok := seenOtherSend && seenInterrupt && seenAnswer
	mu.Unlock()
	if !ok {
		t.Fatalf("concurrent calls blocked: otherSend=%v interrupt=%v answer=%v", seenOtherSend, seenInterrupt, seenAnswer)
	}

	close(releaseSend)
	select {
	case errMsg := <-slowDone:
		if errMsg != "" {
			t.Fatalf("slow-a failed: %s", errMsg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("slow-a did not finish after release")
	}
}

func TestOpenAndSendCarriesImagesAndPreset(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	id := fullState(t, c).Devices[0].ID
	l.Took()
	call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{
		"backend": id,
		"effort":  "low",
		"hint":    "assistant",
		"text":    "看看屏幕",
		"images":  []map[string]any{{"media_type": "image/png", "data": []byte("png")}},
	})
	var took []hubtest.Call
	until(t, c, changed, func() bool {
		took = append(took, l.Took()...)
		return slices.ContainsFunc(took, func(x hubtest.Call) bool { return x.Method == "conv.send" })
	})
	pi := slices.IndexFunc(took, func(x hubtest.Call) bool { return x.Method == "conv.preset" })
	si := slices.IndexFunc(took, func(x hubtest.Call) bool { return x.Method == "conv.send" })
	if pi < 0 || pi > si || !strings.Contains(took[pi].JSON(), `"low"`) {
		t.Fatalf("want conv.preset with effort before conv.send, got %+v", took)
	}
	send := took[si]
	if !strings.Contains(send.JSON(), `"images"`) || !strings.Contains(send.JSON(), "看看屏幕") {
		t.Fatalf("conv.send = %s", send.JSON())
	}
}

// 打开途中核心关了，没人再回调：要自己醒过来，不然 shutdown 一直等它。
func TestBackgroundOpenEndsWhenTheCoreCloses(t *testing.T) {
	c, d, _ := newWatchedCore(t)
	opening := setupBlockingOpenChat(t, d)
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	raw, _ := json.Marshal(map[string]string{"backend": fullState(t, c).Devices[0].ID, "text": "hi"})
	got := make(chan error, 1)
	go c.CallValueWith("bg.open_and_send", raw, func(_ any, err error) { got <- err })
	waitChan(t, opening, "conv.open")
	c.Close()
	select {
	case err := <-got:
		if err == nil {
			t.Fatal("核心关了却报成功")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bg.open_and_send 在核心关闭后还在等")
	}
}

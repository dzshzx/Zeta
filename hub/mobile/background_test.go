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

// 统一对话方法（chat.send / interrupt / answer / conv.mcp_reply）带 conv_id 时落到对应后台对话上，
// 聊天窗格不动；已删除的 bg.send / bg.stop / bg.reply_prompt / bg.list / bg.watch 返回 unknown method。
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
	call[map[string]bool](t, c, "conv.mcp_reply", map[string]any{"conv_id": bg.ConvID, "request_id": "mcp-bg", "response": map[string]bool{"ok": true}})
	if x := tookCall(t, c, changed, l, "conv.mcp_reply"); x.Conv() != bgName || x.Str("request_id") != "mcp-bg" {
		t.Fatalf("conv.mcp_reply = %s, want on %q", x.JSON(), bgName)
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

	// 1. bg.open_and_send 透传 allow_all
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

	// 2. chat.send 带 conv_id 透传 allow_all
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

	// 3. chat.send（前台）透传 allow_all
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

// 聊天页方法带 conv_id 时只对那个编号的对话做：聊天窗格不换，请求落在后台对话上；编号对不上时报未打开。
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

	// 不带 conv_id 的照旧对聊天窗格做
	call[map[string]bool](t, c, "chat.send", map[string]any{"text": "前台"})
	if x := tookCall(t, c, changed, l, "conv.send"); x.Conv() != fgName {
		t.Fatalf("chat.send without conv_id went to %q, want %q", x.Conv(), fgName)
	}

	wantNotOpen := locales.Err(locales.MobileChatNotOpen).Error()
	if got := failure(c, "chat.send", `{"conv_id":"stale","text":"hi"}`); !strings.Contains(got, wantNotOpen) {
		t.Fatalf("chat.send stale conv_id = %q, want %q", got, wantNotOpen)
	}
}

// chat.send 携带非空 unattended 时在同一 convTable 更新中置 keepAlive=true 并记录 unattended 元数据：
// 即使对话离开前台且空闲也不会被回收，直到显式 bg.leave。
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

	// 切到新对话：原对话即使空闲也因 keepAlive 留在后台并保留 unattended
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

// chat.send 失败（如断线重连被拒）直接经 RPC 返回错误，不再污染全局状态也不再输出 chat.failed。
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

// 多会话并发下，A 会话慢 chat.send 阻塞时不阻塞 B 会话的 chat.send，也不阻塞 A 会话自身的 interrupt / answer。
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

	// 在 slow-a 阻塞期间，B 会话发送、A 会话 interrupt 与 answer 全部立即完成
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

// bg.open_and_send 带的图随第一条一起发出，模型与思考强度先经 conv.preset 定好。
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
	// tookCall 一次取走连接上收到的全部请求：conv.preset 与 conv.send 一起收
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

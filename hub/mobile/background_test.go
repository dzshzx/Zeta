package mobile

import (
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
)

// 后台对话的几个方法照 conv_id 落到那个后台对话上，聊天窗格不动；编号对不上时报未打开。哪些编号认、空编号和假编号
// 怎么处理由中枢的 TestBackgroundOpsRequireKnownConvID、TestBackgroundLeaveWithUnknownOrEmptyIDIsNoop、
// TestMCPReplyEmptyHitsForegroundAndKeyOnlyOpenWorks 测，这里只看 JSON 参数带对了。
func TestBackgroundRPCsGoToTheirConvID(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	st := call[State](t, c, "state", nil)
	fgID, id := st.Chat.ConvID, st.Devices[0].ID
	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{"backend": id, "session_id": "sid-bg", "text": "hello bg"})
	if bg.ConvID == "" || bg.ConvID == fgID {
		t.Fatalf("unexpected bg conv_id=%q fg=%q", bg.ConvID, fgID)
	}
	var bgName string
	c.Do(func() {
		s, _ := c.hub.BackgroundSession(bg.ConvID)
		bgName = s.Conv.Name()
	})
	l.Took()

	wantNotOpen := locales.Err(locales.MobileChatNotOpen).Error()
	if got := failure(c, "bg.stop", `{"conv_id":"stale"}`); !strings.Contains(got, wantNotOpen) {
		t.Fatalf("bg.stop stale conv_id = %q, want %q", got, wantNotOpen)
	}

	call[map[string]bool](t, c, "bg.reply_prompt", map[string]any{"conv_id": bg.ConvID, "request_id": "p1", "reply": map[string]string{"kind": "allow"}})
	if x := tookCall(t, c, changed, l, "conv.answer"); x.Conv() != bgName || x.Str("request_id") != "p1" {
		t.Fatalf("bg.reply_prompt = %s, want on %q", x.JSON(), bgName)
	}
	call[map[string]bool](t, c, "bg.stop", map[string]any{"conv_id": bg.ConvID})
	if x := tookCall(t, c, changed, l, "conv.interrupt"); x.Conv() != bgName {
		t.Fatalf("bg.stop went to %q, want %q", x.Conv(), bgName)
	}
	call[map[string]bool](t, c, "conv.mcp_reply", map[string]any{"conv_id": bg.ConvID, "request_id": "mcp-bg", "response": map[string]bool{"ok": true}})
	if x := tookCall(t, c, changed, l, "conv.mcp_reply"); x.Conv() != bgName || x.Str("request_id") != "mcp-bg" {
		t.Fatalf("conv.mcp_reply = %s, want on %q", x.JSON(), bgName)
	}
	call[map[string]bool](t, c, "bg.leave", map[string]string{"conv_id": bg.ConvID})
	if x := tookCall(t, c, changed, l, "conv.close"); x.Conv() != bgName {
		t.Fatalf("bg.leave closed %q, want %q", x.Conv(), bgName)
	}
	if list := call[[]BackgroundInfo](t, c, "bg.list", nil); len(list) != 0 {
		t.Fatalf("bg.list after leave = %+v", list)
	}
	if cur := call[State](t, c, "state", nil).Chat; cur == nil || cur.ConvID != fgID {
		t.Fatalf("foreground chat disturbed: %+v", cur)
	}
}

func TestAllowAllPassedInBackgroundAndChatSend(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	id := call[State](t, c, "state", nil).Devices[0].ID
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

	// 2. bg.send 透传 allow_all
	l.Took()
	call[map[string]bool](t, c, "bg.send", map[string]any{
		"conv_id":   bg.ConvID,
		"text":      "再次巡检",
		"mode":      "plan",
		"allow_all": true,
	})
	bgSend := tookCall(t, c, changed, l, "conv.send")
	if bgSend.Str("mode") != "plan" || !strings.Contains(bgSend.JSON(), `"allow_all":true`) {
		t.Fatalf("bg.send conv.send = %s", bgSend.JSON())
	}

	// 3. chat.send 透传 allow_all
	l.Took()
	call[map[string]bool](t, c, "chat.send", map[string]any{
		"text":      "前台后台运行",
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
	st := call[State](t, c, "state", nil)
	fgID, id := st.Chat.ConvID, st.Devices[0].ID
	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{"backend": id, "session_id": "sid-other"})
	l.Took()
	var fgName, bgName string
	c.Do(func() {
		fgName = c.hub.Chat().Conv.Name()
		s, _ := c.hub.BackgroundSession(bg.ConvID)
		bgName = s.Conv.Name()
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
	if cur := call[State](t, c, "state", nil).Chat; cur == nil || cur.ConvID != fgID {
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

// bg.open_and_send 带的图随第一条一起发出，模型与思考强度先经 conv.preset 定好。
func TestOpenAndSendCarriesImagesAndPreset(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	id := call[State](t, c, "state", nil).Devices[0].ID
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

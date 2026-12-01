package mobile

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
)

func TestBackgroundRPCsRequireKnownConvID(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	st := call[State](t, c, "state", nil)
	fgID := st.Chat.ConvID
	if fgID == "" {
		t.Fatal("foreground conv_id is empty")
	}
	id := st.Devices[0].ID
	l.Took()

	// Empty or unknown conv_id must fail even if backend/session_id/key are provided.
	wantNotOpen := locales.Err(locales.MobileChatNotOpen).Error()
	for _, params := range []string{
		`{"conv_id":"","backend":"` + id + `","session_id":"s1","key":"k1","text":"hi"}`,
		`{"conv_id":"stale-1","backend":"` + id + `","session_id":"s1","key":"k1","text":"hi"}`,
	} {
		if got := failure(c, "bg.send", params); !strings.Contains(got, wantNotOpen) {
			t.Fatalf("bg.send(%s) = %q, want %q", params, got, wantNotOpen)
		}
		if got := failure(c, "bg.stop", params); !strings.Contains(got, wantNotOpen) {
			t.Fatalf("bg.stop(%s) = %q, want %q", params, got, wantNotOpen)
		}
	}
	replyMissing := `{"conv_id":"","backend":"` + id + `","session_id":"s1","request_id":"p1","reply":{"kind":"allow"}}`
	if got := failure(c, "bg.reply_prompt", replyMissing); !strings.Contains(got, wantNotOpen) {
		t.Fatalf("bg.reply_prompt empty conv_id = %q, want %q", got, wantNotOpen)
	}
	if got := failure(c, "bg.reply_prompt", `{"conv_id":"stale","request_id":"p1","reply":{"kind":"allow"}}`); !strings.Contains(got, wantNotOpen) {
		t.Fatalf("bg.reply_prompt stale conv_id = %q, want %q", got, wantNotOpen)
	}
	// 打开对话后中枢自己会读一次模型目录（config.models.read），什么时候发出不一定：只看有没有发给对话的请求
	for _, call := range l.Took() {
		if strings.HasPrefix(call.Method, "conv.") {
			t.Fatalf("rejected bg RPCs emitted core call: %+v", call)
		}
	}

	// Open a real background conversation and verify conv_id targeting + bg.leave + conv.mcp_reply.
	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{
		"backend":    id,
		"session_id": "sid-bg",
		"text":       "hello bg",
	})
	if bg.ConvID == "" || bg.ConvID == fgID {
		t.Fatalf("unexpected bg conv_id=%q fg=%q", bg.ConvID, fgID)
	}
	l.Took()

	// bg.leave with empty or unknown conv_id is a no-op that leaves both foreground and background untouched.
	for _, params := range []string{
		`{"conv_id":"","backend":"` + id + `","session_id":"sid-bg"}`,
		`{"conv_id":"stale","backend":"` + id + `","session_id":"sid-bg"}`,
	} {
		call[map[string]bool](t, c, "bg.leave", json.RawMessage(params))
	}
	if calls := l.Took(); len(calls) != 0 {
		t.Fatalf("stale/empty bg.leave emitted calls: %+v", calls)
	}
	if list := call[[]BackgroundInfo](t, c, "bg.list", nil); len(list) != 1 || list[0].ConvID != bg.ConvID {
		t.Fatalf("bg.list after noop leave = %+v", list)
	}
	if cur := call[State](t, c, "state", nil).Chat; cur == nil || cur.ConvID != fgID {
		t.Fatalf("foreground chat disturbed: %+v", cur)
	}

	// conv.mcp_reply: empty conv_id targets foreground chat; stale non-empty conv_id fails; valid bg conv_id targets bg.
	call[map[string]bool](t, c, "conv.mcp_reply", map[string]any{
		"conv_id":    "",
		"request_id": "mcp-fg",
		"response":   map[string]bool{"ok": true},
	})
	fgCall := tookCall(t, c, changed, l, "conv.mcp_reply")
	var fgConvName string
	c.Do(func() { fgConvName = c.hub.Chat().Conv.Name() })
	if fgCall.Conv() != fgConvName {
		t.Fatalf("empty conv.mcp_reply went to %q, want fg %q", fgCall.Conv(), fgConvName)
	}
	if got := failure(c, "conv.mcp_reply", `{"conv_id":"stale","backend":"`+id+`","session_id":"sid-bg","request_id":"mcp-x","response":{}}`); !strings.Contains(got, wantNotOpen) {
		t.Fatalf("stale conv.mcp_reply = %q, want %q", got, wantNotOpen)
	}
	call[map[string]bool](t, c, "conv.mcp_reply", map[string]any{
		"conv_id":    bg.ConvID,
		"request_id": "mcp-bg",
		"response":   map[string]bool{"ok": true},
	})
	bgCall := tookCall(t, c, changed, l, "conv.mcp_reply")
	var bgConvName string
	c.Do(func() {
		s, _ := c.hub.BackgroundSession(bg.ConvID)
		bgConvName = s.Conv.Name()
	})
	if bgCall.Conv() != bgConvName {
		t.Fatalf("bg conv.mcp_reply went to %q, want bg %q", bgCall.Conv(), bgConvName)
	}

	// Valid bg.leave closes only the targeted background conversation.
	call[map[string]bool](t, c, "bg.leave", map[string]string{"conv_id": bg.ConvID})
	closeCall := tookCall(t, c, changed, l, "conv.close")
	if closeCall.Conv() != bgConvName {
		t.Fatalf("bg.leave closed %q, want %q", closeCall.Conv(), bgConvName)
	}
	if list := call[[]BackgroundInfo](t, c, "bg.list", nil); len(list) != 0 {
		t.Fatalf("bg.list after leave = %+v", list)
	}
	if cur := call[State](t, c, "state", nil).Chat; cur == nil || cur.ConvID != fgID {
		t.Fatalf("foreground chat after bg.leave = %+v", cur)
	}

	var _ hubtest.Call = fgCall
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

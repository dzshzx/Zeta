package hub

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
)

// bgConvs 返回已就绪的非前台对话列表，便于校验后台托管集合。
func bgConvs(h *Hub) []*Chat {
	var out []*Chat
	for _, c := range h.Convs() {
		if !c.Foreground && !c.Opening && c.Conv != nil {
			out = append(out, c)
		}
	}
	return out
}

// 按 convID 执行对话操作只认已知编号：空编号或找不到的编号直接报错，既不去后台打开也不会落到前台对话上。
func TestConvOpsRequireKnownConvID(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	fgID := h.NewChatOn(remote.ID)
	current := h.Conv(fgID).Conv
	link := d.Chat(remote.ID)
	link.Took()

	wantNotOpen := locales.Err(locales.MobileChatNotOpen).Error()
	assertNotOpen := func(name, id string, do func(context.Context, *chat.Conversation) error) {
		t.Helper()
		var gotErr error
		called := false
		h.RunOnConv(context.Background(), id, do, func(err error) { called, gotErr = true, err })
		if !called || gotErr == nil || !strings.Contains(gotErr.Error(), wantNotOpen) {
			t.Fatalf("%s(%q): called=%v err=%v, want %q", name, id, called, gotErr, wantNotOpen)
		}
	}
	for _, badID := range []string{"", "gone", remote.ID + "/w99"} {
		assertNotOpen("Send", badID, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Send(ctx, coreapi.Outgoing{Text: "hello"})
		})
		assertNotOpen("Interrupt", badID, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Interrupt(ctx)
		})
		assertNotOpen("Answer", badID, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Answer(ctx, "p1", prompt.Reply{Kind: prompt.ReplyAllow})
		})
	}
	if calls := link.Took(); len(calls) != 0 {
		t.Fatalf("stale/empty ids triggered core calls: %v", methodsOf(calls))
	}
	if h.Conv(h.ForegroundID()).Conv != current {
		t.Fatal("stale/empty ids must not switch or clear the chat pane")
	}

	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: remote.ID, SessionID: "sid-old"})
	bg := h.Conv(bgID)
	if bg == nil || bg.Conv == nil {
		t.Fatal("background session not found")
	}
	link.Took()

	var replyErr, sendErr error
	h.RunOnConv(context.Background(), bgID, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Answer(ctx, "p1", prompt.Reply{Kind: prompt.ReplyAllow})
	}, func(err error) { replyErr = err })
	h.RunOnConv(context.Background(), bgID, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Send(ctx, coreapi.Outgoing{Text: "hi"})
	}, func(err error) { sendErr = err })
	calls := link.Took()
	answer, send := findCall(calls, "conv.answer"), findCall(calls, "conv.send")
	if replyErr != nil || sendErr != nil || answer == nil || send == nil ||
		answer.Conv() != bg.Conv.Name() || send.Conv() != bg.Conv.Name() ||
		answer.Conv() == current.Name() || answer.Str("request_id") != "p1" {
		t.Fatalf("reply=%v send=%v calls=%v (bg=%q current=%q)", replyErr, sendErr, methodsOf(calls), bg.Conv.Name(), current.Name())
	}
	if h.Conv(h.ForegroundID()).Conv != current {
		t.Fatal("background ops must not switch the chat pane")
	}
}

type codedErr string

func (e codedErr) Error() string { return string(e) }
func (e codedErr) Code() string  { return string(e) }

// 还没有会话号的对话按核心的 key 重开到聊天窗格；核心里已经没有它时照新对话打开。
func TestReopenChatByKeyFallsBackWhenGone(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	h.ReopenChat(remote.ID, "k-alive", "/srv/app", "")
	link := d.Chat(remote.ID)
	open := findCall(link.Took(), "conv.open")
	if open == nil || open.Str("key") != "k-alive" || open.Str("cwd") != "/srv/app" {
		t.Fatalf("conv.open = %v", open)
	}

	link.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.open" && c.Str("key") != "" {
			return nil, codedErr("conversation_gone")
		}
		return nil, nil
	})
	convID := h.ReopenChat(remote.ID, "k-gone", "", "")
	opens := callsOf(link.Took(), "conv.open")
	if len(opens) != 2 || opens[0].Str("key") != "k-gone" || opens[1].Str("key") != "" {
		t.Fatalf("expected keyed open then plain open, got %v", opens)
	}
	if ch := h.Conv(convID); ch == nil || ch.Conv == nil || ch.Problem != nil {
		t.Fatalf("chat after fallback: %+v", ch)
	}
}

func findCall(calls []hubtest.Call, method string) *hubtest.Call {
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Method == method {
			return &calls[i]
		}
	}
	return nil
}

func callsOf(calls []hubtest.Call, method string) []hubtest.Call {
	var out []hubtest.Call
	for _, c := range calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func methodsOf(calls []hubtest.Call) []string {
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		out = append(out, c.Method)
	}
	return out
}

// 核心推来的忙闲先到：中枢在后台打开了进行中的会话；界面接着打开同一个会话时，
// 要把后台那份换到聊天窗格，不在核心里另开一份（另开时两份各推一次答完，后台那份还一直拿着进程）。
func TestOpenSessionAdoptsBackgroundCopy(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	d.PushActivity(remote.ID, map[string]hostlink.Activity{"s-busy": {State: "answering"}})
	bgs := bgConvs(h)
	if len(bgs) != 1 || bgs[0].Session.ID != "s-busy" {
		t.Fatalf("bgConvs = %+v", bgs)
	}
	bgConv, bgID := bgs[0].Conv, bgs[0].ConvID
	link := d.Chat(remote.ID)
	link.Took()

	gotID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s-busy"})
	if open := findCall(link.Took(), "conv.open"); open != nil {
		t.Fatalf("opened a second copy: %v", open)
	}
	ch := h.Conv(h.ForegroundID())
	if ch == nil || ch.Conv != bgConv || ch.Opening || gotID != bgID {
		t.Fatalf("chat = %+v, gotID=%q want %q", ch, gotID, bgID)
	}
	if len(bgConvs(h)) != 0 {
		t.Fatal("adopted conversation still listed as background")
	}
}

// 中枢按忙闲在后台打开的对话，Leave 只认编号：未知或空编号是空操作，既不误关已有后台对话也不碰聊天窗格。
func TestLeaveWithUnknownOrEmptyIDIsNoop(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	fgID := h.NewChatOn(remote.ID)
	current := h.Conv(fgID).Conv
	d.PushActivity(remote.ID, map[string]hostlink.Activity{"s-busy": {State: "answering"}})
	bgs := bgConvs(h)
	if len(bgs) != 1 {
		t.Fatalf("background copies = %d, want 1", len(bgs))
	}
	bgID := bgs[0].ConvID
	link := d.Chat(remote.ID)
	link.Took()

	for _, badID := range []string{"stale", ""} {
		var leaveErr error
		h.Leave(badID, false, func(err error) { leaveErr = err })
		if leaveErr != nil || len(bgConvs(h)) != 1 || h.Conv(h.ForegroundID()).Conv != current || len(link.Took()) != 0 {
			t.Fatalf("leave(%q): err=%v bg=%d chatSame=%v calls=%v",
				badID, leaveErr, len(bgConvs(h)), h.Conv(h.ForegroundID()).Conv == current, methodsOf(link.Took()))
		}
	}

	var leaveErr error
	h.Leave(bgID, false, func(err error) { leaveErr = err })
	if leaveErr != nil || len(bgConvs(h)) != 0 || findCall(link.Took(), "conv.close") == nil || h.Conv(h.ForegroundID()).Conv != current {
		t.Fatalf("leave(%q): err=%v bg=%d chatSame=%v", bgID, leaveErr, len(bgConvs(h)), h.Conv(h.ForegroundID()).Conv == current)
	}
}

// 开启按运行状态自动接回时，Leave(force=false) 对仍在进行中的对话保留原对象与原编号；
// 对话不再活跃、force=true 或关闭该开关时正常关闭。
func TestLeaveWithTrackRunningKeepsActiveConv(t *testing.T) {
	t.Run("active_background_kept_until_idle", testLeaveActiveBackgroundKeptUntilIdle)
	t.Run("active_foreground_parks_with_same_id", testLeaveActiveForegroundParksWithSameID)
	t.Run("force_close_closes_active_bg", testLeaveForceClosesActiveBg)
	t.Run("track_running_disabled_closes_active_bg", testLeaveTrackRunningDisabledClosesActiveBg)
}

func testLeaveActiveBackgroundKeptUntilIdle(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	var closedIDs []string
	h.OnConvEvent(func(ev ConvEvent) {
		if ev.Type == EventConvClosed {
			closedIDs = append(closedIDs, ev.ConvID)
		}
	})

	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: remote.ID, SessionID: "s-bg"})
	bg := h.Conv(bgID)
	if bg == nil || bg.Conv == nil {
		t.Fatalf("background session %q missing", bgID)
	}
	origConv := bg.Conv
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","full":true,"session":"s-bg","busy":true}`)
	link.Took()

	var leaveErr error
	h.Leave(bgID, false, func(err error) { leaveErr = err })
	d.PushActivity(remote.ID, map[string]hostlink.Activity{"s-bg": {State: "answering"}})

	if leaveErr != nil {
		t.Fatalf("Leave active bg: %v", leaveErr)
	}
	assertNoCloseOrReopen(t, link.Took(), origConv.Name(), "session", "s-bg")
	if len(closedIDs) != 0 {
		t.Fatalf("Leave active bg emitted conv_closed for %v", closedIDs)
	}
	bgs := bgConvs(h)
	if len(bgs) != 1 || bgs[0].Conv != origConv || bgs[0].ConvID != bgID || bgs[0].Session.ID != "s-bg" {
		t.Fatalf("bgConvs = %+v, want Conv=%p ConvID=%q Session=s-bg", bgs, origConv, bgID)
	}

	// 有待确认请求即使不再 busy 也仍属活跃，继续保留
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","busy":true,"prompts":[{"request_id":"p1","kind":"permission","tool_name":"Bash"}]}`)
	link.Push(`{"type":"conv.turn","conv":"` + origConv.Name() + `","phase":"finished","outcome":"done"}`)
	if origConv.Busy() {
		t.Fatal("expected origConv.Busy() == false after turn finished")
	}
	link.Took()
	h.Leave(bgID, false, func(err error) { leaveErr = err })
	if leaveErr != nil || findCall(link.Took(), "conv.close") != nil || len(bgConvs(h)) != 1 {
		t.Fatalf("Leave with pending prompt: err=%v bg=%+v", leaveErr, bgConvs(h))
	}

	// 变为空闲后，已离场的后台对话由中枢自动关闭回收
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","busy":false,"prompts":[]}`)
	if len(bgConvs(h)) != 0 || findCall(link.Took(), "conv.close") == nil {
		t.Fatalf("idle after Leave should auto-close: bg=%+v", bgConvs(h))
	}
}

func testLeaveForceClosesActiveBg(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: remote.ID, SessionID: "s-bg"})
	bg := h.Conv(bgID)
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + bg.Conv.Name() + `","full":true,"session":"s-bg","busy":true}`)
	link.Took()

	var closeErr error
	h.Leave(bgID, true, func(err error) { closeErr = err })
	if closeErr != nil || len(bgConvs(h)) != 0 || findCall(link.Took(), "conv.close") == nil {
		t.Fatalf("Leave(force=true) active bg: err=%v bg=%+v", closeErr, bgConvs(h))
	}
}

func testLeaveActiveForegroundParksWithSameID(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	var closedIDs []string
	h.OnConvEvent(func(ev ConvEvent) {
		if ev.Type == EventConvClosed {
			closedIDs = append(closedIDs, ev.ConvID)
		}
	})

	origID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s-fg"})
	origConv := h.Conv(origID).Conv
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","full":true,"session":"s-fg","busy":true}`)
	link.Took()

	var leaveErr error
	h.Leave(origID, false, func(err error) { leaveErr = err })
	if leaveErr != nil {
		t.Fatalf("Leave active fg: %v", leaveErr)
	}
	assertNoCloseOrReopen(t, link.Took(), origConv.Name(), "session", "s-fg")
	if len(closedIDs) != 0 {
		t.Fatalf("Leave active fg emitted conv_closed for %v", closedIDs)
	}
	if h.ForegroundID() != "" {
		t.Fatalf("expected empty foreground ID, got %q", h.ForegroundID())
	}
	bgs := bgConvs(h)
	if len(bgs) != 1 || bgs[0].Conv != origConv || bgs[0].ConvID != origID || bgs[0].Session.ID != "s-fg" {
		t.Fatalf("bgConvs = %+v, want Conv=%p ConvID=%q Session=s-fg", bgs, origConv, origID)
	}
}

func testLeaveTrackRunningDisabledClosesActiveBg(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(false)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: remote.ID, SessionID: "s-bg"})
	bg := h.Conv(bgID)
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + bg.Conv.Name() + `","full":true,"session":"s-bg","busy":true}`)
	link.Took()

	var leaveErr error
	h.Leave(bgID, false, func(err error) { leaveErr = err })
	if leaveErr != nil || len(bgConvs(h)) != 0 || findCall(link.Took(), "conv.close") == nil {
		t.Fatalf("Leave with trackRunning=false: err=%v bg=%+v", leaveErr, bgConvs(h))
	}
}

// 后台还没有会话号的对话也只认编号：假编号不按 key 回退，真编号送到后台对话，conv.mcp_reply 空编号送到聊天窗格。
func TestUnnamedBackgroundConversationRequiresConvID(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	fgID := h.NewChatOn(remote.ID)
	current := h.Conv(fgID).Conv
	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: remote.ID, Text: "第一条"})
	bg := h.Conv(bgID)
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + bg.Conv.Name() + `","full":true,"key":"k-unnamed","busy":true}`)
	link.Took()

	var staleStopErr, staleMcpErr error
	h.RunOnConv(context.Background(), "stale", func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Interrupt(ctx)
	}, func(err error) { staleStopErr = err })
	h.MCPReply("stale", "mcp-0", json.RawMessage(`{}`), func(err error) { staleMcpErr = err })
	if staleStopErr == nil || staleMcpErr == nil || len(link.Took()) != 0 {
		t.Fatalf("stale ops should fail cleanly: stop=%v mcp=%v calls=%v", staleStopErr, staleMcpErr, methodsOf(link.Took()))
	}

	var stopErr, bgMcpErr, fgMcpErr error
	h.RunOnConv(context.Background(), bgID, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Interrupt(ctx)
	}, func(err error) { stopErr = err })
	h.MCPReply(bgID, "mcp-1", json.RawMessage(`{"ok":true}`), func(err error) { bgMcpErr = err })
	h.MCPReply("", "mcp-2", json.RawMessage(`{"ok":true}`), func(err error) { fgMcpErr = err })
	calls := link.Took()
	stop := findCall(calls, "conv.interrupt")
	replies := callsOf(calls, "conv.mcp_reply")
	if stopErr != nil || bgMcpErr != nil || fgMcpErr != nil || stop == nil || len(replies) != 2 ||
		stop.Conv() != bg.Conv.Name() || replies[0].Conv() != bg.Conv.Name() || replies[1].Conv() != current.Name() {
		t.Fatalf("stop=%v bgMcp=%v fgMcp=%v calls=%v", stopErr, bgMcpErr, fgMcpErr, methodsOf(calls))
	}
}

// 手机工具应答只有空编号会送到聊天窗格，非空假编号直接失败；显式带 key 后台打开仍能按 key 接回核心里那一个。
func TestMCPReplyEmptyHitsForegroundAndKeyOnlyOpenWorks(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	fgID := h.NewChatOn(remote.ID)
	current := h.Conv(fgID).Conv
	link := d.Chat(remote.ID)
	link.Took()

	var mcpErr error
	h.MCPReply("stale", "mcp-1", json.RawMessage(`{"ok":true}`), func(err error) { mcpErr = err })
	if mcpErr == nil || len(link.Took()) != 0 {
		t.Fatalf("stale MCPReply: err=%v", mcpErr)
	}

	h.MCPReply("", "mcp-fg", json.RawMessage(`{"ok":true}`), func(err error) { mcpErr = err })
	calls := link.Took()
	reply := findCall(calls, "conv.mcp_reply")
	if mcpErr != nil || reply == nil || reply.Conv() != current.Name() {
		t.Fatalf("empty convID MCPReply: err=%v calls=%v", mcpErr, methodsOf(calls))
	}

	var openID string
	var openErr error
	h.OpenBackground(BackgroundOpenSpec{Backend: remote.ID, Key: "k-first"}, func(id string, err error) { openID, openErr = id, err })
	calls = link.Took()
	open := findCall(calls, "conv.open")
	if openErr != nil || openID == "" || open == nil || open.Str("key") != "k-first" {
		t.Fatalf("key-only open: id=%q err=%v calls=%v", openID, openErr, methodsOf(calls))
	}

	link.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.open" && c.Str("key") == "k-gone" {
			return nil, codedErr("conversation_gone")
		}
		return nil, nil
	})
	h.OpenBackground(BackgroundOpenSpec{Backend: remote.ID, Key: "k-gone"}, func(id string, err error) { openID, openErr = id, err })
	calls = link.Took()
	if openErr == nil || openID != "" || len(callsOf(calls, "conv.open")) != 1 {
		t.Fatalf("gone key open: id=%q err=%v calls=%v", openID, openErr, methodsOf(calls))
	}
}

// 按 key 接回聊天窗格时，后台已经按 key 接回了同一个对话：换过来，不另开一份。
func TestReopenChatAdoptsBackgroundCopyByKey(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	h.NewChatOn(remote.ID)
	link := d.Chat(remote.ID)
	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: remote.ID, Key: "k-first"})
	bgs := bgConvs(h)
	if len(bgs) != 1 {
		t.Fatalf("bg=%d", len(bgs))
	}
	link.Push(`{"type":"conv.state","conv":"` + bgs[0].Conv.Name() + `","full":true,"key":"k-first","busy":true}`)
	link.Took()
	gotID := h.ReopenChat(remote.ID, "k-first", "", "")
	if open := findCall(link.Took(), "conv.open"); open != nil {
		t.Fatalf("opened a second copy: %v", open)
	}
	if ch := h.Conv(h.ForegroundID()); ch == nil || ch.Conv != bgs[0].Conv || gotID != bgID || len(bgConvs(h)) != 0 {
		t.Fatalf("chat = %+v, gotID=%q bg = %v", ch, gotID, bgID)
	}
}

// 聊天窗格按 key 接回对话、打开成之前核心推来了忙闲：不能按会话号在后台再开一份同一个对话。
func TestActivityDuringReopenByKeyDoesNotOpenSecondCopy(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	h.NewChatOn(remote.ID)
	link := d.Chat(remote.ID)
	link.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.open" && c.Str("key") == "k-busy" {
			// 应答之前：核心推来整份状态（带会话号），连接上的忙闲也到了
			link.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"key":"k-busy","session":"s-busy","busy":true}`)
			d.PushActivity(remote.ID, map[string]hostlink.Activity{"s-busy": {State: "answering"}})
		}
		return nil, nil
	})
	h.ReopenChat(remote.ID, "k-busy", "", "")
	if n := len(bgConvs(h)); n != 0 {
		t.Fatalf("opened %d background copies of the conversation being reopened", n)
	}
	if !h.showing(remote.ID, "s-busy") {
		t.Fatal("chat pane does not hold s-busy")
	}
}

// 离开聊天窗格里还在进行的对话：把原对话移到后台而不关掉重开，核心推来忙闲后编号不变、不另开第二份。
func TestLeavingActiveChatKeepsConvID(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	var closedIDs []string
	h.OnConvEvent(func(ev ConvEvent) {
		if ev.Type == EventConvClosed {
			closedIDs = append(closedIDs, ev.ConvID)
		}
	})

	origID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s1"})
	origConv := h.Conv(origID).Conv
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","full":true,"session":"s1","busy":true}`)
	link.Took()

	newID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s2"})
	d.PushActivity(remote.ID, map[string]hostlink.Activity{"s1": {State: "answering"}})

	calls := link.Took()
	for _, c := range calls {
		if c.Method == "conv.close" && c.Conv() == origConv.Name() {
			t.Fatalf("leaving active chat sent conv.close for %s: %v", origConv.Name(), methodsOf(calls))
		}
		if c.Method == "conv.open" && c.Str("session") == "s1" {
			t.Fatalf("leaving active chat reopened s1: %v", calls)
		}
	}
	if len(closedIDs) != 0 {
		t.Fatalf("leaving active chat emitted conv_closed for %v", closedIDs)
	}
	bgs := bgConvs(h)
	if len(bgs) != 1 || bgs[0].Conv != origConv || bgs[0].ConvID != origID || bgs[0].Session.ID != "s1" {
		t.Fatalf("bgConvs = %+v, want Conv=%p ConvID=%q Session=s1", bgs, origConv, origID)
	}
	if ch := h.Conv(newID); ch == nil || ch.Conv == nil || ch.Conv == origConv || newID == origID {
		t.Fatalf("foreground chat after switch = %+v (newID=%q origID=%q)", ch, newID, origID)
	}
}

// 切回后台没开着的对话（离开活跃对话但未收到忙闲推送、或后台正在打开途中尚未入表）时，沿用同一对象与同一编号。
func TestSwitchingBackToNotYetOpenedBackgroundKeepsConvID(t *testing.T) {
	t.Run("after_leaving_active_session", testSwitchBackAfterLeavingActiveSession)
	t.Run("after_leaving_active_unnamed_by_key", testSwitchBackAfterLeavingActiveUnnamed)
	t.Run("while_background_opening_in_flight", testSwitchBackWhileBackgroundOpening)
}

func testSwitchBackAfterLeavingActiveSession(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	origID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s1"})
	origConv := h.Conv(origID).Conv
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","full":true,"session":"s1","busy":true}`)
	link.Took()

	// 切走后未触发忙闲推送，再切回 s1
	h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s2"})
	backID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s1"})

	assertNoCloseOrReopen(t, link.Took(), origConv.Name(), "session", "s1")
	ch := h.Conv(h.ForegroundID())
	if ch == nil || ch.Conv != origConv || backID != origID {
		t.Fatalf("after switch back: chat=%+v id=%q, want Conv=%p id=%q", ch, backID, origConv, origID)
	}
	if len(bgConvs(h)) != 0 {
		t.Fatalf("expected 0 background sessions after switching back, got %+v", bgConvs(h))
	}
}

func testSwitchBackAfterLeavingActiveUnnamed(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	origID := h.NewChatOn(remote.ID)
	origConv := h.Conv(origID).Conv
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","full":true,"key":"k-live","busy":true}`)
	link.Took()

	h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s2"})
	backID := h.ReopenChat(remote.ID, "k-live", "", "")

	assertNoCloseOrReopen(t, link.Took(), origConv.Name(), "key", "k-live")
	ch := h.Conv(h.ForegroundID())
	if ch == nil || ch.Conv != origConv || backID != origID {
		t.Fatalf("after switch back by key: chat=%+v id=%q, want Conv=%p id=%q", ch, backID, origConv, origID)
	}
}

func testSwitchBackWhileBackgroundOpening(t *testing.T) {
	d := hubtest.NewDevices()
	openStarted := make(chan struct{})
	releaseOpen := make(chan struct{})
	var openOnce sync.Once
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && c.Str("session") == "s-flight" {
				openOnce.Do(func() { close(openStarted) })
				<-releaseOpen
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s-flight","busy":true}`)
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, testPorts(d))
	var remoteID string
	type bgRes struct {
		id  string
		err error
	}
	bgDone := make(chan bgRes, 1)
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		remoteID = x.ID
		ah.hub.SetTrackRunning(true)
		ah.hub.Start()
		ah.hub.OpenBackground(BackgroundOpenSpec{Backend: remoteID, SessionID: "s-flight"}, func(id string, err error) {
			bgDone <- bgRes{id: id, err: err}
		})
	})

	awaitSignal(t, openStarted, "background conv.open did not start")

	// 后台打开还在途中，聊天窗格切到同一个会话应复用同一个稳定 convID
	var fgID string
	ah.do(func() {
		if n := len(bgConvs(ah.hub)); n != 0 {
			t.Fatalf("expected 0 ready background sessions while opening, got %d", n)
		}
		fgID = ah.hub.OpenSession(hostlink.Session{Backend: remoteID, ID: "s-flight"})
	})
	close(releaseOpen)

	var got bgRes
	select {
	case got = <-bgDone:
	case <-time.After(3 * time.Second):
		t.Fatal("OpenBackground did not complete")
	}
	if got.err != nil || got.id == "" || fgID != got.id {
		t.Fatalf("OpenBackground result = %+v, fgID = %q", got, fgID)
	}

	var chatID string
	var chatOpening bool
	var bgCount int
	ah.do(func() {
		chatID = ah.hub.ForegroundID()
		if ch := ah.hub.Conv(chatID); ch != nil {
			chatOpening = ch.Opening
		}
		bgCount = len(bgConvs(ah.hub))
	})
	if chatOpening || chatID != got.id || bgCount != 0 {
		t.Fatalf("after in-flight adopt: opening=%v chatID=%q bgID=%q bgCount=%d", chatOpening, chatID, got.id, bgCount)
	}
	if opens := countOpenCalls(d.Chat(remoteID).Took(), "session", "s-flight"); opens != 1 {
		t.Fatalf("expected exactly 1 conv.open for s-flight, got %d", opens)
	}
}

// 改连法（UpdateHost）或重开「连接」开关（SetConnected）时，新连接上重开的对话沿用原来的编号；
// 还没有会话号的对话按核心 key 接回，不照空白新对话打开。
func TestReopenOnHostChangeAndReconnectSwitchKeepsConvID(t *testing.T) {
	t.Run("update_host_named", func(t *testing.T) { testReopenPreservesConvID(t, true, true) })
	t.Run("update_host_unnamed_reattaches_by_key", func(t *testing.T) { testReopenPreservesConvID(t, true, false) })
	t.Run("connect_switch_named", func(t *testing.T) { testReopenPreservesConvID(t, false, true) })
	t.Run("connect_switch_unnamed_reattaches_by_key", func(t *testing.T) { testReopenPreservesConvID(t, false, false) })
}

func testReopenPreservesConvID(t *testing.T, viaUpdateHost, named bool) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	var closedIDs []string
	h.OnConvEvent(func(ev ConvEvent) {
		if ev.Type == EventConvClosed {
			closedIDs = append(closedIDs, ev.ConvID)
		}
	})

	var origID string
	if named {
		origID = h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s1"})
	} else {
		origID = h.NewChatOn(remote.ID)
	}
	origConv := h.Conv(origID).Conv
	if !named {
		d.Chat(remote.ID).Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","full":true,"key":"k-unnamed","busy":true}`)
	}

	if viaUpdateHost {
		updated := remote
		updated.Key = "~/.ssh/other"
		if err := h.UpdateHost(updated); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := h.SetConnected(remote.ID, false); err != nil {
			t.Fatal(err)
		}
		if err := h.SetConnected(remote.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	ch := h.Conv(h.ForegroundID())
	if ch == nil || ch.Conv == nil || ch.Conv == origConv {
		t.Fatalf("expected new conv on new connection, got %+v", ch)
	}
	if ch.ConvID != origID {
		t.Fatalf("ConvID changed: %q -> %q", origID, ch.ConvID)
	}
	open := findCall(d.Chat(remote.ID).Took(), "conv.open")
	if named {
		if open == nil || open.Str("session") != "s1" {
			t.Fatalf("new link conv.open = %v, want session s1", open)
		}
	} else if open == nil || open.Str("key") != "k-unnamed" {
		t.Fatalf("expected conv.open by key k-unnamed, got %v", open)
	}
	if viaUpdateHost && len(closedIDs) != 0 {
		t.Fatalf("UpdateHost should not emit conv_closed, got %v", closedIDs)
	}
}

// 难点：核心推来的忙闲里带着会话号，而对应对话自己还不知道会话号（在聊天窗格、在后台、或正在打开途中）。
// 新的统一打开入口不能在后台另开第二份，且拿到会话号后要能接回同设备上别的进行中会话。
func TestActivityWithSessionWhileConvUnnamedDoesNotDuplicate(t *testing.T) {
	t.Run("foreground_unnamed_busy_then_learns_session", testActivityUnnamedForeground)
	t.Run("background_unnamed_busy_then_learns_session", testActivityUnnamedBackground)
	t.Run("reopen_by_key_activity_arrives_before_state", testActivityDuringInFlightKeyReopen)
	t.Run("background_new_open_in_flight_defers_activity", testActivityDuringInFlightNewBackground)
}

func testActivityUnnamedForeground(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	origID := h.NewChatOn(remote.ID)
	origConv := h.Conv(origID).Conv
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","full":true,"key":"k-new","busy":true}`)
	link.Took()

	d.PushActivity(remote.ID, map[string]hostlink.Activity{
		"s-new":   {State: "answering"},
		"s-other": {State: "answering"},
	})
	if n := len(bgConvs(h)); n != 0 {
		t.Fatalf("opened %d background sessions while unnamed chat was busy", n)
	}

	// 对话拿到自己的会话号后：不重开自己，同时接回同设备上别的进行中会话 s-other
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","session":"s-new"}`)
	bgs := bgConvs(h)
	if len(bgs) != 1 || bgs[0].Session.ID != "s-other" {
		t.Fatalf("bgConvs after learning session = %+v, want only s-other", bgs)
	}
	if h.ForegroundID() != origID {
		t.Fatalf("foreground ConvID changed from %q to %q", origID, h.ForegroundID())
	}
}

func testActivityUnnamedBackground(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	origID := h.NewChatOn(remote.ID)
	origConv := h.Conv(origID).Conv
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","full":true,"key":"k-bg","busy":true}`)
	link.Took()

	// 切走后原对话留在后台且仍不知道会话号
	h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s-fg"})
	link.Took()

	d.PushActivity(remote.ID, map[string]hostlink.Activity{"s-bg": {State: "answering"}})
	if open := findCall(link.Took(), "conv.open"); open != nil {
		t.Fatalf("opened duplicate copy for unnamed background chat: %v", open)
	}
	bgs := bgConvs(h)
	if len(bgs) != 1 || bgs[0].Conv != origConv || bgs[0].ConvID != origID {
		t.Fatalf("bgConvs = %+v, want single original conv %q", bgs, origID)
	}

	link.Push(`{"type":"conv.state","conv":"` + origConv.Name() + `","session":"s-bg"}`)
	bgs = bgConvs(h)
	if len(bgs) != 1 || bgs[0].Conv != origConv || bgs[0].ConvID != origID || bgs[0].Session.ID != "s-bg" {
		t.Fatalf("bgConvs after learning session = %+v, want %q with s-bg", bgs, origID)
	}
	if open := findCall(link.Took(), "conv.open"); open != nil {
		t.Fatalf("opened duplicate copy after learning session: %v", open)
	}
}

func testActivityDuringInFlightKeyReopen(t *testing.T) {
	d := hubtest.NewDevices()
	openStarted := make(chan struct{})
	releaseOpen := make(chan struct{})
	reopenDone := make(chan struct{})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && c.Str("key") == "k-busy" {
				close(openStarted)
				<-releaseOpen
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"key":"k-busy","session":"s-busy","busy":true}`)
				close(reopenDone)
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, testPorts(d))
	var remoteID string
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		remoteID = x.ID
		ah.hub.SetTrackRunning(true)
		ah.hub.Start()
		ah.hub.ReopenChat(remoteID, "k-busy", "", "")
	})

	awaitSignal(t, openStarted, "ReopenChat did not start conv.open")

	// conv.state 还没到之前，核心先推来了忙闲
	d.PushActivity(remoteID, map[string]hostlink.Activity{
		"s-busy":  {State: "answering"},
		"s-other": {State: "answering"},
	})
	ah.do(func() {
		if n := len(bgConvs(ah.hub)); n != 0 {
			t.Fatalf("opened %d background sessions while ReopenChat by key was in flight", n)
		}
	})

	otherOpened := make(chan struct{})
	var otherOnce sync.Once
	origLink := d.Chat(remoteID)
	origLink.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.open" && c.Str("session") == "s-other" {
			otherOnce.Do(func() { close(otherOpened) })
		}
		return nil, nil
	})
	close(releaseOpen)

	awaitSignal(t, reopenDone, "ReopenChat did not finish")
	awaitSignal(t, otherOpened, "s-other was not opened after ReopenChat finished")

	ah.waitFor(t, 3*time.Second, "s-other registered in background", func() bool {
		bgs := bgConvs(ah.hub)
		return len(bgs) == 1 && bgs[0].Session.ID == "s-other" && ah.hub.showing(remoteID, "s-busy")
	})
	if opens := countOpenCalls(origLink.Took(), "session", "s-busy"); opens != 0 {
		t.Fatalf("opened %d duplicate background copies of s-busy", opens)
	}
}

func testActivityDuringInFlightNewBackground(t *testing.T) {
	d := hubtest.NewDevices()
	openStarted := make(chan struct{})
	releaseOpen := make(chan struct{})
	var openOnce sync.Once
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && c.Str("session") == "" && c.Str("key") == "" {
				openOnce.Do(func() { close(openStarted) })
				<-releaseOpen
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"key":"k-sched","session":"s-sched","busy":true}`)
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, testPorts(d))
	var remoteID string
	bgDone := make(chan string, 1)
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		remoteID = x.ID
		ah.hub.SetTrackRunning(true)
		ah.hub.Start()
		ah.hub.OpenBackground(BackgroundOpenSpec{Backend: remoteID, Cwd: "/srv", Text: "巡检"}, func(id string, err error) {
			if err != nil {
				t.Errorf("OpenBackground: %v", err)
			}
			bgDone <- id
		})
	})

	awaitSignal(t, openStarted, "OpenBackground conv.open did not start")

	// 新建后台对话尚未返回时核心先推来忙闲：不能另开第二份
	d.PushActivity(remoteID, map[string]hostlink.Activity{"s-sched": {State: "answering"}})
	ah.do(func() {
		if n := len(bgConvs(ah.hub)); n != 0 {
			t.Fatalf("opened %d duplicate background sessions while new OpenBackground was in flight", n)
		}
	})

	close(releaseOpen)
	var gotID string
	select {
	case gotID = <-bgDone:
	case <-time.After(3 * time.Second):
		t.Fatal("OpenBackground did not finish")
	}

	ah.waitFor(t, 3*time.Second, "s-sched in background", func() bool {
		bgs := bgConvs(ah.hub)
		return len(bgs) == 1 && bgs[0].ConvID == gotID && bgs[0].Session.ID == "s-sched"
	})
	if opens := countOpenCalls(d.Chat(remoteID).Took(), "session", "s-sched"); opens != 0 {
		t.Fatalf("opened %d duplicate copies for s-sched", opens)
	}
}

func awaitSignal(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal(msg)
	}
}

func assertNoCloseOrReopen(t *testing.T, calls []hubtest.Call, convName, field, val string) {
	t.Helper()
	for _, c := range calls {
		if c.Method == "conv.close" && c.Conv() == convName {
			t.Fatalf("unexpected conv.close on %s: %v", convName, calls)
		}
		if c.Method == "conv.open" && c.Str(field) == val {
			t.Fatalf("reopened %s=%q instead of moving object: %v", field, val, calls)
		}
	}
}

func countOpenCalls(calls []hubtest.Call, field, val string) int {
	n := 0
	for _, c := range calls {
		if c.Method == "conv.open" && c.Str(field) == val {
			n++
		}
	}
	return n
}

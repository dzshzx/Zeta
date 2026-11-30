package hub

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// Android 的 zeta-hub 子进程重启后，新进程从头给对话起名（w1、w2……）。交给客户端的 ConvID 不能跟着名字走：
// 否则客户端手里重启前的编号会指到新进程里另一个对话上。
func TestConvIDsAreNotReusedByANewHub(t *testing.T) {
	var ids []string
	for range 2 {
		h, _ := newSyncHub(t)
		remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
		h.Start()
		h.NewChatOn(remote.ID)
		ch := h.Chat()
		if ch == nil || ch.Conv == nil {
			t.Fatal("chat not opened")
		}
		if ch.Conv.Name() != "w1" {
			t.Fatalf("conv name = %q, want w1", ch.Conv.Name())
		}
		id := h.ConvID(remote.ID, ch.Conv)
		if !strings.HasPrefix(id, remote.ID+"/") || id == remote.ID+"/w1" {
			t.Fatalf("ConvID = %q", id)
		}
		if again := h.ConvID(remote.ID, ch.Conv); again != id {
			t.Fatalf("ConvID changed: %q then %q", id, again)
		}
		ids = append(ids, id)
	}
	if ids[0] == ids[1] {
		t.Fatalf("two hubs gave the same ConvID %q", ids[0])
	}
}

// 客户端拿着重启前的编号回答确认：中枢里没有这个编号，按会话号在后台接回那个对话再答，不落到聊天窗格里的对话上。
func TestReplyPromptWithStaleIDReopensBySession(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	h.NewChatOn(remote.ID)
	current := h.Chat().Conv
	link := d.Chat(remote.ID)
	link.Took()

	var replyErr error
	replied := false
	h.BackgroundReplyPrompt(ConvRef{ConvID: remote.ID + "/w1", Backend: remote.ID, SessionID: "sid-old"}, "p1",
		prompt.Reply{Kind: prompt.ReplyAllow}, func(err error) { replied, replyErr = true, err })
	if !replied || replyErr != nil {
		t.Fatalf("reply: done=%v err=%v", replied, replyErr)
	}
	calls := link.Took()
	open := findCall(calls, "conv.open")
	answer := findCall(calls, "conv.answer")
	if open == nil || open.Str("session") != "sid-old" {
		t.Fatalf("expected conv.open of sid-old, got %v", methodsOf(calls))
	}
	if answer == nil || answer.Conv() != open.Conv() || answer.Conv() == current.Name() || answer.Str("request_id") != "p1" {
		t.Fatalf("conv.answer went to %v (opened %q, current %q)", answer, open.Conv(), current.Name())
	}
	if h.Chat().Conv != current {
		t.Fatal("answering must not switch the chat pane")
	}

	// 再答一次：已经在后台开着，不再打开
	h.BackgroundReplyPrompt(ConvRef{ConvID: "gone", Backend: remote.ID, SessionID: "sid-old"}, "p2",
		prompt.Reply{Kind: prompt.ReplyAllow}, func(err error) { replyErr = err })
	calls = link.Took()
	if replyErr != nil || findCall(calls, "conv.open") != nil || findCall(calls, "conv.answer").Conv() != open.Conv() {
		t.Fatalf("second reply: err=%v calls=%v", replyErr, methodsOf(calls))
	}

	// 没有会话号可找时照旧答「对话没开着」
	h.BackgroundStop(ConvRef{ConvID: "gone"}, func(err error) { replyErr = err })
	if replyErr == nil {
		t.Fatal("stale id without session should fail")
	}
}

type codedErr string

func (e codedErr) Error() string { return string(e) }
func (e codedErr) Code() string  { return string(e) }

// 重启前开着的新对话（还没有会话号）按核心的 key 接回；核心里已经没有它时照新对话打开。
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
	h.ReopenChat(remote.ID, "k-gone", "", "")
	opens := callsOf(link.Took(), "conv.open")
	if len(opens) != 2 || opens[0].Str("key") != "k-gone" || opens[1].Str("key") != "" {
		t.Fatalf("expected keyed open then plain open, got %v", opens)
	}
	if ch := h.Chat(); ch == nil || ch.Conv == nil || ch.Problem != nil {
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

// zeta-hub 子进程重启后，核心推来的忙闲先到：中枢在后台接回了进行中的会话；界面接着重开同一个会话时，
// 要把后台那份换到聊天窗格，不在核心里另开一份（另开时两份各推一次答完，后台那份还一直拿着进程）。
func TestOpenSessionAdoptsBackgroundCopy(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	d.PushActivity(remote.ID, map[string]hostlink.Activity{"s-busy": {State: "answering"}})
	bgs := h.BackgroundSessions()
	if len(bgs) != 1 || bgs[0].Session.ID != "s-busy" {
		t.Fatalf("BackgroundSessions = %+v", bgs)
	}
	bgConv, bgID := bgs[0].Conv, bgs[0].ConvID
	link := d.Chat(remote.ID)
	link.Took()

	h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s-busy"})
	if open := findCall(link.Took(), "conv.open"); open != nil {
		t.Fatalf("opened a second copy: %v", open)
	}
	ch := h.Chat()
	if ch == nil || ch.Conv != bgConv || ch.Opening {
		t.Fatalf("chat = %+v, want the background conversation", ch)
	}
	if got := h.ConvID(remote.ID, ch.Conv); got != bgID {
		t.Fatalf("ConvID changed from %q to %q", bgID, got)
	}
	if len(h.BackgroundSessions()) != 0 {
		t.Fatal("adopted conversation still listed as background")
	}
}

// 重启后后台接回的对话还没在客户端重新对上编号：按会话号离开它要关掉中枢那份；没开着的不为关它去打开。
func TestBackgroundLeaveWithStaleIDFindsBySession(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	d.PushActivity(remote.ID, map[string]hostlink.Activity{"s-busy": {State: "answering"}})
	if len(h.BackgroundSessions()) != 1 {
		t.Fatal("background copy not opened")
	}
	link := d.Chat(remote.ID)
	link.Took()

	var leaveErr error
	h.BackgroundLeave(ConvRef{ConvID: "stale", Backend: remote.ID, SessionID: "s-busy"}, func(err error) { leaveErr = err })
	if leaveErr != nil || len(h.BackgroundSessions()) != 0 || findCall(link.Took(), "conv.close") == nil {
		t.Fatalf("leave: err=%v bg=%d", leaveErr, len(h.BackgroundSessions()))
	}
	h.BackgroundLeave(ConvRef{ConvID: "stale", Backend: remote.ID, SessionID: "s-other"}, func(err error) { leaveErr = err })
	if leaveErr != nil || findCall(link.Took(), "conv.open") != nil {
		t.Fatalf("leaving a conversation that is not open must not open it (err=%v)", leaveErr)
	}
}

// 后台还没有会话号的对话（客户端只知道核心的 key）：编号作废后按 key 在已开着的里找到它，确认、打断、手机工具应答照样送达。
func TestStaleRefFindsUnnamedConversationByKey(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	h.NewChatOn(remote.ID) // 聊天窗格里另有一个对话，不能落到它上面
	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: remote.ID, Text: "第一条"})
	bg, _ := h.BackgroundSession(bgID)
	link := d.Chat(remote.ID)
	link.Push(`{"type":"conv.state","conv":"` + bg.Conv.Name() + `","full":true,"key":"k-unnamed","busy":true}`)
	link.Took()

	ref := ConvRef{ConvID: "stale", Backend: remote.ID, Key: "k-unnamed"}
	var stopErr, mcpErr error
	h.BackgroundStop(ref, func(err error) { stopErr = err })
	h.MCPReply(ref, "mcp-1", json.RawMessage(`{"ok":true}`), func(err error) { mcpErr = err })
	calls := link.Took()
	stop, reply := findCall(calls, "conv.interrupt"), findCall(calls, "conv.mcp_reply")
	if stopErr != nil || mcpErr != nil || stop == nil || reply == nil || stop.Conv() != bg.Conv.Name() || reply.Conv() != bg.Conv.Name() {
		t.Fatalf("stop=%v (%v) reply=%v (%v), want both on %s", stop, stopErr, reply, mcpErr, bg.Conv.Name())
	}
}

// 只知道 key 的对话还没在新进程里开着（手机工具调用途中重启，核心报会话号的推送还没到）：按 key 接回核心里那一个再回送；
// 核心里已经没有它时出错，不为回送去开一个新对话。
func TestStaleRefReattachesByKeyOnly(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	h.NewChatOn(remote.ID)
	link := d.Chat(remote.ID)
	link.Took()

	ref := ConvRef{ConvID: "stale", Backend: remote.ID, Key: "k-first"}
	var mcpErr error
	h.MCPReply(ref, "mcp-1", json.RawMessage(`{"ok":true}`), func(err error) { mcpErr = err })
	calls := link.Took()
	open, reply := findCall(calls, "conv.open"), findCall(calls, "conv.mcp_reply")
	if mcpErr != nil || open == nil || open.Str("key") != "k-first" || reply == nil || reply.Conv() != open.Conv() {
		t.Fatalf("err=%v calls=%v", mcpErr, methodsOf(calls))
	}

	link.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.open" && c.Str("key") == "k-gone" {
			return nil, codedErr("conversation_gone")
		}
		return nil, nil
	})
	h.MCPReply(ConvRef{ConvID: "stale", Backend: remote.ID, Key: "k-gone"}, "mcp-2", json.RawMessage(`{}`), func(err error) { mcpErr = err })
	calls = link.Took()
	if mcpErr == nil || len(callsOf(calls, "conv.open")) != 1 || findCall(calls, "conv.mcp_reply") != nil {
		t.Fatalf("gone key: err=%v calls=%v", mcpErr, methodsOf(calls))
	}
}

// 按 key 接回聊天窗格时，后台已经按 key 接回了同一个对话：换过来，不另开一份。
func TestReopenChatAdoptsBackgroundCopyByKey(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()
	h.NewChatOn(remote.ID)
	link := d.Chat(remote.ID)
	var err error
	h.MCPReply(ConvRef{Backend: remote.ID, Key: "k-first"}, "mcp-1", json.RawMessage(`{}`), func(e error) { err = e })
	bgs := h.BackgroundSessions()
	if err != nil || len(bgs) != 1 {
		t.Fatalf("err=%v bg=%d", err, len(bgs))
	}
	link.Push(`{"type":"conv.state","conv":"` + bgs[0].Conv.Name() + `","full":true,"key":"k-first","busy":true}`)
	link.Took()
	h.ReopenChat(remote.ID, "k-first", "", "")
	if open := findCall(link.Took(), "conv.open"); open != nil {
		t.Fatalf("opened a second copy: %v", open)
	}
	if ch := h.Chat(); ch == nil || ch.Conv != bgs[0].Conv || len(h.BackgroundSessions()) != 0 {
		t.Fatalf("chat = %+v", ch)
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
	if n := len(h.BackgroundSessions()); n != 0 {
		t.Fatalf("opened %d background copies of the conversation being reopened", n)
	}
	if !h.showing(remote.ID, "s-busy") {
		t.Fatal("chat pane does not hold s-busy")
	}
}

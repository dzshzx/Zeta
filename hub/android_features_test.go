package hub

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func newSyncHub(t *testing.T) (*Hub, *hubtest.Devices) {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	syncRun := func(fn func()) { fn() }
	return New(s, testPorts(d), syncRun, syncRun), d
}

func mustAddHostVia(t *testing.T, h *Hub, target, via string) sshlink.Host {
	t.Helper()
	found, err := h.ProbeVia(target, via, "", "")
	if err != nil {
		t.Fatalf("ProbeVia(%s, %s): %v", target, via, err)
	}
	x, err := h.AddHostVia(target, via, "", found)
	if err != nil {
		t.Fatalf("AddHostVia(%s, %s): %v", target, via, err)
	}
	return x
}

func mustOpenBackground(t *testing.T, h *Hub, spec BackgroundOpenSpec) string {
	t.Helper()
	var convID string
	h.OpenBackground(spec, func(id string, err error) {
		if err != nil {
			t.Fatalf("OpenBackground(%s): %v", spec.Backend, err)
		}
		convID = id
	})
	return convID
}

func assertDebianGateBeforeEnv(t *testing.T, h *Hub, directID, debID string) {
	t.Helper()
	if h.Usable(settings.Local) || h.Unavailable(settings.Local) == "" {
		t.Fatalf("local should be unusable before SetLocal: usable=%v why=%q", h.Usable(settings.Local), h.Unavailable(settings.Local))
	}
	if h.Usable(debID) || !strings.Contains(h.Unavailable(debID), "Debian") {
		t.Fatalf("ViaDebian should be unusable before SetLocal: usable=%v why=%q", h.Usable(debID), h.Unavailable(debID))
	}
	if !h.Usable(directID) || h.Unavailable(directID) != "" {
		t.Fatalf("ViaDirect should remain usable: usable=%v why=%q", h.Usable(directID), h.Unavailable(directID))
	}
}

func countPhoneCleanup(events []ConvEvent) int {
	n := 0
	for _, ev := range events {
		if ev.Type == EventPhoneCleanup {
			n++
		}
	}
	return n
}

// 换环境 / 重新探测手机 Debian：只关闭和放开依赖 Debian 的对话（local 与 ViaDebian），
// 绝不影响直连远程主机（ViaDirect）上正在进行或开着的当前对话与后台对话。
func TestRedetectingDebianKeepsDirectConversations(t *testing.T) {
	h, d := newSyncHub(t)
	directHost := mustAddHostVia(t, h, "me@direct", sshlink.ViaDirect)
	debHost := mustAddHostVia(t, h, "deb-alias", sshlink.ViaDebian)
	h.Start()

	assertDebianGateBeforeEnv(t, h, directHost.ID, debHost.ID)

	cfg1 := hostlink.DebianConfig{
		Rootfs:      hostlink.DebianOwnRootfs,
		User:        "zeta",
		UID:         1000,
		GID:         1000,
		Home:        "/home/zeta",
		DefaultCwd:  "/workspace",
		DisplayName: "我的手机",
	}
	h.SetLocal(cfg1)
	if !h.Usable(settings.Local) || !h.Usable(debHost.ID) || !h.Usable(directHost.ID) {
		t.Fatal("all backends should be usable after SetLocal")
	}

	directID := h.NewChatOn(directHost.ID)
	directCurrent := h.Conv(directID)
	if directCurrent == nil || directCurrent.Conv == nil {
		t.Fatal("direct current chat failed to open")
	}

	bgDirectID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: directHost.ID, Cwd: "/home/direct", Text: "stay"})
	bgLocalID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: settings.Local, Cwd: "/workspace", Text: "local job"})
	bgDebID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: debHost.ID, Cwd: "/home/deb", Text: "deb job"})

	var events []ConvEvent
	h.OnConvEvent(func(ev ConvEvent) { events = append(events, ev) })

	// 变更 Debian 环境：只收 local 和 ViaDebian，绝不动 direct
	cfg2 := cfg1
	cfg2.Rootfs = "/data/local/zeta/debian2/rootfs"
	h.SetLocal(cfg2)

	if h.ForegroundID() != directID || h.Conv(directID).Conv != directCurrent.Conv {
		t.Fatal("direct current conversation must survive Debian environment change")
	}
	if h.Conv(bgDirectID) == nil {
		t.Fatal("direct background conversation must survive Debian environment change")
	}
	if h.Conv(bgLocalID) != nil {
		t.Fatal("local background conversation should be closed")
	}
	if h.Conv(bgDebID) != nil {
		t.Fatal("ViaDebian background conversation should be closed")
	}
	if d.Chat(directHost.ID).Closed() {
		t.Fatal("direct ChatLink must not be closed")
	}
	if n := countPhoneCleanup(events); n != 2 {
		t.Fatalf("expected 2 phone_cleanup events (local + deb), got %d", n)
	}

	// 当前对话切到 ViaDebian 后清空 Debian：收掉它，但直连后台照样留着
	h.NewChatOn(debHost.ID)
	h.SetLocal(hostlink.DebianConfig{})
	if h.Conv(h.ForegroundID()) != nil {
		t.Fatalf("ViaDebian current chat should be closed on clearLocal, got %+v", h.Conv(h.ForegroundID()))
	}
	if h.Conv(bgDirectID) == nil {
		t.Fatal("direct background conversation must survive clearLocal")
	}
	if !h.Usable(directHost.ID) || h.Usable(debHost.ID) || h.Usable(settings.Local) {
		t.Fatal("usability mismatch after clearLocal")
	}
}

type observedEvent struct {
	ev       ConvEvent
	convBusy bool
}

func assertBgOpenAndSendCalls(t *testing.T, calls []hubtest.Call, convName string) {
	t.Helper()
	var sawOpen, sawSend bool
	for _, c := range calls {
		if c.Conv() != convName {
			continue
		}
		if c.Method == "conv.open" {
			sawOpen = true
		}
		if c.Method == "conv.send" {
			sawSend = true
			if c.Str("mode") != "bypassPermissions" || !strings.Contains(c.JSON(), "create_scheduled_task") {
				t.Fatalf("bg conv.send missing mode/rules: %s", c.JSON())
			}
		}
	}
	if !sawOpen || !sawSend {
		t.Fatalf("sawOpen=%v sawSend=%v", sawOpen, sawSend)
	}
}

func assertTurnEventSequence(t *testing.T, got []observedEvent, bgConvID string) {
	t.Helper()
	endingIdx, finishedIdx := -1, -1
	var sawRekey, sawPendingNonEmpty, sawPendingEmpty, sawMCP, sawReply, sawCancel bool
	for i, item := range got {
		ev := item.ev
		if ev.ConvID != bgConvID {
			continue
		}
		switch ev.Type {
		case EventConvRekey:
			sawRekey = sawRekey || (ev.FromKey == "tmp-1" && ev.ToKey == "sid-real-1")
		case EventPendingChanged:
			sawPendingNonEmpty = sawPendingNonEmpty || (len(ev.Prompts) == 1 && ev.Prompts[0].RequestID == "p1")
			sawPendingEmpty = sawPendingEmpty || len(ev.Prompts) == 0
		case EventPhoneCall:
			sawMCP = sawMCP || strings.Contains(string(ev.Payload), `"mcp-7"`)
		case EventPhoneReplyStarted:
			sawReply = sawReply || strings.Contains(string(ev.Payload), `"m-1"`)
		case EventPhoneCancel:
			sawCancel = true
		case EventTurnEnding:
			endingIdx = i
			assertTurnEndingPayload(t, item)
		case EventTurnFinished:
			finishedIdx = i
			assertTurnFinishedPayload(t, item)
		}
	}
	if !sawRekey || !sawPendingNonEmpty || !sawPendingEmpty || !sawMCP || !sawReply || !sawCancel {
		t.Fatalf("missing events: rekey=%v pendingNonEmpty=%v pendingEmpty=%v mcp=%v reply=%v cancel=%v",
			sawRekey, sawPendingNonEmpty, sawPendingEmpty, sawMCP, sawReply, sawCancel)
	}
	if endingIdx < 0 || finishedIdx != endingIdx+1 {
		t.Fatalf("turnEnding (%d) must immediately precede turnFinished (%d)", endingIdx, finishedIdx)
	}
}

func assertTurnEndingPayload(t *testing.T, item observedEvent) {
	t.Helper()
	ev := item.ev
	if !ev.Busy || !item.convBusy {
		t.Fatalf("turnEnding must fire BEFORE clearing busy: ev.Busy=%v conv.Busy=%v", ev.Busy, item.convBusy)
	}
	if ev.Answer != "一切正常" || ev.Unattended == nil || ev.Unattended.RunID != "run-42" {
		t.Fatalf("turnEnding payload unexpected: %+v", ev)
	}
}

func assertTurnFinishedPayload(t *testing.T, item observedEvent) {
	t.Helper()
	ev := item.ev
	if ev.Busy || item.convBusy {
		t.Fatalf("turnFinished must fire AFTER clearing busy: ev.Busy=%v conv.Busy=%v", ev.Busy, item.convBusy)
	}
	if ev.Stopped || ev.SessionID != "sid-real-1" || ev.Title != "巡检中" || ev.Unattended == nil || ev.Unattended.Name != "每日巡检" {
		t.Fatalf("turnFinished payload unexpected: %+v", ev)
	}
}

func assertClosedAndCleanup(t *testing.T, got []observedEvent, convID, session string) {
	t.Helper()
	var sawClosed, sawCleanup bool
	for _, item := range got {
		if item.ev.ConvID != convID {
			continue
		}
		sawClosed = sawClosed || item.ev.Type == EventConvClosed && item.ev.SessionID == session
		sawCleanup = sawCleanup || item.ev.Type == EventPhoneCleanup && item.ev.SessionID == session
	}
	if !sawClosed || !sawCleanup {
		t.Fatalf("expected conv_closed and phone_cleanup for session %s: closed=%v cleanup=%v", session, sawClosed, sawCleanup)
	}
}

// 后台无界面对话（定时任务/通知触发）不切走当前对话，透传 mode/rules/unattended，
// 并发出严格顺序的 turnEnding（清 busy 前）-> turnFinished（清 busy 后）与 pendingChanged。
func TestBackgroundUnattendedEventsAndOrder(t *testing.T) {
	h, d := newSyncHub(t)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	currentID := h.NewChatOn(remote.ID)
	currentChat := h.Conv(currentID)
	if currentChat == nil || currentChat.Conv == nil {
		t.Fatal("current chat not opened")
	}

	var got []observedEvent
	h.OnConvEvent(func(ev ConvEvent) {
		ch := h.Conv(ev.ConvID)
		var busy bool
		if ch != nil && ch.Conv != nil {
			busy = ch.Conv.Busy()
		}
		got = append(got, observedEvent{ev: ev, convBusy: busy})
	})

	bgConvID := mustOpenBackground(t, h, BackgroundOpenSpec{
		Backend:    remote.ID,
		Cwd:        "/srv/app",
		Text:       "检查服务状态",
		Mode:       "bypassPermissions",
		Rules:      json.RawMessage(`{"deny":["mcp__zeta-phone-use__create_scheduled_task"]}`),
		Unattended: &Unattended{RunID: "run-42", Name: "每日巡检", Source: "schedule", OnlyOnChange: true},
	})
	if h.ForegroundID() != currentID {
		t.Fatal("OpenBackground must not replace foreground conversation")
	}
	bg := h.Conv(bgConvID)
	if bg == nil || bg.Conv == nil {
		t.Fatalf("background session %q missing", bgConvID)
	}

	link := d.Chat(remote.ID)
	name := bg.Conv.Name()
	assertBgOpenAndSendCalls(t, link.Took(), name)

	link.Push(`{"type":"conv.state","conv":"` + name + `","full":true,"key":"tmp-1","title":"巡检中","busy":true,"prompts":[]}`)
	link.Push(`{"type":"conv.turn","conv":"` + name + `","phase":"started"}`)
	link.Push(`{"type":"conv.state","conv":"` + name + `","session":"sid-real-1","prompts":[{"request_id":"p1","kind":"permission","tool_name":"Bash"}]}`)
	link.Push(`{"type":"phone.call","conv":"` + name + `","request_id":"mcp-7","message":{"method":"tools/call"}}`)
	link.Push(`{"type":"phone.reply_started","conv":"` + name + `","message_id":"m-1"}`)
	link.Push(`{"type":"phone.cancel","conv":"` + name + `"}`)

	h.PhoneReply(remote.ID, "mcp-7", json.RawMessage(`{"ok":true}`), func(err error) {
		if err != nil {
			t.Errorf("PhoneReply: %v", err)
		}
	})
	h.RunOnConv(context.Background(), bgConvID, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Answer(ctx, "p1", prompt.Reply{Kind: prompt.ReplyAllow})
	}, func(err error) {
		if err != nil {
			t.Errorf("Answer: %v", err)
		}
	})

	link.Push(`{"type":"conv.state","conv":"` + name + `","busy":false,"prompts":[]}`)
	link.Push(`{"type":"conv.items","conv":"` + name + `","full":true,"items":[{"kind":"answer","id":"a1","text":"一切正常"}]}`)
	link.Push(`{"type":"conv.turn","conv":"` + name + `","phase":"finished","outcome":"done","text":"已完成"}`)

	assertTurnEventSequence(t, got, bgConvID)

	h.Leave(bgConvID, false, func(err error) {
		if err != nil {
			t.Errorf("Leave: %v", err)
		}
	})
	assertClosedAndCleanup(t, got, bgConvID, "sid-real-1")
}

// 开启 TrackRunning 后，核心报 conv.activity 里有进行中会话时自动在后台打开，不切换当前对话。
func TestTrackRunningOpensBackgroundFromActivity(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHostVia(t, h, "me@srv", sshlink.ViaDirect)
	h.Start()

	d.PushActivity(remote.ID, map[string]hostlink.Activity{
		"s-running": {State: "answering"},
	})
	list := h.Convs()
	if len(list) != 1 || list[0].Session.ID != "s-running" || list[0].Foreground {
		t.Fatalf("Convs = %+v", list)
	}
	if h.ForegroundID() != "" {
		t.Fatal("openRunning must not open foreground chat")
	}

	d.Chat(remote.ID).Took()
	h.SetPhoneProvider(PhoneProviderConfig{
		Enabled:      true,
		Tools:        []json.RawMessage{json.RawMessage(`{"name":"screen"}`)},
		Instructions: "phone instructions",
	})
	foundRegister := false
	for _, c := range d.Chat(remote.ID).Took() {
		if c.Method == "phone.register" && strings.Contains(c.JSON(), `"phone instructions"`) {
			foundRegister = true
		}
	}
	if !foundRegister {
		t.Fatal("SetPhoneProvider did not send phone.register to connected core")
	}
	h.SetPhoneProvider(PhoneProviderConfig{Enabled: false})
	foundUnregister := false
	for _, c := range d.Chat(remote.ID).Took() {
		if c.Method == "phone.unregister" {
			foundUnregister = true
		}
	}
	if !foundUnregister {
		t.Fatal("SetPhoneProvider(false) did not send phone.unregister to connected core")
	}
}

func TestPhoneInFlightCASDoesNotZeroOnResetRace(t *testing.T) {
	c := &chatConn{id: "r-1"}
	c.decPhoneInFlight()
	if got := c.phoneInFlight.Load(); got != 0 {
		t.Fatalf("dec from 0 = %d, want 0", got)
	}
	c.phoneInFlight.Store(2)
	c.decPhoneInFlight()
	if got := c.phoneInFlight.Load(); got != 1 {
		t.Fatalf("dec from 2 = %d, want 1", got)
	}
}

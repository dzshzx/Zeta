package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/egoist/mygo/i18n"
)

type chatFixture struct {
	t       *testing.T
	devices *hubtest.Devices
	hub     *Hub
	id      string
	conv    *chat.Conversation
	itemSeq uint64
	turnSeq uint64
	shown   []items.Item
	turns   []chat.Turn
	state   chat.State
}

func newChatFixture(t *testing.T) *chatFixture {
	t.Helper()
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.PushAll(hubtest.OpenEmpty(c))
			}
			return nil, nil
		})
	}
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	return &chatFixture{t: t, devices: d, hub: h, id: x.ID}
}

func (f *chatFixture) link() *hubtest.ChatLink { return f.devices.Chat(f.id) }

func (f *chatFixture) replay(name string) {
	f.t.Helper()
	f.link().PushAll(hubtest.Recorded(name, f.hub.Conv(f.hub.ForegroundID()).Conv.Name()))
	f.take()
}

func (f *chatFixture) take() {
	f.t.Helper()
	conv := f.hub.Conv(f.hub.ForegroundID()).Conv
	if f.conv != conv {
		f.conv = conv
		f.itemSeq, f.turnSeq = 0, 0
	}
	u := conv.ReadSince(f.itemSeq, f.turnSeq, false)
	f.itemSeq, f.turnSeq = u.ItemSeq, u.TurnSeq
	f.state = u.State
	for _, ch := range u.Items {
		if ch.Full {
			f.shown = ch.Items
			continue
		}
		if ch.StepPatch != nil {
			next, err := items.ApplyStepPatch(f.shown, ch.At, *ch.StepPatch)
			if err != nil {
				f.t.Fatal(err)
			}
			f.shown = next
			continue
		}
		if ch.Append != nil {
			next, err := items.ApplyAppend(f.shown, ch.At, *ch.Append)
			if err != nil {
				f.t.Fatal(err)
			}
			f.shown = next
			continue
		}
		next, err := items.Splice(f.shown, ch.At, ch.Remove, ch.Items)
		if err != nil {
			f.t.Fatal(err)
		}
		f.shown = next
	}
	f.turns = append(f.turns, u.Turns...)
}

func (f *chatFixture) texts() string {
	var out []string
	for _, it := range f.shown {
		out = append(out, string(it.Kind)+":"+it.Text)
	}
	return strings.Join(out, "|")
}

func (f *chatFixture) run(do func(conv *chat.Conversation) error) {
	f.t.Helper()
	var failed error
	f.hub.RunOnConv(context.Background(), f.hub.ForegroundID(), func(_ context.Context, conv *chat.Conversation) error { return do(conv) }, func(err error) { failed = err })
	if failed != nil {
		f.t.Fatal(failed)
	}
}

func TestSessionPreviewIsNotAName(t *testing.T) {
	f := newChatFixture(t)
	f.hub.OpenSession(hostlink.Session{ID: "s1", Backend: f.id, File: "/f", Cwd: "/w", Preview: "首句"})
	calls := f.link().Took()
	if len(calls) != 1 || calls[0].Str("preview") != "首句" || calls[0].Str("title") != "" {
		t.Fatalf("打开参数 %v", calls)
	}
	ch := f.hub.Conv(f.hub.ForegroundID())
	f.hub.handleStateEvent(f.id, ch.Conv, chat.State{Session: "s1"}, chat.State{Session: "s2", Cwd: "/w"})
	if s := f.hub.Conv(ch.ConvID).Session; s.ID != "s2" || s.Label() != "" || s.File != "" {
		t.Fatalf("清空后仍携带旧会话信息 %+v", s)
	}
}

func TestParkedPreviewReopensWithoutTitle(t *testing.T) {
	f := newChatFixture(t)
	var entry convEntry
	entry.syncBackgroundState(chat.State{Session: "s1", Preview: "首句", Cwd: "/w"})
	s := mergeSession(entry.session, hostlink.Session{Backend: f.id, ID: "s1", Preview: "更新的首句"})
	f.hub.OpenSession(s)
	calls := f.link().Took()
	if entry.session.Preview != "首句" || len(calls) != 1 || calls[0].Str("title") != "" || calls[0].Str("preview") != "更新的首句" {
		t.Fatalf("停泊后重新打开的请求 %v", calls)
	}
}

func TestOpeningASessionAndSwitching(t *testing.T) {
	f := newChatFixture(t)
	s := hostlink.Session{ID: "s1", File: "/home/zeta/.gemini/antigravity/conversations/s1.pb", Cwd: "/w", Title: "修 bug", Backend: f.id}
	f.hub.OpenSession(s)
	c := f.hub.Conv(f.hub.ForegroundID())
	if c == nil || c.Opening || c.Conv == nil || c.Problem != nil {
		t.Fatalf("打开：%+v", c)
	}
	calls := f.link().Took()
	if len(calls) != 1 || calls[0].Method != "conv.open" ||
		calls[0].JSON() != `{"conv":"w1","cwd":"/w","fence":1,"file":"/home/zeta/.gemini/antigravity/conversations/s1.pb","options":{"image_refs":true,"lean_steps":true,"state_refs":true},"session":"s1","slot":"fg","title":"修 bug"}` {
		t.Fatalf("打开的请求：%+v", calls)
	}
	if len(f.devices.Checked()) != 0 {
		t.Error("接着旧会话也去查了工作目录")
	}
	f.hub.OpenSession(s)
	if m := f.link().Methods(); m != nil {
		t.Fatalf("再点同一个发了 %v", m)
	}
	f.hub.OpenSession(hostlink.Session{ID: "s2", File: "/f2", Cwd: "/w", Backend: f.id})
	calls = f.link().Took()
	if len(calls) != 2 || calls[0].Method != "conv.close" || calls[0].Conv() != "w1" || calls[1].Method != "conv.open" || calls[1].Str("session") != "s2" {
		t.Fatalf("换会话：%+v", calls)
	}
	if f.devices.Chats() != 1 {
		t.Errorf("起了 %d 条对话连接", f.devices.Chats())
	}
	f.hub.CloseChat()
	if f.hub.Conv(f.hub.ForegroundID()) != nil || !slices.Equal(f.link().Methods(), []string{"conv.close"}) {
		t.Error("关掉对话")
	}
}

func TestNewChatChecksTheWorkingDirectory(t *testing.T) {
	f := newChatFixture(t)
	x, _ := f.hub.Host(f.id)
	f.hub.NewChat()
	c := f.hub.Conv(f.hub.ForegroundID())
	if c == nil || !c.Fresh() || c.Conv == nil || c.CwdProblem != nil || !slices.Equal(f.devices.Checked(), []string{x.Home}) {
		t.Fatalf("新对话：%+v，查过 %v", c, f.devices.Checked())
	}
	if calls := f.link().Took(); len(calls) != 1 || calls[0].JSON() != `{"conv":"w1","cwd":"`+x.Home+`","fence":1,"harness":"agy","options":{"image_refs":true,"lean_steps":true,"state_refs":true},"slot":"fg"}` {
		t.Fatalf("新对话的打开：%+v", calls)
	}
	f.hub.ApplyCoreSettings(f.id, sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		DefaultCwd:     "/srv/gone",
		IdleMinutes:    10,
	})
	f.devices.DirProblems = map[string]error{"/srv/gone": host.DirProblem("zeta_dir missing\n", "box", "/srv/gone")}
	f.hub.NewChat()
	c = f.hub.Conv(f.hub.ForegroundID())
	if locales.ErrorText(c.CwdProblem) != locales.In("zh-Hans").HostDirMissing("box", "/srv/gone") || c.Session.Cwd != "/srv/gone" {
		t.Fatalf("进不去：%+v", c)
	}
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })
	if got := locales.ErrorText(c.CwdProblem); got != locales.In("en").HostDirMissing("box", "/srv/gone") {
		t.Fatalf("切换英文后 CwdProblem = %q", got)
	}
}

func TestNewChatOnAnotherDevice(t *testing.T) {
	f := newChatFixture(t)
	h, d := f.hub, f.devices
	lab, err := h.AddHost("lab", "", d.Found("lab"))
	if err != nil {
		t.Fatal(err)
	}
	h.ApplyCoreSettings(lab.ID, sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		DefaultCwd:     "/srv/lab",
		IdleMinutes:    10,
	})
	h.Start()
	h.ListAll()
	h.NewChat()
	if c := h.Conv(h.ForegroundID()); c == nil || c.Backend != f.id {
		t.Fatalf("新对话开在 %+v", c)
	}
	f.link().Took()

	h.NewChatOn(lab.ID)
	c := h.Conv(h.ForegroundID())
	if c == nil || !c.Fresh() || c.Backend != lab.ID || c.Session.Cwd != "/srv/lab" || c.Conv == nil {
		t.Fatalf("换到 lab 的新对话：%+v", c)
	}
	if calls := d.Chat(lab.ID).Took(); len(calls) != 1 || calls[0].Method != "conv.open" || calls[0].Str("cwd") != "/srv/lab" {
		t.Fatalf("lab 上的打开：%+v", calls)
	}
	if m := f.link().Methods(); !slices.Equal(m, []string{"conv.close"}) {
		t.Errorf("原来那台上的新对话：%v", m)
	}
	if !h.AllHosts() || !slices.Equal(h.Listed(), []string{f.id, lab.ID}) || h.Settings().Backend() != lab.ID {
		t.Errorf("侧栏列 %v（全部 %v），记下的设备 %q", h.Listed(), h.AllHosts(), h.Settings().Backend())
	}
	h.NewChat()
	if c := h.Conv(h.ForegroundID()); c.Backend != lab.ID {
		t.Errorf("之后的新对话开在 %q", c.Backend)
	}

	openedID := h.ForegroundID()
	h.NewChatOn("gone")
	if h.ForegroundID() != openedID {
		t.Error("没有的设备也换了")
	}

	h.ListOnly(f.id)
	h.NewChatOn(lab.ID)
	if h.AllHosts() || !slices.Equal(h.Listed(), []string{lab.ID}) || !slices.Equal(d.Watching(), []string{lab.ID}) ||
		h.Conv(h.ForegroundID()).Backend != lab.ID {
		t.Errorf("只列一台时：列 %v，订阅 %v，新对话在 %q", h.Listed(), d.Watching(), h.Conv(h.ForegroundID()).Backend)
	}
}

func TestStreamingTurn(t *testing.T) {
	f := newChatFixture(t)
	f.hub.NewChat()
	f.take()
	f.replay("turn")
	if got := f.texts(); got != "user:你好，介绍一下自己|work:|answer:你好，我是按剧本回话的假 AGY" {
		t.Fatalf("条目：%s", got)
	}
	if steps := f.shown[1].Steps; len(steps) != 1 || steps[0].Kind != items.Thinking || steps[0].Text != "想一想" {
		t.Fatalf("思考步骤：%v", steps)
	}
	if f.state.Title != "假 AGY 起的标题" || f.state.Busy || f.state.Usage.Model != "agy-fake" {
		t.Fatalf("状态：%+v", f.state)
	}
	if len(f.turns) != 2 || f.turns[1].Outcome != chat.OutcomeDone {
		t.Fatalf("一轮的起止：%+v", f.turns)
	}
	f.link().Took()
	f.hub.OpenSession(hostlink.Session{ID: f.state.Session, Backend: f.id})
	if m := f.link().Methods(); m != nil {
		t.Fatalf("点开正开着的新会话发了 %v", m)
	}
}

func TestPermissionQueueSteerAndStop(t *testing.T) {
	f := newChatFixture(t)
	f.hub.NewChat()
	f.take()
	f.replay("turn")
	f.replay("permission")
	if len(f.state.Prompts) != 1 || f.state.Prompts[0].ToolName != "Bash" {
		t.Fatalf("确认：%+v", f.state.Prompts)
	}
	id := f.state.Prompts[0].RequestID
	f.link().Took()
	f.run(func(conv *chat.Conversation) error {
		return conv.Answer(t.Context(), id, prompt.Reply{Kind: prompt.ReplyAllowAlways})
	})
	if calls := f.link().Took(); len(calls) != 1 || calls[0].JSON() != `{"conv":"w1","reply":{"kind":"allow_always"},"request_id":"`+id+`"}` {
		t.Fatalf("回应：%+v", calls)
	}
	f.replay("permission-answered")
	if len(f.state.Prompts) != 0 || !strings.HasSuffix(f.texts(), "answer:有一个 a.txt") {
		t.Fatalf("回应以后：%+v %s", f.state.Prompts, f.texts())
	}

	f.replay("queued")
	if len(f.state.Queued) != 1 || f.state.Queued[0].Text != "先说重点" || !f.state.Busy {
		t.Fatalf("排队：%+v", f.state.Queued)
	}
	f.run(func(conv *chat.Conversation) error { return conv.Steer(t.Context()) })
	f.replay("steered")
	if len(f.state.Queued) != 0 || !strings.HasSuffix(f.texts(), "notice:已打断，先处理插话|user:先说重点|answer:收到插话") {
		t.Fatalf("插话以后：%+v %s", f.state.Queued, f.texts())
	}
	f.run(func(conv *chat.Conversation) error { return conv.Interrupt(t.Context()) })
	if m := f.link().Methods(); !slices.Equal(m, []string{"conv.steer", "conv.interrupt"}) {
		t.Fatalf("请求：%v", m)
	}
	f.replay("stopped")
	if last := f.turns[len(f.turns)-1]; last.Outcome != chat.OutcomeStopped || !strings.HasSuffix(f.texts(), "notice:已停止") {
		t.Fatalf("停下：%+v %s", last, f.texts())
	}
}

func TestReconnectReopensTheConversation(t *testing.T) {
	f := newChatFixture(t)
	f.hub.NewChat()
	f.take()
	for _, stage := range recordedStages {
		if stage == "open" {
			continue
		}
		if stage == "reopened" {
			break
		}
		f.replay(stage)
	}
	session := f.state.Session
	beforeCursor := f.hub.Conv(f.hub.ForegroundID()).Conv.SyncCursor()
	f.link().Took()
	f.link().Drop("连接断了：EOF")
	if got := f.hub.ConvLinkProblem(f.hub.ForegroundID()); got != "连接断了：EOF" {
		t.Fatalf("连接的问题 %q", got)
	}
	var failed error
	f.hub.RunOnConv(context.Background(), f.hub.ForegroundID(), func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Send(ctx, coreapi.Outgoing{Text: "在吗"})
	},
		func(err error) { failed = err })
	if failed == nil || f.link().Methods() != nil {
		t.Fatalf("断线时发消息：%v", failed)
	}
	var reopenLines []string
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.open" {
			reopenLines = hubtest.OpenRecorded(c)
			f.link().PushAll(reopenLines)
		}
		return nil, nil
	})
	f.link().Connect()
	calls := f.link().Took()
	if len(calls) != 1 || calls[0].Method != "conv.open" || calls[0].Str("session") != session || calls[0].Conv() != "w1" {
		t.Fatalf("重连后：%+v", calls)
	}
	hint, ok := calls[0].Params["sync"].(*coreapi.SyncHint)
	if !ok || hint == nil || hint.Epoch != beforeCursor.Epoch || hint.Count != beforeCursor.Count ||
		hint.Digest != beforeCursor.Digest || hint.PrevDigest != beforeCursor.PrevDigest || hint.Earlier != beforeCursor.Earlier {
		t.Fatalf("重连 conv.open 未携带匹配 sync 游标：got=%#v want=%+v", calls[0].Params["sync"], beforeCursor)
	}
	if len(reopenLines) != 1 || !strings.Contains(reopenLines[0], `"items_sync":"unchanged"`) {
		t.Fatalf("重连应走 items_sync:unchanged 单帧快速路径，实际推送 %d 帧：%v", len(reopenLines), reopenLines)
	}
	f.take()
	conv := f.hub.Conv(f.hub.ForegroundID()).Conv
	if f.hub.ConvLinkProblem(f.hub.ForegroundID()) != "" || !conv.Connected() || !strings.HasPrefix(f.texts(), "user:你好，介绍一下自己") {
		t.Fatalf("重新打开后：%q %s", f.hub.ConvLinkProblem(f.hub.ForegroundID()), f.texts())
	}
	if afterCursor := conv.SyncCursor(); afterCursor != beforeCursor || afterCursor.Count != 13 {
		t.Fatalf("重连后同步游标错配：before=%+v after=%+v", beforeCursor, afterCursor)
	}
}

func TestOpenFailsWhenTheDeviceIsUnreachable(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.OnCall(func(hubtest.Call) (json.RawMessage, error) {
			return nil, errors.New("连不上 box：connection refused")
		})
	}
	h, _ := newHub(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	h.OpenSession(hostlink.Session{ID: "s1", Backend: x.ID})
	if c := h.Conv(h.ForegroundID()); c.Opening || c.Conv != nil || c.Problem == nil || c.Problem.Error() != "无法打开该对话：连不上 box：connection refused" {
		t.Fatalf("打不开：%+v", c)
	}
	first := d.Chat(x.ID)
	if !first.Closed() {
		t.Error("没连上的连接还留着")
	}
	h.OpenSession(hostlink.Session{ID: "s2", Backend: x.ID})
	if d.Chats() != 2 {
		t.Errorf("再打开时没重新连：%d 条", d.Chats())
	}
}

func TestRemovingTheDeviceClosesItsChat(t *testing.T) {
	f := newChatFixture(t)
	f.hub.NewChat()
	if err := f.hub.RemoveHost(f.id); err != nil {
		t.Fatal(err)
	}
	if f.hub.Conv(f.hub.ForegroundID()) != nil || !f.link().Closed() {
		t.Fatal("删了设备，对话和连接还在")
	}
}

func TestRunOnConvThenSkipsWhenTheChatChanged(t *testing.T) {
	f := newChatFixture(t)
	s1ID := f.hub.OpenSession(hostlink.Session{ID: "s1", File: "/f1", Cwd: "/w", Backend: f.id})
	ran := 0
	f.hub.RunOnConvThen(s1ID, func(context.Context, *chat.Conversation) func() { return func() { ran++ } }, nil)
	if ran != 1 {
		t.Fatalf("对话没换：跑了 %d 次", ran)
	}
	f.hub.RunOnConvThen(s1ID, func(context.Context, *chat.Conversation) func() {
		f.hub.OpenSession(hostlink.Session{ID: "s2", File: "/f2", Cwd: "/w", Backend: f.id})
		return func() { ran++ }
	}, nil)
	if ran != 1 {
		t.Fatal("对话换走了，结果还交给了新对话")
	}
}

func TestRunOnConvThenReportsWhenItGivesUp(t *testing.T) {
	f := newChatFixture(t)
	s1ID := f.hub.OpenSession(hostlink.Session{ID: "s1", File: "/f1", Cwd: "/w", Backend: f.id})
	var gaveUp []error
	abandoned := func(err error) { gaveUp = append(gaveUp, err) }
	ran := 0

	f.hub.RunOnConvThen(s1ID, func(context.Context, *chat.Conversation) func() { return func() { ran++ } }, abandoned)
	if ran != 1 || len(gaveUp) != 0 {
		t.Fatalf("正常交回：ran=%d gaveUp=%v", ran, gaveUp)
	}

	did := false
	f.hub.RunOnConvThen("gone", func(context.Context, *chat.Conversation) func() { did = true; return nil }, abandoned)
	if did || len(gaveUp) != 1 || gaveUp[0] == nil {
		t.Fatalf("对话不在：did=%v gaveUp=%v", did, gaveUp)
	}

	f.hub.RunOnConvThen(s1ID, func(context.Context, *chat.Conversation) func() {
		f.hub.OpenSession(hostlink.Session{ID: "s2", File: "/f2", Cwd: "/w", Backend: f.id})
		return func() { ran++ }
	}, abandoned)
	if ran != 1 || len(gaveUp) != 2 || gaveUp[1] == nil {
		t.Fatalf("对话换走了：ran=%d gaveUp=%v", ran, gaveUp)
	}

	s3ID := f.hub.OpenSession(hostlink.Session{ID: "s3", File: "/f3", Cwd: "/w", Backend: f.id})
	f.hub.RunOnConvThen(s3ID, func(context.Context, *chat.Conversation) func() {
		f.hub.OpenSession(hostlink.Session{ID: "s4", File: "/f4", Cwd: "/w", Backend: f.id})
		return nil
	}, abandoned)
	if len(gaveUp) != 2 {
		t.Fatalf("没有结果要交回：gaveUp=%v", gaveUp)
	}
}

func TestRunOnConvThenReportsTheOpenFailure(t *testing.T) {
	d := hubtest.NewDevices()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.OnCall(func(hubtest.Call) (json.RawMessage, error) {
			return nil, errors.New("连不上 box：connection refused")
		})
	}
	h, _ := newHub(t, d)
	x, _ := h.AddHost("box", "", d.Found("box"))
	id := h.OpenSession(hostlink.Session{ID: "s1", Backend: x.ID})
	var got error
	did := false
	h.RunOnConvThen(id, func(context.Context, *chat.Conversation) func() { did = true; return nil }, func(err error) { got = err })
	if did || got == nil || !strings.Contains(got.Error(), "connection refused") {
		t.Fatalf("打开失败：did=%v err=%v", did, got)
	}
}

func TestSendUserUnarchivesArchivedSession(t *testing.T) {
	f := newChatFixture(t)
	f.listed()
	now := time.Now()

	s2 := find(f.hub, "s2")
	s2ID := f.hub.OpenSession(s2)
	f.devices.FailMethod("conv.send", errors.New("busy"))
	if err := f.hub.SendUser(context.Background(), f.hub.Conv(s2ID).Conv, coreapi.Outgoing{Text: "继续"}); err == nil {
		t.Fatal("预期发送失败")
	}
	if !find(f.hub, "s2").Archived || len(f.devices.TakeCallStrings("sessions.")) != 0 {
		t.Fatalf("发送失败不应取消归档：%+v", find(f.hub, "s2"))
	}

	f.devices.FailMethod("conv.send", nil)
	if err := f.hub.SendUser(context.Background(), f.hub.Conv(s2ID).Conv, coreapi.Outgoing{Text: "继续"}); err != nil {
		t.Fatalf("SendUser: %v", err)
	}
	if find(f.hub, "s2").Archived {
		t.Fatal("发送成功后 s2 仍处于已归档状态")
	}
	if len(f.hub.Archived(now, f.hub.Conv(s2ID).Session)) != 0 {
		t.Fatalf("s2 仍留在归档分组：%+v", f.hub.Archived(now, f.hub.Conv(s2ID).Session))
	}
	wantCalls := []string{
		f.id + ` sessions.archive {"archived":false,"session":"s2"}`,
		f.id + ` sessions.order {"rank":30.5,"session":"s2"}`,
	}
	if got := f.devices.TakeCallStrings("sessions."); !slices.Equal(got, wantCalls) {
		t.Fatalf("核心调用 = %v, want %v", got, wantCalls)
	}
	if chats := ids(f.hub.Groups(now, f.hub.Conv(s2ID).Session).Chats); len(chats) == 0 || chats[0] != "s2" {
		t.Fatalf("自动取消归档后 s2 应在对话区首位：%v", chats)
	}

	s1ID := f.hub.OpenSession(find(f.hub, "s1"))
	if err := f.hub.SendUser(context.Background(), f.hub.Conv(s1ID).Conv, coreapi.Outgoing{Text: "普通消息"}); err != nil {
		t.Fatalf("SendUser s1: %v", err)
	}
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 0 {
		t.Fatalf("未归档会话不应发 sessions.archive：%v", got)
	}

	older := hostlink.Session{ID: "old-archived", File: "/f/old", Cwd: "/w", Backend: f.id, Title: "旧归档", Archived: true, Ended: true, Replied: now.UnixMilli()}
	oldID := f.hub.OpenSession(older)
	if err := f.hub.SendUser(context.Background(), f.hub.Conv(oldID).Conv, coreapi.Outgoing{Text: "复活"}); err != nil {
		t.Fatalf("SendUser old-archived: %v", err)
	}
	cur := f.hub.Conv(oldID).Session
	if cur.Archived || cur.Ended {
		t.Fatalf("超限旧归档会话发送后应已取消归档且不再标记为已结束：%+v", cur)
	}
	groups := f.hub.Groups(now, cur)
	if len(groups.Chats) == 0 || groups.Chats[0].ID != "old-archived" {
		t.Fatalf("old-archived 未出现在主列表 Chats 分组首位：%+v", groups.Chats)
	}
	wantOldCalls := []string{
		f.id + ` sessions.archive {"archived":false,"session":"old-archived"}`,
		f.id + ` sessions.order {"rank":30.75,"session":"old-archived"}`,
	}
	if got := f.devices.TakeCallStrings("sessions."); !slices.Equal(got, wantOldCalls) {
		t.Fatalf("超限旧归档核心调用 = %v, want %v", got, wantOldCalls)
	}

	s2Arch := find(f.hub, "s2")
	f.hub.SetArchived([]hostlink.Session{s2Arch}, true, func(err error) { t.Fatal(err) })
	f.devices.TakeCallStrings("sessions.")
	s2ID = f.hub.OpenSession(find(f.hub, "s2"))
	for _, txt := range []string{"", "   ", "/exit", " /quit "} {
		if err := f.hub.SendUser(context.Background(), f.hub.Conv(s2ID).Conv, coreapi.Outgoing{Text: txt}); err != nil {
			t.Fatalf("SendUser(%q): %v", txt, err)
		}
	}
	if !find(f.hub, "s2").Archived || len(f.devices.TakeCallStrings("sessions.")) != 0 {
		t.Fatalf("/exit 或空白不应取消归档：%+v", find(f.hub, "s2"))
	}
}

func TestSendUserSetsBusyMode(t *testing.T) {
	f := newChatFixture(t)
	convID := f.hub.NewChat()
	conv := f.hub.Conv(convID).Conv
	f.link().Took()

	for _, mode := range []settings.BusySendMode{
		settings.BusySendAfterStep,
		settings.BusySendInterrupt,
		settings.BusySendAfterTurn,
	} {
		if err := f.hub.Settings().SetBusySendMode(mode); err != nil {
			t.Fatal(err)
		}
		if err := f.hub.SendUser(t.Context(), conv, coreapi.Outgoing{Text: "hi"}); err != nil {
			t.Fatal(err)
		}
		calls := f.link().Took()
		if len(calls) != 1 || calls[0].Method != "conv.send" {
			t.Fatalf("mode=%q calls=%+v", mode, calls)
		}
		if got := calls[0].Str("busy_mode"); got != string(mode) {
			t.Fatalf("mode=%q sent busy_mode=%q (%s)", mode, got, calls[0].JSON())
		}
		if strings.Contains(calls[0].JSON(), `"steer"`) {
			t.Fatalf("mode=%q unexpectedly sent legacy steer field: %s", mode, calls[0].JSON())
		}
	}
}

func TestChatLifecycleRunlogSeverity(t *testing.T) {
	rl := runlog.Open(t.TempDir(), nil)
	prevOut := log.Writer()
	prevFlags := log.Flags()
	log.SetFlags(0)
	log.SetOutput(rl)
	t.Cleanup(func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})

	f := newChatFixture(t)
	_ = f.hub.NewChat()
	convID := f.hub.OpenSession(hostlink.Session{ID: "s-reopen", Backend: f.id, Title: "已有会话", Cwd: "/repo", Harness: "agy"})
	if f.hub.Conv(convID).Conv == nil {
		t.Fatal("expected opened session")
	}

	for _, e := range rl.Entries() {
		if e.Level != runlog.Info {
			t.Fatalf("normal chat lifecycle should not emit warnings, got %+v (all=%+v)", e, rl.Entries())
		}
	}

	f.link().Drop("connection refused")
	f.link().Drop("connection refused")
	f.link().Drop("connection refused")
	f.link().Drop("protocol mismatch")
	f.link().Connect()
	f.link().Drop("connection refused")

	var warnings []string
	for _, e := range rl.Entries() {
		if e.Level >= runlog.Warn {
			warnings = append(warnings, e.Message)
		}
	}
	wantWarnings := []string{
		"conn[" + f.id + "] state=disconnected why=connection refused",
		"conn[" + f.id + "] state=disconnected why=protocol mismatch",
		"conn[" + f.id + "] state=disconnected why=connection refused",
	}
	if !slices.Equal(warnings, wantWarnings) {
		t.Fatalf("warnings = %q, want %q (all=%+v)", warnings, wantWarnings, rl.Entries())
	}
}

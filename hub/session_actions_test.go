package hub

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
)

func TestRequestEndAndArchiveSessions(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	sIdle := hostlink.Session{Backend: x.ID, ID: "s-idle", Title: "空闲"}
	sBusy := hostlink.Session{Backend: x.ID, ID: "s-busy", Title: "回答中"}
	sExt := hostlink.Session{Backend: x.ID, ID: "s-ext", Title: "外部", External: true}
	sEnded := hostlink.Session{Backend: x.ID, ID: "s-ended", Title: "已结束", Ended: true}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{sIdle, sBusy, sExt, sEnded}})
	d.PushActivity(x.ID, map[string]hostlink.Activity{"s-busy": {State: "answering"}})

	// 1. 空闲结束：不弹窗，直接发 sessions.end
	if cf := h.RequestEndSessions([]hostlink.Session{sIdle}, false, "zh-Hans", func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("空闲会话结束不应确认：%+v", cf)
	}
	if calls := d.TakeCallStrings("sessions."); len(calls) != 1 || !strings.Contains(calls[0], "sessions.end ") {
		t.Fatalf("空闲结束调用不对：%v", calls)
	}

	// 2. 进行中结束：未确认返回确认信息且不发请求，英文语言同样本地化
	cfBusy := h.RequestEndSessions([]hostlink.Session{sBusy}, false, "zh-Hans", nil)
	if cfBusy == nil || cfBusy.Title != locales.In("zh-Hans").SessionEndTitle() || cfBusy.Button != locales.In("zh-Hans").SessionEndButton() || cfBusy.Summary != locales.In("zh-Hans").SessionEndBusySummary() {
		t.Fatalf("单条进行中确认文案不对：%+v", cfBusy)
	}
	cfBusyEn := h.RequestEndSessions([]hostlink.Session{sBusy}, false, "en", nil)
	if cfBusyEn == nil || cfBusyEn.Title != locales.In("en").SessionEndTitle() || cfBusyEn.Button != locales.In("en").SessionEndButton() {
		t.Fatalf("英文单条确认文案不对：%+v", cfBusyEn)
	}
	if calls := d.TakeCallStrings("sessions."); len(calls) != 0 {
		t.Fatalf("未确认前不应发请求：%v", calls)
	}

	// 3. 外部占用结束：文案写别处，确认后发 sessions.end_elsewhere
	cfExt := h.RequestEndSessions([]hostlink.Session{sExt}, false, "zh-Hans", nil)
	if cfExt == nil || !strings.Contains(cfExt.Summary, "别处") {
		t.Fatalf("外部占用确认文案不对：%+v", cfExt)
	}
	if cf := h.RequestEndSessions([]hostlink.Session{sExt}, true, "zh-Hans", func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("confirmed=true 不应再弹窗：%+v", cf)
	}
	if calls := d.TakeCallStrings("sessions."); len(calls) != 1 || !strings.Contains(calls[0], "sessions.end_elsewhere") {
		t.Fatalf("外部占用确认结束应发 sessions.end_elsewhere：%v", calls)
	}

	// 4. 批量结束（跳过已结束）：标题按运行中计数（2），摘要写批量文案
	cfBatch := h.RequestEndSessions([]hostlink.Session{sIdle, sBusy, sEnded}, false, "zh-Hans", nil)
	if cfBatch == nil || cfBatch.Title != locales.In("zh-Hans").SessionBatchEndTitle(2) || cfBatch.Summary != locales.In("zh-Hans").SessionEndBusyManySummary() {
		t.Fatalf("批量结束确认文案不对：%+v", cfBatch)
	}

	// 5. 归档空闲运行中会话：不弹窗，中枢编排同时发 sessions.end 与 sessions.archive
	if cf := h.RequestArchiveSessions([]hostlink.Session{sIdle}, true, false, "zh-Hans", func(err error) { t.Error(err) }, func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("空闲运行中会话归档不应确认：%+v", cf)
	}
	gotArchive := strings.Join(d.TakeCallStrings("sessions."), "\n")
	if !strings.Contains(gotArchive, "sessions.end ") || !strings.Contains(gotArchive, "sessions.archive ") {
		t.Fatalf("归档空闲运行中会话应同时停进程与归档：%s", gotArchive)
	}

	// 6. 归档进行中会话：未确认返回「归档并结束」与「归档」按钮，确认后停进程并归档
	cfArch := h.RequestArchiveSessions([]hostlink.Session{sBusy}, true, false, "zh-Hans", nil, nil)
	if cfArch == nil || cfArch.Title != locales.In("zh-Hans").SessionArchiveRunningTitle() || cfArch.Button != locales.In("zh-Hans").SessionArchiveButton() || cfArch.Summary != locales.In("zh-Hans").SessionEndBusySummary() {
		t.Fatalf("归档运行中单条确认文案不对：%+v", cfArch)
	}
	if calls := d.TakeCallStrings("sessions."); len(calls) != 0 {
		t.Fatalf("归档未确认前不应发请求：%v", calls)
	}
	if cf := h.RequestArchiveSessions([]hostlink.Session{sBusy}, true, true, "zh-Hans", func(err error) { t.Error(err) }, func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("confirmed=true 归档不应再弹窗：%+v", cf)
	}
	gotArchConfirmed := strings.Join(d.TakeCallStrings("sessions."), "\n")
	if !strings.Contains(gotArchConfirmed, "sessions.end ") || !strings.Contains(gotArchConfirmed, "sessions.archive ") {
		t.Fatalf("确认归档应同时停进程与归档：%s", gotArchConfirmed)
	}

	// 7. 取消归档：不弹窗、不停进程，只发 sessions.archive
	sBusyArchived := sBusy
	sBusyArchived.Archived = true
	if cf := h.RequestArchiveSessions([]hostlink.Session{sBusyArchived}, false, false, "zh-Hans", nil, func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("取消归档不应弹窗：%+v", cf)
	}
	gotUnarch := strings.Join(d.TakeCallStrings("sessions."), "\n")
	if strings.Contains(gotUnarch, "sessions.end") || !strings.Contains(gotUnarch, "sessions.archive ") {
		t.Fatalf("取消归档应只发 sessions.archive：%s", gotUnarch)
	}
}

func TestRequestEndChatAndTryExitChat(t *testing.T) {
	f := newChatFixture(t)
	h := f.hub
	s := hostlink.Session{Backend: f.id, ID: "s-chat", Title: "对话"}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{s}})
	h.OpenSession(s)
	link := f.link()

	// 1. 已结束（无进程、无外部占用）：planEndChat 返回 canEnd=false，TryExitChat 拦截且静默完成
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-chat","process":false,"busy":false}`)
	if canEnd, cf := h.planEndChat("", "zh-Hans"); canEnd || cf != nil {
		t.Fatalf("已结束时 planEndChat=(%v,%+v)，期望 (false,nil)", canEnd, cf)
	}
	doneCalled := false
	if handled, cf := h.TryExitChat("", "/exit", 0, "zh-Hans", func(err error) {
		if err != nil {
			t.Error(err)
		}
		doneCalled = true
	}); !handled || cf != nil || !doneCalled {
		t.Fatalf("已结束时 TryExitChat=(%v,%+v) done=%v", handled, cf, doneCalled)
	}
	if handled, _ := h.TryExitChat("", "/exit", 1, "zh-Hans", nil); handled {
		t.Fatal("带附件的 /exit 不应被拦截")
	}

	// 2. 空闲进程：TryExitChat 直接结束
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-chat","process":true,"busy":false}`)
	_ = link.Took()
	if handled, cf := h.TryExitChat("", " /quit ", 0, "zh-Hans", nil); !handled || cf != nil {
		t.Fatalf("空闲时 TryExitChat=(%v,%+v)", handled, cf)
	}
	endCount := 0
	for _, c := range link.Took() {
		if c.Method == "conv.end" {
			endCount++
		}
	}
	if endCount != 1 {
		t.Fatalf("空闲时应发 conv.end，实际 %d", endCount)
	}

	// 3. 协同工作中成员：RequestEndChat 未确认返回确认信息
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-chat","process":true,"busy":false,"swarm":{"title":"协同","workingCount":2,"members":[]}}`)
	if cf := h.RequestEndChat("", false, "zh-Hans", nil); cf == nil || cf.Summary != locales.In("zh-Hans").SessionEndBusySummary() {
		t.Fatalf("协同工作中应返回确认信息：%+v", cf)
	}

	// 4. 外部占用：确认文案带占用方位置，侧栏归档该会话也能读到占用方位置并收口前台对话
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-chat","process":false,"blocked":true,"occupant":{"status":"idle","hands_over":true,"app":"terminal","device":"work-pc"}}`)
	cfChat := h.RequestEndChat("", false, "zh-Hans", nil)
	if cfChat == nil || !strings.Contains(cfChat.Summary, "work-pc 的终端中") {
		t.Fatalf("聊天页外部占用确认文案应带位置：%+v", cfChat)
	}
	sExt := s
	sExt.External = true
	cfSide := h.RequestArchiveSessions([]hostlink.Session{sExt}, true, false, "zh-Hans", nil, nil)
	if cfSide == nil || !strings.Contains(cfSide.Summary, "work-pc 的终端中") {
		t.Fatalf("侧栏归档前台外部会话应复用占用方位置：%+v", cfSide)
	}

	// 5. 开启 trackRunning 时归档进行中前台对话：确认后直接关闭前台对话不误停放后台
	h.SetTrackRunning(true)
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-chat","process":true,"busy":true,"blocked":false}`)
	if cf := h.RequestArchiveSessions([]hostlink.Session{s}, true, true, "zh-Hans", nil, nil); cf != nil {
		t.Fatalf("confirmed=true 归档不应返回确认：%+v", cf)
	}
	if h.ForegroundID() != "" || len(h.Convs()) != 0 {
		t.Fatalf("归档并停进程后前台对话应被收口，不留在后台：fg=%q convs=%d", h.ForegroundID(), len(h.Convs()))
	}
}

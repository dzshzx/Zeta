package hub

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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

	if cf := h.RequestEndSessions([]hostlink.Session{sIdle}, false, "zh-Hans", func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("空闲会话结束不应确认：%+v", cf)
	}
	if calls := d.TakeCallStrings("sessions."); len(calls) != 1 || !strings.Contains(calls[0], "sessions.end ") {
		t.Fatalf("空闲结束调用不对：%v", calls)
	}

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

	cfBatch := h.RequestEndSessions([]hostlink.Session{sIdle, sBusy, sEnded}, false, "zh-Hans", nil)
	if cfBatch == nil || cfBatch.Title != locales.In("zh-Hans").SessionBatchEndTitle(2) || cfBatch.Summary != locales.In("zh-Hans").SessionEndBusyManySummary() {
		t.Fatalf("批量结束确认文案不对：%+v", cfBatch)
	}

	if cf := h.RequestArchiveSessions([]hostlink.Session{sIdle}, true, false, "zh-Hans", func(err error) { t.Error(err) }, func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("空闲运行中会话归档不应确认：%+v", cf)
	}
	gotArchive := strings.Join(d.TakeCallStrings("sessions."), "\n")
	if !strings.Contains(gotArchive, "sessions.end ") || !strings.Contains(gotArchive, "sessions.archive ") {
		t.Fatalf("归档空闲运行中会话应同时停进程与归档：%s", gotArchive)
	}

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

	link.Push(`{"type":"conv.state","conv":"w1","session":"s-chat","process":true,"busy":false,"swarm":{"title":"协同","workingCount":2,"members":[]}}`)
	if cf := h.RequestEndChat("", false, "zh-Hans", nil); cf == nil || cf.Summary != locales.In("zh-Hans").SessionEndBusySummary() {
		t.Fatalf("协同工作中应返回确认信息：%+v", cf)
	}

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

	h.SetTrackRunning(true)
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-chat","process":true,"busy":true,"blocked":false}`)
	if cf := h.RequestArchiveSessions([]hostlink.Session{s}, true, true, "zh-Hans", nil, nil); cf != nil {
		t.Fatalf("confirmed=true 归档不应返回确认：%+v", cf)
	}
	if h.ForegroundID() != "" || len(h.Convs()) != 0 {
		t.Fatalf("归档并停进程后前台对话应被收口，不留在后台：fg=%q convs=%d", h.ForegroundID(), len(h.Convs()))
	}
}

// 共享 server 占着的会话，结束确认说明它不能从这里结束，而不是「会停止那边的进程」。
func TestExternalEndSummaryForSharedServer(t *testing.T) {
	got := externalEndSummary(&sessionproto.Occupancy{Shared: true, SharedNoteCode: "occupancySharedCodex", SharedNote: "原文", App: sessionproto.AppTerminal}, nil, "zh-Hans")
	if !strings.Contains(got, "Codex 后台服务") || !strings.Contains(got, "无法接管或结束") {
		t.Fatalf("summary = %q", got)
	}
	if plain := externalEndSummary(&sessionproto.Occupancy{App: sessionproto.AppTerminal}, nil, "zh-Hans"); plain == got {
		t.Fatalf("普通外部占用的说明不应变：%q", plain)
	}
}

func TestRequestEndAndArchiveSessionsSkipSharedServers(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	sShared := hostlink.Session{
		Backend:        x.ID,
		ID:             "s-shared",
		Title:          "共享服务",
		External:       true,
		Shared:         true,
		SharedNoteCode: "occupancySharedAgy",
		SharedNote:     "共享原文",
	}
	sShared2 := sShared
	sShared2.ID = "s-shared-2"
	sBusy := hostlink.Session{Backend: x.ID, ID: "s-busy", Title: "回答中"}
	d.Push(x.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{sShared, sShared2, sBusy}})
	d.PushActivity(x.ID, map[string]hostlink.Activity{"s-busy": {State: "answering"}})

	// 单条共享服务（未在 h.convs 打开）：不弹必败确认，不发 sessions.end_elsewhere，通过 failed 告知原因
	var gotErr error
	if cf := h.RequestEndSessions([]hostlink.Session{sShared}, false, "zh-Hans", func(err error) { gotErr = err }); cf != nil {
		t.Fatalf("共享服务会话结束不应弹确认框：%+v", cf)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "agy 共享服务") || !strings.Contains(gotErr.Error(), "无法接管或结束") {
		t.Fatalf("共享服务结束应返回按工具说明：%v", gotErr)
	}
	if calls := d.TakeCallStrings("sessions."); len(calls) != 0 {
		t.Fatalf("共享服务结束不应发 RPC：%v", calls)
	}

	// 批量结束混合共享服务与可结束会话：仅针对可结束的 1 条弹确认，确认后仅结束 sBusy
	cfMixEnd := h.RequestEndSessions([]hostlink.Session{sShared, sBusy}, false, "zh-Hans", nil)
	if cfMixEnd == nil || cfMixEnd.Title != locales.In("zh-Hans").SessionEndTitle() {
		t.Fatalf("混合批量结束应只计可结束条目：%+v", cfMixEnd)
	}
	if cf := h.RequestEndSessions([]hostlink.Session{sShared, sBusy}, true, "zh-Hans", func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("confirmed=true 不应再弹窗：%+v", cf)
	}
	if calls := d.TakeCallStrings("sessions."); len(calls) != 1 || !strings.Contains(calls[0], "sessions.end ") || !strings.Contains(calls[0], "s-busy") {
		t.Fatalf("混合批量结束应只对 s-busy 发 sessions.end：%v", calls)
	}

	// 单条共享服务归档：不弹必败的结束确认，不发 sessions.end_elsewhere，直接归档
	if cf := h.RequestArchiveSessions([]hostlink.Session{sShared}, true, false, "zh-Hans", func(err error) { t.Error(err) }, func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("共享服务归档不应弹结束确认：%+v", cf)
	}
	gotSharedArch := strings.Join(d.TakeCallStrings("sessions."), "\n")
	if strings.Contains(gotSharedArch, "sessions.end") || !strings.Contains(gotSharedArch, "sessions.archive ") {
		t.Fatalf("共享服务归档应仅发 sessions.archive：%s", gotSharedArch)
	}

	// 批量归档混合共享服务与可结束进行中会话：确认后仅对 sBusy 发 sessions.end，并对两条都发 sessions.archive
	cfMixArch := h.RequestArchiveSessions([]hostlink.Session{sShared2, sBusy}, true, false, "zh-Hans", nil, nil)
	if cfMixArch == nil || cfMixArch.Title != locales.In("zh-Hans").SessionBatchArchiveTitle(2) || cfMixArch.Summary != locales.In("zh-Hans").SessionEndBusySummary() {
		t.Fatalf("混合批量归档确认文案不对：%+v", cfMixArch)
	}
	if cf := h.RequestArchiveSessions([]hostlink.Session{sShared2, sBusy}, true, true, "zh-Hans", func(err error) { t.Error(err) }, func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("confirmed=true 不应再弹窗：%+v", cf)
	}
	callsMixArch := d.TakeCallStrings("sessions.")
	endCalls, archCalls := 0, 0
	for _, c := range callsMixArch {
		if strings.Contains(c, "sessions.end_elsewhere") {
			t.Fatalf("混合批量归档不应对共享服务发 end_elsewhere：%v", callsMixArch)
		}
		if strings.Contains(c, "sessions.end ") {
			endCalls++
		}
		if strings.Contains(c, "sessions.archive ") {
			archCalls++
		}
	}
	if endCalls != 1 || archCalls != 2 {
		t.Fatalf("混合批量归档调用数不对：end=%d arch=%d calls=%v", endCalls, archCalls, callsMixArch)
	}
}

func TestCanEndAndRequestEndWhenOpenedConvOverridesStaleShared(t *testing.T) {
	f := newChatFixture(t)
	h := f.hub
	s := hostlink.Session{
		Backend:        f.id,
		ID:             "s-stale-shared",
		Title:          "曾被共享占用",
		External:       true,
		Shared:         true,
		SharedNoteCode: "occupancySharedCodex",
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{s}})
	h.OpenSession(s)
	link := f.link()

	// Blocked 且 Occupant 缺失时仍回退 s.Shared，不误判为可结束
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-stale-shared","process":false,"blocked":true}`)
	if h.CanEndSession(s) {
		t.Fatal("blocked 且 occupant 缺失时应回退列表 s.Shared，CanEndSession 必须为 false")
	}

	// Zeta 已接管运行（!Blocked && Process）时不再采信陈旧的 s.Shared / s.External
	link.Push(`{"type":"conv.state","conv":"w1","session":"s-stale-shared","process":true,"blocked":false,"busy":false}`)
	if !h.CanEndSession(s) {
		t.Fatal("已接管运行的对话应覆盖陈旧 s.Shared，CanEndSession 应为 true")
	}
	if cf := h.RequestEndSessions([]hostlink.Session{s}, false, "zh-Hans", func(err error) { t.Error(err) }); cf != nil {
		t.Fatalf("已接管且空闲时不应弹确认：%+v", cf)
	}
	calls := f.devices.TakeCallStrings("sessions.")
	if len(calls) != 1 || !strings.Contains(calls[0], "sessions.end ") || strings.Contains(calls[0], "sessions.end_elsewhere") {
		t.Fatalf("已接管运行的会话应发 sessions.end 而非 sessions.end_elsewhere：%v", calls)
	}
}

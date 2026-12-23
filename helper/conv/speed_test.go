package conv

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func speedRequests(l *fakeLink) []string {
	var out []string
	for _, m := range l.lines("control_request/apply_flag_settings") {
		if v, ok := m["request"].(map[string]any)["service_tier"].(string); ok {
			out = append(out, v)
		}
	}
	return out
}

func wantSpeed(t *testing.T, h *harness, want any) {
	t.Helper()
	if got := h.state(1, "speed"); got != want {
		t.Fatalf("速度档状态 %v，应为 %v", got, want)
	}
}

func codexChat(t *testing.T, defaultSpeed string) *harness {
	t.Helper()
	h := newHarness(t)
	toolOf(&h.m.deps, sessionproto.HarnessCodex).DefaultSpeed = func() string { return defaultSpeed }
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	return h
}

func (h *harness) startCodex() (*Conversation, *fakeLink) {
	h.t.Helper()
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLineFor(bridgeproto.HarnessCodex, "s1"))
	return c, l
}

func TestSpeedSentOnStartAndLive(t *testing.T) {
	h := codexChat(t, "")
	wantSpeed(t, h, sessionproto.SpeedStandard)
	h.call(1, "conv.speed", map[string]any{"conv": "a", "value": "ultrafast"})
	wantSpeed(t, h, "ultrafast")

	c, l := h.startCodex()
	if got := speedRequests(l); !slices.Equal(got, []string{"ultrafast"}) {
		t.Fatalf("起进程后下发的速度档：%v", got)
	}
	h.call(1, "conv.speed", map[string]any{"conv": "a", "value": "priority"})
	h.settle(c)
	if got := speedRequests(l); !slices.Equal(got, []string{"ultrafast", "priority"}) {
		t.Fatalf("进程在时应当场下发：%v", got)
	}
	const applyReq, settingsReq = "control_request/apply_flag_settings", "control_request/get_settings"
	if got := sentKinds(l, applyReq, settingsReq); got[len(got)-1] != settingsReq {
		t.Fatalf("改完要问实际生效的：%v", got)
	}
}

func TestSpeedNotChosenFollowsReported(t *testing.T) {
	h := codexChat(t, "ultrafast")
	wantSpeed(t, h, "ultrafast")
	if got := h.state(1, "speed_inherited"); got != true {
		t.Fatalf("新对话应标记继承的默认 Ultrafast：%v", got)
	}
	c, l := h.startCodex()
	if got := speedRequests(l); len(got) != 0 {
		t.Fatalf("没选过不该下发：%v", got)
	}
	answerSettings(h, c, l, `{"service_tier":"priority"}`)
	wantSpeed(t, h, "priority")
	if got := h.state(1, "speed_inherited"); got != false {
		t.Fatalf("进程已报告实际速度，不需要再按模型退档：%v", got)
	}
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "low"})
	answerSettings(h, c, l, `{"service_tier":"flex"}`)
	wantSpeed(t, h, sessionproto.SpeedStandard)
}

func TestUnsupportedSpeedShownAsStandardButKept(t *testing.T) {
	h := codexChat(t, "")
	h.call(1, "conv.speed", map[string]any{"conv": "a", "value": "ultrafast"})
	c, l := h.startCodex()
	answerSettings(h, c, l, `{"service_tier":"default"}`)
	wantSpeed(t, h, sessionproto.SpeedStandard)
	if c.speed.picked != "ultrafast" {
		t.Fatalf("用户选的不该丢：%+v", c.speed)
	}
}

func TestChosenSpeedShownWithoutProcess(t *testing.T) {
	h := codexChat(t, "")
	h.call(1, "conv.speed", map[string]any{"conv": "a", "value": "ultrafast"})
	c, l := h.startCodex()
	answerSettings(h, c, l, `{"service_tier":"default"}`)
	wantSpeed(t, h, sessionproto.SpeedStandard)
	h.call(1, "conv.end", map[string]any{"conv": "a"})
	h.settle(c)
	wantSpeed(t, h, "ultrafast")
}

func TestSpeedRejectedByOldProcess(t *testing.T) {
	h := codexChat(t, "priority")
	c, l := h.startCodex()
	h.call(1, "conv.speed", map[string]any{"conv": "a", "value": "ultrafast"})
	wantSpeed(t, h, "ultrafast")
	answerSettings(h, c, l, `{"effort":"low"}`)
	wantSpeed(t, h, "priority")
	if c.speed.picked != "" || !hasNoticeContaining(h.texts(1), "/exit") {
		t.Fatalf("应撤销并说明：%+v %v", c.speed, h.texts(1))
	}
}

func TestSpeedApplyFailureRollsBack(t *testing.T) {
	h := codexChat(t, "")
	c, l := h.startCodex()
	h.call(1, "conv.speed", map[string]any{"conv": "a", "value": "priority"})
	_, id := lastRequest(t, l, "apply_flag_settings")
	h.respond(c, l, id, "", "不可用")
	wantSpeed(t, h, sessionproto.SpeedStandard)
	if !hasNoticeContaining(h.texts(1), "不可用") {
		t.Fatalf("缺少报错：%v", h.texts(1))
	}
}

func TestSpeedOnlyForCodex(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	wantSpeed(t, h, nil)
	if err := callConvErr(t, h, "conv.speed", map[string]any{"conv": "a", "value": "priority"}); err != errSpeedUnsupported {
		t.Fatalf("Antigravity 对话不该能选速度档：%v", err)
	}
	h = codexChat(t, "")
	for _, v := range []string{"", "warp"} {
		if err := callConvErr(t, h, "conv.speed", map[string]any{"conv": "a", "value": v}); err != errSpeedUnsupported {
			t.Fatalf("速度档 %q 应报错：%v", v, err)
		}
	}
}

func TestSpeedInChoicesAndClearedBySwitch(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex,
		"choices": map[string]any{"speed": "ultrafast"}})
	wantSpeed(t, h, "ultrafast")
	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": sessionproto.HarnessAgy})
	wantSpeed(t, h, nil)
	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": sessionproto.HarnessCodex})
	wantSpeed(t, h, sessionproto.SpeedStandard)
}

func TestSpeedRestoredFromHistory(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{Speed: "fast", Events: []HistoryEvent{histUser("u1", "旧问题"), histAnswer("m1", "旧回答")}}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/s.jsonl", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.settle(c)
	wantSpeed(t, h, "priority")
	_, l := h.startCodex()
	if got := speedRequests(l); len(got) != 0 {
		t.Fatalf("续接不该下发：%v", got)
	}
}

func TestStandardRestoredFromHistoryBeatsDefault(t *testing.T) {
	for _, recorded := range []string{"", sessionproto.SpeedStandard, "flex"} {
		h := newHarness(t)
		toolOf(&h.m.deps, sessionproto.HarnessCodex).DefaultSpeed = func() string { return "ultrafast" }
		h.history = HistoryResult{Speed: recorded, Events: []HistoryEvent{histUser("u1", "旧问题"), histAnswer("m1", "旧回答")}}
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/s.jsonl", "cwd": "/w", "harness": sessionproto.HarnessCodex})
		wantSpeed(t, h, sessionproto.SpeedStandard)
		c := h.conv(1, "a")
		waitLoaded(t, h, c)
		h.settle(c)
		wantSpeed(t, h, sessionproto.SpeedStandard)
	}
}

// 分支出的会话 Codex 不带原来的速度档：由新对话起进程时下发。
func TestForkCarriesSpeed(t *testing.T) {
	h := codexChat(t, "")
	c, l := h.startCodex()
	answerSettings(h, c, l, `{"service_tier":"priority"}`)
	h.feed(c, l, answerLinesFor(bridgeproto.HarnessCodex, "a1", "答一")...)
	h.feed(c, l, resultOKFor(bridgeproto.HarnessCodex))
	b := h.forkFrom(h.item(1, "answer", "答一")["id"])
	h.call(1, "conv.send", map[string]any{"conv": "b", "text": "二"})
	h.settle(b)
	if got := speedRequests(h.link(1)); !slices.Equal(got, []string{"priority"}) {
		t.Fatalf("分支起进程时下发的速度档：%v", got)
	}
}

func TestForkPreservesInheritedUltrafastAndReroutedDoesNotCorruptSpeed(t *testing.T) {
	// 1) 未显式覆盖的默认 Ultrafast 分叉后保留 speed_inherited=true，不固化成 picked。
	h := codexChat(t, "ultrafast")
	c, l := h.startCodex()
	answerSettings(h, c, l, `{"service_tier":"ultrafast"}`)
	h.feed(c, l, answerLinesFor(bridgeproto.HarnessCodex, "a1", "答一")...)
	h.feed(c, l, resultOKFor(bridgeproto.HarnessCodex))
	b := h.forkFrom(h.item(1, "answer", "答一")["id"])
	h.settle(b)
	st := h.clientState(1, "b")
	if st["speed"] != "ultrafast" || st["speed_inherited"] != true {
		t.Fatalf("继承默认 Ultrafast 分叉应保留 speed_inherited=true：speed=%v inherited=%v", st["speed"], st["speed_inherited"])
	}
	h.call(1, "conv.send", map[string]any{"conv": "b", "text": "分支追问"})
	h.settle(b)
	if got := speedRequests(h.link(1)); len(got) != 0 {
		t.Fatalf("继承默认 Ultrafast 分叉不应下发显式 picked 覆写：%v", got)
	}

	// 2) model/rerouted（model_fallback）后单轮 UsageUpdateBody.ServiceTier 不得覆写会话级 speed。
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.feed(c, l,
		busOut(bridgeproto.HarnessCodex, bridgeproto.NoticeBody{Level: "info", Subtype: "model_fallback", OriginalModel: "both", FallbackModel: "plain"}),
		busOut(bridgeproto.HarnessCodex, bridgeproto.UsageUpdateBody{Model: "plain", ServiceTier: "default"}),
	)
	h.settle(c)
	if got := h.clientState(1, "a")["speed"]; got != "ultrafast" {
		t.Fatalf("model/rerouted 后会话 a 速度档应保持 ultrafast，实际 %v", got)
	}

	// 3) RefreshDefaults 刷新已打开新对话的默认速度。
	curDefault := "default"
	hRef := newHarness(t)
	toolOf(&hRef.m.deps, sessionproto.HarnessCodex).DefaultSpeed = func() string { return curDefault }
	hRef.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	wantSpeed(t, hRef, "default")
	curDefault = "priority"
	hRef.m.RefreshDefaults(sessionproto.HarnessCodex)
	waitFor(t, "RefreshDefaults 推送新默认速度", func() bool { return hRef.state(1, "speed") == "priority" })
}

package conv

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// speedRequests 是写进 l 的各次 apply_flag_settings 里速度档的值（不带这一项的不算）。
func speedRequests(l *fakeLink) []string {
	var out []string
	for _, m := range l.lines("control_request/apply_flag_settings") {
		settings, _ := m["request"].(map[string]any)["settings"].(map[string]any)
		if v, ok := settings["serviceTier"].(string); ok {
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

// codexChat 开一个 Codex 新对话 a；defaultSpeed 是工具设置里的默认速度档。
func codexChat(t *testing.T, defaultSpeed string) *harness {
	t.Helper()
	h := newHarness(t)
	toolOf(&h.m.deps, sessionproto.HarnessCodex).DefaultSpeed = func() string { return defaultSpeed }
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	return h
}

// startCodex 在对话 a 里发一条消息，会话开始（会话号 s1）。
func (h *harness) startCodex() (*Conversation, *fakeLink) {
	h.t.Helper()
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	return c, l
}

// 没起进程时选的先记着，起进程后下发；进程在时当场改，再问实际生效的。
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

// 没选过时不下发，显示工具设置里的默认；进程报来后以它为准，认不出的档位（flex）按标准显示。
func TestSpeedNotChosenFollowsReported(t *testing.T) {
	h := codexChat(t, "priority")
	wantSpeed(t, h, "priority")
	c, l := h.startCodex()
	if got := speedRequests(l); len(got) != 0 {
		t.Fatalf("没选过不该下发：%v", got)
	}
	answerSettings(h, c, l, `{"serviceTier":"ultrafast"}`)
	wantSpeed(t, h, "ultrafast")
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "low"}) // 再问一次设置
	answerSettings(h, c, l, `{"serviceTier":"flex"}`)
	wantSpeed(t, h, sessionproto.SpeedStandard)
}

// 当前模型不支持选的那一档：进程报来的是标准，显示标准；选的仍记着，进程重起后照样下发。
func TestUnsupportedSpeedShownAsStandardButKept(t *testing.T) {
	h := codexChat(t, "")
	h.call(1, "conv.speed", map[string]any{"conv": "a", "value": "ultrafast"})
	c, l := h.startCodex()
	answerSettings(h, c, l, `{"serviceTier":"default"}`)
	wantSpeed(t, h, sessionproto.SpeedStandard)
	if c.speed.picked != "ultrafast" {
		t.Fatalf("用户选的不该丢：%+v", c.speed)
	}
}

// 进程没了之后换模型：显示的是用户选的（不支持的由中枢按标准显示），和下次起进程时下发的一致，不停在旧模型报的标准上。
func TestChosenSpeedShownWithoutProcess(t *testing.T) {
	h := codexChat(t, "")
	h.call(1, "conv.speed", map[string]any{"conv": "a", "value": "ultrafast"})
	c, l := h.startCodex()
	answerSettings(h, c, l, `{"serviceTier":"default"}`)
	wantSpeed(t, h, sessionproto.SpeedStandard)
	h.call(1, "conv.end", map[string]any{"conv": "a"})
	h.settle(c)
	wantSpeed(t, h, "ultrafast")
}

// 核心更新前启动、还在跑的进程不认速度档，却照样回成功：撤销选的，退回原来显示的并说明。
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

// 下发失败退回原来的并报错。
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

// 没有速度档的工具不报这一项，也不让选；认不出的值报错。
func TestSpeedOnlyForCodex(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	wantSpeed(t, h, nil)
	if err := callConvErr(t, h, "conv.speed", map[string]any{"conv": "a", "value": "priority"}); err != errSpeedUnsupported {
		t.Fatalf("Claude Code 对话不该能选速度档：%v", err)
	}
	h = codexChat(t, "")
	for _, v := range []string{"", "warp"} {
		if err := callConvErr(t, h, "conv.speed", map[string]any{"conv": "a", "value": v}); err != errSpeedUnsupported {
			t.Fatalf("速度档 %q 应报错：%v", v, err)
		}
	}
}

// 客户端记着的选择（choices）补得回来；切工具后清掉。
func TestSpeedInChoicesAndClearedBySwitch(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex,
		"choices": map[string]any{"speed": "ultrafast"}})
	wantSpeed(t, h, "ultrafast")
	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": sessionproto.HarnessClaude})
	wantSpeed(t, h, nil)
	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": sessionproto.HarnessCodex})
	wantSpeed(t, h, sessionproto.SpeedStandard)
}

// 打开历史会话先显示记录里最后的速度档（旧写法 fast 也认），起进程不下发：Codex 续接时自己恢复。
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

// 记录里最后是标准（或认不出的档位）时就显示标准，不拿工具设置里的默认顶上。
func TestStandardRestoredFromHistoryBeatsDefault(t *testing.T) {
	for _, recorded := range []string{sessionproto.SpeedStandard, "flex"} {
		h := newHarness(t)
		toolOf(&h.m.deps, sessionproto.HarnessCodex).DefaultSpeed = func() string { return "priority" }
		h.history = HistoryResult{Speed: recorded, Events: []HistoryEvent{histUser("u1", "旧问题"), histAnswer("m1", "旧回答")}}
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/s.jsonl", "cwd": "/w", "harness": sessionproto.HarnessCodex})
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
	answerSettings(h, c, l, `{"serviceTier":"priority"}`)
	h.feed(c, l,
		`{"type":"user","uuid":"u1","message":{"role":"user","content":"一"}}`,
		`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"答一"}]}}`,
		resultOK)
	b := h.forkFrom(h.item(1, "answer", "答一")["id"])
	h.call(1, "conv.send", map[string]any{"conv": "b", "text": "二"})
	h.settle(b)
	if got := speedRequests(h.link(1)); !slices.Equal(got, []string{"priority"}) {
		t.Fatalf("分支起进程时下发的速度档：%v", got)
	}
}

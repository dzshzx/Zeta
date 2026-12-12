package conv

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func ultracodeRequests(l *fakeLink) []bool {
	var out []bool
	for _, m := range l.lines("control_request/apply_flag_settings") {
		settings, _ := m["request"].(map[string]any)["settings"].(map[string]any)
		if v, ok := settings["ultracode"].(bool); ok {
			out = append(out, v)
		}
	}
	return out
}

func wantUltracode(t *testing.T, h *harness, on, available bool) {
	t.Helper()
	got, _ := h.state(1, "ultracode").(map[string]any)
	if got["on"] != on || got["available"] != available {
		t.Fatalf("ultracode 状态 %v，应为 on=%v available=%v", got, on, available)
	}
}

func startedChat(t *testing.T, text string) (*harness, *Conversation, *fakeLink) {
	t.Helper()
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": text})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	return h, c, l
}

func answerSettings(h *harness, c *Conversation, l *fakeLink, applied string) {
	h.t.Helper()
	_, id := lastRequest(h.t, l, "get_settings")
	h.respond(c, l, id, `{"applied":`+applied+`}`, "")
}

func TestUltracodeEndsWithProcess(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	wantUltracode(t, h, false, true)

	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	wantUltracode(t, h, true, true)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	if got := ultracodeRequests(l); !slices.Equal(got, []bool{true}) {
		t.Fatalf("起进程后下发的 ultracode：%v", got)
	}
	const initReq, applyReq, settingsReq = "control_request/initialize", "control_request/apply_flag_settings", "control_request/get_settings"
	subtypes := sentKinds(l, initReq, applyReq, settingsReq)
	init, apply, settings := slices.Index(subtypes, initReq), slices.Index(subtypes, applyReq), slices.Index(subtypes, settingsReq)
	if init < 0 || !(init < apply && apply < settings) {
		t.Fatalf("应依次 initialize、apply_flag_settings、get_settings：%v", subtypes)
	}
	answerSettings(h, c, l, `{"effort":"medium","ultracode":true,"ultracodeAvailable":true}`)
	h.feed(c, l, resultOK)
	wantUltracode(t, h, true, true)

	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": false})
	h.settle(c)
	wantUltracode(t, h, false, true)
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	h.settle(c)
	if got := ultracodeRequests(l); !slices.Equal(got, []bool{true, false, true}) {
		t.Fatalf("进程在时开关应当场下发：%v", got)
	}
	if got := sentKinds(l, applyReq, settingsReq); got[len(got)-1] != settingsReq {
		t.Fatalf("改完要问实际生效的：%v", got)
	}

	l.emit(host.Exit{Code: 0})
	h.settle(c)
	wantUltracode(t, h, false, true)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l2 := h.link(1)
	h.feed(c, l2, initLine("s1"))
	if got := ultracodeRequests(l2); len(got) != 0 {
		t.Fatalf("上个进程开的不该带到再起的进程：%v", got)
	}
}

func TestUltracodeNotChosenFollowsReported(t *testing.T) {
	h, c, l := startedChat(t, "一")
	if got := ultracodeRequests(l); len(got) != 0 {
		t.Fatalf("没选过不该下发：%v", got)
	}
	answerSettings(h, c, l, `{"ultracode":true,"ultracodeAvailable":true}`)
	wantUltracode(t, h, true, true)
}

func TestUltracodePickedOffSentOnStart(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": false})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	if got := ultracodeRequests(h.link(0)); !slices.Equal(got, []bool{false}) {
		t.Fatalf("选了关应下发：%v", got)
	}
}

func TestUltracodeUnavailable(t *testing.T) {
	h, c, l := startedChat(t, "一")
	turnOn := func(applied string) {
		h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
		_, id := lastRequest(t, l, "apply_flag_settings")
		h.respond(c, l, id, "", "")
		answerSettings(h, c, l, applied)
	}
	turnOn(`{"ultracode":false,"ultracodeAvailable":false,"ultracodeRequested":true}`)
	wantUltracode(t, h, false, false)
	turnOn(`{"effort":"high"}`)
	wantUltracode(t, h, false, false)
	turnOn(`{"ultracode":true,"ultracodeAvailable":true}`)
	wantUltracode(t, h, true, true)
}

func TestUltracodeApplyFailureRollsBack(t *testing.T) {
	h, c, l := startedChat(t, "一")
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	_, id := lastRequest(t, l, "apply_flag_settings")
	h.respond(c, l, id, "", "策略不允许")
	wantUltracode(t, h, false, true)
	if !hasNoticeContaining(h.texts(1), "开关 Ultracode 失败：策略不允许") {
		t.Fatalf("缺少开关 Ultracode 的报错：%v", h.texts(1))
	}
}

func TestUltracodeApplyFailureKeepsReportedAvailability(t *testing.T) {
	h, c, l := startedChat(t, "一")
	_, startID := lastRequest(t, l, "get_settings")
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	h.respond(c, l, startID, `{"applied":{"ultracode":false,"ultracodeAvailable":false}}`, "")
	_, applyID := lastRequest(t, l, "apply_flag_settings")
	h.respond(c, l, applyID, "", "策略不允许")
	wantUltracode(t, h, false, false)
}

// 输入框里发 /effort ultracode on：Claude Code 不另发事件，本地命令的 result 之后问一次设置。
func TestUltracodeSlashEffortRefreshesSettings(t *testing.T) {
	h, c, l := startedChat(t, "/effort ultracode on")
	before := len(l.lines("control_request/get_settings"))
	h.feed(c, l, `{"type":"result","subtype":"success","is_error":false,"local_command":"effort","result":"Ultracode on (this session only): dynamic workflows on every task. Effort stays medium."}`)
	if got := len(l.lines("control_request/get_settings")); got != before+1 {
		t.Fatalf("/effort 之后应问一次设置：%d → %d", before, got)
	}
	answerSettings(h, c, l, `{"ultracode":true,"ultracodeAvailable":true}`)
	wantUltracode(t, h, true, true)
}

func TestUltracodeReportedFlagChange(t *testing.T) {
	h, c, l := startedChat(t, "一")
	h.feed(c, l, `{"type":"apply_flag_settings","settings":{"ultracode":true}}`, resultOK)
	wantUltracode(t, h, true, true)
}

func TestUltracodeCarriedIntoFork(t *testing.T) {
	const on, off = `{"ultracode":true,"ultracodeAvailable":true}`, `{"ultracode":false,"ultracodeAvailable":true}`
	for name, tc := range map[string]struct {
		pick     bool
		reported string
		want     bool
	}{
		"开着":          {true, on, true},
		"选了关":         {false, off, false},
		"选了开又用命令关掉":   {true, off, false},
		"选了开但这个模型用不了": {true, `{"ultracode":false,"ultracodeAvailable":false}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, c, l := startedChat(t, "一")
			h.feed(c, l, answerLines("m1", "好的")...)
			h.feed(c, l, resultOK)
			h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": tc.pick})
			answerSettings(h, c, l, tc.reported)
			h.forkFrom(h.item(1, "answer", "好的")["id"])
			n := len(h.starts)
			h.call(1, "conv.prepare", map[string]any{"conv": "b"})
			if got := ultracodeRequests(h.link(n)); !slices.Equal(got, []bool{tc.want}) {
				t.Fatalf("分支的进程应下发 %v：%v", tc.want, got)
			}
		})
	}
}

func TestUltracodeClaudeOnly(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	if v, ok := h.client(1).state["ultracode"]; !ok || v != nil {
		t.Fatalf("Antigravity 对话的 ultracode 应为 null：%v（有没有：%v）", v, ok)
	}
	if err := callConvErr(t, h, "conv.ultracode", map[string]any{"conv": "a", "on": true}); err == nil {
		t.Fatal("Antigravity 对话开 Ultracode 应报错")
	}
}

func TestUltracodeRestoredFromChoices(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "choices": map[string]any{"ultracode": true}})
	wantUltracode(t, h, true, true)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	if got := ultracodeRequests(l); !slices.Equal(got, []bool{true}) {
		t.Fatalf("补回的选择应在起进程后下发：%v", got)
	}
}

func TestUltracodeClearedOnHarnessSwitch(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": "agy"})
	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": "claude"})
	wantUltracode(t, h, false, true)
}

func TestUltracodeShownWhileProcessRuns(t *testing.T) {
	t.Run("开着记进托管元信息", func(t *testing.T) {
		h := newHarness(t)
		var synced []bool
		h.m.deps.Host.UpdateMeta = func(_ string, p host.MetaPatch) error {
			if p.Ultracode != nil {
				synced = append(synced, *p.Ultracode)
			}
			return nil
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		h.feed(h.conv(1, "a"), h.link(0), initLine("s1"), resultOK)
		if !slices.Equal(synced, []bool{true}) {
			t.Fatalf("开着应记进托管元信息：%v", synced)
		}
	})

	reopen := func(t *testing.T, running bool) (*harness, *Conversation) {
		t.Helper()
		h := newHarness(t)
		h.m.deps.Host.Running = func(session string) (host.Meta, bool) {
			return host.Meta{Session: session, Ultracode: true}, running
		}
		h.m.deps.Host.EndHosted = func(string) bool { return running }
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
		c := h.conv(1, "a")
		h.settle(c)
		wantUltracode(t, h, running, true)
		return h, c
	}
	for name, running := range map[string]bool{"进程还在时重新打开": true, "进程没了时重新打开": false} {
		t.Run(name, func(t *testing.T) {
			h, _ := reopen(t, running)
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
			if got := ultracodeRequests(h.link(0)); len(got) != 0 {
				t.Fatalf("没选过不该下发：%v", got)
			}
		})
	}

	t.Run("没接着进程时结束会话", func(t *testing.T) {
		h, c := reopen(t, true)
		h.call(1, "conv.end", map[string]any{"conv": "a"})
		h.settle(c)
		wantUltracode(t, h, false, true)
	})

	t.Run("核心重启后接管", func(t *testing.T) {
		h := newHarness(t)
		h.m.Adopt([]Hosted{{Key: "k", Session: "s1", Harness: "claude", Cwd: "/w", Busy: true, Ultracode: true}})
		waitAttachCount(t, h, 1)
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
		c := h.conv(1, "a")
		h.settle(c)
		wantUltracode(t, h, true, true)
		h.link(0).emit(host.Exit{Code: 0})
		h.settle(c)
		wantUltracode(t, h, false, true)
	})
}

func TestUltracodeKeptUntilSessionStarts(t *testing.T) {
	for _, on := range []bool{true, false} {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		c := h.conv(1, "a")
		h.call(1, "conv.prepare", map[string]any{"conv": "a"})
		h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": on})
		h.call(1, "conv.set_agent", map[string]any{"conv": "a", "value": "reviewer"})
		h.settle(c)
		wantUltracode(t, h, on, true)
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		if got := ultracodeRequests(h.link(1)); !slices.Equal(got, []bool{on}) {
			t.Fatalf("起会话的进程应照选的 %v 下发：%v", on, got)
		}
	}
}

func TestUltracodeReportKeepsPick(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	c := h.conv(1, "a")
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	answerSettings(h, c, h.link(0), `{"ultracode":false,"ultracodeAvailable":false}`)
	wantUltracode(t, h, false, false)
	h.call(1, "conv.set_agent", map[string]any{"conv": "a", "value": "reviewer"})
	h.settle(c)
	if !c.ultracode.on {
		t.Fatal("进程收掉后应显示用户选的")
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	if got := ultracodeRequests(h.link(1)); !slices.Equal(got, []bool{true}) {
		t.Fatalf("应照用户选的下发：%v", got)
	}
}

func TestUltracodeFailedPickForgotten(t *testing.T) {
	for name, tc := range map[string]struct{ picks, want []bool }{
		"只选过一次":  {[]bool{true}, nil},
		"失败前又选过": {[]bool{true, false}, []bool{false}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
			c := h.conv(1, "a")
			h.call(1, "conv.prepare", map[string]any{"conv": "a"})
			var first string
			for i, on := range tc.picks {
				h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": on})
				if i == 0 {
					_, first = lastRequest(t, h.link(0), "apply_flag_settings")
				}
			}
			h.respond(c, h.link(0), first, "", "策略不允许")
			h.link(0).emit(host.Exit{})
			h.settle(c)
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
			if got := ultracodeRequests(h.link(1)); !slices.Equal(got, tc.want) {
				t.Fatalf("再起的进程应下发 %v：%v", tc.want, got)
			}
		})
	}
}

func TestUltracodeChoiceRestoredBeforeReport(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c := h.conv(1, "a")
	for range 2 {
		_, _ = c.Call(func() (any, error) { off := false; c.restoreChoices(Choices{Ultracode: &off}); return nil, nil })
	}
	if got := ultracodeRequests(h.link(0)); !slices.Equal(got, []bool{false}) {
		t.Fatalf("记着的关应下发一次：%v", got)
	}
}

func TestUltracodeKeptWhenHeldElsewhere(t *testing.T) {
	h, c, l := startedChat(t, "一")
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return sessionproto.Handoff{Handed: true} }
	h.feed(c, l, resultOK)
	l.emit(host.Exit{})
	h.settle(c)
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.link(1).emit(host.Exit{Reason: host.ReasonHeldElsewhere})
	waitFor(t, "发现被占着后锁上", func() bool { return h.state(1, "blocked") == true })
	wantUltracode(t, h, true, true)
	h.call(1, "conv.handoff", map[string]any{"conv": "a"})
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	if got := ultracodeRequests(h.link(2)); !slices.Equal(got, []bool{true}) {
		t.Fatalf("接管后应照选的下发：%v", got)
	}
}

func TestUltracodeEndsWhenReleasedToTerminal(t *testing.T) {
	h, c, l := startedChat(t, "一")
	h.feed(c, l, resultOK)
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	l.emit(host.Exit{Reason: host.ReasonReleased})
	waitFor(t, "锁上", func() bool { return h.state(1, "blocked") == true })
	wantUltracode(t, h, false, true)
}

func TestUltracodeRecheckedWithoutProcess(t *testing.T) {
	h := newHarness(t)
	running := true
	h.m.deps.Host.Running = func(string) (host.Meta, bool) { return host.Meta{Ultracode: true}, running }
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	sweep := func() { h.m.sweep(); h.settle(c) }
	sweep()
	wantUltracode(t, h, true, true)
	running = false
	sweep()
	wantUltracode(t, h, false, true)
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	sweep()
	wantUltracode(t, h, true, true)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	running = true
	h.link(0).emit(host.Exit{Code: host.ExitDisconnected})
	h.settle(c)
	sweep()
	wantUltracode(t, h, true, true)
	running = false
	sweep()
	wantUltracode(t, h, false, true)
}

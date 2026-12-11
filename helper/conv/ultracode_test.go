package conv

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
)

// ultracodeRequests 是写进 l 的各次 apply_flag_settings 里 ultracode 的值（不带这一项的不算）。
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

// answerSettings 扮 Claude Code 应答最后一次 get_settings。
func answerSettings(h *harness, c *Conversation, l *fakeLink, applied string) {
	h.t.Helper()
	_, id := lastRequest(h.t, l, "get_settings")
	h.respond(c, l, id, `{"applied":`+applied+`}`, "")
}

// 起进程前选的照记着，起进程后紧跟 initialize 下发；闲置进程被收掉再起时照样下发；进程在时当场改。
func TestUltracodeChosenSurvivesProcessRestart(t *testing.T) {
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

	l.emit(host.Exit{Code: 0})
	h.settle(c)
	wantUltracode(t, h, true, true)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l2 := h.link(1)
	h.feed(c, l2, initLine("s1"))
	if got := ultracodeRequests(l2); !slices.Equal(got, []bool{true}) {
		t.Fatalf("再起的进程下发的 ultracode：%v", got)
	}

	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": false})
	h.settle(c)
	wantUltracode(t, h, false, true)
	if got := ultracodeRequests(l2); !slices.Equal(got, []bool{true, false}) {
		t.Fatalf("进程在时关掉应当场下发：%v", got)
	}
	if got := sentKinds(l2, "control_request/apply_flag_settings", "control_request/get_settings"); got[len(got)-1] != "control_request/get_settings" {
		t.Fatalf("改完要问实际生效的：%v", got)
	}
}

// 没选过时不下发，开着没有照 get_settings 报的（如 settings.json 里开着）。
func TestUltracodeNotChosenFollowsReported(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	if got := ultracodeRequests(l); len(got) != 0 {
		t.Fatalf("没选过不该下发：%v", got)
	}
	answerSettings(h, c, l, `{"ultracode":true,"ultracodeAvailable":true}`)
	wantUltracode(t, h, true, true)
}

// 这个进程用不了（关了 Workflow）时 apply 照样回 success，以 get_settings 报的为准；旧版本不报这一项也算用不了。
func TestUltracodeUnavailable(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	// 每次开关都另问一次设置，各答一种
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

// apply_flag_settings 答错时退回原来的并报错。
func TestUltracodeApplyFailureRollsBack(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	_, id := lastRequest(t, l, "apply_flag_settings")
	h.respond(c, l, id, "", "策略不允许")
	wantUltracode(t, h, false, true)
	if !hasNoticeContaining(h.texts(1), "开关 Ultracode 失败：策略不允许") {
		t.Fatalf("缺少开关 Ultracode 的报错：%v", h.texts(1))
	}
	// 退回到没选过：再起进程不下发
	l.emit(host.Exit{Code: 0})
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l2 := h.link(1)
	h.feed(c, l2, initLine("s1"))
	if got := ultracodeRequests(l2); len(got) != 0 {
		t.Fatalf("失败退回后不该再下发：%v", got)
	}
}

// 开关失败只退回选的和开没开，不把中间报来的「用不了」也退回去。
func TestUltracodeApplyFailureKeepsReportedAvailability(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	// 起进程时问的设置还没答，用户先开
	_, startID := lastRequest(t, l, "get_settings")
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	h.respond(c, l, startID, `{"applied":{"ultracode":false,"ultracodeAvailable":false}}`, "")
	_, applyID := lastRequest(t, l, "apply_flag_settings")
	h.respond(c, l, applyID, "", "策略不允许")
	wantUltracode(t, h, false, false)
}

// 输入框里发 /effort ultracode on：Claude Code 不另发事件，本地命令的 result 之后问一次设置。
func TestUltracodeSlashEffortRefreshesSettings(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/effort ultracode on"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	before := len(l.lines("control_request/get_settings"))
	h.feed(c, l, `{"type":"result","subtype":"success","is_error":false,"local_command":"effort","result":"Ultracode on (this session only): dynamic workflows on every task. Effort stays medium."}`)
	if got := len(l.lines("control_request/get_settings")); got != before+1 {
		t.Fatalf("/effort 之后应问一次设置：%d → %d", before, got)
	}
	answerSettings(h, c, l, `{"ultracode":true,"ultracodeAvailable":true}`)
	wantUltracode(t, h, true, true)

	// 命令开的当作这个对话选的：闲置进程收掉再起时照样下发
	l.emit(host.Exit{Code: 0})
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l2 := h.link(1)
	h.feed(c, l2, initLine("s1"))
	if got := ultracodeRequests(l2); !slices.Equal(got, []bool{true}) {
		t.Fatalf("/effort ultracode on 开的应在再起进程时下发：%v", got)
	}
}

// 只改思考强度的 /effort 没动 Ultracode，不当作选过：再起进程不下发。
func TestUltracodeSlashEffortLevelOnlyNotChosen(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/effort high"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	answerSettings(h, c, l, `{"effort":"medium","ultracode":false,"ultracodeAvailable":true}`)
	h.feed(c, l, `{"type":"result","subtype":"success","is_error":false,"local_command":"effort","result":"Set effort level to high"}`)
	answerSettings(h, c, l, `{"effort":"high","ultracode":false,"ultracodeAvailable":true}`)
	l.emit(host.Exit{Code: 0})
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l2 := h.link(1)
	h.feed(c, l2, initLine("s1"))
	if got := ultracodeRequests(l2); len(got) != 0 {
		t.Fatalf("只改思考强度不该记成选过 Ultracode：%v", got)
	}
}

// 进程报来的 apply_flag_settings（如远程控制改的）同步开关，并当作这个对话选的。
func TestUltracodeReportedFlagChange(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"), `{"type":"apply_flag_settings","settings":{"ultracode":true}}`, resultOK)
	wantUltracode(t, h, true, true)
	l.emit(host.Exit{Code: 0})
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l2 := h.link(1)
	h.feed(c, l2, initLine("s1"))
	if got := ultracodeRequests(l2); !slices.Equal(got, []bool{true}) {
		t.Fatalf("报来的开关应在再起进程时下发：%v", got)
	}
}

// 分支出的新对话沿用原对话选的。
func TestUltracodeCarriedIntoFork(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "好的")...)
	h.feed(c, l, resultOK)
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	b := h.forkFrom(h.item(1, "answer", "好的")["id"])
	if !b.ultracode.on || b.ultracode.chosen == nil || !*b.ultracode.chosen {
		t.Fatalf("分支没沿用 Ultracode：%+v", b.ultracode)
	}
}

// 不是 Claude Code 的对话没有 Ultracode：不推这一项，开关报错。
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

// 还没有会话号的新对话：客户端记着的 Ultracode 选择打开时补回来，起进程后下发；切到别的工具时清掉。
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

// 选过的记进托管目录的 meta.json（user_ultracode）：核心重启接管还在跑的进程时照它恢复，闲置进程收掉再起时照样下发。
func TestUltracodeChosenSurvivesAdopt(t *testing.T) {
	h := newHarness(t)
	var patches []host.MetaPatch
	h.m.deps.Host.UpdateMeta = func(_ string, p host.MetaPatch) error {
		patches = append(patches, p)
		return nil
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.ultracode", map[string]any{"conv": "a", "on": true})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"), resultOK)
	h.settle(c)
	synced := ""
	for _, p := range patches {
		if p.UserUltracode != nil {
			synced = *p.UserUltracode
		}
	}
	if synced != "on" {
		t.Fatalf("选过的应同步到托管元信息 user_ultracode=on：%+v", patches)
	}

	h2 := newHarness(t)
	h2.m.Adopt([]Hosted{{Key: "k", Session: "s2", Harness: "claude", Cwd: "/w", Busy: true, UserUltracode: "on"}})
	waitAttachCount(t, h2, 1)
	h2.call(1, "conv.open", map[string]any{"conv": "b", "session": "s2", "cwd": "/w"})
	c2 := h2.conv(1, "b")
	h2.settle(c2)
	l2 := h2.link(0)
	l2.emit(host.Exit{Code: 0})
	h2.settle(c2)
	h2.call(1, "conv.send", map[string]any{"conv": "b", "text": "二"})
	l3 := h2.link(1)
	h2.feed(c2, l3, initLine("s2"))
	if got := ultracodeRequests(l3); !slices.Equal(got, []bool{true}) {
		t.Fatalf("接管后再起的进程应照托管元信息下发 ultracode：%v", got)
	}
}

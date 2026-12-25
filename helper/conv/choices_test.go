package conv

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
)

func argAfter(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func TestOpenRestoresChoices(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w",
		"choices": map[string]any{"model": "sonnet", "effort": "low", "mode": "plan", "hint": "按剧本"}})
	c := h.conv(1, "a")
	h.settle(c)
	if h.state(1, "model") != "sonnet" || h.state(1, "effort") != "low" {
		t.Fatalf("模型 %v，思考强度 %v", h.state(1, "model"), h.state(1, "effort"))
	}
	if m := h.state(1, "mode").(map[string]any); m["user"] != "plan" {
		t.Fatalf("权限模式：%v", m)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	h.settle(c)
	args := h.starts[0].Args
	sysPrompt := argAfter(args, "--append-system-prompt")
	if argAfter(args, "--model") != "sonnet" || argAfter(args, "--effort") != "low" || argAfter(args, "--permission-mode") != "plan" ||
		!strings.Contains(sysPrompt, " 按剧本") || !strings.Contains(sysPrompt, nextsuggest.SystemPrompt()) {
		t.Fatalf("起进程的参数：%v", args)
	}
}

func TestOpenRestoresDefaultChoices(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "sonnet"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "low"})
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "plan"})
	key, _ := h.state(1, "key").(string)
	h.m.Gone(1)
	h.call(2, "conv.open", map[string]any{"conv": "b", "key": key, "cwd": "/w",
		"choices": map[string]any{"model": "", "effort": "", "mode": ""}})
	c := h.conv(2, "b")
	h.settle(c)
	if h.state(2, "model") != nil || h.state(2, "effort") != nil {
		t.Fatalf("模型 %v，思考强度 %v", h.state(2, "model"), h.state(2, "effort"))
	}
	if m := h.state(2, "mode").(map[string]any); m["user"] != "" {
		t.Fatalf("权限模式：%v", m)
	}
	h.call(2, "conv.send", map[string]any{"conv": "b", "text": "一"})
	h.settle(c)
	if args := h.starts[0].Args; slices.Contains(args, "--model") || slices.Contains(args, "--effort") {
		t.Fatalf("起进程的参数：%v", args)
	}
}

func TestReopenAppliesOnlyChangedChoices(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "choices": map[string]any{"model": "sonnet"}})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	key, _ := h.state(1, "key").(string)
	h.m.Gone(1)
	h.call(2, "conv.open", map[string]any{"conv": "b", "key": key, "cwd": "/w", "choices": map[string]any{"model": "sonnet"}})
	h.settle(c)
	if got := l.lines("control_request/set_model"); len(got) != 0 {
		t.Fatalf("选择没变还发了 set_model：%v", got)
	}
	h.m.Gone(2)
	h.call(3, "conv.open", map[string]any{"conv": "c", "key": key, "cwd": "/w", "choices": map[string]any{"model": "opus"}})
	h.settle(c)
	got := l.lines("control_request/set_model")
	if len(got) != 1 || got[0]["request"].(map[string]any)["model"] != "opus" || h.state(3, "model") != "opus" {
		t.Fatalf("set_model %v，模型 %v", got, h.state(3, "model"))
	}
}

func TestChoicesIgnoredWithSession(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w",
		"choices": map[string]any{"model": "sonnet", "effort": "low"}})
	h.settle(h.conv(1, "a"))
	if h.state(1, "model") != nil || h.state(1, "effort") != nil || h.state(1, "model_from_session") != true {
		t.Fatalf("模型 %v，思考强度 %v", h.state(1, "model"), h.state(1, "effort"))
	}
}

func TestModelChoiceRejectedDuringHandover(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.m.Release()
	b, _ := json.Marshal(map[string]any{"conv": "a", "value": "sonnet"})
	if _, err := h.m.Request(1, "conv.model", b); !errors.Is(err, errClosed) {
		t.Fatalf("交班后选模型：%v", err)
	}
}

func TestRestoreChoicesRejectsHarnessMismatchAndBusyTurn(t *testing.T) {
	// 1) 无效 harness 失败后不得把 model/effort 落到默认工具上
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{
		"conv": "bad", "cwd": "/w",
		"choices": map[string]any{"harness": "unknown", "model": "sonnet", "effort": "low"},
	})
	h.settle(h.conv(1, "bad"))
	if h.clientState(1, "bad")["model"] != nil || h.clientState(1, "bad")["effort"] != nil {
		t.Fatalf("无效 harness 不应继续应用 model/effort：%v", h.clientState(1, "bad"))
	}

	// 2) 已 prepare 的进程重连时若 choices.harness 不匹配，不得错工具应用
	h.call(1, "conv.open", map[string]any{"conv": "prep", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.prepare", map[string]any{"conv": "prep"})
	cPrep, lPrep := h.conv(1, "prep"), h.link(0)
	h.settle(cPrep)
	keyPrep, _ := h.clientState(1, "prep")["key"].(string)
	h.m.Gone(1)
	h.call(2, "conv.open", map[string]any{
		"conv": "prep2", "key": keyPrep, "cwd": "/w",
		"choices": map[string]any{"harness": "codex", "model": "gpt-5.4", "effort": "xhigh"},
	})
	h.settle(cPrep)
	if len(lPrep.lines("control_request/set_model")) != 0 || h.clientState(2, "prep2")["model"] != nil || h.clientState(2, "prep2")["effort"] != nil {
		t.Fatalf("prepared 进程跨工具 choices 不应生效：state=%v set_model=%v", h.clientState(2, "prep2"), lPrep.lines("control_request/set_model"))
	}

	// 3) 首轮已发送（尚未拿到 session）期间，重连 choices 不应覆盖正在跑的对话
	h.call(2, "conv.open", map[string]any{"conv": "busy", "cwd": "/w"})
	h.call(2, "conv.send", map[string]any{"conv": "busy", "text": "开始"})
	cBusy := h.conv(2, "busy")
	h.settle(cBusy)
	keyBusy, _ := h.clientState(2, "busy")["key"].(string)
	h.call(3, "conv.open", map[string]any{
		"conv": "busy2", "key": keyBusy, "cwd": "/w",
		"choices": map[string]any{"model": "opus", "effort": "low"},
	})
	h.settle(cBusy)
	if h.clientState(3, "busy2")["model"] != nil || h.clientState(3, "busy2")["effort"] != nil {
		t.Fatalf("首轮已发送后 choices 不应覆盖状态：%v", h.clientState(3, "busy2"))
	}
}

func TestChooseEffortIgnoredForUnadjustableModel(t *testing.T) {
	h := newHarness(t)
	h.m.deps.Harnesses = map[string]*Harness{
		"agy": {
			CachedModels: func() json.RawMessage {
				return json.RawMessage(`[
					{"value":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high"]},
					{"value":"fixed-model","displayName":"Fixed","supportsEffort":false}
				]`)
			},
		},
	}
	h.call(1, "conv.open", map[string]any{
		"conv": "orch", "cwd": "/w", "harness": "agy",
		"choices": map[string]any{"model": "gemini-pro-orchestrator-neon", "effort": "high"},
	})
	h.settle(h.conv(1, "orch"))
	if got := h.clientState(1, "orch")["effort"]; got != nil {
		t.Fatalf("Orchestrator 模型不应接受显式 effort，实际 %v", got)
	}
	h.call(1, "conv.open", map[string]any{"conv": "fixed", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.model", map[string]any{"conv": "fixed", "value": "fixed-model"})
	h.call(1, "conv.effort", map[string]any{"conv": "fixed", "value": "medium"})
	h.settle(h.conv(1, "fixed"))
	if got := h.clientState(1, "fixed")["effort"]; got != nil {
		t.Fatalf("supportsEffort=false 模型不应接受显式 effort，实际 %v", got)
	}
}

func TestPresetUsesChooseModelSemantics(t *testing.T) {
	h := newHarness(t)
	h.m.deps.Harnesses = map[string]*Harness{
		"agy": {
			CachedModels: func() json.RawMessage {
				return json.RawMessage(`[
					{"value":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},
					{"value":"claude-opus-5-5","displayName":"Claude Opus 5.5","supportsEffort":true,"supportedEffortLevels":["low","medium","high"]}
				]`)
			},
		},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-neon"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "xhigh"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s-preset"))
	h.feed(c, l, resultOK)
	h.settle(c)

	beforeUsage := len(l.lines("control_request/get_context_usage"))
	h.call(1, "conv.preset", map[string]any{"conv": "a", "model": "claude-opus-5-5", "hint": "新提示"})
	h.settle(c)

	if got := h.state(1, "model"); got != "claude-opus-5-5" {
		t.Fatalf("preset 切模型后 model=%v", got)
	}
	if got := h.state(1, "reported_model"); got != "" {
		t.Fatalf("preset 切模型后应清掉旧 reported_model，实际 %v", got)
	}
	if got := h.state(1, "effort"); got != nil {
		t.Fatalf("preset 切到不支持 xhigh 的模型后应清空 effort，实际 %v", got)
	}
	if afterUsage := len(l.lines("control_request/get_context_usage")); afterUsage <= beforeUsage {
		t.Fatalf("preset 切模型后应刷新上下文用量：before=%d after=%d", beforeUsage, afterUsage)
	}
}

func TestRestoreModelSkippedWhenUserAlreadyPickedModel(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{
		Model: "old-model",
		Events: []HistoryEvent{
			histUser("u1", "旧问题"),
			histAnswer("m1", "旧回答"),
		},
	}
	block := make(chan struct{})
	h.historyHold = block

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-race", "file": "/s.jsonl", "cwd": "/w"})
	// 历史尚未返回前，用户主动切模型（含切回 default）
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "new-model"})
	close(block)
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.settle(c)

	if got := h.state(1, "model"); got != "new-model" {
		t.Fatalf("用户已选模型应保持 new-model，实际 %v", got)
	}
	if got := h.state(1, "reported_model"); got != "" {
		t.Fatalf("历史回包晚到时不应覆写 reported_model 为 old-model，实际 %v", got)
	}
}

func TestRestoreChoicesAllowedOnUnstartedForkAndBlockedAfterSend(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s-parent"))
	h.feed(c, l, answerLines("a1", "答一")...)
	h.feed(c, l, resultOK)
	h.settle(c)

	b := h.forkFrom(h.item(1, "answer", "答一")["id"])
	h.settle(b)
	keyB, _ := h.clientState(1, "b")["key"].(string)
	h.m.Gone(1)

	// 未发首轮消息的分支（虽已有父条目和提示）重连必须允许恢复 choices。
	h.call(2, "conv.open", map[string]any{
		"conv": "b2", "key": keyB, "cwd": "/w",
		"choices": map[string]any{"model": "opus", "effort": "low", "mode": "plan"},
	})
	h.settle(b)
	if h.clientState(2, "b2")["model"] != "opus" || h.clientState(2, "b2")["effort"] != "low" {
		t.Fatalf("未发首轮分支重连应恢复 model/effort：%v", h.clientState(2, "b2"))
	}
	if mode, _ := h.clientState(2, "b2")["mode"].(map[string]any); mode["user"] != "plan" {
		t.Fatalf("未发首轮分支重连应恢复 mode：%v", mode)
	}

	// 一旦分支发出首轮消息，重连 choices 不得再覆盖。
	h.call(2, "conv.send", map[string]any{"conv": "b2", "text": "分支首问"})
	h.settle(b)
	h.call(3, "conv.open", map[string]any{
		"conv": "b3", "key": keyB, "cwd": "/w",
		"choices": map[string]any{"model": "sonnet", "effort": "high"},
	})
	h.settle(b)
	if h.clientState(3, "b3")["model"] != "opus" || h.clientState(3, "b3")["effort"] != "low" {
		t.Fatalf("分支发消息后 choices 不应覆盖状态：%v", h.clientState(3, "b3"))
	}
}

func TestSetConfigOptionStaleReplyAndResetEffortFlag(t *testing.T) {
	h := newHarness(t)
	h.m.deps.Harnesses = map[string]*Harness{
		"agy": {
			CachedModels: func() json.RawMessage {
				return json.RawMessage(`[
					{"value":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},
					{"value":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]}
				]`)
			},
		},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-neon"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "xhigh"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s-stale"))
	h.feed(c, l, resultOK)
	h.settle(c)

	// 1) 发出 set_config_option("model", orchestrator)，在回包前用户改选 gemini-4-neon，晚到回包不得覆写新选择或清空 effort。
	done1 := make(chan error, 1)
	go func() {
		_, err := h.m.Request(1, "conv.set_config_option", raw(map[string]any{
			"conv": "a", "config_id": "model", "value": "gemini-pro-orchestrator-neon",
		}))
		done1 <- err
	}()
	waitFor(t, "stale set_config_option", func() bool { return len(l.lines("control_request/set_config_option")) == 1 })
	_, reqID1 := lastRequest(t, l, "set_config_option")
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-neon"})
	h.respond(c, l, reqID1, `{"current_model":"gemini-pro-orchestrator-neon"}`, "")
	if err := <-done1; err != nil {
		t.Fatalf("set_config_option 1 err=%v", err)
	}
	h.settle(c)
	if h.state(1, "model") != "gemini-4-neon" || h.state(1, "effort") != "xhigh" {
		t.Fatalf("陈旧 set_config_option 回包不应覆写更新的 model/effort：model=%v effort=%v", h.state(1, "model"), h.state(1, "effort"))
	}

	// 2) 非陈旧 set_config_option 切到不可调模型时，清空 effort 后必须同步发 apply_flag_settings(effort_level:"") 解除进程 effortOverridden。
	beforeFlag := len(l.lines("control_request/apply_flag_settings"))
	done2 := make(chan error, 1)
	go func() {
		_, err := h.m.Request(1, "conv.set_config_option", raw(map[string]any{
			"conv": "a", "config_id": "model", "value": "gemini-pro-orchestrator-neon",
		}))
		done2 <- err
	}()
	waitFor(t, "fresh set_config_option", func() bool { return len(l.lines("control_request/set_config_option")) == 2 })
	_, reqID2 := lastRequest(t, l, "set_config_option")
	h.respond(c, l, reqID2, `{"current_model":"gemini-pro-orchestrator-neon"}`, "")
	if err := <-done2; err != nil {
		t.Fatalf("set_config_option 2 err=%v", err)
	}
	h.settle(c)
	flags := l.lines("control_request/apply_flag_settings")
	if len(flags) <= beforeFlag {
		t.Fatalf("set_config_option 清空不兼容 effort 后应下发 apply_flag_settings，before=%d after=%d", beforeFlag, len(flags))
	}
}

func TestChooseModelDropsInFlightThoughtLevelAndModeWithoutPayloadKeepsAllowAllLocked(t *testing.T) {
	h := newHarness(t)
	h.m.deps.Harnesses = map[string]*Harness{
		"agy": {
			AllowAllLocked: func() bool { return true },
			CachedModels: func() json.RawMessage {
				return json.RawMessage(`[
					{"value":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},
					{"value":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]}
				]`)
			},
		},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-neon"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "low"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLineFor(bridgeproto.HarnessAgy, "s-race"))
	// 报告锁定全部放行。
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.StatusUpdateBody{
		Status: bridgeproto.StatusIdle,
		Mode:   &bridgeproto.ModeState{Canonical: "default", Native: "default", AllowAllLocked: true},
	}))
	h.feed(c, l, resultOK)
	h.settle(c)
	if allowAll, _ := h.state(1, "allow_all").(map[string]any); allowAll["locked"] != true || allowAll["on"] != true {
		t.Fatalf("前置条件未锁定 allow_all：%v", allowAll)
	}

	// 1) 有已有 effort="low" 时发 thought_level="xhigh"，回包前 chooseModel 切到不可调模型 -> clearUnsupportedEfforts 递增 effortGen，丢弃晚到回包。
	done1 := make(chan error, 1)
	go func() {
		_, err := h.m.Request(1, "conv.set_config_option", raw(map[string]any{
			"conv": "a", "config_id": "thought_level", "value": "xhigh",
		}))
		done1 <- err
	}()
	waitFor(t, "thought_level 1", func() bool { return len(l.lines("control_request/set_config_option")) == 1 })
	_, reqID1 := lastRequest(t, l, "set_config_option")
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-pro-orchestrator-neon"})
	h.respond(c, l, reqID1, `{"current_model":"gemini-4-neon","current_effort":"xhigh"}`, "")
	if err := <-done1; err != nil {
		t.Fatalf("thought_level 1 err=%v", err)
	}
	h.settle(c)
	if got, _ := h.state(1, "effort").(string); got != "" {
		t.Fatalf("chooseModel 清空不兼容 effort 后，在途 thought_level 晚到回包不应复活 effort，实际 %q", got)
	}

	// 2) c.effort=="" 时发 thought_level="xhigh"，回包前切到不可调模型 -> 晚到回包不得污染 effort/reported_model，且补发清空 apply_flag_settings。
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-neon"})
	h.settle(c)
	beforeFlag := len(l.lines("control_request/apply_flag_settings"))
	done2 := make(chan error, 1)
	go func() {
		_, err := h.m.Request(1, "conv.set_config_option", raw(map[string]any{
			"conv": "a", "config_id": "thought_level", "value": "xhigh",
		}))
		done2 <- err
	}()
	waitFor(t, "thought_level 2", func() bool { return len(l.lines("control_request/set_config_option")) == 2 })
	_, reqID2 := lastRequest(t, l, "set_config_option")
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-pro-orchestrator-neon"})
	h.respond(c, l, reqID2, `{"current_model":"gemini-4-neon","current_effort":"xhigh"}`, "")
	if err := <-done2; err != nil {
		t.Fatalf("thought_level 2 err=%v", err)
	}
	h.settle(c)
	gotEffort, _ := h.state(1, "effort").(string)
	if gotEffort != "" || h.state(1, "reported_model") == "gemini-4-neon" {
		t.Fatalf("c.effort 为空时晚到 thought_level 回包污染了新模型状态：effort=%q reported=%v", gotEffort, h.state(1, "reported_model"))
	}
	if len(l.lines("control_request/apply_flag_settings")) <= beforeFlag {
		t.Fatalf("丢弃不兼容在途 thought_level 回包时应通知进程清 effortOverridden")
	}

	// 3) set_config_option("mode", "plan") 应答缺少 mode 对象时，不得覆盖已锁定的 allow_all。
	done3 := make(chan error, 1)
	go func() {
		_, err := h.m.Request(1, "conv.set_config_option", raw(map[string]any{
			"conv": "a", "config_id": "mode", "value": "plan",
		}))
		done3 <- err
	}()
	waitFor(t, "mode without payload", func() bool { return len(l.lines("control_request/set_config_option")) == 3 })
	_, reqID3 := lastRequest(t, l, "set_config_option")
	h.respond(c, l, reqID3, `{}`, "")
	if err := <-done3; err != nil {
		t.Fatalf("mode set_config_option err=%v", err)
	}
	h.settle(c)
	allowAll, _ := h.state(1, "allow_all").(map[string]any)
	if allowAll["locked"] != true || allowAll["on"] != true {
		t.Fatalf("缺少 mode 载荷的 set_config_option 不得覆写已锁定的 allow_all：%v", allowAll)
	}
}

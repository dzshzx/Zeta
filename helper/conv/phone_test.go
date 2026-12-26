package conv

import (
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestParseDeniedPhoneRules(t *testing.T) {
	all, tools := ParseDeniedPhoneRules(nil)
	if all || len(tools) != 0 {
		t.Fatalf("nil rules: all=%v tools=%v", all, tools)
	}
	all, tools = ParseDeniedPhoneRules(json.RawMessage("null"))
	if all || len(tools) != 0 {
		t.Fatalf("null rules: all=%v tools=%v", all, tools)
	}

	raw := json.RawMessage(`{"deny":["mcp__zeta-phone-use__create_scheduled_task","mcp__zeta_phone_use__delete_scheduled_task","mcp__phone__run_scheduled_task","mcp(zeta-phone-use/update_scheduled_task)","Bash(rm:*)"],"allow":["mcp__zeta-phone-use__report_scheduled_run"]}`)
	all, tools = ParseDeniedPhoneRules(raw)
	if all {
		t.Fatal("expected partial deny, not DeniedAll")
	}
	for _, want := range []string{"create_scheduled_task", "delete_scheduled_task", "run_scheduled_task", "update_scheduled_task"} {
		if !tools[want] {
			t.Errorf("missing denied tool %s: %v", want, tools)
		}
	}
	if tools["report_scheduled_run"] || tools["screen"] {
		t.Errorf("unexpected denied tools: %v", tools)
	}

	all, _ = ParseDeniedPhoneRules(json.RawMessage(`{"deny":["mcp(zeta-phone-use/*)"]}`))
	if !all {
		t.Fatal("expected wildcard deny to set DeniedAll")
	}
}

func TestConvSendTriggersPhoneSupplementAndLiveProgress(t *testing.T) {
	var supplements atomic.Int32
	var liveLog atomic.Value
	liveLog.Store("[第 1/10 轮] 观察屏幕\n")

	h := newHarness(t)
	h.m.deps.Coord.PhoneSupplement = func(ev PhoneHostEvent) bool {
		supplements.Add(1)
		return true
	}
	h.m.deps.Coord.PhoneTaskOutput = func(convKey string) (string, bool) {
		v, _ := liveLog.Load().(string)
		return v, true
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	// 1. 空闲发送不触发补充中止。
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "打开设置"})
	if supplements.Load() != 0 {
		t.Fatalf("idle send must not trigger PhoneSupplement, got %d", supplements.Load())
	}

	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
		MessageID: "m1",
		Blocks: []bridgeproto.ContentBlock{{
			Type:     "tool_use",
			ToolID:   "gui-1",
			ToolName: "mcp__zeta-phone-use__run_gui_task",
			Input:    json.RawMessage(`{"task":"打开 Wi-Fi"}`),
		}},
	}))

	// 2. 忙碌中普通补充一句（after_step / 默认）触发 PhoneSupplement。
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "顺便看一下蓝牙"})
	if supplements.Load() != 1 {
		t.Fatalf("busy supplement send should trigger PhoneSupplement once, got %d", supplements.Load())
	}

	// 3. 无人值守后台消息不触发 PhoneSupplement。
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "定时", "mode": "default", "allow_all": true})
	if supplements.Load() != 1 {
		t.Fatalf("unattended send must not trigger PhoneSupplement, got %d", supplements.Load())
	}

	// 4. 推送初始无 Hint 进度时也以键存在标记活跃托管，随后有 Hint 进度更新 Look.Hint + Look.LiveOutput。
	h.m.UpdatePhoneGUIProgress(PhoneGUIProgress{
		ConvKey: c.ID,
		Output:  "[第 1/10 轮] 观察屏幕\n",
	})
	h.settle(c)

	stepState := func() (hint string, live bool) {
		_, _ = c.Call(func() (any, error) {
			if s, ok := findWorkToolStep(c.r.Items, "", "gui-1"); ok {
				hint = s.Look.Hint
				live = s.Look.LiveOutput
			}
			return nil, nil
		})
		return hint, live
	}
	hint, live := stepState()
	if hint != "" || !live {
		t.Fatalf("expected empty hint & live=true on initial progress, got hint=%q live=%v", hint, live)
	}
	var tracked bool
	_, _ = c.Call(func() (any, error) {
		_, tracked = c.phoneGUIHints["gui-1"]
		return nil, nil
	})
	if !tracked {
		t.Fatal("expected phoneGUIHints key present even when initial Hint is empty")
	}

	h.m.UpdatePhoneGUIProgress(PhoneGUIProgress{
		ConvKey: c.ID,
		Hint:    "第 2/10 轮 · 点按",
		Output:  "[第 1/10 轮] 观察屏幕\n[第 2/10 轮] 点按\n",
	})
	h.settle(c)

	hint, live = stepState()
	if hint != "第 2/10 轮 · 点按" || !live {
		t.Fatalf("expected hint & live=true, got hint=%q live=%v", hint, live)
	}

	// syncLiveOutputSteps 不得清掉活跃 run_gui_task 的 LiveOutput 与 Hint。
	_, _ = c.Call(func() (any, error) {
		c.syncLiveOutputSteps()
		return nil, nil
	})
	hint, live = stepState()
	if hint != "第 2/10 轮 · 点按" || !live {
		t.Fatalf("syncLiveOutputSteps clobbered phone GUI state: hint=%q live=%v", hint, live)
	}

	// conv.task_output watch 直接读托管输出，不发 CLI get_task_output。
	h.call(1, "conv.task_output", map[string]any{"conv": "a", "task": "gui-1", "watch": true})
	h.settle(c)
	if n := len(l.lines("control_request/get_task_output")); n != 0 {
		t.Fatalf("run_gui_task must not send get_task_output to CLI, got %d", n)
	}
	if outs := h.taskOutputs(1, "gui-1"); len(outs) == 0 || outs[len(outs)-1] != "[第 1/10 轮] 观察屏幕\n" {
		t.Fatalf("unexpected initial task_output: %q", outs)
	}

	// 推进进度并结束。
	h.m.UpdatePhoneGUIProgress(PhoneGUIProgress{
		ConvKey: c.ID,
		Output:  "[第 1/10 轮] 观察屏幕\n[第 2/10 轮] 点按\n[结束] 已完成\n",
		Done:    true,
	})
	h.settle(c)
	hint, live = stepState()
	if live || hint != "" {
		t.Fatalf("expected live=false and empty hint on Done, got hint=%q live=%v", hint, live)
	}
	if outs := h.taskOutputs(1, "gui-1"); len(outs) < 2 || outs[len(outs)-1] != "[第 1/10 轮] 观察屏幕\n[第 2/10 轮] 点按\n[结束] 已完成\n" {
		t.Fatalf("unexpected final task_output: %q", outs)
	}
}

func TestConvSendSupplementOnlyOnImmediateAfterStep(t *testing.T) {
	t.Run("after_turn_does_not_supplement", func(t *testing.T) {
		var supplements atomic.Int32
		h := newHarness(t)
		h.m.deps.Coord.PhoneSupplement = func(ev PhoneHostEvent) bool {
			supplements.Add(1)
			return true
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "任务"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"))

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "本轮后再做", "busy_mode": sessionproto.BusySendAfterTurn})
		if supplements.Load() != 0 {
			t.Fatalf("BusySendAfterTurn must not trigger PhoneSupplement, got %d", supplements.Load())
		}
	})

	t.Run("held_after_step_does_not_supplement", func(t *testing.T) {
		var supplements atomic.Int32
		h := newHarness(t)
		h.m.deps.Coord.PhoneSupplement = func(ev PhoneHostEvent) bool {
			supplements.Add(1)
			return true
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "任务"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"))

		// 先发一条 after_turn 制造队列中的 held 项，再发 after_step 也会被暂扣。
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "排队1", "busy_mode": sessionproto.BusySendAfterTurn})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "被暂扣的补充", "busy_mode": sessionproto.BusySendAfterStep})
		if supplements.Load() != 0 {
			t.Fatalf("after_step held behind queued item must not trigger PhoneSupplement, got %d", supplements.Load())
		}

		// interruptRequested 期间发送 after_step 同样被暂扣。
		_, _ = c.Call(func() (any, error) {
			c.queued = nil
			c.interruptRequested = true
			return nil, nil
		})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "中断中补充", "busy_mode": sessionproto.BusySendAfterStep})
		if supplements.Load() != 0 {
			t.Fatalf("after_step held during interruptRequested must not trigger PhoneSupplement, got %d", supplements.Load())
		}
	})

	t.Run("immediate_after_step_supplements_after_delivery", func(t *testing.T) {
		var onSup func(PhoneHostEvent) bool
		h := newHarness(t)
		h.m.deps.Coord.PhoneSupplement = func(ev PhoneHostEvent) bool {
			if onSup != nil {
				return onSup(ev)
			}
			return false
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "任务"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"))

		deliveredBeforeSupplement := false
		var supplements atomic.Int32
		onSup = func(ev PhoneHostEvent) bool {
			supplements.Add(1)
			// 此时补充消息必须已经写入子进程 stdin。
			deliveredBeforeSupplement = len(l.lines("user")) == 2
			return true
		}

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "立刻补充", "busy_mode": sessionproto.BusySendAfterStep})
		if supplements.Load() != 1 {
			t.Fatalf("expected PhoneSupplement once, got %d", supplements.Load())
		}
		if !deliveredBeforeSupplement {
			t.Fatal("PhoneSupplement must be called after deliver writes the message to the subprocess")
		}
	})
}

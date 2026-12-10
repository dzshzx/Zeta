package conv

import (
	"slices"
	"testing"
)

// TestBusySendThreeEnginesThreeModesMatrix 覆盖三引擎（Claude / Codex / Antigravity）×
// 三模式（after_step / interrupt / after_turn）以及停止按钮、多条排队、/clear、!shell、冷启动初始化前发消息的确定性状态机验证（零 time.Sleep）。
func TestBusySendThreeEnginesThreeModesMatrix(t *testing.T) {
	type engineSpec struct {
		name         string
		harness      string
		capabilities []string
		canCancel    bool
	}
	engines := []engineSpec{
		{name: "claude", harness: "", capabilities: nil, canCancel: true},
		{name: "codex", harness: "codex", capabilities: []string{"step_inject_non_cancellable_v1"}, canCancel: false},
		{name: "agy", harness: "agy", capabilities: []string{"step_inject_non_cancellable_v1"}, canCancel: false},
	}

	openBusy := func(t *testing.T, eng engineSpec) (*harness, *Conversation, *fakeLink) {
		t.Helper()
		var h *harness
		if eng.harness == "agy" {
			h = newAgyHarness(t, nil)
		} else {
			h = newHarness(t)
		}
		openParams := map[string]any{"conv": "a", "cwd": "/w"}
		if eng.harness != "" {
			openParams["harness"] = eng.harness
		}
		h.call(1, "conv.open", openParams)
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "步骤一任务"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1", eng.capabilities...))
		return h, c, l
	}

	for _, eng := range engines {
		t.Run(eng.name+"/after_step_default_and_upgrade_interrupt", func(t *testing.T) {
			h, c, l := openBusy(t, eng)

			// 默认档（省略 busy_mode）：写入进程 stdin，按引擎能力标记 can_cancel
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "改方向"})
			queued := h.state(1, "queued").([]any)
			if len(queued) != 1 {
				t.Fatalf("queued=%v", queued)
			}
			q0 := queued[0].(map[string]any)
			if q0["wait_mode"] != "after_step" || q0["can_cancel"] != eng.canCancel {
				t.Fatalf("after_step 元数据不对：got=%v wantCanCancel=%v", q0, eng.canCancel)
			}
			users := l.lines("user")
			if len(users) != 2 {
				t.Fatalf("after_step 应立即写入进程 stdin，实际 %d", len(users))
			}
			wireID := users[1]["uuid"].(string)

			// 模拟第 1 步刚完成时底层消费该消息（command_lifecycle: started），不应等到整轮 result
			h.feed(c, l, lifecycle(wireID, "started"))
			if q := h.state(1, "queued").([]any); len(q) != 0 {
				t.Fatalf("单步消费后应脱离排队条：%v", q)
			}
			if !slices.Contains(h.texts(1), "user:改方向") {
				t.Fatalf("单步消费后消息应入流：%v", h.texts(1))
			}

			// 再发一条 after_step，随后点闪电图标升级为立即打断并重发
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "马上切换"})
			users2 := l.lines("user")
			wireID2 := users2[len(users2)-1]["uuid"].(string)
			if !eng.canCancel {
				// 不可撤回态拒绝单条撤回
				q1 := h.state(1, "queued").([]any)[0].(map[string]any)
				h.call(1, "conv.cancel", map[string]any{"conv": "a", "uuid": q1["uuid"], "recall": true})
				if len(l.lines("control_request/cancel_async_message")) != 0 {
					t.Fatal("不可撤回项不应发 cancel_async_message")
				}
			}
			h.call(1, "conv.steer", map[string]any{"conv": "a"})
			reqs := l.lines("control_request/interrupt")
			if len(reqs) != 1 || reqs[0]["request"].(map[string]any)["cancel_queued"] != true || reqs[0]["request"].(map[string]any)["send_now"] != nil {
				t.Fatalf("闪电升级应统一发 cancel_queued=true 且无 send_now：%v", reqs)
			}
			h.feed(c, l, lifecycle(wireID2, "cancelled"), resultOK)
			if !slices.Contains(h.texts(1), "notice:已打断，先处理插话") || !slices.Contains(h.texts(1), "user:马上切换") {
				t.Fatalf("闪电升级后未打断重发：%v", h.texts(1))
			}
		})

		t.Run(eng.name+"/interrupt_mode_vs_stop_button", func(t *testing.T) {
			h, c, l := openBusy(t, eng)

			// interrupt 模式发消息：自动打断并开启新一轮，不退回输入框
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "立刻改做B", "busy_mode": "interrupt"})
			if len(l.lines("user")) != 1 {
				t.Fatal("interrupt 模式在旧轮结束前不应提前写入 stdin")
			}
			h.feed(c, l, resultOK)
			if !slices.Contains(h.texts(1), "user:立刻改做B") {
				t.Fatalf("interrupt 模式旧轮结束后应自动发出：%v", h.texts(1))
			}
			if h.state(1, "recalled") != nil {
				t.Fatalf("interrupt 模式不应把消息退回输入框：%v", h.state(1, "recalled"))
			}

			// 对比手动点「停止」按钮：未消费排队消息必须退回输入框
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "待退回消息", "busy_mode": "after_step"})
			h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
			h.feed(c, l, resultOK)
			if h.state(1, "busy") != false {
				t.Fatal("停止后应回到空闲")
			}
			recalled := h.call(1, "conv.take_recalled", map[string]any{"conv": "a"}).(*messageView)
			if recalled == nil || recalled.Text != "待退回消息" {
				t.Fatalf("停止按钮应将未消费排队消息退回输入框，实际 %v", recalled)
			}
		})

		t.Run(eng.name+"/after_turn_holds_until_result_and_supports_recall", func(t *testing.T) {
			h, c, l := openBusy(t, eng)

			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一条整轮后", "busy_mode": "after_turn"})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二条整轮后", "busy_mode": "after_turn"})
			if len(l.lines("user")) != 1 {
				t.Fatalf("after_turn 在 result 前绝不应写入进程 stdin，实际 %d", len(l.lines("user")))
			}
			queued := h.state(1, "queued").([]any)
			if len(queued) != 2 {
				t.Fatalf("应有 2 条排队，实际 %v", queued)
			}
			for _, item := range queued {
				m := item.(map[string]any)
				if m["wait_mode"] != "after_turn" || m["can_cancel"] != true {
					t.Fatalf("三家引擎 after_turn 均应 100%% 可撤回：%v", m)
				}
			}
			// 删除第一条、保留第二条
			h.call(1, "conv.cancel", map[string]any{"conv": "a", "uuid": queued[0].(map[string]any)["uuid"], "recall": false})
			if len(h.state(1, "queued").([]any)) != 1 {
				t.Fatalf("删除第一条后应剩 1 条：%v", h.state(1, "queued"))
			}
			// 整轮 result 到达后，第二条自动开启新一轮
			h.feed(c, l, resultOK)
			if len(l.lines("user")) != 2 {
				t.Fatalf("result 后应仅发出剩余第二条，实际 user 数=%d", len(l.lines("user")))
			}
			if !slices.Contains(h.texts(1), "user:第二条整轮后") {
				t.Fatalf("第二条未入流：%v", h.texts(1))
			}
		})
	}

	t.Run("clear_discards_held_after_turn_and_delivers_clear", func(t *testing.T) {
		h, _, l := openBusy(t, engines[0])
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "暂扣消息", "busy_mode": "after_turn"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/clear", "busy_mode": "after_turn"})
		queued := h.state(1, "queued").([]any)
		if len(queued) != 1 || queued[0].(map[string]any)["text"] != "/clear" {
			t.Fatalf("/clear 应清理暂扣消息并立即投递自身：%v", queued)
		}
		if len(l.lines("user")) != 2 {
			t.Fatalf("/clear 应立即写入进程 stdin，实际 %d", len(l.lines("user")))
		}
	})

	t.Run("cold_start_before_init_syncs_can_cancel_on_init", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "冷启动第一条"})
		c, l := h.conv(1, "a"), h.link(0)
		// initialize 未返回前就发第二条 after_step，应立即按 codex 默认标 can_cancel=false
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "冷启动排队"})
		q := h.state(1, "queued").([]any)[0].(map[string]any)
		if q["can_cancel"] != false {
			t.Fatalf("codex 冷启动初始化前默认应标 can_cancel=false：%v", q)
		}
		h.feed(c, l, initLine("s1", "step_inject_non_cancellable_v1"))
		qAfter := h.state(1, "queued").([]any)[0].(map[string]any)
		if qAfter["can_cancel"] != false {
			t.Fatalf("init 后仍应保持 can_cancel=false：%v", qAfter)
		}
	})

	t.Run("followup_during_inflight_steer_preserves_interrupt_flag", func(t *testing.T) {
		h, c, l := openBusy(t, engines[0])
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "先打断", "busy_mode": "interrupt"})
		// 旧轮 result 未返回前再追加一条消息，不得抹掉 interruptRequested
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "再补一句", "busy_mode": "after_turn"})
		h.feed(c, l, resultOK)
		if !slices.Contains(h.texts(1), "notice:已打断，先处理插话") {
			t.Fatalf("旧轮结束应保留打断提示：%v", h.texts(1))
		}
		if !slices.Contains(h.texts(1), "user:先打断") {
			t.Fatalf("应启动第一条插话：%v", h.texts(1))
		}
	})

	t.Run("inflight_started_for_rotated_wire_uuid_dedups_and_keeps_steering_for_tail", func(t *testing.T) {
		h, c, l := openBusy(t, engines[0])
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "单步一", "busy_mode": "after_step"})
		oldWire := l.lines("user")[1]["uuid"].(string)
		// 触发 steer（轮换 wireUUID）并追加第二条 interrupt 消息
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "打断二", "busy_mode": "interrupt"})
		// 模拟旧 wireUUID 的 started 恰好在途到达：单步一应正常入流且不再重复重发；打断二仍保留为待启动新轮
		h.feed(c, l, lifecycle(oldWire, "started"), resultOK)
		got := h.texts(1)
		if count := countText(got, "user:单步一"); count != 1 {
			t.Fatalf("单步一不应重复发送，实际出现 %d 次：%v", count, got)
		}
		if !slices.Contains(got, "user:打断二") {
			t.Fatalf("打断二应在旧轮结束后自动发出，而非被退回：%v", got)
		}
	})

	t.Run("shell_finish_clears_steering_state_before_next_turn", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "!sleep 5"})
		c, l := h.conv(1, "a"), h.link(0)
		h.settle(c)
		cmdID := l.lines("bash_command")[0]["uuid"].(string)
		h.feed(c, l, lifecycle(cmdID, "started"))

		// ! 命令运行期间发 interrupt 模式消息
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "命令后问一句", "busy_mode": "interrupt"})
		h.feed(c, l, lifecycle(cmdID, "completed"))
		// 下一轮正常收尾不应残留 steering=true 或误插 noticeSteered
		if h.state(1, "steering") != false {
			t.Fatal("finishShell 启动新轮前应清零 steering")
		}
		h.feed(c, l, initLine("s1"), resultOK)
		if ts := h.client(1).turns; ts[len(ts)-1]["outcome"] != "done" {
			t.Fatalf("新轮正常结束应为 done，实际 %v", ts[len(ts)-1])
		}
	})

	t.Run("stop_recalls_mixed_delivered_and_held_queue_in_fifo_order", func(t *testing.T) {
		h, c, l := openBusy(t, engines[1]) // codex: delivered after_step 不可单条撤回
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一条", "busy_mode": "after_step"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二条", "busy_mode": "after_turn"})
		h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
		h.feed(c, l, resultOK)
		recalled := h.call(1, "conv.take_recalled", map[string]any{"conv": "a"}).(*messageView)
		if recalled == nil || recalled.Text != "第一条\n第二条" {
			t.Fatalf("停止退回顺序应保持 FIFO（第一条\\n第二条），实际 %v", recalled)
		}
	})
}

func countText(list []string, target string) int {
	n := 0
	for _, s := range list {
		if s == target {
			n++
		}
	}
	return n
}

package conv

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func newSuggestHarness(t *testing.T, enabled *bool) *harness {
	t.Helper()
	h := newHarness(t)
	h.m.deps.Settings = func() sessionproto.CoreSettings {
		cs := sessionproto.DefaultCoreSettings(sessionproto.HarnessAgy)
		if enabled != nil {
			cs.NextSuggestion = *enabled
		}
		return cs
	}
	return h
}

func TestNextSuggestionPromptInjectionBothEngines(t *testing.T) {
	for _, tool := range []string{sessionproto.HarnessAgy, sessionproto.HarnessCodex} {
		t.Run(tool+"_enabled_even_in_plan", func(t *testing.T) {
			on := true
			h := newSuggestHarness(t, &on)
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": tool})
			h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "plan"})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "帮我规划一下"})
			h.settle(h.conv(1, "a"))
			sp := argAfter(h.starts[0].Args, "--append-system-prompt")
			hasPrompt := strings.Contains(sp, nextsuggest.SystemPrompt())
			if tool == sessionproto.HarnessAgy && !hasPrompt {
				t.Fatalf("%s 开会话未注入下一句建议提示词：%q", tool, sp)
			}
			if tool == sessionproto.HarnessCodex && hasPrompt {
				t.Fatalf("%s 不应注入下一句建议提示词：%q", tool, sp)
			}
		})

		t.Run(tool+"_disabled_skips_prompt", func(t *testing.T) {
			off := false
			h := newSuggestHarness(t, &off)
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": tool})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "你好"})
			h.settle(h.conv(1, "a"))
			sp := argAfter(h.starts[0].Args, "--append-system-prompt")
			if strings.Contains(sp, nextsuggest.SystemPrompt()) {
				t.Fatalf("%s 关闭开关时不应注入提示词：%q", tool, sp)
			}
		})

		t.Run(tool+"_delegated_child_skips_prompt_and_suggestion", func(t *testing.T) {
			on := true
			h := newSuggestHarness(t, &on)
			child := New("child", Spec{
				Cwd:                    "/w",
				Harness:                tool,
				delegatedTaskID:        "task-1",
				delegatedParentSession: "parent-s1",
				mgr:                    h.m,
			}, h.m.deps, h.m.send)
			defer child.close()
			if err := child.Hold(1, "child", Options{}); err != nil {
				t.Fatal(err)
			}
			_, _ = child.Call(func() (any, error) {
				return child.startSend(1, Message{Text: "只读调研"})
			})
			h.settle(child)
			sp := argAfter(h.starts[0].Args, "--append-system-prompt")
			if strings.Contains(sp, nextsuggest.SystemPrompt()) {
				t.Fatalf("%s 委派子会话不应注入提示词：%q", tool, sp)
			}
			l := h.link(0)
			h.feed(child, l,
				initLineFor(tool, "child-s1"),
				busOut(tool, bridgeproto.AssistantMessageBody{
					MessageID: "cm1",
					Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "结论如下\n<!--zeta-next: 不该产出-->"}},
				}),
				resultOKFor(tool),
			)
			if got := h.state(1, "next_suggestion"); got != "" {
				t.Fatalf("%s 委派子会话不应下发建议，实得 %q", tool, got)
			}
		})
	}
}

func TestNextSuggestionDualChannelStrippingAndAppendPreservation(t *testing.T) {
	for _, tool := range []string{sessionproto.HarnessAgy, sessionproto.HarnessCodex} {
		t.Run(tool, func(t *testing.T) {
			on := true
			h := newSuggestHarness(t, &on)
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": tool})
			c := h.conv(1, "a")

			// 验证初始 conv.state 无条件输出 "next_suggestion": ""
			h.mu.Lock()
			rawInit, hasKey := h.client(1).state["next_suggestion"]
			h.mu.Unlock()
			if !hasKey || rawInit != "" {
				t.Fatalf("初始 conv.state 应无条件输出 next_suggestion=\"\"，实得 has=%v val=%#v", hasKey, rawInit)
			}

			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "修好这个 bug"})
			l := h.link(0)
			h.feed(c, l, initLineFor(tool, "s1"))

			// 跨多 chunk 流式输出，并在注释前缀中间切分
			chunks := []string{"已修复", "核心问题。", "\n<!", "--zeta-next: ", "运行完整单测", "-->"}
			h.feed(c, l, busOut(tool, bridgeproto.MessageStartBody{MessageID: "m1"}))
			beforeDelta := h.msgCount(1)
			for _, ch := range chunks {
				h.feed(c, l, busOut(tool, bridgeproto.ContentDeltaBody{
					MessageID:  "m1",
					BlockIndex: 0,
					BlockKind:  "text",
					Delta:      ch,
				}))
			}
			// 验证流式过程中至少有单调 append 增量且未泄漏注释
			sawAppend := false
			for _, m := range h.msgsSince(1, beforeDelta) {
				if m["type"] == "conv.items" && m["append"] != nil {
					sawAppend = true
				}
			}
			if !sawAppend {
				t.Fatalf("%s 流式增量应保持 tryItemAppend 单调追加", tool)
			}

			// ContentBlockStopBody + AssistantMessageBody 双通道定稿
			h.feed(c, l,
				busOut(tool, bridgeproto.ContentBlockStopBody{MessageID: "m1", BlockIndex: 0}),
				busOut(tool, bridgeproto.AssistantMessageBody{
					MessageID: "m1",
					Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "已修复核心问题。\n<!--zeta-next: 运行完整单测-->"}},
				}),
				resultOKFor(tool),
			)

			if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:修好这个 bug", "answer:已修复核心问题。"}) {
				t.Fatalf("%s 展示条目含残留标记：%v", tool, got)
			}
			if tool == sessionproto.HarnessCodex {
				if got := h.state(1, "next_suggestion"); got != "" {
					t.Fatalf("codex 不应从内联注释设置 next_suggestion，实得 %q", got)
				}
				_, reqID := lastRequest(t, l, "generate_next_suggestion")
				h.respond(c, l, reqID, `{"suggestion":"运行完整单测"}`, "")
			}
			if got := h.state(1, "next_suggestion"); got != "运行完整单测" {
				t.Fatalf("%s next_suggestion = %q，期望 %q", tool, got, "运行完整单测")
			}
			turns := h.client(1).turns
			if len(turns) == 0 || turns[len(turns)-1]["preview"] != "已修复核心问题。" {
				t.Fatalf("%s turn preview 泄漏或缺失：%v", tool, turns)
			}

			// 再次发新消息时，delta 必须显式下发 "next_suggestion": ""
			beforeSend := h.msgCount(1)
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "运行完整单测"})
			h.settle(c)
			clearedInDelta := false
			for _, m := range h.msgsSince(1, beforeSend) {
				if m["type"] == "conv.state" {
					if v, ok := m["next_suggestion"]; ok && v == "" {
						clearedInDelta = true
					}
				}
			}
			if !clearedInDelta || h.state(1, "next_suggestion") != "" {
				t.Fatalf("%s 发新消息未显式清空 next_suggestion：clearedInDelta=%v state=%q", tool, clearedInDelta, h.state(1, "next_suggestion"))
			}
		})
	}
}

func TestNextSuggestionMultiBlockLastNonEmptyWinsAndSubagentIsolated(t *testing.T) {
	on := true
	h := newSuggestHarness(t, &on)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessAgy})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "排查一下"})
	c, l := h.conv(1, "a"), h.link(0)

	// 1) 首块有建议，工具调用后第二块无建议 -> 最后一块非空文本覆盖清空，不复用首块旧建议
	h.feed(c, l,
		initLine("s1"),
		busOut("agy", bridgeproto.MessageStartBody{MessageID: "m1"}),
		busOut("agy", bridgeproto.ContentDeltaBody{MessageID: "m1", BlockIndex: 0, BlockKind: "text", Delta: "先看文件\n<!--zeta-next: 旧块建议-->"}),
		busOut("agy", bridgeproto.ContentBlockStopBody{MessageID: "m1", BlockIndex: 0}),
		busOut("agy", bridgeproto.ToolCallBody{ToolCallID: "t1", Name: "read_file"}),
		busOut("agy", bridgeproto.ToolResultBody{ToolCallID: "t1", Name: "read_file", Text: "ok"}),
		// 子代理帧即使带标记也不得污染主会话
		busOutHdr(bridgeproto.Header{Harness: "agy", ParentAgentID: "sub-1"}, bridgeproto.AssistantMessageBody{
			MessageID: "sm1",
			Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "子代理回复\n<!--zeta-next: 子代理建议-->"}},
		}),
		busOut("agy", bridgeproto.MessageStartBody{MessageID: "m2"}),
		busOut("agy", bridgeproto.ContentDeltaBody{MessageID: "m2", BlockIndex: 0, BlockKind: "text", Delta: "已经看完了，暂无后续。"}),
		busOut("agy", bridgeproto.ContentBlockStopBody{MessageID: "m2", BlockIndex: 0}),
		resultOK,
	)
	if got := h.state(1, "next_suggestion"); got != "" {
		t.Fatalf("最后非空文本块无建议时不应复用前块或子代理建议：%q", got)
	}

	// 2) 首块有建议，随后出现空白文本块 -> 不应被空白块冲掉
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h.feed(c, l,
		busOut("agy", bridgeproto.MessageStartBody{MessageID: "m3"}),
		busOut("agy", bridgeproto.ContentDeltaBody{MessageID: "m3", BlockIndex: 0, BlockKind: "text", Delta: "改好了\n<!--zeta-next: 跑回归测试-->"}),
		busOut("agy", bridgeproto.ContentBlockStopBody{MessageID: "m3", BlockIndex: 0}),
		busOut("agy", bridgeproto.ContentDeltaBody{MessageID: "m3", BlockIndex: 1, BlockKind: "text", Delta: "   \n"}),
		busOut("agy", bridgeproto.ContentBlockStopBody{MessageID: "m3", BlockIndex: 1}),
		resultOK,
	)
	if got := h.state(1, "next_suggestion"); got != "跑回归测试" {
		t.Fatalf("空白文本块不应冲掉最后非空块的建议：%q", got)
	}
}

func TestNextSuggestionEndTurnFlushesBeforeRequestTitleAndSilentAnswer(t *testing.T) {
	on := true
	h := newSuggestHarness(t, &on)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex, "options": map[string]any{"silent": true}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "请帮我写一个稳定的归并排序实现"})
	c, l := h.conv(1, "a"), h.link(0)

	// 仅流式吐出（故意不发 ContentBlockStopBody 与 AssistantMessageBody），且结尾含未闭合 "<!--" 与真实正文
	for _, line := range []string{
		initLineFor(sessionproto.HarnessCodex, "s1"),
		busOut(sessionproto.HarnessCodex, bridgeproto.MessageStartBody{MessageID: "m1"}),
		busOut(sessionproto.HarnessCodex, bridgeproto.ContentDeltaBody{
			MessageID:  "m1",
			BlockIndex: 0,
			BlockKind:  "text",
			Delta:      "归并排序已写好，时间复杂度 O(n log n) <!--",
		}),
		resultOKFor(sessionproto.HarnessCodex),
	} {
		l.emit(host.Line{Data: []byte(line)})
	}
	_, _ = c.Call(func() (any, error) { return nil, nil })

	req, _ := lastRequest(t, l, "generate_session_title")
	desc, _ := req["description"].(string)
	if !strings.Contains(desc, "O(n log n) <!--") {
		t.Fatalf("endTurn 应在 requestTitle 前刷出暂扣前缀，实得 description=%q", desc)
	}
	turns := h.client(1).turns
	if len(turns) == 0 || turns[len(turns)-1]["answer"] != "归并排序已写好，时间复杂度 O(n log n) <!--" {
		t.Fatalf("静默朗读 answer 应读到完整刷出正文：%v", turns)
	}

	// 第二轮带合法建议注释，不发 ContentBlockStopBody 直接 resultOK -> 必须干净剥离且不泄漏到 preview/answer
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "补充边界测试"})
	for _, line := range []string{
		busOut(sessionproto.HarnessCodex, bridgeproto.MessageStartBody{MessageID: "m2"}),
		busOut(sessionproto.HarnessCodex, bridgeproto.ContentDeltaBody{
			MessageID:  "m2",
			BlockIndex: 0,
			BlockKind:  "text",
			Delta:      "已补充空数组与逆序测试。\n<!--zeta-next: 运行基准测试-->",
		}),
		resultOKFor(sessionproto.HarnessCodex),
	} {
		l.emit(host.Line{Data: []byte(line)})
	}
	_, _ = c.Call(func() (any, error) { return nil, nil })
	lastTurn := h.client(1).turns[len(h.client(1).turns)-1]
	if lastTurn["preview"] != "已补充空数组与逆序测试。" || lastTurn["answer"] != "已补充空数组与逆序测试。" {
		t.Fatalf("preview/answer 不应含隐藏注释：%v", lastTurn)
	}
	if got := h.state(1, "next_suggestion"); got != "" {
		t.Fatalf("codex 不应从内联注释设置 next_suggestion，实得 %q", got)
	}
	_, sugReqID := lastRequest(t, l, "generate_next_suggestion")
	l.emit(host.Line{Data: []byte(busOut(sessionproto.HarnessCodex, bridgeproto.ControlResponseBody{
		RequestID: sugReqID,
		OK:        true,
		Result:    json.RawMessage(`{"suggestion":"运行基准测试"}`),
	}))})
	_, _ = c.Call(func() (any, error) { return nil, nil })
	// 退出 silent 后收到完整条目与 next_suggestion
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"silent": false}})
	h.settle(c)
	if got := h.state(1, "next_suggestion"); got != "运行基准测试" {
		t.Fatalf("退出 silent 后应收到 next_suggestion：%q", got)
	}
}

func TestNextSuggestionHistoryDedupAndNoRestore(t *testing.T) {
	on := true
	h := newSuggestHarness(t, &on)
	h.history = HistoryResult{
		Skipped: 1,
		Anchor:  "u1",
		Events: []HistoryEvent{
			histUser("u1", "第一轮"),
			histAnswer("m1", "第一轮回答\n<!--zeta-next: 旧历史建议-->"),
		},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)

	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:第一轮", "answer:第一轮回答"}) {
		t.Fatalf("loadHistory 未剥离隐藏标记：%v", got)
	}
	if got := h.state(1, "next_suggestion"); got != "" {
		t.Fatalf("loadHistory 不得恢复旧建议：%q", got)
	}

	// 验证 applyEarlier 同样剥离且不恢复建议
	h.mu.Lock()
	h.history = HistoryResult{
		Skipped: 0,
		Events: []HistoryEvent{
			histUser("u0", "更早问题"),
			histAnswer("m0", "更早回答\n<!--zeta-next: 更早建议-->"),
		},
	}
	h.mu.Unlock()
	h.call(1, "conv.earlier", map[string]any{"conv": "a"})
	h.settle(c)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:更早问题", "answer:更早回答", "user:第一轮", "answer:第一轮回答"}) {
		t.Fatalf("applyEarlier 未剥离隐藏标记：%v", got)
	}
	if got := h.state(1, "next_suggestion"); got != "" {
		t.Fatalf("applyEarlier 不得恢复旧建议：%q", got)
	}

	// 验证 r.historyTexts 去重：实时重播与历史同 ID/同内容的 AssistantMessageBody（含注释）去重完全一致
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	l := h.link(0)
	h.feed(c, l,
		initLine("s1"),
		busOut("agy", bridgeproto.AssistantMessageBody{
			MessageID: "m1",
			Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "第一轮回答\n<!--zeta-next: 旧历史建议-->"}},
		}),
		busOut("agy", bridgeproto.AssistantMessageBody{
			MessageID: "m2",
			Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "新一轮回答\n<!--zeta-next: 新建议-->"}},
		}),
		resultOK,
	)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:更早问题", "answer:更早回答", "user:第一轮", "answer:第一轮回答", "user:继续", "answer:新一轮回答"}) {
		t.Fatalf("historyTexts 去重失败：%v", got)
	}
	if got := h.state(1, "next_suggestion"); got != "新建议" {
		t.Fatalf("新一轮建议=%q", got)
	}

	// 验证 reloadHistory 剥离历史注释并清空旧建议
	_, _ = c.Call(func() (any, error) {
		c.reloadHistory(&freshRecord{
			file: "/f.jsonl",
			res: HistoryResult{
				Events: []HistoryEvent{
					histUser("u1", "第一轮"),
					histAnswer("m1", "重载回答\n<!--zeta-next: 重载里的旧建议-->"),
				},
			},
		})
		return nil, nil
	})
	h.settle(c)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:第一轮", "answer:重载回答"}) {
		t.Fatalf("reloadHistory 未剥离隐藏标记：%v", got)
	}
	if got := h.state(1, "next_suggestion"); got != "" {
		t.Fatalf("reloadHistory 必须清空旧建议，实得 %q", got)
	}
}

func TestNextSuggestionGatesAndClearing(t *testing.T) {
	t.Run("hot_toggle_off_clears_without_killing_process_and_keeps_stripping", func(t *testing.T) {
		var mu sync.Mutex
		enabled := true
		h := newHarness(t)
		h.m.deps.Settings = func() sessionproto.CoreSettings {
			mu.Lock()
			defer mu.Unlock()
			cs := sessionproto.DefaultCoreSettings(sessionproto.HarnessAgy)
			cs.NextSuggestion = enabled
			return cs
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l,
			initLine("s1"),
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m1",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "完成一\n<!--zeta-next: 建议一-->"}},
			}),
			resultOK,
		)
		if got := h.state(1, "next_suggestion"); got != "建议一" {
			t.Fatalf("初始建议=%q", got)
		}

		// 开关 开→关：立即清空建议，但不杀活进程
		mu.Lock()
		enabled = false
		mu.Unlock()
		h.m.ClearNextSuggestions()
		h.settle(c)
		if got := h.state(1, "next_suggestion"); got != "" {
			t.Fatalf("关开关后未立即清空建议：%q", got)
		}
		if l.stopped || l.left || h.state(1, "process") != true {
			t.Fatalf("热切换开关不得杀死或断开活进程：stopped=%v left=%v process=%v", l.stopped, l.left, h.state(1, "process"))
		}

		// 关闭状态下已注入的活进程继续输出注释：剥离器仍常驻剥离正文，且不产生建议
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二轮"})
		h.feed(c, l,
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m2",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "完成二\n<!--zeta-next: 不应下发-->"}},
			}),
			resultOK,
		)
		if got := h.texts(1); got[len(got)-1] != "answer:完成二" {
			t.Fatalf("关开关后剥离器仍应剥离注释：%v", got)
		}
		if got := h.state(1, "next_suggestion"); got != "" {
			t.Fatalf("关开关后不应下发建议：%q", got)
		}
	})

	t.Run("plan_mode_gate_and_clear_on_user_or_process_switch", func(t *testing.T) {
		on := true
		h := newSuggestHarness(t, &on)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "先做事"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l,
			initLine("s1"),
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m1",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "搞定\n<!--zeta-next: 下一步-->"}},
			}),
			resultOK,
		)
		if got := h.state(1, "next_suggestion"); got != "下一步" {
			t.Fatalf("got=%q", got)
		}
		// 用户切入 Plan 模式 -> 立即清空
		h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "plan"})
		h.settle(c)
		if got := h.state(1, "next_suggestion"); got != "" {
			t.Fatalf("用户切入 Plan 未清空建议：%q", got)
		}
		// Plan 模式下完成回合 -> 剥离正文但不下发建议
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "出方案"})
		h.feed(c, l,
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m2",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "方案内容\n<!--zeta-next: 不应下发-->"}},
			}),
			resultOK,
		)
		if got := h.texts(1); got[len(got)-1] != "answer:方案内容" || h.state(1, "next_suggestion") != "" {
			t.Fatalf("Plan 回合应剥离且不下发建议：texts=%v sug=%q", got, h.state(1, "next_suggestion"))
		}
		// 退出 Plan 产生建议后，子进程经 StatusUpdateBody (applyModeState) 切入 Plan -> 立即清空
		h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "default"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "执行"})
		h.feed(c, l,
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m3",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "已执行\n<!--zeta-next: 提交改动-->"}},
			}),
			resultOK,
		)
		if got := h.state(1, "next_suggestion"); got != "提交改动" {
			t.Fatalf("got=%q", got)
		}
		h.feed(c, l, busOut("agy", bridgeproto.StatusUpdateBody{
			Status: bridgeproto.StatusIdle,
			Mode:   &bridgeproto.ModeState{Canonical: "plan", Native: "plan"},
		}))
		if got := h.state(1, "next_suggestion"); got != "" {
			t.Fatalf("applyModeState 切入 Plan 未清空建议：%q", got)
		}
	})

	t.Run("compact_turn_gate", func(t *testing.T) {
		on := true
		h := newSuggestHarness(t, &on)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l,
			initLine("s1"),
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m1",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "好的\n<!--zeta-next: 建议-->"}},
			}),
			resultOK,
		)
		if h.state(1, "next_suggestion") != "建议" {
			t.Fatalf("got=%q", h.state(1, "next_suggestion"))
		}
		// conv.compact 清空旧建议且压缩轮结束后不下发建议
		h.call(1, "conv.compact", map[string]any{"conv": "a"})
		h.settle(c)
		if h.state(1, "next_suggestion") != "" {
			t.Fatalf("conv.compact 未清空旧建议")
		}
		h.feed(c, l,
			initLine("s1"),
			busOut("agy", bridgeproto.CompactBoundaryBody{Trigger: "manual", PreTokens: 5000}),
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m2",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "已压缩\n<!--zeta-next: 不应下发-->"}},
			}),
			resultOK,
		)
		if got := h.texts(1); got[len(got)-1] != "answer:已压缩" || h.state(1, "next_suggestion") != "" {
			t.Fatalf("compact 轮应剥离且不下发建议：texts=%v sug=%q", got, h.state(1, "next_suggestion"))
		}
		// 通过 conv.send 发送 /compact 同样抑制
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/compact 保留要点"})
		h.feed(c, l,
			initLine("s1"),
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m3",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "已压缩二\n<!--zeta-next: 不应下发二-->"}},
			}),
			resultOK,
		)
		if h.state(1, "next_suggestion") != "" {
			t.Fatalf("conv.send /compact 不应下发建议：%q", h.state(1, "next_suggestion"))
		}
	})

	t.Run("prompts_delegated_prompts_queued_and_reset", func(t *testing.T) {
		on := true
		h := newSuggestHarness(t, &on)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
		c, l := h.conv(1, "a"), h.link(0)

		// 1) 未决后台子代理审批存在时，回合结束不下发建议
		h.feed(c, l,
			initLine("s1"),
			busOut("agy", bridgeproto.PermissionRequestBody{
				RequestID:  "sub-p1",
				ToolName:   "run_command",
				ToolCallID: "tc1",
				AgentID:    "bg-1",
				Input:      json.RawMessage(`{"CommandLine":"ls"}`),
			}),
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m1",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "已派发\n<!--zeta-next: 不应下发-->"}},
			}),
			resultOK,
		)
		if h.state(1, "next_suggestion") != "" {
			t.Fatalf("存在未决 prompts 时不应下发建议：%q", h.state(1, "next_suggestion"))
		}
		// 解决审批后正常回合可产出建议
		h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "sub-p1", "reply": map[string]any{"kind": "allow"}})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二轮"})
		h.feed(c, l,
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m2",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "完成\n<!--zeta-next: 下一步一-->"}},
			}),
			resultOK,
		)
		if h.state(1, "next_suggestion") != "下一步一" {
			t.Fatalf("got=%q", h.state(1, "next_suggestion"))
		}

		// 2) 委派审批异步到达（refreshParentDelegatedPrompts）立即清空建议
		h.m.proxyMu.Lock()
		h.m.proxyByReqID = map[string]*proxyApprovalEntry{
			"del:t1:r1:p1": {
				taskID:        "t1",
				round:         1,
				parentSession: "s1",
				prompt:        &prompt.Prompt{RequestID: "del:t1:r1:p1", Kind: prompt.KindPermission, ToolName: "read_file"},
			},
		}
		h.m.proxyMu.Unlock()
		h.m.refreshParentDelegatedPrompts("s1")
		h.settle(c)
		if h.state(1, "next_suggestion") != "" {
			t.Fatalf("委派审批到达未清空建议：%q", h.state(1, "next_suggestion"))
		}
		// 委派审批未决时回合结束同样不下发建议
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第三轮"})
		h.feed(c, l,
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m3",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "完成\n<!--zeta-next: 被委派审批拦截-->"}},
			}),
			resultOK,
		)
		if h.state(1, "next_suggestion") != "" {
			t.Fatalf("存在 delegatedPrompts 时不应下发建议：%q", h.state(1, "next_suggestion"))
		}
		// 清空委派审批
		h.m.proxyMu.Lock()
		h.m.proxyByReqID = nil
		h.m.proxyMu.Unlock()
		h.m.refreshParentDelegatedPrompts("s1")
		h.settle(c)

		// 3) 排队轮次（after_turn）：第一轮结束时不发出建议，续跑排队轮结束后才发出最终建议
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第四轮"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "排队消息", "busy_mode": sessionproto.BusySendAfterTurn})
		h.feed(c, l,
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m4",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "第四轮回复\n<!--zeta-next: 中间建议-->"}},
			}),
			resultOK,
		)
		if h.state(1, "next_suggestion") != "" {
			t.Fatalf("排队轮次未清空时不应下发中间建议：%q", h.state(1, "next_suggestion"))
		}
		h.feed(c, l,
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m5",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "排队回复\n<!--zeta-next: 最终建议-->"}},
			}),
			resultOK,
		)
		if h.state(1, "next_suggestion") != "最终建议" {
			t.Fatalf("排队轮次全部完成后应下发最终建议：%q", h.state(1, "next_suggestion"))
		}

		// 4) ConversationResetBody 立即清空建议
		h.feed(c, l, busOut("agy", bridgeproto.ConversationResetBody{NewSessionID: "s2"}))
		if h.state(1, "next_suggestion") != "" {
			t.Fatalf("ConversationResetBody 未清空建议：%q", h.state(1, "next_suggestion"))
		}
	})

	t.Run("non_done_outcomes_clear_suggestion", func(t *testing.T) {
		on := true
		h := newSuggestHarness(t, &on)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "失败轮"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l,
			initLine("s1"),
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m1",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "出错前\n<!--zeta-next: 不应下发-->"}},
			}),
			busOut("agy", bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeFailed, IsError: true, ErrorMessage: "boom"}),
		)
		if h.state(1, "next_suggestion") != "" {
			t.Fatalf("failed outcome 不应下发建议：%q", h.state(1, "next_suggestion"))
		}
	})
}

func TestReadHistoryWithLedgerStripsNestedBlocks(t *testing.T) {
	msg := transcript.Message{
		ID: "m1",
		Content: transcript.Content{
			Blocks: []transcript.Block{
				{Type: "text", Text: "正常文本\n```html\n<!--zeta-next: 代码块里保留-->\n```\n<!--zeta-next: 末尾剥离-->"},
			},
		},
	}
	read := readHistoryWithLedger(HistoryResult{
		Events: []HistoryEvent{{Type: "assistant", Message: &msg}},
	}, "/f.jsonl", "s1", "h", false, nil)
	if len(read.reducer.Items) != 1 {
		t.Fatalf("items=%v", read.reducer.Items)
	}
	want := "正常文本\n```html\n<!--zeta-next: 代码块里保留-->\n```"
	if got := read.reducer.Items[0].Text; got != want {
		t.Fatalf("got=%q, want=%q", got, want)
	}
	// 原入参不应被就地篡改
	if !strings.Contains(msg.Content.Blocks[0].Text, "末尾剥离") {
		t.Fatal("readHistoryWithLedger 不应就地修改调用方 Message.Blocks")
	}
}

func TestNextSuggestionAfterStepQueuedTurnResetsState(t *testing.T) {
	t.Run("compact_then_after_step_normal_turn_produces_suggestion", func(t *testing.T) {
		on := true
		h := newSuggestHarness(t, &on)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "先建上下文"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"), resultOK)

		// 1) 发起 /compact 压缩轮，压缩期间用默认 after_step 排队一条普通消息
		h.call(1, "conv.compact", map[string]any{"conv": "a"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续修测试"})
		h.settle(c)
		uLines := l.lines("user")
		queuedUUID := uLines[len(uLines)-1]["command_uuid"].(string)

		// 压缩轮结束（此时 queued[0].phase == handed），随后子进程发 StartsTurn 消费排队消息
		h.feed(c, l,
			busOut("agy", bridgeproto.CompactBoundaryBody{Trigger: "manual", PreTokens: 5000}),
			resultOK,
			busOut("agy", bridgeproto.CommandLifecycleBody{CommandUUID: queuedUUID, State: bridgeproto.LifecycleStarted}),
			busOut("agy", bridgeproto.AssistantMessageBody{
				MessageID: "m-normal",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "测试已修好\n<!--zeta-next: 提交代码-->"}},
			}),
			resultOK,
		)
		if got := h.state(1, "next_suggestion"); got != "提交代码" {
			t.Fatalf("/compact 后 after_step 续跑普通轮不应被 turnIsCompact 串台吞掉建议，实得 %q", got)
		}
	})

	t.Run("suggestion_turn_then_after_step_tool_only_turn_does_not_leak_stale", func(t *testing.T) {
		on := true
		h := newSuggestHarness(t, &on)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"))

		// 第一轮产生建议，同时用户以默认 after_step 排队第二轮消息
		h.feed(c, l, busOut("agy", bridgeproto.AssistantMessageBody{
			MessageID: "m1",
			Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "第一轮回复\n<!--zeta-next: 轮1过期建议-->"}},
		}))
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二轮仅执行工具"})
		h.settle(c)
		uLines := l.lines("user")
		queuedUUID := uLines[len(uLines)-1]["command_uuid"].(string)

		// 第一轮结束，第二轮开始但只调用工具、无任何非空文本块，随后结束
		h.feed(c, l,
			resultOK,
			busOut("agy", bridgeproto.CommandLifecycleBody{CommandUUID: queuedUUID, State: bridgeproto.LifecycleStarted}),
			busOut("agy", bridgeproto.ToolCallBody{ToolCallID: "t2", Name: "read_file"}),
			busOut("agy", bridgeproto.ToolResultBody{ToolCallID: "t2", Name: "read_file", Text: "ok"}),
			resultOK,
		)
		if got := h.state(1, "next_suggestion"); got != "" {
			t.Fatalf("第二轮无文本块时不得串台下发第一轮过期建议，实得 %q", got)
		}
	})
}

func TestNextSuggestionReplayedHistoryDuplicateDoesNotResurrectSuggestion(t *testing.T) {
	on := true
	h := newSuggestHarness(t, &on)
	h.history = HistoryResult{
		Events: []HistoryEvent{
			histUser("u1", "历史问题"),
			histAnswer("m-hist", "历史回答\n<!--zeta-next: 历史旧建议-->"),
		},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "仅跑工具"})
	l := h.link(0)
	// 引擎重放历史去重消息 m-hist，随后本轮只执行工具、无新文本块即结束
	h.feed(c, l,
		initLine("s1"),
		busOut("agy", bridgeproto.AssistantMessageBody{
			MessageID: "m-hist",
			Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "历史回答\n<!--zeta-next: 历史旧建议-->"}},
		}),
		busOut("agy", bridgeproto.ToolCallBody{ToolCallID: "t1", Name: "read_file"}),
		busOut("agy", bridgeproto.ToolResultBody{ToolCallID: "t1", Name: "read_file", Text: "ok"}),
		resultOK,
	)
	if got := h.state(1, "next_suggestion"); got != "" {
		t.Fatalf("重放历史去重消息不得复活旧建议，实得 %q", got)
	}
}

func TestNextSuggestionContentDeltaWithoutMessageStartMatchesStopKey(t *testing.T) {
	on := true
	h := newSuggestHarness(t, &on)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "直接流式"})
	c, l := h.conv(1, "a"), h.link(0)
	// 缺省 MessageStartBody，ContentDeltaBody 带 MessageID 而 ContentBlockStopBody 省略 MessageID
	h.feed(c, l,
		initLine("s1"),
		busOut("agy", bridgeproto.ContentDeltaBody{MessageID: "m-nostart", BlockIndex: 0, BlockKind: "text", Delta: "流式正文 <!--"}),
		busOut("agy", bridgeproto.ContentBlockStopBody{BlockIndex: 0}),
		resultOK,
	)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:直接流式", "answer:流式正文 <!--"}) {
		t.Fatalf("缺省 MessageStartBody 时 ContentBlockStopBody 应按记录的 msgID 命中并刷出：%v", got)
	}
}

func TestNextSuggestionContentDeltaSwitchMessageIDFlushesAndStrips(t *testing.T) {
	on := true
	h := newSuggestHarness(t, &on)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "切换消息ID"})
	c, l := h.conv(1, "a"), h.link(0)
	// 不发 MessageStartBody，直接在 ContentDeltaBody 从 m1 切到 m2，随后 delta 与 stop 省略 MessageID
	// transcript.Reducer 在缺省 MessageStartBody 时沿用同一 live 块；"第一条 <!--" 紧接在 "第二条" 前
	// 说明 m1 的暂扣前缀已在处理 m2 首包前立即刷出，且 m2 的隐藏注释被完整剥离。
	h.feed(c, l,
		initLine("s1"),
		busOut("agy", bridgeproto.ContentDeltaBody{MessageID: "m1", BlockIndex: 0, BlockKind: "text", Delta: "第一条 <!--"}),
		busOut("agy", bridgeproto.ContentDeltaBody{MessageID: "m2", BlockIndex: 0, BlockKind: "text", Delta: "第二条\n<!--zeta-next: "}),
		busOut("agy", bridgeproto.ContentDeltaBody{BlockIndex: 0, BlockKind: "text", Delta: "新消息建议-->"}),
		busOut("agy", bridgeproto.ContentBlockStopBody{BlockIndex: 0}),
		resultOK,
	)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:切换消息ID", "answer:第一条 <!--第二条"}) {
		t.Fatalf("直接切换 MessageID 未先刷出前一条或未剥离新消息注释：%v", got)
	}
	if got := h.state(1, "next_suggestion"); got != "新消息建议" {
		t.Fatalf("切换 MessageID 后应提取新消息建议，实得 %q", got)
	}
}

func TestCodexBridgeNextSuggestionLifecycleAndCancellation(t *testing.T) {
	t.Run("turn_id_from_bind_or_result_and_async_update", func(t *testing.T) {
		on := true
		h := newSuggestHarness(t, &on)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "检查构建"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l,
			initLineFor(sessionproto.HarnessCodex, "s1"),
			busOut(sessionproto.HarnessCodex, bridgeproto.TurnBoundBody{TurnID: "turn-codex-1"}),
			busOut(sessionproto.HarnessCodex, bridgeproto.AssistantMessageBody{
				MessageID: "m1",
				Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "构建正常\n<!--zeta-next: 忽略内联-->"}},
			}),
			busOutHdr(bridgeproto.Header{Harness: sessionproto.HarnessCodex, TurnID: "turn-codex-1"}, bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted}),
		)
		if got := h.texts(1); got[len(got)-1] != "answer:构建正常" {
			t.Fatalf("codex 残留内联注释：%v", got)
		}
		if got := h.state(1, "next_suggestion"); got != "" {
			t.Fatalf("响应到达前 next_suggestion 应为空，实得 %q", got)
		}
		req, reqID := lastRequest(t, l, "generate_next_suggestion")
		if req["turn_id"] != "turn-codex-1" {
			t.Fatalf("turn_id = %#v, want turn-codex-1", req["turn_id"])
		}
		h.respond(c, l, reqID, `{"suggestion":"  \"运行 -race 单测\"  "}`, "")
		if got := h.state(1, "next_suggestion"); got != "运行 -race 单测" {
			t.Fatalf("异步回包未更新 next_suggestion：%q", got)
		}
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "运行 -race 单测"})
		h.settle(c)
		if got := h.state(1, "next_suggestion"); got != "" {
			t.Fatalf("发新消息未清空 next_suggestion：%q", got)
		}
	})

	cancels := []struct {
		name    string
		trigger func(t *testing.T, h *harness, c *Conversation, l *fakeLink)
	}{
		{"new_message_send", func(_ *testing.T, h *harness, _ *Conversation, _ *fakeLink) {
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "下一句"})
		}},
		{"hot_toggle_off", func(_ *testing.T, h *harness, _ *Conversation, _ *fakeLink) {
			h.m.ClearNextSuggestions()
		}},
		{"prompt_arrival", func(_ *testing.T, h *harness, c *Conversation, l *fakeLink) {
			h.feed(c, l, busOut(sessionproto.HarnessCodex, bridgeproto.PermissionRequestBody{
				RequestID:  "p-1",
				ToolName:   "exec_command",
				ToolCallID: "tc-1",
				Input:      json.RawMessage(`{"command":"ls"}`),
			}))
		}},
		{"delegated_prompt_arrival", func(_ *testing.T, h *harness, _ *Conversation, _ *fakeLink) {
			h.m.proxyMu.Lock()
			h.m.proxyByReqID = map[string]*proxyApprovalEntry{
				"del:t1:r1:p1": {
					taskID:        "t1",
					round:         1,
					parentSession: "s1",
					prompt:        &prompt.Prompt{RequestID: "del:t1:r1:p1", Kind: prompt.KindPermission, ToolName: "read_file"},
				},
			}
			h.m.proxyMu.Unlock()
			h.m.refreshParentDelegatedPrompts("s1")
		}},
		{"conversation_reset", func(_ *testing.T, h *harness, c *Conversation, l *fakeLink) {
			h.feed(c, l, busOut(sessionproto.HarnessCodex, bridgeproto.ConversationResetBody{NewSessionID: "s2"}))
		}},
	}

	for _, tc := range cancels {
		t.Run("cancel_and_ignore_stale_"+tc.name, func(t *testing.T) {
			on := true
			h := newSuggestHarness(t, &on)
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l,
				initLineFor(sessionproto.HarnessCodex, "s1"),
				busOut(sessionproto.HarnessCodex, bridgeproto.TurnBoundBody{TurnID: "t-1"}),
				resultOKFor(sessionproto.HarnessCodex),
			)
			_, reqID := lastRequest(t, l, "generate_next_suggestion")
			beforeCancel := len(l.lines("control_request/cancel_next_suggestion"))

			tc.trigger(t, h, c, l)
			h.settle(c)

			if got := len(l.lines("control_request/cancel_next_suggestion")); got <= beforeCancel {
				t.Fatalf("%s 未发送 cancel_next_suggestion", tc.name)
			}
			h.respond(c, l, reqID, `{"suggestion":"过期建议"}`, "")
			if got := h.state(1, "next_suggestion"); got != "" {
				t.Fatalf("%s 未丢弃过期建议：%q", tc.name, got)
			}
		})
	}

	t.Run("process_exit_ignores_late_and_resets_pending", func(t *testing.T) {
		on := true
		h := newSuggestHarness(t, &on)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l,
			initLineFor(sessionproto.HarnessCodex, "s1"),
			busOut(sessionproto.HarnessCodex, bridgeproto.TurnBoundBody{TurnID: "t-1"}),
			resultOKFor(sessionproto.HarnessCodex),
		)
		_, _ = lastRequest(t, l, "generate_next_suggestion")
		l.emit(host.Exit{Code: 1})
		h.settle(c)
		_, _ = c.Call(func() (any, error) {
			if c.suggestPending {
				t.Fatal("进程退出后 suggestPending 应已复位")
			}
			return nil, nil
		})
	})
}

func TestCodexBridgeNextSuggestionGatesAndHotToggle(t *testing.T) {
	gates := []struct {
		name string
		run  func(t *testing.T, h *harness, setEnabled func(bool)) *fakeLink
	}{
		{"disabled", func(t *testing.T, h *harness, setEnabled func(bool)) *fakeLink {
			setEnabled(false)
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l, initLineFor(sessionproto.HarnessCodex, "s1"), resultOKFor(sessionproto.HarnessCodex))
			return l
		}},
		{"delegated_child", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			child := New("child", Spec{
				Cwd:                    "/w",
				Harness:                sessionproto.HarnessCodex,
				delegatedTaskID:        "task-1",
				delegatedParentSession: "parent-s1",
				mgr:                    h.m,
			}, h.m.deps, h.m.send)
			defer child.close()
			if err := child.Hold(1, "child", Options{}); err != nil {
				t.Fatal(err)
			}
			_, _ = child.Call(func() (any, error) { return child.startSend(1, Message{Text: "hi"}) })
			h.settle(child)
			l := h.link(0)
			h.feed(child, l, initLineFor(sessionproto.HarnessCodex, "cs1"), resultOKFor(sessionproto.HarnessCodex))
			return l
		}},
		{"compact_turn", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "先建上下文"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l, initLineFor(sessionproto.HarnessCodex, "s1"), resultOKFor(sessionproto.HarnessCodex))
			_, sugID := lastRequest(t, l, "generate_next_suggestion")
			h.respond(c, l, sugID, `{"suggestion":""}`, "")
			before := len(l.lines("control_request/generate_next_suggestion"))
			h.call(1, "conv.compact", map[string]any{"conv": "a"})
			h.feed(c, l,
				busOut(sessionproto.HarnessCodex, bridgeproto.CompactBoundaryBody{Trigger: "manual", PreTokens: 5000}),
				resultOKFor(sessionproto.HarnessCodex),
			)
			if got := len(l.lines("control_request/generate_next_suggestion")); got != before {
				t.Fatalf("compact turn should not send extra generate_next_suggestion: before=%d after=%d", before, got)
			}
			return nil
		}},
		{"non_done_failed", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "fail"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l,
				initLineFor(sessionproto.HarnessCodex, "s1"),
				busOut(sessionproto.HarnessCodex, bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeFailed, IsError: true, ErrorMessage: "boom"}),
			)
			return l
		}},
		{"non_done_stopped", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "stop"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l, initLineFor(sessionproto.HarnessCodex, "s1"))
			h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
			h.feed(c, l, resultOKFor(sessionproto.HarnessCodex))
			return l
		}},
		{"engine_cancelled_without_local_interrupt", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "stop"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l,
				initLineFor(sessionproto.HarnessCodex, "s1"),
				busOut(sessionproto.HarnessCodex, bridgeproto.TurnBoundBody{TurnID: "t-ext-cancel"}),
				busOutHdr(bridgeproto.Header{Harness: sessionproto.HarnessCodex, TurnID: "t-ext-cancel"}, bridgeproto.TurnResultBody{
					Outcome:    bridgeproto.OutcomeCancelled,
					StopReason: bridgeproto.StopReasonCancelled,
				}),
			)
			return l
		}},
		{"pending_prompts", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l,
				initLineFor(sessionproto.HarnessCodex, "s1"),
				busOut(sessionproto.HarnessCodex, bridgeproto.PermissionRequestBody{
					RequestID:  "sub-p1",
					ToolName:   "exec_command",
					ToolCallID: "tc1",
					AgentID:    "bg-1",
					Input:      json.RawMessage(`{"command":"ls"}`),
				}),
				resultOKFor(sessionproto.HarnessCodex),
			)
			return l
		}},
		{"delegated_prompts", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l, initLineFor(sessionproto.HarnessCodex, "s1"))
			h.m.proxyMu.Lock()
			h.m.proxyByReqID = map[string]*proxyApprovalEntry{
				"del:t1:r1:p1": {
					taskID:        "t1",
					round:         1,
					parentSession: "s1",
					prompt:        &prompt.Prompt{RequestID: "del:t1:r1:p1", Kind: prompt.KindPermission, ToolName: "read_file"},
				},
			}
			h.m.proxyMu.Unlock()
			h.m.refreshParentDelegatedPrompts("s1")
			h.settle(c)
			h.feed(c, l, resultOKFor(sessionproto.HarnessCodex))
			return l
		}},
		{"queued_turns", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "first"})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "second", "busy_mode": sessionproto.BusySendAfterTurn})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l, initLineFor(sessionproto.HarnessCodex, "s1"), resultOKFor(sessionproto.HarnessCodex))
			return l
		}},
		{"clear_reset_turn", func(t *testing.T, h *harness, _ func(bool)) *fakeLink {
			h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/clear"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l,
				busOut(sessionproto.HarnessCodex, bridgeproto.ConversationResetBody{NewSessionID: "s2"}),
				initLineFor(sessionproto.HarnessCodex, "s2"),
				resultOKFor(sessionproto.HarnessCodex),
			)
			return l
		}},
	}

	for _, tc := range gates {
		t.Run("suppresses_"+tc.name, func(t *testing.T) {
			var mu sync.Mutex
			enabled := true
			h := newHarness(t)
			h.m.deps.Settings = func() sessionproto.CoreSettings {
				mu.Lock()
				defer mu.Unlock()
				cs := sessionproto.DefaultCoreSettings(sessionproto.HarnessCodex)
				cs.NextSuggestion = enabled
				return cs
			}
			setEnabled := func(v bool) {
				mu.Lock()
				enabled = v
				mu.Unlock()
			}
			l := tc.run(t, h, setEnabled)
			if l != nil {
				if got := len(l.lines("control_request/generate_next_suggestion")); got != 0 {
					t.Fatalf("gate %s should suppress generate_next_suggestion, got %d", tc.name, got)
				}
			}
		})
	}

	t.Run("hot_toggle_off_then_on_same_live_process", func(t *testing.T) {
		var mu sync.Mutex
		enabled := false
		h := newHarness(t)
		h.m.deps.Settings = func() sessionproto.CoreSettings {
			mu.Lock()
			defer mu.Unlock()
			cs := sessionproto.DefaultCoreSettings(sessionproto.HarnessCodex)
			cs.NextSuggestion = enabled
			return cs
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "关闭期间"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLineFor(sessionproto.HarnessCodex, "s1"), resultOKFor(sessionproto.HarnessCodex))
		if got := len(l.lines("control_request/generate_next_suggestion")); got != 0 {
			t.Fatalf("开关关闭时不应发采样请求：%d", got)
		}

		mu.Lock()
		enabled = true
		mu.Unlock()
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开启后"})
		h.feed(c, l,
			busOut(sessionproto.HarnessCodex, bridgeproto.TurnBoundBody{TurnID: "t-2"}),
			resultOKFor(sessionproto.HarnessCodex),
		)
		if got := len(l.lines("control_request/generate_next_suggestion")); got != 1 {
			t.Fatalf("热切换开启后下一轮应立即发起采样请求，实得 %d", got)
		}
		req, reqID := lastRequest(t, l, "generate_next_suggestion")
		if req["turn_id"] != "t-2" {
			t.Fatalf("turn_id = %#v, want t-2", req["turn_id"])
		}
		h.respond(c, l, reqID, `{"suggestion":"继续测试"}`, "")
		if got := h.state(1, "next_suggestion"); got != "继续测试" {
			t.Fatalf("next_suggestion = %q, want 继续测试", got)
		}
		if len(h.starts) != 1 || l.stopped || l.left {
			t.Fatalf("热切换不得重启或关闭活进程：starts=%d stopped=%v left=%v", len(h.starts), l.stopped, l.left)
		}
	})
}

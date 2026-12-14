package conv

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestFenceSkipsObsoleteLoadHistorySnapshot(t *testing.T) {
	h := newHarness(t)
	releaseF1 := make(chan struct{})
	f1Entered := make(chan struct{})
	bigText := strings.Repeat("历史记录内容-", 4000)

	h.m.deps.Store.History = func(req HistoryRequest) (HistoryResult, error) {
		if req.File == "/f1.jsonl" {
			close(f1Entered)
			<-releaseF1
			return HistoryResult{
				Events: []HistoryEvent{
					histUser("u1", "问题 1"),
					histAnswer("a1", bigText),
				},
			}, nil
		}
		return HistoryResult{
			Events: []HistoryEvent{
				histUser("u2", "问题 2"),
				histAnswer("a2", "回答 2"),
			},
		}, nil
	}

	h.call(1, "conv.open", map[string]any{
		"conv": "w1", "session": "s1", "file": "/f1.jsonl", "cwd": "/w",
		"slot": "fg", "fence": 1,
	})
	<-f1Entered

	// 切换到 w2（同槽位 fence=2），此时 w1 的 loadHistory 仍在后台阻塞。
	h.mu.Lock()
	msgsBeforeW2 := len(h.client(1).msgs)
	h.mu.Unlock()

	h.call(1, "conv.open", map[string]any{
		"conv": "w2", "session": "s2", "file": "/f2.jsonl", "cwd": "/w",
		"slot": "fg", "fence": 2,
	})
	c2 := h.conv(1, "w2")
	waitLoaded(t, h, c2)

	// 放行 w1 的历史读取，等待其 loadHistory 回调及其后 flush 彻底完成。
	c1 := h.conv(1, "w1")
	close(releaseF1)
	waitFor(t, "w1 历史回调完成", func() bool {
		done, err := c1.Call(func() (any, error) {
			return !c1.loadingHistory, nil
		})
		return err == nil && done == true
	})

	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.client(1).msgs[:msgsBeforeW2] {
		if m["type"] == "conv.items" && m["conv"] == "w1" {
			if items, _ := m["items"].([]any); len(items) != 0 {
				t.Fatalf("w1 历史未载完前不应含完整条目：%v", m)
			}
		}
	}
	for _, m := range h.client(1).msgs[msgsBeforeW2:] {
		if m["type"] == "conv.items" && m["conv"] == "w1" {
			t.Fatalf("已被 w2 抢占的 w1 在历史载完后不得再生成或下发 conv.items：%v", m)
		}
	}
	var w2Items map[string]any
	for _, m := range h.client(1).msgs {
		if m["type"] == "conv.items" && m["conv"] == "w2" {
			w2Items = m
		}
	}
	if w2Items == nil || w2Items["slot"] != "fg" || w2Items["fence"] != float64(2) {
		t.Fatalf("w2 conv.items 应带 slot=fg fence=2，实际 %v", w2Items)
	}
}

func TestFenceRejectsStaleOpenAndLeavesBackgroundUntouched(t *testing.T) {
	h := newHarness(t)
	releaseBG := make(chan struct{})
	bgEntered := make(chan struct{})
	h.m.deps.Store.History = func(req HistoryRequest) (HistoryResult, error) {
		if req.File == "/bg.jsonl" {
			close(bgEntered)
			<-releaseBG
		}
		return HistoryResult{
			Events: []HistoryEvent{
				histUser("u1", "问题"),
				histAnswer("a1", "回答"),
			},
		}, nil
	}

	// 后台独立对话（slot 为空）开始加载。
	h.call(1, "conv.open", map[string]any{
		"conv": "bg1", "session": "s-bg", "file": "/bg.jsonl", "cwd": "/w",
	})
	<-bgEntered

	// 前台连续切换 fence=1 -> fence=2。
	h.call(1, "conv.open", map[string]any{"conv": "w1", "cwd": "/w", "slot": "fg", "fence": 1})
	h.call(1, "conv.open", map[string]any{"conv": "w2", "cwd": "/w", "slot": "fg", "fence": 2})

	// 过期的 fence=1 请求应直接被拒且不推任何快照。
	beforeCount := len(h.client(1).msgs)
	staleBody, _ := json.Marshal(map[string]any{
		"method": "conv.open", "conv": "w0", "cwd": "/w", "slot": "fg", "fence": 1,
	})
	if _, err := h.m.Request(1, "conv.open", staleBody); err == nil {
		t.Fatal("过期 fence=1 的 conv.open 应被拒绝")
	}
	if len(h.client(1).msgs) != beforeCount {
		t.Fatalf("被拒的过期 conv.open 不得推送消息：%v", h.client(1).msgs[beforeCount:])
	}

	// 放行后台对话：不能被前台 fence 推进取消，且不得带 slot/fence。
	bgConv := h.conv(1, "bg1")
	close(releaseBG)
	waitLoaded(t, h, bgConv)

	h.mu.Lock()
	defer h.mu.Unlock()
	var bgItems map[string]any
	for _, m := range h.client(1).msgs {
		if m["type"] == "conv.items" && m["conv"] == "bg1" {
			bgItems = m
		}
	}
	if bgItems == nil {
		t.Fatal("后台独立对话 bg1 的 conv.items 被误取消")
	}
	if _, hasSlot := bgItems["slot"]; hasSlot {
		t.Fatalf("后台对话不应带 slot：%v", bgItems)
	}
	if _, hasFence := bgItems["fence"]; hasFence {
		t.Fatalf("后台对话不应带 fence：%v", bgItems)
	}
}

func TestFenceClearedOnGone(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "w1", "cwd": "/w", "slot": "fg", "fence": 5})
	h.m.Gone(1)

	// 客户端重连后复用编号 1、从 fence=1 重新开始不应被旧连接的 fence=5 误杀。
	body, _ := json.Marshal(map[string]any{
		"method": "conv.open", "conv": "w1", "cwd": "/w", "slot": "fg", "fence": 1,
	})
	if _, err := h.m.Request(1, "conv.open", body); err != nil {
		t.Fatalf("Gone 清理后 fence=1 不应被拒：%v", err)
	}
	c := h.conv(1, "w1")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		n := len(h.client(1).msgs)
		h.mu.Unlock()
		if n > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	if c == nil {
		t.Fatal("reopened conv missing")
	}
	t.Fatal("Gone 后重开未收到推送")
}

func TestBackgroundConvClearsOpenFenceAfterInitialSnapshot(t *testing.T) {
	t.Run("no_history", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "w1", "cwd": "/w", "slot": "fg", "fence": 1})
		h.call(1, "conv.send", map[string]any{"conv": "w1", "text": "第一问"})
		c1, l1 := h.conv(1, "w1"), h.link(0)
		h.feed(c1, l1, initLine("s1"))

		// Initial w1 snapshot/state delivered; now switch foreground slot on client 1 to w2 (fence 2).
		h.call(1, "conv.open", map[string]any{"conv": "w2", "cwd": "/w2", "slot": "fg", "fence": 2})

		msgStart := func() int {
			h.mu.Lock()
			defer h.mu.Unlock()
			return len(h.client(1).msgs)
		}()

		// Active background w1 finishes its turn after fg moved to w2.
		h.feed(c1, l1, answerLines("m1", "后台回答")...)
		h.feed(c1, l1, resultOK)

		h.mu.Lock()
		after := append([]map[string]any(nil), h.client(1).msgs[msgStart:]...)
		h.mu.Unlock()

		var sawAnswer, sawDoneState bool
		for _, m := range after {
			if m["conv"] != "w1" {
				continue
			}
			if _, hasSlot := m["slot"]; hasSlot {
				t.Fatalf("live background w1 frame still carried slot: %v", m)
			}
			if _, hasFence := m["fence"]; hasFence {
				t.Fatalf("live background w1 frame still carried fence: %v", m)
			}
			switch m["type"] {
			case "conv.items":
				b, _ := json.Marshal(m)
				if strings.Contains(string(b), "后台回答") {
					sawAnswer = true
				}
			case "conv.state":
				if m["busy"] == false {
					sawDoneState = true
				}
			}
		}
		if !sawAnswer || !sawDoneState {
			t.Fatalf("background w1 dropped updates after fg switch: sawAnswer=%v sawDoneState=%v msgs=%v", sawAnswer, sawDoneState, after)
		}
	})

	t.Run("loading_history", func(t *testing.T) {
		h := newHarness(t)
		h.history = HistoryResult{Events: []HistoryEvent{histUser("u1", "历史问"), histAnswer("m0", "历史答")}}
		h.historyHold = make(chan struct{})
		h.call(1, "conv.open", map[string]any{"conv": "w1", "session": "s1", "file": "/f", "slot": "fg", "fence": 1})
		c1 := h.conv(1, "w1")

		// While still loading history, closing hold allows initial history snapshot with opening fence.
		close(h.historyHold)
		waitLoaded(t, h, c1)

		// Initial history snapshot MUST have carried slot="fg", fence=1.
		h.mu.Lock()
		msgsBeforeSwitch := append([]map[string]any(nil), h.client(1).msgs...)
		h.mu.Unlock()
		var sawInitialWithFence bool
		for _, m := range msgsBeforeSwitch {
			if m["conv"] == "w1" && m["type"] == "conv.items" && m["full"] == true && m["slot"] == "fg" && m["fence"] == float64(1) {
				sawInitialWithFence = true
			}
		}
		if !sawInitialWithFence {
			t.Fatalf("history full snapshot missing opening slot/fence: %v", msgsBeforeSwitch)
		}

		// Now switch foreground to w2 (fence 2) while w1 runs in background.
		h.call(1, "conv.open", map[string]any{"conv": "w2", "cwd": "/w2", "slot": "fg", "fence": 2})
		h.call(1, "conv.send", map[string]any{"conv": "w1", "text": "继续"})
		l1 := h.link(0)
		msgStart := func() int {
			h.mu.Lock()
			defer h.mu.Unlock()
			return len(h.client(1).msgs)
		}()
		h.feed(c1, l1, initLine("s1"))
		h.feed(c1, l1, answerLines("m1", "历史后继续")...)
		h.feed(c1, l1, resultOK)

		h.mu.Lock()
		after := append([]map[string]any(nil), h.client(1).msgs[msgStart:]...)
		h.mu.Unlock()
		var sawAnswer bool
		for _, m := range after {
			if m["conv"] != "w1" {
				continue
			}
			if _, hasSlot := m["slot"]; hasSlot {
				t.Fatalf("post-history background w1 frame carried slot: %v", m)
			}
			if _, hasFence := m["fence"]; hasFence {
				t.Fatalf("post-history background w1 frame carried fence: %v", m)
			}
			if b, _ := json.Marshal(m); strings.Contains(string(b), "历史后继续") {
				sawAnswer = true
			}
		}
		if !sawAnswer {
			t.Fatalf("post-history background w1 did not deliver live answer: %v", after)
		}
	})
}

func TestDetachSlotResendsInFlightSnapshot(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{Events: []HistoryEvent{histUser("u1", "问题"), histAnswer("a1", "历史答复")}}
	h.historyHold = make(chan struct{})
	h.call(1, "conv.open", map[string]any{"conv": "w1", "session": "s1", "file": "/f", "slot": "fg", "fence": 1})
	close(h.historyHold)
	waitLoaded(t, h, h.conv(1, "w1"))
	h.call(1, "conv.open", map[string]any{"conv": "w2", "cwd": "/w2", "slot": "fg", "fence": 2})
	h.mu.Lock()
	before := len(h.client(1).msgs)
	h.mu.Unlock()
	// 假定上一份带槽位的条目仍在途，客户端切换后会丢弃它。
	h.call(1, "conv.detach_slot", map[string]any{"conv": "w1"})
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.client(1).msgs[before:] {
		if m["conv"] == "w1" && m["type"] == "conv.items" && m["full"] == true && m["slot"] == nil && m["fence"] == nil {
			b, _ := json.Marshal(m["items"])
			if strings.Contains(string(b), "历史答复") {
				return
			}
		}
	}
	t.Fatal("未收到无槽位的完整历史")
}

func TestDetachSlotFlushesSuppressedHistoryAndAllowsSilentWake(t *testing.T) {
	t.Run("loading_history_suppressed_then_detach_slot", func(t *testing.T) {
		h := newHarness(t)
		releaseF1 := make(chan struct{})
		f1Entered := make(chan struct{})
		h.m.deps.Store.History = func(req HistoryRequest) (HistoryResult, error) {
			if req.File == "/f1.jsonl" {
				close(f1Entered)
				<-releaseF1
				return HistoryResult{
					Events: []HistoryEvent{
						histUser("u1", "问题 1"),
						histAnswer("a1", "历史完整回答"),
					},
				}, nil
			}
			return HistoryResult{
				Events: []HistoryEvent{
					histUser("u2", "问题 2"),
					histAnswer("a2", "回答 2"),
				},
			}, nil
		}

		h.call(1, "conv.open", map[string]any{
			"conv": "w1", "session": "s1", "file": "/f1.jsonl", "cwd": "/w",
			"slot": "fg", "fence": 1,
		})
		<-f1Entered

		h.call(1, "conv.open", map[string]any{
			"conv": "w2", "session": "s2", "file": "/f2.jsonl", "cwd": "/w",
			"slot": "fg", "fence": 2,
		})
		c2 := h.conv(1, "w2")
		waitLoaded(t, h, c2)

		h.mu.Lock()
		msgsAfterW2 := len(h.client(1).msgs)
		h.mu.Unlock()

		// 放行 w1 历史读取；因仍绑在过期 fg/fence=1 上，其完成态与历史条目此时应被拦截。
		c1 := h.conv(1, "w1")
		close(releaseF1)
		waitFor(t, "w1 历史回调完成", func() bool {
			done, err := c1.Call(func() (any, error) {
				return !c1.loadingHistory, nil
			})
			return err == nil && done == true
		})

		h.mu.Lock()
		for _, m := range h.client(1).msgs[msgsAfterW2:] {
			if m["conv"] == "w1" {
				h.mu.Unlock()
				t.Fatalf("fenced w1 should not flush before conv.detach_slot: %v", m)
			}
		}
		beforeDetach := len(h.client(1).msgs)
		h.mu.Unlock()

		// conv.detach_slot 解除槽位绑定后，c.Call 立即 flush，补发 loading_history:false 与全部历史条目（无 slot/fence）。
		h.call(1, "conv.detach_slot", map[string]any{"conv": "w1"})

		h.mu.Lock()
		afterDetach := append([]map[string]any(nil), h.client(1).msgs[beforeDetach:]...)
		h.mu.Unlock()

		var sawLoadingDone, sawFullItems bool
		for _, m := range afterDetach {
			if m["conv"] != "w1" {
				continue
			}
			if _, hasSlot := m["slot"]; hasSlot {
				t.Fatalf("detached w1 frame still carried slot: %v", m)
			}
			if _, hasFence := m["fence"]; hasFence {
				t.Fatalf("detached w1 frame still carried fence: %v", m)
			}
			switch m["type"] {
			case "conv.state":
				if m["loading_history"] == false {
					sawLoadingDone = true
				}
			case "conv.items":
				items, _ := m["items"].([]any)
				b, _ := json.Marshal(m)
				if len(items) == 2 && strings.Contains(string(b), "历史完整回答") {
					sawFullItems = true
				}
			}
		}
		if !sawLoadingDone || !sawFullItems {
			t.Fatalf("conv.detach_slot did not flush loading_history:false and history items: loadingDone=%v items=%v msgs=%v",
				sawLoadingDone, sawFullItems, afterDetach)
		}
	})

	t.Run("silent_open_detach_slot_then_wake", func(t *testing.T) {
		h := newHarness(t)
		h.m.deps.Store.History = func(req HistoryRequest) (HistoryResult, error) {
			return HistoryResult{
				Events: []HistoryEvent{
					histUser("u1", "静默问"),
					histAnswer("a1", "静默历史回答"),
				},
			}, nil
		}

		h.call(1, "conv.open", map[string]any{
			"conv": "w1", "session": "s1", "file": "/f1.jsonl", "cwd": "/w",
			"slot": "fg", "fence": 1,
			"options": map[string]any{"silent": true},
		})
		c1 := h.conv(1, "w1")
		waitFor(t, "w1 历史加载完成", func() bool {
			done, err := c1.Call(func() (any, error) {
				return !c1.loadingHistory, nil
			})
			return err == nil && done == true
		})

		h.call(1, "conv.detach_slot", map[string]any{"conv": "w1"})
		h.call(1, "conv.open", map[string]any{"conv": "w2", "cwd": "/w2", "slot": "fg", "fence": 2})

		h.mu.Lock()
		beforeWake := len(h.client(1).msgs)
		h.mu.Unlock()

		h.call(1, "conv.options", map[string]any{
			"conv":    "w1",
			"options": map[string]any{"silent": false},
		})

		h.mu.Lock()
		afterWake := append([]map[string]any(nil), h.client(1).msgs[beforeWake:]...)
		h.mu.Unlock()

		var sawFullItems bool
		for _, m := range afterWake {
			if m["conv"] != "w1" {
				continue
			}
			if _, hasSlot := m["slot"]; hasSlot {
				t.Fatalf("woken detached w1 frame carried slot: %v", m)
			}
			if _, hasFence := m["fence"]; hasFence {
				t.Fatalf("woken detached w1 frame carried fence: %v", m)
			}
			if m["type"] == "conv.items" && m["full"] == true {
				b, _ := json.Marshal(m)
				if strings.Contains(string(b), "静默历史回答") {
					sawFullItems = true
				}
			}
		}
		if !sawFullItems {
			t.Fatalf("detached silent w1 did not deliver full conv.items on wake: %v", afterWake)
		}
	})
}

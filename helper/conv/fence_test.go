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

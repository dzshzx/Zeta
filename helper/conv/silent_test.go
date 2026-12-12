package conv

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestSilentClientReceivesZeroStreamingFramesAndResyncsOnWake(t *testing.T) {
	var mu sync.Mutex
	msgsByClient := map[int][]map[string]any{}
	send := func(client int, msg any) {
		b, err := json.Marshal(msg)
		if err != nil {
			return
		}
		var m map[string]any
		if json.Unmarshal(b, &m) == nil {
			mu.Lock()
			msgsByClient[client] = append(msgsByClient[client], m)
			mu.Unlock()
		}
	}
	take := func(client int) []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		out := msgsByClient[client]
		msgsByClient[client] = nil
		return out
	}

	now := time.Unix(1700000000, 0)
	var nowMu sync.Mutex
	deps := Deps{
		PublishDelay: 10 * time.Millisecond,
		Now: func() time.Time {
			nowMu.Lock()
			defer nowMu.Unlock()
			return now
		},
	}
	c := New("c-silent", Spec{Cwd: "/w", Session: "s-silent"}, deps, send)
	defer c.close()

	if err := c.Hold(1, "desk", Options{Away: false, Silent: false}); err != nil {
		t.Fatal(err)
	}
	if err := c.Hold(2, "phone-silent", Options{Away: true, Silent: true}); err != nil {
		t.Fatal(err)
	}
	if err := c.Hold(3, "phone-away", Options{Away: true, Silent: false}); err != nil {
		t.Fatal(err)
	}
	take(1)
	take(2)
	take(3)

	for i := 0; i < 4; i++ {
		nowMu.Lock()
		now = now.Add(200 * time.Millisecond)
		nowMu.Unlock()
		_, _ = c.Call(func() (any, error) {
			c.lastActivity = c.deps.now()
			c.r.ApplyAssistantAt(transcript.Message{
				ID:      "ans-1",
				Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: strings.Repeat("字", i+1)}}},
			}, false, c.deps.now())
			c.flush()
			return nil, nil
		})
	}

	deskMsgs := take(1)
	silentMsgs := take(2)
	awayMsgs := take(3)

	if len(deskMsgs) == 0 {
		t.Fatal("桌面端前台应收到流式推送")
	}
	if len(silentMsgs) != 0 {
		t.Fatalf("息屏静默客户端在纯流式输出期间应收到 0 帧，实际收到 %d 帧: %v", len(silentMsgs), silentMsgs)
	}
	if len(awayMsgs) != 0 {
		t.Fatalf("亮屏退后台客户端在 2 秒节流窗口内不应被桌面端 100ms 输出拖累，实际收到 %d 帧: %v", len(awayMsgs), awayMsgs)
	}

	nowMu.Lock()
	now = now.Add(awayPublishDelay + 100*time.Millisecond)
	nowMu.Unlock()
	_, _ = c.Call(func() (any, error) {
		c.flushAwayClients()
		return nil, nil
	})
	awayAfter2s := take(3)
	if len(awayAfter2s) == 0 {
		t.Fatal("满 2 秒后亮屏退后台客户端应收到节流后的增量更新")
	}
	for _, m := range awayAfter2s {
		if m["full"] == true {
			t.Fatalf("多端混合下 Away 客户端 2 秒到期应发轻量增量而非全量快照: %v", m)
		}
	}
	if got := take(2); len(got) != 0 {
		t.Fatalf("静默客户端不应在 awayFlushClients 时收到流式补推，实际收到: %v", got)
	}

	nowMu.Lock()
	now = now.Add(awayPublishDelay + 100*time.Millisecond)
	nowMu.Unlock()
	_, _ = c.Call(func() (any, error) {
		c.lastActivity = c.deps.now()
		c.r.ApplyAssistantAt(transcript.Message{
			ID:      "ans-natural-2s",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "满两秒同帧自然增量"}}},
		}, false, c.deps.now())
		c.flush()
		return nil, nil
	})
	var naturalState, naturalItems bool
	for _, m := range take(3) {
		if m["type"] == "conv.state" {
			naturalState = true
		}
		if m["type"] == "conv.items" {
			naturalItems = true
		}
	}
	if !naturalState || !naturalItems {
		t.Fatalf("满 2 秒自然 flush 时 Away 客户端应同帧同时收到 conv.state 与 conv.items，实际 state=%v items=%v", naturalState, naturalItems)
	}

	_, _ = c.Call(func() (any, error) {
		c.enqueuePrompt(&prompt.Prompt{RequestID: "req-silent-1", Kind: prompt.KindPermission, ToolName: "Bash"})
		return nil, nil
	})
	promptMsgs := take(2)
	foundPrompt := false
	for _, m := range promptMsgs {
		if m["type"] == "conv.items" {
			t.Fatalf("静默客户端收到等待确认时不应推送 conv.items: %v", m)
		}
		if m["type"] == "conv.state" && m["prompts"] != nil {
			foundPrompt = true
		}
	}
	if !foundPrompt {
		t.Fatalf("静默客户端应即时收到 prompts，实际消息: %v", promptMsgs)
	}

	_, _ = c.Call(func() (any, error) {
		c.busy = true
		c.r.ApplyAssistantAt(transcript.Message{
			ID:      "ans-final",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "最终完整结论"}}},
		}, false, c.deps.now())
		c.endTurn(outcomeDone)
		return nil, nil
	})
	finishMsgs := take(2)
	foundTurnAnswer := false
	for _, m := range finishMsgs {
		if m["type"] == "conv.items" {
			t.Fatalf("静默客户端在 turnFinished 时不应推送 conv.items: %v", m)
		}
		if m["type"] == "conv.turn" && m["phase"] == "finished" {
			if ans, _ := m["answer"].(string); strings.Contains(ans, "最终完整结论") {
				foundTurnAnswer = true
			}
		}
	}
	if !foundTurnAnswer {
		t.Fatalf("静默客户端应收到附带最终回答的 conv.turn(finished)，实际消息: %v", finishMsgs)
	}

	_, _ = c.Call(func() (any, error) {
		opts := Options{Away: false, Silent: false}
		_, err := handlers["conv.options"](c, 2, request{Options: &opts})
		return nil, err
	})
	wakeMsgs := take(2)
	var hasStateDelta, hasItemsWithAnswer bool
	for _, m := range wakeMsgs {
		if m["type"] == "conv.state" {
			hasStateDelta = true
		}
		if m["type"] == "conv.items" {
			b, _ := json.Marshal(m)
			if strings.Contains(string(b), "最终完整结论") {
				hasItemsWithAnswer = true
			}
		}
	}
	if !hasStateDelta || !hasItemsWithAnswer {
		t.Fatalf("退出静默后应按独立游标补齐状态与最终回答条目，实际消息: %v", wakeMsgs)
	}
}

func TestSwarmIdlePollingStopsWhenAllHoldersAwayAndWakesOnReturn(t *testing.T) {
	synctest.Test(t, testSwarmIdlePollingAway)
}

func testSwarmIdlePollingAway(t *testing.T) {
	var reads atomic.Int32
	after := func(d time.Duration) int32 {
		synctest.Wait()
		before := reads.Load()
		time.Sleep(d)
		synctest.Wait()
		return reads.Load() - before
	}
	deps := Deps{
		Poll: PollConfig{Swarm: time.Minute, SwarmIdle: time.Minute},
		Harnesses: map[string]*Harness{
			"agy": {
				Swarm: func(string) *sessionproto.SwarmSnapshot {
					reads.Add(1)
					return &sessionproto.SwarmSnapshot{
						Title:        "Swarm",
						WorkingCount: 0,
						Members:      []sessionproto.SwarmMemberDetail{{Name: "w1", Role: "worker", Status: "waiting"}},
					}
				},
			},
		},
	}
	c := New("c-swarm-away", Spec{Cwd: "/w", Harness: "agy", Session: "s-sw"}, deps, func(int, any) {})
	defer c.close()

	if err := c.Hold(1, "w1", Options{Away: false}); err != nil {
		t.Fatal(err)
	}
	if n := after(time.Hour); n < 2 {
		t.Fatalf("前台一小时只读了 %d 次盘，应按间隔轮询", n)
	}

	_, _ = c.Call(func() (any, error) {
		opts := Options{Away: true}
		_, err := handlers["conv.options"](c, 1, request{Options: &opts})
		return nil, err
	})
	if n := after(time.Hour); n != 0 {
		t.Fatalf("全员退后台且无活跃成员期间又读了 %d 次盘", n)
	}

	before := reads.Load()
	_, _ = c.Call(func() (any, error) {
		opts := Options{Away: false}
		_, err := handlers["conv.options"](c, 1, request{Options: &opts})
		return nil, err
	})
	synctest.Wait()
	if reads.Load() == before {
		t.Fatal("切回前台后应立即唤醒 swarm 刷新")
	}
	if n := after(time.Hour); n < 2 {
		t.Fatalf("切回前台一小时只读了 %d 次盘，应恢复轮询", n)
	}
}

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

// TestSilentClientReceivesZeroStreamingFramesAndResyncsOnWake 验证桌面端前台流式输出期间：
// 1. 息屏静默客户端收到的过程帧（conv.items 与非关键 conv.state）为 0；
// 2. prompts 与附带最终回答的 conv.turn(finished) 即时送达；
// 3. 退出静默后补发整份快照，条目与状态完全对齐；
// 4. 亮屏退后台客户端在桌面端前台 100ms 持续输出时保持独立 2s 节流，不受桌面端拖累。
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

	// 客户端 1：桌面端前台；客户端 2：手机息屏静默；客户端 3：手机亮屏退后台（超级岛）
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

	// 桌面端前台持续产生多次 100ms 级流式输出与 last_activity 变化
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

	// 推进时钟满 2 秒：亮屏退后台客户端按独立游标收到轻量增量（full!=true），息屏静默客户端仍为 0 帧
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

	// 再推进时钟满 2 秒并自然 flush：同帧既有 conv.state（last_activity）又有 conv.items 变更，Away 客户端须同帧两者均收到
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

	// 触发等待用户确认：静默客户端必须即时收到 prompts，且不夹带 conv.items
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

	// 结束本轮：静默客户端不收 conv.items，但收到带最终回答的 conv.turn(finished)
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

	// 亮屏退出静默：按单客户端独立游标补齐增量，条目与状态完全对齐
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

// TestSwarmIdlePollingStopsWhenAllHoldersAwayAndWakesOnReturn 验证无活跃 swarm 成员且全员退后台时停止磁盘轮询，
// 客户端切回前台时立即恢复轮询并异步刷新。
func TestSwarmIdlePollingStopsWhenAllHoldersAwayAndWakesOnReturn(t *testing.T) {
	synctest.Test(t, testSwarmIdlePollingAway)
}

func testSwarmIdlePollingAway(t *testing.T) {
	var reads atomic.Int32
	// after 让时间走过 d，返回这期间读了几次盘。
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

	// 切为 Away=true：无活跃成员时应停止轮询
	_, _ = c.Call(func() (any, error) {
		opts := Options{Away: true}
		_, err := handlers["conv.options"](c, 1, request{Options: &opts})
		return nil, err
	})
	if n := after(time.Hour); n != 0 {
		t.Fatalf("全员退后台且无活跃成员期间又读了 %d 次盘", n)
	}

	// 切回前台：立即唤醒异步读盘并恢复轮询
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

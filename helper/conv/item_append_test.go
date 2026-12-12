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
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

func streamDelta(kind, text, thinking string) *struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Thinking string `json:"thinking"`
} {
	return &struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
	}{Type: kind, Text: text, Thinking: thinking}
}

// TestItemAppendProtocolAndBackwardCompat 验证流式长回答、中间说明和工作组折叠思考使用 append 增量消除 O(N^2) 重传，
// 同时未声明 item_append 的旧客户端仍照旧收到完整替换，且同窗口出现非纯追加修改时自动回退完整替换不漏更。
func TestItemAppendProtocolAndBackwardCompat(t *testing.T) {
	var mu sync.Mutex
	var rawNew, rawLegacy [][]byte
	send := func(client int, msg any) {
		b, _ := json.Marshal(msg)
		var hdr struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(b, &hdr) != nil || hdr.Type != "conv.items" {
			return
		}
		mu.Lock()
		if client == 1 {
			rawNew = append(rawNew, b)
		} else if client == 2 {
			rawLegacy = append(rawLegacy, b)
		}
		mu.Unlock()
	}

	c := New("c1", Spec{Cwd: "/w"}, Deps{PublishDelay: 2 * time.Millisecond}, send)
	defer c.close()

	if err := c.Hold(1, "w1", Options{ItemAppend: true}); err != nil {
		t.Fatal(err)
	}
	if err := c.Hold(2, "w1", Options{ItemAppend: false}); err != nil {
		t.Fatal(err)
	}

	// 1. 流式 40 块长回答（每块 100 字节，累计 4000 字节）
	chunk := strings.Repeat("a", 100)
	_, _ = c.Call(func() (any, error) {
		c.r.ApplyStream(transcript.StreamEvent{Type: "message_start", Message: &transcript.Message{ID: "m1"}}, 1000)
		idx := 0
		c.r.ApplyStream(transcript.StreamEvent{Type: "content_block_start", Index: &idx, ContentBlock: &transcript.Block{Type: "text"}}, 1000)
		return nil, nil
	})
	mu.Lock()
	rawNew, rawLegacy = nil, nil
	mu.Unlock()

	for range 40 {
		_, _ = c.Call(func() (any, error) {
			idx := 0
			c.r.ApplyStream(transcript.StreamEvent{
				Type:  "content_block_delta",
				Index: &idx,
				Delta: streamDelta("text_delta", chunk, ""),
			}, 1100)
			return nil, nil
		})
	}

	mu.Lock()
	newBytes, legacyBytes := 0, 0
	for _, b := range rawNew {
		newBytes += len(b)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if m["append"] == nil {
			mu.Unlock()
			t.Fatalf("声明 item_append 的客户端应收到 append 增量：%s", b)
		}
	}
	for _, b := range rawLegacy {
		legacyBytes += len(b)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if m["append"] != nil {
			mu.Unlock()
			t.Fatalf("旧客户端不应收到 append 增量：%s", b)
		}
	}
	mu.Unlock()

	t.Logf("40 块 x 100B 流式长回答 conv.items 总字节：item_append=%d B vs legacy=%d B (下降 %.1f%%)",
		newBytes, legacyBytes, float64(legacyBytes-newBytes)*100/float64(legacyBytes))
	if newBytes*5 >= legacyBytes {
		t.Fatalf("append 增量体积未显著下降：new=%d legacy=%d", newBytes, legacyBytes)
	}

	// 2. content_block_stop（Streaming 变为 false）必须自动回退完整替换
	mu.Lock()
	rawNew = nil
	mu.Unlock()
	_, _ = c.Call(func() (any, error) {
		idx := 0
		c.r.ApplyStream(transcript.StreamEvent{Type: "content_block_stop", Index: &idx}, 1200)
		return nil, nil
	})
	mu.Lock()
	if len(rawNew) != 1 || strings.Contains(string(rawNew[0]), `"append"`) {
		t.Fatalf("stopBlock 后应回退完整替换：%s", rawNew)
	}
	mu.Unlock()

	// 3. 工作组：已有工具步骤 + 折叠思考追加 -> append 只发新增字，不重发前序工具步骤
	_, _ = c.Call(func() (any, error) {
		c.r.ApplyStream(transcript.StreamEvent{Type: "message_start", Message: &transcript.Message{ID: "m2"}}, 2000)
		i0, i1 := 0, 1
		c.r.ApplyStream(transcript.StreamEvent{Type: "content_block_start", Index: &i0, ContentBlock: &transcript.Block{Type: "tool_use", ID: "t1", Name: "Bash"}}, 2000)
		c.r.ApplyStream(transcript.StreamEvent{Type: "content_block_start", Index: &i1, ContentBlock: &transcript.Block{Type: "thinking", Fold: true}}, 2000)
		return nil, nil
	})
	mu.Lock()
	rawNew = nil
	mu.Unlock()
	_, _ = c.Call(func() (any, error) {
		i1 := 1
		c.r.ApplyStream(transcript.StreamEvent{
			Type:  "content_block_delta",
			Index: &i1,
			Delta: streamDelta("thinking_delta", "", "分析中"),
		}, 2100)
		return nil, nil
	})
	mu.Lock()
	if len(rawNew) != 1 || !strings.Contains(string(rawNew[0]), `"step_id":"m2:1"`) || !strings.Contains(string(rawNew[0]), `"text":"分析中"`) {
		t.Fatalf("工作组折叠思考应发带 step_id 的 append：%s", rawNew)
	}
	rawNew = nil
	mu.Unlock()

	// 4. 同一个 flush 窗口里同时改了工具结果与折叠思考 -> rev 增量 > appendRev 增量，必须回退完整替换不漏工具结果
	_, _ = c.Call(func() (any, error) {
		c.r.ApplyUser(transcript.Message{
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "tool_result", ToolUseID: "t1", Content: transcript.Content{Text: "DONE"}}}},
		}, false, transcript.UserOptions{At: 2200})
		i1 := 1
		c.r.ApplyStream(transcript.StreamEvent{
			Type:  "content_block_delta",
			Index: &i1,
			Delta: streamDelta("thinking_delta", "", "继续"),
		}, 2200)
		return nil, nil
	})
	mu.Lock()
	if len(rawNew) != 1 || strings.Contains(string(rawNew[0]), `"append"`) || !strings.Contains(string(rawNew[0]), `"DONE"`) {
		t.Fatalf("混合修改应回退完整替换并包含工具结果：%s", rawNew)
	}
	mu.Unlock()
}

// TestAwayPausesLiveUsagePollAndKeepsPromptsImmediate 验证所有持有者 Away 时暂停 live_usage 轮询、
// 切回前台恢复轮询，且等待用户确认在 Away 时依然零延迟立即推出。
func TestAwayPausesLiveUsagePollAndKeepsPromptsImmediate(t *testing.T) {
	synctest.Test(t, testAwayLiveUsageAndPrompts)
}

func testAwayLiveUsageAndPrompts(t *testing.T) {
	var liveCalls atomic.Int32
	var mu sync.Mutex
	var sent strings.Builder
	// pushed 在不让时间走动的前提下看 text 推出去没有：等各 goroutine 都停下，延时推出的这时还没到点。
	pushed := func(text string) bool {
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(sent.String(), text)
	}
	polled := func(d time.Duration) int32 {
		synctest.Wait()
		before := liveCalls.Load()
		time.Sleep(d)
		synctest.Wait()
		return liveCalls.Load() - before
	}
	deps := Deps{
		Poll: PollConfig{LiveUsage: time.Minute},
		Harnesses: map[string]*Harness{
			"agy": {LiveUsage: func(string) *usage.ExternalUsage { liveCalls.Add(1); return nil }},
		},
	}
	c := New("c-away", Spec{Cwd: "/w", Harness: "agy", Session: "s1"}, deps, func(_ int, msg any) {
		b, _ := json.Marshal(msg)
		mu.Lock()
		defer mu.Unlock()
		sent.Write(b)
	})
	defer c.close()
	setAway := func(away bool) {
		c.do(func() { _, _ = handlers["conv.options"](c, 1, request{Options: &Options{Away: away}}) })
	}

	if err := c.Hold(1, "w1", Options{Away: false}); err != nil {
		t.Fatal(err)
	}
	c.do(func() {
		c.busy = true
		c.syncLiveUsagePoll()
	})
	if n := polled(time.Hour); n < 2 {
		t.Fatalf("前台一小时只轮询了 %d 次 live_usage", n)
	}

	setAway(true)
	synctest.Wait()
	v, err := c.Call(func() (any, error) {
		_, enabled := c.liveUsagePollInterval()
		return enabled || c.liveUsage.timer != nil, nil
	})
	if err != nil || v != false {
		t.Fatalf("切到后台后仍安排了用量轮询：%v %v", v, err)
	}
	if n := polled(time.Hour); n != 0 {
		t.Fatalf("全部持有者 Away 时又轮询了 %d 次 live_usage", n)
	}

	// Away 时收到等待用户确认：必须立即 flush（不等 awayPublishDelay）
	c.do(func() {
		c.enqueuePrompt(&prompt.Prompt{RequestID: "req-away-1", Kind: prompt.KindPermission, ToolName: "Bash"})
	})
	if !pushed("req-away-1") {
		t.Fatal("Away 时等待确认未立即推出")
	}

	// Away 时产生流式脏数据（挂在 awayPublishDelay 上），切回前台须零延迟冲刷推出并恢复 live_usage 轮询
	c.do(func() {
		c.r.AddUser("后台攒下的字", nil, nil, "")
		c.changed()
	})
	if pushed("后台攒下的字") {
		t.Fatal("Away 时条目应攒着，不该立即推出")
	}
	setAway(false)
	if !pushed("后台攒下的字") {
		t.Fatal("切回前台后未立即冲刷后台攒下的脏条目")
	}
	if n := polled(time.Hour); n < 2 {
		t.Fatalf("切回前台一小时只轮询了 %d 次 live_usage", n)
	}
}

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

func TestItemAppendProtocol(t *testing.T) {
	var mu sync.Mutex
	var rawNew [][]byte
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
		}
		mu.Unlock()
	}

	c := New("c1", Spec{Cwd: "/w"}, Deps{PublishDelay: 2 * time.Millisecond}, send)
	defer c.close()

	if err := c.Hold(1, "w1", Options{}); err != nil {
		t.Fatal(err)
	}

	chunk := strings.Repeat("a", 100)
	_, _ = c.Call(func() (any, error) {
		c.r.ApplyStream(transcript.StreamEvent{Type: "message_start", Message: &transcript.Message{ID: "m1"}}, 1000)
		idx := 0
		c.r.ApplyStream(transcript.StreamEvent{Type: "content_block_start", Index: &idx, ContentBlock: &transcript.Block{Type: "text"}}, 1000)
		return nil, nil
	})
	mu.Lock()
	rawNew = nil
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
	newBytes := 0
	for _, b := range rawNew {
		newBytes += len(b)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if m["append"] == nil {
			mu.Unlock()
			t.Fatalf("客户端应收到 append 增量：%s", b)
		}
	}
	mu.Unlock()
	if newBytes == 0 || newBytes*5 >= len(chunk)*40*41/2 {
		t.Fatalf("流式追加体积异常：%d", newBytes)
	}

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

func TestAwayPausesLiveUsagePollAndKeepsPromptsImmediate(t *testing.T) {
	synctest.Test(t, testAwayLiveUsageAndPrompts)
}

func testAwayLiveUsageAndPrompts(t *testing.T) {
	var liveCalls atomic.Int32
	var mu sync.Mutex
	var sent strings.Builder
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
			"agy": {LiveUsage: func(string) *usage.LedgerSnapshot { liveCalls.Add(1); return nil }},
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

	c.do(func() {
		c.enqueuePrompt(&prompt.Prompt{RequestID: "req-away-1", Kind: prompt.KindPermission, ToolName: "Bash"})
	})
	if !pushed("req-away-1") {
		t.Fatal("Away 时等待确认未立即推出")
	}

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

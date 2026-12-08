package conv

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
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
	liveCalls := make(chan struct{}, 8)
	promptPushed := make(chan struct{}, 4)
	itemPushed := make(chan struct{}, 4)
	send := func(_ int, msg any) {
		b, _ := json.Marshal(msg)
		if strings.Contains(string(b), `"req-away-1"`) {
			select {
			case promptPushed <- struct{}{}:
			default:
			}
		}
		if strings.Contains(string(b), `"后台攒下的字"`) {
			select {
			case itemPushed <- struct{}{}:
			default:
			}
		}
	}
	deps := Deps{
		Poll: PollConfig{LiveUsage: 30 * time.Millisecond},
		Harnesses: map[string]*Harness{
			"agy": {
				LiveUsage: func(string) *usage.ExternalUsage {
					select {
					case liveCalls <- struct{}{}:
					default:
					}
					return nil
				},
			},
		},
	}
	c := New("c-away", Spec{Cwd: "/w", Harness: "agy", Session: "s1"}, deps, send)
	defer c.close()

	if err := c.Hold(1, "w1", Options{Away: false}); err != nil {
		t.Fatal(err)
	}
	_, _ = c.Call(func() (any, error) {
		c.busy = true
		c.syncLiveUsagePoll()
		return nil, nil
	})

	// 前台时 live_usage 轮询正常触发
	select {
	case <-liveCalls:
	case <-time.After(time.Second):
		t.Fatal("前台未触发 live_usage 轮询")
	}

	// 切换为 Away=true：轮询停止
	_, _ = c.Call(func() (any, error) {
		opts := Options{Away: true}
		_, err := handlers["conv.options"](c, 1, request{Options: &opts})
		return nil, err
	})
	_, _ = c.Call(func() (any, error) {
		if _, ok := c.liveUsagePollInterval(); ok {
			t.Fatal("全部持有者 Away 时应暂停 live_usage 轮询")
		}
		return nil, nil
	})

	// Away 时收到等待用户确认：必须立即 flush（不等 2 秒 awayPublishDelay）
	c.do(func() {
		c.enqueuePrompt(&prompt.Prompt{RequestID: "req-away-1", Kind: prompt.KindPermission, ToolName: "Bash"})
	})
	select {
	case <-promptPushed:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Away 时等待确认未立即推出")
	}

	// Away 时产生流式脏数据（挂在 2s awayPublishDelay 上），切回前台 Away=false 须零延迟冲刷推出并恢复 live_usage 轮询
	c.do(func() {
		c.r.AddUser("后台攒下的字", nil, nil, "")
		c.changed()
	})
	for len(liveCalls) > 0 {
		<-liveCalls
	}
	c.do(func() {
		opts := Options{Away: false}
		_, _ = handlers["conv.options"](c, 1, request{Options: &opts})
	})
	select {
	case <-itemPushed:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("切回前台后未立即冲刷后台攒下的脏条目")
	}
	select {
	case <-liveCalls:
	case <-time.After(time.Second):
		t.Fatal("切回前台后未恢复 live_usage 轮询")
	}
}

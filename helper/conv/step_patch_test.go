package conv

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/transcript"
)

func applyWireStepPatch(t *testing.T, cur []map[string]any, rawMsg []byte) []map[string]any {
	t.Helper()
	var msg struct {
		Full      bool             `json:"full"`
		At        int              `json:"at"`
		Remove    int              `json:"remove"`
		Items     []map[string]any `json:"items"`
		StepPatch *struct {
			ID      string `json:"id"`
			Updates []struct {
				Index int            `json:"index"`
				Step  map[string]any `json:"step"`
			} `json:"updates"`
			Append []map[string]any `json:"append"`
		} `json:"step_patch"`
	}
	if err := json.Unmarshal(rawMsg, &msg); err != nil {
		t.Fatalf("unmarshal conv.items: %v", err)
	}
	if msg.Full {
		return msg.Items
	}
	if msg.StepPatch != nil {
		if msg.At < 0 || msg.At >= len(cur) || cur[msg.At]["id"] != msg.StepPatch.ID {
			t.Fatalf("invalid step_patch target at=%d id=%q list=%+v", msg.At, msg.StepPatch.ID, cur)
		}
		rawSteps, _ := cur[msg.At]["steps"].([]any)
		steps := slices.Clone(rawSteps)
		for _, u := range msg.StepPatch.Updates {
			if u.Index < 0 || u.Index >= len(steps) {
				t.Fatalf("step_patch update index out of range: %d len=%d", u.Index, len(steps))
			}
			steps[u.Index] = u.Step
		}
		for _, a := range msg.StepPatch.Append {
			steps = append(steps, a)
		}
		cur[msg.At]["steps"] = steps
		return cur
	}
	return slices.Replace(cur, msg.At, msg.At+msg.Remove, msg.Items...)
}

// TestWorkGroupStepPatchLinearPayload 验证 40 步大参数工作组开启 lean_steps + step_patch 后：
// 总推送体积接近线性增长而非平方级，同窗口内完成+追加合并为单条 step_patch，toThought 删步安全回退整条替换，
// 且旧客户端（options 全关）保持 100% 兼容。
func TestWorkGroupStepPatchLinearPayload(t *testing.T) {
	var mu sync.Mutex
	var rawLean, rawLegacy [][]byte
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
			rawLean = append(rawLean, b)
		} else if client == 2 {
			rawLegacy = append(rawLegacy, b)
		}
		mu.Unlock()
	}

	c := New("c-patch", Spec{Cwd: "/w"}, Deps{PublishDelay: 2 * time.Millisecond}, send)
	defer c.close()

	if err := c.Hold(1, "w1", Options{ImageRefs: true, ItemAppend: true, LeanSteps: true, StepPatch: true}); err != nil {
		t.Fatal(err)
	}
	if err := c.Hold(2, "w1", Options{}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	rawLean, rawLegacy = nil, nil
	mu.Unlock()

	content := strings.Repeat("line of file content\n", 150) // ~3 KB per Write input
	const stepCount = 40
	for i := range stepCount {
		stepID := fmt.Sprintf("tu-%d", i)
		msgID := fmt.Sprintf("msg-%d", i)
		inJSON, _ := json.Marshal(map[string]any{
			"file_path": fmt.Sprintf("/w/f%d.txt", i),
			"content":   content,
		})
		_, _ = c.Call(func() (any, error) {
			c.r.ApplyAssistant(transcript.Message{
				ID: msgID,
				Content: transcript.Content{Blocks: []transcript.Block{{
					Type:  "tool_use",
					ID:    stepID,
					Name:  "Write",
					Input: inJSON,
				}}},
			}, false)
			return nil, nil
		})
		_, _ = c.Call(func() (any, error) {
			c.r.ApplyUser(transcript.Message{
				Content: transcript.Content{Blocks: []transcript.Block{{
					Type:      "tool_result",
					ToolUseID: stepID,
					Content:   transcript.Content{Text: "ok"},
				}}},
			}, false, transcript.UserOptions{})
			return nil, nil
		})
	}

	mu.Lock()
	leanMsgs := slices.Clone(rawLean)
	legacyMsgs := slices.Clone(rawLegacy)
	mu.Unlock()

	var leanBytes, legacyBytes, stepPatchCount int
	var reconstructed []map[string]any
	for _, b := range leanMsgs {
		leanBytes += len(b)
		if strings.Contains(string(b), `"step_patch"`) {
			stepPatchCount++
		}
		reconstructed = applyWireStepPatch(t, reconstructed, b)
	}
	for _, b := range legacyMsgs {
		legacyBytes += len(b)
		var hdr struct {
			StepPatch any `json:"step_patch"`
		}
		_ = json.Unmarshal(b, &hdr)
		if hdr.StepPatch != nil {
			t.Fatalf("legacy client must not receive step_patch: %s", b)
		}
	}

	t.Logf("40-step Write workgroup conv.items: lean+step_patch=%d B vs legacy=%d B (reduction=%.1f%%, step_patch=%d)",
		leanBytes, legacyBytes, float64(legacyBytes-leanBytes)*100/float64(legacyBytes), stepPatchCount)

	if stepPatchCount < 35 {
		t.Fatalf("expected >=35 step_patch updates across 40 steps, got %d", stepPatchCount)
	}
	if leanBytes*8 >= legacyBytes {
		t.Fatalf("expected linear lean+step_patch payload << quadratic legacy: lean=%d legacy=%d", leanBytes, legacyBytes)
	}
	if len(reconstructed) != 1 {
		t.Fatalf("reconstructed items len = %d, want 1", len(reconstructed))
	}
	steps, _ := reconstructed[0]["steps"].([]any)
	if len(steps) != stepCount {
		t.Fatalf("reconstructed steps len = %d, want %d", len(steps), stepCount)
	}
	for i, rawStep := range steps {
		m := rawStep.(map[string]any)
		if m["input"] != nil {
			t.Fatalf("step %d should omit full input under lean_steps: %v", i, m["input"])
		}
		if m["has_detail"] != true {
			t.Fatalf("step %d should keep has_detail=true under lean_steps: %v", i, m["has_detail"])
		}
	}
}

func TestStepPatchCoalescedWindowAndToThoughtFallback(t *testing.T) {
	var mu sync.Mutex
	var rawLean [][]byte
	send := func(client int, msg any) {
		b, _ := json.Marshal(msg)
		var hdr struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(b, &hdr) == nil && hdr.Type == "conv.items" && client == 1 {
			mu.Lock()
			rawLean = append(rawLean, b)
			mu.Unlock()
		}
	}

	c := New("c-coal", Spec{Cwd: "/w"}, Deps{PublishDelay: 2 * time.Millisecond}, send)
	defer c.close()
	if err := c.Hold(1, "w1", Options{ItemAppend: true, LeanSteps: true, StepPatch: true}); err != nil {
		t.Fatal(err)
	}

	// 初始化 2 个步骤的工作组（步数 >= 2 以便下一步同窗变更走 step_patch）。
	_, _ = c.Call(func() (any, error) {
		c.r.ApplyAssistant(transcript.Message{ID: "m1", Content: transcript.Content{Blocks: []transcript.Block{
			{Type: "tool_use", ID: "t1", Name: "Bash", Input: json.RawMessage(`{"command":"echo 1"}`)},
			{Type: "tool_use", ID: "t2", Name: "Bash", Input: json.RawMessage(`{"command":"echo 2"}`)},
		}}}, false)
		return nil, nil
	})
	mu.Lock()
	rawLean = nil
	mu.Unlock()

	// 同一个 Call / flush 窗口内：t2 完成且新增 t3 -> 合并为一条同时包含 updates 与 append 的 step_patch。
	_, _ = c.Call(func() (any, error) {
		c.r.ApplyUser(transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{
			{Type: "tool_result", ToolUseID: "t2", Content: transcript.Content{Text: "done"}},
		}}}, false, transcript.UserOptions{})
		c.r.ApplyAssistant(transcript.Message{ID: "m2", Content: transcript.Content{Blocks: []transcript.Block{
			{Type: "tool_use", ID: "t3", Name: "Bash", Input: json.RawMessage(`{"command":"echo 3"}`)},
		}}}, false)
		return nil, nil
	})

	mu.Lock()
	if len(rawLean) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 coalesced message, got %d", len(rawLean))
	}
	var merged struct {
		StepPatch *struct {
			Updates []struct {
				Index int `json:"index"`
			} `json:"updates"`
			Append []struct {
				ID string `json:"id"`
			} `json:"append"`
		} `json:"step_patch"`
	}
	if err := json.Unmarshal(rawLean[0], &merged); err != nil {
		mu.Unlock()
		t.Fatal(err)
	}
	if merged.StepPatch == nil || len(merged.StepPatch.Updates) != 1 || merged.StepPatch.Updates[0].Index != 1 ||
		len(merged.StepPatch.Append) != 1 || merged.StepPatch.Append[0].ID != "t3" {
		mu.Unlock()
		t.Fatalf("unexpected coalesced patch: %s", rawLean[0])
	}
	rawLean = nil
	mu.Unlock()

	// 非折叠 thinking 收到正文触发 toThought 从工作组删步时，不能误发 step_patch，应回退完整替换。
	_, _ = c.Call(func() (any, error) {
		idx := 0
		c.r.ApplyStream(transcript.StreamEvent{Type: "message_start", Message: &transcript.Message{ID: "m3"}}, 2000)
		c.r.ApplyStream(transcript.StreamEvent{Type: "content_block_start", Index: &idx, ContentBlock: &transcript.Block{Type: "thinking"}}, 2000)
		return nil, nil
	})
	mu.Lock()
	rawLean = nil
	mu.Unlock()

	_, _ = c.Call(func() (any, error) {
		idx := 0
		c.r.ApplyStream(transcript.StreamEvent{
			Type:  "content_block_delta",
			Index: &idx,
			Delta: &struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			}{Type: "thinking_delta", Thinking: "let me check"},
		}, 2100)
		return nil, nil
	})
	mu.Lock()
	defer mu.Unlock()
	if len(rawLean) != 1 {
		t.Fatalf("expected 1 fallback splice after toThought, got %d", len(rawLean))
	}
	if strings.Contains(string(rawLean[0]), `"step_patch"`) {
		t.Fatalf("toThought step deletion must fall back to splice, got %s", rawLean[0])
	}
}

func TestLeanPromptsAndConvToolDetailRPC(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{
		"conv": "w1", "cwd": "/w",
		"options": map[string]any{"lean_steps": true, "step_patch": true, "image_refs": true},
	})
	h.call(1, "conv.send", map[string]any{"conv": "w1", "text": "go"})
	c, l := h.conv(1, "w1"), h.link(0)
	h.feed(c, l, initLine("s-detail"))

	// 打开非精简客户端 2 对比 prompts 与 items 原貌。
	h.call(2, "conv.open", map[string]any{
		"conv": "w1", "session": "s-detail", "cwd": "/w",
		"options": map[string]any{"lean_steps": false, "step_patch": false},
	})

	// 写入主对话步骤（Write + 直连手机工具）与子代理步骤（内存记录）。
	call1, _ := json.Marshal(map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"id": "m1",
			"content": []any{
				map[string]any{"type": "tool_use", "id": "write-1", "name": "Write", "input": map[string]any{"file_path": "/w/main.go", "content": "package main\n"}},
				map[string]any{"type": "tool_use", "id": "phone-1", "name": "mcp__phone__tap", "input": map[string]any{"match": "OK"}},
			},
		},
	})
	h.feed(c, l, string(call1))

	_, _ = c.Call(func() (any, error) {
		c.subagents.log("sub-call-1").t = subagentTranscript{
			fileEvents: []SubagentEvent{{
				Type: "assistant",
				Message: transcript.Message{
					ID: "sa-m1",
					Content: transcript.Content{Blocks: []transcript.Block{{
						Type:  "tool_use",
						ID:    "sub-step-1",
						Name:  "Bash",
						Input: json.RawMessage(`{"command":"uname -a","description":"check os"}`),
					}}},
				},
			}},
		}
		return nil, nil
	})

	// 发送两个权限请求：Write（应省去 Input，保留 has_detail）与直连手机工具（保留紧凑 Input）。
	permWrite, _ := json.Marshal(map[string]any{
		"type": "control_request", "request_id": "perm-write",
		"request": map[string]any{
			"subtype": "can_use_tool", "tool_name": "Write", "tool_use_id": "tu-pw",
			"input": map[string]any{"file_path": "/w/p.txt", "content": "secret plan body"},
		},
	})
	permPhone, _ := json.Marshal(map[string]any{
		"type": "control_request", "request_id": "perm-phone",
		"request": map[string]any{
			"subtype": "can_use_tool", "tool_name": "mcp__phone__tap", "tool_use_id": "tu-pp",
			"input": map[string]any{"match": "同意"},
		},
	})
	h.feed(c, l, string(permWrite), string(permPhone))

	h.mu.Lock()
	c1Prompts := h.client(1).state["prompts"].([]any)
	c2Prompts := h.client(2).state["prompts"].([]any)
	h.mu.Unlock()
	if len(c1Prompts) != 2 || len(c2Prompts) != 2 {
		t.Fatalf("prompts len c1=%d c2=%d, want 2", len(c1Prompts), len(c2Prompts))
	}
	p0Lean := c1Prompts[0].(map[string]any)
	if p0Lean["input"] != nil || p0Lean["has_detail"] != true {
		t.Fatalf("lean write prompt should omit input and keep has_detail=true: %#v", p0Lean)
	}
	p0Full := c2Prompts[0].(map[string]any)
	if p0FullIn, _ := p0Full["input"].(map[string]any); p0FullIn["content"] != "secret plan body" {
		t.Fatalf("legacy client should still receive full prompt input: %#v", p0Full)
	}
	p1Lean := c1Prompts[1].(map[string]any)
	if p1In, _ := p1Lean["input"].(map[string]any); p1In["match"] != "同意" {
		t.Fatalf("direct phone prompt should keep compact input: %#v", p1Lean)
	}

	// 从未 hold 对话的客户端 3（大块连接）调 conv.tool_detail：
	key := h.state(1, "key")
	resMain := h.call(3, "conv.tool_detail", map[string]any{"key": key, "step_id": "write-1"}).(toolDetailReply)
	if resMain.Text != "/w/main.go\n\npackage main\n" {
		t.Fatalf("main step tool_detail = %q", resMain.Text)
	}
	resSub := h.call(3, "conv.tool_detail", map[string]any{"key": key, "step_id": "sub-step-1", "subagent_id": "sub-call-1"}).(toolDetailReply)
	if resSub.Text != "uname -a" {
		t.Fatalf("subagent step tool_detail = %q", resSub.Text)
	}
	resPrompt := h.call(3, "conv.tool_detail", map[string]any{"key": key, "prompt_id": "perm-write"}).(toolDetailReply)
	if resPrompt.Text != "/w/p.txt\n\nsecret plan body" {
		t.Fatalf("prompt tool_detail = %q", resPrompt.Text)
	}

	b, _ := json.Marshal(map[string]any{"key": "missing-key", "step_id": "write-1"})
	var coded codedError
	if _, err := h.m.Request(3, "conv.tool_detail", b); !errors.As(err, &coded) || coded.Code() != "conversation_gone" {
		t.Fatalf("missing key err = %v, want conversation_gone", err)
	}
}

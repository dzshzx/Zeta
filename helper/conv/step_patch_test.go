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

func TestWorkGroupStepPatchLinearPayload(t *testing.T) {
	var mu sync.Mutex
	var rawLean [][]byte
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
		}
		mu.Unlock()
	}

	c := New("c-patch", Spec{Cwd: "/w"}, Deps{PublishDelay: 2 * time.Millisecond}, send)
	defer c.close()

	if err := c.Hold(1, "w1", Options{ImageRefs: true, LeanSteps: true}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	rawLean = nil
	mu.Unlock()

	content := strings.Repeat("line of file content\n", 150)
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
	mu.Unlock()

	var leanBytes, fullBytes, stepPatchCount int
	var reconstructed []map[string]any
	for _, b := range leanMsgs {
		leanBytes += len(b)
		if strings.Contains(string(b), `"step_patch"`) {
			stepPatchCount++
		}
		reconstructed = applyWireStepPatch(t, reconstructed, b)
		full, err := json.Marshal(reconstructed)
		if err != nil {
			t.Fatal(err)
		}
		fullBytes += len(full)
	}

	if stepPatchCount < 35 {
		t.Fatalf("expected >=35 step_patch updates across 40 steps, got %d", stepPatchCount)
	}
	if leanBytes*8 >= fullBytes {
		t.Fatalf("步骤增量 %d，整组重发 %d", leanBytes, fullBytes)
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
	if err := c.Hold(1, "w1", Options{LeanSteps: true}); err != nil {
		t.Fatal(err)
	}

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
		"options": map[string]any{"lean_steps": true, "image_refs": true},
	})
	h.call(1, "conv.send", map[string]any{"conv": "w1", "text": "go"})
	c, l := h.conv(1, "w1"), h.link(0)
	h.feed(c, l, initLine("s-detail"))

	h.call(2, "conv.open", map[string]any{
		"conv": "w1", "session": "s-detail", "cwd": "/w",
		"options": map[string]any{"lean_steps": false, "step_patch": false},
	})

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
		t.Fatalf("full client should still receive full prompt input: %#v", p0Full)
	}
	p1Lean := c1Prompts[1].(map[string]any)
	if p1In, _ := p1Lean["input"].(map[string]any); p1In["match"] != "同意" {
		t.Fatalf("direct phone prompt should keep compact input: %#v", p1Lean)
	}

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

func TestToolStepPrefersExactIDThenLatestAlias(t *testing.T) {
	exact := &transcript.Step{Kind: transcript.StepTool, ID: "a:tool"}
	alias := &transcript.Step{Kind: transcript.StepTool, ID: "tool"}
	list := []*transcript.Item{{Kind: transcript.KindWork, Steps: []*transcript.Step{exact, {Kind: transcript.StepTool, ID: "tool"}, alias}}}
	if got, ok := findWorkToolStep(list, "a", "a:tool"); !ok || got != exact {
		t.Fatal("后面的同名步骤遮住了精确匹配")
	}
	list[0].Steps = list[0].Steps[1:]
	if got, ok := findWorkToolStep(list, "a", "a:tool"); !ok || got != alias {
		t.Fatal("没有回退到最近的无前缀步骤")
	}
	if _, ok := findWorkToolStep(list, "", "a:tool"); ok {
		t.Fatal("主对话只应精确匹配")
	}
}

func TestToolDetailIncludesStrippedResultAndDeferredDiff(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{
		"conv":    "lean",
		"cwd":     "/w",
		"options": map[string]any{"lean_steps": true, "step_patch": true},
	})
	h.call(2, "conv.open", map[string]any{
		"conv":    "full",
		"session": "",
		"cwd":     "/w",
		"options": map[string]any{"lean_steps": false, "step_patch": false},
	})
	// Re-open the same conversation key from client 2 with lean_steps=false so both observe the same core transcript.
	c := h.conv(1, "lean")
	key := h.state(1, "key").(string)
	h.call(2, "conv.close", map[string]any{"conv": "full"})
	h.call(2, "conv.open", map[string]any{
		"conv":    "full",
		"key":     key,
		"cwd":     "/w",
		"options": map[string]any{"lean_steps": false, "step_patch": false},
	})

	h.call(1, "conv.send", map[string]any{"conv": "lean", "text": "go"})
	l := h.link(0)

	bigLines := make([]string, 30)
	for i := range bigLines {
		bigLines[i] = fmt.Sprintf("line-%02d = %s", i+1, strings.Repeat("x", 40))
	}
	bigContent := strings.Join(bigLines, "\n")
	writeCall, _ := json.Marshal(map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"id": "m-write",
			"content": []any{map[string]any{
				"type":  "tool_use",
				"id":    "w-big",
				"name":  "Write",
				"input": map[string]any{"file_path": "/w/big.txt", "content": bigContent},
			}},
		},
	})
	bashDoneOutput := strings.Repeat("stdout line\n", 120)
	bashCalls, _ := json.Marshal(map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"id": "m-bash",
			"content": []any{
				map[string]any{"type": "tool_use", "id": "b-done", "name": "Bash", "input": map[string]any{"command": "echo hi"}},
				map[string]any{"type": "tool_use", "id": "b-run", "name": "Bash", "input": map[string]any{"command": "sleep 9"}},
				map[string]any{"type": "tool_use", "id": "sub-call-1", "name": "Agent", "input": map[string]any{"description": "sub", "prompt": "check"}},
			},
		},
	})
	bashResults, _ := json.Marshal(map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": "w-big", "content": "File created successfully at: /w/big.txt"},
				map[string]any{"type": "tool_result", "tool_use_id": "b-done", "content": bashDoneOutput},
				map[string]any{"type": "tool_result", "tool_use_id": "b-run", "is_error": false, "content": "partial"},
			},
		},
	})
	// Feed w-big + b-done completed, and leave b-run without tool_result? Wait: b-done has Result, w-big has Result+Diff; add a failed step with exit code too.
	failCall := `{"type":"assistant","message":{"id":"m-fail","content":[{"type":"tool_use","id":"b-fail","name":"Bash","input":{"command":"false"}}]}}`
	failRes := `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b-fail","is_error":true,"content":"Exit code 2\nboom"}]}}`

	// Note: in reducer, tool_result finishes b-run unless omitted; keep b-run running by not feeding tool_result for b-run (or partial only if status stays running).
	h.feed(c, l, initLine("s1"), string(writeCall), string(bashCalls), string(bashResults), failCall, failRes)

	_, _ = c.Call(func() (any, error) {
		c.r.ApplyShellAt("<bash-input>false</bash-input>\n<bash-stdout></bash-stdout><bash-exit-code>2</bash-exit-code>", 0)
		c.flush()
		c.subagents.log("sub-call-1").t = subagentTranscript{
			fileEvents: []SubagentEvent{
				{
					Type: "assistant",
					Message: transcript.Message{
						ID: "sa-m1",
						Content: transcript.Content{Blocks: []transcript.Block{
							{Type: "tool_use", ID: "sub-b1", Name: "Bash", Input: json.RawMessage(`{"command":"pwd"}`)},
							{Type: "tool_use", ID: "sub-w1", Name: "Write", Input: json.RawMessage(fmt.Sprintf(`{"file_path":"/w/sub.txt","content":%q}`, bigContent))},
						}},
					},
				},
				{
					Type: "user",
					Message: transcript.Message{
						Content: transcript.Content{Blocks: []transcript.Block{
							{Type: "tool_result", ToolUseID: "sub-b1", Content: transcript.Content{Text: "/w/subcwd\nextra detail"}},
							{Type: "tool_result", ToolUseID: "sub-w1", Content: transcript.Content{Text: "ok"}},
						}},
					},
				},
			},
		}
		return nil, nil
	})

	leanBytes, _ := json.Marshal(h.client(1).items)
	fullBytes, _ := json.Marshal(h.client(2).items)
	if len(leanBytes) >= len(fullBytes)/2 {
		t.Fatalf("expected >=50%% lean payload savings, got lean=%d full=%d", len(leanBytes), len(fullBytes))
	}
	t.Logf("lean_steps payload slimming: full=%dB lean=%dB (%.1f%% smaller)", len(fullBytes), len(leanBytes), 100*float64(len(fullBytes)-len(leanBytes))/float64(len(fullBytes)))

	steps := map[string]map[string]any{}
	var shellStep map[string]any
	for _, it := range h.client(1).items {
		m := it.(map[string]any)
		if m["kind"] != "work" {
			continue
		}
		for _, rawStep := range m["steps"].([]any) {
			sm := rawStep.(map[string]any)
			if sm["result_code"] != nil {
				shellStep = sm
			}
			if id, ok := sm["id"].(string); ok && id != "" {
				steps[id] = sm
			}
		}
	}
	if bDone := steps["b-done"]; bDone["result"] != nil || bDone["result_in_detail"] != true || bDone["has_detail"] != true {
		t.Fatalf("b-done should strip result with result_in_detail & has_detail: %+v", bDone)
	}
	if bFail := steps["b-fail"]; bFail["result"] != nil || bFail["result_in_detail"] != true {
		t.Fatalf("b-fail error text should be stripped to detail: %+v", bFail)
	}
	if shellStep == nil || shellStep["result_code"] != "stepShellNoOutputExit" || shellStep["result"] == nil {
		t.Fatalf("shell step with ResultCode should keep localized short Result: %+v", shellStep)
	}
	wBigDiff := steps["w-big"]["diff"].(map[string]any)
	if wBigDiff["deferred"] != true || wBigDiff["hunks"] != nil || wBigDiff["added"] != float64(30) || wBigDiff["line_count"] != float64(30) {
		t.Fatalf("w-big diff should be deferred with precomputed counts: %+v", wBigDiff)
	}
	if steps["w-big"]["has_detail"] != true || steps["w-big"]["result"] != nil {
		t.Fatalf("w-big step should clear result and set has_detail=true: %+v", steps["w-big"])
	}

	detailBash := h.call(3, "conv.tool_detail", map[string]any{"key": key, "step_id": "b-done"}).(toolDetailReply)
	if !strings.Contains(detailBash.Text, "echo hi") || !strings.Contains(detailBash.Text, bashDoneOutput) {
		t.Fatalf("main tool_detail missing stripped Result: %q", detailBash.Text)
	}

	detailWrite := h.call(3, "conv.tool_detail", map[string]any{"key": key, "step_id": "w-big"}).(toolDetailReply)
	if detailWrite.Diff == nil || detailWrite.Diff.Deferred || len(detailWrite.Diff.Hunks) != 1 || len(detailWrite.Diff.Hunks[0].Lines) != 30 {
		t.Fatalf("main tool_detail should include full non-deferred Diff: %+v", detailWrite.Diff)
	}
	if !strings.Contains(detailWrite.Text, "/w/big.txt") || !strings.Contains(detailWrite.Text, "File created successfully") {
		t.Fatalf("main write tool_detail text = %q", detailWrite.Text)
	}

	detailSubBash := h.call(3, "conv.tool_detail", map[string]any{"key": key, "step_id": "sub-b1", "subagent_id": "sub-call-1"}).(toolDetailReply)
	if !strings.Contains(detailSubBash.Text, "pwd") || !strings.Contains(detailSubBash.Text, "/w/subcwd\nextra detail") {
		t.Fatalf("subagent tool_detail missing stripped Result: %q", detailSubBash.Text)
	}

	detailSubWrite := h.call(3, "conv.tool_detail", map[string]any{"key": key, "step_id": "sub-w1", "subagent_id": "sub-call-1"}).(toolDetailReply)
	if detailSubWrite.Diff == nil || detailSubWrite.Diff.Deferred || len(detailSubWrite.Diff.Hunks) != 1 || len(detailSubWrite.Diff.Hunks[0].Lines) != 30 {
		t.Fatalf("subagent write tool_detail should return full Diff: %+v", detailSubWrite.Diff)
	}
}

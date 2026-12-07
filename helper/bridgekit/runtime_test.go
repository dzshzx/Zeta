package bridgekit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func decodeJSONLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func TestParseInboundUserContent(t *testing.T) {
	blocks, text := ParseInboundUserContent(json.RawMessage(`"hello world"`))
	if len(blocks) != 1 || blocks[0].Kind != "text" || blocks[0].Text != "hello world" || text != "hello world" {
		t.Fatalf("plain parse mismatch: blocks=%+v text=%q", blocks, text)
	}

	raw := json.RawMessage(`[
		{"type":"text","text":"first"},
		{"type":"image","source":{"media_type":"","data":"QUJD"}},
		{"type":"image","source":{"media_type":"image/jpeg","data":""}},
		{"type":"text","text":"second"}
	]`)
	blocks, text = ParseInboundUserContent(raw)
	if len(blocks) != 3 || text != "first\nsecond" {
		t.Fatalf("array parse mismatch: blocks=%+v text=%q", blocks, text)
	}
	if blocks[1].Kind != "image" || blocks[1].MediaType != "image/png" || blocks[1].Data != "QUJD" {
		t.Fatalf("image block mismatch: %+v", blocks[1])
	}
}

type samplePrompt struct {
	PromptMeta
	text string
}

func TestPromptQueueCancelAndClear(t *testing.T) {
	var emitted []map[string]any
	emit := func(v any) { emitted = append(emitted, v.(map[string]any)) }

	var q PromptQueue[samplePrompt]
	q.Push(samplePrompt{PromptMeta: PromptMeta{UUID: "u-1"}, text: "one"})
	q.Push(samplePrompt{PromptMeta: PromptMeta{UUID: "u-2"}, text: "two"})
	q.Push(samplePrompt{PromptMeta: PromptMeta{UUID: "u-3"}, text: "three"})

	if !q.Cancel("u-2", emit) || q.Cancel("missing", emit) {
		t.Fatal("Cancel result mismatch")
	}
	if q.Len() != 2 || len(emitted) != 1 || emitted[0]["command_uuid"] != "u-2" || emitted[0]["state"] != "cancelled" {
		t.Fatalf("after Cancel: len=%d emitted=%v", q.Len(), emitted)
	}

	emitted = nil
	q.ReplaceWithClear(samplePrompt{PromptMeta: PromptMeta{UUID: "u-clear", Clear: true}}, emit)
	if !q.HasClear() || q.Len() != 1 {
		t.Fatalf("after ReplaceWithClear: len=%d hasClear=%v", q.Len(), q.HasClear())
	}
	if len(emitted) != 2 || emitted[0]["command_uuid"] != "u-1" || emitted[1]["command_uuid"] != "u-3" {
		t.Fatalf("expected u-1 and u-3 cancelled, got %v", emitted)
	}

	top, ok := q.Pop()
	if !ok || !top.IsClear() || top.PromptUUID() != "u-clear" {
		t.Fatalf("Pop got %+v ok=%v", top, ok)
	}
}

func TestPromptRegistrySnapshotTakeAndWhere(t *testing.T) {
	var rawLines []json.RawMessage
	emitRaw := func(b []byte) { rawLines = append(rawLines, append(json.RawMessage(nil), b...)) }

	type item struct {
		agentID string
	}
	var reg PromptRegistry[item]
	if snap := reg.Snapshot(); snap == nil || len(snap) != 0 {
		t.Fatalf("empty snapshot must be non-nil empty slice, got %#v", snap)
	}

	var ids IDSource
	id1 := ids.Next("p-")
	id2 := ids.Next("p-")
	id3 := ids.Next("p-")
	reg.Register(id1, map[string]any{"subtype": "can_use_tool", "tool_name": "a"}, item{}, emitRaw)
	reg.Register(id2, map[string]any{"subtype": "can_use_tool", "tool_name": "b"}, item{agentID: "sub-1"}, emitRaw)
	reg.Register(id3, map[string]any{"subtype": "can_use_tool", "tool_name": "c"}, item{}, emitRaw)

	snap := reg.Snapshot()
	if len(snap) != 3 || len(rawLines) != 3 {
		t.Fatalf("snapshot len=%d rawLines=%d", len(snap), len(rawLines))
	}
	if !strings.Contains(string(snap[0]), `"request_id":"`+id1+`"`) {
		t.Fatalf("snap[0] = %s", snap[0])
	}

	got, ok := reg.Take(id1)
	if !ok || got.ReqID != id1 {
		t.Fatalf("Take(id1) = %+v, %v", got, ok)
	}

	removed := reg.TakeWhere(func(d item) bool { return d.agentID == "" })
	if len(removed) != 1 || removed[0].ReqID != id3 {
		t.Fatalf("TakeWhere removed = %+v", removed)
	}
	if !reg.Any(func(d item) bool { return d.agentID == "sub-1" }) {
		t.Fatal("sub-1 prompt should remain")
	}
	if len(reg.DrainAll()) != 1 || len(reg.Snapshot()) != 0 {
		t.Fatal("DrainAll should clear remaining prompts")
	}
}

func TestParseUpdatedPermissions(t *testing.T) {
	mode, always := ParseUpdatedPermissions([]json.RawMessage{
		json.RawMessage(`{"type":"addRules","behavior":"allow"}`),
		json.RawMessage(`{"type":"setMode","mode":"acceptEdits"}`),
	})
	if mode != "acceptEdits" || !always {
		t.Fatalf("got mode=%q always=%v", mode, always)
	}
}

func TestRuntimeInboundNoteBashContextUsageAndControlRouting(t *testing.T) {
	var out bytes.Buffer
	rt := NewRuntime(context.Background(), &out)
	rt.SetSessionID("sid-1")

	var gotCtrlReq, gotPromptResp string
	var gotUserUUID string
	var bashCalled bool
	handler := InboundHandler{
		Cwd: t.TempDir(),
		OnControlRequest: func(reqID string, _ json.RawMessage) {
			gotCtrlReq = reqID
		},
		OnPromptResponse: func(reqID string, _ json.RawMessage) {
			gotPromptResp = reqID
		},
		BeforeBashCommand: func() {
			bashCalled = true
		},
		OnUserMessage: func(uuid string, shouldQuery *bool, raw json.RawMessage) {
			_, text := ParseInboundUserContent(raw)
			if rt.HandleContextNote(uuid, shouldQuery, text) {
				return
			}
			gotUserUUID = uuid
		},
	}

	// 1) control_request & control_response 分流
	rt.HandleInboundLine([]byte(`{"type":"control_request","request_id":"cr-1","request":{"subtype":"get_settings"}}`), handler)
	rt.HandleInboundLine([]byte(`{"type":"control_response","response":{"request_id":"perm-1","response":{"behavior":"allow"}}}`), handler)
	if gotCtrlReq != "cr-1" || gotPromptResp != "perm-1" {
		t.Fatalf("routing mismatch: ctrl=%q prompt=%q", gotCtrlReq, gotPromptResp)
	}

	// 2) shouldQuery=false 旁注
	rt.HandleInboundLine([]byte(`{"type":"user","uuid":"u-note","shouldQuery":false,"message":{"content":"remember this"}}`), handler)
	if gotUserUUID != "" {
		t.Fatalf("shouldQuery=false should be absorbed as note, got user uuid=%q", gotUserUUID)
	}
	notes := rt.TakeContextNotes()
	if len(notes) != 1 || notes[0] != "remember this" {
		t.Fatalf("notes = %v", notes)
	}
	lines := decodeJSONLines(t, &out)
	if len(lines) != 2 || lines[0]["subtype"] != "init" || lines[1]["type"] != "result" || lines[1]["num_turns"] != float64(0) {
		t.Fatalf("unexpected note frames: %v", lines)
	}

	// 3) ReplyContextUsage & ReplyInitializeSuccess
	out.Reset()
	rt.ReplyContextUsage("cu-1", "m1", 200000, 12345)
	rt.ReplyInitializeSuccess("init-1", map[string]any{"models": []any{}}, nil)
	lines = decodeJSONLines(t, &out)
	if len(lines) != 2 {
		t.Fatalf("expected 2 control responses, got %d", len(lines))
	}
	cuBody := lines[0]["response"].(map[string]any)["response"].(map[string]any)
	if cuBody["maxTokens"] != float64(200000) || cuBody["totalTokens"] != float64(12345) || cuBody["isAutoCompactEnabled"] != true {
		t.Fatalf("unexpected context usage: %v", cuBody)
	}
	initResp := lines[1]["response"].(map[string]any)
	if _, ok := initResp["pending_permission_requests"].([]any); !ok {
		t.Fatalf("pending_permission_requests missing: %v", initResp)
	}

	// 4) RunBash 直接同步验证回放与生命周期，不重复写入 contextNotes（由上层 shouldQuery=false 统一写入）
	out.Reset()
	rt.RunBash(t.TempDir(), "cmd-1", "echo hi-bridgekit")
	lines = decodeJSONLines(t, &out)
	if len(lines) != 3 || lines[0]["type"] != "user" || lines[1]["type"] != "user" || lines[2]["type"] != "command_lifecycle" || lines[2]["state"] != "completed" {
		t.Fatalf("unexpected bash frames: %v", lines)
	}
	inContent, _ := lines[0]["message"].(map[string]any)["content"].(string)
	outContent, _ := lines[1]["message"].(map[string]any)["content"].(string)
	if inContent != "<bash-input>echo hi-bridgekit</bash-input>" || !strings.HasPrefix(outContent, "<bash-stdout>hi-bridgekit") {
		t.Fatalf("bash replay mismatch: in=%q out=%q", inContent, outContent)
	}
	if gotNotes := rt.TakeContextNotes(); len(gotNotes) != 0 {
		t.Fatalf("RunBash should not duplicate contextNotes, got %v", gotNotes)
	}

	// 5) ReadStdin EOF 触发退出码 0
	inR, inW := io.Pipe()
	rt.StartQueues()
	defer rt.CloseQueues()
	done := make(chan int, 1)
	go func() {
		done <- rt.WaitExit(make(chan struct{}))
	}()
	go rt.ReadStdin(inR, handler)
	_, _ = io.WriteString(inW, `{"type":"bash_command","uuid":"cmd-2","command":"true"}`+"\n")
	_ = inW.Close()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("EOF exit code = %d, want 0", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("WaitExit did not return on stdin EOF")
	}
	if !bashCalled {
		t.Fatal("BeforeBashCommand hook was not invoked")
	}
}

func TestRuntimeWaitExitBackendCrashAndClosing(t *testing.T) {
	// 异常退出返回 1
	rt1 := NewRuntime(context.Background(), io.Discard)
	backend1 := make(chan struct{})
	close(backend1)
	if code := rt1.WaitExit(backend1); code != 1 {
		t.Fatalf("backend crash exit code = %d, want 1", code)
	}

	// 主动 closing 时，即便 backendDone 先关闭也等 exitCh 的 0
	rt2 := NewRuntime(context.Background(), io.Discard)
	rt2.Closing.Store(true)
	backend2 := make(chan struct{})
	close(backend2)
	done := make(chan int, 1)
	go func() { done <- rt2.WaitExit(backend2) }()
	rt2.RequestExit(0)
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("closing exit code = %d, want 0", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("WaitExit did not receive RequestExit(0)")
	}
}

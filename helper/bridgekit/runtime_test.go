package bridgekit

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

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

func TestRuntimeContextNotesAndWaitExit(t *testing.T) {
	rt := NewRuntime(context.Background(), io.Discard)
	rt.SetSessionID("sid-1")
	rt.AddContextNote("remember this")
	notes := rt.TakeContextNotes()
	if len(notes) != 1 || notes[0] != "remember this" {
		t.Fatalf("notes = %v", notes)
	}
	if len(rt.TakeContextNotes()) != 0 {
		t.Fatal("TakeContextNotes should drain notes")
	}
}

func TestRuntimeWaitExitBackendCrashAndClosing(t *testing.T) {
	rt1 := NewRuntime(context.Background(), io.Discard)
	backend1 := make(chan struct{})
	close(backend1)
	if code := rt1.WaitExit(backend1); code != 1 {
		t.Fatalf("backend crash exit code = %d, want 1", code)
	}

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

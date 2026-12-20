package bridgekit

import (
	"context"
	"io"
	"testing"
	"time"
)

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

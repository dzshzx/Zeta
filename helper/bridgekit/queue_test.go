package bridgekit

import (
	"slices"
	"testing"
)

func TestEventQueueOrderDoBarrierClose(t *testing.T) {
	q := NewEventQueue()

	if ch := q.Barrier(); ch != nil {
		t.Fatal("expected nil barrier on idle queue")
	}

	var got []int
	gate := make(chan struct{})
	started := make(chan struct{})

	if !q.Post(func() {
		close(started)
		<-gate
		got = append(got, 1)
	}) {
		t.Fatal("Post returned false on open queue")
	}
	<-started

	q.Post(func() { got = append(got, 2) })
	barrier := q.Barrier()
	if barrier == nil {
		t.Fatal("expected non-nil barrier while queue is busy")
	}
	q.Post(func() { got = append(got, 3) })

	close(gate)
	<-barrier

	if !q.Do(func() { got = append(got, 4) }) {
		t.Fatal("Do returned false on open queue")
	}
	if !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Fatalf("execution order = %v, want [1 2 3 4]", got)
	}

	q.Close()
	if q.Post(func() {}) {
		t.Fatal("Post should return false after Close")
	}
	if q.Do(func() {}) {
		t.Fatal("Do should return false after Close")
	}
	if ch := q.Barrier(); ch != nil {
		t.Fatal("Barrier should return nil after Close")
	}

	var nilQ *EventQueue
	nilQ.Close()
}

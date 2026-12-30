package coreapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

type readStateFakeCaller struct {
	lastMethod string
	lastParams map[string]any
	reply      json.RawMessage
}

func (f *readStateFakeCaller) Call(_ context.Context, method string, p map[string]any) (json.RawMessage, error) {
	f.lastMethod = method
	f.lastParams = p
	return f.reply, nil
}

func TestReadStateClientMethods(t *testing.T) {
	fake := &readStateFakeCaller{}
	cl := New(fake)

	if err := cl.WatchReadState(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.lastMethod != "readstate.watch" {
		t.Fatalf("method=%q", fake.lastMethod)
	}

	if err := cl.UnwatchReadState(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.lastMethod != "readstate.unwatch" {
		t.Fatalf("method=%q", fake.lastMethod)
	}

	fake.reply = json.RawMessage(`{"turn_end":200,"turn_outcome":"done","seen_at":200}`)
	got, err := cl.MarkSessionRead(context.Background(), "11111111-1111-4111-8111-111111111111", 200)
	if err != nil {
		t.Fatal(err)
	}
	if fake.lastMethod != "readstate.mark_read" || fake.lastParams["session"] != "11111111-1111-4111-8111-111111111111" || fake.lastParams["up_to"] != int64(200) {
		t.Fatalf("unexpected call: method=%q params=%v", fake.lastMethod, fake.lastParams)
	}
	want := sessionproto.ReadStateEntry{TurnEnd: 200, TurnOutcome: "done", SeenAt: 200}
	if got != want {
		t.Fatalf("got=%+v want=%+v", got, want)
	}
}

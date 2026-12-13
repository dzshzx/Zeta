package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClassifyFrame(t *testing.T) {
	largeText := strings.Repeat("x", BulkLineThreshold+256)
	tests := []struct {
		name     string
		line     string
		wantPrio FramePriority
		wantType string
		wantConv string
		wantSlot string
		wantFnc  uint64
		wantID   string
		wantOK   bool
	}{
		{
			name:     "small full conv.items is PriorityBulk",
			line:     `{"type":"conv.items","conv":"w1","slot":"fg","fence":3,"full":true,"items":[]}`,
			wantPrio: PriorityBulk,
			wantType: "conv.items",
			wantConv: "w1",
			wantSlot: "fg",
			wantFnc:  3,
		},
		{
			name:     "large non-full conv.items > 16KiB is PriorityBulk",
			line:     `{"type":"conv.items","conv":"w2","slot":"fg","fence":7,"at":0,"remove":0,"items":[{"kind":"answer","id":"a1","text":"` + largeText + `"}]}`,
			wantPrio: PriorityBulk,
			wantType: "conv.items",
			wantConv: "w2",
			wantSlot: "fg",
			wantFnc:  7,
		},
		{
			name:     "reordered keys with embedded quotes and braces",
			line:     `{"items":[{"kind":"answer","id":"a1","text":"\"type\":\"conv.state\" { } [ ] ` + largeText + `"}],"full":false,"fence":9,"slot":"fg","conv":"w3","type":"conv.items"}`,
			wantPrio: PriorityBulk,
			wantType: "conv.items",
			wantConv: "w3",
			wantSlot: "fg",
			wantFnc:  9,
		},
		{
			name:     "small delta conv.items is PriorityControl",
			line:     `{"type":"conv.items","conv":"w1","slot":"fg","fence":3,"at":2,"remove":0,"append":{"id":"a1","text":"hello"}}`,
			wantPrio: PriorityControl,
			wantType: "conv.items",
			wantConv: "w1",
			wantSlot: "fg",
			wantFnc:  3,
		},
		{
			name:     "conv.state is PriorityControl even with large commands",
			line:     `{"commands":["` + largeText + `"],"conv":"w1","full":true,"type":"conv.state"}`,
			wantPrio: PriorityControl,
			wantType: "conv.state",
			wantConv: "w1",
		},
		{
			name:     "zeta_reply numeric id ok true",
			line:     `{"type":"zeta_reply","id":42,"ok":true}`,
			wantPrio: PriorityControl,
			wantType: "zeta_reply",
			wantID:   "42",
			wantOK:   true,
		},
		{
			name:     "zeta_reply string id ok false",
			line:     `{"type":"zeta_reply","id":"req-1","ok":false,"error":"nope"}`,
			wantPrio: PriorityControl,
			wantType: "zeta_reply",
			wantID:   `"req-1"`,
			wantOK:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyFrame([]byte(tc.line))
			if got.Priority != tc.wantPrio || got.Type != tc.wantType || got.Conv != tc.wantConv ||
				got.Slot != tc.wantSlot || got.Fence != tc.wantFnc || got.IDKey != tc.wantID || got.OK != tc.wantOK {
				t.Fatalf("ClassifyFrame() = %+v, want prio=%v type=%q conv=%q slot=%q fence=%d id=%q ok=%v",
					got, tc.wantPrio, tc.wantType, tc.wantConv, tc.wantSlot, tc.wantFnc, tc.wantID, tc.wantOK)
			}
		})
	}
}

func TestOutboundQueuePriorityBarrierAndCancel(t *testing.T) {
	t.Run("priority_control_ahead_of_bulk_and_open_reply_barrier", func(t *testing.T) {
		q := NewOutboundQueue(OutboundConfig{})
		q.TrackOpenReq(json.RawMessage("10"), "w1")

		q.Enqueue([]byte(`{"type":"conv.state","conv":"w1","full":true}` + "\n"))
		q.Enqueue([]byte(`{"type":"conv.items","conv":"w1","slot":"fg","fence":1,"full":true,"items":[]}` + "\n"))
		q.Enqueue([]byte(`{"type":"zeta_reply","id":10,"ok":true}` + "\n"))
		q.Enqueue([]byte(`{"type":"zeta_reply","id":11,"ok":true}` + "\n"))

		var order []string
		// First two pops must be conv.state(w1) and ping reply(id=11) before w1 bulk!
		for range 2 {
			item, ok := q.Pop()
			if !ok {
				t.Fatal("unexpected closed queue")
			}
			order = append(order, string(item.Line))
		}
		if !strings.Contains(order[0], `"conv.state"`) || !strings.Contains(order[1], `"id":11`) {
			t.Fatalf("control frames did not jump ahead of bulk: %v", order)
		}

		// Next pop must be w1's bulk frame; zeta_reply(10) must still be held until FinishBulk("w1").
		bulkItem, ok := q.Pop()
		if !ok || !bulkItem.IsBulk || bulkItem.Meta.Conv != "w1" {
			t.Fatalf("expected w1 bulk frame, got %+v ok=%v", bulkItem, ok)
		}
		q.FinishBulk("w1")

		replyItem, ok := q.Pop()
		if !ok || !strings.Contains(string(replyItem.Line), `"id":10`) {
			t.Fatalf("expected w1 open reply after FinishBulk, got %q ok=%v", string(replyItem.Line), ok)
		}
	})

	t.Run("advance_slot_purges_stale_bulk_and_releases_reply_without_touching_bg", func(t *testing.T) {
		q := NewOutboundQueue(OutboundConfig{})
		q.TrackOpenReq(json.RawMessage("10"), "w1")

		q.Enqueue([]byte(`{"type":"conv.items","conv":"bg","items":[],"full":true}` + "\n"))
		q.Enqueue([]byte(`{"type":"conv.items","conv":"w1","slot":"fg","fence":1,"full":true,"items":[{"text":"stale"}]}` + "\n"))
		q.Enqueue([]byte(`{"type":"conv.items","conv":"w1","slot":"fg","fence":1,"at":1,"remove":0,"append":{"id":"a","text":"tail"}}` + "\n"))
		q.Enqueue([]byte(`{"type":"zeta_reply","id":10,"ok":true}` + "\n"))

		droppedFrames, droppedBytes := q.AdvanceSlot("fg", 2)
		if droppedFrames != 2 || droppedBytes == 0 {
			t.Fatalf("AdvanceSlot dropped frames=%d bytes=%d, want 2 frames", droppedFrames, droppedBytes)
		}

		// Late stale frame arriving after AdvanceSlot must also be dropped on arrival.
		acc, dropped := q.Enqueue([]byte(`{"type":"conv.items","conv":"w1","slot":"fg","fence":1,"full":true,"items":[]}` + "\n"))
		if !acc || !dropped {
			t.Fatalf("late stale frame accepted=%v dropped=%v, want true/true", acc, dropped)
		}

		// Released zeta_reply(10) is control priority -> pops before bg bulk!
		first, ok := q.Pop()
		if !ok || !strings.Contains(string(first.Line), `"id":10`) {
			t.Fatalf("expected released w1 reply first, got %q", string(first.Line))
		}
		second, ok := q.Pop()
		if !ok || !second.IsBulk || second.Meta.Conv != "bg" {
			t.Fatalf("background bulk should remain untouched, got %+v", second)
		}
		q.FinishBulk("bg")
	})

	t.Run("cancel_conv_drops_bulk_and_releases_reply", func(t *testing.T) {
		q := NewOutboundQueue(OutboundConfig{})
		q.TrackOpenReq(json.RawMessage("20"), "w1")

		q.Enqueue([]byte(`{"type":"conv.items","conv":"w1","slot":"fg","fence":1,"full":true,"items":[]}` + "\n"))
		q.Enqueue([]byte(`{"type":"zeta_reply","id":20,"ok":true}` + "\n"))

		frames, _ := q.CancelConv("w1")
		if frames != 1 {
			t.Fatalf("CancelConv dropped %d frames, want 1", frames)
		}
		item, ok := q.Pop()
		if !ok || !strings.Contains(string(item.Line), `"id":20`) {
			t.Fatalf("expected released reply id=20, got %q", string(item.Line))
		}
	})
}

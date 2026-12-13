package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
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

func TestClassifyFrameTurnAndState(t *testing.T) {
	cases := []struct {
		name string
		line string
		typ  string
		conv string
	}{
		{
			name: "turn_type_first",
			line: `{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done"}`,
			typ:  "conv.turn",
			conv: "w1",
		},
		{
			name: "turn_conv_first",
			line: `{"conv":"w1","type":"conv.turn","phase":"finished","outcome":"done"}`,
			typ:  "conv.turn",
			conv: "w1",
		},
		{
			name: "state_type_first",
			line: `{"type":"conv.state","conv":"w1","busy":false}`,
			typ:  "conv.state",
			conv: "w1",
		},
		{
			name: "state_conv_first",
			line: `{"conv":"w1","type":"conv.state","full":true}`,
			typ:  "conv.state",
			conv: "w1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := ClassifyFrame([]byte(tc.line))
			if m.Type != tc.typ || m.Conv != tc.conv || m.Priority != PriorityControl {
				t.Fatalf("ClassifyFrame(%s) = %+v", tc.line, m)
			}
		})
	}
}

func TestOutboundQueueBarriersTurnAndStateBehindSameConvBulk(t *testing.T) {
	q := NewOutboundQueue(OutboundConfig{})

	// 1) Initial conv.state(full:true) enqueued before conv.items(full:true) pops FIRST.
	q.TrackOpenReq(json.RawMessage("1"), "w1")
	bigInit := `{"type":"conv.items","conv":"w1","full":true,"items":[{"text":"` + strings.Repeat("a", BulkLineThreshold+64) + `"}]}`
	_, _ = q.Enqueue([]byte(`{"type":"conv.state","conv":"w1","full":true}`))
	_, _ = q.Enqueue([]byte(bigInit))

	it, ok := q.Pop()
	if !ok || it.Meta.Type != "conv.state" {
		t.Fatalf("expected initial conv.state before bulk, got %+v (ok=%v)", it.Meta, ok)
	}

	// 2) Turn 1 emits a >16 KiB conv.items bulk frame, then conv.turn(finished) and conv.state delta for w1.
	// Unrelated control frames (w2, ping) jump ahead; w1's conv.turn & conv.state remain held until bigTurn1 finishes.
	bigTurn1 := `{"type":"conv.items","conv":"w1","items":[{"text":"` + strings.Repeat("b", BulkLineThreshold+64) + `"}]}`
	_, _ = q.Enqueue([]byte(bigTurn1))
	_, _ = q.Enqueue([]byte(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done"}`))
	_, _ = q.Enqueue([]byte(`{"type":"conv.state","conv":"w1","busy":false}`))
	_, _ = q.Enqueue([]byte(`{"type":"conv.turn","conv":"w2","phase":"started"}`))
	_, _ = q.Enqueue([]byte(`{"type":"ping"}`))

	var jumped []string
	for range 2 {
		it, ok = q.Pop()
		if !ok {
			t.Fatal("unexpected queue close")
		}
		jumped = append(jumped, it.Meta.Type+":"+it.Meta.Conv)
	}
	if strings.Join(jumped, ",") != "conv.turn:w2,ping:" {
		t.Fatalf("unexpected control pop order before bulk: %v", jumped)
	}

	it, ok = q.Pop()
	if !ok || it.Meta.Type != "conv.items" || !strings.Contains(string(it.Line), "aaa") {
		t.Fatalf("expected bigInit before turn/state, got %+v", it.Meta)
	}
	q.FinishBulk("w1")

	it, ok = q.Pop()
	if !ok || it.Meta.Type != "conv.items" || !strings.Contains(string(it.Line), "bbb") {
		t.Fatalf("expected bigTurn1 before conv.turn(finished), got %+v", it.Meta)
	}

	// While bigTurn1 is STILL in flight, Turn 2's >16 KiB conv.items arrives.
	bigTurn2 := `{"type":"conv.items","conv":"w1","items":[{"text":"` + strings.Repeat("c", BulkLineThreshold+64) + `"}]}`
	_, _ = q.Enqueue([]byte(bigTurn2))

	// Before FinishBulk("w1") completes bigTurn1, Turn 1's conv.turn & conv.state must still be held.
	q.mu.Lock()
	heldBefore := len(q.heldByConv["w1"])
	q.mu.Unlock()
	if heldBefore != 2 {
		t.Fatalf("expected 2 held frames while bigTurn1 in flight, got %d", heldBefore)
	}

	// Finishing bigTurn1 must immediately release Turn 1's conv.turn & conv.state ahead of Turn 2's bigTurn2.
	q.FinishBulk("w1")

	it, ok = q.Pop()
	if !ok || it.Meta.Type != "conv.turn" || it.Meta.Conv != "w1" {
		t.Fatalf("expected w1 conv.turn(finished) after bigTurn1 FinishBulk, got %+v", it.Meta)
	}
	it, ok = q.Pop()
	if !ok || it.Meta.Type != "conv.state" || it.Meta.Conv != "w1" {
		t.Fatalf("expected w1 conv.state after conv.turn, got %+v", it.Meta)
	}
	it, ok = q.Pop()
	if !ok || it.Meta.Type != "conv.items" || !strings.Contains(string(it.Line), "ccc") {
		t.Fatalf("expected bigTurn2 last, got %+v", it.Meta)
	}
	q.FinishBulk("w1")
}

func TestOutboundQueueCancelConvWakesBlockedEnqueueAndHandlesReopenABA(t *testing.T) {
	q := NewOutboundQueue(OutboundConfig{MaxBulkFrames: 1, BlockWhenBulkFull: true})
	fill := []byte(`{"type":"conv.items","conv":"other","items":[{"text":"` + strings.Repeat("x", BulkLineThreshold+32) + `"}]}`)
	if accepted, dropped := q.Enqueue(fill); !accepted || dropped {
		t.Fatalf("fill Enqueue = (%v,%v), want (true,false)", accepted, dropped)
	}

	// 1) Blocked Enqueue for "old" woken by CancelConv("old") must drop cleanly without waiting for Pop.
	oldBig := []byte(`{"type":"conv.items","conv":"old","items":[{"text":"` + strings.Repeat("o", BulkLineThreshold+32) + `"}]}`)
	entered := make(chan struct{})
	resCh := make(chan [2]bool, 1)
	go func() {
		close(entered)
		a, d := q.Enqueue(oldBig)
		resCh <- [2]bool{a, d}
	}()
	<-entered
	time.Sleep(20 * time.Millisecond)

	q.CancelConv("old")
	select {
	case res := <-resCh:
		if res != [2]bool{true, true} {
			t.Fatalf("woken Enqueue after CancelConv = %v, want [true true]", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked Enqueue did not wake on CancelConv")
	}

	// CancelConv must never drop conv.state for "old".
	if accepted, dropped := q.Enqueue([]byte(`{"type":"conv.state","conv":"old","busy":false}`)); !accepted || dropped {
		t.Fatalf("conv.state after CancelConv = (%v,%v), want (true,false)", accepted, dropped)
	}
	it, ok := q.Pop()
	if !ok || it.Meta.Type != "conv.state" || it.Meta.Conv != "old" {
		t.Fatalf("expected conv.state preserved, got %+v (ok=%v)", it.Meta, ok)
	}

	// 2) ABA test: CancelConv("aba") + immediate ReopenConv("aba") before draining "other".
	abaOld := []byte(`{"type":"conv.items","conv":"aba","items":[{"text":"STALE_ABA_` + strings.Repeat("y", BulkLineThreshold+32) + `"}]}`)
	entered2 := make(chan struct{})
	resCh2 := make(chan [2]bool, 1)
	go func() {
		close(entered2)
		a, d := q.Enqueue(abaOld)
		resCh2 <- [2]bool{a, d}
	}()
	<-entered2
	time.Sleep(20 * time.Millisecond)

	q.CancelConv("aba")
	q.ReopenConv("aba")

	select {
	case res := <-resCh2:
		if res != [2]bool{true, true} {
			t.Fatalf("ABA blocked Enqueue after CancelConv+ReopenConv = %v, want [true true]", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ABA blocked Enqueue did not wake")
	}

	it, ok = q.Pop()
	if !ok || it.Meta.Conv != "other" {
		t.Fatalf("expected other bulk frame, got %+v", it.Meta)
	}
	q.FinishBulk("other")

	abaNew := []byte(`{"type":"conv.items","conv":"aba","items":[{"text":"FRESH_ABA_` + strings.Repeat("z", BulkLineThreshold+32) + `"}]}`)
	if accepted, dropped := q.Enqueue(abaNew); !accepted || dropped {
		t.Fatalf("fresh Enqueue after ReopenConv = (%v,%v), want (true,false)", accepted, dropped)
	}
	it, ok = q.Pop()
	if !ok || it.Meta.Conv != "aba" || !strings.Contains(string(it.Line), "FRESH_ABA_") {
		t.Fatalf("expected FRESH_ABA frame, got ok=%v meta=%+v", ok, it.Meta)
	}
	q.FinishBulk("aba")
}

func TestOutboundQueueConvGenAndBlockedBulkNoLeak(t *testing.T) {
	q := NewOutboundQueue(OutboundConfig{MaxBulkFrames: 1, BlockWhenBulkFull: true})

	// 1) Repeated CancelConv/ReopenConv without any blocked waiter must not leak convGen or blockedBulk entries.
	for i := range 100 {
		name := "c-" + strings.Repeat("x", i%5+1) + string(rune('a'+i%26))
		q.CancelConv(name)
		q.ReopenConv(name)
	}
	q.mu.Lock()
	genLen, blkLen := len(q.convGen), len(q.blockedBulk)
	q.mu.Unlock()
	if genLen != 0 || blkLen != 0 {
		t.Fatalf("convGen/blockedBulk leaked after idle CancelConv/ReopenConv: convGen=%d blockedBulk=%d", genLen, blkLen)
	}

	// 2) Blocked Enqueue exiting via CancelConv AND via normal Pop must both leave convGen & blockedBulk empty.
	fill := []byte(`{"type":"conv.items","conv":"other","items":[{"text":"` + strings.Repeat("a", BulkLineThreshold+32) + `"}]}`)
	if acc, drop := q.Enqueue(fill); !acc || drop {
		t.Fatalf("fill Enqueue = (%v,%v)", acc, drop)
	}

	waitBlocked := func(conv string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			q.mu.Lock()
			n := q.blockedBulk[conv]
			q.mu.Unlock()
			if n > 0 {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("timeout waiting for blockedBulk[%q] > 0", conv)
	}

	cancelledRes := make(chan [2]bool, 1)
	go func() {
		a, d := q.Enqueue([]byte(`{"type":"conv.items","conv":"dropme","items":[{"text":"` + strings.Repeat("d", BulkLineThreshold+32) + `"}]}`))
		cancelledRes <- [2]bool{a, d}
	}()
	waitBlocked("dropme")
	q.CancelConv("dropme")
	if res := <-cancelledRes; res != [2]bool{true, true} {
		t.Fatalf("cancelled blocked Enqueue = %v, want [true true]", res)
	}

	q.mu.Lock()
	genLen, blkLen = len(q.convGen), len(q.blockedBulk)
	q.mu.Unlock()
	if genLen != 0 || blkLen != 0 {
		t.Fatalf("convGen/blockedBulk not cleaned after cancelled Enqueue exit: convGen=%d blockedBulk=%d", genLen, blkLen)
	}

	okRes := make(chan [2]bool, 1)
	go func() {
		a, d := q.Enqueue([]byte(`{"type":"conv.items","conv":"okconv","items":[{"text":"` + strings.Repeat("k", BulkLineThreshold+32) + `"}]}`))
		okRes <- [2]bool{a, d}
	}()
	waitBlocked("okconv")
	it, ok := q.Pop()
	if !ok || it.Meta.Conv != "other" {
		t.Fatalf("expected other pop, got %+v ok=%v", it.Meta, ok)
	}
	q.FinishBulk("other")
	if res := <-okRes; res != [2]bool{true, false} {
		t.Fatalf("unblocked Enqueue = %v, want [true false]", res)
	}
	q.mu.Lock()
	genLen, blkLen = len(q.convGen), len(q.blockedBulk)
	q.mu.Unlock()
	if genLen != 0 || blkLen != 0 {
		t.Fatalf("convGen/blockedBulk not cleaned after normal Enqueue exit: convGen=%d blockedBulk=%d", genLen, blkLen)
	}
}

func TestOutboundQueueReopenLiveConvDoesNotDropBlockedBulk(t *testing.T) {
	q := NewOutboundQueue(OutboundConfig{MaxBulkFrames: 1, BlockWhenBulkFull: true})
	fill := []byte(`{"type":"conv.items","conv":"other","items":[{"text":"` + strings.Repeat("f", BulkLineThreshold+32) + `"}]}`)
	if acc, drop := q.Enqueue(fill); !acc || drop {
		t.Fatalf("fill Enqueue = (%v,%v)", acc, drop)
	}

	liveFrame := []byte(`{"type":"conv.items","conv":"live","items":[{"text":"LIVE_MUST_SURVIVE_` + strings.Repeat("l", BulkLineThreshold+32) + `"}]}`)
	resCh := make(chan [2]bool, 1)
	go func() {
		a, d := q.Enqueue(liveFrame)
		resCh <- [2]bool{a, d}
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		q.mu.Lock()
		n := q.blockedBulk["live"]
		q.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	q.mu.Lock()
	if q.blockedBulk["live"] != 1 {
		q.mu.Unlock()
		t.Fatal("live bulk Enqueue did not block on full bulk queue")
	}
	q.mu.Unlock()

	// Duplicate/rejected conv.open on a live conv calls ReopenConv("live"): must NOT drop its live blocked bulk frame.
	q.ReopenConv("live")
	select {
	case res := <-resCh:
		t.Fatalf("ReopenConv on live conv prematurely woke/dropped blocked bulk frame: %v", res)
	case <-time.After(20 * time.Millisecond):
	}

	it, ok := q.Pop()
	if !ok || it.Meta.Conv != "other" {
		t.Fatalf("expected other pop, got %+v ok=%v", it.Meta, ok)
	}
	q.FinishBulk("other")

	select {
	case res := <-resCh:
		if res != [2]bool{true, false} {
			t.Fatalf("live Enqueue after space freed = %v, want [true false]", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("live Enqueue did not resume after space freed")
	}

	it, ok = q.Pop()
	if !ok || it.Meta.Conv != "live" || !strings.Contains(string(it.Line), "LIVE_MUST_SURVIVE_") {
		t.Fatalf("expected live bulk frame preserved, got ok=%v meta=%+v", ok, it.Meta)
	}
	q.FinishBulk("live")
}

func TestOutboundQueueMaxControlFramesCountsHeldByConv(t *testing.T) {
	q := NewOutboundQueue(OutboundConfig{MaxControlFrames: 3})
	bulk := []byte(`{"type":"conv.items","conv":"w1","full":true,"items":[]}`)
	if acc, drop := q.Enqueue(bulk); !acc || drop {
		t.Fatalf("bulk Enqueue = (%v,%v)", acc, drop)
	}

	// 1 frame in controlQ + 2 frames in heldByConv["w1"] = 3 (hits MaxControlFrames).
	if acc, drop := q.Enqueue([]byte(`{"type":"conv.state","conv":"w2","busy":true}`)); !acc || drop {
		t.Fatalf("w2 control frame = (%v,%v)", acc, drop)
	}
	if acc, drop := q.Enqueue([]byte(`{"type":"conv.state","conv":"w1","busy":true}`)); !acc || drop {
		t.Fatalf("w1 held frame 1 = (%v,%v)", acc, drop)
	}
	if acc, drop := q.Enqueue([]byte(`{"type":"conv.state","conv":"w1","busy":false}`)); !acc || drop {
		t.Fatalf("w1 held frame 2 = (%v,%v)", acc, drop)
	}

	q.mu.Lock()
	ctrlLen, heldCnt := len(q.controlQ), q.heldCount
	q.mu.Unlock()
	if ctrlLen != 1 || heldCnt != 2 {
		t.Fatalf("unexpected counts before overflow: controlQ=%d heldCount=%d", ctrlLen, heldCnt)
	}

	// 4th frame must trip MaxControlFrames (controlQ + heldCount == 3) and abort the queue.
	if acc, drop := q.Enqueue([]byte(`{"type":"conv.state","conv":"w1","title":"overflow"}`)); acc || drop {
		t.Fatalf("4th control frame should fail overflow and abort, got (%v,%v)", acc, drop)
	}
	if !q.Closed() {
		t.Fatal("expected queue to be aborted on MaxControlFrames overflow across controlQ+heldByConv")
	}
	q.mu.Lock()
	heldCntAfter := q.heldCount
	q.mu.Unlock()
	if heldCntAfter != 0 {
		t.Fatalf("expected heldCount=0 after abort, got %d", heldCntAfter)
	}
}

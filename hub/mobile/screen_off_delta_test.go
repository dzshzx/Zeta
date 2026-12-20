package mobile

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
)

func TestParkedConversationDeltaClearsBusyAndPreservesItems(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)

	call[OpenReply](t, c, "open", map[string]any{"backend": id, "id": "s-park-1", "cwd": "/w"})
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && ch.Conv != nil
	})
	link := d.Chat(id)
	if link == nil {
		t.Fatal("chat link not created")
	}
	link.Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"id":"u1","kind":"user","text":"hello before lock"}]}`)
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && ch.Conv != nil && len(ch.Conv.Items()) > 0
	})

	d0 := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	if !d0.Full || d0.State == nil {
		t.Fatalf("expected full baseline, got %+v", d0)
	}
	origCount := len(d0.State.ForegroundChat().Items[0].Items)

	call[map[string]any](t, c, "away", map[string]any{"away": true, "watching": false, "silent": true, "grace": true})
	call[map[string]any](t, c, "away", map[string]any{"away": true, "watching": true})
	if !c.hub.Grace() {
		t.Fatal("omitting grace in away RPC must not clear active lock grace")
	}

	call[map[string]any](t, c, "away", map[string]any{"away": true, "watching": false, "silent": true, "grace": false})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if link.Closed() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !link.Closed() {
		t.Fatal("expected foreground conversation to park and close idle link")
	}

	d1 := call[StateDelta](t, c, "state.delta", map[string]any{"since": d0.Seq, "cursor": d0.Cursor})
	if d1.Full {
		t.Fatalf("expected incremental delta, got full")
	}
	if len(d1.Conversations) != 1 {
		t.Fatalf("expected parked conversation patch in delta, got %d", len(d1.Conversations))
	}
	patch := d1.Conversations[0]
	if !patch.Parked || patch.Connected || patch.Busy {
		t.Fatalf("expected Parked=true Connected=false Busy=false, got parked=%v connected=%v busy=%v",
			patch.Parked, patch.Connected, patch.Busy)
	}
	if len(patch.Items) != 0 {
		t.Fatalf("parked delta must omit Items so client cache is preserved, got %+v", patch.Items)
	}

	dFull := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	if !dFull.Full || dFull.State == nil {
		t.Fatalf("expected full delta")
	}
	fgFull := dFull.State.ForegroundChat()
	if fgFull == nil {
		t.Fatal("missing foreground chat in full state")
	}
	if len(fgFull.Items) != 0 {
		t.Fatalf("full state for parked conv must omit Items (not wipe with empty Full), got %+v", fgFull.Items)
	}
	if fgFull.Composer.Set || fgFull.Commands.Set {
		t.Fatalf("full state for parked conv must omit optional fields, got composer=%v commands=%v",
			fgFull.Composer.Set, fgFull.Commands.Set)
	}
	merged := ApplyDelta(*d0.State, dFull)
	fgMerged := merged.ForegroundChat()
	if fgMerged == nil || len(fgMerged.Items) == 0 || len(fgMerged.Items[0].Items) != origCount {
		t.Fatalf("ApplyDelta wiped cached items on full snapshot of parked conv: got %d, want %d",
			len(fgMerged.Items), origCount)
	}
	if !fgMerged.Composer.Set {
		t.Fatal("ApplyDelta wiped cached Composer on full snapshot of parked conv")
	}
}

func TestCoreDropAllAfterCloseDoesNotRebuildWatches(t *testing.T) {
	c, d, _, id := setupDeltaCore(t)
	d.Fail(id, "offline")
	openedBefore := d.Opened(id)

	c.Close()
	c.DropAll()
	if got := d.Opened(id); got != openedBefore {
		t.Fatalf("Close 后 DropAll 不应重建 WatchSessions：opened %d -> %d", openedBefore, got)
	}
}

func TestApplyDeltaPreservesActiveTasksOnLightReopenAndClearsWhenBackgroundPresent(t *testing.T) {
	prev := State{
		Seq: 1,
		Conversations: []Chat{{
			ConvID:      "r1/w1",
			Backend:     "r1",
			Connected:   true,
			ActiveTasks: 2,
			Background:  &chat.BackgroundStatus{Active: true, Running: 2, Extra: []string{"t1", "t2"}},
			Tasks:       OptionalField[[]tasks.Task]{Set: true, Value: []tasks.Task{{ID: "t1", State: tasks.StateRunning}}},
		}},
	}
	// ch.Conv == nil 时的轻投影（Background == nil 且 Tasks 省略）：必须保留 ActiveTasks 与 Background
	light := StateDelta{
		Seq: 2,
		Conversations: []Chat{{
			ConvID:    "r1/w1",
			Backend:   "r1",
			Opening:   true,
			Connected: false,
		}},
	}
	merged := ApplyDelta(prev, light)
	if len(merged.Conversations) != 1 || merged.Conversations[0].ActiveTasks != 2 || merged.Conversations[0].Background == nil || !merged.Conversations[0].Background.Active {
		t.Fatalf("轻投影不应清零 ActiveTasks/Background：%+v", merged.Conversations)
	}

	// 真实恢复后带回非空 Background（active=false, active_tasks=0）：必须正常清零
	cleared := StateDelta{
		Seq: 3,
		Conversations: []Chat{{
			ConvID:      "r1/w1",
			Backend:     "r1",
			Connected:   true,
			ActiveTasks: 0,
			Background:  &chat.BackgroundStatus{Active: false},
		}},
	}
	merged2 := ApplyDelta(merged, cleared)
	if merged2.Conversations[0].ActiveTasks != 0 || merged2.Conversations[0].Background == nil || merged2.Conversations[0].Background.Active {
		t.Fatalf("携带明确 Background 后应更新 ActiveTasks 为 0：%+v", merged2.Conversations[0])
	}
}

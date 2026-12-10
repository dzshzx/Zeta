package mobile

import (
	"testing"
	"time"
)

// TestParkedConversationDeltaClearsBusyAndPreservesItems 验证停泊对话的增量与全量 state.delta 均下发 Parked/Busy 变更且保留客户端缓存消息与可选字段，同时验证省略 grace 的 away RPC 不覆盖宽限期。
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

	// 锁屏宽限期中收到省略 grace 的 away RPC（例如后台观看切换）不得提前撤销宽限期
	call[map[string]any](t, c, "away", map[string]any{"away": true, "watching": false, "silent": true, "grace": true})
	call[map[string]any](t, c, "away", map[string]any{"away": true, "watching": true})
	if !c.hub.Grace() {
		t.Fatal("omitting grace in away RPC must not clear active lock grace")
	}

	// 锁屏到期（away=true, silent=true, grace=false）：立即停泊并关闭空闲连接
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

	// 1. 增量 state.delta 不得吞掉 Parked 状态变更，且 Items 必须省略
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

	// 2. 全量 state.delta(since=0) 对 Parked 对话也不得下发 [{Full:true, Items:[]}]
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

// TestCoreDropAllAfterCloseDoesNotRebuildWatches 验证 Core.Close() 已开始后并发或随后的 DropAll 绝不重建 WatchSessions。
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

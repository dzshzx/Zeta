package mobile

import (
	"testing"
)

func TestQuotaPushDoesNotWakeAwayOrMarkComposerDirty(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	dc := newDeltaClient(t, c)
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	dc.pull(t, c)
	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed, id, "")
	dc.pull(t, c)

	l := d.Chat(id)
	c.Do(func() { _ = c.hub.Remote(id) })
	dc.pull(t, c)

	call[OKReply](t, c, "away", map[string]any{"away": true, "watching": false})
	drainChanged(t, c, changed)

	l.Push(`{"type":"quota.snapshot","harness":"claude","five_hour":{"utilization":0.25}}`)
	settle(t, c)
	select {
	case <-changed:
		t.Fatal("quota.snapshot 推送不应穿透 awayWakeDigest 唤醒后台")
	default:
	}

	call[OKReply](t, c, "away", map[string]any{"away": false})
	delta := dc.pull(t, c)
	if !delta.AccountsChanged {
		t.Fatal("quota.snapshot 后 state.delta 应带 AccountsChanged=true")
	}
	for _, ch := range delta.Conversations {
		if ch.Composer.Set {
			t.Fatalf("quota.snapshot 不应触发前台对话 composerDirty，实际 %+v", ch.Composer)
		}
	}
}

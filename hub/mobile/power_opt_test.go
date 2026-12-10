package mobile

import (
	"testing"
	"time"
)

// TestQuotaPushDoesNotWakeAwayOrMarkComposerDirty 验证 quota.snapshot 推送只置 AccountsChanged，
// 不穿透 awayWakeDigest 唤醒后台，也不触发前台对话的 composerDirty。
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
	// 先确保 Remote 已建立，使 quotaUpdater 会实际执行
	c.Do(func() { _ = c.hub.Remote(id) })
	dc.pull(t, c)

	// 退后台后推送 quota.snapshot：不得穿透 awayWakeDigest 唤醒 changed
	call[OKReply](t, c, "away", map[string]any{"away": true, "watching": false})
	_ = call[Prompts](t, c, "prompts", nil)
	for len(changed) > 0 {
		<-changed
	}

	l.Push(`{"type":"quota.snapshot","harness":"claude","five_hour":{"utilization":0.25}}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
		t.Fatal("quota.snapshot 推送不应穿透 awayWakeDigest 唤醒后台")
	case <-time.After(80 * time.Millisecond):
	}

	// 回到前台拉增量：AccountsChanged 为 true，但不会因为额度推送而误标前台对话 composerDirty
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

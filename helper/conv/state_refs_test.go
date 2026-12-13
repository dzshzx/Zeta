package conv

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestStateRefsDedupPerConnectionAndGone(t *testing.T) {
	h := newHarness(t)
	cmdsRaw := json.RawMessage(`[{"name":"review","description":"Code review"},{"name":"compact","description":"Compact history"}]`)
	modelsRaw := json.RawMessage(`[{"value":"claude-opus-4-6","displayName":"Claude Opus 4.6"},{"value":"claude-sonnet-4-6","displayName":"Claude Sonnet 4.6"}]`)

	store := NewCommandStore(filepath.Join(t.TempDir(), "commands.json"))
	store.RememberFor(sessionproto.HarnessClaude, "/w1", cmdsRaw)
	store.RememberFor(sessionproto.HarnessClaude, "/w2", cmdsRaw)
	h.m.deps.Store.Commands = store
	toolOf(&h.m.deps, sessionproto.HarnessClaude).CachedModels = func() json.RawMessage { return modelsRaw }

	stateMsgs := func(client int) []map[string]any {
		h.mu.Lock()
		defer h.mu.Unlock()
		var out []map[string]any
		for _, m := range h.client(client).msgs {
			if m["type"] == "conv.state" {
				out = append(out, m)
			}
		}
		return out
	}

	// Client 1 opens first conversation with state_refs=true -> full commands/models + digests sent.
	h.call(1, "conv.open", map[string]any{
		"conv":    "a",
		"cwd":     "/w1",
		"options": map[string]any{"state_refs": true},
	})
	msgs1 := stateMsgs(1)
	if len(msgs1) == 0 {
		t.Fatal("expected initial conv.state for client 1 conv a")
	}
	first := msgs1[0]
	cmdDigest, _ := first["commands_digest"].(string)
	modelDigest, _ := first["models_digest"].(string)
	if len(cmdDigest) != 16 || len(modelDigest) != 16 {
		t.Fatalf("expected 16-hex digests, got cmd=%q model=%q", cmdDigest, modelDigest)
	}
	if first["commands"] == nil || first["models"] == nil {
		t.Fatalf("first conv.open must include full commands & models: %+v", first)
	}

	// Client 1 opens a second conversation on same connection -> full commands/models omitted, digests kept.
	beforeSecond := len(msgs1)
	h.call(1, "conv.open", map[string]any{
		"conv":    "b",
		"cwd":     "/w2",
		"options": map[string]any{"state_refs": true},
	})
	msgs1After := stateMsgs(1)
	second := msgs1After[beforeSecond]
	if second["commands_digest"] != cmdDigest || second["models_digest"] != modelDigest {
		t.Fatalf("second conv.open should carry matching digests, got %+v", second)
	}
	if _, hasCmd := second["commands"]; hasCmd {
		t.Fatalf("second conv.open should omit commands when digest already sent: %+v", second["commands"])
	}
	if _, hasModel := second["models"]; hasModel {
		t.Fatalf("second conv.open should omit models when digest already sent: %+v", second["models"])
	}
	firstWire, _ := json.Marshal(first)
	secondWire, _ := json.Marshal(second)
	if len(secondWire) >= len(firstWire) {
		t.Fatalf("expected deduplicated conv.state to be smaller: first=%d second=%d", len(firstWire), len(secondWire))
	}

	// Client 2 still gets full commands & models on its own connection.
	h.call(2, "conv.open", map[string]any{
		"conv":    "a",
		"cwd":     "/w1",
		"options": map[string]any{"state_refs": true},
	})
	c2Msg := stateMsgs(2)[0]
	if c2Msg["commands"] == nil || c2Msg["models"] == nil || c2Msg["commands_digest"] != cmdDigest {
		t.Fatalf("client 2 must receive full static metadata on first open: %+v", c2Msg)
	}

	// Commands change on conv "a" -> client 1 gets full updated commands + new digest.
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "go"})
	c1a := h.conv(1, "a")
	l := h.link(0)
	beforeUpdate := len(stateMsgs(1))
	h.feed(c1a, l, `{"type":"system","subtype":"commands_changed","commands":[{"name":"ship","description":"Ship changes"}]}`)
	h.call(1, "conv.close", map[string]any{"conv": "a"})
	h.call(1, "conv.close", map[string]any{"conv": "b"})

	var updated map[string]any
	for _, m := range stateMsgs(1)[beforeUpdate:] {
		if m["commands"] != nil {
			updated = m
			break
		}
	}
	if updated == nil || updated["commands_digest"] == cmdDigest {
		t.Fatalf("changed commands should send new full payload and new digest: %+v", stateMsgs(1)[beforeUpdate:])
	}

	// Client 1 disconnects (Manager.Gone) and reconnects -> cache cleared, full commands/models sent again.
	h.m.Gone(1)
	h.m.Gone(2)
	beforeReopen := len(stateMsgs(1))
	h.call(1, "conv.open", map[string]any{
		"conv":    "c",
		"cwd":     "/w1",
		"options": map[string]any{"state_refs": true},
	})
	reopened := stateMsgs(1)[beforeReopen]
	if reopened["commands"] == nil || reopened["models"] == nil {
		t.Fatalf("after Manager.Gone, reconnected client 1 should receive full commands & models again: %+v", reopened)
	}

	// Bounded cache eviction check (> maxClientStateRefs).
	sc := newStateRefCache()
	for i := 0; i < maxClientStateRefs+10; i++ {
		if seen := sc.markOrSeen(9, "commands", fmt.Sprintf("d%03d", i)); seen {
			t.Fatalf("unexpected cache hit for new digest %d", i)
		}
	}
	if seen := sc.markOrSeen(9, "commands", "d000"); seen {
		t.Fatal("oldest digest should have been evicted beyond maxClientStateRefs")
	}
	if seen := sc.markOrSeen(9, "commands", fmt.Sprintf("d%03d", maxClientStateRefs+9)); !seen {
		t.Fatal("most recent digest should still be cached")
	}
}

package conv

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestStateRefsDedupPerConnectionAndGone(t *testing.T) {
	h := newHarness(t)
	cmdsRaw := json.RawMessage(`[{"name":"review","description":"Code review"},{"name":"compact","description":"Compact history"}]`)
	modelsRaw := json.RawMessage(`[{"value":"claude-opus-4-6","displayName":"Claude Opus 4.6"},{"value":"claude-sonnet-4-6","displayName":"Claude Sonnet 4.6"}]`)

	store := NewCommandStore(filepath.Join(t.TempDir(), "commands.json"))
	store.RememberFor(sessionproto.HarnessAgy, "/w1", cmdsRaw)
	store.RememberFor(sessionproto.HarnessAgy, "/w2", cmdsRaw)
	h.m.deps.Store.Commands = store
	toolOf(&h.m.deps, sessionproto.HarnessAgy).CachedModels = func() json.RawMessage { return modelsRaw }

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

	// Client 1 opens first conversation with state_refs=true -> standalone ref-def (no conv) + digest-only conv.state.
	h.call(1, "conv.open", map[string]any{
		"conv":    "a",
		"cwd":     "/w1",
		"options": map[string]any{"state_refs": true},
	})
	msgs1 := stateMsgs(1)
	if len(msgs1) < 2 {
		t.Fatalf("expected ref-def + conv.state for client 1 conv a, got %d: %+v", len(msgs1), msgs1)
	}
	refDef := msgs1[0]
	first := msgs1[1]
	if _, hasConv := refDef["conv"]; hasConv {
		t.Fatalf("ref-def frame must omit conv key: %+v", refDef)
	}
	cmdDigest, _ := refDef["commands_digest"].(string)
	modelDigest, _ := refDef["models_digest"].(string)
	if len(cmdDigest) != 16 || len(modelDigest) != 16 {
		t.Fatalf("expected 16-hex digests on ref-def, got cmd=%q model=%q", cmdDigest, modelDigest)
	}
	if refDef["commands"] == nil || refDef["models"] == nil {
		t.Fatalf("ref-def frame must include full commands & models: %+v", refDef)
	}
	if first["conv"] != "a" || first["commands_digest"] != cmdDigest || first["models_digest"] != modelDigest {
		t.Fatalf("first conv.state must reference matching digests for conv a: %+v", first)
	}
	if _, hasCmd := first["commands"]; hasCmd {
		t.Fatalf("first conv.state should omit inline commands after ref-def: %+v", first["commands"])
	}
	if _, hasModel := first["models"]; hasModel {
		t.Fatalf("first conv.state should omit inline models after ref-def: %+v", first["models"])
	}

	// Client 1 opens a second conversation on same connection -> no new ref-def, digests kept.
	beforeSecond := len(msgs1)
	h.call(1, "conv.open", map[string]any{
		"conv":    "b",
		"cwd":     "/w2",
		"options": map[string]any{"state_refs": true},
	})
	msgs1After := stateMsgs(1)
	if len(msgs1After) != beforeSecond+1 {
		t.Fatalf("second conv.open should emit only 1 digest-only conv.state, got %+v", msgs1After[beforeSecond:])
	}
	second := msgs1After[beforeSecond]
	if second["conv"] != "b" || second["commands_digest"] != cmdDigest || second["models_digest"] != modelDigest {
		t.Fatalf("second conv.open should carry matching digests, got %+v", second)
	}
	if _, hasCmd := second["commands"]; hasCmd {
		t.Fatalf("second conv.open should omit commands when digest already sent: %+v", second["commands"])
	}
	if _, hasModel := second["models"]; hasModel {
		t.Fatalf("second conv.open should omit models when digest already sent: %+v", second["models"])
	}
	refDefWire, _ := json.Marshal(refDef)
	firstWire, _ := json.Marshal(first)
	secondWire, _ := json.Marshal(second)
	if len(secondWire) >= len(refDefWire)+len(firstWire) {
		t.Fatalf("expected deduplicated conv.state to be smaller than initial ref-def+state: initial=%d second=%d", len(refDefWire)+len(firstWire), len(secondWire))
	}

	// Client 2 still gets its own ref-def with full commands & models on its own connection.
	h.call(2, "conv.open", map[string]any{
		"conv":    "a",
		"cwd":     "/w1",
		"options": map[string]any{"state_refs": true},
	})
	c2Msgs := stateMsgs(2)
	if len(c2Msgs) < 2 {
		t.Fatalf("expected ref-def + conv.state for client 2, got %+v", c2Msgs)
	}
	if _, hasConv := c2Msgs[0]["conv"]; hasConv || c2Msgs[0]["commands"] == nil || c2Msgs[0]["models"] == nil || c2Msgs[0]["commands_digest"] != cmdDigest {
		t.Fatalf("client 2 must receive full static metadata ref-def on first open: %+v", c2Msgs[0])
	}
	if c2Msgs[1]["conv"] != "a" || c2Msgs[1]["commands_digest"] != cmdDigest || c2Msgs[1]["commands"] != nil {
		t.Fatalf("client 2 conv.state should carry digest only: %+v", c2Msgs[1])
	}

	// Commands change on conv "a" -> client 1 gets new ref-def + updated digest-only conv.state.
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "go"})
	c1a := h.conv(1, "a")
	l := h.link(0)
	beforeUpdate := len(stateMsgs(1))
	h.feed(c1a, l, busOut(bridgeproto.HarnessAgy, bridgeproto.CommandsUpdatedBody{
		Commands: []bridgeproto.SlashCommand{{Name: "ship", Description: "Ship changes"}},
	}))
	h.call(1, "conv.close", map[string]any{"conv": "a"})
	h.call(1, "conv.close", map[string]any{"conv": "b"})

	var updatedDef, updatedConv map[string]any
	for _, m := range stateMsgs(1)[beforeUpdate:] {
		if m["commands"] != nil {
			updatedDef = m
		} else if updatedDef != nil && m["conv"] == "a" && m["commands_digest"] != nil {
			updatedConv = m
			break
		}
	}
	if updatedDef == nil || updatedDef["conv"] != nil || updatedDef["commands_digest"] == cmdDigest {
		t.Fatalf("changed commands should emit new ref-def without conv and with new digest: %+v", stateMsgs(1)[beforeUpdate:])
	}
	if updatedConv == nil || updatedConv["commands_digest"] != updatedDef["commands_digest"] {
		t.Fatalf("changed commands should emit conv a digest-only state after ref-def: def=%+v conv=%+v", updatedDef, updatedConv)
	}

	// Client 1 disconnects (Manager.Gone) and reconnects -> cache cleared, full commands/models ref-def sent again.
	h.m.Gone(1)
	h.m.Gone(2)
	beforeReopen := len(stateMsgs(1))
	h.call(1, "conv.open", map[string]any{
		"conv":    "c",
		"cwd":     "/w1",
		"options": map[string]any{"state_refs": true},
	})
	reopenedMsgs := stateMsgs(1)[beforeReopen:]
	if len(reopenedMsgs) < 2 {
		t.Fatalf("expected ref-def + conv.state after Manager.Gone, got %+v", reopenedMsgs)
	}
	if reopenedMsgs[0]["conv"] != nil || reopenedMsgs[0]["commands"] == nil || reopenedMsgs[0]["models"] == nil {
		t.Fatalf("after Manager.Gone, reconnected client 1 should receive full commands & models ref-def again: %+v", reopenedMsgs[0])
	}
	if reopenedMsgs[1]["conv"] != "c" || reopenedMsgs[1]["commands"] != nil || reopenedMsgs[1]["models"] != nil {
		t.Fatalf("reopened conv c state should reference digests only: %+v", reopenedMsgs[1])
	}
}

func TestStateRefsLastSlotAndInlineFallback(t *testing.T) {
	sc := newStateRefCache()
	var frames []map[string]json.RawMessage
	send := func(_ int, msg any) { frames = append(frames, msg.(map[string]json.RawMessage)) }
	commands := func(i int) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`[{"name":"cmd%d"}]`, i))
	}
	state := func(i int, models json.RawMessage) {
		frames = nil
		sc.sendState(1, map[string]json.RawMessage{
			"type":     raw("conv.state"),
			"conv":     raw("w1"),
			"commands": commands(i),
			"models":   models,
		}, send)
	}
	for i := range maxClientStateRefs - 1 {
		state(i, raw(nil))
	}
	// 只剩一个位置时，同一帧内可以同时引用命令列表、直接发送模型列表。
	models := json.RawMessage(`[{"value":"new"}]`)
	state(maxClientStateRefs-1, models)
	if len(frames) != 2 || frames[0]["commands"] == nil || frames[0]["models"] != nil {
		t.Fatalf("最后一个位置只应登记命令列表，收到 %s", frames)
	}
	checkMixed := func(i int) {
		t.Helper()
		m := frames[len(frames)-1]
		want := stateFieldDigest(commands(i))
		if m["commands"] != nil || string(m["commands_digest"]) != string(raw(want)) ||
			string(m["models"]) != string(models) || m["models_digest"] != nil {
			t.Fatalf("命令列表应按摘要引用，模型列表应保留原文，收到 %s", m)
		}
	}
	checkMixed(maxClientStateRefs - 1)
	state(0, models)
	if len(frames) != 1 {
		t.Fatalf("容量用尽后不应再发送定义帧，收到 %s", frames)
	}
	checkMixed(0)
}

func TestStateRefsConcurrentSendOrdering(t *testing.T) {
	cmdsRaw := json.RawMessage(`[{"name":"review","description":"Code review"}]`)
	modelsRaw := json.RawMessage(`[{"value":"claude-opus-4-6","displayName":"Claude Opus 4.6"}]`)
	wantCmdDigest := stateFieldDigest(cmdsRaw)
	wantModelDigest := stateFieldDigest(modelsRaw)

	for iter := range 200 {
		sc := newStateRefCache()
		var mu sync.Mutex
		var wire []map[string]any
		send := func(_ int, msg any) {
			b, err := json.Marshal(msg)
			if err != nil {
				t.Errorf("iter %d marshal: %v", iter, err)
				return
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Errorf("iter %d unmarshal: %v", iter, err)
				return
			}
			mu.Lock()
			wire = append(wire, m)
			mu.Unlock()
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, convName := range []string{"w1", "w2"} {
			wg.Add(1)
			go func(name string) {
				defer wg.Done()
				fields := map[string]json.RawMessage{
					"type":     raw("conv.state"),
					"conv":     raw(name),
					"full":     raw(true),
					"commands": cmdsRaw,
					"models":   modelsRaw,
				}
				<-start
				sc.sendState(1, fields, send)
			}(convName)
		}
		close(start)
		wg.Wait()

		if len(wire) != 3 {
			t.Fatalf("iter %d: expected 3 frames (1 ref-def + 2 digest-only), got %d: %+v", iter, len(wire), wire)
		}
		def := wire[0]
		if _, hasConv := def["conv"]; hasConv {
			t.Fatalf("iter %d: first frame must be ref-def without conv, got %+v", iter, def)
		}
		if def["commands"] == nil || def["models"] == nil || def["commands_digest"] != wantCmdDigest || def["models_digest"] != wantModelDigest {
			t.Fatalf("iter %d: first frame must define full commands & models, got %+v", iter, def)
		}
		seenConvs := map[string]bool{}
		for _, f := range wire[1:] {
			name, _ := f["conv"].(string)
			seenConvs[name] = true
			if f["commands"] != nil || f["models"] != nil {
				t.Fatalf("iter %d: conv %q frame must omit inline commands/models: %+v", iter, name, f)
			}
			if f["commands_digest"] != wantCmdDigest || f["models_digest"] != wantModelDigest {
				t.Fatalf("iter %d: conv %q frame digest mismatch: %+v", iter, name, f)
			}
		}
		if !seenConvs["w1"] || !seenConvs["w2"] {
			t.Fatalf("iter %d: missing conv frames: %+v", iter, seenConvs)
		}
	}
}

func TestStateRefsOutboundQueueHeldByConvOrdering(t *testing.T) {
	q := core.NewOutboundQueue(core.OutboundConfig{})
	sc := newStateRefCache()
	cmdsRaw := json.RawMessage(`[{"name":"review","description":"Code review"}]`)
	modelsRaw := json.RawMessage(`[{"value":"claude-opus-4-6","displayName":"Claude Opus 4.6"}]`)
	wantCmdDigest := stateFieldDigest(cmdsRaw)
	wantModelDigest := stateFieldDigest(modelsRaw)

	sendToQ := func(_ int, msg any) {
		b, err := json.Marshal(msg)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		accepted, dropped := q.Enqueue(b)
		if !accepted || dropped {
			t.Fatalf("Enqueue(%s) = (%v, %v), want (true, false)", string(b), accepted, dropped)
		}
	}

	// w1 has a pending >16 KiB bulk conv.items frame, so w1's conv.state will be held in heldByConv["w1"].
	bigBulk := `{"type":"conv.items","conv":"w1","items":[{"kind":"answer","id":"a1","text":"` + strings.Repeat("X", core.BulkLineThreshold+128) + `"}]}`
	if accepted, dropped := q.Enqueue([]byte(bigBulk)); !accepted || dropped {
		t.Fatalf("Enqueue bulk = (%v, %v), want (true, false)", accepted, dropped)
	}

	// w1 sends conv.state with commands/models first; ref-def (no conv) enters controlQ immediately,
	// while w1's own digest-only conv.state stays held behind w1's bulk conv.items.
	sc.sendState(1, map[string]json.RawMessage{
		"type":     raw("conv.state"),
		"conv":     raw("w1"),
		"busy":     raw(false),
		"commands": cmdsRaw,
		"models":   modelsRaw,
	}, sendToQ)

	// w2 sends conv.state referencing the same digests while w1's bulk is still pending.
	sc.sendState(1, map[string]json.RawMessage{
		"type":     raw("conv.state"),
		"conv":     raw("w2"),
		"full":     raw(true),
		"commands": cmdsRaw,
		"models":   modelsRaw,
	}, sendToQ)

	popJSON := func() (core.OutItem, map[string]any) {
		t.Helper()
		it, ok := q.Pop()
		if !ok {
			t.Fatal("unexpected closed OutboundQueue")
		}
		var m map[string]any
		if err := json.Unmarshal(it.Line, &m); err != nil {
			t.Fatalf("unmarshal popped line: %v", err)
		}
		return it, m
	}

	// 1. Standalone ref-def frame MUST pop first (ahead of w2's digest-only conv.state).
	it1, m1 := popJSON()
	if it1.Meta.Type != "conv.state" || it1.Meta.Conv != "" || m1["conv"] != nil {
		t.Fatalf("1st pop must be standalone ref-def without conv, got meta=%+v msg=%+v", it1.Meta, m1)
	}
	if m1["commands"] == nil || m1["models"] == nil || m1["commands_digest"] != wantCmdDigest || m1["models_digest"] != wantModelDigest {
		t.Fatalf("1st pop missing full commands/models or digests: %+v", m1)
	}

	// 2. w2's digest-only conv.state pops second (after ref-def, before w1's bulk).
	it2, m2 := popJSON()
	if it2.Meta.Type != "conv.state" || it2.Meta.Conv != "w2" {
		t.Fatalf("2nd pop must be w2 conv.state, got meta=%+v msg=%+v", it2.Meta, m2)
	}
	if m2["commands"] != nil || m2["models"] != nil || m2["commands_digest"] != wantCmdDigest || m2["models_digest"] != wantModelDigest {
		t.Fatalf("2nd pop must carry digests only: %+v", m2)
	}

	// w1 的引用还在等待大帧。即使 w2 又发来足以填满接收端缓存的不同列表，
	// 整条连接也只能登记固定数量的定义，防止 w1 的定义在引用到达前被淘汰。
	for i := range 128 {
		commands := json.RawMessage(fmt.Sprintf(`[{"name":"cmd%d"}]`, i))
		sc.sendState(1, map[string]json.RawMessage{
			"type": raw("conv.state"), "conv": raw("w2"), "commands": commands,
		}, sendToQ)
		it, m := popJSON()
		digest := stateFieldDigest(commands)
		if i < maxClientStateRefs-2 {
			if it.Meta.Conv != "" || m["commands_digest"] != digest {
				t.Fatalf("第 %d 次更新缺少命令定义，收到 %v", i+1, m)
			}
			it, m = popJSON()
			if m["commands_digest"] != digest || m["commands"] != nil {
				t.Fatalf("第 %d 次更新应引用新定义，收到 %v", i+1, m)
			}
		} else if m["commands_digest"] != nil || m["commands"] == nil {
			t.Fatalf("第 %d 次更新超出容量，应直接发送命令列表，收到 %v", i+1, m)
		}
		if it.Meta.Conv != "w2" {
			t.Fatalf("第 %d 次更新应属于 w2，收到 %v", i+1, m)
		}
	}

	it3, _ := popJSON()
	if !it3.IsBulk || it3.Meta.Type != "conv.items" || it3.Meta.Conv != "w1" {
		t.Fatalf("应收到 w1 的大帧，收到 meta=%+v isBulk=%v", it3.Meta, it3.IsBulk)
	}
	q.FinishBulk("w1")

	it4, m4 := popJSON()
	if it4.Meta.Type != "conv.state" || it4.Meta.Conv != "w1" {
		t.Fatalf("大帧后应收到 w1 的状态，收到 meta=%+v msg=%+v", it4.Meta, m4)
	}
	if m4["commands"] != nil || m4["models"] != nil || m4["commands_digest"] != wantCmdDigest || m4["models_digest"] != wantModelDigest {
		t.Fatalf("w1 的状态应只携带原来的两个摘要，收到 %+v", m4)
	}
}

func TestManagerGoneReleasesBeforeClearingStateRefs(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{
		"conv": "w1", "cwd": "/w",
		"options": map[string]any{"state_refs": true},
	})
	c := h.conv(1, "w1")
	h.call(1, "conv.send", map[string]any{"conv": "w1", "text": "hi"})
	h.feed(c, h.link(0), busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s1"}, bridgeproto.SessionInitBody{
		SessionID: "s1",
		Commands:  []bridgeproto.SlashCommand{{Name: "review"}},
	}))

	h.m.Gone(1)

	h.m.stateRefs.mu.Lock()
	_, leaked := h.m.stateRefs.byClient[1]
	h.m.stateRefs.mu.Unlock()
	if leaked {
		t.Fatal("stateRefs entry for disconnected client 1 leaked after Manager.Gone")
	}
}

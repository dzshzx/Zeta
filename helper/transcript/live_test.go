package transcript

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestThinkingStepLiveFlag(t *testing.T) {
	t.Run("streamed live thinking keeps Live=true and measured Seconds", func(t *testing.T) {
		r := New("p-")
		r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.MessageStartBody{MessageID: "m1"}, 1000)
		r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentDeltaBody{
			MessageID: "m1", BlockIndex: 0, BlockKind: "thinking", Delta: "step 1",
		}, 1000)
		if !r.Items[0].Steps[0].Live || !r.Items[0].Steps[0].Running {
			t.Fatalf("running streamed thinking = %+v, want Live=true Running=true", r.Items[0].Steps[0])
		}
		r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentBlockStopBody{
			MessageID: "m1", BlockIndex: 0, BlockKind: "thinking",
		}, 3500)
		r.ApplyAssistantAt(Message{
			ID:      "m1",
			Content: Content{Blocks: []Block{{Type: "thinking", Thinking: "step 1 complete"}}},
		}, false, 3600)

		s := r.Items[0].Steps[0]
		if !s.Live || s.Running || s.Seconds != 2 {
			t.Fatalf("finalized streamed thinking = %+v, want Live=true Running=false Seconds=2", s)
		}
	})

	t.Run("live direct assistant without stream deltas sets Live=true and keeps Seconds=0", func(t *testing.T) {
		r := New("p-")
		r.ApplyAssistantAt(Message{
			ID:      "m2",
			Content: Content{Blocks: []Block{{Type: "thinking", Thinking: "direct live thinking"}}},
		}, false, 5000)

		s := r.Items[0].Steps[0]
		if !s.Live || s.Running || s.Seconds != 0 {
			t.Fatalf("direct live thinking = %+v, want Live=true Running=false Seconds=0", s)
		}

		// Via bus AssistantMessageBody (history=false)
		rBus := New("b-")
		rBus.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.AssistantMessageBody{
			MessageID: "mb1",
			Blocks:    []bridgeproto.ContentBlock{{Type: "thinking", Thinking: "bus direct thinking"}},
		}, 6000)
		sb := rBus.Items[0].Steps[0]
		if !sb.Live || sb.Running || sb.Seconds != 0 {
			t.Fatalf("bus direct thinking = %+v, want Live=true Running=false Seconds=0", sb)
		}
	})

	t.Run("interrupted live thinking keeps Live=true and does not forge Seconds", func(t *testing.T) {
		r := New("p-")
		r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.MessageStartBody{MessageID: "m3"}, 1000)
		r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentDeltaBody{
			MessageID: "m3", BlockIndex: 0, BlockKind: "thinking", Delta: "interrupted thinking",
		}, 1000)
		r.FinishTurnAt(false, 4000)

		s := r.Items[0].Steps[0]
		if !s.Live || s.Running || s.Seconds != 0 {
			t.Fatalf("interrupted live thinking = %+v, want Live=true Running=false Seconds=0", s)
		}
	})

	t.Run("history replay always leaves Live=false and omits live in JSON", func(t *testing.T) {
		r := New("h-")
		r.ApplyAssistantAt(Message{
			ID:      "m4",
			Content: Content{Blocks: []Block{{Type: "thinking", Thinking: "replayed history thinking"}}},
		}, true, 7000)

		s := r.Items[0].Steps[0]
		if s.Live || s.Running || s.Seconds != 0 {
			t.Fatalf("history thinking = %+v, want Live=false Running=false Seconds=0", s)
		}
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		if strings.Contains(string(raw), `"live"`) {
			t.Fatalf("history thinking JSON must omit live field, got %s", raw)
		}
	})
}

package transcript

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func BenchmarkApplyBusFrameStream1000(b *testing.B) {
	const (
		turns        = 5
		deltasPerBlk = 100
	)
	msgIDs := []string{"m1", "m2", "m3", "m4", "m5"}
	b.ReportAllocs()
	for b.Loop() {
		r := New("bench-")
		for t := range turns {
			mid := msgIDs[t]
			now := int64(1000 + t*1000)
			r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.MessageStartBody{MessageID: mid}, now)
			for i := range deltasPerBlk {
				r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentDeltaBody{
					MessageID: mid, BlockIndex: 0, BlockKind: "thinking", Delta: "think ",
				}, now+int64(i))
			}
			r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentBlockStopBody{
				MessageID: mid, BlockIndex: 0, BlockKind: "thinking",
			}, now+200)
			for i := range deltasPerBlk {
				r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentDeltaBody{
					MessageID: mid, BlockIndex: 1, BlockKind: "text", Delta: "hello ",
				}, now+300+int64(i))
			}
			r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentBlockStopBody{
				MessageID: mid, BlockIndex: 1, BlockKind: "text",
			}, now+500)
		}
		if len(r.Items) != turns*2 {
			b.Fatalf("unexpected items: %d", len(r.Items))
		}
	}
}

package hubtest

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

func TestCallUint64(t *testing.T) {
	cases := []struct {
		name string
		val  any
		want uint64
	}{
		{"uint64", uint64(7), 7},
		{"uint", uint(3), 3},
		{"uint32", uint32(5), 5},
		{"int", int(4), 4},
		{"intNegative", int(-2), 0},
		{"int64", int64(9), 9},
		{"int64Negative", int64(-1), 0},
		{"int32", int32(2), 2},
		{"floatInt", float64(6), 6},
		{"floatZero", float64(0), 0},
		{"floatNegative", float64(-1), 0},
		{"floatFrac", float64(1.5), 0},
		{"floatSmallFrac", float64(0.5), 0},
		{"floatNaN", math.NaN(), 0},
		{"floatPosInf", math.Inf(1), 0},
		{"floatOverflow", float64(0x1p64), 0},
		{"floatLargeOverflow", float64(1e20), 0},
		{"jsonNumber", json.Number("12"), 12},
		{"jsonNumberInvalid", json.Number("-3"), 0},
		{"jsonNumberFrac", json.Number("1.5"), 0},
		{"missing", nil, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Call{Params: map[string]any{"fence": tc.val}}
			if got := c.Uint64("fence"); got != tc.want {
				t.Fatalf("Uint64(%v) = %d, want %d", tc.val, got, tc.want)
			}
		})
	}
}

func TestOpenRecordedSyncAndEcho(t *testing.T) {
	lines := OpenRecorded(Call{Params: map[string]any{
		"conv":    "w9",
		"session": "s-custom",
		"slot":    "fg",
		"fence":   uint64(4),
	}})
	if len(lines) != 2 {
		t.Fatalf("冷开历史期望 2 帧，实际 %d", len(lines))
	}
	var st struct {
		Type    string `json:"type"`
		Conv    string `json:"conv"`
		Session string `json:"session"`
		Earlier int    `json:"earlier"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &st); err != nil {
		t.Fatal(err)
	}
	if st.Type != "conv.state" || st.Conv != "w9" || st.Session != "s-custom" {
		t.Fatalf("conv.state 回显不对：%+v", st)
	}
	var it struct {
		Type       string            `json:"type"`
		Conv       string            `json:"conv"`
		Slot       string            `json:"slot"`
		Fence      uint64            `json:"fence"`
		Epoch      string            `json:"epoch"`
		Digest     string            `json:"digest"`
		PrevDigest string            `json:"prev_digest"`
		Items      []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &it); err != nil {
		t.Fatal(err)
	}
	if it.Type != "conv.items" || it.Conv != "w9" || it.Slot != "fg" || it.Fence != 4 || len(it.Items) == 0 {
		t.Fatalf("conv.items 回显不对：%+v (items=%d)", it, len(it.Items))
	}

	// 携带匹配 sync 游标时返回 items_sync:"unchanged" 并跳过 conv.items
	unchanged := OpenRecorded(Call{Params: map[string]any{
		"conv":    "w10",
		"session": "s-custom",
		"slot":    "fg",
		"fence":   uint64(5),
		"sync": &coreapi.SyncHint{
			Epoch:      it.Epoch,
			Count:      len(it.Items),
			Digest:     it.Digest,
			PrevDigest: it.PrevDigest,
			Earlier:    st.Earlier,
		},
	}})
	if len(unchanged) != 1 {
		t.Fatalf("游标匹配时应跳过 conv.items，实际返回 %d 帧", len(unchanged))
	}
	var st2 struct {
		Conv       string `json:"conv"`
		Session    string `json:"session"`
		ItemsSync  string `json:"items_sync"`
		ItemsEpoch string `json:"items_epoch"`
	}
	if err := json.Unmarshal([]byte(unchanged[0]), &st2); err != nil {
		t.Fatal(err)
	}
	if st2.Conv != "w10" || st2.Session != "s-custom" || st2.ItemsSync != "unchanged" || st2.ItemsEpoch != it.Epoch {
		t.Fatalf("unchanged 状态不对：%+v", st2)
	}

	// 后台打开不带 slot/fence 时应删除对应键
	bg := OpenRecorded(Call{Params: map[string]any{"conv": "w11"}})
	if len(bg) != 2 {
		t.Fatalf("新对话期望 2 帧，实际 %d", len(bg))
	}
	var bgItems map[string]any
	if err := json.Unmarshal([]byte(bg[1]), &bgItems); err != nil {
		t.Fatal(err)
	}
	if _, ok := bgItems["slot"]; ok {
		t.Fatalf("后台打开不应带 slot：%s", bg[1])
	}
	if _, ok := bgItems["fence"]; ok {
		t.Fatalf("后台打开不应带 fence：%s", bg[1])
	}

	// RecordedOpen("open", c) 即使带 session 也保持空条目，但正确回显 session、slot 与 fence
	emptyExisting := RecordedOpen("open", Call{Params: map[string]any{
		"conv":    "w12",
		"session": "s-empty",
		"slot":    "fg",
		"fence":   uint64(6),
	}})
	if len(emptyExisting) != 2 {
		t.Fatalf("RecordedOpen(open) 期望 2 帧，实际 %d", len(emptyExisting))
	}
	var emptySt struct {
		Conv    string `json:"conv"`
		Session string `json:"session"`
	}
	if err := json.Unmarshal([]byte(emptyExisting[0]), &emptySt); err != nil {
		t.Fatal(err)
	}
	if emptySt.Conv != "w12" || emptySt.Session != "s-empty" {
		t.Fatalf("RecordedOpen(open) conv.state 回显不对：%+v", emptySt)
	}
	var emptyIt struct {
		Conv  string            `json:"conv"`
		Slot  string            `json:"slot"`
		Fence uint64            `json:"fence"`
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(emptyExisting[1]), &emptyIt); err != nil {
		t.Fatal(err)
	}
	if emptyIt.Conv != "w12" || emptyIt.Slot != "fg" || emptyIt.Fence != 6 || len(emptyIt.Items) != 0 {
		t.Fatalf("RecordedOpen(open) conv.items 回显不对：%+v", emptyIt)
	}
}

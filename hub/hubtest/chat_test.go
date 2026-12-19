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
	type stateFrame struct {
		Type            string `json:"type"`
		Conv            string `json:"conv"`
		Session         string `json:"session"`
		Earlier         int    `json:"earlier"`
		ItemsSync       string `json:"items_sync"`
		ItemsEpoch      string `json:"items_epoch"`
		ItemsDigest     string `json:"items_digest"`
		ItemsPrevDigest string `json:"items_prev_digest"`
	}
	type itemsFrame struct {
		Type       string            `json:"type"`
		Conv       string            `json:"conv"`
		Slot       string            `json:"slot"`
		Fence      uint64            `json:"fence"`
		Epoch      string            `json:"epoch"`
		Digest     string            `json:"digest"`
		PrevDigest string            `json:"prev_digest"`
		Items      []json.RawMessage `json:"items"`
	}
	decode := func(line string, dst any) {
		t.Helper()
		if err := json.Unmarshal([]byte(line), dst); err != nil {
			t.Fatal(err)
		}
	}

	lines := OpenRecorded(Call{Params: map[string]any{
		"conv":    "w9",
		"session": "s-custom",
		"slot":    "fg",
		"fence":   uint64(4),
	}})
	if len(lines) != 2 {
		t.Fatalf("冷开历史期望 2 帧，实际 %d", len(lines))
	}
	var st stateFrame
	decode(lines[0], &st)
	if st.Type != "conv.state" || st.Conv != "w9" || st.Session != "s-custom" {
		t.Fatalf("conv.state 回显不对：%+v", st)
	}
	var it itemsFrame
	decode(lines[1], &it)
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
	var st2 stateFrame
	decode(unchanged[0], &st2)
	if st2.Type != "conv.state" || st2.Conv != "w10" || st2.Session != "s-custom" ||
		st2.ItemsSync != "unchanged" || st2.ItemsEpoch != it.Epoch ||
		st2.ItemsDigest != it.Digest || st2.ItemsPrevDigest != it.PrevDigest {
		t.Fatalf("unchanged 状态不对：%+v", st2)
	}

	// 后台打开不带 slot/fence 时应删除对应键
	bg := OpenRecorded(Call{Params: map[string]any{"conv": "w11"}})
	if len(bg) != 2 {
		t.Fatalf("新对话期望 2 帧，实际 %d", len(bg))
	}
	var bgItems map[string]any
	decode(bg[1], &bgItems)
	if _, ok := bgItems["slot"]; ok {
		t.Fatalf("后台打开不应带 slot：%s", bg[1])
	}
	if _, ok := bgItems["fence"]; ok {
		t.Fatalf("后台打开不应带 fence：%s", bg[1])
	}

	// OpenEmpty 即使带 session 也保持空条目，但正确回显 session、slot 与 fence
	emptyExisting := OpenEmpty(Call{Params: map[string]any{
		"conv":    "w12",
		"session": "s-empty",
		"slot":    "fg",
		"fence":   uint64(6),
	}})
	if len(emptyExisting) != 2 {
		t.Fatalf("OpenEmpty 期望 2 帧，实际 %d", len(emptyExisting))
	}
	var emptySt stateFrame
	decode(emptyExisting[0], &emptySt)
	if emptySt.Type != "conv.state" || emptySt.Conv != "w12" || emptySt.Session != "s-empty" {
		t.Fatalf("OpenEmpty conv.state 回显不对：%+v", emptySt)
	}
	var emptyIt itemsFrame
	decode(emptyExisting[1], &emptyIt)
	if emptyIt.Type != "conv.items" || emptyIt.Conv != "w12" || emptyIt.Slot != "fg" || emptyIt.Fence != 6 || emptyIt.Items == nil || len(emptyIt.Items) != 0 {
		t.Fatalf("OpenEmpty conv.items 回显不对：%+v", emptyIt)
	}

	// OpenEmpty 携带匹配空游标时返回 1 帧 items_sync:"unchanged"，并显式带出空串 items_digest/items_prev_digest
	emptyUnchanged := OpenEmpty(Call{Params: map[string]any{
		"conv":    "w13",
		"session": "s-empty",
		"slot":    "fg",
		"fence":   uint64(7),
		"sync": &coreapi.SyncHint{
			Epoch:   emptyIt.Epoch,
			Count:   0,
			Digest:  "",
			Earlier: emptySt.Earlier,
		},
	}})
	if len(emptyUnchanged) != 1 {
		t.Fatalf("空对话游标匹配时应跳过 conv.items，实际返回 %d 帧", len(emptyUnchanged))
	}
	var emptyUnchangedMap map[string]any
	decode(emptyUnchanged[0], &emptyUnchangedMap)
	if emptyUnchangedMap["type"] != "conv.state" || emptyUnchangedMap["conv"] != "w13" ||
		emptyUnchangedMap["session"] != "s-empty" || emptyUnchangedMap["items_sync"] != "unchanged" ||
		emptyUnchangedMap["items_epoch"] != emptyIt.Epoch {
		t.Fatalf("OpenEmpty unchanged 状态不对：%v", emptyUnchangedMap)
	}
	for _, k := range []string{"items_digest", "items_prev_digest"} {
		v, ok := emptyUnchangedMap[k]
		if !ok || v != "" {
			t.Fatalf("OpenEmpty unchanged 应显式写出 %s=\"\"，实际存在=%v 值=%#v", k, ok, v)
		}
	}
}

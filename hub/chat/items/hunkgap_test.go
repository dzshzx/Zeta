package items

import "testing"

func TestHunkGapLines(t *testing.T) {
	prevNormal := Hunk{Lines: []Line{
		{Kind: Context, Text: "a", Old: 10, New: 10},
		{Kind: Added, Text: "b", Old: 0, New: 11},
	}}
	nextNormal := Hunk{Lines: []Line{
		{Kind: Context, Text: "c", Old: 20, New: 21},
	}}
	if got := HunkGapLines(prevNormal, nextNormal, false); got != 0 {
		t.Fatalf("unnumbered gap = %d, want 0", got)
	}
	if got := HunkGapLines(prevNormal, nextNormal, true); got != 9 {
		t.Fatalf("normal gap = %d, want 9", got)
	}

	// 纯删除 hunk 作为前段：无 New>0 行，回退 Old 行号计算
	prevPureDel := Hunk{Lines: []Line{
		{Kind: Removed, Text: "del1", Old: 11, New: 0},
		{Kind: Removed, Text: "del2", Old: 12, New: 0},
	}}
	nextAfterDel := Hunk{Lines: []Line{
		{Kind: Context, Text: "ctx", Old: 20, New: 18},
	}}
	if got := HunkGapLines(prevPureDel, nextAfterDel, true); got != 7 {
		t.Fatalf("pure-delete prev gap = %d, want 7", got)
	}

	// 纯删除 hunk 作为后段：无 New>0 行，回退 Old 行号计算
	prevBeforeDel := Hunk{Lines: []Line{
		{Kind: Context, Text: "ctx", Old: 10, New: 10},
		{Kind: Added, Text: "add", Old: 0, New: 11},
	}}
	nextPureDel := Hunk{Lines: []Line{
		{Kind: Removed, Text: "del", Old: 20, New: 0},
	}}
	if got := HunkGapLines(prevBeforeDel, nextPureDel, true); got != 9 {
		t.Fatalf("pure-delete next gap = %d, want 9", got)
	}

	// 相邻 hunk 无间隔
	adjNext := Hunk{Lines: []Line{{Kind: Context, Text: "adj", Old: 11, New: 12}}}
	if got := HunkGapLines(prevNormal, adjNext, true); got != 0 {
		t.Fatalf("adjacent gap = %d, want 0", got)
	}
}

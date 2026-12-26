package thinktranslate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

type segmentGoldenCase struct {
	Name     string            `json:"name"`
	Running  bool              `json:"running"`
	Input    string            `json:"input"`
	Segments []ThinkingSegment `json:"segments"`
}

func concatSegments(segs []ThinkingSegment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Text)
		b.WriteString(s.Separator)
	}
	return b.String()
}

func TestSplitThinkingSegments_Golden(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "segments_golden.json"))
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var cases []segmentGoldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("unmarshal golden: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("golden fixture is empty")
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			got := SplitThinkingSegments(tc.Input, tc.Running)
			if got == nil {
				got = []ThinkingSegment{}
			}
			if !reflect.DeepEqual(got, tc.Segments) {
				gotJSON, _ := json.MarshalIndent(got, "", "  ")
				wantJSON, _ := json.MarshalIndent(tc.Segments, "", "  ")
				t.Fatalf("segments mismatch:\ngot:\n%s\nwant:\n%s", gotJSON, wantJSON)
			}
			if rebuilt := concatSegments(got); rebuilt != tc.Input {
				t.Fatalf("lossy split: rebuilt %q != input %q", rebuilt, tc.Input)
			}
		})
	}
}

func TestSplitThinkingSegments_LongMultiParagraphAndPrefixStability(t *testing.T) {
	// Simulate the real 18,240-char / 49-paragraph thinking block (~372 chars per paragraph).
	para := "Component inspection reveals that ThinkingStepDetail utilizes StreamingMarkdown nested within FoldBlock inside TimelineNode, invalidating the initial alignment line proposal. Alternative layout strategies require rigorous evaluation to achieve coordinate-exact rendering without mutating layout state across frames during incremental updates and scroll recycling passes."
	paras := make([]string, 49)
	for i := range paras {
		paras[i] = para + " [" + strings.Repeat("a", i%5+1) + "]"
	}
	full := strings.Join(paras, "\n\n")
	if got := utf8.RuneCountInString(full); got < 17_000 {
		t.Fatalf("fixture too short: %d runes", got)
	}

	finalSegs := SplitThinkingSegments(full, false)
	if rebuilt := concatSegments(finalSegs); rebuilt != full {
		t.Fatal("final split did not reconstruct original verbatim")
	}
	if len(finalSegs) < 10 || len(finalSegs) > 20 {
		t.Fatalf("expected 10..20 segments for ~18k 49-para block, got %d", len(finalSegs))
	}
	for i, seg := range finalSegs {
		if seg.Open {
			t.Fatalf("final segment %d unexpectedly open", i)
		}
		if seg.Passthrough {
			t.Fatalf("final segment %d unexpectedly passthrough", i)
		}
		if r := utf8.RuneCountInString(seg.Text); r > DefaultSegmentSoftMaxRunes {
			t.Fatalf("segment %d rune count = %d, exceeds soft max %d", i, r, DefaultSegmentSoftMaxRunes)
		}
	}

	// Prefix stability invariant: as text grows monotonically while running=true,
	// every finalized (Open=false) segment must be byte-for-byte identical to the
	// corresponding prefix segment of finalSegs, and there is at most one trailing Open=true segment.
	prevClosedCount := 0
	for cut := 1; cut < len(full); cut += 137 {
		prefix := full[:cut]
		liveSegs := SplitThinkingSegments(prefix, true)
		if rebuilt := concatSegments(liveSegs); rebuilt != prefix {
			t.Fatalf("cut=%d: lossy live split", cut)
		}
		openCount := 0
		closedCount := 0
		for i, seg := range liveSegs {
			if seg.Open {
				openCount++
				if i != len(liveSegs)-1 {
					t.Fatalf("cut=%d: open segment at non-final index %d/%d", cut, i, len(liveSegs))
				}
				continue
			}
			closedCount++
			if i >= len(finalSegs) {
				t.Fatalf("cut=%d: closed segment %d out of range of finalSegs(%d)", cut, i, len(finalSegs))
			}
			if seg.Text != finalSegs[i].Text || seg.Passthrough != finalSegs[i].Passthrough {
				t.Fatalf("cut=%d: prefix stability broken at seg %d:\nlive=%q\nfinal=%q", cut, i, seg.Text, finalSegs[i].Text)
			}
		}
		if openCount > 1 {
			t.Fatalf("cut=%d: expected at most 1 open segment, got %d", cut, openCount)
		}
		if closedCount < prevClosedCount {
			t.Fatalf("cut=%d: closed segment count regressed %d -> %d", cut, prevClosedCount, closedCount)
		}
		prevClosedCount = closedCount
	}
}

func TestSplitThinkingSegments_OversizedSingleParagraphSubdivision(t *testing.T) {
	// 1. Line-based subdivision (> 1,800 runes single paragraph with single newlines).
	line := strings.Repeat("word ", 60) // 300 chars
	linesPara := strings.Join([]string{line, line, line, line, line, line, line, line}, "\n")
	segs := SplitThinkingSegments(linesPara, false)
	if concatSegments(segs) != linesPara {
		t.Fatal("oversized line-broken paragraph was not losslessly reconstructed")
	}
	if len(segs) < 2 {
		t.Fatalf("expected oversized paragraph to split, got %d segments", len(segs))
	}
	for i, seg := range segs {
		if r := utf8.RuneCountInString(seg.Text); r > DefaultSegmentSoftMaxRunes {
			t.Fatalf("sub-segment %d exceeds soft max: %d > %d", i, r, DefaultSegmentSoftMaxRunes)
		}
	}

	// 2. Sentence-boundary subdivision (single line, no newlines).
	sentence := "This is a complete analytical sentence verifying boundary cuts carefully. "
	singleLine := strings.Repeat(sentence, 40) // ~2960 chars
	segs2 := SplitThinkingSegments(singleLine, false)
	if concatSegments(segs2) != singleLine {
		t.Fatal("oversized single-line paragraph was not losslessly reconstructed")
	}
	if len(segs2) < 2 {
		t.Fatalf("expected oversized single-line paragraph to split, got %d", len(segs2))
	}
	for i, seg := range segs2 {
		if r := utf8.RuneCountInString(seg.Text); r > DefaultSegmentSoftMaxRunes {
			t.Fatalf("sentence sub-segment %d exceeds soft max: %d", i, r)
		}
	}
	if !strings.HasSuffix(strings.TrimRight(segs2[0].Text, " "), ".") {
		t.Fatalf("expected first sub-segment to end at sentence boundary, got tail %q", segs2[0].Text[len(segs2[0].Text)-20:])
	}

	// 3. Hard rune cut (continuous CJK / token without spaces or punctuation).
	giantToken := strings.Repeat("测", 4000)
	segs3 := SplitThinkingSegments(giantToken, false)
	if concatSegments(segs3) != giantToken {
		t.Fatal("giant CJK token was not losslessly reconstructed")
	}
	if len(segs3) != 3 {
		t.Fatalf("expected 3 segments for 4000 runes with 1800 soft max, got %d", len(segs3))
	}
	for i, seg := range segs3 {
		if !utf8.ValidString(seg.Text) || utf8.RuneCountInString(seg.Text) > DefaultSegmentSoftMaxRunes {
			t.Fatalf("invalid or oversized rune cut at %d: len=%d", i, utf8.RuneCountInString(seg.Text))
		}
	}
}

func TestSplitThinkingSegments_RuneByRunePrefixStabilityWithFencesAndIndents(t *testing.T) {
	full := strings.Join([]string{
		"  ",
		"Short lead-in before inline backticks.",
		"```inline``` continues on the same line without opening a fence.",
		"",
		"Component inspection reveals that ThinkingStepDetail utilizes StreamingMarkdown nested within FoldBlock inside TimelineNode, invalidating the initial alignment line proposal.",
		"  - indented bullet that starts with spaces before text arrives",
		"```foo`bar backtick in info string stays prose",
		"",
		"```go",
		"func demo() {",
		"```more_not_close",
		"",
		"	println(\"ok\")",
		"}",
		"```",
		"",
		"~~~txt",
		"inside tilde fence",
		"~~~not_close",
		"~~~",
		"",
		"Final paragraph after fences to confirm transition to running=false keeps every closed prefix verbatim.",
	}, "\n")

	finalSegs := SplitThinkingSegments(full, false)
	if rebuilt := concatSegments(finalSegs); rebuilt != full {
		t.Fatal("final split did not reconstruct torture fixture verbatim")
	}

	var prevClosed []ThinkingSegment
	runes := []rune(full)
	for cut := 1; cut <= len(runes); cut++ {
		prefix := string(runes[:cut])
		liveSegs := SplitThinkingSegments(prefix, true)
		if rebuilt := concatSegments(liveSegs); rebuilt != prefix {
			t.Fatalf("cut=%d: lossy live split", cut)
		}
		openCount := 0
		var closedNow []ThinkingSegment
		for i, seg := range liveSegs {
			if seg.Open {
				openCount++
				if i != len(liveSegs)-1 {
					t.Fatalf("cut=%d: open segment at non-final index %d/%d", cut, i, len(liveSegs))
				}
				continue
			}
			closedNow = append(closedNow, seg)
		}
		if openCount > 1 {
			t.Fatalf("cut=%d: expected at most 1 open segment, got %d", cut, openCount)
		}
		if len(closedNow) < len(prevClosed) {
			t.Fatalf("cut=%d (%q): closed segment count regressed %d -> %d", cut, prefix[max(0, len(prefix)-24):], len(prevClosed), len(closedNow))
		}
		for i := range prevClosed {
			if closedNow[i].Text != prevClosed[i].Text || closedNow[i].Passthrough != prevClosed[i].Passthrough {
				t.Fatalf("cut=%d: closed seg %d mutated:\nprev=%+v\nnow=%+v", cut, i, prevClosed[i], closedNow[i])
			}
		}
		for i, seg := range closedNow {
			if i >= len(finalSegs) {
				t.Fatalf("cut=%d: closed seg %d out of finalSegs(%d)", cut, i, len(finalSegs))
			}
			if seg.Text != finalSegs[i].Text || seg.Passthrough != finalSegs[i].Passthrough {
				t.Fatalf("cut=%d: closed seg %d differs from final:\nlive=%+v\nfinal=%+v", cut, i, seg, finalSegs[i])
			}
		}
		prevClosed = closedNow
	}
}

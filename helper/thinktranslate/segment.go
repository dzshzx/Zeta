package thinktranslate

import (
	"strings"
	"unicode/utf8"
)

const (
	// DefaultFirstSegmentMinRunes is the minimum rune count required to flush the
	// first finalized prose segment, prioritizing fast time-to-first-translation.
	DefaultFirstSegmentMinRunes = 160
	// DefaultSegmentMinRunes is the target minimum rune count for greedy merging
	// of subsequent finalized prose segments.
	DefaultSegmentMinRunes = 1000
	// DefaultSegmentSoftMaxRunes is the soft rune ceiling per prose segment;
	// oversized single paragraphs are subdivided along line/sentence/space/rune boundaries.
	DefaultSegmentSoftMaxRunes = 1800
)

// ThinkingSegment represents one deterministic segment of a thinking block.
// Concatenating seg.Text + seg.Separator across all segments reproduces the input verbatim.
type ThinkingSegment struct {
	Text        string `json:"text"`
	Separator   string `json:"separator"`
	Passthrough bool   `json:"passthrough"`
	Open        bool   `json:"open"`
}

type rawLine struct {
	start      int
	contentEnd int
	end        int
	hasNewline bool
}

type atomicBlock struct {
	text          string
	sep           string
	passthrough   bool
	isFence       bool
	unclosedFence bool
	hasBlankAfter bool
}

// SplitThinkingSegments splits a thinking block into deterministic, prefix-stable
// segments suitable for incremental streaming translation and progressive rendering.
//
// When running is true, unclosed trailing prose or an unclosed fenced code block is
// returned as at most one trailing segment with Open == true. Finalized (Open == false)
// segments are strictly prefix-stable as text grows and when running transitions to false.
func SplitThinkingSegments(src string, running bool) []ThinkingSegment {
	if src == "" {
		return nil
	}
	lines := splitRawLines(src)
	blocks := parseAtomicBlocks(src, lines, running)
	if len(blocks) == 0 {
		return nil
	}

	var out []ThinkingSegment
	seenFirstProse := false
	bufHas := false
	bufText := ""
	bufSep := ""
	bufRunes := 0

	flushBuf := func(open bool) {
		if !bufHas {
			return
		}
		out = append(out, ThinkingSegment{
			Text:        bufText,
			Separator:   bufSep,
			Passthrough: false,
			Open:        open,
		})
		if !open {
			seenFirstProse = true
		}
		bufHas = false
		bufText = ""
		bufSep = ""
		bufRunes = 0
	}

	appendToBuf := func(text, sep string) {
		if !bufHas {
			bufText = text
			bufSep = sep
			bufRunes = utf8.RuneCountInString(text)
			bufHas = true
			return
		}
		bufText = bufText + bufSep + text
		bufSep = sep
		bufRunes = utf8.RuneCountInString(bufText)
	}

	minTarget := func() int {
		if !seenFirstProse {
			return DefaultFirstSegmentMinRunes
		}
		return DefaultSegmentMinRunes
	}

	for idx, blk := range blocks {
		isLast := idx == len(blocks)-1
		blkOpen := false
		if running && isLast {
			if blk.isFence {
				blkOpen = blk.unclosedFence
			} else if !blk.passthrough {
				blkOpen = !blk.hasBlankAfter
			}
		}

		if blk.passthrough {
			if bufHas {
				flushBuf(false)
			}
			out = append(out, ThinkingSegment{
				Text:        blk.text,
				Separator:   blk.sep,
				Passthrough: true,
				Open:        blkOpen,
			})
			continue
		}

		if blkOpen {
			appendToBuf(blk.text, blk.sep)
			flushBuf(true)
			continue
		}

		blkRunes := utf8.RuneCountInString(blk.text)
		if blkRunes > DefaultSegmentSoftMaxRunes {
			if bufHas {
				flushBuf(false)
			}
			out = append(out, subdivideOversizedProse(blk.text, blk.sep)...)
			seenFirstProse = true
			continue
		}

		if bufHas {
			combined := bufRunes + utf8.RuneCountInString(bufSep) + blkRunes
			if combined > DefaultSegmentSoftMaxRunes {
				flushBuf(false)
			}
		}
		appendToBuf(blk.text, blk.sep)
		if bufRunes >= minTarget() {
			flushBuf(false)
		}
	}

	if bufHas {
		flushBuf(running)
	}
	return out
}

func splitRawLines(src string) []rawLine {
	var lines []rawLine
	start := 0
	for start < len(src) {
		nl := strings.IndexByte(src[start:], '\n')
		var end, contentEnd int
		if nl >= 0 {
			end = start + nl + 1
			contentEnd = start + nl
			if contentEnd > start && src[contentEnd-1] == '\r' {
				contentEnd--
			}
		} else {
			end = len(src)
			contentEnd = end
		}
		lines = append(lines, rawLine{start: start, contentEnd: contentEnd, end: end, hasNewline: nl >= 0})
		start = end
	}
	return lines
}

func isBlankLine(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' && s[i] != '\t' {
			return false
		}
	}
	return true
}

func parseFenceOpen(content string) (byte, int, bool) {
	trimmed := strings.TrimLeft(content, " \t")
	leading := len(content) - len(trimmed)
	if leading > 3 {
		return 0, 0, false
	}
	if !strings.HasPrefix(trimmed, "```") && !strings.HasPrefix(trimmed, "~~~") {
		return 0, 0, false
	}
	ch := trimmed[0]
	n := countLeadingByte(trimmed, ch)
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func isFenceClose(content string, fenceChar byte, fenceLen int) bool {
	trimmed := strings.TrimLeft(content, " \t")
	leading := len(content) - len(trimmed)
	if leading > 3 || len(trimmed) < fenceLen || trimmed[0] != fenceChar {
		return false
	}
	n := countLeadingByte(trimmed, fenceChar)
	return n >= fenceLen && isBlankLine(trimmed[n:])
}

func parseAtomicBlocks(src string, lines []rawLine, running bool) []atomicBlock {
	var blocks []atomicBlock
	i := 0
	n := len(lines)

	lineComplete := func(idx int) bool {
		return !running || lines[idx].hasNewline
	}
	isCompleteBlank := func(idx int) bool {
		return lineComplete(idx) && isBlankLine(src[lines[idx].start:lines[idx].contentEnd])
	}
	tryFenceOpen := func(idx int) (byte, int, bool) {
		if !lineComplete(idx) {
			return 0, 0, false
		}
		return parseFenceOpen(src[lines[idx].start:lines[idx].contentEnd])
	}

	if i < n && isCompleteBlank(i) {
		start := lines[i].start
		end := lines[i].end
		i++
		for i < n && isCompleteBlank(i) {
			end = lines[i].end
			i++
		}
		blocks = append(blocks, atomicBlock{
			text:          "",
			sep:           src[start:end],
			passthrough:   true,
			hasBlankAfter: true,
		})
	}

	for i < n {
		if ch, flen, ok := tryFenceOpen(i); ok {
			start := lines[i].start
			bodyEnd := lines[i].contentEnd
			endWithEOL := lines[i].end
			i++
			closed := false
			for i < n {
				bodyEnd = lines[i].contentEnd
				endWithEOL = lines[i].end
				if lineComplete(i) && isFenceClose(src[lines[i].start:lines[i].contentEnd], ch, flen) {
					closed = true
					i++
					break
				}
				i++
			}
			if !closed {
				blocks = append(blocks, atomicBlock{
					text:          src[start:endWithEOL],
					sep:           "",
					passthrough:   true,
					isFence:       true,
					unclosedFence: true,
				})
				continue
			}
			sepStart := bodyEnd
			sepEnd := endWithEOL
			hasBlank := false
			for i < n && isCompleteBlank(i) {
				sepEnd = lines[i].end
				hasBlank = true
				i++
			}
			blocks = append(blocks, atomicBlock{
				text:          src[start:sepStart],
				sep:           src[sepStart:sepEnd],
				passthrough:   true,
				isFence:       true,
				unclosedFence: false,
				hasBlankAfter: hasBlank,
			})
			continue
		}

		start := lines[i].start
		bodyEnd := lines[i].contentEnd
		endWithEOL := lines[i].end
		i++
		for i < n {
			if isCompleteBlank(i) {
				break
			}
			if _, _, ok := tryFenceOpen(i); ok {
				break
			}
			bodyEnd = lines[i].contentEnd
			endWithEOL = lines[i].end
			i++
		}
		sepStart := bodyEnd
		sepEnd := endWithEOL
		hasBlank := false
		for i < n && isCompleteBlank(i) {
			sepEnd = lines[i].end
			hasBlank = true
			i++
		}
		blocks = append(blocks, atomicBlock{
			text:          src[start:sepStart],
			sep:           src[sepStart:sepEnd],
			passthrough:   false,
			isFence:       false,
			hasBlankAfter: hasBlank,
		})
	}
	return blocks
}

func subdivideOversizedProse(text, finalSep string) []ThinkingSegment {
	var segs []ThinkingSegment
	rem := text
	for utf8.RuneCountInString(rem) > DefaultSegmentSoftMaxRunes {
		limitByte := byteIndexAfterRunes(rem, DefaultSegmentSoftMaxRunes)
		window := rem[:limitByte]
		pieceEnd, sepEnd := findSubdivideCut(window)
		segs = append(segs, ThinkingSegment{
			Text:        rem[:pieceEnd],
			Separator:   rem[pieceEnd:sepEnd],
			Passthrough: false,
			Open:        false,
		})
		rem = rem[sepEnd:]
	}
	segs = append(segs, ThinkingSegment{
		Text:        rem,
		Separator:   finalSep,
		Passthrough: false,
		Open:        false,
	})
	return segs
}

func byteIndexAfterRunes(s string, maxRunes int) int {
	count := 0
	for i := range s {
		if count == maxRunes {
			return i
		}
		count++
	}
	return len(s)
}

func findSubdivideCut(window string) (pieceEnd int, sepEnd int) {
	// 1. Prefer last line break inside window.
	if nl := strings.LastIndexByte(window, '\n'); nl > 0 {
		pEnd := nl
		if pEnd > 0 && window[pEnd-1] == '\r' {
			pEnd--
		}
		if pEnd > 0 {
			return pEnd, nl + 1
		}
	}

	// 2. Prefer last sentence-ending punctuation inside window.
	bestSentPiece := -1
	bestSentSep := -1
	for i, r := range window {
		next := i + utf8.RuneLen(r)
		switch r {
		case '。', '！', '？', '；':
			bestSentPiece = next
			bestSentSep = next
		case '.', '!', '?', ';':
			if next < len(window) && (window[next] == ' ' || window[next] == '\t') {
				sEnd := next
				for sEnd < len(window) && (window[sEnd] == ' ' || window[sEnd] == '\t') {
					sEnd++
				}
				bestSentPiece = next
				bestSentSep = sEnd
			}
		}
	}
	if bestSentPiece > 0 {
		return bestSentPiece, bestSentSep
	}

	// 3. Prefer last ASCII horizontal whitespace inside window.
	for i := len(window) - 1; i > 0; i-- {
		if window[i] == ' ' || window[i] == '\t' {
			return i, i + 1
		}
	}

	// 4. Hard rune cut at window end.
	return len(window), len(window)
}

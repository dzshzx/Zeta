// Package thinktranslate provides a clean-room, pure-stdlib thinking-block translation
// engine with heuristic language pre-filtering, bounded in-memory LRU caching,
// generation-fenced singleflight deduplication, concurrency limiting, and hot reload.
package thinktranslate

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultMinEffectiveRunes is the minimum stripped-prose length required for automatic translation.
	DefaultMinEffectiveRunes = 40
	// DefaultMaxAutoRunes is the maximum raw rune count allowed for automatic translation.
	DefaultMaxAutoRunes = 24_000
)

// NormalizeTargetLang canonicalizes a UI locale tag into a stable translation target tag.
// Empty inputs fall back to "zh-Hans".
func NormalizeTargetLang(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "zh-Hans"
	}
	low := strings.ToLower(strings.ReplaceAll(s, "_", "-"))
	switch {
	case low == "en" || strings.HasPrefix(low, "en-"):
		return "en"
	case low == "zh" || strings.HasPrefix(low, "zh-"):
		if strings.Contains(low, "-hant") || strings.Contains(low, "-tw") || strings.Contains(low, "-hk") || strings.Contains(low, "-mo") {
			return "zh-Hant"
		}
		return "zh-Hans"
	default:
		return s
	}
}

func targetLanguageDisplayName(normLang string) string {
	switch normLang {
	case "zh-Hans":
		return "Simplified Chinese"
	case "zh-Hant":
		return "Traditional Chinese"
	case "en":
		return "English"
	default:
		return normLang
	}
}

// CheckHeuristic evaluates whether sourceText should be skipped or rejected as too long
// before issuing an upstream translation request.
// When manual is true, both the language heuristic and the automatic length limit are bypassed
// (only blank text is skipped).
func CheckHeuristic(sourceText, targetLang string, manual bool) (Status, bool) {
	if strings.TrimSpace(sourceText) == "" {
		return StatusSkipped, true
	}
	if manual {
		return "", false
	}
	if exceedsRuneLimit(sourceText, DefaultMaxAutoRunes) {
		return StatusTooLong, true
	}
	effective := StripNonProse(sourceText)

	var effectiveRunes, han, kana, hangul, latin, other int
	for _, r := range effective {
		effectiveRunes++
		switch {
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			kana++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Latin, r):
			latin++
		case unicode.IsLetter(r):
			other++
		}
	}
	if effectiveRunes < DefaultMinEffectiveRunes {
		return StatusSkipped, true
	}
	totalLetters := han + kana + hangul + latin + other
	if totalLetters == 0 {
		return StatusSkipped, true
	}

	switch NormalizeTargetLang(targetLang) {
	case "zh-Hans", "zh-Hant":
		kanaRatio := float64(kana) / float64(totalLetters)
		hangulRatio := float64(hangul) / float64(totalLetters)
		hanRatio := float64(han) / float64(totalLetters)
		if kanaRatio < 0.08 && hangulRatio < 0.08 && hanRatio >= 0.30 {
			return StatusSkipped, true
		}
	case "en":
		nonLatinRatio := float64(totalLetters-latin) / float64(totalLetters)
		if nonLatinRatio < 0.10 {
			return StatusSkipped, true
		}
	}
	return "", false
}

func exceedsRuneLimit(s string, limit int) bool {
	if len(s) <= limit {
		return false
	}
	if len(s) > limit*utf8.UTFMax {
		return true
	}
	count := 0
	for range s {
		count++
		if count > limit {
			return true
		}
	}
	return false
}

// StripNonProse removes fenced code blocks, inline code spans, and URLs, then collapses
// whitespace so heuristic length and script checks inspect natural-language prose only.
func StripNonProse(src string) string {
	noFences := stripFencedCodeBlocks(src)
	noInline := stripInlineCode(noFences)
	noURLs := stripURLs(noInline)
	return collapseWhitespace(noURLs)
}

func stripFencedCodeBlocks(src string) string {
	var b strings.Builder
	b.Grow(len(src))

	var fenceChar byte
	fenceLen := 0
	rest := src
	hasMore := true
	first := true
	for hasMore {
		var line string
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			line = rest[:nl]
			rest = rest[nl+1:]
		} else {
			line = rest
			rest = ""
			hasMore = false
		}
		isFirst := first
		first = false

		trimmed := strings.TrimLeft(line, " \t")
		leadingSpaces := len(line) - len(trimmed)
		if fenceLen == 0 {
			if leadingSpaces <= 3 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
				ch := trimmed[0]
				n := countLeadingByte(trimmed, ch)
				if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
					// CommonMark info strings for backtick fences cannot contain backticks; treat as inline code line.
				} else {
					fenceChar = ch
					fenceLen = n
					if !isFirst {
						b.WriteByte('\n')
					}
					continue
				}
			}
			if !isFirst {
				b.WriteByte('\n')
			}
			b.WriteString(line)
		} else {
			if leadingSpaces <= 3 && len(trimmed) >= fenceLen && trimmed[0] == fenceChar {
				n := countLeadingByte(trimmed, fenceChar)
				if n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
					fenceLen = 0
					fenceChar = 0
				}
			}
		}
	}
	return b.String()
}

func countLeadingByte(s string, ch byte) int {
	n := 0
	for n < len(s) && s[n] == ch {
		n++
	}
	return n
}

func stripInlineCode(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	i := 0
	for i < len(src) {
		if src[i] != '`' {
			b.WriteByte(src[i])
			i++
			continue
		}
		ticks := countLeadingByte(src[i:], '`')
		searchFrom := i + ticks
		// Scan for a matching exact-length closing backtick run on the same paragraph (no double newline).
		closePos := -1
		for j := searchFrom; j < len(src); {
			if src[j] == '\n' && j+1 < len(src) && src[j+1] == '\n' {
				break
			}
			if src[j] == '`' {
				run := countLeadingByte(src[j:], '`')
				if run == ticks {
					closePos = j + run
					break
				}
				j += run
				continue
			}
			j++
		}
		if closePos >= 0 {
			b.WriteByte(' ')
			i = closePos
		} else {
			b.WriteString(src[i : i+ticks])
			i += ticks
		}
	}
	return b.String()
}

var urlSchemeNames = []string{
	"https",
	"http",
	"ftp",
	"file",
	"wss",
	"ws",
	"conversation",
}

func stripURLs(src string) string {
	rel := strings.Index(src, "://")
	if rel < 0 {
		return src
	}
	var b strings.Builder
	b.Grow(len(src))
	i := 0
	colon := rel
	for {
		matchedStart := -1
		for _, name := range urlSchemeNames {
			if start := colon - len(name); start >= i && strings.EqualFold(src[start:colon], name) {
				matchedStart = start
				break
			}
		}
		if matchedStart < 0 {
			next := strings.Index(src[colon+3:], "://")
			if next < 0 {
				break
			}
			colon = colon + 3 + next
			continue
		}
		b.WriteString(src[i:matchedStart])
		j := colon + 3
		for j < len(src) {
			r, size := utf8.DecodeRuneInString(src[j:])
			if unicode.IsSpace(r) || r == ')' || r == ']' || r == '>' || r == '"' || r == '\'' {
				break
			}
			j += size
		}
		b.WriteByte(' ')
		i = j
		next := strings.Index(src[i:], "://")
		if next < 0 {
			break
		}
		colon = i + next
	}
	b.WriteString(src[i:])
	return b.String()
}

func collapseWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		b.WriteRune(r)
		inSpace = false
	}
	return strings.TrimSpace(b.String())
}

package sessionproto

import "strings"

// SplitCarouselSlides 把 carousel 代码块正文按独立行 `<!-- slide -->` 拆分为各页 Markdown，
// 忽略嵌套代码围栏（``` / ~~~）内部的分隔符，并丢弃首尾空白及纯空白页。
func SplitCarouselSlides(body string) []string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	var slides []string
	forEachCarouselSlide(body, func(slide, _ string) {
		if s := strings.TrimSpace(slide); s != "" {
			slides = append(slides, s)
		}
	})
	return slides
}

// forEachCarouselSlide 按顶层独立行 `<!-- slide -->`（忽略嵌套代码围栏内部）切分 carousel 正文，
// 对每页正文及其紧随的分隔行（末页 sep 为空串）依次调用 fn，保留原始行尾与空白。
func forEachCarouselSlide(body string, fn func(slide, sep string)) {
	var fences fenceTracker
	var slide strings.Builder
	for pos := 0; pos < len(body); {
		lineWithEOL, lineNoEOL, nextPos := nextLine(body, pos)
		pos = nextPos
		opened, closed, _ := fences.step(lineNoEOL)
		if !opened && !closed && !fences.inFence() && strings.TrimSpace(lineNoEOL) == "<!-- slide -->" {
			fn(slide.String(), lineWithEOL)
			slide.Reset()
			continue
		}
		slide.WriteString(lineWithEOL)
	}
	fn(slide.String(), "")
}

func nextLine(s string, pos int) (lineWithEOL, lineNoEOL string, nextPos int) {
	nl := strings.IndexByte(s[pos:], '\n')
	if nl < 0 {
		lineWithEOL = s[pos:]
		nextPos = len(s)
	} else {
		lineWithEOL = s[pos : pos+nl+1]
		nextPos = pos + nl + 1
	}
	lineNoEOL = strings.TrimSuffix(strings.TrimSuffix(lineWithEOL, "\n"), "\r")
	return lineWithEOL, lineNoEOL, nextPos
}

// fenceTracker 跟踪 CommonMark 代码围栏（``` / ~~~）的开闭状态。
type fenceTracker struct {
	char byte
	len  int
}

func (f *fenceTracker) inFence() bool {
	return f.char != 0
}

func (f *fenceTracker) step(lineNoEOL string) (opened, closed bool, rest string) {
	ch, n, tail := parseFenceLine(lineNoEOL)
	if n < 3 {
		return false, false, ""
	}
	if f.char == 0 {
		if ch == '`' && strings.ContainsRune(tail, '`') {
			// CommonMark: 反引号围栏的 info string 不能含反引号
			return false, false, ""
		}
		f.char, f.len = ch, n
		return true, false, tail
	}
	if ch == f.char && n >= f.len && strings.TrimSpace(tail) == "" {
		f.char, f.len = 0, 0
		return false, true, ""
	}
	return false, false, ""
}

func parseFenceLine(line string) (ch byte, count int, rest string) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 {
		return 0, 0, ""
	}
	c := trimmed[0]
	if c != '`' && c != '~' {
		return 0, 0, ""
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, ""
	}
	return c, n, trimmed[n:]
}

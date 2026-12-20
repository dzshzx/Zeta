package fsutil

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

// TrimPartialRune 去掉 buf 末尾被截断的半个字（最多 3 字节）；末尾本来就是坏字节的不动，留给 utf8.Valid 判成二进制。
func TrimPartialRune(buf []byte) []byte {
	for cut := 1; cut <= utf8.UTFMax-1 && cut <= len(buf); cut++ {
		tail := buf[len(buf)-cut:]
		if utf8.RuneStart(tail[0]) {
			if !utf8.FullRune(tail) {
				return buf[:len(buf)-cut]
			}
			return buf
		}
	}
	return buf
}

// FixUTF8 把不是合法 UTF-8 的字节换成替代字符 U+FFFD，按 Unicode 推荐的做法：每段“最长的非法子序列”换一个。
func FixUTF8(b []byte) []byte {
	out := make([]byte, 0, len(b)+16)
	for i := 0; i < len(b); {
		if b[i] < utf8.RuneSelf {
			out = append(out, b[i])
			i++
			continue
		}
		n, ok := utf8Sequence(b[i:])
		if ok {
			out = append(out, b[i:i+n]...)
		} else {
			out = utf8.AppendRune(out, utf8.RuneError)
		}
		i += n
	}
	return out
}

func utf8Sequence(b []byte) (int, bool) {
	c := b[0]
	lo, hi := byte(0x80), byte(0xBF)
	var need int
	switch {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c == 0xF4:
		need, hi = 3, 0x8F
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	default:
		return 1, false
	}
	for k := 1; k <= need; k++ {
		if k >= len(b) || b[k] < lo || b[k] > hi {
			return k, false
		}
		lo, hi = 0x80, 0xBF
	}
	return need + 1, true
}

// FirstInvalidUTF8 是第一个非法序列开始的位置；全部合法时为 -1。
func FirstInvalidUTF8(b []byte) int {
	for i := 0; i < len(b); {
		if b[i] < utf8.RuneSelf {
			i++
			continue
		}
		n, ok := utf8Sequence(b[i:])
		if !ok {
			return i
		}
		i += n
	}
	return -1
}

func ValidUTF8(b []byte) bool { return FirstInvalidUTF8(b) < 0 }

func DecodeString(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return string(FixUTF8(b))
}

func RuneLen(s string) int { return utf8.RuneCountInString(s) }

// RunePrefix 是前 n 个字符。
func RunePrefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}

// ClipPreview 按字符数裁剪预览文本；超过 maxRunes 时返回截断并附加“…”的结果与 true。
func ClipPreview(s string, maxRunes int) (string, bool) {
	if maxRunes <= 0 || len(s) <= maxRunes {
		return s, false
	}
	n := 0
	for i := range s {
		if n == maxRunes {
			return s[:i] + "…", true
		}
		n++
	}
	return s, false
}

// TruncateRunes 按字符数截断文本，超长时附加省略号“…”。
func TruncateRunes(s string, maxRunes int) string {
	out, _ := ClipPreview(s, maxRunes)
	return out
}

// ClipBytesUTF8 按字节上限裁剪 s，避免切在多字节 UTF-8 字符中间，并将非法字节替换为 U+FFFD。
// 当 maxBytes > 0 时保证返回值是合法 UTF-8 且 len(res) <= maxBytes。
func ClipBytesUTF8(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		if !utf8.ValidString(s) {
			return strings.ToValidUTF8(s, "\uFFFD"), false
		}
		return s, false
	}
	truncated := false
	if len(s) > maxBytes {
		s = s[:clampUTF8Cut(s, maxBytes)]
		truncated = true
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
		if len(s) > maxBytes {
			s = s[:clampUTF8Cut(s, maxBytes)]
			truncated = true
		}
	}
	return s, truncated
}

func clampUTF8Cut(s string, maxBytes int) int {
	for cut := maxBytes; cut >= 0 && maxBytes-cut < utf8.UTFMax; cut-- {
		if !utf8.RuneStart(s[cut]) {
			continue
		}
		if cut == maxBytes || !utf8.FullRuneInString(s[cut:maxBytes]) {
			return cut
		}
		return maxBytes
	}
	return maxBytes
}

// ClipFullDetail 对完整详情文本施加字节与行数双重硬护栏，并单遍统计原始总行数与总字节数。
func ClipFullDetail(raw string, maxBytes, maxLines int) (text string, totalLines, totalBytes int, truncated bool) {
	totalBytes = len(raw)
	if raw == "" {
		return "", 0, 0, false
	}
	cutoff := -1
	lines := 0
	for i := 0; i < len(raw); {
		nl := strings.IndexByte(raw[i:], '\n')
		if nl < 0 {
			lines++
			break
		}
		lines++
		if maxLines > 0 && lines == maxLines {
			cutoff = i + nl
		}
		i += nl + 1
	}
	totalLines = lines
	out := raw
	if maxLines > 0 && totalLines > maxLines && cutoff >= 0 {
		out = raw[:cutoff]
		truncated = true
	}
	out, byteTrunc := ClipBytesUTF8(out, maxBytes)
	truncated = truncated || byteTrunc
	return out, totalLines, totalBytes, truncated
}

// FirstLine 提取 s 去掉首尾空白后的第一行（同样去掉首尾空白）。
func FirstLine(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

// DropRunes 去掉最后 n 个字符；不够 n 个时是空串。
func DropRunes(s string, n int) string {
	end := len(s)
	for k := 0; k < n; k++ {
		if end == 0 {
			return ""
		}
		_, size := utf8.DecodeLastRuneInString(s[:end])
		end -= size
	}
	return s[:end]
}

// Squash 把连续的空白（含换行）折成一个空格，去掉首尾空白。
func Squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// OneLine 折成一行，超过 limit 个字符时截断加“…”。
func OneLine(s string, limit int) string {
	text := Squash(s)
	if RuneLen(text) <= limit {
		return text
	}
	return RunePrefix(text, limit) + "…"
}

// Snippet 是命中处的摘要：前面留一点、后面多留些，折成一行，侧栏里两行放得下。at、length 按字符数。
func Snippet(text string, at, length int) string {
	r := []rune(text)
	start := max(0, at-20)
	end := min(len(r), at+length+70)
	body := Squash(string(r[start:end]))
	if start > 0 {
		body = "…" + body
	}
	if end < len(r) {
		body += "…"
	}
	return body
}

var (
	AnsiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	// 消息开头的附件行（见 Kotlin 的 AttachedPaths）：复制进来的文件 [Attached file: 路径]，
	// 引用的路径 [Attached file: @"路径"] 和 [Attached folder: @"路径"]
	attachedLine = regexp.MustCompile(`^\[Attached (?:file|folder): (?:@"(.+)"|(.+))\]$`)
)

// AttachedPath 是附件行里的路径；不是附件行时 ok 为假。
func AttachedPath(line string) (string, bool) {
	m := attachedLine.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	if m[1] != "" {
		return m[1], true
	}
	return m[2], true
}

// AttachedName 是附件行里路径的最后一段（根目录是 "/"）；不是附件行时 ok 为假。
func AttachedName(line string) (string, bool) {
	p, ok := AttachedPath(line)
	if !ok {
		return "", false
	}
	if name := BaseName(strings.TrimRight(p, "/")); name != "" {
		return name, true
	}
	return "/", true
}

// LineReader 一行一行地读，每行带着末尾的换行（最后一行可能没有）。行多长都行。
type LineReader struct {
	r   *bufio.Reader
	buf []byte
	Err error
}

func NewLineReader(r io.Reader) *LineReader { return NewLineReaderSize(r, 256*1024) }

// NewLineReaderSize：缓冲 size 字节（一次从 r 读这么多；比它长的行照样读得出）。
func NewLineReaderSize(r io.Reader, size int) *LineReader {
	return &LineReader{r: bufio.NewReaderSize(r, size)}
}

// Next 返回下一行；读完或出错时为 false，出错的原因在 Err（读完不算出错）。返回的切片下次调用后失效。
func (l *LineReader) Next() ([]byte, bool) {
	chunk, err := l.r.ReadSlice('\n')
	if err == nil {
		return chunk, true
	}
	l.buf = append(l.buf[:0], chunk...)
	for err == bufio.ErrBufferFull {
		chunk, err = l.r.ReadSlice('\n')
		l.buf = append(l.buf, chunk...)
	}
	if err != nil && err != io.EOF {
		l.Err = err
		return nil, false
	}
	return l.buf, len(l.buf) > 0
}

// ReadBoundedLine 从 r 按行读取（保留末尾换行符），累计字节数超过 maxBytes 时返回错误；
// maxBytes <= 0 时不设上限。到达 EOF 且已读到未换行内容时，按既有语义返回该字节切片与 io.EOF。
func ReadBoundedLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if maxBytes > 0 && len(buf)+len(chunk) > maxBytes {
			return nil, errors.New("line too long")
		}
		buf = append(buf, chunk...)
		if err != bufio.ErrBufferFull {
			return buf, err
		}
	}
}

// Has 在一行的原始字节里找一段 ASCII 文字（非法 UTF-8 换成替代字符不会影响 ASCII 子串在不在）。
func Has(line []byte, s string) bool { return bytes.Contains(line, []byte(s)) }

func HasAny(line []byte, subs ...string) bool {
	for _, s := range subs {
		if Has(line, s) {
			return true
		}
	}
	return false
}

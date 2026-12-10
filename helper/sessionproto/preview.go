package sessionproto

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// MaxTurnPreviewRunes 是一轮结束通知预览的最大字符数（按 Unicode 码点计）。
// 140 字在桌面端气泡通知（Windows NOTIFYICONDATAW.Info 上限 255 UTF-16 码元）与移动端通知栏都留有余量。
const MaxTurnPreviewRunes = 140

var (
	previewImageRe      = regexp.MustCompile(`!\[([^\]]*)]\([^)]*\)`)
	previewLinkRe       = regexp.MustCompile(`\[([^\]]+)]\([^)]*\)`)
	previewInlineMarkRe = regexp.MustCompile("(\\*\\*|__|`)")
)

// TurnPreviewText 把助手回复或错误文本洗成适合系统通知的一段纯文本预览：
// 去掉常见 Markdown 标记与代码围栏、折叠空白，并在超过 limit 个字符时截断加省略号。
func TurnPreviewText(text string, limit int) string {
	var b strings.Builder
	runes := 0
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			continue
		}
		line = stripPreviewLinePrefix(line)
		if line == "" || isPreviewDivider(line) {
			continue
		}
		line = cleanPreviewInline(line)
		if line == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
			runes++
		}
		b.WriteString(line)
		runes += utf8.RuneCountInString(line)
		if limit > 0 && runes > limit {
			break
		}
	}
	plain := b.String()
	if limit <= 0 || plain == "" {
		return plain
	}
	return clipRunes(plain, limit)
}

func cleanPreviewInline(line string) string {
	if strings.Contains(line, "![") {
		line = previewImageRe.ReplaceAllString(line, "$1")
	}
	if strings.Contains(line, "](") {
		line = previewLinkRe.ReplaceAllString(line, "$1")
	}
	if strings.ContainsAny(line, "*_`") {
		line = previewInlineMarkRe.ReplaceAllString(line, "")
	}
	return fsutil.Squash(line)
}

func stripPreviewLinePrefix(line string) string {
	for strings.HasPrefix(line, ">") {
		line = strings.TrimLeft(strings.TrimPrefix(line, ">"), " \t")
	}
	line = stripHeadingPrefix(line)
	line = stripListPrefix(line)
	return strings.TrimSpace(line)
}

func stripHeadingPrefix(s string) string {
	n := 0
	for n < len(s) && n < 6 && s[n] == '#' {
		n++
	}
	if n > 0 && n < len(s) && (s[n] == ' ' || s[n] == '\t') {
		return strings.TrimLeft(s[n:], " \t")
	}
	return s
}

func stripListPrefix(s string) string {
	if len(s) >= 2 && (s[0] == '-' || s[0] == '*' || s[0] == '+') && (s[1] == ' ' || s[1] == '\t') {
		return strings.TrimLeft(s[1:], " \t")
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(s) && (s[i] == '.' || s[i] == ')') && (s[i+1] == ' ' || s[i+1] == '\t') {
		return strings.TrimLeft(s[i+1:], " \t")
	}
	return s
}

func isPreviewDivider(s string) bool {
	if len(s) < 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '-', '*', '_', '|', ':', ' ':
		default:
			return false
		}
	}
	return true
}

func clipRunes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	count, cut := 0, -1
	for i := range s {
		if count == limit-1 {
			cut = i
		}
		if count == limit {
			return strings.TrimSpace(s[:cut]) + "…"
		}
		count++
	}
	return s
}

const (
	thinkingPreviewMinLineRunes     = 12
	thinkingPreviewMinSentenceRunes = 16
)

// ThinkingPreviewLine 从流式思考正文中提取适合折叠卡片标题行展示的最新 1 行语义摘要。
// 先逐行剥离 Markdown 标记并做最小长度滞回（避免刚起新行闪烁几个字），再在长段落中取最新一句。
func ThinkingPreviewLine(text string) string {
	var lines []string
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			continue
		}
		line = stripPreviewLinePrefix(line)
		if line == "" || isPreviewDivider(line) {
			continue
		}
		line = cleanPreviewInline(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	chosen := lines[len(lines)-1]
	if len(lines) >= 2 && utf8.RuneCountInString(chosen) < thinkingPreviewMinLineRunes {
		chosen = lines[len(lines)-2]
	}
	return latestThinkingSentence(chosen)
}

func latestThinkingSentence(line string) string {
	var parts []string
	start := 0
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		end := i + size
		isCJKTerm := r == '。' || r == '！' || r == '？'
		isASCIITerm := (r == '.' || r == '!' || r == '?') && end < len(line) && (line[end] == ' ' || line[end] == '\t')
		if isCJKTerm || isASCIITerm {
			if seg := strings.TrimSpace(line[start:end]); seg != "" {
				parts = append(parts, seg)
			}
			start = end
			for start < len(line) && (line[start] == ' ' || line[start] == '\t') {
				start++
			}
			i = start
			continue
		}
		i = end
	}
	if tail := strings.TrimSpace(line[start:]); tail != "" {
		parts = append(parts, tail)
	}
	if len(parts) == 0 {
		return line
	}
	last := parts[len(parts)-1]
	if len(parts) >= 2 && utf8.RuneCountInString(last) < thinkingPreviewMinSentenceRunes {
		return parts[len(parts)-2]
	}
	return last
}

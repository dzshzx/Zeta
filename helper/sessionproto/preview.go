package sessionproto

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// PromptPreview 去掉附件标记，只有附件时只显示第一个文件名。
func PromptPreview(text string) string {
	var kept []string
	var first string
	for line := range strings.SplitSeq(text, "\n") {
		if name, ok := fsutil.AttachedName(strings.TrimSpace(line)); ok {
			if first == "" {
				first = name
			}
			continue
		}
		kept = append(kept, line)
	}
	if body := strings.TrimSpace(strings.Join(kept, "\n")); body != "" {
		return body
	}
	return first
}

// PromptBody 取请求正文，略过没有参数的命令和切换模型的指令。带任务的技能命令保留参数。
func PromptBody(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return text
	}
	fields := strings.Fields(text)
	name := fields[0][1:]
	if name == "" || strings.IndexFunc(name, func(r rune) bool { return !IsCommandNameRune(r) }) >= 0 {
		return text
	}
	if fields[0] == "/model" && len(fields) == 2 {
		return ""
	}
	return strings.TrimSpace(text[len(fields[0]):])
}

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
		line := cleanPreviewLine(raw)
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

func cleanPreviewLine(raw string) string {
	line := strings.TrimSpace(raw)
	if line == "" || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
		return ""
	}
	line = stripPreviewLinePrefix(line)
	if line == "" || isPreviewDivider(line) {
		return ""
	}
	return cleanPreviewInline(line)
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
// 从尾部逆向扫描剥离 Markdown 标记，凑满 1 条足够长的有效行或 2 条有效行即止（O(1) 尾部开销），
// 再在长段落中取最新一句。
func ThinkingPreviewLine(text string) string {
	var latest, prev string
	rem := text
	for {
		var raw string
		if idx := strings.LastIndexByte(rem, '\n'); idx >= 0 {
			raw = rem[idx+1:]
			rem = rem[:idx]
		} else {
			raw = rem
			rem = ""
		}
		if line := cleanPreviewLine(raw); line != "" {
			if latest == "" {
				latest = line
				if utf8.RuneCountInString(latest) >= thinkingPreviewMinLineRunes {
					break
				}
			} else {
				prev = line
				break
			}
		}
		if rem == "" {
			break
		}
	}
	if latest == "" {
		return ""
	}
	chosen := latest
	if prev != "" && utf8.RuneCountInString(chosen) < thinkingPreviewMinLineRunes {
		chosen = prev
	}
	return latestThinkingSentence(chosen)
}

func latestThinkingSentence(line string) string {
	var prev, last string
	push := func(seg string) {
		if seg == "" {
			return
		}
		prev = last
		last = seg
	}
	start := 0
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		end := i + size
		isCJKTerm := r == '。' || r == '！' || r == '？'
		isASCIITerm := (r == '.' || r == '!' || r == '?') && end < len(line) && (line[end] == ' ' || line[end] == '\t')
		if isCJKTerm || isASCIITerm {
			push(strings.TrimSpace(line[start:end]))
			start = end
			for start < len(line) && (line[start] == ' ' || line[start] == '\t') {
				start++
			}
			i = start
			continue
		}
		i = end
	}
	push(strings.TrimSpace(line[start:]))
	if last == "" {
		return line
	}
	if prev != "" && utf8.RuneCountInString(last) < thinkingPreviewMinSentenceRunes {
		return prev
	}
	return last
}

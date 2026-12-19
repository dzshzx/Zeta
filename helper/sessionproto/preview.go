package sessionproto

import (
	"cmp"
	"regexp"
	"strings"
	"unicode"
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
	bareOrdinalRe       = regexp.MustCompile(`^\d+[.)]$`) // 还没写出内容的编号列表项
)

// TurnPreviewText 把助手回复或错误文本洗成适合系统通知的一段纯文本预览：
// 去掉常见 Markdown 标记与代码围栏、折叠空白，并在超过 limit 个字符时截断加省略号。
func TurnPreviewText(text string, limit int) string {
	return joinPreviewLines([]string{text}, limit, cleanPreviewLine)
}

func joinPreviewLines(texts []string, limit int, clean func(string) string) string {
	var b strings.Builder
	runes := 0
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			continue
		}
		for raw := range strings.SplitSeq(text, "\n") {
			line := clean(raw)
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
				return ClipRunes(b.String(), limit)
			}
		}
	}
	plain := b.String()
	if limit <= 0 || plain == "" {
		return plain
	}
	return ClipRunes(plain, limit)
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
	return cleanPreviewInline(joinTableCells(line))
}

// joinTableCells 把两头都有竖线的表格行换成「甲 · 乙」，别的行原样返回。
func joinTableCells(line string) string {
	if len(line) < 2 || line[0] != '|' || line[len(line)-1] != '|' {
		return line
	}
	var cells []string
	for cell := range strings.SplitSeq(line[1:len(line)-1], "|") {
		if cell = strings.TrimSpace(cell); cell != "" {
			cells = append(cells, cell)
		}
	}
	return strings.Join(cells, " · ")
}

func cleanPreviewInline(line string) string {
	line = StripWebEmbedMarkers(line)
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
	line = stripQuotePrefix(line)
	line = stripListPrefix(line)
	line = stripQuotePrefix(line)
	line = stripHeadingPrefix(line)
	return strings.TrimSpace(line)
}

func stripQuotePrefix(line string) string {
	for strings.HasPrefix(line, ">") {
		line = strings.TrimLeft(strings.TrimPrefix(line, ">"), " \t")
	}
	return line
}

func stripHeadingPrefix(s string) string {
	n := 0
	for n < len(s) && n < 6 && s[n] == '#' {
		n++
	}
	if n > 0 && (n == len(s) || s[n] == ' ' || s[n] == '\t') {
		return strings.TrimLeft(s[n:], " \t")
	}
	return s
}

func stripListPrefix(s string) string {
	if len(s) >= 1 && (s[0] == '-' || s[0] == '*' || s[0] == '+') && (len(s) == 1 || s[1] == ' ' || s[1] == '\t') {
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
	hasRule := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '-', '*', '_', '=':
			hasRule = true
		case '|', ':', ' ':
		default:
			return false
		}
	}
	return hasRule
}

func cleanThinkingLine(raw string) string {
	line := cleanPreviewLine(raw)
	if bareOrdinalRe.MatchString(line) || !hasMeaningfulThinkingRune(line) {
		return ""
	}
	return line
}

func hasMeaningfulThinkingRune(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

// ClipRunes 按 Unicode 码点上限 limit 截断字符串，超出时去除尾空白并补省略号；切口退到字符簇的边界，不切开表情和组合字。
func ClipRunes(s string, limit int) string {
	if limit <= 0 || len(s) <= limit {
		return s
	}
	count, cut := 0, -1
	for i := range s {
		if count == limit-1 {
			cut = i
		}
		if count == limit {
			return strings.TrimSpace(s[:clusterBoundary(s, cut)]) + "…"
		}
		count++
	}
	return s
}

// clusterBoundary 把切口 cut 往回退到不切开字符簇的位置；整段都连成一簇时只能照原处切。
func clusterBoundary(s string, cut int) int {
	const zwj = '\u200d'
	for at := cut; at > 0; {
		next, _ := utf8.DecodeRuneInString(s[at:])
		prev, size := utf8.DecodeLastRuneInString(s[:at])
		if !extendsCluster(next) && next != zwj && prev != zwj && !splitsFlag(s[:at], next) {
			return at
		}
		at -= size
	}
	return cut
}

// extendsCluster 报告 r 是不是附在前一个字符上：组合符号与变体选择符、表情肤色、旗帜标签。
func extendsCluster(r rune) bool {
	return unicode.Is(unicode.M, r) || r >= 0x1F3FB && r <= 0x1F3FF || r >= 0xE0020 && r <= 0xE007F
}

// splitsFlag 报告在 head 和 next 之间切会不会拆开两个地区字母拼成的旗帜。
func splitsFlag(head string, next rune) bool {
	if !unicode.Is(unicode.Regional_Indicator, next) {
		return false
	}
	odd := false
	for head != "" {
		r, size := utf8.DecodeLastRuneInString(head)
		if !unicode.Is(unicode.Regional_Indicator, r) {
			break
		}
		odd = !odd
		head = head[:len(head)-size]
	}
	return odd
}

const (
	thinkingPreviewMinLineRunes     = 12
	thinkingPreviewMinSentenceRunes = 16
	thinkingPreviewMaxScanLines     = 8
	thinkingPreviewMaxRawLines      = 64

	// MaxThinkingPreviewRunes 是 ThinkingPreviewLine 的最大字符数（按 Unicode 码点计）：够铺满最宽的一行，又不让没有断句的长段随每个流式增量整段重发。
	MaxThinkingPreviewRunes = 160
	// MaxThinkingExcerptRunes 是纯思考卡片折叠态多行摘录的最大字符数（按 Unicode 码点计）。
	MaxThinkingExcerptRunes = 240
)

// ThinkingPreviewLine 从思考正文中提取适合折叠卡片标题行或混合工作组单行摘要展示的最新 1 句语义预览。
// 从尾部逆向扫描剥离 Markdown 标记与纯标点/空列表行，在有界窗口内优先找足够长的有效行，
// 再在长段落中取最新一句，超过 MaxThinkingPreviewRunes 时截断。
func ThinkingPreviewLine(text string) string {
	return ClipRunes(latestThinkingSentence(latestThinkingLine(text)), MaxThinkingPreviewRunes)
}

func latestThinkingLine(text string) string {
	var latest, prev string
	meaningful := 0
	rem := strings.TrimRight(text, "\r\n \t")
	for rawLines := 0; rem != "" && rawLines < thinkingPreviewMaxRawLines; rawLines++ {
		var raw string
		if idx := strings.LastIndexByte(rem, '\n'); idx >= 0 {
			raw = rem[idx+1:]
			rem = rem[:idx]
		} else {
			raw = rem
			rem = ""
		}
		if line := cleanThinkingLine(raw); line != "" {
			if utf8.RuneCountInString(line) >= thinkingPreviewMinLineRunes {
				return line
			}
			if latest == "" {
				latest = line
			} else if prev == "" {
				prev = line
			}
			meaningful++
			if meaningful >= thinkingPreviewMaxScanLines {
				break
			}
		}
	}
	return cmp.Or(prev, latest)
}

// ThinkingPreviewExcerpt 从思考正文开头提取适合纯思考卡片折叠态展示的纯文本多行摘录：
// 去掉 Markdown 标记、代码围栏与纯标点杂行，按自然顺序拼成紧凑纯文本并在超过 limit 码点时截断。
func ThinkingPreviewExcerpt(text string, limit int) string {
	return ThinkingStepsExcerpt([]string{text}, limit)
}

// ThinkingStepsExcerpt 从一组连续思考步骤的正文开头提取合并后的紧凑纯文本摘录。
func ThinkingStepsExcerpt(texts []string, limit int) string {
	return joinPreviewLines(texts, limit, cleanThinkingLine)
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

package sessionproto

import (
	"regexp"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// MaxTurnPreviewRunes 是一轮结束通知预览的最大字符数（按 Unicode 码点计）。
// 140 字在桌面端气泡通知（Windows NOTIFYICONDATAW.Info 上限 255 UTF-16 码元）与移动端通知栏都留有余量。
const MaxTurnPreviewRunes = 140

var (
	previewHeadingRe    = regexp.MustCompile(`^#{1,6}\s+`)
	previewListRe       = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)
	previewQuoteRe      = regexp.MustCompile(`^>\s?`)
	previewDividerRe    = regexp.MustCompile(`^[-*_|: ]{3,}$`)
	previewImageRe      = regexp.MustCompile(`!\[([^\]]*)]\([^)]*\)`)
	previewLinkRe       = regexp.MustCompile(`\[([^\]]+)]\([^)]*\)`)
	previewInlineMarkRe = regexp.MustCompile("(\\*\\*|__|`)")
)

// TurnPreviewText 把助手回复或错误文本洗成适合系统通知的一段纯文本预览：
// 去掉常见 Markdown 标记与代码围栏、折叠空白，并在超过 limit 个字符时截断加省略号。
func TurnPreviewText(text string, limit int) string {
	var b strings.Builder
	for rest := text; rest != ""; {
		raw, next, ok := strings.Cut(rest, "\n")
		if ok {
			rest = next
		} else {
			rest = ""
		}
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			continue
		}
		line = previewHeadingRe.ReplaceAllString(line, "")
		line = previewListRe.ReplaceAllString(line, "")
		line = previewQuoteRe.ReplaceAllString(line, "")
		line = strings.TrimSpace(line)
		if line == "" || previewDividerRe.MatchString(line) {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(line)
	}
	plain := b.String()
	plain = previewImageRe.ReplaceAllString(plain, "$1")
	plain = previewLinkRe.ReplaceAllString(plain, "$1")
	plain = previewInlineMarkRe.ReplaceAllString(plain, "")
	plain = fsutil.Squash(plain)
	if limit <= 0 || plain == "" {
		return plain
	}
	return clipRunes(plain, limit)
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
			if limit == 1 {
				return "…"
			}
			return strings.TrimSpace(s[:cut]) + "…"
		}
		count++
	}
	return s
}

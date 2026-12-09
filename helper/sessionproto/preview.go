package sessionproto

import (
	"regexp"
	"strings"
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
	previewSpacesRe     = regexp.MustCompile(`\s+`)
)

// TurnPreviewText 把助手回复或错误文本洗成适合系统通知的一段纯文本预览：
// 去掉常见 Markdown 标记与代码围栏、折叠空白，并在超过 limit 个字符时截断加省略号。
func TurnPreviewText(text string, limit int) string {
	lines := strings.Split(text, "\n")
	parts := make([]string, 0, len(lines))
	for _, raw := range lines {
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
		parts = append(parts, line)
	}
	plain := strings.Join(parts, " ")
	plain = previewImageRe.ReplaceAllString(plain, "$1")
	plain = previewLinkRe.ReplaceAllString(plain, "$1")
	plain = previewInlineMarkRe.ReplaceAllString(plain, "")
	plain = strings.TrimSpace(previewSpacesRe.ReplaceAllString(plain, " "))
	if limit <= 0 || plain == "" {
		return plain
	}
	return clipRunes(plain, limit)
}

func clipRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return strings.TrimSpace(string(r[:limit-1])) + "…"
}

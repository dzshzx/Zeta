package nextsuggest

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

var labelPrefixes = []string{
	"next message:",
	"next message：",
	"suggested next message:",
	"suggested next message：",
	"suggested:",
	"suggested：",
	"suggestion:",
	"suggestion：",
	"follow-up:",
	"follow-up：",
	"followup:",
	"followup：",
	"follow up:",
	"follow up：",
	"user:",
	"user：",
	"next:",
	"next：",
	"prompt:",
	"prompt：",
	"message:",
	"message：",
	"下一句建议:",
	"下一句建议：",
	"下一句:",
	"下一句：",
	"下一步:",
	"下一步：",
	"建议:",
	"建议：",
	"用户:",
	"用户：",
	"追问:",
	"追问：",
}

var quotePairs = [][2]rune{
	{'"', '"'},
	{'\'', '\''},
	{'“', '”'},
	{'‘', '’'},
	{'「', '」'},
	{'『', '』'},
}

var ignoredExact = map[string]struct{}{
	"none":                   {},
	"n/a":                    {},
	"na":                     {},
	"null":                   {},
	"nil":                    {},
	"empty":                  {},
	"nothing":                {},
	"no suggestion":          {},
	"no next message":        {},
	"message":                {},
	"<message>":              {},
	"[message]":              {},
	"your next message":      {},
	"next message":           {},
	"next user message":      {},
	"suggested next message": {},
	"follow-up message":      {},
	"无":                      {},
	"暂无":                     {},
	"没有":                     {},
	"无建议":                    {},
	"无合适后续":                  {},
	"无需后续":                   {},
	"省略":                     {},
	"下一句":                    {},
	"下一条消息":                  {},
}

var promptEchoSubstrings = []string{
	"zeta-next",
	"<!--",
	"-->",
	"predicting the user's most likely next message",
	"outside all code blocks",
	"single-line html comment",
	"omit the comment completely",
	"when in plan mode, when asking",
	"at the very end of your final reply",
	"write message from the user's perspective",
	"place the comment on its own final line",
	"predict the user's single most likely next message",
	"output only one concise, actionable line",
	"do not include quotes, labels, prefixes, html comments",
	"output none only if the assistant just asked",
}

// Sanitize 对原始建议文本执行标准化清洗：
// 取首条非空行、清除控制字符、剥离外层配对引号与常见角色/建议前缀标签、
// 过滤 NONE/占位符及内部提示词复读，并按 rune 截断至 MaxSuggestionRunes。
func Sanitize(raw string) string {
	line := firstNonEmptyLine(raw)
	if line == "" {
		return ""
	}
	line = cleanControlChars(line)
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}

	// 反复剥离嵌套的外层配对引号与标签前缀（如 User: "Run tests" 或 "User: Run tests"）。
	for i := 0; i < 4; i++ {
		prev := line
		line = stripBalancedQuotes(line)
		line = strings.TrimSpace(line)
		line = stripLabelPrefix(line)
		line = strings.TrimSpace(line)
		if line == prev || line == "" {
			break
		}
	}
	if line == "" {
		return ""
	}

	if isIgnoredSuggestion(line) {
		return ""
	}

	line = fsutil.RunePrefix(line, MaxSuggestionRunes)
	line = strings.TrimSpace(line)
	if line == "" || isIgnoredSuggestion(line) {
		return ""
	}
	return line
}

func firstNonEmptyLine(s string) string {
	for s != "" {
		var line string
		if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
			line = s[:idx]
			s = s[idx+1:]
		} else {
			line = s
			s = ""
		}
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func cleanControlChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if r == utf8.RuneError {
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func stripLabelPrefix(s string) string {
	lower := strings.ToLower(s)
	for _, prefix := range labelPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(s[len(prefix):])
		}
	}
	return s
}

func stripBalancedQuotes(s string) string {
	first, firstSize := utf8.DecodeRuneInString(s)
	last, lastSize := utf8.DecodeLastRuneInString(s)
	if firstSize == 0 || len(s) < firstSize+lastSize {
		return s
	}
	for _, pair := range quotePairs {
		if first != pair[0] || last != pair[1] {
			continue
		}
		inner := s[firstSize : len(s)-lastSize]
		if pair[0] == pair[1] {
			// 对称引号仅在内部不含同种引号时剥离，避免破坏 `"foo" and "bar"`。
			if strings.ContainsRune(inner, pair[0]) {
				return s
			}
			return inner
		}
		// 非对称引号检查配对深度：若在末尾前就归零（如 `「甲」和「乙」`），则不剥离。
		depth := 1
		balanced := true
		for _, r := range inner {
			if r == pair[0] {
				depth++
			} else if r == pair[1] {
				depth--
				if depth == 0 {
					balanced = false
					break
				}
			}
		}
		if balanced && depth == 1 {
			return inner
		}
		return s
	}
	return s
}

func isIgnoredSuggestion(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	if lower == "" {
		return true
	}
	trimmed := strings.TrimRight(lower, ".。!！;；")
	trimmed = strings.TrimSpace(trimmed)
	if _, ok := ignoredExact[trimmed]; ok {
		return true
	}
	for _, sub := range promptEchoSubstrings {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}

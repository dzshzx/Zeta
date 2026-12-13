package sessionproto

import (
	"regexp"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const conversationSchemePrefix = "conversation://"

var convLinkRe = regexp.MustCompile(`(?i)\[([^\]\r\n]*)\]\((conversation://([0-9a-fA-F-]{8,64}))\)|<(conversation://([0-9a-fA-F-]{8,64}))>`)

// ConversationLink 记录回答或思考中解析出的一条会话题外/跳转引用。
type ConversationLink struct {
	ID     string `json:"id"`
	Label  string `json:"label,omitempty"`
	Exists bool   `json:"exists"`
}

// ParseConversationURL 校验并拆出 conversation://<id> 链接中的会话号。
func ParseConversationURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if len(s) <= len(conversationSchemePrefix) || !strings.EqualFold(s[:len(conversationSchemePrefix)], conversationSchemePrefix) {
		return "", false
	}
	id := s[len(conversationSchemePrefix):]
	if !fsutil.IsSessionID(id) {
		return "", false
	}
	return id, true
}

// ShortConversationID 返回用于界面展示与缺失回退的 8 位短会话 ID。
func ShortConversationID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// ExtractConversationLinkIDs 从 Markdown 文本中提取去重后的会话链接 ID（跳过代码块与行内代码）。
func ExtractConversationLinkIDs(text string) []string {
	if !hasConversationScheme(text) {
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	walkConversationLinks(text, false, func(match linkMatch) string {
		if !seen[match.id] {
			seen[match.id] = true
			ids = append(ids, match.id)
		}
		return ""
	})
	return ids
}

// RewriteConversationLinks 解析 Markdown 中的 conversation:// 链接（跳过代码块、行内代码与图片语法）：
// - exists(id) 为真时保留可点击链接（`<conversation://id>` 规范化为 `[短ID](conversation://id)` 便于各端点击展示）；
// - exists(id) 为假时改写为带 8 位短会话 ID 的纯文本。
// 无任何 conversation:// 链接时返回原串与 nil。
func RewriteConversationLinks(text string, exists func(id string) bool) (string, []ConversationLink) {
	if !hasConversationScheme(text) {
		return text, nil
	}
	var links []ConversationLink
	linkIdx := map[string]int{}
	out := walkConversationLinks(text, true, func(m linkMatch) string {
		ok := exists != nil && exists(m.id)
		if idx, seen := linkIdx[m.id]; !seen {
			linkIdx[m.id] = len(links)
			links = append(links, ConversationLink{ID: m.id, Label: m.label, Exists: ok})
		} else if links[idx].Label == "" && m.label != "" {
			links[idx].Label = m.label
		}
		if ok {
			return formatExistingLink(m)
		}
		return formatMissingLink(m)
	})
	if len(links) == 0 {
		return text, nil
	}
	return out, links
}

func formatExistingLink(m linkMatch) string {
	if !m.autolink && m.label != "" {
		return "[" + m.label + "](" + conversationSchemePrefix + m.id + ")"
	}
	return "[" + ShortConversationID(m.id) + "](" + conversationSchemePrefix + m.id + ")"
}

func formatMissingLink(m linkMatch) string {
	short := ShortConversationID(m.id)
	label := strings.TrimSpace(m.label)
	if label == "" || label == m.id || label == short {
		return short
	}
	if strings.Contains(label, short) {
		return label
	}
	return label + " (" + short + ")"
}

func hasConversationScheme(text string) bool {
	const schemeLen = len("conversation")
	for i := 0; i < len(text); {
		idx := strings.Index(text[i:], "://")
		if idx < 0 {
			return false
		}
		pos := i + idx
		if pos >= schemeLen && pos+3 < len(text) && strings.EqualFold(text[pos-schemeLen:pos], "conversation") {
			return true
		}
		i = pos + 3
	}
	return false
}

type linkMatch struct {
	id       string
	label    string
	autolink bool
}

func walkConversationLinks(text string, rewrite bool, visit func(m linkMatch) string) string {
	return walkMarkdownProse(text, rewrite, func(seg string) string {
		return walkProseConversationLinks(seg, rewrite, visit)
	})
}

// walkMarkdownProse 分段处理代码围栏外的正文，行内代码的起止只在同一段内配对。
func walkMarkdownProse(text string, rewrite bool, prose func(string) string) string {
	fences := codeFenceRe.FindAllStringIndex(text, -1)
	if len(fences) == 0 {
		return prose(text)
	}
	var b strings.Builder
	at := 0
	for _, f := range fences {
		if f[0] > at {
			seg := prose(text[at:f[0]])
			if rewrite {
				b.WriteString(seg)
			}
		}
		if rewrite {
			b.WriteString(text[f[0]:f[1]])
		}
		at = f[1]
	}
	if at < len(text) {
		seg := prose(text[at:])
		if rewrite {
			b.WriteString(seg)
		}
	}
	if !rewrite {
		return ""
	}
	return b.String()
}

func walkProseConversationLinks(seg string, rewrite bool, visit func(m linkMatch) string) string {
	matches := convLinkRe.FindAllStringSubmatchIndex(seg, -1)
	if len(matches) == 0 {
		return seg
	}
	codeSpans := inlineCodeSpans(seg)
	var b strings.Builder
	at := 0
	for _, loc := range matches {
		start, end := loc[0], loc[1]
		if start < at || inCodeSpan(start, end, codeSpans) {
			continue
		}
		// 跳过 Markdown 图片语法 `![...](conversation://...)`
		if loc[2] >= 0 && start > 0 && seg[start-1] == '!' {
			continue
		}
		m, ok := decodeLinkMatch(seg, loc)
		if !ok {
			continue
		}
		if rewrite {
			b.WriteString(seg[at:start])
		}
		repl := visit(m)
		if rewrite {
			if repl != "" {
				b.WriteString(repl)
			} else {
				b.WriteString(seg[start:end])
			}
		}
		at = end
	}
	if !rewrite || at == 0 {
		return seg
	}
	b.WriteString(seg[at:])
	return b.String()
}

func decodeLinkMatch(seg string, loc []int) (linkMatch, bool) {
	if loc[6] >= 0 {
		return linkMatch{id: seg[loc[6]:loc[7]], label: strings.TrimSpace(seg[loc[2]:loc[3]])}, true
	}
	if loc[10] >= 0 {
		return linkMatch{id: seg[loc[10]:loc[11]], autolink: true}, true
	}
	return linkMatch{}, false
}

func inlineCodeSpans(s string) [][2]int {
	var spans [][2]int
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		n := countBackticks(s, i)
		closeAt := findClosingBackticks(s, i+n, n)
		if closeAt < 0 {
			i += n
			continue
		}
		spans = append(spans, [2]int{i, closeAt + n})
		i = closeAt + n
	}
	return spans
}

func countBackticks(s string, from int) int {
	n := 0
	for from+n < len(s) && s[from+n] == '`' {
		n++
	}
	return n
}

func findClosingBackticks(s string, from, width int) int {
	for j := from; j < len(s); {
		if s[j] != '`' {
			j++
			continue
		}
		k := countBackticks(s, j)
		if k == width {
			return j
		}
		j += k
	}
	return -1
}

func inCodeSpan(start, end int, spans [][2]int) bool {
	for _, sp := range spans {
		if start < sp[1] && end > sp[0] {
			return true
		}
	}
	return false
}

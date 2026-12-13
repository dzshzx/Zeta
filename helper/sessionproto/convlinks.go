package sessionproto

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const conversationSchemePrefix = "conversation://"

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
	var b strings.Builder
	at := 0
	for t := range markdownTargets(text) {
		if t.Kind != parser.Link {
			continue
		}
		id, ok := ParseConversationURL(t.Dest)
		if !ok {
			continue
		}
		repl := visit(linkMatch{id: id, label: strings.TrimSpace(t.label), autolink: t.Auto})
		if rewrite {
			b.WriteString(text[at:t.Start])
			b.WriteString(repl)
			at = t.End
		}
	}
	if at == 0 {
		return text
	}
	b.WriteString(text[at:])
	return b.String()
}

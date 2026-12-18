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

// MarkdownLinks 保存链接与候选文件引用在原文中的位置，异步核对会话后可直接生成展示正文。
type MarkdownLinks struct {
	text    string
	targets []markdownTarget
}

func mightHaveMarkdownLinkOrRef(text string) bool {
	return strings.Contains(text, "](") ||
		strings.Contains(text, "]:") ||
		strings.ContainsRune(text, '`') ||
		strings.ContainsRune(text, ':') ||
		strings.Contains(text, "#L") ||
		hasConversationScheme(text)
}

// ParseMarkdownLinks 解析回答或思考中的链接、本地音视频、行内代码与正文纯文本候选节点。
func ParseMarkdownLinks(text string) MarkdownLinks {
	p := MarkdownLinks{text: text}
	if !mightHaveMarkdownLinkOrRef(text) {
		return p
	}
	for t := range markdownRewriteTargets(text) {
		p.targets = append(p.targets, t)
	}
	return p
}

// ConversationIDs 按出现顺序提取去重后的会话号。
func (p MarkdownLinks) ConversationIDs() []string {
	var ids []string
	seen := map[string]bool{}
	for _, t := range p.targets {
		if t.Kind != parser.Link {
			continue
		}
		if id, ok := ParseConversationURL(t.Dest); ok && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func mightHaveConversationLink(text string) bool {
	return hasConversationScheme(text) || strings.Contains(text, "](") || strings.Contains(text, "]:")
}

// ExtractConversationLinkIDs 供历史读取阶段批量核对会话是否存在。
func ExtractConversationLinkIDs(text string) []string {
	if !mightHaveConversationLink(text) {
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	for t := range markdownLinkTargets(text, false) {
		if id, ok := ParseConversationURL(t.Dest); ok && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// Rewrite 同时改写文件链接（含行号范围、本地音视频、行内反引号、正文裸路径与 carousel 轮播页内引用）、交互式小网页标记和会话链接，
// 返回展示正文及去重后的会话引用。
func (p MarkdownLinks) Rewrite(cwd, home string, exists map[string]bool) (string, []ConversationLink) {
	if out := NormalizeWebEmbeds(p.text, cwd, home); out != p.text {
		p = ParseMarkdownLinks(out)
	}
	rewritten, links := p.rewriteBody(cwd, home, true, func(id string) bool { return exists[id] })
	rewritten = rewriteCarouselBlocks(rewritten, func(slide string) string {
		return rewriteCarouselSlideLinks(slide, cwd, home)
	})
	return rewritten, links
}

// RewriteConversationLinks 只改写会话链接，供通知预览使用。
func RewriteConversationLinks(text string, exists func(string) bool) (string, []ConversationLink) {
	if !mightHaveConversationLink(text) {
		return text, nil
	}
	p := MarkdownLinks{text: text}
	for t := range markdownLinkTargets(text, true) {
		if _, ok := ParseConversationURL(t.Dest); ok {
			p.targets = append(p.targets, t)
		}
	}
	if len(p.targets) == 0 {
		return text, nil
	}
	return p.rewriteWith(nil, nil, nil, nil, true, exists)
}

func (p MarkdownLinks) rewriteWith(
	file func(markdownTarget) string,
	media func(markdownTarget) string,
	codeLink func(string) (string, bool),
	bareText func(string) string,
	rewriteConv bool,
	exists func(string) bool,
) (string, []ConversationLink) {
	var b strings.Builder
	var links []ConversationLink
	linkIdx := map[string]int{}
	// 同一引用定义的路径和标题可能很长。按正文长度限制引用展开的额外字节，
	// 另给短消息留出一个主机路径的空间。普通行内链接不受影响。
	remaining := 8*len(p.text) + 4096
	at := 0
	for _, t := range p.targets {
		if t.Start < at || t.End > len(p.text) || t.Start > t.End {
			continue
		}
		var repl string
		switch t.Kind {
		case parser.Link:
			if id, ok := ParseConversationURL(t.Dest); ok {
				if !rewriteConv {
					continue
				}
				m := linkMatch{id: id, label: strings.TrimSpace(t.label), autolink: t.Auto}
				found := exists != nil && exists(id)
				if idx, seen := linkIdx[id]; !seen {
					linkIdx[id] = len(links)
					links = append(links, ConversationLink{ID: id, Label: m.label, Exists: found})
				} else if links[idx].Label == "" && m.label != "" {
					links[idx].Label = m.label
				}
				if found {
					repl = formatExistingLink(m)
				} else {
					repl = formatMissingLink(m)
				}
			} else if file != nil {
				reference := !t.Auto && !t.inlineLink(p.text)
				if reference && len(t.Dest)+len(t.Title) > remaining {
					continue
				}
				repl = file(t)
				if reference {
					extra := len(repl) - (t.End - t.Start)
					if extra > remaining {
						remaining = 0
						continue
					}
					remaining -= max(0, extra)
				}
			}
		case parser.Image:
			if media != nil {
				repl = media(t)
			}
		case parser.Code:
			if codeLink != nil {
				if dest, ok := codeLink(t.Text); ok {
					repl = "[" + p.text[t.Start:t.End] + "](" + dest + ")"
				}
			}
		case parser.Text:
			if bareText != nil {
				orig := p.text[t.Start:t.End]
				if next := bareText(orig); next != orig {
					repl = next
				}
			}
		}
		if repl == "" {
			continue
		}
		b.WriteString(p.text[at:t.Start])
		b.WriteString(repl)
		at = t.End
	}
	if at == 0 {
		return p.text, links
	}
	b.WriteString(p.text[at:])
	return b.String(), links
}

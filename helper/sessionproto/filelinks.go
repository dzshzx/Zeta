package sessionproto

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
)

// 只替换行内链接的目标，保留标签、尖括号和可选标题。普通目标允许文件名中带成对括号。
var fileLinkRe = regexp.MustCompile(`\[[^\[\]\r\n]*\]\([ \t]*(?:<([^<>\r\n]+)>|((?:[^\s<>()]|\([^()\s]*\))+))(?:[ \t]+(?:"[^"\r\n]*"|'[^'\r\n]*'))?[ \t]*\)`)

// RewriteMarkdownFileLinks 把主机路径改为两端都能复制路径的 file:// 链接。
// 仅处理展示正文，不读取文件，也不把网络地址、其他协议或页内锚点解释成主机路径。
func RewriteMarkdownFileLinks(text, cwd, home string) string {
	if !strings.Contains(text, "](") {
		return text
	}
	return walkMarkdownProse(text, true, func(seg string) string {
		return rewriteProseFileLinks(seg, cwd, home)
	})
}

func rewriteProseFileLinks(text, cwd, home string) string {
	matches := fileLinkRe.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var b strings.Builder
	at := 0
	spans := inlineCodeSpans(text)
	for _, m := range matches {
		start := m[0]
		if start > 0 && (text[start-1] == '!' || text[start-1] == '\\') {
			continue
		}
		for len(spans) > 0 && spans[0][1] <= start {
			spans = spans[1:]
		}
		if len(spans) > 0 && spans[0][0] <= start {
			continue
		}
		left, right := m[2], m[3]
		if left < 0 {
			left, right = m[4], m[5]
		}
		if target := markdownFileURL(text[left:right], cwd, home); target != "" {
			b.WriteString(text[at:left])
			b.WriteString(target)
			at = right
		}
	}
	if at == 0 {
		return text
	}
	b.WriteString(text[at:])
	return b.String()
}

func markdownFileURL(raw, cwd, home string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" ||
		strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "\\") || strings.ContainsFunc(u.Path, unicode.IsControl) {
		return ""
	}
	switch {
	case path.IsAbs(u.Path):
		u.Path = path.Clean(u.Path)
	case strings.HasPrefix(u.Path, "~/"):
		if !path.IsAbs(home) {
			return ""
		}
		u.Path = path.Join(home, u.Path[2:])
	default:
		if !path.IsAbs(cwd) {
			return ""
		}
		u.Path = path.Join(cwd, u.Path)
	}
	return (&url.URL{Scheme: "file", Path: u.Path}).String()
}

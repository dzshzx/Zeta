package sessionproto

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui/markdown/parser"
)

const fileURLPrefix = "file://"

// RewriteMarkdownFileLinks 把主机路径改为两端都能复制路径的 file:// 链接。
// 仅处理展示正文，不读取文件，也不把网络地址、其他协议或页内锚点解释成主机路径。
func RewriteMarkdownFileLinks(text, cwd, home string) string {
	if !strings.Contains(text, "](") && !strings.Contains(text, "]:") {
		return text
	}
	var b strings.Builder
	at := 0
	for t := range markdownTargets(text) {
		if t.Kind != parser.Link || t.Auto {
			continue
		}
		if len(t.Dest) >= len(fileURLPrefix) && strings.EqualFold(t.Dest[:len(fileURLPrefix)], fileURLPrefix) && strings.TrimSpace(t.label) != "" {
			continue
		}
		p := markdownLocalPath(withoutSourcePosition(t.Dest), cwd, home)
		if !path.IsAbs(p) {
			continue
		}
		target := (&url.URL{Scheme: "file", Path: p}).String()
		target = strings.ReplaceAll(target, "&", "%26")
		label := t.label
		if strings.TrimSpace(label) == "" {
			label = labelEscaper.Replace(path.Base(p))
		}
		if strings.HasPrefix(text[t.Start:t.End], "["+t.label+"](<") {
			target = "<" + target + ">"
		}
		if t.Title != "" {
			target += ` "` + titleEscaper.Replace(t.Title) + `"`
		}
		b.WriteString(text[at:t.Start])
		b.WriteString("[" + label + "](" + target + ")")
		at = t.End
	}
	if at == 0 {
		return text
	}
	b.WriteString(text[at:])
	return b.String()
}

// Codex 的源码链接常在文件扩展名后附加 :行号 或 :行号:列号。
// 在网址解码前处理，保留文件名中用 %3A 表示的冒号和显式 file:// 目标。
var sourcePosition = regexp.MustCompile(`:[0-9]+(:[0-9]+)?$`)

func withoutSourcePosition(raw string) string {
	if !strings.Contains(raw, ":") || strings.ContainsAny(raw, "?#") || strings.Contains(raw, "://") {
		return raw
	}
	if pos := sourcePosition.FindStringIndex(raw); pos != nil {
		name := raw[:pos[0]]
		if ext := path.Ext(name); len(ext) > 1 && !strings.Contains(ext, ":") {
			return name
		}
	}
	return raw
}

var titleEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "&", "&amp;")
var percentEscape = regexp.MustCompile(`%[[:xdigit:]]{2}|%`)

// markdownLocalPath 只在主机上解析本地目标。查询串和锚点不属于文件名，路径只解码一次。
func markdownLocalPath(raw, cwd, home string) string {
	u, err := url.Parse(raw)
	if err != nil && strings.Contains(raw, "%") {
		// 文件名里的字面百分号可能与 %20 等转义并存。
		u, err = url.Parse(percentEscape.ReplaceAllStringFunc(raw, func(s string) string {
			if s == "%" {
				return "%25"
			}
			return s
		}))
	}
	if err != nil || u.Path == "" || u.User != nil || strings.HasPrefix(raw, "//") ||
		strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "\\") || strings.ContainsFunc(u.Path, unicode.IsControl) {
		return ""
	}
	if u.Scheme != "" && (u.Scheme != "file" || !path.IsAbs(u.Path) || u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
		return ""
	}
	switch {
	case path.IsAbs(u.Path):
		return path.Clean(u.Path)
	case strings.HasPrefix(u.Path, "~/"):
		if !path.IsAbs(home) {
			return u.Path
		}
		return path.Join(home, u.Path[2:])
	case path.IsAbs(cwd):
		return path.Join(cwd, u.Path)
	default:
		return ""
	}
}

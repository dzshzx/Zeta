package sessionproto

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const fileURLPrefix = "file://"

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
	p := u.Path
	switch {
	case path.IsAbs(p):
	case strings.HasPrefix(p, "~/"):
		if !path.IsAbs(home) {
			return p
		}
		p = fsutil.JoinPath(home, strings.TrimLeft(p[2:], "/"))
	case path.IsAbs(cwd):
		p = fsutil.JoinPath(cwd, p)
	default:
		return ""
	}
	// .. 前面的目录可能是符号链接，只有主机文件系统能确定它的上级目录。
	if strings.Contains(p, "/../") || strings.HasSuffix(p, "/..") {
		return p
	}
	return path.Clean(p)
}

func (t markdownTarget) inlineLink(text string) bool {
	return strings.HasPrefix(text[t.Start+1+len(t.label):t.End], "](")
}

// fileLink 只生成展示文本，不读取文件。空串表示保持原链接。
func fileLink(text string, t markdownTarget, cwd, home string) string {
	if t.Auto || (len(t.Dest) >= len(fileURLPrefix) && strings.EqualFold(t.Dest[:len(fileURLPrefix)], fileURLPrefix) && strings.TrimSpace(t.label) != "") {
		return ""
	}
	// 拆完预览图后，只有整个链接都没有文字时才补一次域名。
	if strings.TrimSpace(t.label) == "" {
		if u, err := url.Parse(t.Dest); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
			return "[" + labelEscaper.Replace(u.Hostname()) + text[t.Start+1+len(t.label):t.End]
		}
	}
	p := markdownLocalPath(withoutSourcePosition(t.Dest), cwd, home)
	if !path.IsAbs(p) {
		return ""
	}
	target := (&url.URL{Scheme: "file", Path: p}).String()
	target = strings.ReplaceAll(target, "&", "%26")
	label := t.label
	if strings.TrimSpace(label) == "" {
		label = labelEscaper.Replace(path.Base(p))
	}
	if strings.HasPrefix(text[t.Start+1+len(t.label):t.End], "](<") {
		target = "<" + target + ">"
	}
	if t.Title != "" {
		target += ` "` + titleEscaper.Replace(t.Title) + `"`
	}
	return "[" + label + "](" + target + ")"
}

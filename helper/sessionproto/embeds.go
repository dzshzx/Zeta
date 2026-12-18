package sessionproto

import (
	"encoding/json"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
)

const (
	visualizeStart = "\uE200visualize\uE202"
	visualizeEnd   = "\uE201"
)

// WebEmbed 表示从 Codex visualize 或 Antigravity <agent-embed> 标记中解析出的交互式小网页引用。
type WebEmbed struct {
	Path     string `json:"path"`
	Title    string `json:"title,omitempty"`
	Fragment bool   `json:"fragment,omitempty"`
}

var (
	visualizeMarkerRe = regexp.MustCompile(`\x{E200}visualize\x{E202}([^\x{E201}]*)\x{E201}`)
	agentEmbedTagRe   = regexp.MustCompile(`(?is)<agent-embed\b([^>]*?)(?:/>|>\s*</agent-embed>)`)
	agentEmbedSpanRe  = regexp.MustCompile(`(?is)<agent-embed\b[^>]*>`)
	embedAttrRe       = regexp.MustCompile(`(?is)\b([a-zA-Z_:][a-zA-Z0-9_.:-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	htmlRootTagRe     = regexp.MustCompile(`(?i)^\s*(?:(?:<!--[\s\S]*?-->|<\?xml[^>]*\?>)\s*)*(?:<!doctype\s+html\b|<html(?:[\s>]))`)
)

// AllowedPreviewCDNHosts 是沙盒 HTML 预览默认放行的只读公共前端库与字体 CDN 域名白名单（仅 HTTPS 精确域名匹配）。
var AllowedPreviewCDNHosts = []string{
	"cdn.jsdelivr.net",
	"cdnjs.cloudflare.com",
	"unpkg.com",
	"www.gstatic.com",
	"fonts.googleapis.com",
	"fonts.gstatic.com",
}

var allowedPreviewCDNSet = func() map[string]bool {
	m := make(map[string]bool, len(AllowedPreviewCDNHosts))
	for _, h := range AllowedPreviewCDNHosts {
		m[h] = true
	}
	return m
}()

// IsAllowedPreviewCDN 判断 rawURL 是否指向默认放行的只读公共前端库 CDN（仅允许 HTTPS 且精确匹配白名单域名）。
func IsAllowedPreviewCDN(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil {
		return false
	}
	if port := u.Port(); port != "" && port != "443" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return allowedPreviewCDNSet[host]
}

// ParseVisualizeMarker 解析单个 Codex visualize{"path":"..."} 标记。
func ParseVisualizeMarker(raw string) (WebEmbed, bool) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, visualizeStart) || !strings.HasSuffix(s, visualizeEnd) {
		return WebEmbed{}, false
	}
	payload := strings.TrimSpace(s[len(visualizeStart) : len(s)-len(visualizeEnd)])
	if payload == "" {
		return WebEmbed{}, false
	}
	var obj struct {
		Path  string `json:"path"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal([]byte(payload), &obj); err != nil {
		return WebEmbed{}, false
	}
	p := strings.TrimSpace(obj.Path)
	if p == "" {
		return WebEmbed{}, false
	}
	return WebEmbed{
		Path:     p,
		Title:    strings.TrimSpace(obj.Title),
		Fragment: true,
	}, true
}

// ParseAgentEmbedTag 解析单个 <agent-embed src="..." [title="..."] [fragment="true"]></agent-embed> 标签。
func ParseAgentEmbedTag(raw string) (WebEmbed, bool) {
	m := agentEmbedTagRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil || m[0] != strings.TrimSpace(raw) {
		return WebEmbed{}, false
	}
	var src, title string
	var fragment bool
	for _, attr := range embedAttrRe.FindAllStringSubmatch(m[1], -1) {
		key := strings.ToLower(attr[1])
		val := attr[2]
		if val == "" && attr[3] != "" {
			val = attr[3]
		}
		val = strings.TrimSpace(html.UnescapeString(val))
		switch key {
		case "src":
			src = val
		case "title":
			title = val
		case "fragment":
			fragment = strings.EqualFold(val, "true") || val == "1"
		}
	}
	if src == "" {
		return WebEmbed{}, false
	}
	return WebEmbed{
		Path:     src,
		Title:    title,
		Fragment: fragment,
	}, true
}

func formatAgentEmbedTag(e WebEmbed) string {
	var b strings.Builder
	b.WriteString(`<agent-embed src="`)
	b.WriteString(html.EscapeString(e.Path))
	b.WriteByte('"')
	if e.Title != "" {
		b.WriteString(` title="`)
		b.WriteString(html.EscapeString(e.Title))
		b.WriteByte('"')
	}
	if e.Fragment {
		b.WriteString(` fragment="true"`)
	}
	b.WriteString(`></agent-embed>`)
	return b.String()
}

func resolveEmbedSrc(raw, cwd, home string) (string, bool) {
	p := markdownLocalPath(raw, cwd, home)
	if path.IsAbs(p) {
		return (&url.URL{Scheme: "file", Path: p}).String(), true
	}
	// 已经是 file:// 绝对路径时保留
	if ft, ok := ParseFileURL(raw); ok && path.IsAbs(ft.Path) {
		return (&url.URL{Scheme: "file", Path: ft.Path}).String(), true
	}
	return "", false
}

// NormalizeWebEmbeds 将正文（跳过代码围栏和行内代码）中的 Codex visualize... 与 Antigravity <agent-embed>
// 统一规整为标准 <agent-embed src="file:///abs/path.html" ...></agent-embed>。
func NormalizeWebEmbeds(text, cwd, home string) string {
	return normalizeWebEmbedsWith(text, func(raw string) (string, bool) {
		return resolveEmbedSrc(raw, cwd, home)
	})
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func asciiFoldMatch(s, lowerNeedle string) bool {
	for i := 0; i < len(lowerNeedle); i++ {
		if asciiLowerByte(s[i]) != lowerNeedle[i] {
			return false
		}
	}
	return true
}

// containsASCIIFold 判断 s 中是否包含与全小写 ASCII 模式 lowerNeedle 大小写不敏感匹配的子串（零分配）。
func containsASCIIFold(s, lowerNeedle string) bool {
	n := len(lowerNeedle)
	if n == 0 {
		return true
	}
	if len(s) < n {
		return false
	}
	first := lowerNeedle[0]
	if first < 'a' || first > 'z' {
		for i := 0; i <= len(s)-n; {
			idx := strings.IndexByte(s[i:len(s)-n+1], first)
			if idx < 0 {
				return false
			}
			i += idx
			if asciiFoldMatch(s[i+1:i+n], lowerNeedle[1:]) {
				return true
			}
			i++
		}
		return false
	}
	for i := 0; i <= len(s)-n; i++ {
		if asciiLowerByte(s[i]) == first && asciiFoldMatch(s[i+1:i+n], lowerNeedle[1:]) {
			return true
		}
	}
	return false
}

func normalizeWebEmbedsWith(text string, resolve func(raw string) (string, bool)) string {
	if !strings.Contains(text, visualizeStart) && !containsASCIIFold(text, "<agent-embed") {
		return text
	}
	return TransformOutsideCode(text, func(seg string) string {
		if strings.Contains(seg, visualizeStart) {
			seg = visualizeMarkerRe.ReplaceAllStringFunc(seg, func(match string) string {
				e, ok := ParseVisualizeMarker(match)
				if !ok {
					return match
				}
				src, ok := resolve(e.Path)
				if !ok {
					return match
				}
				e.Path = src
				return formatAgentEmbedTag(e)
			})
		}
		if containsASCIIFold(seg, "<agent-embed") {
			seg = agentEmbedTagRe.ReplaceAllStringFunc(seg, func(match string) string {
				e, ok := ParseAgentEmbedTag(match)
				if !ok {
					return match
				}
				src, ok := resolve(e.Path)
				if !ok {
					return match
				}
				e.Path = src
				return formatAgentEmbedTag(e)
			})
		}
		return seg
	})
}

// StripWebEmbedMarkers 从通知或摘要文本中剥离 Codex visualize 与 <agent-embed> 原始标记，
// 优先保留其 title 文本。
func StripWebEmbedMarkers(text string) string {
	if strings.Contains(text, visualizeStart) {
		text = visualizeMarkerRe.ReplaceAllStringFunc(text, func(match string) string {
			if e, ok := ParseVisualizeMarker(match); ok && e.Title != "" {
				return e.Title
			}
			return ""
		})
	}
	if containsASCIIFold(text, "<agent-embed") {
		text = agentEmbedTagRe.ReplaceAllStringFunc(text, func(match string) string {
			if e, ok := ParseAgentEmbedTag(match); ok && e.Title != "" {
				return e.Title
			}
			return ""
		})
	}
	return text
}

// WrapHTMLFragment 对缺少 <!doctype html> / <html> 外壳的 HTML 片段（如 Codex visualize 输出）
// 自动包裹跟随深浅色主题的响应式 HTML5 外壳；完整 HTML 文档原样返回。
func WrapHTMLFragment(raw string, dark bool) string {
	trimmed := strings.TrimPrefix(raw, "\uFEFF")
	if htmlRootTagRe.MatchString(trimmed) {
		return raw
	}
	scheme := "light"
	bg, fg, muted, border, surface := "#ffffff", "#1c1c1e", "#6e6e73", "#e5e5ea", "#f5f5f7"
	if dark {
		scheme = "dark"
		bg, fg, muted, border, surface = "#141416", "#f2f2f7", "#98989d", "#2c2c2e", "#1c1c1e"
	}
	var b strings.Builder
	b.Grow(len(raw) + 512)
	b.WriteString("<!doctype html>\n<html lang=\"zh-CN\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<style>\n:root{color-scheme:")
	b.WriteString(scheme)
	b.WriteString(";--bg:")
	b.WriteString(bg)
	b.WriteString(";--fg:")
	b.WriteString(fg)
	b.WriteString(";--muted:")
	b.WriteString(muted)
	b.WriteString(";--border:")
	b.WriteString(border)
	b.WriteString(";--surface:")
	b.WriteString(surface)
	b.WriteString(";}\n*,*::before,*::after{box-sizing:border-box;}\n")
	b.WriteString("html,body{margin:0;padding:0;background:var(--bg);color:var(--fg);font-family:-apple-system,BlinkMacSystemFont,\"Segoe UI\",Roboto,\"PingFang SC\",\"Microsoft YaHei\",sans-serif;line-height:1.5;}\n")
	b.WriteString("body{padding:16px;}\nimg,svg,canvas{max-width:100%;height:auto;}\n</style>\n</head>\n<body>\n")
	b.WriteString(raw)
	if !strings.HasSuffix(raw, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

// TransformOutsideCode 对 Markdown 中不在围栏代码块（``` / ~~~）和行内反引号内的连续正文块依次应用 fn（支持跨行标签如多行 <agent-embed>）。
func TransformOutsideCode(text string, fn func(string) string) string {
	if text == "" || fn == nil {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	var block strings.Builder
	flushBlock := func() {
		if block.Len() == 0 {
			return
		}
		b.WriteString(transformLineOutsideInlineCode(block.String(), fn))
		block.Reset()
	}
	var fences fenceTracker
	for pos := 0; pos < len(text); {
		lineWithEOL, lineNoEOL, nextPos := nextLine(text, pos)
		pos = nextPos
		opened, closed, _ := fences.step(lineNoEOL)
		if opened {
			flushBlock()
		}
		if opened || closed || fences.inFence() {
			b.WriteString(lineWithEOL)
			continue
		}
		block.WriteString(lineWithEOL)
	}
	flushBlock()
	return b.String()
}

func transformLineOutsideInlineCode(line string, fn func(string) string) string {
	if !strings.ContainsRune(line, '`') {
		return fn(line)
	}
	var b strings.Builder
	b.Grow(len(line))
	plainStart := 0
	i := 0
	for i < len(line) {
		if line[i] != '`' {
			i++
			continue
		}
		run := 0
		for i+run < len(line) && line[i+run] == '`' {
			run++
		}
		// 寻找同长度的闭合反引号串
		j := i + run
		closed := -1
		for j < len(line) {
			if line[j] != '`' {
				j++
				continue
			}
			n := 0
			for j+n < len(line) && line[j+n] == '`' {
				n++
			}
			if n == run {
				closed = j + n
				break
			}
			j += n
		}
		if closed < 0 {
			i += run
			continue
		}
		if plainStart < i {
			b.WriteString(fn(line[plainStart:i]))
		}
		b.WriteString(line[i:closed])
		i = closed
		plainStart = closed
	}
	if plainStart < len(line) {
		b.WriteString(fn(line[plainStart:]))
	}
	return b.String()
}

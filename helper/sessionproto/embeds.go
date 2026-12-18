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
	agentEmbedOpen = "<agent-embed"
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

// ContainsASCIIFold 判断 s 中是否包含与全小写 ASCII 模式 lowerNeedle 大小写不敏感匹配的子串（零分配）。
func ContainsASCIIFold(s, lowerNeedle string) bool {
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

func lastIndexASCIIFold(s, lowerNeedle string) int {
	for i := len(s) - len(lowerNeedle); i >= 0; i-- {
		if asciiFoldMatch(s[i:i+len(lowerNeedle)], lowerNeedle) {
			return i
		}
	}
	return -1
}

// HasAgentEmbed 判断 text 中是否可能有 <agent-embed> 标签。
func HasAgentEmbed(text string) bool {
	return ContainsASCIIFold(text, agentEmbedOpen)
}

// ReplaceAgentEmbeds 用 fn 的结果替换 text 中每个闭合的 <agent-embed> 标签；解析不出内容时 ok 为 false。
func ReplaceAgentEmbeds(text string, fn func(match string, e WebEmbed, ok bool) string) string {
	if !HasAgentEmbed(text) {
		return text
	}
	return agentEmbedTagRe.ReplaceAllStringFunc(text, func(match string) string {
		e, ok := ParseAgentEmbedTag(match)
		return fn(match, e, ok)
	})
}

// replaceEmbedMarkers 先换 Codex visualize 标记，再换 <agent-embed>（前一步换出来的标签也会经过后一步）。
func replaceEmbedMarkers(text string, fn func(match string, e WebEmbed, ok bool) string) string {
	if strings.Contains(text, visualizeStart) {
		text = visualizeMarkerRe.ReplaceAllStringFunc(text, func(match string) string {
			e, ok := ParseVisualizeMarker(match)
			return fn(match, e, ok)
		})
	}
	return ReplaceAgentEmbeds(text, fn)
}

func normalizeWebEmbedsWith(text string, resolve func(raw string) (string, bool)) string {
	if !strings.Contains(text, visualizeStart) && !HasAgentEmbed(text) {
		return text
	}
	return TransformOutsideCode(text, func(seg string) string {
		return replaceEmbedMarkers(seg, func(match string, e WebEmbed, ok bool) string {
			if !ok {
				return match
			}
			if e.Path, ok = resolve(e.Path); !ok {
				return match
			}
			return formatAgentEmbedTag(e)
		})
	})
}

// embedTagPending 报告从 <agent-embed 开始的 tail 是不是还在写这个标记：已经闭合的不是；开始标签写完后
// 接着写起了别的正文的也不是（漏写了结束标签，再等下去后面的正文一直不显示）。
func embedTagPending(tail string) bool {
	const closing = "</agent-embed>"
	if strings.Contains(tail, "/>") || ContainsASCIIFold(tail, closing) {
		return false
	}
	_, rest, opened := strings.Cut(tail, ">")
	if !opened {
		return true
	}
	rest = strings.TrimSpace(rest)
	return len(rest) <= len(closing) && strings.EqualFold(rest, closing[:len(rest)])
}

// StripIncompleteEmbedTail 截掉流式正文末尾还没写完的嵌入标记，避免源码闪现；代码围栏与行内反引号里的不动。
func StripIncompleteEmbedTail(src string) string {
	visIdx := strings.LastIndex(src, visualizeStart)
	if visIdx >= 0 && strings.Contains(src[visIdx:], visualizeEnd) {
		visIdx = -1
	}
	embIdx := lastIndexASCIIFold(src, agentEmbedOpen)
	if embIdx >= 0 && !embedTagPending(src[embIdx:]) {
		embIdx = -1
	}
	if visIdx < 0 && embIdx < 0 {
		return src
	}

	// 只裁最后一段围栏与行内代码之外的正文。
	var fences fenceTracker
	plainStart := 0
	for pos := 0; pos < len(src); {
		_, line, next := nextLine(src, pos)
		pos = next
		if _, closed, _ := fences.step(line); closed {
			plainStart = pos
		}
	}
	if fences.inFence() {
		return src
	}
	for i := plainStart; i < len(src); {
		if src[i] != '`' {
			i++
			continue
		}
		run := backtickRun(src, i)
		end := closingBackticks(src, i+run, run)
		if end < 0 {
			return src // 末尾在未闭合的行内反引号里，不裁。
		}
		i, plainStart = end, end
	}
	cutAt := len(src)
	for _, idx := range []int{visIdx, embIdx} {
		if idx >= plainStart {
			cutAt = min(cutAt, idx)
		}
	}
	return src[:cutAt]
}

func backtickRun(s string, at int) int {
	n := 0
	for at+n < len(s) && s[at+n] == '`' {
		n++
	}
	return n
}

// closingBackticks 从 from 起找恰好 run 个连续反引号，返回其后的位置；没有时返回 -1。
func closingBackticks(s string, from, run int) int {
	for j := from; j < len(s); {
		n := backtickRun(s, j)
		if n == run {
			return j + n
		}
		j += max(n, 1)
	}
	return -1
}

// StripWebEmbedMarkers 从通知或摘要文本中剥离 Codex visualize 与 <agent-embed> 原始标记，
// 优先保留其 title 文本。
func StripWebEmbedMarkers(text string) string {
	return replaceEmbedMarkers(text, func(_ string, e WebEmbed, _ bool) string { return e.Title })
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
		run := backtickRun(line, i)
		closed := closingBackticks(line, i+run, run)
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

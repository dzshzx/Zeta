package sessionproto

import (
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const fileURLPrefix = "file://"

// FileTarget 是从 file:// 链接或本地代码引用解析出的主机绝对路径及可选 1-based 行范围。
// 无行号时 StartLine 和 EndLine 均为 0；单行时 StartLine == EndLine > 0。
type FileTarget struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
}

// 源码行号/行范围后缀：
//   - :12 / :12:4 / :12-20
//   - #L12 / #L12-L20 / #L12-20 / #L12C4 / #L12C4-L20C8
var (
	sourceColonPos = regexp.MustCompile(`:([0-9]+)(?:(?::([0-9]+))|(?:-([0-9]+)))?$`)
	hashLineRange  = regexp.MustCompile(`^L([0-9]+)(?:C[0-9]+)?(?:-L?([0-9]+)(?:C[0-9]+)?)?$`)
	barePathLineRe = regexp.MustCompile(`(?:~/|\.\.?/|/)?[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)*\.[A-Za-z][A-Za-z0-9]{0,9}(?::[1-9][0-9]*(?:-[1-9][0-9]*|:[1-9][0-9]*)?|#L[1-9][0-9]*(?:C[1-9][0-9]*)?(?:-L?[1-9][0-9]*(?:C[1-9][0-9]*)?)?)`)
)

// knownTextExts 是常见代码、配置与文档扩展名，用于压缩包按扩展名分类及行内/裸路径精确识别（防误触英文词与域名）。
var knownTextExts = map[string]bool{
	".go": true, ".kt": true, ".kts": true, ".java": true, ".py": true, ".pyi": true,
	".js": true, ".mjs": true, ".cjs": true, ".jsx": true, ".ts": true, ".mts": true, ".cts": true, ".tsx": true,
	".rs": true, ".c": true, ".h": true, ".cc": true, ".cpp": true, ".cxx": true, ".hh": true, ".hpp": true, ".hxx": true,
	".cs": true, ".swift": true, ".m": true, ".mm": true, ".rb": true, ".php": true, ".lua": true, ".zig": true,
	".dart": true, ".scala": true, ".groovy": true, ".gradle": true, ".clj": true, ".ex": true, ".exs": true, ".erl": true,
	".hs": true, ".ml": true, ".fs": true, ".r": true, ".jl": true, ".pl": true, ".pm": true, ".nim": true, ".v": true,
	".sh": true, ".bash": true, ".zsh": true, ".fish": true, ".ps1": true, ".bat": true, ".cmd": true,
	".html": true, ".htm": true, ".xhtml": true, ".css": true, ".scss": true, ".sass": true, ".less": true,
	".vue": true, ".svelte": true, ".astro": true,
	".json": true, ".jsonc": true, ".json5": true, ".jsonl": true, ".ndjson": true,
	".yaml": true, ".yml": true, ".toml": true, ".ini": true, ".cfg": true, ".conf": true, ".env": true, ".properties": true,
	".xml": true, ".xsd": true, ".xsl": true, ".plist": true, ".svg": true,
	".md": true, ".markdown": true, ".mdx": true, ".rst": true, ".adoc": true, ".tex": true, ".txt": true, ".log": true,
	".csv": true, ".tsv": true, ".sql": true, ".graphql": true, ".gql": true, ".proto": true, ".thrift": true,
	".diff": true, ".patch": true, ".mod": true, ".sum": true, ".lock": true, ".cmake": true, ".mk": true, ".dockerfile": true,
	".tf": true, ".tfvars": true, ".hcl": true, ".nix": true, ".vim": true, ".el": true, ".asm": true, ".s": true,
}

// knownLinkableExts 在 knownTextExts 基础上包含常见交付文档、图片、音视频和压缩包扩展名。
var knownLinkableExts = func() map[string]bool {
	m := make(map[string]bool, len(knownTextExts)+32)
	for k := range knownTextExts {
		m[k] = true
	}
	for _, extra := range []string{
		".pdf", ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".heic", ".heif", ".avif", ".ico",
		".mp3", ".wav", ".m4a", ".aac", ".ogg", ".flac", ".opus", ".weba",
		".mp4", ".webm", ".mov", ".m4v", ".mkv", ".ogv", ".3gp",
		".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar",
		".xlsx", ".xls", ".docx", ".doc", ".pptx", ".ppt", ".wasm", ".apk", ".jar",
	} {
		m[extra] = true
	}
	return m
}()

func normalizeLineRange(start, end int) (int, int) {
	if start <= 0 {
		return 0, 0
	}
	if end <= 0 || end < start {
		return start, start
	}
	return start, end
}

func parsePositiveInt(s string) int {
	if s == "" || len(s) > 9 {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func parseHashLineRange(fragment string) (int, int) {
	if fragment == "" {
		return 0, 0
	}
	m := hashLineRange.FindStringSubmatch(fragment)
	if m == nil {
		return 0, 0
	}
	return normalizeLineRange(parsePositiveInt(m[1]), parsePositiveInt(m[2]))
}

// splitSourcePosition 从原始链接目标中拆出源码行号/行范围（支持 #Lstart(-Lend) 及扩展名后的 :line(:col) / :start-end）。
// 在 URL 解码前处理，保留文件名中用 %3A 表示的冒号与非扩展名后的冒号（如 out/release:2026）。
func splitSourcePosition(raw string) (clean string, startLine, endLine int) {
	base := raw
	var frag string
	if idx := strings.IndexByte(raw, '#'); idx >= 0 {
		base = raw[:idx]
		frag = raw[idx+1:]
	}
	startLine, endLine = parseHashLineRange(frag)

	if strings.ContainsRune(base, '?') || !strings.ContainsRune(base, ':') {
		return base, startLine, endLine
	}
	// 对 file:// 目标只检查路径部分；其它 scheme（http://、tel: 等）不拆冒号
	checkPart, prefix := base, ""
	if strings.Contains(base, "://") {
		if len(base) < len(fileURLPrefix) || !strings.EqualFold(base[:len(fileURLPrefix)], fileURLPrefix) {
			return base, startLine, endLine
		}
		prefix = base[:len(fileURLPrefix)]
		checkPart = base[len(fileURLPrefix):]
	}
	m := sourceColonPos.FindStringSubmatchIndex(checkPart)
	if m == nil {
		return base, startLine, endLine
	}
	name := checkPart[:m[0]]
	ext := fileExtension(name)
	if len(ext) <= 1 || strings.ContainsRune(ext, ':') {
		return base, startLine, endLine
	}
	s := parsePositiveInt(checkPart[m[2]:m[3]])
	if s <= 0 {
		return base, startLine, endLine
	}
	if startLine == 0 {
		e := 0
		if m[6] >= 0 && m[7] >= 0 {
			e = parsePositiveInt(checkPart[m[6]:m[7]])
		}
		startLine, endLine = normalizeLineRange(s, e)
	}
	return prefix + name, startLine, endLine
}

// FormatFileURL 将主机绝对路径与可选 1-based 行范围格式化为标准 file:///abs/path(#Lstart(-Lend)) 链接。
func FormatFileURL(absPath string, startLine, endLine int) string {
	startLine, endLine = normalizeLineRange(startLine, endLine)
	u := &url.URL{Scheme: "file", Path: absPath}
	if startLine > 0 {
		if endLine > startLine {
			u.Fragment = "L" + strconv.Itoa(startLine) + "-L" + strconv.Itoa(endLine)
		} else {
			u.Fragment = "L" + strconv.Itoa(startLine)
		}
	}
	return strings.ReplaceAll(u.String(), "&", "%26")
}

// ParseFileURL 解析 file:// 链接（兼容 #Lstart、#Lstart-Lend、#LstartCcol-LendCcol、:line、:line:col、:start-end），
// 返回解码后的主机绝对路径及规整后的 1-based 行范围。
func ParseFileURL(raw string) (FileTarget, bool) {
	s := strings.TrimSpace(raw)
	if len(s) <= len(fileURLPrefix) || !strings.EqualFold(s[:len(fileURLPrefix)], fileURLPrefix) {
		return FileTarget{}, false
	}
	clean, startLine, endLine := splitSourcePosition(s)
	p := markdownLocalPath(clean, "", "")
	if !path.IsAbs(p) {
		return FileTarget{}, false
	}
	return FileTarget{Path: p, StartLine: startLine, EndLine: endLine}, true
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
	if u.Scheme != "" && (!strings.EqualFold(u.Scheme, "file") || !path.IsAbs(u.Path) || u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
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

func formatRewrittenLink(text string, t markdownTarget, absPath string, startLine, endLine int) string {
	target := FormatFileURL(absPath, startLine, endLine)
	// 已是标准 file:// 目标且有非空文字时保持原文不变，避免多余改写。
	if len(t.Dest) >= len(fileURLPrefix) && strings.EqualFold(t.Dest[:len(fileURLPrefix)], fileURLPrefix) &&
		strings.TrimSpace(t.label) != "" && t.Dest == target {
		return ""
	}
	label := t.label
	if strings.TrimSpace(label) == "" {
		label = labelEscaper.Replace(path.Base(absPath))
	}
	if idx := t.Start + 1 + len(t.label); idx+3 <= t.End && idx+3 <= len(text) && strings.HasPrefix(text[idx:t.End], "](<") {
		target = "<" + target + ">"
	}
	if t.Title != "" {
		target += ` "` + titleEscaper.Replace(t.Title) + `"`
	}
	return "[" + label + "](" + target + ")"
}

// fileLinkWith 只生成展示文本，不读取文件。空串表示保持原链接。
func fileLinkWith(text string, t markdownTarget, resolve func(string) string) string {
	if t.Auto {
		return ""
	}
	// 拆完预览图后，只有整个链接都没有文字时才补一次域名。
	if strings.TrimSpace(t.label) == "" {
		if u, err := url.Parse(t.Dest); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
			return "[" + labelEscaper.Replace(u.Hostname()) + text[t.Start+1+len(t.label):t.End]
		}
	}
	cleanDest, startLine, endLine := splitSourcePosition(t.Dest)
	p := resolve(cleanDest)
	if !path.IsAbs(p) {
		return ""
	}
	return formatRewrittenLink(text, t, p, startLine, endLine)
}

// fileLink 只生成展示文本，不读取文件。空串表示保持原链接。
func fileLink(text string, t markdownTarget, cwd, home string) string {
	return fileLinkWith(text, t, func(clean string) string {
		return markdownLocalPath(clean, cwd, home)
	})
}

// mediaImageLink 将指向本地音视频的 ![说明](路径) 规整为 ![说明](file:///abs/path)，
// 其余图片目标返回空串（留给 SplitMarkdownImages 拆图或保持原样）。
func mediaImageLink(text string, t markdownTarget, cwd, home string) string {
	p := markdownLocalPath(t.Dest, cwd, home)
	if !path.IsAbs(p) {
		return ""
	}
	if k, _ := MediaKindByExt(p); k == "" {
		return ""
	}
	return formatRewrittenImage(text, t, p)
}

func (t markdownTarget) imageDestAngle(text string) bool {
	idx := t.Start + 2 + len(t.label)
	return t.Start+2 <= idx && idx+3 <= t.End && idx+3 <= len(text) && strings.HasPrefix(text[idx:t.End], "](<")
}

func formatRewrittenImage(text string, t markdownTarget, absPath string) string {
	target := FormatFileURL(absPath, 0, 0)
	if t.Dest == target && t.inlineImage(text) {
		return ""
	}
	destPart := target
	if t.imageDestAngle(text) {
		destPart = "<" + target + ">"
	}
	if t.Title != "" {
		destPart += ` "` + titleEscaper.Replace(t.Title) + `"`
	}
	return "![" + t.label + "](" + destPart + ")"
}

func (t markdownTarget) inlineImage(text string) bool {
	idx := t.Start + 2 + len(t.label)
	return t.Start+2 <= idx && idx+2 <= t.End && idx+2 <= len(text) && strings.HasPrefix(text[idx:t.End], "](")
}

func isPlausibleExtForPath(ext string, hasSlash bool) bool {
	if len(ext) < 2 || len(ext) > 12 {
		return false
	}
	lower := strings.ToLower(ext)
	if knownLinkableExts[lower] {
		return true
	}
	if !hasSlash {
		return false
	}
	// 带目录路径时允许 1-8 位以字母开头的 ASCII 字母数字扩展名
	tail := lower[1:]
	if len(tail) == 0 || len(tail) > 8 || tail[0] < 'a' || tail[0] > 'z' {
		return false
	}
	for i := 1; i < len(tail); i++ {
		c := tail[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func looksLikeDomainPath(p string) bool {
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") {
		return false
	}
	first, _, ok := strings.Cut(p, "/")
	if !ok || !strings.ContainsRune(first, '.') {
		return false
	}
	// 例如 github.com/a/b.go、cdn.jsdelivr.net/a.js
	if dot := strings.LastIndexByte(first, '.'); dot > 0 && dot < len(first)-1 {
		tld := strings.ToLower(first[dot+1:])
		switch tld {
		case "com", "org", "net", "io", "dev", "app", "edu", "gov", "cn", "ai", "co", "me", "gg", "xyz", "local":
			return true
		}
	}
	return false
}

func resolveSourceFileRef(raw string, requireLine bool, resolve func(clean string) string) (string, bool) {
	clean, startLine, endLine := splitSourcePosition(raw)
	hasLine := startLine > 0
	hasSlash := strings.ContainsRune(clean, '/')
	if requireLine && !hasLine {
		return "", false
	}
	if !hasLine && !hasSlash {
		return "", false
	}
	if looksLikeDomainPath(clean) {
		return "", false
	}
	if !isPlausibleExtForPath(fileExtension(clean), hasSlash) {
		return "", false
	}
	p := resolve(clean)
	if !path.IsAbs(p) {
		return "", false
	}
	return FormatFileURL(p, startLine, endLine), true
}

// ResolveCodeLink 判断行内反引号里的文字 code 是否为有效本地文件路径或带行号引用，
// 返回标准 file:///abs/path(#Lstart(-Lend)) 目标；非有效文件引用（如普通代码、命令、域名、时刻）返回 "", false。
// 可直接对接 mygo markdown.Options.CodeLink。
func ResolveCodeLink(code, cwd, home string) (string, bool) {
	s := strings.TrimSpace(code)
	if s == "" || s != code || strings.ContainsAny(s, " \t\r\n<>\"'|;,()[]{}") {
		return "", false
	}
	if len(s) >= len(fileURLPrefix) && strings.EqualFold(s[:len(fileURLPrefix)], fileURLPrefix) {
		ft, ok := ParseFileURL(s)
		if !ok {
			return "", false
		}
		return FormatFileURL(ft.Path, ft.StartLine, ft.EndLine), true
	}
	if strings.Contains(s, "://") || strings.ContainsRune(s, '\\') {
		return "", false
	}
	return resolveSourceFileRef(s, false, func(clean string) string {
		return markdownLocalPath(clean, cwd, home)
	})
}

func isBarePathLeftBoundary(s string, start int) bool {
	if start <= 0 {
		return true
	}
	prev := s[start-1]
	// 排除 scheme://path（以 '/' 结尾）、user@host、反斜杠（Windows 路径或 Markdown 转义）、已有路径拼接或单词中间
	if prev == '/' || prev == '\\' || prev == '@' || prev == '_' || prev == '.' || prev == '-' || prev == ':' ||
		(prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') {
		return false
	}
	if prev < utf8.RuneSelf {
		return true
	}
	// 路径匹配只认 ASCII，前面紧挨着中文等文字时可能正切在一个更长的路径中间：「见src/a.go:12」照常成链接，
	// 「src/组件/index.ts:12」「src/组件v2/a.go:12」不改写，免得指到别的文件。
	before := strings.TrimRightFunc(s[:start], isPathRune)
	run := s[len(before):start]
	return run == "" || s[start] != '/' && !strings.ContainsAny(run, `/\`)
}

func isPathRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune(`_-./\`, r)
}

func isBarePathRightBoundary(s string, end int) bool {
	if end >= len(s) {
		return true
	}
	next := s[end]
	if next == '/' || next == '_' || next == '-' ||
		(next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || (next >= '0' && next <= '9') {
		return false
	}
	return true
}

// rewriteBareFileRefs 将纯文本片段中带 :行号 / #L行号 的裸路径转为标准 Markdown 文件链接。
func rewriteBareFileRefs(seg, cwd, home string) string {
	return rewriteBareFileRefsWith(seg, func(clean string) string {
		return markdownLocalPath(clean, cwd, home)
	})
}

func rewriteBareFileRefsWith(seg string, resolve func(clean string) string) string {
	if !strings.ContainsAny(seg, ":#") {
		return seg
	}
	var skipSpans [][]int
	if strings.Contains(seg, visualizeStart) {
		skipSpans = append(skipSpans, visualizeMarkerRe.FindAllStringIndex(seg, -1)...)
	}
	if HasAgentEmbed(seg) {
		skipSpans = append(skipSpans, agentEmbedSpanRe.FindAllStringIndex(seg, -1)...)
	}
	inSkip := func(s, e int) bool {
		for _, sp := range skipSpans {
			if s < sp[1] && e > sp[0] {
				return true
			}
		}
		return false
	}
	matches := barePathLineRe.FindAllStringIndex(seg, -1)
	if len(matches) == 0 {
		return seg
	}
	var b strings.Builder
	at := 0
	for _, m := range matches {
		s, e := m[0], m[1]
		if s < at || inSkip(s, e) || !isBarePathLeftBoundary(seg, s) || !isBarePathRightBoundary(seg, e) {
			continue
		}
		tok := seg[s:e]
		target, ok := resolveSourceFileRef(tok, true, resolve)
		if !ok {
			continue
		}
		if b.Len() == 0 {
			b.Grow(len(seg) + 64)
		}
		b.WriteString(seg[at:s])
		b.WriteByte('[')
		b.WriteString(tok)
		b.WriteString("](")
		b.WriteString(target)
		b.WriteByte(')')
		at = e
	}
	if at == 0 {
		return seg
	}
	b.WriteString(seg[at:])
	return b.String()
}

// rewriteCarouselBlocks 扫描顶层 carousel 围栏块，按 <!-- slide --> 拆分各页并对其正文应用 rewriteSlide
// （忽略各页嵌套代码围栏内的分隔符），保留原始围栏与分隔行不变。
func rewriteCarouselBlocks(text string, rewriteSlide func(string) string) string {
	if !ContainsASCIIFold(text, "carousel") {
		return text
	}
	var b strings.Builder
	var fences fenceTracker
	inCarousel := false
	changed := false
	var carouselBody strings.Builder

	flushCarousel := func() {
		body := carouselBody.String()
		carouselBody.Reset()
		next := rewriteCarouselBody(body, rewriteSlide)
		if next != body {
			changed = true
		}
		b.WriteString(next)
	}

	for pos := 0; pos < len(text); {
		lineWithEOL, lineNoEOL, nextPos := nextLine(text, pos)
		pos = nextPos
		opened, closed, rest := fences.step(lineNoEOL)
		if opened {
			fields := strings.Fields(rest)
			inCarousel = len(fields) > 0 && strings.EqualFold(fields[0], "carousel")
			b.WriteString(lineWithEOL)
			continue
		}
		if closed {
			if inCarousel {
				flushCarousel()
				inCarousel = false
			}
			b.WriteString(lineWithEOL)
			continue
		}
		if inCarousel {
			carouselBody.WriteString(lineWithEOL)
			continue
		}
		b.WriteString(lineWithEOL)
	}
	if inCarousel {
		// 未闭合的流式 carousel 块也改写当前已输出页
		flushCarousel()
	}
	if !changed {
		return text
	}
	return b.String()
}

func rewriteCarouselBody(body string, rewriteSlide func(string) string) string {
	if body == "" {
		return ""
	}
	var out strings.Builder
	out.Grow(len(body))
	forEachCarouselSlide(body, func(slide, sep string) {
		if slide != "" {
			out.WriteString(rewriteSlide(slide))
		}
		out.WriteString(sep)
	})
	return out.String()
}

func rewriteLocalMediaOrImage(text string, t markdownTarget, cwd, home string) string {
	p := markdownLocalPath(t.Dest, cwd, home)
	if !path.IsAbs(p) {
		return ""
	}
	if ImageMimeByExt(p) == "" {
		if k, _ := MediaKindByExt(p); k == "" {
			return ""
		}
	}
	return formatRewrittenImage(text, t, p)
}

func (p MarkdownLinks) rewriteBody(cwd, home string, rewriteConv bool, exists func(string) bool) (string, []ConversationLink) {
	return p.rewriteWith(
		func(t markdownTarget) string { return fileLink(p.text, t, cwd, home) },
		func(t markdownTarget) string { return mediaImageLink(p.text, t, cwd, home) },
		func(code string) (string, bool) { return ResolveCodeLink(code, cwd, home) },
		func(seg string) string { return rewriteBareFileRefs(seg, cwd, home) },
		rewriteConv,
		exists,
	)
}

func rewriteCarouselSlideLinks(slide, cwd, home string) string {
	out := NormalizeWebEmbeds(slide, cwd, home)
	rewritten, _ := ParseMarkdownLinks(out).rewriteWith(
		func(t markdownTarget) string { return fileLink(out, t, cwd, home) },
		func(t markdownTarget) string { return rewriteLocalMediaOrImage(out, t, cwd, home) },
		func(code string) (string, bool) { return ResolveCodeLink(code, cwd, home) },
		func(seg string) string { return rewriteBareFileRefs(seg, cwd, home) },
		false,
		nil,
	)
	return rewritten
}

// RewriteFileLinks 统一改写 Markdown 中的本地文件链接（保留并规整 :行号 / #L起始-L结束）、
// 本地音视频 ![说明](路径)、行内反引号文件引用、正文带 :行号 的裸路径、carousel 轮播页内引用以及交互式小网页嵌入标记。
// 不修改 conversation:// 会话链接，纯内存计算，零文件 I/O。
func RewriteFileLinks(text, cwd, home string) string {
	out := NormalizeWebEmbeds(text, cwd, home)
	rewritten, _ := ParseMarkdownLinks(out).rewriteBody(cwd, home, false, nil)
	return rewriteCarouselBlocks(rewritten, func(slide string) string {
		return rewriteCarouselSlideLinks(slide, cwd, home)
	})
}

func resolvePreferDir(raw, primaryDir, fallbackDir, home string, exists func(string) bool) string {
	var primaryPath string
	if primaryDir != "" {
		primaryPath = markdownLocalPath(raw, primaryDir, home)
		if path.IsAbs(primaryPath) {
			// 绝对路径或 ~/ 路径不受目录顺序影响；相对路径优先命中 primaryDir 中真实存在的文件，或 fallbackDir 为空时回退 primaryDir。
			if fallbackDir == "" || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "~/") || strings.Contains(raw, "://") || (exists != nil && exists(primaryPath)) {
				return primaryPath
			}
		}
	}
	if fallbackDir != "" {
		if p := markdownLocalPath(raw, fallbackDir, home); path.IsAbs(p) {
			return p
		}
	}
	if primaryDir != "" {
		return primaryPath
	}
	return markdownLocalPath(raw, "", home)
}

type artifactStatEntry struct {
	exists  bool
	version string
}

// RewriteArtifactMarkdown 改写产物 Markdown 文档中的本地文件链接、嵌入式本地图片（光栅与 SVG）、
// 本地音视频、行内反引号引用、正文裸路径、carousel 轮播页内引用与交互式小网页标记。
// 相对路径优先解析到 artifactDir（会话 brain 目录）中存在的文件，其次回退到对话 cwd；
// 单次调用内按路径缓存 stat 结果，避免对同一文件重复查盘。
// 返回改写后的正文以及解析出的本地图片路径 -> 文件版本映射。
func RewriteArtifactMarkdown(text, artifactDir, cwd, home string, stat func(string) (exists bool, version string)) (string, map[string]string) {
	baseDir := cwd
	if baseDir == "" {
		baseDir = artifactDir
	}
	var statCache map[string]artifactStatEntry
	getStat := func(p string) artifactStatEntry {
		if stat == nil || p == "" {
			return artifactStatEntry{}
		}
		if e, ok := statCache[p]; ok {
			return e
		}
		exists, version := stat(p)
		e := artifactStatEntry{exists: exists, version: version}
		if statCache == nil {
			statCache = map[string]artifactStatEntry{}
		}
		statCache[p] = e
		return e
	}
	exists := func(p string) bool {
		return getStat(p).exists
	}
	var imageVersions map[string]string
	recordVersion := func(absPath string) {
		if stat == nil || !path.IsAbs(absPath) {
			return
		}
		if v := getStat(absPath).version; v != "" {
			if imageVersions == nil {
				imageVersions = map[string]string{}
			}
			imageVersions[absPath] = v
		}
	}
	resolveEmbed := func(raw string) (string, bool) {
		p := resolvePreferDir(raw, artifactDir, cwd, home, exists)
		if path.IsAbs(p) {
			return (&url.URL{Scheme: "file", Path: p}).String(), true
		}
		if ft, ok := ParseFileURL(raw); ok && path.IsAbs(ft.Path) {
			return (&url.URL{Scheme: "file", Path: ft.Path}).String(), true
		}
		return "", false
	}
	rewriteBody := func(src string) string {
		out := normalizeWebEmbedsWith(src, resolveEmbed)
		rewritten, _ := ParseMarkdownLinks(out).rewriteWith(
			func(t markdownTarget) string {
				return fileLinkWith(out, t, func(clean string) string {
					return resolvePreferDir(clean, artifactDir, cwd, home, exists)
				})
			},
			func(t markdownTarget) string {
				p := resolvePreferDir(t.Dest, artifactDir, cwd, home, exists)
				if !path.IsAbs(p) {
					return ""
				}
				if ImageMimeByExt(p) != "" {
					recordVersion(p)
				} else if k, _ := MediaKindByExt(p); k == "" {
					return ""
				}
				return formatRewrittenImage(out, t, p)
			},
			func(code string) (string, bool) {
				if dest, ok := ResolveCodeLink(code, artifactDir, home); ok {
					if ft, fok := ParseFileURL(dest); fok && (cwd == "" || exists(ft.Path)) {
						return dest, true
					}
				}
				return ResolveCodeLink(code, baseDir, home)
			},
			func(seg string) string {
				return rewriteBareFileRefsWith(seg, func(clean string) string {
					return resolvePreferDir(clean, artifactDir, cwd, home, exists)
				})
			},
			false,
			nil,
		)
		return rewritten
	}
	rewritten := rewriteBody(text)
	rewritten = rewriteCarouselBlocks(rewritten, rewriteBody)
	return rewritten, imageVersions
}

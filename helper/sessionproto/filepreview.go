package sessionproto

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

// FileStat 是 files.stat 的结果：描述主机上一个路径的基本信息与识别出的预览种类。
type FileStat struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Dir   bool   `json:"dir,omitempty"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime,omitempty"` // Unix 纳秒，用作预览缓存的版本号。
	Kind  string `json:"kind"`
	Mime  string `json:"mime,omitempty"`
}

var audioMimeByExt = map[string]string{
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".flac": "audio/flac",
	".opus": "audio/opus",
	".weba": "audio/webm",
}

var videoMimeByExt = map[string]string{
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".mov":  "video/quicktime",
	".m4v":  "video/x-m4v",
	".mkv":  "video/x-matroska",
	".ogv":  "video/ogg",
	".3gp":  "video/3gpp",
}

// 常见交付物与 HTML 伴随静态资源的 MIME 映射。
var mimeByExt = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".xhtml": "application/xhtml+xml; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".js":    "application/javascript; charset=utf-8",
	".mjs":   "application/javascript; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".map":   "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".svgz":  "image/svg+xml",
	".ico":   "image/x-icon",
	".pdf":   "application/pdf",
	".md":    "text/markdown; charset=utf-8",
	".txt":   "text/plain; charset=utf-8",
	".csv":   "text/csv; charset=utf-8",
	".tsv":   "text/tab-separated-values; charset=utf-8",
	".xml":   "application/xml; charset=utf-8",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".eot":   "application/vnd.ms-fontobject",
	".wasm":  "application/wasm",
	".zip":   "application/zip",
	".tar":   "application/x-tar",
	".gz":    "application/gzip",
	".tgz":   "application/gzip",
	".xlsx":  "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xls":   "application/vnd.ms-excel",
	".docx":  "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".doc":   "application/msword",
	".pptx":  "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".ppt":   "application/vnd.ms-powerpoint",
	".apk":   "application/vnd.android.package-archive",
}

func mediaKindByLowerExt(ext string) (kind, mime string) {
	if m := audioMimeByExt[ext]; m != "" {
		return ArtifactAudio, m
	}
	if m := videoMimeByExt[ext]; m != "" {
		return ArtifactVideo, m
	}
	return "", ""
}

// MediaKindByExt 按路径扩展名判断是否为本地音视频，返回 ArtifactAudio / ArtifactVideo 及 MIME。
func MediaKindByExt(name string) (kind, mime string) {
	return mediaKindByLowerExt(strings.ToLower(fileExtension(name)))
}

// ArchiveFormatByExt 按文件名扩展名返回支持的压缩包格式（"zip"、"tar.gz"、"tar"）；
// 严格按扩展名区分，不匹配 .xlsx/.docx/.pptx/.apk/.jar 等容器格式。
func ArchiveFormatByExt(name string) string {
	base := name
	if sep := max(strings.LastIndexByte(base, '/'), strings.LastIndexByte(base, '\\')); sep >= 0 {
		base = base[sep+1:]
	}
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, ".tar.gz") {
		prefix := lower[:len(lower)-len(".tar.gz")]
		if strings.Trim(prefix, ".") != "" {
			return "tar.gz"
		}
		return ""
	}
	switch strings.ToLower(fileExtension(base)) {
	case ".zip":
		return "zip"
	case ".tgz":
		return "tar.gz"
	case ".tar":
		return "tar"
	default:
		return ""
	}
}

// ArchiveMime 返回压缩包格式对应的 MIME 类型。
func ArchiveMime(format string) string {
	switch format {
	case "zip":
		return "application/zip"
	case "tar.gz":
		return "application/gzip"
	case "tar":
		return "application/x-tar"
	default:
		return "application/octet-stream"
	}
}

// IsZipMagic 判断文件头是否为 ZIP 魔数（PK\x03\x04、空包 PK\x05\x06 或分卷 PK\x07\x08）。
func IsZipMagic(head []byte) bool {
	if len(head) < 4 || head[0] != 'P' || head[1] != 'K' {
		return false
	}
	return (head[2] == 3 && head[3] == 4) || (head[2] == 5 && head[3] == 6) || (head[2] == 7 && head[3] == 8)
}

// IsGzipMagic 判断文件头是否为 Gzip 魔数（0x1f 0x8b）。
func IsGzipMagic(head []byte) bool {
	return len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b
}

// IsTarMagic 判断文件头是否为 POSIX ustar tar 魔数（偏移 257 为 "ustar"）。
func IsTarMagic(head []byte) bool {
	return len(head) >= 262 && string(head[257:262]) == "ustar"
}

// ClassifyArchive 结合扩展名与文件头魔数识别支持的压缩包格式，不匹配时返回空串。
func ClassifyArchive(name string, head []byte) (format, mime string) {
	format = ArchiveFormatByExt(name)
	ok := false
	switch format {
	case "zip":
		ok = IsZipMagic(head)
	case "tar.gz":
		ok = IsGzipMagic(head)
	case "tar":
		ok = IsTarMagic(head)
	}
	if !ok {
		return "", ""
	}
	return format, ArchiveMime(format)
}

func mimeByLowerExt(ext string) string {
	if m := imageMimeByExt[ext]; m != "" {
		return m
	}
	if m := audioMimeByExt[ext]; m != "" {
		return m
	}
	if m := videoMimeByExt[ext]; m != "" {
		return m
	}
	if m := mimeByExt[ext]; m != "" {
		return m
	}
	return "application/octet-stream"
}

// MimeByExt 按扩展名返回常见文件的 MIME 类型；认不出时返回 application/octet-stream。
func MimeByExt(name string) string {
	return mimeByLowerExt(strings.ToLower(fileExtension(name)))
}

// IsPDF 判断文件头是否为 PDF 魔数（%PDF-）。
func IsPDF(head []byte) bool {
	trimmed := bytes.TrimLeft(head, " \t\r\n")
	return bytes.HasPrefix(trimmed, []byte("%PDF-"))
}

// IsSVG 判断文本内容开头是否为独立 SVG 文档（排除 HTML 文档中的内联 <svg>）。
func IsSVG(head []byte) bool {
	if len(head) == 0 || !utf8.Valid(head) || bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	s := strings.TrimSpace(strings.TrimPrefix(string(head), "\uFEFF"))
	lower := strings.ToLower(s)
	for {
		var end string
		switch {
		case strings.HasPrefix(lower, "<!--"):
			end = "-->"
		case strings.HasPrefix(lower, "<?"):
			end = "?>"
		case hasTagPrefix(lower, "<!doctype svg"):
			end = ">"
		default:
			return hasTagPrefix(lower, "<svg")
		}
		_, rest, ok := strings.Cut(lower, end)
		if !ok {
			return false
		}
		lower = strings.TrimSpace(rest)
	}
}

func hasTagPrefix(lower, tag string) bool {
	if !strings.HasPrefix(lower, tag) {
		return false
	}
	if len(lower) == len(tag) {
		return true
	}
	switch lower[len(tag)] {
	case ' ', '\t', '\r', '\n', '>', '/':
		return true
	}
	return false
}

// ImageOrSVGMime 识别光栅图片或 SVG 矢量图的 MIME 类型，用于 sessions.image / images.file。
func ImageOrSVGMime(data []byte) string {
	if m := ImageMime(data); m != "" {
		return m
	}
	if IsSVG(data) {
		return "image/svg+xml"
	}
	return ""
}

func classifyTextExt(ext string) (kind, mime string, ok bool) {
	switch ext {
	case ".svg":
		return ArtifactSVG, "image/svg+xml", true
	case ".html", ".htm":
		return ArtifactHTML, "text/html; charset=utf-8", true
	case ".md", ".markdown":
		return ArtifactMarkdown, "text/markdown; charset=utf-8", true
	case ".csv":
		return ArtifactCSV, "text/csv; charset=utf-8", true
	case ".tsv":
		return ArtifactCSV, "text/tab-separated-values; charset=utf-8", true
	default:
		return "", "", false
	}
}

func classifyTextWithLowerExt(ext string, head []byte) (kind, mime string) {
	if k, m, ok := classifyTextExt(ext); ok {
		return k, m
	}
	if IsSVG(head) {
		return ArtifactSVG, "image/svg+xml"
	}
	return ArtifactText, "text/plain; charset=utf-8"
}

// ClassifyTextFile 在已知内容为可读文本时，按扩展名和开头字节（如内联 SVG）判定预览种类与 MIME。
func ClassifyTextFile(name string, head []byte) (kind, mime string) {
	return classifyTextWithLowerExt(strings.ToLower(fileExtension(name)), head)
}

// classifyKnownExt 认只凭扩展名就能定种类的文件；压缩包要看完整文件名，不在这里。
func classifyKnownExt(ext string) (kind, mime string, ok bool) {
	if k, m, ok := classifyTextExt(ext); ok {
		return k, m, true
	}
	if ext == ".pdf" {
		return ArtifactPDF, "application/pdf", true
	}
	if m := imageMimeByExt[ext]; m != "" {
		return ArtifactImage, m, true
	}
	k, m := mediaKindByLowerExt(ext)
	return k, m, k != ""
}

// ClassifyFile 结合文件名扩展名和开头字节（建议前 4 KiB），统一判定文件的预览种类与 MIME 类型。
// 对话产物页与聊天 file:// 链接探测共用这一套规则。
func ClassifyFile(name string, head []byte) (kind, mime string) {
	ext := strings.ToLower(fileExtension(name))
	if len(head) == 0 {
		if k, m, ok := classifyKnownExt(ext); ok {
			return k, m
		}
	}

	if m := ImageMime(head); m != "" {
		return ArtifactImage, m
	}
	if IsPDF(head) {
		return ArtifactPDF, "application/pdf"
	}
	if format, m := ClassifyArchive(name, head); format != "" {
		return ArtifactArchive, m
	}

	isText := utf8.Valid(head) && bytes.IndexByte(head, 0) < 0
	if !isText {
		if k, m := mediaKindByLowerExt(ext); k != "" {
			return k, m
		}
		return ArtifactBinary, mimeByLowerExt(ext)
	}

	return classifyTextWithLowerExt(ext, head)
}

// knownTextNames 是常见的没有扩展名（或只有点前缀）的文本文件名，小写。
var knownTextNames = map[string]bool{
	"makefile": true, "dockerfile": true, "containerfile": true, "justfile": true, "jenkinsfile": true,
	"gemfile": true, "podfile": true, "procfile": true, "vagrantfile": true, "rakefile": true,
	"readme": true, "license": true, "licence": true, "copying": true, "notice": true, "authors": true,
	"changelog": true, "changes": true, "todo": true, "version": true, "codeowners": true,
	".gitignore": true, ".gitattributes": true, ".gitmodules": true, ".dockerignore": true, ".editorconfig": true,
	".npmrc": true, ".nvmrc": true, ".env": true, ".bashrc": true, ".zshrc": true, ".profile": true,
}

// ClassifyByExt 仅按文件名与扩展名估算预览种类与 MIME（供压缩包目录项预览路由使用）。
func ClassifyByExt(name string) (kind, mime string) {
	ext := strings.ToLower(fileExtension(name))
	if k, m, ok := classifyKnownExt(ext); ok {
		return k, m
	}
	if format := ArchiveFormatByExt(name); format != "" {
		return ArtifactArchive, ArchiveMime(format)
	}
	m := mimeByLowerExt(ext)
	if knownTextExts[ext] || knownTextNames[strings.ToLower(path.Base(name))] {
		if m == "application/octet-stream" {
			m = "text/plain; charset=utf-8"
		}
		return ArtifactText, m
	}
	if m != "application/octet-stream" {
		if strings.HasPrefix(m, "text/") || strings.HasPrefix(m, "application/json") ||
			strings.HasPrefix(m, "application/javascript") || strings.HasPrefix(m, "application/xml") {
			return ArtifactText, m
		}
		return ArtifactBinary, m
	}
	return ArtifactBinary, "application/octet-stream"
}

var htmlTitle = regexp.MustCompile(`(?is)<title(?:[\t\r\n ]+[^>]*)?>(.*?)</title>`)

// ExtractHTMLTitle 从 HTML 开头字节中提取 <title> 文本（折叠空白并解码实体），找不到时返回空串。
func ExtractHTMLTitle(head []byte) string {
	if len(head) == 0 || !utf8.Valid(head) {
		return ""
	}
	match := htmlTitle.FindSubmatch(head)
	if match == nil {
		return ""
	}
	raw := html.UnescapeString(string(match[1]))
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	title := strings.Join(fields, " ")
	return runePrefix(title, 120)
}

// ResolveHTMLAssetPath 把 HTML 预览中请求的相对路径 relPath 解析为同一目录或其子目录下的主机绝对路径。
// 严禁路径穿越（..）、绝对路径、协议 URL 与空字节，确保沙盒预览只能读取 HTML 同目录及其子目录内的静态资源。
func ResolveHTMLAssetPath(htmlFilePath, relPath string) (string, bool) {
	htmlFilePath = strings.TrimSpace(htmlFilePath)
	relPath = strings.TrimSpace(relPath)
	if htmlFilePath == "" || relPath == "" || strings.ContainsRune(relPath, 0) {
		return "", false
	}
	if i := strings.IndexAny(relPath, "?#"); i >= 0 {
		relPath = relPath[:i]
	}
	if relPath == "" {
		return "", false
	}
	if strings.HasPrefix(relPath, "/") || strings.HasPrefix(relPath, "\\") || strings.Contains(relPath, ":") {
		return "", false
	}
	unescaped, err := url.PathUnescape(relPath)
	if err != nil || unescaped == "" || strings.ContainsRune(unescaped, 0) || strings.ContainsRune(unescaped, '\\') {
		return "", false
	}
	if strings.HasPrefix(unescaped, "/") {
		return "", false
	}
	cleaned := path.Clean(unescaped)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	baseDir := path.Dir(strings.ReplaceAll(htmlFilePath, "\\", "/"))
	if baseDir == "" || baseDir == "." {
		return "", false
	}
	return path.Join(baseDir, cleaned), true
}

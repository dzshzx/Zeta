package sessionproto

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"
)

// FileStat 是 files.stat 的结果：描述主机上一个路径的基本信息与识别出的预览种类。
type FileStat struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Dir   bool   `json:"dir,omitempty"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime,omitempty"`
	Kind  string `json:"kind"`
	Mime  string `json:"mime,omitempty"`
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
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".gif":   "image/gif",
	".bmp":   "image/bmp",
	".ico":   "image/x-icon",
	".avif":  "image/avif",
	".heic":  "image/heic",
	".pdf":   "application/pdf",
	".md":    "text/markdown; charset=utf-8",
	".txt":   "text/plain; charset=utf-8",
	".csv":   "text/csv; charset=utf-8",
	".xml":   "application/xml; charset=utf-8",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".eot":   "application/vnd.ms-fontobject",
	".wasm":  "application/wasm",
	".mp3":   "audio/mpeg",
	".wav":   "audio/wav",
	".ogg":   "audio/ogg",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".zip":   "application/zip",
	".xlsx":  "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xls":   "application/vnd.ms-excel",
	".docx":  "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".doc":   "application/msword",
	".pptx":  "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".ppt":   "application/vnd.ms-powerpoint",
}

// MimeByExt 按扩展名返回常见文件的 MIME 类型；认不出时返回 application/octet-stream。
func MimeByExt(name string) string {
	if m := mimeByExt[strings.ToLower(fileExtension(name))]; m != "" {
		return m
	}
	return "application/octet-stream"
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
	if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
		return false
	}
	if hasTagPrefix(lower, "<svg") {
		return true
	}
	if strings.HasPrefix(lower, "<?xml") || strings.HasPrefix(lower, "<!doctype svg") || strings.HasPrefix(lower, "<!--") {
		idx := strings.Index(lower, "<svg")
		return idx >= 0 && hasTagPrefix(lower[idx:], "<svg")
	}
	return false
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

// ClassifyFile 结合文件名扩展名和开头字节（建议前 4 KiB），统一判定文件的预览种类与 MIME 类型。
// 对话产物页与聊天 file:// 链接探测共用这一套规则。
func ClassifyFile(name string, head []byte) (kind, mime string) {
	ext := strings.ToLower(fileExtension(name))
	if len(head) == 0 {
		switch ext {
		case ".svg":
			return ArtifactSVG, "image/svg+xml"
		case ".html", ".htm":
			return ArtifactHTML, "text/html; charset=utf-8"
		case ".pdf":
			return ArtifactPDF, "application/pdf"
		case ".md", ".markdown":
			return ArtifactMarkdown, "text/markdown; charset=utf-8"
		default:
			if m := ImageMimeByExt(name); m != "" {
				return ArtifactImage, m
			}
			return ArtifactText, "text/plain; charset=utf-8"
		}
	}

	if m := ImageMime(head); m != "" {
		return ArtifactImage, m
	}
	if IsPDF(head) {
		return ArtifactPDF, "application/pdf"
	}

	isText := utf8.Valid(head) && bytes.IndexByte(head, 0) < 0
	if !isText {
		return ArtifactBinary, MimeByExt(name)
	}

	switch ext {
	case ".svg":
		return ArtifactSVG, "image/svg+xml"
	case ".html", ".htm":
		return ArtifactHTML, "text/html; charset=utf-8"
	case ".md", ".markdown":
		return ArtifactMarkdown, "text/markdown; charset=utf-8"
	}

	if IsSVG(head) {
		return ArtifactSVG, "image/svg+xml"
	}
	return ArtifactText, "text/plain; charset=utf-8"
}

// ExtractHTMLTitle 从 HTML 开头字节中提取 <title> 文本（折叠空白并解码实体），找不到时返回空串。
func ExtractHTMLTitle(head []byte) string {
	if len(head) == 0 || !utf8.Valid(head) {
		return ""
	}
	s := string(head)
	lower := strings.ToLower(s)
	start := strings.Index(lower, "<title")
	if start < 0 {
		return ""
	}
	gt := strings.IndexByte(lower[start:], '>')
	if gt < 0 {
		return ""
	}
	contentStart := start + gt + 1
	end := strings.Index(lower[contentStart:], "</title>")
	if end < 0 {
		return ""
	}
	raw := html.UnescapeString(s[contentStart : contentStart+end])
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

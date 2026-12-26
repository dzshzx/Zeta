package hostlink

import (
	"net/url"
	"strings"
)

// FileURLPath 把 Markdown 里的 file:// 链接还原成主机上的文件路径，去掉 #L10-L20 这类行号锚点与查询参数，
// 并解码百分号编码（如 %20、UTF-8 中文）。不是 file:// 链接或路径为空时返回 false。
//
// 形如 file:///C:/Users/a.txt 的 Windows 盘符路径会去掉前导 /，返回 C:/Users/a.txt；
// file://localhost/a/b 返回 /a/b；带其他主机名的（如 UNC 路径 file://server/share/a）返回 //server/share/a。
func FileURLPath(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < len("file://") || !strings.EqualFold(trimmed[:len("file://")], "file://") {
		return "", false
	}
	var host, path string
	if u, err := url.Parse(trimmed); err == nil {
		host, path = u.Host, u.Path
	} else {
		// 链接里带了未转义的 % 时退回按字面拆开，尽量还原路径。
		rest := trimmed[len("file://"):]
		if i := strings.IndexAny(rest, "#?"); i >= 0 {
			rest = rest[:i]
		}
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			host, path = rest[:slash], rest[slash:]
		} else {
			return "", false
		}
		if unescaped, err := url.PathUnescape(path); err == nil {
			path = unescaped
		}
	}
	if host != "" && !strings.EqualFold(host, "localhost") {
		if path == "" {
			return "", false
		}
		path = "//" + host + path
	} else if len(path) >= 3 && path[0] == '/' && isASCIILetter(path[1]) && path[2] == ':' && (len(path) == 3 || path[3] == '/') {
		path = path[1:]
	}
	if path == "" {
		return "", false
	}
	return path, true
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// CopyableFileName 从主机文件路径提取适合「复制文件名」的最后一段文件名（保留扩展名）。
// 同时识别 / 与 \；路径为空、以分隔符结尾、为根目录/盘符根/UNC 共享根、末段为 . 或 ..、
// 或不含目录前缀（文件名与原路径相同）时返回空串，由调用方隐藏「复制文件名」菜单项。
func CopyableFileName(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	norm := strings.ReplaceAll(path, "\\", "/")
	if strings.HasSuffix(norm, "/") {
		return ""
	}
	if strings.HasPrefix(norm, "//") && (len(norm) == 2 || norm[2] != '/') {
		parts := 0
		for _, seg := range strings.Split(norm[2:], "/") {
			if seg != "" {
				parts++
			}
		}
		if parts < 3 {
			return ""
		}
	}
	slash := strings.LastIndexByte(norm, '/')
	if slash < 0 {
		return ""
	}
	name := norm[slash+1:]
	if strings.TrimSpace(name) == "" || name == "." || name == ".." {
		return ""
	}
	return name
}

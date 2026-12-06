package sessionproto

import (
	"net/http"
	"strings"
	"time"
	"unicode"
)

// 看大图、聊天里的图要保存、拖出去、交给别的应用时的两条规矩：按内容认图片类型，和起文件名。手机版（ImageExport）同样的规矩。

// imageMimeByExt 是按小写扩展名（含点）识别图片 MIME 类型的共享表。
var imageMimeByExt = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".bmp":  "image/bmp",
	".heic": "image/heic",
	".avif": "image/avif",
}

// ImageMimeByExt 按路径的文件扩展名返回图片 MIME 类型；以点开头的隐藏文件名（如 .png）或非图片扩展名返回空串。
func ImageMimeByExt(path string) string {
	return imageMimeByExt[strings.ToLower(fileExtension(path))]
}

// fileExtension 返回文件名扩展名（含点）；以点开头的隐藏文件名（如 .png、..png）无扩展名。
func fileExtension(p string) string {
	sep := max(strings.LastIndexByte(p, '/'), strings.LastIndexByte(p, '\\'))
	dot := strings.LastIndexByte(p, '.')
	if dot <= sep {
		return ""
	}
	for i := sep + 1; i < dot; i++ {
		if p[i] != '.' {
			return p[dot:]
		}
	}
	return ""
}

// ImageMime 按文件头认图片的类型，认不出时为空（这时不能保存、复制、分享）：PNG、JPEG、GIF、WebP、BMP，
// 以及 HEIF 一族里的 AVIF、HEIC（按 ftyp 盒子的主品牌分）。
func ImageMime(data []byte) string {
	switch kind := http.DetectContentType(data); kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp":
		return kind
	}
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return ""
	}
	switch string(data[8:12]) {
	case "avif", "avis":
		return "image/avif"
	case "heic", "heix", "hevc", "heim", "heis", "mif1", "msf1":
		return "image/heic"
	}
	return ""
}

// imageExtension 是类型 mime（ImageMime 认出的）的文件扩展名，不带点。
func imageExtension(mime string) string {
	if mime == "image/jpeg" {
		return "jpg"
	}
	return strings.TrimPrefix(mime, "image/")
}

// imageNameMax：图片文件名去掉扩展名最多几个字。
const imageNameMax = 80

// ImageFileName 是保存、分享一张图时的文件名。ref 是它在哪：主机上的文件路径，或 http、https 的网址；内嵌的、会话记录里的图为空。
// 文件用它自己的名字，网址用地址里的文件名，扩展名换成按内容认出的类型 mime（文件自带的可能和内容对不上）；
// 名字里文件名不能用的字和空白连着的一段换成一个下划线，去掉首尾的下划线、点、空格，最多 80 个字；
// 取不出名字时是 Zeta_年月日_时分秒（at 的时刻）。
func ImageFileName(ref, mime string, at time.Time) string {
	raw := ref
	if _, rest, ok := strings.Cut(ref, "://"); ok {
		rest, _, _ = strings.Cut(rest, "#")
		rest, _, _ = strings.Cut(rest, "?")
		_, raw, _ = strings.Cut(rest, "/")
	}
	raw = raw[strings.LastIndexByte(raw, '/')+1:]
	if dot := strings.LastIndexByte(raw, '.'); dot >= 0 {
		raw = raw[:dot]
	}
	// 空白先换成一个不能用的字，好和旁边不能用的连成一段一起换
	raw = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return '/'
		}
		return r
	}, raw)
	name := runePrefix(strings.Trim(fileNameUnsafe.ReplaceAllString(raw, "_"), "_. "), imageNameMax)
	if name == "" {
		name = "Zeta_" + at.Format("20060102_150405")
	}
	return name + "." + imageExtension(mime)
}

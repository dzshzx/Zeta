package sessionproto

import (
	"strings"
	"testing"
	"time"
)

// 按文件头认图片类型：API 收的四种和 BMP 交给标准库，另认 AVIF、HEIC；别的（含标准库认得的 ICO）认不出。
func TestImageMime(t *testing.T) {
	for data, want := range map[string]string{
		"\x89PNG\r\n\x1a\n":         "image/png",
		"\xff\xd8\xff\xdb":          "image/jpeg",
		"GIF89a":                    "image/gif",
		"RIFF1234WEBPVP8 ":          "image/webp",
		"BM1234":                    "image/bmp",
		"\x00\x00\x01\x00\x01\x00":  "",
		"\x00\x00\x00\x1cftypavif":  "image/avif",
		"\x00\x00\x00\x1cftypheic":  "image/heic",
		"\x00\x00\x00\x1cftypmif1x": "image/heic",
		"\x00\x00\x00\x1cftypisom":  "",
		"\x00\x00\x00\x1cftyp\x00":  "",
		"RIFF":                      "",
		"不是图":                       "",
	} {
		if got := ImageMime([]byte(data)); got != want {
			t.Errorf("%q：%q，要 %q", data, got, want)
		}
	}
}

func TestImageFileName(t *testing.T) {
	at := time.Date(2026, 11, 22, 15, 4, 5, 0, time.Local)
	stamp := "Zeta_20261122_150405"
	for _, c := range []struct {
		name, ref, mime, want string
	}{
		{"会话记录里的", "", "image/png", stamp + ".png"},
		{"JPEG 用 jpg", "", "image/jpeg", stamp + ".jpg"},
		{"SVG 用 svg", "/tmp/diagram.svg", "image/svg+xml", "diagram.svg"},
		{"主机上的文件", "/home/me/out/截图 1.jpeg", "image/png", "截图_1.png"},
		{"相对家目录", "~/a.b.png", "image/png", "a.b.png"},
		{"没有扩展名", "/tmp/chart", "image/jpeg", "chart.jpg"},
		{"不能用的字", `/tmp/a:b*c?"d<e>f|g.png`, "image/png", "a_b_c_d_e_f_g.png"},
		{"空白和不能用的连着", "/tmp/a :\tb.png", "image/png", "a_b.png"},
		{"只剩点和下划线", "/tmp/__.png", "image/png", stamp + ".png"},
		{"网络图", "https://ex.com/p/cat.jpg?w=200#top", "image/webp", "cat.webp"},
		{"地址里没有文件名", "https://ex.com", "image/png", stamp + ".png"},
		{"地址以斜杠结尾", "https://ex.com/img/", "image/png", stamp + ".png"},
		{"太长", "/tmp/" + strings.Repeat("图", 100) + ".png", "image/heic", strings.Repeat("图", 80) + ".heic"},
		{"HEIF 保留 heif", "/tmp/photo.bin", "image/heif", "photo.heif"},
	} {
		if got := ImageFileName(c.ref, c.mime, at); got != c.want {
			t.Errorf("%s：%q，要 %q", c.name, got, c.want)
		}
	}
}

func TestImageMimeByExt(t *testing.T) {
	cases := map[string]string{
		"/a/photo.png":   "image/png",
		"/a/PHOTO.JPG":   "image/jpeg",
		"/a/pic.jpeg":    "image/jpeg",
		"/a/pic.webp":    "image/webp",
		"/a/anim.gif":    "image/gif",
		"/a/old.bmp":     "image/bmp",
		"/a/ios.heic":    "image/heic",
		"/a/ios.heif":    "image/heif",
		"/a/IOS.HEIF":    "image/heif",
		"/a/modern.avif": "image/avif",
		"/a/chart.svg":   "image/svg+xml",
		"/a/CHART.SVG":   "image/svg+xml",
		"/a/.png":        "",
		"/a/..png":       "",
		"/a.b/c":         "",
		"x.tar.gz":       "",
		`C:\dir\.png`:    "",
		`C:\dir\a.PNG`:   "image/png",
	}
	for path, want := range cases {
		if got := ImageMimeByExt(path); got != want {
			t.Errorf("ImageMimeByExt(%q) = %q，要 %q", path, got, want)
		}
	}
}

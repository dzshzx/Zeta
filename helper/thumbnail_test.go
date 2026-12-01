package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// noisyPNG 是一张 w×h 的 PNG，像素各不相同（压不小），alpha 是每个像素的透明度。
func noisyPNG(t *testing.T, w, h int, alpha uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	seed := uint32(1)
	for y := range h {
		for x := range w {
			seed = seed*1664525 + 1013904223
			img.SetNRGBA(x, y, color.NRGBA{uint8(seed >> 24), uint8(seed >> 16), uint8(seed >> 8), alpha})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decodedSize(t *testing.T, data string) (w, h int, format string) {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height, format
}

// sessions.image 带 max_edge 时给按比例缩小的图：不透明的编成 JPEG，有透明的编成 PNG；不用缩的、没带 max_edge 的给原图。
func TestSessionsImageMaxEdge(t *testing.T) {
	e := testEnv(t)
	path := e.root + "/-w/" + sessionA + ".jsonl"
	opaque := base64.StdEncoding.EncodeToString(noisyPNG(t, 400, 200, 255))
	clear := base64.StdEncoding.EncodeToString(noisyPNG(t, 120, 300, 128))
	writeLines(t, path,
		`{"type":"user","cwd":"/w","message":{"content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+opaque+`"}},`+
			`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+clear+`"}}]}}`)
	c := startSessions(t, e)
	get := func(ref, extra string) obj {
		t.Helper()
		return asObj(c.ok("sessions.image", `"file":`+quote(path)+`,"ref":"`+ref+`"`+extra))
	}
	for _, extra := range []string{"", `,"max_edge":0`, `,"max_edge":400`} {
		if img := get("0.0", extra); img["data"] != opaque || img["media_type"] != "image/png" {
			t.Fatalf("参数 %q 应给原图：%v", extra, img["media_type"])
		}
	}
	img := get("0.0", `,"max_edge":100`)
	if w, h, format := decodedSize(t, img["data"].(string)); img["media_type"] != "image/jpeg" || format != "jpeg" || w != 100 || h != 50 {
		t.Fatalf("不透明的图缩成 %d×%d %s（%v），应为 100×50 的 JPEG", w, h, format, img["media_type"])
	}
	img = get("0.1", `,"max_edge":60`)
	if w, h, format := decodedSize(t, img["data"].(string)); img["media_type"] != "image/png" || format != "png" || w != 24 || h != 60 {
		t.Fatalf("有透明的图缩成 %d×%d %s（%v），应为 24×60 的 PNG", w, h, format, img["media_type"])
	}
}

// 标准库解不了的、缩完反而更大的给 nil：调用方原样用原图。
func TestShrinkImageKeepsOriginal(t *testing.T) {
	webp := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, 64)...)
	if out, _ := shrinkImage(webp, 10); out != nil {
		t.Fatal("WebP 不该缩")
	}
	// 两色调色板的细条纹 PNG 压得很小，编成 JPEG 反而更大
	stripes := image.NewPaletted(image.Rect(0, 0, 1000, 1000), color.Palette{color.Black, color.White})
	for y := range 1000 {
		for x := 0; x < 1000; x += 2 {
			stripes.SetColorIndex(x, y, 1)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, stripes); err != nil {
		t.Fatal(err)
	}
	if out, _ := shrinkImage(buf.Bytes(), 990); out != nil {
		t.Fatalf("缩完 %d 字节，不比原图 %d 字节小，应给原图", len(out), buf.Len())
	}
}

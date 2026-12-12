package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"
)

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

func TestSessionsImageMaxEdge(t *testing.T) {
	e := testEnv(t)
	path := e.Root + "/-w/" + sessionA + ".jsonl"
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

func TestSessionsImageMinEdge(t *testing.T) {
	e := testEnv(t)
	path := e.Root + "/-w/" + sessionA + ".jsonl"
	tall := base64.StdEncoding.EncodeToString(noisyPNG(t, 240, 520, 255))
	wide := base64.StdEncoding.EncodeToString(noisyPNG(t, 640, 300, 255))
	ultraTall := base64.StdEncoding.EncodeToString(noisyPNG(t, 240, 1000, 255))
	small := base64.StdEncoding.EncodeToString(noisyPNG(t, 120, 260, 255))
	writeLines(t, path,
		`{"type":"user","cwd":"/w","message":{"content":[`+
			`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+tall+`"}},`+
			`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+wide+`"}},`+
			`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+ultraTall+`"}},`+
			`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+small+`"}}]}}`)
	c := startSessions(t, e)
	get := func(ref, extra string) obj {
		t.Helper()
		return asObj(c.ok("sessions.image", `"file":`+quote(path)+`,"ref":"`+ref+`"`+extra))
	}

	img := get("0.0", `,"min_edge":150,"max_edge":450`)
	if w, h, _ := decodedSize(t, img["data"].(string)); w != 150 || h != 325 {
		t.Fatalf("长竖图缩成 %d×%d，期望 150×325", w, h)
	}
	img = get("0.1", `,"min_edge":150,"max_edge":450`)
	if w, h, _ := decodedSize(t, img["data"].(string)); w != 320 || h != 150 {
		t.Fatalf("宽横图缩成 %d×%d，期望 320×150", w, h)
	}
	img = get("0.2", `,"min_edge":150,"max_edge":450`)
	if w, h, _ := decodedSize(t, img["data"].(string)); w != 108 || h != 450 {
		t.Fatalf("超长图缩成 %d×%d，期望 108×450", w, h)
	}
	if got := get("0.3", `,"min_edge":150,"max_edge":450`); got["data"] != small {
		t.Fatal("短边低于 min_edge 时不应重编码放大")
	}
}

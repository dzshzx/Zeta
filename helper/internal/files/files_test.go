package files

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestDecodeTextFallsBackFromUTF8ToGB18030(t *testing.T) {
	gbk := []byte{0xd6, 0xd0, 0xce, 0xc4}
	cases := []struct {
		data      []byte
		truncated bool
		want      string
	}{
		{[]byte("中文"), false, "中文"},
		{gbk, false, "中文"},
		{[]byte{0x81, 0x30, 0x81, 0x30, 0x94, 0x39, 0xfc, 0x36}, false, "\u0080😀"},
		{[]byte("中文\xe4\xb8"), true, "中文"},
		{[]byte("中文\xe4"), false, "中文\ufffd"},
		{[]byte{0xaa, 0xa1, 0xa3, 0xa0}, false, "\ufffd\u3000"},
		{[]byte("ab\x80c"), false, "ab\ufffdc"},
		{append([]byte("x"), 0x81, 0x7f), false, "x\ufffd\x7f"},
		{[]byte{0x84, 0x31, 0xa5, 0x30}, false, "\ufffd1\ufffd0"},
		{[]byte{0xd6, 0xd0, 0xce}, true, ""},
	}
	for _, c := range cases {
		if got := decodeText(c.data, c.truncated); got != c.want {
			t.Errorf("decodeText(% x, %v) = %q, want %q", c.data, c.truncated, got, c.want)
		}
	}
}

func TestShrinkImageKeepsOriginal(t *testing.T) {
	corruptWebP := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, 64)...)
	if out, _ := ShrinkImage(corruptWebP, 10, 0); out != nil {
		t.Fatal("损坏的 WebP 应退回原图")
	}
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
	if out, _ := ShrinkImage(buf.Bytes(), 990, 0); out != nil {
		t.Fatalf("缩完 %d 字节，不比原图 %d 字节小，应给原图", len(out), buf.Len())
	}
}

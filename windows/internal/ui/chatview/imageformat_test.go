package chatview

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/egoist/mygo/ui"
)

func testBMP24(w, h int) []byte {
	const (
		fileHeaderLen = 14
		infoHeaderLen = 40
	)
	rowStride := (w*3 + 3) &^ 3
	pixBytes := rowStride * h
	buf := make([]byte, fileHeaderLen+infoHeaderLen+pixBytes)
	buf[0], buf[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(buf[2:6], uint32(len(buf)))
	binary.LittleEndian.PutUint32(buf[10:14], fileHeaderLen+infoHeaderLen)
	binary.LittleEndian.PutUint32(buf[14:18], infoHeaderLen)
	binary.LittleEndian.PutUint32(buf[18:22], uint32(w))
	binary.LittleEndian.PutUint32(buf[22:26], uint32(h))
	binary.LittleEndian.PutUint16(buf[26:28], 1)
	binary.LittleEndian.PutUint16(buf[28:30], 24)
	binary.LittleEndian.PutUint32(buf[34:38], uint32(pixBytes))
	pix := buf[fileHeaderLen+infoHeaderLen:]
	for y := range h {
		row := pix[(h-1-y)*rowStride:]
		for x := range w {
			c := color.RGBA{R: 0x25, G: 0x63, B: 0xeb, A: 0xff}
			if x < w/2 {
				c = color.RGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 0xff}
			}
			row[x*3+0] = c.B
			row[x*3+1] = c.G
			row[x*3+2] = c.R
		}
	}
	return buf
}

func testBMP32(w, h int, withAlpha bool) []byte {
	const (
		fileHeaderLen = 14
		infoHeaderLen = 40
		v4HeaderLen   = 108
	)
	headerLen := infoHeaderLen
	if withAlpha {
		headerLen = v4HeaderLen
	}
	pixBytes := w * h * 4
	buf := make([]byte, fileHeaderLen+headerLen+pixBytes)
	buf[0], buf[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(buf[2:6], uint32(len(buf)))
	binary.LittleEndian.PutUint32(buf[10:14], uint32(fileHeaderLen+headerLen))
	binary.LittleEndian.PutUint32(buf[14:18], uint32(headerLen))
	binary.LittleEndian.PutUint32(buf[18:22], uint32(w))
	binary.LittleEndian.PutUint32(buf[22:26], uint32(h))
	binary.LittleEndian.PutUint16(buf[26:28], 1)
	binary.LittleEndian.PutUint16(buf[28:30], 32)
	binary.LittleEndian.PutUint32(buf[34:38], uint32(pixBytes))
	if withAlpha {
		binary.LittleEndian.PutUint32(buf[30:34], 3)
		binary.LittleEndian.PutUint32(buf[54:58], 0x00ff0000)
		binary.LittleEndian.PutUint32(buf[58:62], 0x0000ff00)
		binary.LittleEndian.PutUint32(buf[62:66], 0x000000ff)
		binary.LittleEndian.PutUint32(buf[66:70], 0xff000000)
	}
	pix := buf[fileHeaderLen+headerLen:]
	for y := range h {
		row := pix[(h-1-y)*w*4:]
		for x := range w {
			alpha := uint8(0xff)
			if withAlpha && x >= w/2 {
				alpha = 0x80
			}
			row[x*4+0] = 0xeb
			row[x*4+1] = 0x63
			row[x*4+2] = 0x25
			row[x*4+3] = alpha
		}
	}
	return buf
}

func loadWebPFixture(t *testing.T, name, wantTag string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 16 || string(raw[12:16]) != wantTag {
		t.Fatalf("测试样本 %s 块头不符，期望 %q", name, wantTag)
	}
	return raw
}

func TestDecodeBitmapWebPAndBMP(t *testing.T) {
	cases := []struct {
		name     string
		data     []byte
		wantMIME string
		wantW    int
		wantH    int
	}{
		{"webp_lossy", loadWebPFixture(t, "lossy.webp", "VP8 "), "image/webp", 120, 80},
		{"webp_lossless", loadWebPFixture(t, "lossless.webp", "VP8L"), "image/webp", 120, 80},
		{"bmp_24bpp", testBMP24(120, 80), "image/bmp", 120, 80},
		{"bmp_32bpp_opaque", testBMP32(120, 80, false), "image/bmp", 120, 80},
		{"bmp_32bpp_alpha", testBMP32(120, 80, true), "image/bmp", 120, 80},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bmp, err := ui.DecodeBitmap(tc.data)
			if err != nil {
				t.Fatalf("ui.DecodeBitmap 失败：%v", err)
			}
			w, h := bmp.Size()
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("解码尺寸 = %dx%d，期望 %dx%d", w, h, tc.wantW, tc.wantH)
			}
			if got := sessionproto.ImageMime(tc.data); got != tc.wantMIME {
				t.Fatalf("ImageMime = %q，期望 %q", got, tc.wantMIME)
			}
		})
	}
}

func TestChatRendersAndExportsWebPAndBMP(t *testing.T) {
	cases := []struct {
		name    string
		data    []byte
		wantExt string
	}{
		{"webp_lossy", loadWebPFixture(t, "lossy.webp", "VP8 "), ".webp"},
		{"webp_lossless", loadWebPFixture(t, "lossless.webp", "VP8L"), ".webp"},
		{"bmp_24bpp", testBMP24(120, 80), ".bmp"},
		{"bmp_32bpp", testBMP32(120, 80, true), ".bmp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := newFakeFiles(t)
			ch := New()
			ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return tc.data, nil }
			ch.SetItems(userImages(t, 1))
			tt, w := viewerTesterWith(t, ch, false, files, true)
			settleImages(ch, tt)
			tt.Advance(time.Second)

			rect := firstImage(t, tt)
			if rect.W <= 0 || rect.H <= 0 {
				t.Fatalf("聊天缩略图尺寸无效：%v", rect)
			}

			openFirst(t, tt, w)
			tt.Key(ui.Cmd, ui.KeyS)
			waitText(t, tt, "已保存到 ")
			saved := files.saves()
			if len(saved) != 1 {
				t.Fatalf("期望保存 1 次，实际 %d 次", len(saved))
			}
			if filepath.Ext(saved[0].name) != tc.wantExt {
				t.Fatalf("保存扩展名 = %q (%q)，期望 %q", filepath.Ext(saved[0].name), saved[0].name, tc.wantExt)
			}
			if !bytes.Equal(saved[0].data, tc.data) {
				t.Fatalf("保存的字节与原图不一致")
			}
		})
	}
}

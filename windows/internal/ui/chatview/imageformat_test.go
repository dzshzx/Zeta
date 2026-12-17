package chatview

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/bmp"
)

// testBMP：左右两半不同色的图；translucent 时编成 32 位，否则 24 位。
func testBMP(t *testing.T, translucent bool) []byte {
	t.Helper()
	const w, h = 120, 80
	right := color.NRGBA{R: 0x25, G: 0x63, B: 0xeb, A: 0xff}
	if translucent {
		right.A = 0x80
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(right), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w/2, h), image.NewUniform(color.NRGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 0xff}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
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
		{"bmp_24bpp", testBMP(t, false), "image/bmp", 120, 80},
		{"bmp_32bpp", testBMP(t, true), "image/bmp", 120, 80},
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
		{"bmp_24bpp", testBMP(t, false), ".bmp"},
		{"bmp_32bpp", testBMP(t, true), ".bmp"},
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

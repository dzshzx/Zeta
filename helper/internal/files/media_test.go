package files

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/image/bmp"
)

func encodeBMP(t *testing.T, w, h int, pixel func(x, y int) color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, pixel(x, y))
		}
	}
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withAlphaHeader 把 32 位 BMP 的 40 字节信息头换成 BITMAPV4HEADER（带 BGRA 掩码），解码时才保留透明度；bmp.Encode 写不出这种头。
func withAlphaHeader(raw []byte) []byte {
	const oldHeader, extra = 14 + 40, 108 - 40
	out := slices.Concat(raw[:oldHeader], make([]byte, extra), raw[oldHeader:])
	for at, v := range map[int]uint32{
		2: uint32(len(out)), 10: oldHeader + extra, 14: 108, 30: 3,
		54: 0x00ff0000, 58: 0x0000ff00, 62: 0x000000ff, 66: 0xff000000,
	} {
		binary.LittleEndian.PutUint32(out[at:], v)
	}
	return out
}

func TestDecodeAndShrinkWebP(t *testing.T) {
	cases := []struct {
		name      string
		file      string
		chunkTag  string
		wantMedia string
	}{
		{"lossy", "lossy.webp", "VP8 ", "image/jpeg"},
		{"lossless", "lossless.webp", "VP8L", "image/jpeg"},
		{"lossless_alpha", "lossless_alpha.webp", "VP8L", "image/png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			if gotTag := string(raw[12:16]); gotTag != tc.chunkTag {
				t.Fatalf("测试样本 %s 块头 = %q，期望 %q", tc.file, gotTag, tc.chunkTag)
			}
			cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("DecodeConfig 失败：%v", err)
			}
			if format != "webp" || cfg.Width != 160 || cfg.Height != 120 {
				t.Fatalf("DecodeConfig = (%s %dx%d)，期望 webp 160x120", format, cfg.Width, cfg.Height)
			}
			img, format, err := image.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("Decode 失败：%v", err)
			}
			if format != "webp" || img.Bounds().Dx() != 160 || img.Bounds().Dy() != 120 {
				t.Fatalf("Decode = (%s %v)", format, img.Bounds())
			}

			shrunk, mediaType := ShrinkImage(raw, 40, 0)
			if shrunk == nil {
				t.Fatalf("ShrinkImage 返回 nil（原图 %d 字节）", len(raw))
			}
			if mediaType != tc.wantMedia {
				t.Fatalf("mediaType = %q，期望 %q", mediaType, tc.wantMedia)
			}
			if len(shrunk) >= len(raw) {
				t.Fatalf("缩图 %d 字节不小于原图 %d 字节", len(shrunk), len(raw))
			}
			outCfg, _, err := image.DecodeConfig(bytes.NewReader(shrunk))
			if err != nil || outCfg.Width != 40 || outCfg.Height != 30 {
				t.Fatalf("缩图尺寸 = %dx%d（err=%v），期望 40x30", outCfg.Width, outCfg.Height, err)
			}

			rec := Thumbnail(RecordImage{
				MediaType: "image/webp",
				Data:      base64.StdEncoding.EncodeToString(raw),
			}, 40, 0)
			if rec.MediaType != tc.wantMedia {
				t.Fatalf("Thumbnail MediaType = %v，期望 %q", rec.MediaType, tc.wantMedia)
			}
		})
	}
}

func TestDecodeAndShrinkBMP(t *testing.T) {
	bmp24 := encodeBMP(t, 160, 120, func(x, y int) color.NRGBA {
		return color.NRGBA{R: uint8(x), G: uint8(y * 2), B: 0x90, A: 0xff}
	})
	bmp32Opaque := encodeBMP(t, 160, 120, func(x, y int) color.NRGBA {
		return color.NRGBA{R: uint8(x), G: uint8(y * 2), B: 0x60, A: 0x00}
	})
	bmp32Alpha := withAlphaHeader(encodeBMP(t, 160, 120, func(x, y int) color.NRGBA {
		alpha := uint8(0xff)
		if x < 80 && y < 60 {
			alpha = 0x80
		}
		return color.NRGBA{R: uint8(x), G: uint8(y * 2), B: 0xc0, A: alpha}
	}))

	cases := []struct {
		name      string
		raw       []byte
		wantMedia string
		checkPix  func(t *testing.T, img image.Image)
	}{
		{
			name:      "24bpp",
			raw:       bmp24,
			wantMedia: "image/jpeg",
			checkPix: func(t *testing.T, img image.Image) {
				r, g, b, a := img.At(10, 20).RGBA()
				if r>>8 != 10 || g>>8 != 40 || b>>8 != 0x90 || a>>8 != 0xff {
					t.Errorf("24bpp 像素(10,20) = (%d,%d,%d,%d)", r>>8, g>>8, b>>8, a>>8)
				}
			},
		},
		{
			name:      "32bpp_opaque",
			raw:       bmp32Opaque,
			wantMedia: "image/jpeg",
			checkPix: func(t *testing.T, img image.Image) {
				r, g, b, a := img.At(10, 20).RGBA()
				if r>>8 != 10 || g>>8 != 40 || b>>8 != 0x60 || a>>8 != 0xff {
					t.Errorf("32bpp opaque 像素(10,20) = (%d,%d,%d,%d)", r>>8, g>>8, b>>8, a>>8)
				}
			},
		},
		{
			name:      "32bpp_alpha",
			raw:       bmp32Alpha,
			wantMedia: "image/png",
			checkPix: func(t *testing.T, img image.Image) {
				_, _, _, a := img.At(10, 20).RGBA()
				if a>>8 != 0x80 {
					t.Errorf("32bpp alpha 像素(10,20) alpha = %d，期望 128", a>>8)
				}
			},
		},
	}

	dir := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, format, err := image.DecodeConfig(bytes.NewReader(tc.raw))
			if err != nil {
				t.Fatalf("DecodeConfig 失败：%v", err)
			}
			if format != "bmp" || cfg.Width != 160 || cfg.Height != 120 {
				t.Fatalf("DecodeConfig = (%s %dx%d)，期望 bmp 160x120", format, cfg.Width, cfg.Height)
			}
			img, format, err := image.Decode(bytes.NewReader(tc.raw))
			if err != nil {
				t.Fatalf("Decode 失败：%v", err)
			}
			if format != "bmp" || img.Bounds().Dx() != 160 || img.Bounds().Dy() != 120 {
				t.Fatalf("Decode = (%s %v)", format, img.Bounds())
			}
			tc.checkPix(t, img)

			shrunk, mediaType := ShrinkImage(tc.raw, 40, 0)
			if shrunk == nil {
				t.Fatalf("ShrinkImage 返回 nil")
			}
			if mediaType != tc.wantMedia {
				t.Fatalf("mediaType = %q，期望 %q", mediaType, tc.wantMedia)
			}
			if len(shrunk) >= len(tc.raw) {
				t.Fatalf("缩图 %d 字节不小于原图 %d 字节", len(shrunk), len(tc.raw))
			}
			outCfg, _, err := image.DecodeConfig(bytes.NewReader(shrunk))
			if err != nil || outCfg.Width != 40 || outCfg.Height != 30 {
				t.Fatalf("缩图尺寸 = %dx%d（err=%v），期望 40x30", outCfg.Width, outCfg.Height, err)
			}

			path := filepath.Join(dir, tc.name+".bmp")
			if err := os.WriteFile(path, tc.raw, 0o644); err != nil {
				t.Fatal(err)
			}
			rec, err := FileImage(nil, path)
			if err != nil {
				t.Fatalf("FileImage 失败：%v", err)
			}
			if rec.MediaType != "image/bmp" {
				t.Fatalf("FileImage MediaType = %v，期望 image/bmp", rec.MediaType)
			}
			thumb := Thumbnail(rec, 40, 0)
			if thumb.MediaType != tc.wantMedia {
				t.Fatalf("Thumbnail MediaType = %v，期望 %q", thumb.MediaType, tc.wantMedia)
			}
		})
	}
}

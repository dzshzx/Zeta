package files

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func encodeBMP24(w, h int, pixel func(x, y int) color.RGBA) []byte {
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
			c := pixel(x, y)
			row[x*3+0] = c.B
			row[x*3+1] = c.G
			row[x*3+2] = c.R
		}
	}
	return buf
}

func encodeBMP32(w, h int, withAlpha bool, pixel func(x, y int) color.NRGBA) []byte {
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
		// BITMAPV4HEADER + BI_BITFIELDS 默认 BGRA 掩码，使 x/image/bmp 保留 alpha 通道。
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
			c := pixel(x, y)
			row[x*4+0] = c.B
			row[x*4+1] = c.G
			row[x*4+2] = c.R
			row[x*4+3] = c.A
		}
	}
	return buf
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
	bmp24 := encodeBMP24(160, 120, func(x, y int) color.RGBA {
		return color.RGBA{R: uint8(x), G: uint8(y * 2), B: 0x90, A: 0xff}
	})
	bmp32Opaque := encodeBMP32(160, 120, false, func(x, y int) color.NRGBA {
		return color.NRGBA{R: uint8(x), G: uint8(y * 2), B: 0x60, A: 0x00}
	})
	bmp32Alpha := encodeBMP32(160, 120, true, func(x, y int) color.NRGBA {
		alpha := uint8(0xff)
		if x < 80 && y < 60 {
			alpha = 0x80
		}
		return color.NRGBA{R: uint8(x), G: uint8(y * 2), B: 0xc0, A: alpha}
	})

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

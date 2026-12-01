package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	_ "image/gif" // 让 image.Decode 认得 GIF（缩略图只取第一帧）
	"image/jpeg"
	"image/png"
)

// thumbnailQuality 是缩略图编成 JPEG 时的质量。
const thumbnailQuality = 85

// maxThumbnailPixels：原图超过这么多像素时不缩，原样给（解开要占 4 字节一个像素的内存）。
const maxThumbnailPixels = 64 << 20

// thumbnail 把取回的图 img 缩到最长边不超过 maxEdge 像素（sessions.image 的 max_edge）。maxEdge 不大于 0 时原样给。
func thumbnail(img recordImage, maxEdge int) recordImage {
	data, _ := img.Data.(string)
	if maxEdge <= 0 || data == "" {
		return img
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return img
	}
	small, mediaType := shrinkImage(raw, maxEdge)
	if small == nil {
		return img
	}
	return recordImage{MediaType: mediaType, Data: base64.StdEncoding.EncodeToString(small)}
}

// shrinkImage 把 raw 按比例缩到最长边不超过 maxEdge 像素，重新编码：没有透明的编成 JPEG，有透明的编成 PNG。
// 不用缩的（最长边已经不超过 maxEdge）、标准库解不了的（WebP、BMP、HEIC、AVIF）、太大的、缩完反而更大的给 nil，调用方原样用 raw。
func shrinkImage(raw []byte, maxEdge int) ([]byte, string) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || max(cfg.Width, cfg.Height) <= maxEdge || cfg.Width*cfg.Height > maxThumbnailPixels {
		return nil, ""
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ""
	}
	small := boxShrink(src, maxEdge)
	var out bytes.Buffer
	mediaType := "image/jpeg"
	if small.Opaque() {
		err = jpeg.Encode(&out, small, &jpeg.Options{Quality: thumbnailQuality})
	} else {
		mediaType = "image/png"
		err = png.Encode(&out, small)
	}
	if err != nil || out.Len() >= len(raw) {
		return nil, ""
	}
	return out.Bytes(), mediaType
}

// boxShrink 把 src 按比例缩到最长边为 maxEdge：每个新像素取它盖住的那一块原像素的平均（按预乘透明度算，边上不发灰）。
func boxShrink(src image.Image, maxEdge int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := maxEdge, max(1, sh*maxEdge/sw)
	if sh > sw {
		dw, dh = max(1, sw*maxEdge/sh), maxEdge
	}
	rgba, ok := src.(*image.RGBA)
	if !ok || b.Min != (image.Point{}) {
		rgba = image.NewRGBA(image.Rect(0, 0, sw, sh))
		draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for dy := range dh {
		y0, y1 := dy*sh/dh, max((dy+1)*sh/dh, dy*sh/dh+1)
		for dx := range dw {
			x0, x1 := dx*sw/dw, max((dx+1)*sw/dw, dx*sw/dw+1)
			var sum [4]uint64
			for y := y0; y < y1; y++ {
				row := rgba.Pix[y*rgba.Stride+x0*4 : y*rgba.Stride+x1*4]
				for i := 0; i < len(row); i += 4 {
					sum[0] += uint64(row[i])
					sum[1] += uint64(row[i+1])
					sum[2] += uint64(row[i+2])
					sum[3] += uint64(row[i+3])
				}
			}
			n := uint64((x1 - x0) * (y1 - y0))
			p := dst.Pix[dy*dst.Stride+dx*4:]
			for c := range 4 {
				p[c] = uint8((sum[c] + n/2) / n)
			}
		}
	}
	return dst
}

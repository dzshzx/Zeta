package files

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	_ "image/gif" // 让 image.Decode 认得 GIF（缩略图只取第一帧）
	"image/jpeg"
	"image/png"
	"math"
	"os"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	MaxImageBytes      = 30 * 1024 * 1024
	thumbnailQuality   = 85
	maxThumbnailPixels = 64 << 20
)

// RecordImage 是取回的一张图片（会话记录里的或主机上的文件），Data 是 base64。
type RecordImage struct {
	MediaType any `json:"media_type"`
	Data      any `json:"data"`
}

// FileImage 读 Linux 环境里的一个图片文件（按扩展名认类型，最大 30 MB；~ 经 expandUser 展开）。
func FileImage(expandUser func(string) string, path string) (RecordImage, error) {
	if expandUser != nil {
		path = expandUser(path)
	}
	kind := sessionproto.ImageMimeByExt(path)
	fi, err := os.Stat(path)
	if kind == "" || err != nil || !fi.Mode().IsRegular() || fi.Size() > MaxImageBytes {
		return RecordImage{}, errors.New("not a readable image")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RecordImage{}, err
	}
	return RecordImage{MediaType: kind, Data: base64.StdEncoding.EncodeToString(data)}, nil
}

// CmdFileImage 输出一行 zeta_image。
func CmdFileImage(expandUser func(string) string, o *fsutil.Emitter, path string) error {
	img, err := FileImage(expandUser, path)
	if err != nil {
		return err
	}
	o.Out(fsutil.Obj{"type": "zeta_image", "media_type": img.MediaType, "data": img.Data})
	return nil
}

// Thumbnail 把取回的图 img 缩到最长边不超过 maxEdge 像素（sessions.image 的 max_edge）。maxEdge 不大于 0 时原样给。
func Thumbnail(img RecordImage, maxEdge int) RecordImage {
	return ThumbnailSized(img, maxEdge, 0)
}

// ThumbnailSized 把取回的图 img 按短边不低于 minEdge、最长边不超过 maxEdge 像素等比缩小（不放大）；两者都不大于 0 时原样给。
func ThumbnailSized(img RecordImage, maxEdge, minEdge int) RecordImage {
	data, _ := img.Data.(string)
	if (maxEdge <= 0 && minEdge <= 0) || data == "" {
		return img
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return img
	}
	small, mediaType := ShrinkImageSized(raw, maxEdge, minEdge)
	if small == nil {
		return img
	}
	return RecordImage{MediaType: mediaType, Data: base64.StdEncoding.EncodeToString(small)}
}

// ShrinkImage 把 raw 按比例缩到最长边不超过 maxEdge 像素，重新编码：没有透明的编成 JPEG，有透明的编成 PNG。
func ShrinkImage(raw []byte, maxEdge int) ([]byte, string) {
	return ShrinkImageSized(raw, maxEdge, 0)
}

// ShrinkImageSized 按短边下限 minEdge 与长边上限 maxEdge 等比缩小图片 raw；不放大，变大则退回 nil。
func ShrinkImageSized(raw []byte, maxEdge, minEdge int) ([]byte, string) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width*cfg.Height > maxThumbnailPixels {
		return nil, ""
	}
	dw, dh := thumbnailSize(cfg.Width, cfg.Height, maxEdge, minEdge)
	if dw >= cfg.Width && dh >= cfg.Height {
		return nil, ""
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ""
	}
	small := boxShrink(src, dw, dh)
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

func thumbnailSize(w, h, maxEdge, minEdge int) (int, int) {
	if w <= 0 || h <= 0 || (maxEdge <= 0 && minEdge <= 0) {
		return w, h
	}
	scale := 1.0
	if minEdge > 0 {
		if s := min(w, h); s > minEdge {
			scale = float64(minEdge) / float64(s)
		}
		if maxEdge > 0 {
			if l := max(w, h); l > maxEdge {
				scale = min(scale, float64(maxEdge)/float64(l))
			}
		}
	} else if maxEdge > 0 {
		if l := max(w, h); l > maxEdge {
			scale = float64(maxEdge) / float64(l)
		}
	}
	if scale >= 1.0 {
		return w, h
	}
	return max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale)))
}

func boxShrink(src image.Image, dw, dh int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if dw <= 0 || dh <= 0 {
		dw, dh = sw, sh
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

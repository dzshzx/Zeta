package fastgui

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"math"
)

const (
	cropYMinFrac = 0.07
	cropYMaxFrac = 0.93
	cropXMinFrac = 0.04
	cropXMaxFrac = 0.96

	maxImageDimension = 16384
	maxImagePixels    = 32_000_000
)

func safeCropBounds(b image.Rectangle) (x0, y0, x1, y1 int) {
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 {
		return b.Min.X, b.Min.Y, b.Min.X, b.Min.Y
	}
	x0 = b.Min.X + int(float64(w)*cropXMinFrac)
	x1 = b.Min.X + int(float64(w)*cropXMaxFrac)
	y0 = b.Min.Y + int(float64(h)*cropYMinFrac)
	y1 = b.Min.Y + int(float64(h)*cropYMaxFrac)
	if x1 <= x0 {
		x0, x1 = b.Min.X, b.Max.X
	}
	if y1 <= y0 {
		y0, y1 = b.Min.Y, b.Max.Y
	}
	return x0, y0, x1, y1
}

func pixLuma(pix []uint8, off int) uint8 {
	r := uint32(pix[off])
	g := uint32(pix[off+1])
	b := uint32(pix[off+2])
	return uint8((r*77 + g*150 + b*29) >> 8)
}

func sampleLumaAt(img image.Image, x, y int) uint8 {
	switch v := img.(type) {
	case *image.YCbCr:
		return v.Y[v.YOffset(x, y)]
	case *image.Gray:
		return v.GrayAt(x, y).Y
	case *image.RGBA:
		return pixLuma(v.Pix, v.PixOffset(x, y))
	case *image.NRGBA:
		off := v.PixOffset(x, y)
		a := uint32(v.Pix[off+3])
		r := (uint32(v.Pix[off])*a + 127) / 255
		g := (uint32(v.Pix[off+1])*a + 127) / 255
		b := (uint32(v.Pix[off+2])*a + 127) / 255
		return uint8((r*77 + g*150 + b*29) >> 8)
	default:
		r16, g16, b16, _ := img.At(x, y).RGBA()
		yVal, _, _ := color.RGBToYCbCr(uint8(r16>>8), uint8(g16>>8), uint8(b16>>8))
		return yVal
	}
}

func decodeSafeCrop(raw []byte) (image.Image, image.Rectangle, error) {
	if len(raw) == 0 {
		return nil, image.Rectangle{}, errors.New("fastgui: empty image data")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxImageDimension || cfg.Height > maxImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, image.Rectangle{}, fmt.Errorf("fastgui: image dimensions %dx%d exceed safety limits", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	x0, y0, x1, y1 := safeCropBounds(img.Bounds())
	return img, image.Rect(x0, y0, x1, y1), nil
}

func isBlankImage(img image.Image, crop image.Rectangle) bool {
	w := crop.Dx()
	h := crop.Dy()
	if w <= 0 || h <= 0 {
		return true
	}

	const gridN = 32
	var sum, sumSq float64
	var minV uint8 = 255
	var maxV uint8
	n := 0
	for r := 0; r < gridN; r++ {
		y := crop.Min.Y + (r*h)/gridN
		if y >= crop.Max.Y {
			y = crop.Max.Y - 1
		}
		for c := 0; c < gridN; c++ {
			x := crop.Min.X + (c*w)/gridN
			if x >= crop.Max.X {
				x = crop.Max.X - 1
			}
			v := sampleLumaAt(img, x, y)
			fv := float64(v)
			sum += fv
			sumSq += fv * fv
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
			n++
		}
	}
	if n == 0 {
		return true
	}
	mean := sum / float64(n)
	variance := sumSq/float64(n) - mean*mean
	if variance < 0 {
		variance = 0
	}
	stddev := math.Sqrt(variance)
	return mean < 12.0 && stddev < 4.0 && (maxV-minV) <= 16
}

func imageContentHash(img image.Image, crop image.Rectangle) (string, error) {
	w := crop.Dx()
	h := crop.Dy()
	if w <= 0 || h <= 0 {
		return "", errors.New("fastgui: degenerate image bounds")
	}

	const cols = 8
	const rows = 16
	var buf [cols * rows]byte
	idx := 0
	for r := 0; r < rows; r++ {
		y := crop.Min.Y + ((r*2+1)*h)/(rows*2)
		if y >= crop.Max.Y {
			y = crop.Max.Y - 1
		}
		for c := 0; c < cols; c++ {
			x := crop.Min.X + ((c*2+1)*w)/(cols*2)
			if x >= crop.Max.X {
				x = crop.Max.X - 1
			}
			buf[idx] = sampleLumaAt(img, x, y) >> 4
			idx++
		}
	}
	sum := sha1.Sum(buf[:])
	return hex.EncodeToString(sum[:8]), nil
}

// inspectImage decodes raw once and returns both blank/black detection and the interior perceptual hash.
func inspectImage(raw []byte) (isBlack bool, hash string, err error) {
	img, crop, err := decodeSafeCrop(raw)
	if err != nil {
		return false, "", err
	}
	isBlack = isBlankImage(img, crop)
	if h, hErr := imageContentHash(img, crop); hErr == nil {
		hash = h
	}
	return isBlack, hash, nil
}

// IsBlankOrBlackImage inspects the interior safe crop box Y in [7%, 93%), X in [4%, 96%)
// of a JPEG or PNG screenshot, excluding top status bars and bottom gesture navigation pills.
func IsBlankOrBlackImage(raw []byte) (bool, error) {
	img, crop, err := decodeSafeCrop(raw)
	if err != nil {
		return false, err
	}
	return isBlankImage(img, crop), nil
}

// ImageContentHash computes a quantized perceptual hash over the interior safe crop box
// Y in [7%, 93%), X in [4%, 96%) so status bar clock/battery and bottom gesture bar jitter
// do not cause false hash mismatches.
func ImageContentHash(raw []byte) (string, error) {
	img, crop, err := decodeSafeCrop(raw)
	if err != nil {
		return "", err
	}
	return imageContentHash(img, crop)
}

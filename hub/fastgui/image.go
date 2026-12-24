package fastgui

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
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

func sampleLumaAt(img image.Image, x, y int) uint8 {
	switch v := img.(type) {
	case *image.YCbCr:
		return v.Y[v.YOffset(x, y)]
	case *image.Gray:
		return v.GrayAt(x, y).Y
	case *image.RGBA:
		off := v.PixOffset(x, y)
		r := uint32(v.Pix[off])
		g := uint32(v.Pix[off+1])
		b := uint32(v.Pix[off+2])
		return uint8((r*77 + g*150 + b*29) >> 8)
	case *image.NRGBA:
		off := v.PixOffset(x, y)
		r := uint32(v.Pix[off])
		g := uint32(v.Pix[off+1])
		b := uint32(v.Pix[off+2])
		return uint8((r*77 + g*150 + b*29) >> 8)
	default:
		r16, g16, b16, _ := img.At(x, y).RGBA()
		yVal, _, _ := color.RGBToYCbCr(uint8(r16>>8), uint8(g16>>8), uint8(b16>>8))
		return yVal
	}
}

// IsBlankOrBlackImage inspects the interior safe crop box Y in [7%, 93%), X in [4%, 96%)
// of a JPEG or PNG screenshot, excluding top status bars and bottom gesture navigation pills.
func IsBlankOrBlackImage(raw []byte) (bool, error) {
	if len(raw) == 0 {
		return false, errors.New("fastgui: empty image data")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return false, err
	}
	x0, y0, x1, y1 := safeCropBounds(img.Bounds())
	w := x1 - x0
	h := y1 - y0
	if w <= 0 || h <= 0 {
		return true, nil
	}

	const gridN = 32
	var sum, sumSq float64
	var minV uint8 = 255
	var maxV uint8
	n := 0
	for r := 0; r < gridN; r++ {
		y := y0 + (r*h)/gridN
		if y >= y1 {
			y = y1 - 1
		}
		for c := 0; c < gridN; c++ {
			x := x0 + (c*w)/gridN
			if x >= x1 {
				x = x1 - 1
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
		return true, nil
	}
	mean := sum / float64(n)
	variance := sumSq/float64(n) - mean*mean
	if variance < 0 {
		variance = 0
	}
	stddev := math.Sqrt(variance)
	return mean < 12.0 && stddev < 4.0 && (maxV-minV) <= 16, nil
}

// ImageContentHash computes a quantized perceptual hash over the interior safe crop box
// Y in [7%, 93%), X in [4%, 96%) so status bar clock/battery and bottom gesture bar jitter
// do not cause false hash mismatches.
func ImageContentHash(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("fastgui: empty image data")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	x0, y0, x1, y1 := safeCropBounds(img.Bounds())
	w := x1 - x0
	h := y1 - y0
	if w <= 0 || h <= 0 {
		return "", errors.New("fastgui: degenerate image bounds")
	}

	const cols = 8
	const rows = 16
	var buf [cols * rows]byte
	idx := 0
	for r := 0; r < rows; r++ {
		y := y0 + ((r*2+1)*h)/(rows*2)
		if y >= y1 {
			y = y1 - 1
		}
		for c := 0; c < cols; c++ {
			x := x0 + ((c*2+1)*w)/(cols*2)
			if x >= x1 {
				x = x1 - 1
			}
			buf[idx] = sampleLumaAt(img, x, y) >> 4
			idx++
		}
	}
	sum := sha1.Sum(buf[:])
	return hex.EncodeToString(sum[:8]), nil
}

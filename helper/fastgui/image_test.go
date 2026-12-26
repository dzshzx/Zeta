package fastgui

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func encodeTestJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func makeRectImage(w, h int, fill color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	return img
}

func TestIsBlankOrBlackImage_IgnoresStatusBarAndBottomGesturePill(t *testing.T) {
	// Black interior with bright top status bar (top 5%) and bright white bottom gesture pill (bottom 4%),
	// reproducing corporate FLAG_SECURE / x86_64 render-black frames.
	img := makeRectImage(485, 1056, color.RGBA{0, 0, 0, 255})
	for y := 0; y < 50; y++ {
		for x := 0; x < 485; x++ {
			img.SetRGBA(x, y, color.RGBA{220, 220, 220, 255})
		}
	}
	for y := 1020; y < 1045; y++ {
		for x := 150; x < 335; x++ {
			img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}

	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"jpeg", encodeTestJPEG(t, img)},
		{"png", encodeTestPNG(t, img)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			blank, err := IsBlankOrBlackImage(tc.raw)
			if err != nil {
				t.Fatalf("IsBlankOrBlackImage(%s) err = %v", tc.name, err)
			}
			if !blank {
				t.Fatalf("expected black interior with bright top/bottom bars to be detected as blank")
			}
		})
	}
}

func TestIsBlankOrBlackImage_RealContentNotBlank(t *testing.T) {
	img := makeRectImage(485, 1056, color.RGBA{20, 20, 24, 255})
	// Draw bright UI card in the center interior.
	for y := 250; y < 600; y++ {
		for x := 60; x < 420; x++ {
			img.SetRGBA(x, y, color.RGBA{240, 242, 245, 255})
		}
	}
	blank, err := IsBlankOrBlackImage(encodeTestJPEG(t, img))
	if err != nil {
		t.Fatalf("IsBlankOrBlackImage err = %v", err)
	}
	if blank {
		t.Fatalf("expected real UI card image not to be flagged as blank")
	}
}

func TestImageContentHash_IgnoresTopBarAndBottomPillChanges(t *testing.T) {
	base := makeRectImage(400, 800, color.RGBA{30, 60, 90, 255})
	for y := 200; y < 500; y++ {
		for x := 80; x < 320; x++ {
			base.SetRGBA(x, y, color.RGBA{200, 180, 160, 255})
		}
	}
	// Variant with completely different top status bar & bottom bar only.
	sameBody := makeRectImage(400, 800, color.RGBA{30, 60, 90, 255})
	for y := 200; y < 500; y++ {
		for x := 80; x < 320; x++ {
			sameBody.SetRGBA(x, y, color.RGBA{200, 180, 160, 255})
		}
	}
	for y := 0; y < 40; y++ {
		for x := 0; x < 400; x++ {
			sameBody.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	for y := 760; y < 800; y++ {
		for x := 0; x < 400; x++ {
			sameBody.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	// Variant with changed interior content.
	diffBody := makeRectImage(400, 800, color.RGBA{30, 60, 90, 255})
	for y := 300; y < 650; y++ {
		for x := 100; x < 350; x++ {
			diffBody.SetRGBA(x, y, color.RGBA{250, 250, 250, 255})
		}
	}

	h1, err := ImageContentHash(encodeTestPNG(t, base))
	if err != nil {
		t.Fatalf("hash base: %v", err)
	}
	h2, err := ImageContentHash(encodeTestPNG(t, sameBody))
	if err != nil {
		t.Fatalf("hash sameBody: %v", err)
	}
	h3, err := ImageContentHash(encodeTestPNG(t, diffBody))
	if err != nil {
		t.Fatalf("hash diffBody: %v", err)
	}
	if h1 == "" || h1 != h2 {
		t.Fatalf("expected identical interior hash across status/nav bar edits: h1=%q h2=%q", h1, h2)
	}
	if h1 == h3 {
		t.Fatalf("expected different interior hash when content changed: h1=%q h3=%q", h1, h3)
	}
}

func TestDecodeSafeCrop_RejectsOversizedDimensions(t *testing.T) {
	// Minimal PNG signature + IHDR with width=20000, height=20000 (image.DecodeConfig reads IHDR only).
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	// IHDR length = 13
	buf.Write([]byte{0, 0, 0, 13, 'I', 'H', 'D', 'R'})
	// Width = 20000 (0x00004E20), Height = 20000 (0x00004E20), bitDepth=8, colorType=2, comp=0, filter=0, interlace=0
	buf.Write([]byte{0, 0, 0x4e, 0x20, 0, 0, 0x4e, 0x20, 8, 2, 0, 0, 0})
	// Dummy CRC
	buf.Write([]byte{0, 0, 0, 0})
	if _, _, err := decodeSafeCrop(buf.Bytes()); err == nil {
		t.Fatalf("expected oversized PNG dimensions to be rejected by DecodeConfig guard")
	}
}

func TestSampleLumaAt_NRGBAPremultipliesAlpha(t *testing.T) {
	nrgba := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	rgba := image.NewRGBA(image.Rect(0, 0, 2, 2))
	// White pixel at ~25% alpha (64/255): premultiplied RGB should be ~64, not 255.
	nrgba.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 64})
	rgba.SetRGBA(0, 0, color.RGBA{R: 64, G: 64, B: 64, A: 64})
	got := sampleLumaAt(nrgba, 0, 0)
	want := sampleLumaAt(rgba, 0, 0)
	if got != want {
		t.Fatalf("NRGBA premultiplied luma = %d, want %d", got, want)
	}
}

func TestIsBlankOrBlackImage_DetectsPureWhiteBlankScreen(t *testing.T) {
	white := makeRectImage(400, 800, color.RGBA{255, 255, 255, 255})
	// 加深色状态栏，确保忽略顶部状态栏后仍识别纯白内容区
	for y := 0; y < 40; y++ {
		for x := 0; x < 400; x++ {
			white.SetRGBA(x, y, color.RGBA{10, 10, 10, 255})
		}
	}
	blank, err := IsBlankOrBlackImage(encodeTestPNG(t, white))
	if err != nil {
		t.Fatalf("IsBlankOrBlackImage(white) err = %v", err)
	}
	if !blank {
		t.Fatalf("expected pure white interior to be detected as blank")
	}

	// 白底上有明显卡片/文字内容时不得误判为空白
	withContent := makeRectImage(400, 800, color.RGBA{255, 255, 255, 255})
	for y := 200; y < 400; y++ {
		for x := 80; x < 320; x++ {
			withContent.SetRGBA(x, y, color.RGBA{40, 40, 40, 255})
		}
	}
	blank2, err := IsBlankOrBlackImage(encodeTestPNG(t, withContent))
	if err != nil || blank2 {
		t.Fatalf("white background with UI card must not be blank: blank=%v err=%v", blank2, err)
	}
}

func TestImageContentHash_BlockMeanResistsSinglePixelNoise(t *testing.T) {
	base := makeRectImage(320, 640, color.RGBA{120, 120, 120, 255})
	noisy := makeRectImage(320, 640, color.RGBA{120, 120, 120, 255})
	// 在 8x16 区块中心点翻转单个像素（若仍是单点采样哈希必然变；区块均值哈希应保持一致）
	x0, y0, x1, y1 := safeCropBounds(base.Bounds())
	w, h := x1-x0, y1-y0
	cx := x0 + (w)/(8*2)
	cy := y0 + (h)/(16*2)
	noisy.SetRGBA(cx, cy, color.RGBA{0, 0, 0, 255})

	h1, err := ImageContentHash(encodeTestPNG(t, base))
	if err != nil {
		t.Fatal(err)
	}
	h2, err := ImageContentHash(encodeTestPNG(t, noisy))
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 {
		t.Fatalf("block-mean hash should tolerate single-pixel jitter at block center: h1=%q h2=%q", h1, h2)
	}
}

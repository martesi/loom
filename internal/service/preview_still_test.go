package service

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestStagedStillPreviewKeepsAlphaAndRoundTripsWebP(t *testing.T) {
	pixels := image.NewNRGBA(image.Rect(0, 0, 128, 64))
	for y := range 64 {
		for x := range 128 {
			pixels.SetNRGBA(x, y, color.NRGBA{R: 232, G: 54, B: 23, A: 128})
		}
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, pixels); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "source.png")
	if err := os.WriteFile(src, pngData.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := decodeStagedStillPreview(t.Context(), src, 64)
	if err != nil || preview == nil || preview.Bounds() != image.Rect(0, 0, 64, 32) {
		t.Fatalf("resized preview = %v, %v", preview, err)
	}
	var previewBytes bytes.Buffer
	if err := encodeStillPreviewWebP(t.Context(), &previewBytes, preview); err != nil {
		t.Fatal(err)
	}
	cached, err := decodePreviewWebP(t.Context(), previewBytes.Bytes())
	if err != nil || cached.Bounds() != preview.Bounds() {
		t.Fatalf("existing cache reader rejected preview: %v, %v", cached, err)
	}
	for _, img := range []image.Image{preview, cached} {
		sample := color.NRGBAModel.Convert(img.At(20, 16)).(color.NRGBA)
		if sample.R < 200 || sample.R < sample.G+100 || sample.A != 128 {
			t.Fatalf("color or alpha lost: %+v", sample)
		}
	}
}

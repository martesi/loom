package media

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/gen2brain/gav1d/avif"
)

func TestOrdinaryAVIFDimensionsWithoutFFprobe(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var data bytes.Buffer
	pixels := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	for y := range 16 {
		for x := range 32 {
			pixels.SetNRGBA(x, y, color.NRGBA{R: 220, G: 35, B: 25, A: 128})
		}
	}
	if err := avif.Encode(&data, pixels, avif.EncodeOptions{Quality: 90, QualityAlpha: 100, Speed: 10, Threads: 1}); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "image.avif")
	if err := os.WriteFile(src, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := SourceDimensionsContext(t.Context(), src)
	if want := (Dimensions{Width: 32, Height: 16}); err != nil || got != want {
		t.Fatalf("header dimensions = %v, %v; want %v", got, err, want)
	}
	decoded := DecodeAVIFStill(data.Bytes())
	if decoded == nil || decoded.Bounds() != pixels.Bounds() {
		t.Fatalf("ordinary AVIF not decoded: %v", decoded)
	}
	sample := color.NRGBAModel.Convert(decoded.At(16, 8)).(color.NRGBA)
	if sample.R < 180 || sample.R < sample.G+100 || sample.A < 120 || sample.A > 136 {
		t.Fatalf("red sample or alpha not preserved: %+v", sample)
	}
	selected := DecodeSelectedAVIFStill(data.Bytes())
	if _, ok := selected.(*image.NRGBA); !ok {
		t.Fatalf("selected translucent AVIF type = %T", selected)
	}
	if got := color.NRGBAModel.Convert(selected.At(16, 8)).(color.NRGBA); got != sample {
		t.Fatalf("selected AVIF alpha changed: %+v, want %+v", got, sample)
	}
	for _, tag := range []string{"moov", "irot", "imir", "clap", "Exif"} {
		dataWithTag := append(bytes.Clone(data.Bytes()), tag...)
		if _, ok := avifStillConfig(dataWithTag); ok || DecodeAVIFStill(dataWithTag) != nil {
			t.Errorf("complex AVIF admitted for %q", tag)
		}
	}
}

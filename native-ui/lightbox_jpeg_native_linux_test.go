package nativeui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"loom/internal/service"
	"os"
	"testing"
)

func TestLinuxTurboJPEGUsesFullOpaquePixelsOrPortableFallback(t *testing.T) {
	decode := lightboxPlatformJPEG()
	if decode == nil {
		if os.Getenv("LOOM_TEST_TURBOJPEG") == "1" {
			t.Fatal("TurboJPEG 3 missing from verified native test environment")
		}
		t.Skip("optional TurboJPEG 3 is unavailable")
	}
	rect := image.Rect(0, 0, 57, 31)
	src := image.NewRGBA(rect)
	draw.Draw(src, rect, image.NewUniform(color.RGBA{R: 215, G: 49, B: 21, A: 255}), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, nil); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	out := decode(t.Context(), data, rect.Dx(), rect.Dy(), 1)
	if out == nil || out.Bounds() != rect {
		t.Fatal("native decoder did not produce the full original dimensions")
	}
	r, g, blue, a := out.At(49, 27).RGBA()
	if r < 53_000 || g < 11_000 || g > 14_000 || blue > 7_000 || a != 65535 {
		t.Fatalf("unexpected opaque original color: %d %d %d %d", r, g, blue, a)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if decode(t.Context(), data, 58, 31, 1) != nil ||
		decode(t.Context(), data, 57, 31, 6) != nil ||
		decode(t.Context(), []byte{255, 216}, 57, 31, 1) != nil ||
		decode(ctx, data, 57, 31, 1) != nil {
		t.Fatal("invalid or unsupported requests must stay on the portable path")
	}
}

func TestLinuxTurboJPEGCropPreservesOddPanPhaseAndRightEdge(t *testing.T) {
	cropDecode, fullDecode := canvasPlatformJPEG(), lightboxPlatformJPEG()
	if cropDecode == nil || fullDecode == nil {
		if os.Getenv("LOOM_TEST_TURBOJPEG") == "1" {
			t.Fatal("TurboJPEG crop API unavailable in verified native test environment")
		}
		t.Skip("optional TurboJPEG with cropping is unavailable")
	}
	size := image.Pt(101, 53)
	src := image.NewRGBA(image.Rectangle{Max: size})
	for y := 0; y < size.Y; y++ {
		for x := 0; x < size.X; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8((x * 44) % 256), G: uint8((y * 49) % 256), B: uint8((x + y) % 256), A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, &jpeg.Options{Quality: 93}); err != nil {
		t.Fatal(err)
	}
	full := fullDecode(t.Context(), b.Bytes(), size.X, size.Y, 1)
	if full == nil {
		t.Fatal("full native decoder failed")
	}
	for _, area := range []image.Rectangle{image.Rect(19, 11, 101, 53), image.Rect(35, 13, 73, 42)} {
		crop := service.CanvasCrop{Rect: area, SourceSize: size, OutputSize: area.Size()}
		actual, err := cropDecode(t.Context(), b.Bytes(), crop, 1)
		if err != nil || actual == nil || actual.Bounds().Size() != area.Size() {
			t.Fatalf("native crop failed for %v: %v", area, err)
		}
		// Centered chroma upsampling can differ at an artificial MCU edge.
		// Compare a right-edge crop for pixels away from the extra left edge,
		// including the true bottom-right image pixel.
		for _, p := range []image.Point{image.Pt(3, 3), image.Pt(area.Dx()/2, area.Dy()/2)} {
			if actual.RGBAAt(p.X, p.Y) != full.At(area.Min.X+p.X, area.Min.Y+p.Y) {
				t.Fatalf("odd pan shifted crop pixel %v within %v: got %v want %v", p, area, actual.RGBAAt(p.X, p.Y), full.At(area.Min.X+p.X, area.Min.Y+p.Y))
			}
		}
	}
}

func TestLinuxTurboJPEGUsesBoundedBandsForLargerThan4KSource(t *testing.T) {
	decode := canvasPlatformJPEGTiles()
	if decode == nil {
		if os.Getenv("LOOM_TEST_TURBOJPEG") == "1" {
			t.Fatal("TurboJPEG crop API unavailable")
		}
		t.Skip("optional TurboJPEG with cropping is unavailable")
	}
	size := image.Pt(6000, 4000)
	source := image.NewGray(image.Rectangle{Max: size})
	for y := 0; y < size.Y; y++ {
		gray := uint8(37)
		if y >= 2048 {
			gray = 219
		}
		for i := y * source.Stride; i < (y+1)*source.Stride; i++ {
			source.Pix[i] = gray
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, source, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	crop := service.CanvasCrop{Rect: source.Bounds(), SourceSize: size, OutputSize: size}
	for row := 0; row < 2; row++ {
		top, bottom := row*2048, min((row+1)*2048, size.Y)
		areas := []image.Rectangle{image.Rect(0, top, 2048, bottom), image.Rect(2048, top, 4096, bottom), image.Rect(4096, top, 6000, bottom)}
		pixels, err := decode(t.Context(), encoded.Bytes(), crop, areas, 1)
		if err != nil || len(pixels) != len(areas) {
			t.Fatalf("6K source row %d did not decode into bounded crops: %v", row, err)
		}
		for index, tile := range pixels {
			if tile == nil || tile.Bounds().Size() != areas[index].Size() || tile.Stride != 4*areas[index].Dx() {
				t.Fatalf("row %d tile %d is not a packed bounded crop", row, index)
			}
			got := tile.RGBAAt(35, 40)
			want := source.GrayAt(areas[index].Min.X+35, areas[index].Min.Y+40).Y
			if absInt(int(got.R)-int(want)) > 2 || got.A != 255 {
				t.Fatalf("row %d tile %d picked another source band: %v / %d", row, index, got, want)
			}
		}
	}
}

package nativeui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	xdraw "golang.org/x/image/draw"

	"loom/internal/service"
	"loom/internal/store"
)

func TestWindowsCanvasWICCropMatchesOrientedFullPixels(t *testing.T) {
	const width, height = 385, 257
	source := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			source.SetRGBA(x, y, color.RGBA{R: byte(37 + (x/16)%8*20), G: byte(55 + (y/16)%9*18), B: 145, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, source, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	decode := canvasPlatformJPEG()
	if decode == nil {
		t.Fatal("built-in Windows JPEG decoder missing")
	}
	for orientation := 1; orientation <= 8; orientation++ {
		full := decodeLightboxJPEGWIC(t.Context(), encoded.Bytes(), width, height, orientation)
		if full == nil {
			t.Fatalf("WIC full original failed at orientation %d", orientation)
		}
		size := full.Bounds().Size()
		// Odd, off-MCU origin with exact right and bottom source edges.
		region := image.Rect(size.X-123, size.Y-83, size.X, size.Y)
		for _, out := range []image.Point{region.Size(), image.Pt(71, 49)} {
			got, err := decode(t.Context(), encoded.Bytes(), service.CanvasCrop{Rect: region, SourceSize: size, OutputSize: out}, orientation)
			if err != nil || got == nil || got.Bounds() != (image.Rectangle{Max: out}) {
				t.Fatalf("orientation %d crop %v: %v / %v", orientation, out, got, err)
			}
			want := image.NewRGBA(image.Rectangle{Max: out})
			if out == region.Size() {
				draw.Draw(want, want.Bounds(), full, region.Min, draw.Src)
			} else {
				xdraw.CatmullRom.Scale(want, want.Bounds(), full, region, draw.Src, nil)
			}
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("orientation %d crop %v does not match the full WIC reference", orientation, out)
			}
		}
	}
}

func TestWindowsCanvasWICCropVerifiedLargeJPEG(t *testing.T) {
	const width, height = 6000, 4000
	data := canvasWICLargeJPEG(t, width, height)
	target := filepath.Join(t.TempDir(), "synthetic.jpg")
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	path := filepath.Join(repo.Path, "linked.jpg")
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("registered %d images: %v", len(rows), err)
	}
	s, err := service.OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	decode := canvasPlatformJPEG()
	if decode == nil {
		t.Fatal("built-in Windows JPEG decoder missing")
	}
	rect := image.Rect(5471, 3499, 6000, 4000)
	crop := service.CanvasCrop{Rect: rect, SourceSize: image.Pt(width, height), OutputSize: rect.Size()}
	req := service.PreviewRequest{ImageID: rows[0].ID, Tier: 2048}
	got, err := s.LookupCanvasCropWithJPEGDecoder(t.Context(), req, crop, decode)
	if err != nil || got.Outcome != service.PreviewReady || got.Image == nil || got.Image.Bounds().Size() != rect.Size() {
		t.Fatalf("verified large linked WIC crop: outcome=%v, err=%v", got.Outcome, err)
	}
	want, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []image.Point{{X: 1, Y: 2}, {X: 439, Y: 391}, rect.Size().Sub(image.Pt(1, 1))} {
		a := color.GrayModel.Convert(got.Image.At(p.X, p.Y)).(color.Gray)
		q := rect.Min.Add(p)
		b := color.GrayModel.Convert(want.At(q.X, q.Y)).(color.Gray)
		if absInt(int(a.Y)-int(b.Y)) > 2 {
			t.Fatalf("visible pixel %v differs from verified portable original (%d vs %d)", q, a.Y, b.Y)
		}
	}
}

func canvasWICLargeJPEG(t testing.TB, width, height int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Pix[y*img.Stride+x] = byte(48 + (x/17+y/29)%12*12)
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, nil); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func BenchmarkWindowsCanvasWICCrop6000x4000(b *testing.B) {
	data := canvasWICLargeJPEG(b, 6000, 4000)
	rect := image.Rect(5471, 3499, 6000, 4000)
	crop := service.CanvasCrop{Rect: rect, SourceSize: image.Pt(6000, 4000), OutputSize: rect.Size()}
	decode := canvasPlatformJPEG()
	if decode == nil {
		b.Fatal("built-in Windows JPEG decoder missing")
	}
	b.Run("WIC-region", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if got, err := decode(b.Context(), data, crop, 1); err != nil || got == nil {
				b.Fatalf("WIC region: %v", err)
			}
		}
	})
	b.Run("Go-full-decode-then-crop", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			decoded, err := jpeg.Decode(bytes.NewReader(data))
			if err != nil {
				b.Fatal(err)
			}
			dst := image.NewRGBA(image.Rectangle{Max: crop.OutputSize})
			draw.Draw(dst, dst.Bounds(), decoded, crop.Rect.Min, draw.Src)
		}
	})
}

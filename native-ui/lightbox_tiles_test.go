package nativeui

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestLightboxPaintsOriginalPixelsAcrossTiles(t *testing.T) {
	original := image.NewRGBA(image.Rect(7, 13, 4207, 77))
	for y := original.Rect.Min.Y; y < original.Rect.Max.Y; y++ {
		for x := original.Rect.Min.X; x < original.Rect.Max.X; x++ {
			original.SetRGBA(x, y, color.RGBA{R: uint8(x&1) * 255, G: uint8(y&1) * 255, B: 100, A: 255})
		}
	}
	tiles := splitLightboxOriginal(original)
	if tiles == nil || len(tiles.tiles) != 3 || tiles.size != original.Rect.Size() {
		t.Fatal("expected full original in three independently uploadable textures")
	}
	for _, tile := range tiles.tiles {
		w, h := tile.bitmap.Size()
		if w > 2048 || h > 2048 {
			t.Fatalf("texture exceeds small-device dimensions: %d×%d", w, h)
		}
	}
	const xOffset, yOffset = 2026, 15 // The first seam crosses this panned 1:1 view.
	tester := ui.NewTester(func() {
		ui.Box().Style(style.Width(40), style.Height(32)).Draw(func(p *ui.Painter, bounds ui.Rect) {
			size := tiles.size
			tiles.paint(p, nil, ui.Rect{X: -xOffset, Y: -yOffset, W: float32(size.X), H: float32(size.Y)}, bounds)
		})
	}, 40, 32)
	tester.Frame()
	frame := tester.Image()
	for x := 1; x < 39; x++ {
		got := frame.RGBAAt(x, 16)
		want := original.RGBAAt(original.Rect.Min.X+x+xOffset, original.Rect.Min.Y+16+yOffset)
		if got != want {
			t.Fatalf("pixel %d across Lightbox tile seam = %v, want original %v", x, got, want)
		}
	}
}

func TestLightboxTiledFractionalFitMatchesMonolithicAtHighDPI(t *testing.T) {
	original := image.NewRGBA(image.Rect(0, 0, 5600, 800))
	for y := range original.Rect.Dy() {
		for x := range original.Rect.Dx() {
			original.SetRGBA(x, y, color.RGBA{R: uint8(x % 251), G: uint8(y % 251), B: 130, A: 255})
		}
	}
	tiles := splitLightboxOriginal(original)
	whole := ui.NewBitmap(original)
	for _, tc := range []struct {
		name      string
		scale     float32
		wantWhole bool
	}{
		{"deep-fit", .15, true},
		{"fractional-tiles", .54, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const dpr float32 = 1.5
			placement := ui.Rect{X: -2046*tc.scale + 32, Y: -360 * tc.scale, W: 5600 * tc.scale, H: 800 * tc.scale}
			if got := tiles.fitsWholeMip(placement, dpr); got != tc.wantWhole {
				t.Fatalf("global mip route = %t, want %t", got, tc.wantWhole)
			}
			render := func(tiled bool) *image.RGBA {
				tester := ui.NewTester(func() {
					ui.Box().Style(style.Width(64), style.Height(32)).Draw(func(p *ui.Painter, bounds ui.Rect) {
						if tiled {
							tiles.paint(p, whole, placement, bounds)
						} else {
							p.Image(whole, placement, ui.Contain)
						}
					})
				}, 64, 32)
				tester.SetScale(dpr)
				tester.Frame()
				return tester.Image()
			}
			got, want := render(true), render(false)
			diff := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
			for x := 2; x < got.Bounds().Dx()-2; x++ {
				g, w := got.RGBAAt(x, 16), want.RGBAAt(x, 16)
				if diff(g.R, w.R) > 1 || diff(g.G, w.G) > 1 || diff(g.B, w.B) > 1 || g.A != w.A {
					t.Fatalf("high-DPI panned pixel %d near tile seam = %v, monolithic %v", x, g, w)
				}
			}
		})
	}
}

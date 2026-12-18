package nativeui

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestAssetsDrawerListThumbnailInset(t *testing.T) {
	const name = "landscape.png"
	asset := service.LibraryRow{ID: 7, FileName: name, FilePath: name, Width: 48, Height: 48}
	pixels := image.NewRGBA(image.Rect(0, 0, 48, 48))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(color.RGBA{R: 196, G: 42, B: 86, A: 255}), image.Point{}, draw.Src)
	bitmap := ui.NewBitmap(pixels)
	var well, row ui.Element
	tester := ui.NewTester(func() {
		row = assetImageCard(asset, func() bool { return true }, func() previewPane { return previewPane{} },
			func() *ui.Bitmap { return bitmap }, func(e ui.Element) { well = e }, ui.Current().Theme(), false, assetGalleryOptions{}, true)
	}, 280, 96)
	tester.Frame()
	label, found := tester.Find(name)
	if !found {
		t.Fatal("missing visible row label")
	}
	w, b := well.Bounds(), row.Bounds()
	inset := float32(7) // 6 px padding and a 1 px border.
	if got := w.X - b.X; got != inset {
		t.Fatalf("thumbnail inset = %g px, want %g px", got, inset)
	}
	if got := label.X - w.X - w.W; got != 8 {
		t.Fatalf("thumbnail-to-label gap = %g px, want 8 px", got)
	}
	if b.X+b.W-(label.X+label.W) < inset {
		t.Fatalf("right edge has no inset: row=%+v, label=%+v", b, label)
	}
}

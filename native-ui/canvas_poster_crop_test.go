package nativeui

import (
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestCanvasPosterCropUsesBackingPixelsAndCoverOrigin(t *testing.T) {
	source, host := image.Pt(4000, 2000), ui.Rect{X: 48, Y: 52, W: 800, H: 600}
	for _, tc := range []struct {
		card   ui.Rect
		scale  float32
		pixels image.Rectangle
		output image.Point
		dst    ui.Rect
	}{
		{ui.Rect{X: -1601, Y: -701, W: 4002, H: 2002}, 1, image.Rect(1600, 700, 2400, 1300), image.Pt(800, 600), ui.Rect{X: 1600, Y: 700, W: 800, H: 600}},
		{ui.Rect{X: -601, Y: -201, W: 2002, H: 1002}, 2, image.Rect(1200, 400, 2800, 1600), image.Pt(1600, 1200), ui.Rect{X: 600, Y: 200, W: 800, H: 600}},
		{ui.Rect{X: -401, Y: -301, W: 2002, H: 2002}, 1, image.Rect(1400, 300, 2200, 900), image.Pt(800, 600), ui.Rect{X: 400, Y: 300, W: 800, H: 600}},
		{ui.Rect{X: -2401, Y: -1001, W: 8002, H: 4002}, 1, image.Rect(1200, 500, 1600, 800), image.Pt(400, 300), ui.Rect{X: 2400, Y: 1000, W: 800, H: 600}},
	} {
		got, ok := canvasPosterCropForView(tc.card, host, source, tc.scale)
		if !ok || got.pixels != tc.pixels || got.output != tc.output || got.destination != tc.dst {
			t.Fatalf("crop at DPR %.1f for %v = %+v (%t); want pixels %v / raster %v / destination %v", tc.scale, tc.card, got, ok, tc.pixels, tc.output, tc.dst)
		}
	}
	if _, ok := canvasPosterCropForView(ui.Rect{X: 810, W: 4002, H: 2002}, host, source, 1); ok {
		t.Fatal("offscreen card requested detail")
	}
	if _, ok := canvasPosterCropForView(ui.Rect{W: 1024, H: 512}, host, source, 1); ok {
		t.Fatal("whole-card tier should satisfy small projection")
	}
}

func TestCanvasPosterCropDoesNotBlendAgainstItsFallback(t *testing.T) {
	coarse := image.NewRGBA(image.Rect(0, 0, 1, 1))
	coarse.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	crop := image.NewRGBA(image.Rect(0, 0, 1, 1))
	crop.SetRGBA(0, 0, color.RGBA{B: 128, A: 128})
	r := ui.Rect{W: 32, H: 32}
	v := ui.NewTester(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Position(s.Relative), s.Background(s.RGBA(0, 255, 0, 1))).Children(func() {
			canvasPosterCard(func() ui.Rect { return r }, ui.NewBitmap(coarse), func(*ui.Painter) canvasPosterPaint {
				return canvasPosterPaint{tiles: []canvasPosterTilePaint{{bitmap: ui.NewBitmap(crop), destination: ui.Rect{W: 30, H: 30}}}}
			})
		})
	}, 32, 32)
	v.Frame()
	got := v.Image().RGBAAt(16, 16)
	if got.R != 0 || got.G < 120 || got.G > 135 || got.B < 120 || got.B > 135 || got.A != 255 {
		t.Fatalf("crop should blend only against its Canvas background; got %v", got)
	}
}

func TestCanvasPosterTilesCoverFiveKBackingPlane(t *testing.T) {
	src := image.Pt(6000, 4000)
	host := ui.Rect{W: 2560, H: 1440}
	crop, ok := canvasPosterCropForView(ui.Rect{X: -201, Y: -201, W: 3002, H: 2002}, host, src, 2)
	if !ok || crop.output != image.Pt(5120, 2880) || crop.pixels != image.Rect(400, 400, 5520, 3280) {
		t.Fatalf("draw should require a 5120×2880 original-pixel crop: %+v, %t", crop, ok)
	}
	tiles := crop.tiles()
	if len(tiles) != 6 || tiles[0] != image.Rect(0, 0, 2048, 2048) ||
		tiles[5] != image.Rect(4096, 2048, 5120, 2880) {
		t.Fatalf("unexpected 5K tiles: %v", tiles)
	}
	var area int
	for i, tile := range tiles {
		area += tile.Dx() * tile.Dy()
		for _, q := range tiles[:i] {
			if tile.Overlaps(q) {
				t.Fatalf("tile %v overlaps %v", tile, q)
			}
		}
	}
	if area != crop.output.X*crop.output.Y {
		t.Fatalf("tiles cover %d pixels, want %d", area, crop.output.X*crop.output.Y)
	}
	a, b := crop.tileDestination(tiles[0]), crop.tileDestination(tiles[1])
	if a.X+a.W != b.X || a.W != 1024 || a.H != 1024 {
		t.Fatalf("physical neighbors did not map to adjacent DIPs: %v / %v", a, b)
	}
}

func TestNativeCanvasFiveKWindowPlansOnlyVisibleTiles(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined previews require Linux or Windows")
	}
	fixture := seedCanvasPromotionSizedFixture(t, false, 6000, 4000)
	id := fixture.ids["poster.png"]
	x, y, w, h := 10.0, 10.0, 3002.0, 2002.0
	api := &service.ImageService{}
	if err := api.SetGeometry(fixture.path, []service.GeometryUpdate{{ImageID: id, X: &x, Y: &y, W: &w, H: &h}}); err != nil {
		t.Fatal(err)
	}
	if err := api.SetViewport(fixture.path, service.Viewport{X: -200, Y: -200, Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 2600, 1500)
	tester.SetScale(2)
	tester.Frame()
	host := committedCanvasBounds(t, tester)
	p := d.canvasPosterPromotions[canvasPosterKey{id: id}]
	if p == nil {
		t.Fatal("the mounted high-DPI Canvas did not queue visible detail geometry")
	}
	crop := p.projection.crop
	want := image.Pt(int(host.W*2), int(host.H*2))
	if crop.source != image.Pt(6000, 4000) || crop.output != want || want.X < 5000 || len(crop.tiles()) != 6 {
		t.Fatalf("mounted host %v at 2× should plan 6 tiles covering %v; got %+v", host, want, crop)
	}
}

func TestNativeCanvasJPEGShowsOneToOneVisibleCrop(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined previews require Linux or Windows")
	}
	t.Run("regular", func(t *testing.T) { assertNativeCanvasJPEGVisibleCrop(t, false, 1000, 700, 1) })
	t.Run("linked", func(t *testing.T) { assertNativeCanvasJPEGVisibleCrop(t, true, 1000, 700, 1) })
	t.Run("tiles", func(t *testing.T) { assertNativeCanvasJPEGVisibleCrop(t, false, 3000, 1000, 2) })
}

func assertNativeCanvasJPEGVisibleCrop(t *testing.T, linked bool, width, height, tileCount int) {
	t.Helper()
	fixture := seedCanvasPromotionFixture(t, false)
	id := fixture.ids["poster.png"]
	old, path := filepath.Join(fixture.path, "poster.png"), filepath.Join(fixture.path, "poster.jpg")
	target := path
	if linked {
		target = filepath.Join(t.TempDir(), "original.jpg")
	}
	imageSize := image.Pt(3840, 2160)
	pixels := image.NewGray(image.Rectangle{Max: imageSize})
	for y := range imageSize.Y {
		for x := range imageSize.X {
			if x%2 == 0 {
				pixels.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	f, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, pixels, &jpeg.Options{Quality: 100}); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if linked {
		if err := os.Symlink(target, path); err != nil {
			if os.IsPermission(err) {
				t.Skipf("creating symlinks is unavailable: %v", err)
			}
			t.Fatal(err)
		}
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec("UPDATE images SET file_path=? WHERE id=?", path, id); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec("UPDATE images SET width=?, height=? WHERE id=?", imageSize.X, imageSize.Y, id); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	x, y, w, h := 10.0, 10.0, 3842.0, 2162.0
	api := &service.ImageService{}
	if err := api.SetGeometry(fixture.path, []service.GeometryUpdate{{ImageID: id, X: &x, Y: &y, W: &w, H: &h}}); err != nil {
		t.Fatal(err)
	}
	initial := service.Viewport{X: -700, Y: -400, Zoom: 1}
	if err := api.SetViewport(fixture.path, initial); err != nil {
		t.Fatal(err)
	}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	d, dispatch, tester := openNativeArrangeJourney(t, fixture.path, width, height)
	key := canvasPosterKey{id: id}
	awaitRepositoryPhase(t, dispatch, func() bool { return d.canvasPosterBitmaps[key] == nil }, tester.Frame, "Canvas baseline")
	tester.ClickAt(ui.Point{X: 560, Y: 326})
	if d.selectedID != id {
		t.Fatalf("click selected %d; want %d", d.selectedID, id)
	}
	waitCrop := func() (canvasPosterCrop, uint8) {
		t.Helper()
		tester.Frame()
		tester.Advance(canvasPromotionDelay)
		awaitRepositoryPhase(t, dispatch, func() bool {
			p := d.canvasPosterPromotions[key]
			return p == nil || len(p.tiles) == 0
		}, tester.Frame, "visible Canvas crop")
		p := d.canvasPosterPromotions[key]
		if len(p.tiles) != tileCount {
			t.Fatalf("1:1 crop uploaded %d tiles, expected %d", len(p.tiles), tileCount)
		}
		area := 0
		for _, tile := range p.tiles {
			w, h := tile.bitmap.Size()
			area += w * h
			if float32(w) != tile.destination.W || float32(h) != tile.destination.H || w > width+2 || h > height+2 {
				t.Fatalf("1:1 crop uploaded %dx%d for %v", w, h, tile.destination)
			}
		}
		crop := p.projection.crop
		if area != crop.pixels.Dx()*crop.pixels.Dy() {
			t.Fatalf("tiles cover %d raster pixels, want %v", area, crop.pixels)
		}
		frame := tester.Image()
		a, b := frame.RGBAAt(560, 326).R, frame.RGBAAt(561, 326).R
		if max(a, b)-min(a, b) < 170 {
			t.Fatalf("adjacent original stripes blurred: %d, %d", a, b)
		}
		if tileCount > 1 {
			at := p.projection.host.X + p.projection.card.X + 1 + p.tiles[1].destination.X
			seam := int(math.Round(float64(at)))
			before, after := frame.RGBAAt(seam-1, 326), frame.RGBAAt(seam, 326)
			if max(before.R, after.R)-min(before.R, after.R) < 170 || before.R != before.G || after.R != after.G {
				t.Fatalf("tiles lost original stripe continuity at x=%d: %v, %v", seam, before, after)
			}
		}
		return p.projection.crop, a
	}
	first, firstPhase := waitCrop()
	from, to := ui.Point{X: 560, Y: 326}, ui.Point{X: 359, Y: 326}
	tester.PressButton(from, 2, 1)
	tester.MoveTo(to)
	tester.ReleaseButton(to, 2)
	tester.Frame()
	if d.workspace.Viewport.X != initial.X-201 || d.workspace.Viewport.Zoom != 1 {
		t.Fatalf("middle-button pan did not move 201 DIPs at 1:1: %v", d.workspace.Viewport)
	}
	if p := d.canvasPosterPromotions[key]; p != nil && len(p.tiles) > 0 {
		t.Fatal("old crop was retained during the pan")
	}
	second, secondPhase := waitCrop()
	if second.pixels.Min.X-first.pixels.Min.X != 201 || (firstPhase > 127) == (secondPhase > 127) {
		t.Fatalf("pan did not change visible original pixels: crop %v → %v, stripe %d → %d",
			first.pixels, second.pixels, firstPhase, secondPhase)
	}
	if d.selectedID != id {
		t.Fatalf("pan changed selection to %d; want %d", d.selectedID, id)
	}
}

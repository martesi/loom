package nativeui

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeCanvasPromotesLinkedStillWithOrWithoutCachedBaseline(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined previews require Linux or Windows")
	}
	for _, name := range []string{"cold", "warm baseline"} {
		t.Run(name, func(t *testing.T) {
			fixture := seedCanvasPromotionFixture(t, false)
			id := fixture.ids["poster.png"]
			path := filepath.Join(fixture.path, "poster.png")
			target := filepath.Join(t.TempDir(), "original.png")
			left, right := color.RGBA{R: 240, G: 32, B: 64, A: 255}, color.RGBA{R: 16, G: 232, B: 88, A: 255}
			pixels := image.NewRGBA(image.Rect(0, 0, 1600, 800))
			draw.Draw(pixels, image.Rect(0, 0, 800, 800), image.NewUniform(left), image.Point{}, draw.Src)
			draw.Draw(pixels, image.Rect(800, 0, 1600, 800), image.NewUniform(right), image.Point{}, draw.Src)
			f, err := os.Create(target)
			if err != nil {
				t.Fatal(err)
			}
			writeErr := png.Encode(f, pixels)
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				t.Fatalf("write linked fixture: %v / %v", writeErr, closeErr)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				if os.IsPermission(err) {
					t.Skipf("creating symlinks is unavailable: %v", err)
				}
				t.Fatal(err)
			}
			r, err := store.Bootstrap(fixture.path)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if _, err := r.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := r.DB.Exec("UPDATE images SET width=1600, height=800 WHERE id=?", id); err != nil {
				t.Fatal(err)
			}
			if name == "warm baseline" {
				row, err := r.GetImageByID(id)
				if err != nil {
					t.Fatal(err)
				}
				seedPreviewCache(t, fixture.path, row, 320)
			}
			x, y, w, h := 48.0, 28.0, 280.0, 140.0
			api := &service.ImageService{}
			if err := api.SetGeometry(fixture.path, []service.GeometryUpdate{{ImageID: id, X: &x, Y: &y, W: &w, H: &h}}); err != nil {
				t.Fatal(err)
			}
			if err := api.SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
				t.Fatal(err)
			}
			d, dispatch, tester := openNativeArrangeJourney(t, fixture.path, 1100, 720)
			key := canvasPosterKey{id: id}
			d.runOnUI(func() { d.selectCanvasAssetOnUI(id) })
			awaitRepositoryPhase(t, dispatch, func() bool { return d.canvasPosterBitmaps[key] == nil }, tester.Frame, "linked Canvas baseline")
			if name == "cold" {
				assertHigherCanvasPixels(t, tester, fixture, left, right)
			}
			d.runOnUI(func() { d.changeCameraOnUI(service.Viewport{Zoom: 3}) })
			tester.SetScale(2)
			tester.Frame()
			tester.Advance(canvasPromotionDelay)
			awaitRepositoryPhase(t, dispatch, func() bool {
				entry := d.canvasPosterPromotions[key]
				return entry == nil || entry.bitmap == nil || entry.loadedTier != 2048
			}, tester.Frame, "linked Canvas top tier")
			if gotW, gotH := d.canvasPosterPromotions[key].bitmap.Size(); gotW != 1600 || gotH != 800 {
				t.Fatalf("linked Canvas uploaded %d×%d, want 1600×800", gotW, gotH)
			}
			assertHigherCanvasPixels(t, tester, fixture, left, right)
		})
	}
}

func TestCanvasPosterLinkedAccessFollowsVisibleDemand(t *testing.T) {
	worker := &desktopPreview{repository: t.TempDir(), repoGen: 1, wake: make(chan struct{}, 1)}
	scope := posterScope{canvas: &service.CanvasData{}}
	key := canvasPosterKey{id: 42}
	keys := []canvasPosterKey{key}
	worker.setPosterDemand(scope, keys, nil, nil)()
	cacheOnly, _, ok := worker.nextCanvasPoster()
	if !ok || cacheOnly.linked {
		t.Fatal("drawer-only key should be cache-only")
	}
	worker.finishCanvasPosterLocked(cacheOnly)
	worker.setPosterDemand(scope, keys, nil, keys)()
	visible, _, ok := worker.nextCanvasPoster()
	if !ok || !visible.linked {
		t.Fatal("moving a cache-missed drawer key onto Canvas must retry it")
	}
	worker.finishCanvasPosterLocked(visible)
	worker.canvasPosters.detailed = map[canvasPosterKey]bool{key: true}
	worker.setPosterDemand(scope, keys, nil, nil)()
	if worker.matchesCanvasPosterLocked(visible) {
		t.Fatal("request survived loss of Canvas visibility while still in drawer scope")
	}
	if retry, _, ok := worker.nextCanvasPoster(); !ok || retry.linked {
		t.Fatal("drawer cache lookup did not replace dropped staged upload")
	}
	worker.finishCanvasPosterLocked(cacheOnly)
	worker.canvasPosters.detailed[key] = true
	worker.setPosterDemand(scope, keys, nil, keys)()
	if retry, _, ok := worker.nextCanvasPoster(); !ok || !retry.linked || worker.canvasPosters.detailed[key] {
		t.Fatal("Canvas kept a detail slot from an uncommitted drawer upload")
	}
}

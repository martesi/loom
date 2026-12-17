package nativeui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestCanvasSelectionKeepsMountedAssetsGridPosters(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("native poster lookup requires Linux or Windows")
	}
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	d.preview.canvasPosterLookup = func(_ context.Context, _ desktopPreviewSession, r service.PreviewRequest) (service.PreviewResult, error) {
		pixels := image.NewRGBA(image.Rect(0, 0, r.Tier, r.Tier))
		draw.Draw(pixels, pixels.Bounds(), image.NewUniform(color.RGBA{20, 230, 32, 255}), image.Point{}, draw.Src)
		return service.PreviewResult{ImageID: r.ImageID, Tier: r.Tier, IsVideo: r.IsVideo, RequestID: r.RequestID, Version: r.Version, Outcome: service.PreviewReady, Image: pixels}, nil
	}
	clickDrawerPaletteControl(t, tester, "Assets")
	clickDrawerPaletteControl(t, tester, "Asset gallery view")
	demand := slices.Clone(d.canvasPosterDemand.drawerKeys)
	if len(demand) != len(fixture.ids) || demand[0].gridSide == 0 {
		t.Fatalf("fixture did not mount all grid thumbnails: %v", demand)
	}
	awaitCanvasPosters(t, d, dispatcher, tester, 2*len(demand), 2*len(demand))
	posters := make(map[canvasPosterKey]*ui.Bitmap, len(demand))
	for _, key := range demand {
		posters[key] = d.canvasPosterBitmaps[key]
	}
	for _, file := range []string{"c.png"} {
		clickCanvasAsset(t, tester, d, fixture.ids[file], file)
		tester.Frame()
		if d.selectedID != fixture.ids[file] {
			t.Fatalf("Canvas click did not select %s: %d", file, d.selectedID)
		}
		if !slices.Equal(d.canvasPosterDemand.drawerKeys, demand) {
			t.Fatalf("Canvas selection changed drawer poster demand: got %v, want %v", d.canvasPosterDemand.drawerKeys, demand)
		}
		for key, bitmap := range posters {
			if bitmap == nil || d.canvasPosterBitmaps[key] != bitmap {
				t.Fatalf("Canvas selection removed or re-uploaded Assets poster %v", key)
			}
			var name string
			for filename, id := range fixture.ids {
				if id == key.id {
					name = filename
				}
			}
			card, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(key.id, name))
			if !found || gridPosterPixelHeight(tester.Image(), card.Bounds, 1) == 0 {
				t.Fatalf("Canvas selection stopped painting Assets poster %q", name)
			}
		}
	}
}

func TestAssetGridRasterBounds(t *testing.T) {
	portrait := assetPosterWell{width: 400, height: 800}
	wideWell := ui.Rect{W: 128, H: 80}
	if side := assetGridPosterSide(portrait, wideWell, 2); side != 512 {
		t.Fatalf("cover needs its long edge to preserve physical width, got %d", side)
	}
	portrait.contain = true
	if side := assetGridPosterSide(portrait, wideWell, 2); side != 160 {
		t.Fatalf("contain needs only the painted height, got %d", side)
	}
	if side := assetGridPosterSide(assetPosterWell{}, ui.Rect{W: 920, H: 200}, 3); side != assetGridPosterMaxSide {
		t.Fatalf("large unknown dimensions exceeded the Grid cap: %d", side)
	}
}

func TestNativeAssetsGridUsesSizedRasterWithoutEnlargingList(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("native poster lookup requires Linux or Windows")
	}
	for _, drawer := range []bool{false, true} {
		name := "page"
		if drawer {
			name = "drawer"
		}
		t.Run(name, func(t *testing.T) {
			if drawer {
				previous := extendedWorkspace
				extendedWorkspace = false
				t.Cleanup(func() { extendedWorkspace = previous })
			}
			fixture := seedNativeArrangeFixture(t, "Assets sized Grid raster", chronolayout.Input{}, nativeArrangeFixtureOptions{orphanIDs: []string{"sample"}})
			id := fixture.ids["sample.png"]
			d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
			// Real worker request, resize, upload and rendering; provide decoded
			// pixels with the requested tier size to isolate GUI verification.
			d.preview.canvasPosterLookup = func(_ context.Context, _ desktopPreviewSession, r service.PreviewRequest) (service.PreviewResult, error) {
				pixels := image.NewRGBA(image.Rect(0, 0, r.Tier, r.Tier))
				draw.Draw(pixels, pixels.Bounds(), image.NewUniform(color.RGBA{20, 230, 32, 255}), image.Point{}, draw.Src)
				return service.PreviewResult{ImageID: r.ImageID, Tier: r.Tier, IsVideo: r.IsVideo, RequestID: r.RequestID, Version: r.Version, Outcome: service.PreviewReady, Image: pixels}, nil
			}
			if drawer {
				clickDrawerPaletteControl(t, tester, "Assets")
				clickDrawerPaletteControl(t, tester, "Asset list view")
			} else {
				d.changePage(assetsPage)
				tester.Frame()
			}
			tester.SetScale(2)
			getBitmap := func(grid bool, exclude canvasPosterKey) (canvasPosterKey, int) {
				t.Helper()
				for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
					drainQueuedUpdates(dispatcher)
					tester.Frame()
					for key, bitmap := range d.canvasPosterBitmaps {
						if key.id == id && key != exclude && (key.gridSide != 0) == grid {
							w, h := bitmap.Size()
							return key, max(w, h)
						}
					}
				}
				t.Fatalf("poster did not arrive: grid=%t, demanded=%v", grid, d.canvasPosterDemand.drawerKeys)
				return canvasPosterKey{}, 0
			}
			height := func() int {
				t.Helper()
				btn, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, "sample.png"))
				if !found {
					t.Fatalf("asset card is absent: %v", tester.Texts())
				}
				return gridPosterPixelHeight(tester.Image(), btn.Bounds, 2)
			}
			_, listSize := getBitmap(false, canvasPosterKey{})
			listHeight := height()
			writeScreenshot(t, "assets-grid-raster-"+name+"-list", tester.Image())
			clickDrawerPaletteControl(t, tester, "Asset gallery view")
			key, gridSize := getBitmap(true, canvasPosterKey{})
			gridHeight := height()
			writeScreenshot(t, "assets-grid-raster-"+name+"-grid", tester.Image())
			t.Logf("%s List painted=%d physical px uploaded=%d; Grid painted=%d physical px requested=%d uploaded=%d",
				name, listHeight, listSize, gridHeight, key.gridSide, gridSize)
			if drawer && (gridHeight < 156 || gridHeight > 164) {
				t.Fatalf("floating Assets drifted from the approved ~80-DIP image well: %d physical pixels", gridHeight)
			}
			if !drawer && gridHeight < 220 {
				t.Fatalf("larger page Grid well was not painted: %d physical pixels", gridHeight)
			}
			if listHeight < 48 || gridHeight <= listHeight+64 || gridSize <= listSize ||
				gridSize != int(key.gridSide) || gridSize < gridHeight || gridSize > assetGridPosterMaxSide {
				t.Fatal("Grid should enlarge its visible image and uploaded raster while List retains its bounded thumbnail")
			}
			if !drawer {
				d.runOnUI(func() { d.changeGallerySizeOnUI(1) })
				tester.Frame()
				largeKey, largeSize := getBitmap(true, key)
				if largeSize <= 320 || largeSize != int(largeKey.gridSide) || height() < 314 {
					t.Fatalf("Large Grid didn't use its 640 source tier: upload=%d painted=%d", largeSize, height())
				}
				t.Logf("page Large Grid painted=%d physical px uploaded=%d", height(), largeSize)
				key, gridSize = largeKey, largeSize
			}
			tester.SetScale(1)
			smallKey, smallSize := getBitmap(true, key)
			if smallSize >= gridSize || d.canvasPosterBitmaps[key] != nil {
				t.Fatalf("DPR change kept old raster: old=%d new=%d", gridSize, smallSize)
			}
			tester.SetScale(2)
			clickDrawerPaletteControl(t, tester, "Asset list view")
			_, afterSize := getBitmap(false, canvasPosterKey{})
			if afterHeight := height(); afterHeight != listHeight || afterSize != listSize || d.canvasPosterBitmaps[key] != nil ||
				d.canvasPosterBitmaps[smallKey] != nil || d.retainedPosters[key].detail != nil || d.retainedPosters[key].compact != nil {
				t.Fatalf("returning to List kept Grid dimensions or retained its raster: height=%d size=%d", afterHeight, afterSize)
			}
		})
	}
}

func gridPosterPixelHeight(shot *image.RGBA, box ui.Rect, scale float64) int {
	clip := image.Rect(
		int(math.Ceil(float64(box.X)*scale)), int(math.Ceil(float64(box.Y)*scale)),
		int(math.Floor(float64(box.X+box.W)*scale)), int(math.Floor(float64(box.Y+box.H)*scale)),
	).Intersect(shot.Bounds())
	first, last := -1, -1
	for y := clip.Min.Y; y < clip.Max.Y; y++ {
		for x := clip.Min.X; x < clip.Max.X; x++ {
			p := shot.RGBAAt(x, y)
			if p.R < 40 && p.G > 210 && p.B < 55 {
				if first < 0 {
					first = y
				}
				last = y
				break
			}
		}
	}
	if first < 0 {
		return 0
	}
	return last - first + 1
}

func TestNativeLargeGridKeepsRegisteredLinked320Poster(t *testing.T) {
	var trace bytes.Buffer
	previousWriter := log.Writer()
	log.SetOutput(&trace)
	defer log.SetOutput(previousWriter)

	if !cachedPreviewFixtureSupported() {
		t.Skip("native poster lookup requires Linux or Windows")
	}
	fixture := seedNativeArrangeFixture(t, "Assets Grid linked cache", chronolayout.Input{}, nativeArrangeFixtureOptions{orphanIDs: []string{"linked"}})
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	id := fixture.ids["linked.png"]
	row, lookupErr := repo.GetImageByID(id)
	if err := repo.Close(); err != nil || lookupErr != nil {
		t.Fatalf("linked asset: %v / %v", lookupErr, err)
	}
	cache := seedPreviewCache(t, fixture.path, row, 320)
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.Rename(row.FilePath, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, row.FilePath); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}
	d := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	d.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	var mu sync.Mutex
	var tiers []int
	var outcomes []service.PreviewOutcome
	d.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, r service.PreviewRequest) (service.PreviewResult, error) {
		result, err := session.(*service.PreviewSession).LookupPosterRendition(ctx, r)
		if r.ImageID == id {
			mu.Lock()
			tiers, outcomes = append(tiers, r.Tier), append(outcomes, result.Outcome)
			mu.Unlock()
		}
		return result, err
	}

	d.openRepository(fixture.path)
	awaitDesktopLoad(t, d, dispatcher)
	tester := ui.NewTester(d.View, 1200, 800)
	tester.SetScale(2)
	d.runOnUI(func() {
		d.changeGallerySizeOnUI(1)
		d.setAssetGalleryOnUI(true)
	})
	d.changePage(assetsPage)
	var bitmap *ui.Bitmap
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		drainQueuedUpdates(dispatcher)
		tester.Frame()
		for key, entry := range d.canvasPosterBitmaps {
			if key.id == id && key.gridSide > 320 {
				bitmap = entry
			}
		}
		if bitmap != nil {
			break
		}
	}
	mu.Lock()
	gotTiers, gotOutcomes := slices.Clone(tiers), slices.Clone(outcomes)
	mu.Unlock()
	first640 := slices.Index(gotTiers, 640)
	if bitmap == nil || first640 < 0 || !slices.Equal(gotTiers[first640:], []int{640, 320}) ||
		!slices.Equal(gotOutcomes[first640:], []service.PreviewOutcome{service.PreviewFailed, service.PreviewReady}) {
		t.Fatalf("linked Grid tier requests / outcomes = %v / %v, bitmap=%v", gotTiers, gotOutcomes, bitmap != nil)
	}
	btn, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, "linked.png"))
	if !found || !canvasPosterHasFixturePixels(tester.Image(), ui.Rect{X: btn.Bounds.X * 2, Y: btn.Bounds.Y * 2, W: btn.Bounds.W * 2, H: btn.Bounds.H * 2}) {
		t.Fatal("the mounted Grid did not show the warm 320 cache's colored pixels")
	}
	d.preview.mu.Lock()
	failures := d.preview.diagnostics.lookupFailures
	d.preview.mu.Unlock()
	if failures != 0 || !strings.Contains(trace.String(), "surface=assets_grid") || !strings.Contains(trace.String(), "tier=640 fallback=true") {
		t.Fatalf("degraded poster must be traced without poisoning shutdown: failures=%d trace=%q", failures, trace.String())
	}
	files, err := os.ReadDir(filepath.Dir(cache))
	if err != nil || len(files) != 1 || files[0].Name() != filepath.Base(cache) {
		t.Fatalf("fallback wrote a cache or touched its source: %v, %v", files, err)
	}
}

func TestSelectedAssetGridKeepsReadySharperPreview(t *testing.T) {
	makeBitmap := func(side int, fill color.RGBA) *ui.Bitmap {
		pixels := image.NewRGBA(image.Rect(0, 0, side, side))
		draw.Draw(pixels, pixels.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
		return ui.NewBitmap(pixels)
	}
	ready := makeBitmap(640, color.RGBA{20, 40, 230, 255})
	poster := makeBitmap(320, color.RGBA{20, 230, 32, 255})
	v := ui.NewTester(func() {
		assetImageCard(service.LibraryRow{ID: 7, FileName: "sharp.png"}, func() bool { return true }, func() previewPane {
			return previewPane{Bitmap: ready, Status: previewViewState{Kind: previewViewReady}}
		}, func() *ui.Bitmap { return poster }, nil, ui.Current().Theme(), true, assetGalleryOptions{}, false)
	}, 260, 150)
	v.Frame()
	pixel := v.Image().RGBAAt(80, 40)
	if pixel.B < 200 || pixel.G > 60 {
		t.Fatalf("eligible 640 selected preview was superseded by the green poster: %v", pixel)
	}
}

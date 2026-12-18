package nativeui

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestDesktopAssetsShowsPreseededCachedWebP(t *testing.T) {
	path, asset, _ := seedCachedPreviewRepository(t, "cached preview pixels")
	assertCachedDrawerPixels(t, path, asset, seedPreviewCache(t, path, asset, canvasPosterTier))
}

func TestDesktopAssetsKeepsVideoWithoutPreviewingIt(t *testing.T) {
	path, asset, cache := seedCachedVideoRepository(t, "cached video preview")
	d, q, tester := openPreviewWindowMedia(t, path)
	openCatalogDrawer(t, tester)
	tester.Resize(float32(1024), float32(720))
	tester.Frame()
	name := filepath.Base(asset.FilePath)
	if _, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(asset.ID, name)); !ok {
		t.Fatalf("video asset disappeared: %q", name)
	}
	d.preview.mu.Lock()
	demand := append([]canvasPosterKey(nil), d.preview.canvasPosters.keys...)
	d.preview.mu.Unlock()
	if len(demand) != 0 {
		t.Fatalf("mounted Assets requested a video thumbnail: %#v", demand)
	}
	openFolderPreviewForID(t, d, q, tester, asset.ID)
	awaitRepositoryPhase(t, q, func() bool { return d.lightbox.status == "Loading preview…" }, tester.Frame, "video preview disabled state")
	if d.lightbox.bitmap != nil || d.lightbox.status != "Video previews are unavailable." {
		t.Fatalf("video preview was not disabled: %q", d.lightbox.status)
	}
	for _, path := range []string{asset.FilePath, cache} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("visibility must not delete source or old cache: %v", err)
		}
	}
}

func assertCachedDrawerPixels(t *testing.T, path string, asset store.Image, cache string) {
	t.Helper()
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("preseeded cache missing: %v", err)
	}
	// The on-screen pixels must come from WebP, not an on-demand encoder or the source.
	t.Setenv("PATH", t.TempDir())
	d, q, tester := openPreviewWindowMedia(t, path)
	openCatalogDrawer(t, tester)
	bitmapCount := 0
	if cachedPreviewFixtureSupported() {
		bitmapCount = 1
	}
	awaitCanvasPosters(t, d, q, tester, bitmapCount, 1)
	d.preview.mu.Lock()
	demand := append([]canvasPosterKey(nil), d.preview.canvasPosters.keys...)
	d.preview.mu.Unlock()
	if len(demand) != 1 || demand[0] != (canvasPosterKey{id: asset.ID}) {
		t.Fatalf("wrong mounted thumbnail lookup ID/type/tier: %#v", demand)
	}
	name := filepath.Base(asset.FilePath)
	item, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(asset.ID, name))
	if !ok || item.Bounds.W <= 0 || item.Bounds.H <= 0 {
		t.Fatalf("visible Assets row missing: %q", name)
	}
	shot := tester.Image()
	area := ui.Rect{X: item.Bounds.X + 7, Y: item.Bounds.Y + (item.Bounds.H-36)/2, W: 54, H: 36}
	hasGreen := false
	for y := int(area.Y); y < int(area.Y+area.H); y++ {
		for x := int(area.X); x < int(area.X+area.W); x++ {
			p := shot.RGBAAt(x, y)
			hasGreen = hasGreen || p.G > 205 && p.R < 60 && p.B < 50
		}
	}
	// List thumbnails use Wails' centered Cover crop. The asymmetric cache
	// fixture leaves its green band in that crop; the blue source cannot match.
	if hasGreen != (bitmapCount == 1) {
		writeScreenshot(t, "drawer-cached-preview-missing-pixels", shot)
		t.Fatalf("Assets row did not paint the WebP center crop: green=%v", hasGreen)
	}
	if d.selectedID != 0 || d.lightbox != nil {
		t.Fatal("poster loading changed the Canvas selection or opened Lightbox")
	}
	writeScreenshot(t, "drawer-cached-preview", shot)
}

func TestDesktopAssetsDoesNotGenerateFromUnscannedSource(t *testing.T) {
	path, asset, cache := seedCachedPreviewRepository(t, "unscanned source")
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	d, q, tester := openPreviewWindowMedia(t, path)
	// Mount the row before changing its source, so Preview must use the
	// original catalog proof instead of discovering the replacement file.
	openCatalogDrawer(t, tester)
	if _, legacy := tester.AccessNamed("Folders"); legacy {
		clickDrawerPaletteControl(t, tester, "Folders")
		awaitRepositoryPhase(t, q, func() bool { return d.assetFolder == nil || d.assetFolder.pending }, tester.Frame, "existing folder snapshot")
	}
	writePNG(t, asset.FilePath, color.RGBA{R: 230, A: 255})
	openFolderPreviewForID(t, d, q, tester, asset.ID)
	awaitRepositoryPhase(t, q, func() bool { return d.lightbox.status == "Loading preview…" }, tester.Frame, "unscanned Lightbox result")
	const want = "Preview unavailable"
	if d.lightbox.bitmap != nil || !tester.HasText(want) {
		t.Fatalf("unverified source painted or cache-miss state is missing: %q", tester.Texts())
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("cache miss path was generated or replaced: %v", err)
	}
}

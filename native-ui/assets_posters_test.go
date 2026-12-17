package nativeui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeAssetsPaintOnlyVisibleCachedPosters(t *testing.T) {
	names := make([]string, 30)
	for i := range names {
		names[i] = fmt.Sprintf("asset-%02d", i)
	}
	names[0] += "-long-filename-which-is-truncated-without-shrinking-the-thumbnail"
	firstName, lastName := names[0]+".png", names[len(names)-1]+".png"
	fixture := seedNativeArrangeFixture(t, "visible Assets posters", chronolayout.Input{}, nativeArrangeFixtureOptions{orphanIDs: names})
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if closeErr := repo.Close(); err != nil || closeErr != nil {
		t.Fatalf("fixture catalog: %v / %v", err, closeErr)
	}
	for _, row := range rows {
		name := filepath.Base(row.FilePath)
		if name == firstName || name == lastName {
			seedPreviewCache(t, fixture.path, row, canvasPosterTier)
		}
	}
	t.Setenv("PATH", t.TempDir())
	first, last := canvasPosterKey{id: fixture.ids[firstName]}, canvasPosterKey{id: fixture.ids[lastName]}
	miss := canvasPosterKey{id: fixture.ids[names[1]+".png"]}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	var mu sync.Mutex
	var attempted []service.PreviewRequest
	desktop.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, req service.PreviewRequest) (service.PreviewResult, error) {
		mu.Lock()
		attempted = append(attempted, req)
		mu.Unlock()
		return session.Lookup(ctx, req)
	}

	desktop.openRepository(fixture.path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, float32(1200), float32(1200))
	tester.Frame()
	desktop.runOnUI(func() {
		desktop.assetSortActionOnUI()(assetsNameAscending)
		// Start in List so the first demand contains only List thumbnails.
		desktop.assetGallery = false
	})
	openCatalogDrawer(t, tester)
	demand := func() []canvasPosterKey {
		desktop.preview.mu.Lock()
		defer desktop.preview.mu.Unlock()
		return slices.Clone(desktop.preview.canvasPosters.keys)
	}
	keys := demand()
	if len(keys) != canvasPosterLimit || !slices.Contains(keys, first) || !slices.Contains(keys, miss) || slices.Contains(keys, last) {
		t.Fatalf("first paint demand must cap visible cards and exclude the below-fold card, got %v", keys)
	}

	bitmaps := 0
	if cachedPreviewFixtureSupported() {
		bitmaps = 1
	}
	awaitCanvasPosters(t, desktop, dispatcher, tester, bitmaps, len(keys))
	mu.Lock()
	admitted := slices.Clone(attempted)
	mu.Unlock()
	if cachedPreviewFixtureSupported() {
		if len(admitted) != canvasPosterLimit {
			t.Fatalf("actual cache lookup count = %d, want %d", len(admitted), canvasPosterLimit)
		}
		for _, req := range admitted {
			if req.ImageID == last.id || req.Tier != canvasPosterTier {
				t.Fatalf("below-fold or non-poster lookup admitted: %+v", req)
			}
		}
	} else if len(admitted) != 0 {
		t.Fatal("unsupported host admitted a preview lookup")
	}

	assertPixels := func(key canvasPosterKey, name string, want bool) {
		t.Helper()
		node, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(key.id, name))
		well := assetDrawerPosterWell(node.Bounds)
		if !found || canvasPosterHasFixturePixels(tester.Image(), well) != want {
			t.Fatalf("card %s present=%t, want displayed cached pixels=%t", name, found, want)
		}
	}
	assertPixels(first, firstName, bitmaps != 0)
	assertPixels(miss, names[1]+".png", false)
	if desktop.selectedID != 0 {
		t.Fatal("background lookups selected an asset")
	}

	// Keep the bottom viewport smaller than the 12-poster cap, so the last row
	// must be admitted once visible rather than competing with earlier rows.
	tester.Resize(float32(1200), float32(620))
	list, found := tester.AccessByRole(ui.RoleRegion, "Asset list")
	if !found {
		t.Fatal("Assets scroll region is missing")
	}
	for i := 0; i < 18 && !slices.Contains(demand(), last); i++ {
		tester.Scroll(ui.Point{X: list.Bounds.X + 90, Y: list.Bounds.Y + list.Bounds.H/2}, 0, 440)
		tester.Frame()
	}
	keys = demand()
	if !slices.Contains(keys, last) || slices.Contains(keys, first) || desktop.canvasPosterOnUI(first) != nil {
		t.Fatalf("scroll did not replace demand and discard the old poster: first=%v last=%v keys=%v", first, last, keys)
	}
	awaitCanvasPosters(t, desktop, dispatcher, tester, bitmaps, len(keys))
	assertPixels(last, lastName, bitmaps != 0)
	if cachedPreviewFixtureSupported() {
		for i := 0; i < 18 && !slices.Contains(demand(), first); i++ {
			tester.Scroll(ui.Point{X: list.Bounds.X + 90, Y: list.Bounds.Y + list.Bounds.H/2}, 0, -440)
			tester.Frame()
		}
		awaitCanvasPosters(t, desktop, dispatcher, tester, 1, len(demand()))
		assertPixels(first, firstName, true)
		mu.Lock()
		lookups := 0
		for _, req := range attempted {
			if req.ImageID == first.id {
				lookups++
			}
		}
		mu.Unlock()
		if lookups != 1 {
			t.Fatalf("top thumbnail looked up %d times, want 1", lookups)
		}
	}
	closeCatalogDrawer(t, tester)
	if len(desktop.canvasPosterDemand.drawerKeys) != 0 || desktop.canvasPosterOnUI(last) != nil {
		t.Fatal("closing the Assets drawer retained its poster slots")
	}
	if files, err := os.ReadDir(filepath.Join(fixture.path, ".loom", "thumbs")); err != nil || len(files) != 2 {
		t.Fatalf("read-only lookups changed the two seeded cache entries: %v, %v", files, err)
	}
}

func TestAssetsPosterScopeCancelsStaleLookupBeforeNewFrame(t *testing.T) {
	desktop := &Desktop{workspace: &WorkspaceData{}, page: assetsPage}
	worker := &desktopPreview{repository: t.TempDir(), repoGen: 1, wake: make(chan struct{}, 1)}
	desktop.preview = worker
	scope := posterScope{assets: desktop.currentAssetPosterScopeOnUI()}
	key := canvasPosterKey{id: 42}
	desktop.runOnUI(func() { desktop.setPosterScopeOnUI(scope, []canvasPosterKey{key}) })
	work, _, ok := worker.nextCanvasPoster()
	if !ok {
		t.Fatal("Assets issued no lookup")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	worker.canvasPosters.active, worker.canvasPosters.cancel = key, cancel
	desktop.pairingFilterAction()(pairingPaired)
	if ctx.Err() != context.Canceled || worker.matchesCanvasPosterLocked(work) ||
		desktop.posterScopeCurrentOnUI(scope) || desktop.posterSource != (posterScope{}) {
		t.Fatal("a catalog/filter change left stale Assets work eligible before repaint")
	}
}

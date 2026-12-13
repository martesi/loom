package nativeui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeCanvasDrawerPaintsOffCanvasAssetsAtFullCanvasBudget(t *testing.T) {
	var input chronolayout.Input
	for i := range canvasPosterLimit {
		input.Nodes = append(input.Nodes, chronolayout.Node{ID: fmt.Sprintf("canvas-%02d", i), Width: 120, Height: 90})
	}
	offCanvasNames := []string{"asset-00", "asset-01", "asset-02", "asset-03"}
	fixture := seedNativeArrangeFixture(t, "Assets independent of canvas", input, nativeArrangeFixtureOptions{orphanIDs: offCanvasNames})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	var assets []canvasPosterKey
	for i, name := range offCanvasNames {
		id := fixture.ids[name+".png"]
		if err := repo.SetCanvasPosition(id, 5000+float64(i*300), 5000); err != nil {
			t.Fatal(err)
		}
		assets = append(assets, canvasPosterKey{id: id})
	}
	for i, n := range input.Nodes {
		id := fixture.ids[n.ID+".png"]
		if err := repo.SetCanvasPosition(id, 365+float64(i%4)*240, 80+float64(i/4)*210); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := repo.ListImages()
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		seedPreviewCache(t, fixture.path, row, canvasPosterTier)
	}
	t.Setenv("PATH", t.TempDir())

	d, q, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	d.runOnUI(func() { d.assetSortActionOnUI()(assetsNameAscending) })
	tester.Frame()
	demand := func() []canvasPosterKey {
		d.preview.mu.Lock()
		defer d.preview.mu.Unlock()
		return slices.Clone(d.preview.canvasPosters.keys)
	}
	canvas := demand()
	if len(canvas) != canvasPosterLimit {
		t.Fatalf("fixture showed %d Canvas cards, want %d: %v", len(canvas), canvasPosterLimit, canvas)
	}
	bitmaps := 0
	if cachedPreviewFixtureSupported() {
		bitmaps = len(canvas)
	}
	awaitCanvasPosters(t, d, q, tester, bitmaps, len(canvas))
	firstPoster := d.canvasPosterOnUI(canvas[0])
	openCatalogDrawer(t, tester)
	keys := demand()
	bitmaps = 0
	if cachedPreviewFixtureSupported() {
		bitmaps = len(keys)
	}
	awaitCanvasPosters(t, d, q, tester, bitmaps, len(keys))
	shot := tester.Image()
	for i, key := range assets {
		node, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(key.id, offCanvasNames[i]+".png"))
		if !found || node.Offscreen {
			t.Fatalf("fixture Assets row was not visible: %s, %+v", offCanvasNames[i], node)
		}
		if slices.Contains(canvas, key) || !slices.Contains(keys, key) ||
			canvasPosterHasFixturePixels(shot, assetDrawerPosterWell(node.Bounds)) != cachedPreviewFixtureSupported() {
			t.Errorf("off-Canvas Assets row %s did not receive its own thumbnail: demand %v", offCanvasNames[i], keys)
		}
	}
	if len(keys) < canvasPosterLimit || !slices.Equal(keys[:canvasPosterLimit], canvas) || d.canvasPosterOnUI(canvas[0]) != firstPoster || d.selectedID != 0 {
		t.Fatal("Assets demand replaced a Canvas poster or selected a Canvas card")
	}
}

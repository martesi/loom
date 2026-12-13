package nativeui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestCanvasDrawerPosterBudgetKeepsCanvasDetailFirst(t *testing.T) {
	canvas := make([]canvasPosterKey, canvasPosterLimit)
	for i := range canvas {
		canvas[i] = canvasPosterKey{id: int64(i + 1)}
	}
	drawer := []canvasPosterKey{{id: 1}, {id: 90}, {id: 91}, {id: 90}}
	want := append(slices.Clone(canvas), drawer[1:3]...)
	if !slices.Equal(canvasDrawerPosterKeys(canvas, canvasPosterKey{}, drawer), want) {
		t.Fatal("full Canvas detail demand blocked or duplicated drawer posters")
	}
}

func TestCanvasInspectorAndAssetsPrecedeDenseOverviewPosters(t *testing.T) {
	canvas := make([]canvasPosterKey, canvasPosterOverviewLimit)
	drawer := make([]canvasPosterKey, canvasPosterLimit)
	for i := range canvas {
		canvas[i] = canvasPosterKey{id: int64(i + 1)}
	}
	for i := range drawer {
		drawer[i] = canvasPosterKey{id: int64(len(canvas) + i + 2)}
	}
	inspector := canvasPosterKey{id: int64(len(canvas) + 1)}
	demand := canvasDrawerPosterKeys(canvas, inspector, drawer)
	if len(demand) != (posterScope{canvas: &service.CanvasData{}}).keyLimit() ||
		!slices.Equal(demand[:canvasPosterLimit], canvas[:canvasPosterLimit]) ||
		demand[canvasPosterLimit] != inspector ||
		!slices.Equal(demand[canvasPosterLimit+1:2*canvasPosterLimit+1], drawer) ||
		!slices.Equal(demand[2*canvasPosterLimit+1:], canvas[canvasPosterLimit:]) {
		t.Fatal("Inspector or Assets demand replaced a Canvas camera card or waited for the entire overview")
	}
	last := len(canvas) - 1
	drawer[0] = canvas[last]
	demand = canvasDrawerPosterKeys(canvas, inspector, drawer)
	if len(demand) != len(canvas)+len(drawer) ||
		!slices.Equal(demand[canvasPosterLimit+1:2*canvasPosterLimit+1], drawer) ||
		!slices.Equal(demand[2*canvasPosterLimit+1:], canvas[canvasPosterLimit:last]) {
		t.Fatal("an Assets row also on the Canvas overview was delayed or duplicated")
	}
}

func TestNativeCanvasDrawerOnlyAdmitsVisiblePosters(t *testing.T) {
	orphans := make([]string, 30)
	for i := range orphans {
		orphans[i] = fmt.Sprintf("drawer-%02d", i)
	}
	fixture := seedNativeArrangeFixture(t, "Canvas and drawer posters",
		chronolayout.Input{Nodes: []chronolayout.Node{{ID: "canvas", Width: 120, Height: 90}}},
		nativeArrangeFixtureOptions{orphanIDs: orphans})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	// Keep the drawer fixtures outside the Canvas viewport so only the
	// drawer can admit their posters.
	for _, name := range orphans {
		if err := repo.SetCanvasPosition(fixture.ids[name+".png"], 5000, 5000); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	rows, err := repo.ListImages()
	if closeErr := repo.Close(); err != nil || closeErr != nil {
		t.Fatalf("fixture catalog: %v / %v", err, closeErr)
	}
	// Test poster admission and painting without requiring a cold FFmpeg render.
	for _, row := range rows {
		seedPreviewCache(t, fixture.path, row, canvasPosterTier)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	d.runOnUI(func() { d.assetSortActionOnUI()(assetsNameAscending) })
	tester.Frame()
	canvas := canvasPosterKey{id: fixture.ids["canvas.png"]}
	visible := canvasPosterKey{id: fixture.ids["drawer-00.png"]}
	offscreen := canvasPosterKey{id: fixture.ids["drawer-29.png"]}
	demand := func() []canvasPosterKey {
		d.preview.mu.Lock()
		defer d.preview.mu.Unlock()
		return slices.Clone(d.preview.canvasPosters.keys)
	}
	if keys := demand(); !slices.Equal(keys, []canvasPosterKey{canvas}) {
		t.Fatalf("closed drawer competed with Canvas: %v", keys)
	}
	wantBitmaps := 0
	if cachedPreviewFixtureSupported() {
		wantBitmaps = 1
	}
	awaitCanvasPosters(t, d, dispatcher, tester, wantBitmaps, 1)
	baseCanvasPoster := d.canvasPosterOnUI(canvas)
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	keys := demand()
	if len(keys) < 2 || len(keys) > 1+canvasPosterLimit || keys[0] != canvas ||
		!slices.Contains(keys, visible) || slices.Contains(keys, offscreen) {
		t.Fatalf("drawer did not preserve Canvas priority or visible-only demand: %v", keys)
	}
	awaitCanvasPosters(t, d, dispatcher, tester, len(keys)*wantBitmaps, len(keys))
	if d.canvasPosterOnUI(canvas) != baseCanvasPoster {
		t.Fatal("drawer demand evicted a still-visible Canvas bitmap")
	}
	if cachedPreviewFixtureSupported() {
		node, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(visible.id, "drawer-00.png"))
		well := ui.Rect{X: node.Bounds.X + 8, Y: node.Bounds.Y + (node.Bounds.H-36)/2, W: 50, H: 36}
		if !found || !canvasPosterHasFixturePixels(tester.Image(), well) {
			t.Fatal("drawer did not paint cached pixels for a visible non-Canvas asset")
		}
	}
	tester.Advance(time.Second)
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if keys := demand(); !slices.Equal(keys, []canvasPosterKey{canvas}) ||
		d.canvasPosterOnUI(visible) != nil || d.canvasPosterOnUI(canvas) != baseCanvasPoster {
		t.Fatalf("closing the drawer did not remove only its demand: open=%t visible=%t focused=%+v keys=%v",
			d.canvasDrawers.assetsOpen, d.canvasDrawers.assetsVisible, focusedAccess(tester), keys)
	}
}

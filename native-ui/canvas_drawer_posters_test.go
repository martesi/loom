package nativeui

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestCanvasDrawerPosterBudgetKeepsCanvasFirst(t *testing.T) {
	canvas := make([]canvasPosterKey, canvasPosterLimit)
	for i := range canvas {
		canvas[i] = canvasPosterKey{id: int64(i + 1)}
	}
	drawer := []canvasPosterKey{{id: 1}, {id: 90}, {id: 91}}
	if !slices.Equal(spareDrawerPosterKeys(canvas, drawer), canvas) {
		t.Fatal("drawer evicted a Canvas poster at the full shared cap")
	}
	want := append(slices.Clone(canvas[:canvasPosterLimit-1]), drawer[1])
	if got := spareDrawerPosterKeys(canvas[:canvasPosterLimit-1], drawer); !slices.Equal(got, want) ||
		canvas[canvasPosterLimit-1].id != canvasPosterLimit {
		t.Fatalf("spare-slot demand = %v; want %v without overwriting Canvas input", got, want)
	}
}

func TestNativeCanvasDrawerOnlyAdmitsVisiblePostersInSpareSlots(t *testing.T) {
	orphans, unplaced := make([]string, 30), make(map[string]bool, 30)
	for i := range orphans {
		orphans[i] = fmt.Sprintf("drawer-%02d", i)
		unplaced[orphans[i]] = true
	}
	fixture := seedNativeArrangeFixture(t, "Canvas and drawer posters",
		chronolayout.Input{Nodes: []chronolayout.Node{{ID: "canvas", Width: 120, Height: 90}}},
		nativeArrangeFixtureOptions{orphanIDs: orphans, unplacedIDs: unplaced})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if closeErr := repo.Close(); err != nil || closeErr != nil {
		t.Fatalf("fixture catalog: %v / %v", err, closeErr)
	}
	for _, row := range rows {
		if name := filepath.Base(row.FilePath); name == "canvas.png" || name == "drawer-00.png" {
			seedPreviewCache(t, fixture.path, row, canvasPosterTier)
		}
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
	if len(keys) < 2 || len(keys) > canvasPosterLimit || keys[0] != canvas ||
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
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if keys := demand(); !slices.Equal(keys, []canvasPosterKey{canvas}) ||
		d.canvasPosterOnUI(visible) != nil || d.canvasPosterOnUI(canvas) != baseCanvasPoster {
		t.Fatalf("closing the drawer did not remove only its demand: %v", keys)
	}
}

package nativeui

import (
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func openCanvasShelfDropFixture(t *testing.T) (*Desktop, *queuedDispatcher, *ui.Tester, nativeArrangeFixture) {
	t.Helper()
	fixture := seedNativeArrangeFixture(t, "Canvas shelf drop", chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "a", Width: 100, Height: 85}, {ID: "b", Width: 115, Height: 110},
			{ID: "c", Width: 95, Height: 80}, {ID: "d", Width: 100, Height: 90},
		},
		Edges: []chronolayout.Edge{{ID: "ab", Source: "a", Target: "b"}},
	}, nativeArrangeFixtureOptions{unplacedIDs: map[string]bool{"a": true, "c": true}, nullSizeIDs: map[string]bool{"c": true}})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{X: 30, Y: 15, Zoom: 1.25}); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	openCanvasAssetsDrawer(tester)
	return d, dispatcher, tester, fixture
}

func canvasShelfRowPoint(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture, name string) ui.Point {
	t.Helper()
	row, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids[name], name))
	if !ok {
		t.Fatalf("registered shelf row %q is missing: %q", name, tester.Texts())
	}
	return ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2}
}

func TestCanvasShelfTypedDropPlacesFrozenSelectionAndReplaysNullPositions(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasShelfDropFixture(t)
	api := &service.ImageService{}
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"], fixture.ids["d.png"]}
	original := canvasRelationshipFixtureSnapshot(t, fixture.path)
	geometry := mustAlignmentGeometry(t, api, fixture.path, ids)
	history, camera := countNativeArrangeHistory(t, fixture.path), d.workspace.Viewport
	host := committedCanvasBounds(t, tester)
	unregistered := filepath.Join(fixture.path, "unregistered during drop.png")
	writePNG(t, unregistered, color.RGBA{R: 10, G: 90, B: 30, A: 255})

	for i, name := range []string{"a.png", "b.png", "c.png"} {
		at := canvasShelfRowPoint(t, tester, fixture, name)
		mods := ui.Ctrl
		if i == 0 {
			mods = 0
		}
		testerClickAtWith(tester, mods, ui.Point{X: at.X, Y: at.Y})
	}
	if !slices.Equal(d.canvasDrawers.assetsSelection, ids[:3]) {
		t.Fatalf("fixture did not select the exact visible batch: %v", d.canvasDrawers.assetsSelection)
	}
	source := canvasShelfRowPoint(t, tester, fixture, "b.png")
	x, y := host.X+530, host.Y+202.5 // world (400,150), not the center or last hover
	tester.Press(ui.Point{X: source.X, Y: source.Y}, 0)
	tester.MoveTo(ui.Point{X: x + 24, Y: y + 16})
	press := d.canvasDrawers.assetsPlacement.press
	if press == nil || !slices.Equal(press.ids, ids[:3]) {
		t.Fatal("the actual drag press did not freeze all three IDs")
	}
	// Change the mounted selection while holding the real typed drag. The
	// drop must use original IDs, not the live selection or dragged row only.
	d.runOnUI(func() { d.canvasDrawers.assetsSelection = slices.Clone(ids[3:]) })
	tester.Frame()
	if !slices.Equal(d.canvasDrawers.assetsSelection, ids[3:]) {
		t.Fatal("fixture did not change selection during the drag")
	}
	tester.Release(ui.Point{X: x, Y: y})
	awaitCanvasEdit(t, d, dispatcher, tester, "Place assets on Canvas complete.")
	if d.canvasDrawers.assetsPlacement != nil || d.selectedID != ids[0] || !slices.Equal(d.selectedCanvasIDs, ids[1:3]) ||
		!tester.Focused("Canvas viewport") || d.workspace.Viewport != camera || committedCanvasBounds(t, tester) != host {
		t.Fatalf("placement did not select the frozen batch and return focus without moving Canvas: selection=%d/%v", d.selectedID, d.selectedCanvasIDs)
	}
	wanted := slices.Clone(geometry)
	x0, y0, x2 := float64(400), float64(150), float64(780)
	wanted[0].X, wanted[0].Y, wanted[2].X, wanted[2].Y = &x0, &y0, &x2, &y0
	assertState := func(want []service.GeometryUpdate, newPlacement bool) {
		t.Helper()
		assertAlignmentGeometry(t, api, fixture.path, ids, want)
		layout := canvasRelationshipFixtureSnapshot(t, fixture.path)
		if !reflect.DeepEqual(layout.Relationships, original.Relationships) || !reflect.DeepEqual(layout, d.workspace.Canvas.Layout) {
			t.Fatal("shelf placement or replay changed relationships or left a stale Canvas")
		}
		for _, name := range []string{"a.png", "c.png"} {
			if got := rowForName(d.workspace.Assets, name).Placed; got != newPlacement {
				t.Fatalf("registered Assets status for %s = %t, want %t", name, got, newPlacement)
			}
		}
		rows, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "all"})
		if err != nil || len(rows) != len(ids) || slices.ContainsFunc(rows, func(row service.LibraryRow) bool { return filepath.Base(row.FilePath) == filepath.Base(unregistered) }) {
			t.Fatalf("placement or replay imported or discovered an unrelated file: %v", err)
		}
	}
	assertState(wanted, true)
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("shelf drop did not commit one geometry history entry")
	}
	clickCanvasRelationshipUndo(t, d, dispatcher, tester)
	assertState(geometry, false)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Redo complete.")
	assertState(wanted, true)
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("Undo/Redo appended another history entry")
	}
}

func TestCanvasShelfTypedDropRejectionLeavesBatchUntouched(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasShelfDropFixture(t)
	clickShelfControl(t, tester, "Pin Assets drawer")
	api := &service.ImageService{}
	a, b := canvasShelfRowPoint(t, tester, fixture, "a.png"), canvasShelfRowPoint(t, tester, fixture, "b.png")
	tester.ClickAt(ui.Point{X: a.X, Y: a.Y})
	testerClickAtWith(tester, ui.Ctrl, ui.Point{X: b.X, Y: b.Y})
	history := countNativeArrangeHistory(t, fixture.path)
	state := canvasRelationshipFixtureSnapshot(t, fixture.path)
	host := committedCanvasBounds(t, tester)
	targetX, targetY := host.X+530, host.Y+202
	assertUnchanged := func(reason string) {
		t.Helper()
		if d.arrangeCommandID != 0 || !reflect.DeepEqual(state, canvasRelationshipFixtureSnapshot(t, fixture.path)) ||
			countNativeArrangeHistory(t, fixture.path) != history || d.canvasDrawers.assetsPlacement == nil {
			t.Fatalf("%s committed placement or dismissed the shelf", reason)
		}
	}
	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: targetX, Y: targetY})
	tester.Key(0, ui.KeyEscape)
	tester.Release(ui.Point{X: targetX, Y: targetY})
	assertUnchanged("canceled drag")

	shelf, ok := tester.AccessByRole(ui.RoleRegion, "Pinned Assets")
	if !ok {
		t.Fatal("shelf disappeared before the occluded drop")
	}
	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: shelf.Bounds.X + 15, Y: shelf.Bounds.Y + shelf.Bounds.H - 15})
	tester.Release(ui.Point{X: shelf.Bounds.X + 15, Y: shelf.Bounds.Y + shelf.Bounds.H - 15})
	assertUnchanged("drop over opaque shelf")

	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: targetX, Y: targetY})
	tester.Key(ui.Cmd, ui.KeyK)
	if !d.palette.Open {
		t.Fatal("real command palette did not cover the held drop")
	}
	tester.Release(ui.Point{X: targetX, Y: targetY})
	if !d.palette.Open {
		t.Fatal("drag release dismissed the mounted command palette")
	}
	assertUnchanged("drop behind command palette")
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: targetX, Y: targetY})
	if err := api.SetPosition(fixture.path, fixture.ids["d.png"], 50, 315); err != nil {
		t.Fatal(err)
	}
	state = canvasRelationshipFixtureSnapshot(t, fixture.path)
	history = countNativeArrangeHistory(t, fixture.path)
	tester.Release(ui.Point{X: targetX, Y: targetY})
	awaitCanvasEdit(t, d, dispatcher, tester, "Place assets on Canvas failed: stale layout revision")
	assertUnchanged("stale batch layout revision")
	if !reflect.DeepEqual(d.workspace.Canvas.Layout, state) {
		t.Fatal("failed drop did not install the authoritative read-only layout")
	}

	// Select both original rows again on the reconciled shelf; the canceled
	// gestures can leave a single selected row. The worker must reject the
	// entire fresh batch when its second source becomes unavailable.
	a, b = canvasShelfRowPoint(t, tester, fixture, "a.png"), canvasShelfRowPoint(t, tester, fixture, "b.png")
	tester.ClickAt(a)
	testerClickAtWith(tester, ui.Ctrl, b)
	if ids := d.canvasDrawers.assetsSelection; len(ids) != 2 || !slices.Contains(ids, fixture.ids["a.png"]) ||
		!slices.Contains(ids, fixture.ids["b.png"]) {
		t.Fatalf("second drag did not start with both fixture assets: %v", ids)
	}
	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: targetX, Y: targetY})
	if err := os.Remove(filepath.Join(fixture.path, "b.png")); err != nil {
		t.Fatal(err)
	}
	tester.Release(ui.Point{X: targetX, Y: targetY})
	awaitCanvasEdit(t, d, dispatcher, tester, "Place assets on Canvas failed: asset")
	assertUnchanged("registered source became unavailable while held")
}

func TestCanvasShelfTypedDropDoesNotCrossRoutesOrRepositories(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasShelfDropFixture(t)
	oldLayout := canvasRelationshipFixtureSnapshot(t, fixture.path)
	oldHistory := countNativeArrangeHistory(t, fixture.path)
	assertNoOldWrite := func() {
		t.Helper()
		if !reflect.DeepEqual(oldLayout, canvasRelationshipFixtureSnapshot(t, fixture.path)) || countNativeArrangeHistory(t, fixture.path) != oldHistory {
			t.Fatal("held drop wrote its old Canvas after a scope transition")
		}
	}
	mountNewShelf := func() (float32, float32) {
		t.Helper()
		if !d.drawerAssetsVisibleOnUI() {
			openCanvasAssetsDrawer(tester)
		}
		host := committedCanvasBounds(t, tester)
		return host.X + 530, host.Y + 202
	}
	a := canvasShelfRowPoint(t, tester, fixture, "a.png")
	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: a.X + 35, Y: a.Y + 8})
	oldShelf := d.canvasDrawers.assetsPlacement
	// A real shortcut dismisses the drawer while its typed drag is held.
	tester.Advance(time.Second)
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if d.drawerAssetsVisibleOnUI() {
		t.Fatal("held drag prevented closing the Assets drawer")
	}
	x, y := mountNewShelf()
	tester.MoveTo(ui.Point{X: x, Y: y})
	tester.Release(ui.Point{X: x, Y: y})
	if d.arrangeCommandID != 0 || d.canvasDrawers.assetsPlacement == nil || d.canvasDrawers.assetsPlacement == oldShelf {
		t.Fatal("route roundtrip reused an old shelf or accepted its drag")
	}
	assertNoOldWrite()

	other := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Independent drop repository"))
	if err := (&service.SettingsService{}).Set(other.Path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	a = canvasShelfRowPoint(t, tester, fixture, "a.png")
	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: a.X + 35, Y: a.Y + 8})
	d.openRepository(other.Path)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	assertRepositoryPathSameFile(t, other.Path, d.workspace.Repository.Path)
	x, y = mountNewShelf()
	before := canvasRelationshipFixtureSnapshot(t, other.Path)
	history := countNativeArrangeHistory(t, other.Path)
	tester.MoveTo(ui.Point{X: x, Y: y})
	tester.Release(ui.Point{X: x, Y: y})
	if d.arrangeCommandID != 0 || d.canvasDrawers.assetsPlacement == nil || !reflect.DeepEqual(before, canvasRelationshipFixtureSnapshot(t, other.Path)) ||
		countNativeArrangeHistory(t, other.Path) != history {
		t.Fatal("typed drop crossed repositories or dismissed the replacement shelf")
	}
	assertNoOldWrite()
}

func TestCanvasShelfTypedDropRejectsHeldBatchWhenOneAssetIsArchived(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasShelfDropFixture(t)
	a, c := canvasShelfRowPoint(t, tester, fixture, "a.png"), canvasShelfRowPoint(t, tester, fixture, "c.png")
	tester.ClickAt(ui.Point{X: a.X, Y: a.Y})
	testerClickAtWith(tester, ui.Ctrl, ui.Point{X: c.X, Y: c.Y})
	host := committedCanvasBounds(t, tester)
	x, y := host.X+530, host.Y+202
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: x, Y: y})
	if press := d.canvasDrawers.assetsPlacement.press; press == nil || !slices.Equal(press.ids, []int64{fixture.ids["a.png"], fixture.ids["c.png"]}) {
		t.Fatal("fixture did not start a mounted two-asset drag")
	}
	api := &service.ImageService{}
	if err := api.SetArchived(fixture.path, fixture.ids["c.png"], true); err != nil {
		t.Fatal(err)
	}
	archived := canvasRelationshipFixtureSnapshot(t, fixture.path)
	if before.Revision != archived.Revision {
		t.Fatal("fixture archive changed the layout revision")
	}
	history := countNativeArrangeHistory(t, fixture.path)
	tester.Release(ui.Point{X: x, Y: y})
	awaitCanvasEdit(t, d, dispatcher, tester, "Place assets on Canvas failed: asset")
	rows, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if !rowForName(rows, "c.png").Archived || rowForName(rows, "a.png").Placed || rowForName(rows, "c.png").Placed ||
		countNativeArrangeHistory(t, fixture.path) != history || !reflect.DeepEqual(archived, canvasRelationshipFixtureSnapshot(t, fixture.path)) ||
		d.canvasDrawers.assetsPlacement == nil {
		t.Fatal("held drop changed the archived asset, placed part of its batch, or dismissed the shelf")
	}
}

func TestCanvasShelfTypedDropRejectsCoalescedSameRowCancel(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasShelfDropFixture(t)
	id := fixture.ids["a.png"]
	shelf := d.canvasDrawers.assetsPlacement
	view := d.canvasAssetPlacementViewOnUI(shelf)
	camera := d.workspace.Viewport
	initialHistory := countNativeArrangeHistory(t, fixture.path)
	initialLayout := canvasRelationshipFixtureSnapshot(t, fixture.path)
	source := canvasShelfAssetSource{shelf: shelf, id: id}

	// Tester renders after every event. At the host callback boundary,
	// deliver both observed raw ups before the single typed result. The
	// second up has Canceled=false after Escape, yet yields no typed drop.
	begin := func() { d.runOnUI(func() { d.beginCanvasShelfPressOnUI(shelf, source) }) }
	begin()
	if shelf.press == nil {
		t.Fatal("could not bind the mounted source row")
	}
	view.observe(ui.InputEvent{Kind: ui.InputPointerUp, X: 530, Y: 202.5}, camera)
	firstRelease := shelf.release
	begin()
	view.observe(ui.InputEvent{Kind: ui.InputPointerUp, X: 730, Y: 327.5}, camera)
	if firstRelease == nil || shelf.release != firstRelease || !shelf.dropAmbiguous {
		t.Fatal("the second same-row gesture replaced the pending release")
	}
	view.drop(source)
	if d.arrangeCommandID != 0 || shelf.dropAmbiguous || shelf.release != nil ||
		countNativeArrangeHistory(t, fixture.path) != initialHistory || !reflect.DeepEqual(initialLayout, canvasRelationshipFixtureSnapshot(t, fixture.path)) {
		t.Fatal("ambiguous delivery changed Canvas or was not cleared at the build boundary")
	}

	host := committedCanvasBounds(t, tester)
	a := canvasShelfRowPoint(t, tester, fixture, "a.png")
	tester.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	tester.MoveTo(ui.Point{X: host.X + 530, Y: host.Y + 202.5})
	tester.Release(ui.Point{X: host.X + 530, Y: host.Y + 202.5})
	awaitCanvasEdit(t, d, dispatcher, tester, "Place assets on Canvas complete.")
	geometry := mustAlignmentGeometry(t, &service.ImageService{}, fixture.path, []int64{id})
	got := geometry[0]
	if got.X == nil || got.Y == nil || *got.X != 400 || *got.Y != 150 || countNativeArrangeHistory(t, fixture.path) != initialHistory+1 {
		t.Fatal("next mounted drag did not place exactly once at its own release")
	}
}

func TestCanvasAssetsDrawerDragPlacesOnlyInEditAndKeepsPin(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasShelfDropFixture(t)
	clickShelfControl(t, tester, "Collapse Assets shelf")
	clickNativeCanvasMode(t, d, dispatcher, tester, "View")
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	baseline := canvasRelationshipFixtureSnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)
	drag := func(name string) {
		t.Helper()
		source := canvasShelfRowPoint(t, tester, fixture, name)
		host := committedCanvasBounds(t, tester)
		target := ui.Point{X: host.X + host.W*0.65, Y: host.Y + host.H*0.33}
		tester.Press(ui.Point{X: source.X, Y: source.Y}, 0)
		tester.MoveTo(ui.Point{X: target.X, Y: target.Y})
		tester.Release(ui.Point{X: target.X, Y: target.Y})
		tester.Frame()
	}
	drag("a.png")
	if d.arrangeCommandID != 0 || !reflect.DeepEqual(canvasRelationshipFixtureSnapshot(t, fixture.path), baseline) {
		t.Fatal("drawer placement changed geometry in View mode")
	}
	clickNativeCanvasMode(t, d, dispatcher, tester, "Edit")
	drag("a.png")
	awaitCanvasEdit(t, d, dispatcher, tester, "Place assets on Canvas complete.")
	if d.selectedID != fixture.ids["a.png"] || !rowForName(d.workspace.Assets, "a.png").Placed ||
		countNativeArrangeHistory(t, fixture.path) != history+1 || !tester.Focused("Canvas viewport") {
		t.Fatal("Edit drawer placement did not commit one checked placement and focus Canvas")
	}
	if _, open := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); open {
		t.Fatal("successful drop did not close temporary Assets drawer")
	}

	openCanvasAssetsDrawer(tester)
	clickShelfControl(t, tester, "Pin Assets drawer")
	drag("c.png")
	awaitCanvasEdit(t, d, dispatcher, tester, "Place assets on Canvas complete.")
	if _, open := tester.AccessByRole(ui.RoleRegion, "Pinned Assets"); !open ||
		d.selectedID != fixture.ids["c.png"] || !rowForName(d.workspace.Assets, "c.png").Placed {
		t.Fatal("successful drop did not preserve the pinned drawer and select the placed asset")
	}
	clickCanvasRelationshipUndo(t, d, dispatcher, tester)
	if rowForName(d.workspace.Assets, "c.png").Placed {
		t.Fatal("drawer placement did not use the shared Undo path")
	}
}

func TestFloatingAssetsTriggerKeepsDrawerOpenAfterPlacement(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	d, dispatcher, tester, fixture := openCanvasShelfDropFixture(t)
	if err := tester.Click("Close Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	trigger, ok := tester.AccessByRole(ui.RoleToggleButton, "Assets")
	if !ok {
		t.Fatal("Assets trigger is unavailable")
	}
	tester.ClickAt(trigger.Bounds.Center())
	tester.Frame()
	point := canvasShelfRowPoint(t, tester, fixture, "a.png")
	host := committedCanvasBounds(t, tester)
	target := ui.Point{X: host.X + host.W*0.65, Y: host.Y + host.H*0.33}
	tester.Press(point, 0)
	tester.MoveTo(target)
	tester.Release(target)
	tester.Frame()
	awaitCanvasEdit(t, d, dispatcher, tester, "Place assets on Canvas complete.")
	if !d.canvasDrawers.assetsVisible || !d.canvasDrawers.keepsAssetsOpen() ||
		d.selectedID != fixture.ids["a.png"] || !rowForName(d.workspace.Assets, "a.png").Placed {
		t.Fatal("click-latched Assets should stay open after placing a card")
	}
}

func openCanvasAssetsDrawer(tester *ui.Tester) {
	tester.Advance(time.Second)
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
}

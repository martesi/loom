package nativeui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCanvasEdgeContextMenuKeepsTheExactRelationshipSelection(t *testing.T) {
	fixture, camera := seedCanvasMultiEdgeFixture(t)
	recorder := &canvasCurveRecorder{}
	d, dispatch, window := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	original := canvasRelationshipFixtureSnapshot(t, fixture.path)
	first, second := original.Relationships[0].ID, original.Relationships[1].ID
	history := countNativeArrangeHistory(t, fixture.path)
	assertEdges := func(ids ...int64) {
		t.Helper()
		if d.selectedID != 0 || len(d.selectedCanvasIDs) != 0 || !slices.Equal(d.selectedCanvasEdges, ids) {
			t.Fatalf("cards=%d/%v, edges=%v; want edges %v only", d.selectedID, d.selectedCanvasIDs, d.selectedCanvasEdges, ids)
		}
	}
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	rightClickPaintedContextEdge(t, d, window, recorder, second)
	requireCanvasMenuItem(t, window, "Reverse relationship")
	requireCanvasMenuItem(t, window, "Remove selected relationships")
	requireCanvasMenuItem(t, window, "Show commands")
	assertEdges(second)
	window.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, d, window)

	// With a single edge selected, a different edge replaces it on right-click.
	rightClickPaintedContextEdge(t, d, window, recorder, first)
	assertEdges(first)
	window.Key(0, ui.KeyEscape)
	clickCanvasEdgeWithModifiers(t, d, window, recorder, second, ui.Shift)
	rightClickPaintedContextEdge(t, d, window, recorder, first)
	assertEdges(first, second)
	if item, ok := window.AccessByRole(ui.RoleMenuItem, "Reverse relationship"); !ok || !item.Disabled {
		t.Fatalf("multi-edge reverse must remain disabled: %+v found=%t", item, ok)
	}

	// An open menu cannot act on a different selection.
	d.runOnUI(func() { d.selectCanvasEdgeOnUI(second, false) })
	window.Key(0, ui.KeyEnter)
	assertCanvasMenuClosed(t, d, window)
	if d.arrangeCommandID != 0 || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("stale relationship menu wrote history")
	}

	clickCanvasEdgeWithModifiers(t, d, window, recorder, first, ui.Shift)
	rightClickPaintedContextEdge(t, d, window, recorder, second)
	assertEdges(second, first)
	clickCanvasMenuItem(t, window, "Remove selected relationships")
	awaitCanvasEdit(t, d, dispatch, window, "Unlink relationships complete.")
	checkCanvasRelationshipState(t, d, fixture.path, original, []service.RelationshipInfo{}, camera)
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("removing the selected relationships must add one history step")
	}
	clickCanvasRelationshipUndo(t, d, dispatch, window)
	checkCanvasRelationshipState(t, d, fixture.path, original, original.Relationships, camera)
}

func TestNativeCanvasSelectedCardContextMenuTrashesOnlyTheClickedCard(t *testing.T) {
	d, dispatch, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	testerClickAtWith(window, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	primary, cards := d.selectedID, slices.Clone(d.selectedCanvasIDs)
	if primary == 0 || len(cards) == 0 {
		t.Fatalf("fixture did not select both cards: primary=%d additional=%v", primary, cards)
	}
	clickedBox, clickedName := b, "b.png"
	if primary == fixture.ids[clickedName] {
		clickedBox, clickedName = a, "a.png"
	}
	window.RightClickAt(ui.Point{X: clickedBox.X + clickedBox.W/2, Y: clickedBox.Y + clickedBox.H/2})
	requireCanvasMenuItem(t, window, "Auto-arrange selection")
	requireCanvasMenuItem(t, window, "Show commands")
	if _, ok := window.AccessByRole(ui.RoleMenuItem, "Find in Assets"); ok {
		t.Fatal("selected-card menu inherited a singleton command")
	}
	if d.selectedID != primary || !slices.Equal(d.selectedCanvasIDs, cards) {
		t.Fatalf("right-click changed the selected card set: %d/%v, want %d/%v", d.selectedID, d.selectedCanvasIDs, primary, cards)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	clickCanvasMenuItem(t, window, "Move to trash")
	if d.trashConfirmation == nil || !window.HasText("Move 1 asset to trash?") {
		t.Fatalf("expected single-card confirmation: %q", window.Texts())
	}
	clickNativeBatchTrashControl(t, window, "Move to trash")
	awaitTrashLifecycle(t, d, dispatch, window, trashAssetsAction)
	api := &service.ImageService{}
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		shouldTrash := name == clickedName
		row, err := api.GetImage(fixture.path, fixture.ids[name])
		if err != nil || row == nil || row.Trashed != shouldTrash {
			t.Fatalf("%s: expected trashed=%t: %v, %v", name, shouldTrash, row, err)
		}
		_, err = os.Stat(filepath.Join(fixture.path, name))
		if (shouldTrash && !os.IsNotExist(err)) || (!shouldTrash && err != nil) {
			t.Fatalf("%s: unexpected source state: %v", name, err)
		}
	}
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("confirmed single-card Trash must add one history step")
	}
}

func TestNativeCanvasSelectedCardContextMenuArrangesTheSelection(t *testing.T) {
	d, dispatch, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	testerClickAtWith(window, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	api := &service.ImageService{}
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	original := mustAlignmentGeometry(t, api, fixture.path, ids)
	history := countNativeArrangeHistory(t, fixture.path)
	window.RightClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	clickCanvasMenuItem(t, window, "Auto-arrange selection")
	awaitCanvasEdit(t, d, dispatch, window, "Arrange selection complete.")
	actual := mustAlignmentGeometry(t, api, fixture.path, ids)
	if reflect.DeepEqual(original[:2], actual[:2]) || !reflect.DeepEqual(original[2], actual[2]) ||
		countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatalf("arrange must move only the selected cards and record one step: original=%+v actual=%+v", original, actual)
	}
}

func rightClickPaintedContextEdge(t *testing.T, d *Desktop, window *ui.Tester, recorder *canvasCurveRecorder, id int64) {
	t.Helper()
	window.Frame()
	curves := recorder.snapshot()
	for _, curve := range curves {
		if curve.EdgeID != strconv.FormatInt(id, 10) {
			continue
		}
		p := nativeBezierPoint(curve.Points, 0.5)
		if nearestCanvasEdge(curves, ui.Point{X: p.X, Y: p.Y}, d.workspace.Viewport.Zoom) == id {
			window.RightClickAt(ui.Point{X: p.X, Y: p.Y})
			window.Frame()
			return
		}
	}
	t.Fatalf("unable to right-click the painted relationship %d", id)
}

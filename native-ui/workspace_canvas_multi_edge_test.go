package nativeui

import (
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasShiftClickSelectsMultipleRelationshipsInInspectorOrder(t *testing.T) {
	fixture, camera := seedCanvasMultiEdgeFixture(t)
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	original := canvasRelationshipFixtureSnapshot(t, fixture.path)
	first, second := original.Relationships[0].ID, original.Relationships[1].ID
	initialHistory := countNativeArrangeHistory(t, fixture.path)
	assertSelection := func(ids ...int64) {
		t.Helper()
		if !slices.Equal(d.selectedCanvasEdges, ids) || d.selectedID != 0 || len(d.selectedCanvasIDs) != 0 {
			t.Fatalf("selected edges=%v image=%d other images=%v; want edges %v only", d.selectedCanvasEdges, d.selectedID, d.selectedCanvasIDs, ids)
		}
	}

	// A Shift edge click starts an edge selection, not a mixed node set.
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, ui.Shift)
	assertSelection(second)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, first, ui.Shift)
	assertSelection(second, first)
	if err := tester.Click("Inspector"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleHeading, "2 relationships"); !ok {
		t.Fatal("mounted details do not show the selected edge count")
	}
	firstButton := requirePageButton(t, tester, d, canvasPage, "Go to source asset a.png")
	secondButton := requirePageButton(t, tester, d, canvasPage, "Go to source asset b.png")
	if secondButton.Bounds.Y <= firstButton.Bounds.Y {
		t.Fatalf("relationship controls are not in persisted order: first=%+v second=%+v", firstButton, secondButton)
	}
	if d.canvasEdgeEditActionOnUI() != nil {
		t.Fatal("single-edge edit was exposed for multiple selected relationships")
	}
	for _, label := range []string{"Remove relationship from a.png to b.png", "Remove relationship from b.png to c.png"} {
		if button := requirePageButton(t, tester, d, canvasPage, label); button.Disabled {
			t.Fatalf("explicit per-edge removal was unavailable for %s", label)
		}
	}
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, ui.Shift)
	assertSelection(first)
	if d.canvasEdgeEditActionOnUI() == nil {
		t.Fatal("toggling an edge off did not restore the single-edge action")
	}
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, ui.Shift)
	assertSelection(first, second)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, 0)
	assertSelection(second)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, ui.Shift)
	assertSelection()

	clickCanvasEdgeWithModifiers(t, d, tester, recorder, first, 0)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, ui.Shift)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.canvasDrawers.inspectorVisible {
		t.Fatal("first Escape did not close the temporary Inspector")
	}
	assertSelection(first, second)
	tester.Key(0, ui.KeyEscape)
	assertSelection()
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, first, 0)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, ui.Shift)
	host := committedCanvasBounds(t, tester)
	tester.ClickAt(ui.Point{X: host.X + 5, Y: host.Y + host.H - 10})
	assertSelection()
	if d.workspace.Viewport != camera || !reflect.DeepEqual(original, canvasRelationshipFixtureSnapshot(t, fixture.path)) ||
		countNativeArrangeHistory(t, fixture.path) != initialHistory {
		t.Fatal("selection changed the camera, persistent graph, geometry, or history")
	}

	// The second Inspector row owns its own endpoint, not the first
	// relationship in the multi-selection or the most recent click.
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, 0)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, first, ui.Shift)
	assertSelection(second, first)
	if err := tester.Click("Inspector"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Go to derived asset c.png"); err != nil {
		t.Fatal(err)
	}
	requireCenteredRelationshipEndpoint(t, d, dispatcher, tester, original.Relationships[1].DerivedImageID, "c.png", camera.Zoom)
	if !reflect.DeepEqual(original, canvasRelationshipFixtureSnapshot(t, fixture.path)) ||
		countNativeArrangeHistory(t, fixture.path) != initialHistory {
		t.Fatal("Go from the second relationship changed the graph, geometry, or history")
	}

}

func clickCanvasEdgeWithModifiers(t *testing.T, d *Desktop, tester *ui.Tester, recorder *canvasCurveRecorder, id int64, mods ui.Modifiers) {
	t.Helper()
	tester.Frame()
	curves := recorder.snapshot()
	for _, curve := range curves {
		if curve.EdgeID != strconv.FormatInt(id, 10) {
			continue
		}
		point := nativeBezierPoint(curve.Points, 0.5)
		if nearestCanvasEdge(curves, ui.Point{X: point.X, Y: point.Y}, d.workspace.Viewport.Zoom) == id {
			testerClickAtWith(tester, mods, ui.Point{X: point.X, Y: point.Y})
			return
		}
	}
	t.Fatalf("unable to click the painted relationship %d", id)
}

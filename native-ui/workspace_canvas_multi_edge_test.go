package nativeui

import (
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasShiftClickSelectsMultipleRelationshipsWithoutEditing(t *testing.T) {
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
	if d.canvasEdgeEditActionOnUI() != nil {
		t.Fatal("single-edge edit was exposed for multiple selected relationships")
	}
	rightClickPaintedContextEdge(t, d, tester, recorder, second)
	reverse, available := tester.AccessByRole(ui.RoleMenuItem, "Reverse relationship")
	if !available || !reverse.Disabled {
		t.Fatal("multi-edge context menu offered a single-edge reversal")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	assertSelection(second, first)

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

	// Choose one edge explicitly before navigating to its endpoint.
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, 0)
	assertSelection(second)
	runWorkspaceCommand(t, d, tester, "go-to-derived")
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

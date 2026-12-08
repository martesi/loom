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
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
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
	tester.ClickAt(a.X+a.W/2, a.Y+a.H/2)
	clickCanvasEdgeWithModifiers(t, d, tester, second, ui.Shift)
	assertSelection(second)
	clickCanvasEdgeWithModifiers(t, d, tester, first, ui.Shift)
	assertSelection(second, first)
	if _, ok := tester.AccessByRole(ui.RoleHeading, "2 relationships"); !ok {
		t.Fatal("mounted details do not show the selected edge count")
	}
	texts := tester.Texts()
	aToB, bToC := slices.Index(texts, "a.png → b.png"), slices.Index(texts, "b.png → c.png")
	if aToB < 0 || bToC <= aToB {
		t.Fatalf("relationship details are not in persisted order: %q", texts)
	}
	for _, label := range []string{"Reverse relationship", "Unlink relationship"} {
		if button, ok := tester.AccessByRole(ui.RoleButton, label); ok && !button.Disabled {
			t.Fatalf("%s is unsafe with more than one selected edge", label)
		}
	}
	tester.Key(0, ui.KeyDelete)
	tester.Key(0, ui.KeyBackspace)
	if d.arrangeCommandID != 0 || d.trashConfirmation != nil {
		t.Fatal("multi-selection silently dispatched a single-edge mutation")
	}
	assertSelection(second, first)

	clickCanvasEdgeWithModifiers(t, d, tester, second, ui.Shift)
	assertSelection(first)
	if button, ok := tester.AccessByRole(ui.RoleButton, "Reverse relationship"); !ok || button.Disabled {
		t.Fatal("toggling an edge off did not restore the singleton controls")
	}
	clickCanvasEdgeWithModifiers(t, d, tester, second, ui.Shift)
	assertSelection(first, second)
	clickCanvasEdgeWithModifiers(t, d, tester, second, 0)
	assertSelection(second)
	clickCanvasEdgeWithModifiers(t, d, tester, second, ui.Shift)
	assertSelection()

	clickCanvasEdgeWithModifiers(t, d, tester, first, 0)
	clickCanvasEdgeWithModifiers(t, d, tester, second, ui.Shift)
	tester.Key(0, ui.KeyEscape)
	assertSelection()
	clickCanvasEdgeWithModifiers(t, d, tester, first, 0)
	clickCanvasEdgeWithModifiers(t, d, tester, second, ui.Shift)
	host := committedCanvasBounds(t, tester)
	tester.ClickAt(host.X+5, host.Y+host.H-10)
	assertSelection()
	if d.workspace.Viewport != camera || !reflect.DeepEqual(original, canvasRelationshipFixtureSnapshot(t, fixture.path)) ||
		countNativeArrangeHistory(t, fixture.path) != initialHistory {
		t.Fatal("selection changed the camera, persistent graph, geometry, or history")
	}
}

func clickCanvasEdgeWithModifiers(t *testing.T, d *Desktop, tester *ui.Tester, id int64, mods ui.Modifiers) {
	t.Helper()
	tester.Frame()
	curves := d.canvasDrawnCurveSnapshot()
	for _, curve := range curves {
		if curve.EdgeID != strconv.FormatInt(id, 10) {
			continue
		}
		point := nativeBezierPoint(curve.Points, 0.5)
		if nearestCanvasEdge(curves, ui.Point{X: point.X, Y: point.Y}, d.workspace.Viewport.Zoom) == id {
			tester.ClickAtWith(mods, point.X, point.Y)
			return
		}
	}
	t.Fatalf("unable to click the painted relationship %d", id)
}

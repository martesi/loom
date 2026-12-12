package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasKeyboardEdgeContextMenuReturnsExactFocus(t *testing.T) {
	fixture, _ := seedCanvasMultiEdgeFixture(t)
	desktop, dispatch, window := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	layout := canvasRelationshipFixtureSnapshot(t, fixture.path)
	first, second := layout.Relationships[0].ID, layout.Relationships[1].ID
	const firstLabel = "Relationship: a.png to b.png"
	const secondLabel = "Relationship: b.png to c.png"
	control, ok := window.AccessByRole(ui.RoleButton, firstLabel)
	if !ok {
		t.Fatalf("painted relationship has no keyboard control: %q", window.Texts())
	}
	focusedExactly := func(role ui.AccessRole, label string) bool {
		info, found := window.AccessByRole(role, label)
		return found && info.Focused
	}
	unfocused := *window.Image()
	unfocused.Pix = slices.Clone(unfocused.Pix)
	for range 35 {
		if focusedExactly(ui.RoleButton, firstLabel) {
			break
		}
		window.Key(0, ui.KeyTab)
	}
	window.Frame()
	if !focusedExactly(ui.RoleButton, firstLabel) || len(desktop.selectedCanvasEdges) != 0 {
		t.Fatalf("Tab should focus, not select, the exact edge: edges=%v texts=%q", desktop.selectedCanvasEdges, window.Texts())
	}
	focused := window.Image()
	changed := 0
	for y := int(control.Bounds.Y) - 2; y <= int(control.Bounds.Y+control.Bounds.H)+6; y++ {
		for x := int(control.Bounds.X) - 2; x <= int(control.Bounds.X+control.Bounds.W)+6; x++ {
			if focused.RGBAAt(x, y) != unfocused.RGBAAt(x, y) {
				changed++
			}
		}
	}
	if changed == 0 {
		t.Fatalf("the focused edge drew no visible focus ring at %+v in %v", control.Bounds, focused.Bounds())
	}
	assertMenu := func() {
		t.Helper()
		window.Frame()
		menu := desktop.canvasContextMenu
		if menu == nil || !menu.keyboardEdge || menu.target.kind != canvasContextEdge || menu.target.id != first ||
			!slices.Equal(desktop.selectedCanvasEdges, []int64{first}) {
			t.Fatalf("keyboard menu targeted a different edge: %#v; selection=%v", menu, desktop.selectedCanvasEdges)
		}
		requireCanvasMenuItem(t, window, "Reverse relationship")
		requireCanvasMenuItem(t, window, "Remove selected relationships")
	}
	window.Key(0, ui.KeyContextMenu)
	assertMenu()
	window.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, desktop, window)
	if !focusedExactly(ui.RoleButton, firstLabel) || focusedExactly(ui.RoleButton, secondLabel) {
		t.Fatal("Escape did not return focus to the exact edge")
	}

	window.Key(ui.Shift, ui.KeyF10)
	assertMenu()
	window.Key(0, ui.KeyHome)
	window.Key(0, ui.KeyDown)
	window.Key(0, ui.KeyEnter)
	awaitCanvasEdit(t, desktop, dispatch, window, "Unlink relationship complete.")
	assertCanvasMenuClosed(t, desktop, window)
	after := canvasRelationshipFixtureSnapshot(t, fixture.path)
	if len(after.Relationships) != 1 || after.Relationships[0].ID != second {
		t.Fatalf("keyboard remove changed the wrong relationships: %+v", after.Relationships)
	}
	if !focusedExactly(ui.RoleRegion, "Canvas viewport") || focusedExactly(ui.RoleButton, secondLabel) {
		t.Fatal("removing the focused edge did not fall back to the Canvas")
	}

	// The relationship control does not own pointer input at its anchor.
	other, ok := window.AccessByRole(ui.RoleButton, secondLabel)
	if !ok {
		t.Fatal("the surviving edge lost its keyboard control")
	}
	x, y := other.Bounds.X+other.Bounds.W/2, other.Bounds.Y+other.Bounds.H/2
	window.ClickAt(ui.Point{X: x, Y: y})
	window.Frame()
	if desktop.singleCanvasEdgeIDOnUI() != second || !focusedExactly(ui.RoleButton, secondLabel) {
		t.Fatalf("pointer hit did not select and focus the painted edge: %v", desktop.selectedCanvasEdges)
	}
	camera := desktop.workspace.Viewport
	window.PressButton(ui.Point{X: x, Y: y}, 1, 1)
	window.MoveTo(ui.Point{X: x + 30, Y: y + 15})
	window.ReleaseButton(ui.Point{X: x + 30, Y: y + 15}, 1)
	assertCanvasMenuClosed(t, desktop, window)
	if desktop.workspace.Viewport.X != camera.X+30 || desktop.workspace.Viewport.Y != camera.Y+15 {
		t.Fatal("the keyboard anchor intercepted right-drag panning")
	}
}

func TestNativeCanvasKeyboardMenuFallsBackWhenItsEdgeDisappears(t *testing.T) {
	fixture, _ := seedCanvasMultiEdgeFixture(t)
	desktop, dispatch, window := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	layout := canvasRelationshipFixtureSnapshot(t, fixture.path)
	first, second := layout.Relationships[0].ID, layout.Relationships[1].ID
	control, ok := window.AccessByRole(ui.RoleButton, "Relationship: a.png to b.png")
	if !ok {
		t.Fatal("missing relationship control")
	}
	// Pointer selection lands real focus on the painted edge. The shortcut
	// opens its keyboard menu before the independent command reconciles it.
	window.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
	window.Key(0, ui.KeyContextMenu)
	window.Frame()
	requireCanvasMenuItem(t, window, "Remove selected relationships")
	if menu := desktop.canvasContextMenu; menu == nil || !menu.keyboardEdge || menu.target.id != first {
		t.Fatalf("keyboard menu did not retain its original edge: %#v", menu)
	}
	desktop.runOnUI(func() {
		desktop.queueCanvasEditOnUI(canvasEditRequest{
			relationship: unlinkCanvasRelationship, edgeIDs: []int64{first}, revision: layout.Revision,
		})
	})
	awaitCanvasEdit(t, desktop, dispatch, window, "Unlink relationship complete.")
	assertCanvasMenuClosed(t, desktop, window)
	host, ok := window.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !ok || !host.Focused {
		t.Fatalf("removing the edge while its menu was open did not focus the Canvas: %+v", host)
	}
	after := canvasRelationshipFixtureSnapshot(t, fixture.path)
	if len(after.Relationships) != 1 || after.Relationships[0].ID != second {
		t.Fatalf("unexpected relationship mutation: %+v", after.Relationships)
	}
}

func TestCanvasKeyboardEdgeAnchorFindsClippedCurve(t *testing.T) {
	straight := [4]canvasDrawnPoint{{-4000, 50}, {-500, 50}, {-500, 50}, {3000, 50}}
	point, ok := canvasKeyboardEdgeAnchor(straight, 100, 100)
	if !ok || point != (ui.Point{X: 50, Y: 50}) {
		t.Fatalf("long visible crossing lost its keyboard anchor: %+v %v", point, ok)
	}
	curved := straight
	curved[0].Y, curved[1].Y, curved[2].Y, curved[3].Y = 20, 20, 90, 90
	point, ok = canvasKeyboardEdgeAnchor(curved, 100, 100)
	if !ok || !pointInsideCanvasRect(ui.Rect{W: 100, H: 100}, point) ||
		distanceFromCanvasCubicSquared(curved, point, 1, 16) > 1 {
		t.Fatalf("clipped cubic has no anchor on its visible path: %+v %v", point, ok)
	}
	for i := range straight {
		straight[i].Y = 1
	}
	point, ok = canvasKeyboardEdgeAnchor(straight, 100, 100)
	if !ok || point.Y != canvasKeyboardEdgeRadius {
		t.Fatalf("visible rim must keep its ring inside the viewport: %+v %v", point, ok)
	}
	for i := range straight {
		straight[i].Y = -20
	}
	if point, ok = canvasKeyboardEdgeAnchor(straight, 100, 100); ok {
		t.Fatalf("off-screen edge gained a keyboard stop: %+v", point)
	}
}

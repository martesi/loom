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
	focusedExactly := func(role ui.Role, label string) bool {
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
	window.ClickAt(x, y)
	window.Frame()
	if desktop.singleCanvasEdgeIDOnUI() != second || !focusedExactly(ui.RoleButton, secondLabel) {
		t.Fatalf("pointer hit did not select and focus the painted edge: %v", desktop.selectedCanvasEdges)
	}
	camera := desktop.workspace.Viewport
	window.PressButton(1, x, y)
	window.Move(x+30, y+15)
	window.ReleaseButton(1, x+30, y+15)
	assertCanvasMenuClosed(t, desktop, window)
	if desktop.workspace.Viewport.X != camera.X+30 || desktop.workspace.Viewport.Y != camera.Y+15 {
		t.Fatal("the keyboard anchor intercepted right-drag panning")
	}
}

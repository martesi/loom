package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasDrawersOverlayAndResizeWithoutReflow(t *testing.T) {
	d, _, tester, _ := openCanvasPointerFixture(t)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	viewport := d.workspace.Viewport
	panel := func(label string) ui.Rect {
		t.Helper()
		hash, ok := tester.AccessByRole(ui.RoleRegion, label)
		if !ok {
			t.Fatalf("missing %q: %q", label, tester.Texts())
		}
		return hash.Bounds
	}
	canvas := panel("Canvas viewport")
	toggle := func(key ui.Key) {
		t.Helper()
		tester.Advance(time.Second)
		tester.Key(ui.Cmd, key)
		tester.Frame()
		if got := panel("Canvas viewport"); got != canvas || d.workspace.Viewport != viewport {
			t.Fatalf("drawer changed Canvas bounds or camera: %+v vs %+v", got, canvas)
		}
	}
	toggle(ui.KeyB)
	left := panel("Assets drawer")
	if left.X < 11 || left.X > 14 || left.Y < 11 || left.Y > 14 || left.W < 318 || left.W > 320 {
		t.Fatalf("wrong left drawer inset/width: %+v", left)
	}
	toggle(ui.KeyI)
	right := panel("Inspector drawer")
	if right.X+right.W < 1185 || right.X+right.W > 1189 || right.W != left.W {
		t.Fatalf("wrong right drawer inset/width: %+v", right)
	}
	if !tester.HasText("Select an asset to inspect.") {
		t.Fatal("empty Inspector could not open")
	}
	grip, ok := tester.AccessByRole(ui.RoleSeparator, "Resize Assets shelf")
	if !ok {
		t.Fatal("Assets drawer has no resize edge")
	}
	x, y := grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x + 48, Y: y})
	tester.Release(ui.Point{X: x + 48, Y: y})
	tester.Frame()
	if resized := panel("Assets drawer"); resized.W <= left.W || panel("Canvas viewport") != canvas || d.workspace.Viewport != viewport {
		t.Fatalf("pointer did not resize only the drawer: %+v -> %+v", left, resized)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Frame()
	if end := panel("Assets drawer"); end.W < 478 || end.W > 480 {
		t.Fatalf("End did not set 480 px drawer maximum: %+v", end)
	}
	tester.Key(0, ui.KeyHome)
	tester.Frame()
	if home := panel("Assets drawer"); home.W < 238 || home.W > 240 {
		t.Fatalf("Home did not set 240 px drawer minimum: %+v", home)
	}
	tester.Resize(float32(680), float32(480))
	tester.Frame()
	canvas = panel("Canvas viewport")
	// The responsive breakpoint affects open actions, not existing drawers.
	// Resizing with both shown leaves both mounted and their pin state intact.
	panel("Assets drawer")
	panel("Inspector drawer")
	toggle(ui.KeyB)
	panel("Inspector drawer")
	toggle(ui.KeyB)
	if _, visible := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); visible {
		t.Fatal("opening Assets at narrow width did not close Inspector")
	}
	if narrow := panel("Assets drawer"); narrow.W < 478 || narrow.W > 480 {
		t.Fatalf("wrong narrow drawer width: %+v", narrow)
	}
	toggle(ui.KeyI)
	if _, visible := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); visible {
		t.Fatal("opening Inspector at narrow width did not close Assets")
	}
	if _, visible := tester.AccessByRole(ui.RoleDialog, "Inspector"); visible {
		t.Fatal("narrow window opened a modal instead of Wails-style Inspector overlay")
	}
}

func TestNativeCanvasDrawerHeadersPinAndCollapse(t *testing.T) {
	d, _, tester, _ := openCanvasPointerFixture(t)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Pin Assets drawer")
	if !d.canvasDrawers.assetsPinned {
		t.Fatal("Assets drawer pin did not persist")
	}
	clickDrawerPaletteControl(t, tester, "Unpin Assets drawer")
	if d.canvasDrawers.assetsPinned || !d.canvasDrawers.assetsOpen {
		t.Fatal("unpin changed visibility or did not persist")
	}
	clickDrawerPaletteControl(t, tester, "Collapse Assets shelf")
	if d.canvasDrawers.assetsVisible {
		t.Fatal("collapse did not hide the Assets drawer")
	}
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Pin Inspector drawer")
	if !d.canvasDrawers.inspectorPinned {
		t.Fatal("Inspector drawer pin did not persist")
	}
	clickDrawerPaletteControl(t, tester, "Collapse Inspector shelf")
	if d.canvasDrawers.inspectorVisible || !d.canvasDrawers.inspectorPinned {
		t.Fatal("collapse changed the pin or left Inspector visible")
	}
}

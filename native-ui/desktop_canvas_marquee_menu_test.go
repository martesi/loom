package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasMarqueeMenuUsesOnlyItsTransparentGap(t *testing.T) {
	desktop, _, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	if a.X+a.W >= b.X {
		t.Fatalf("fixture has no gap between the first two cards: a=%+v b=%+v", a, b)
	}
	x, y := (a.X+a.W+b.X)/2, a.Y+a.H/2
	window.Press(a.X-8, a.Y+a.H/2)
	window.Move(b.X+b.W/2, b.Y+b.H/2+12)
	window.Release(b.X+b.W/2, b.Y+b.H/2+12)
	canvasPointerCard(t, window, fixture, "a.png", true)
	canvasPointerCard(t, window, fixture, "b.png", true)
	canvasPointerCard(t, window, fixture, "c.png", false)

	window.RightClickAt(x, y)
	window.Frame()
	if menu := desktop.canvasContextMenu; menu == nil || menu.target.kind != canvasContextSelection || menu.target.id != 0 {
		t.Fatalf("marquee gap did not open a selection menu: %#v; texts=%q", menu, window.Texts())
	}
	requireCanvasMenuItem(t, window, "Auto-arrange selection")
	if _, ok := window.AccessByRole(ui.RoleMenuItem, "Move to trash"); ok {
		t.Fatal("blank gap offered clicked-card Trash")
	}
	window.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, desktop, window)

	camera := desktop.workspace.Viewport
	window.PressButton(1, x, y)
	window.Move(x+30, y+20)
	window.ReleaseButton(1, x+30, y+20)
	assertCanvasMenuClosed(t, desktop, window)
	if desktop.workspace.Viewport.X != camera.X+30 || desktop.workspace.Viewport.Y != camera.Y+20 {
		t.Fatalf("right drag through the group did not pan: before=%+v after=%+v", camera, desktop.workspace.Viewport)
	}
	a = canvasPointerCard(t, window, fixture, "a.png", true)
	b = canvasPointerCard(t, window, fixture, "b.png", true)
	x, y = (a.X+a.W+b.X)/2, a.Y+a.H/2
	window.RightClickAt(x, y)
	requireCanvasMenuItem(t, window, "Auto-arrange selection")
	window.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, desktop, window)
	window.RightClickAt(x, max(a.Y+a.H, b.Y+b.H)+20)
	requireCanvasMenuItem(t, window, "Select all")
	window.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, desktop, window)

	window.RightClickAt(b.X+b.W/2, b.Y+b.H/2)
	requireCanvasMenuItem(t, window, "Move to trash")
	if menu := desktop.canvasContextMenu; menu == nil || menu.target.id != fixture.ids["b.png"] {
		t.Fatalf("card in a marquee group lost its exact Trash target: %#v", menu)
	}
	window.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, desktop, window)

	window.ClickAt(a.X+a.W/2, a.Y+a.H/2)
	window.ClickAtWith(ui.Shift, b.X+b.W/2, b.Y+b.H/2)
	canvasPointerCard(t, window, fixture, "a.png", true)
	canvasPointerCard(t, window, fixture, "b.png", true)
	window.RightClickAt(x, y)
	window.Frame()
	if menu := desktop.canvasContextMenu; menu == nil || menu.target.kind != canvasContextPane {
		t.Fatalf("Shift-click set captured a blank gap: %#v; texts=%q", menu, window.Texts())
	}
	requireCanvasMenuItem(t, window, "Select all")
}

func TestNativeCanvasMarqueeMenuDoesNotReturnAfterModeRoundTrip(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	desktop, dispatch, window := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	window.Press(a.X-8, a.Y+a.H/2)
	window.Move(b.X+b.W/2, b.Y+b.H/2+12)
	window.Release(b.X+b.W/2, b.Y+b.H/2+12)
	assertGapMenu := func(want canvasContextKind) {
		t.Helper()
		left := canvasPointerCard(t, window, fixture, "a.png", true)
		right := canvasPointerCard(t, window, fixture, "b.png", true)
		if left.X > right.X {
			left, right = right, left
		}
		if left.X+left.W >= right.X {
			t.Fatalf("linked cards do not leave a horizontal gap: left=%+v right=%+v", left, right)
		}
		// Choose the top of the transparent group, away from the curve.
		window.RightClickAt((left.X+left.W+right.X)/2, min(left.Y, right.Y)+4)
		window.Frame()
		menu := desktop.canvasContextMenu
		if menu == nil || menu.target.kind != want || menu.target.id != 0 {
			t.Fatalf("mode-roundtrip gap: want kind %d, got %#v; texts=%q", want, menu, window.Texts())
		}
		window.Key(0, ui.KeyEscape)
		assertCanvasMenuClosed(t, desktop, window)
	}
	assertGapMenu(canvasContextSelection)
	for _, target := range []string{"view", "edit"} {
		clickNativeCanvasMode(t, desktop, dispatch, window, target)
		if desktop.workspace.Mode != target {
			t.Fatalf("mode switch to %q did not complete: %q", target, desktop.modeStatus)
		}
	}
	assertGapMenu(canvasContextPane)
}

func TestNativeCanvasContextMenuIgnoresGroupWhileAssetsOwnSelection(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	tester.SetSize(1200, 800)
	tester.Frame()
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	c := canvasPointerCard(t, tester, fixture, "c.png", false)
	x0, y0 := b.X-8, b.Y+b.H/2
	x1, y1 := c.X+c.W/2, c.Y+c.H/2+12
	tester.Press(x0, y0)
	tester.Move(x1, y1)
	tester.Release(x1, y1)
	canvasPointerCard(t, tester, fixture, "b.png", true)
	canvasPointerCard(t, tester, fixture, "c.png", true)
	x, y := (b.X+b.W+c.X)/2, b.Y+b.H/2
	tester.RightClickAt(x, y)
	requireCanvasMenuItem(t, tester, "Auto-arrange selection")
	tester.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, d, tester)

	openCatalogDrawer(t, tester)
	assetID := fixture.ids["a.png"]
	assetLabel := assetListItemLabel(assetID, "a.png")
	clickDrawerPaletteControl(t, tester, assetLabel)
	if !d.canvasSelectionUsesAssetsOnUI() || d.canvasMarquee == nil {
		t.Fatal("fixture must keep the remembered Canvas group while Assets owns selection")
	}
	tester.RightClickAt(x, y)
	tester.Frame()
	if menu := d.canvasContextMenu; menu == nil || menu.target.kind != canvasContextPane {
		t.Fatalf("empty Canvas gap opened the wrong menu: %+v", menu)
	}
	requireCanvasMenuItem(t, tester, "Select all")
	requireCanvasMenuItem(t, tester, "Auto-arrange Canvas")
	if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Auto-arrange selection"); ok {
		t.Fatal("the pane menu offered to arrange the remembered Canvas group")
	}
	if !d.canvasSelectionUsesAssetsOnUI() || d.canvasMarquee == nil {
		t.Fatal("opening the Canvas pane menu changed ownership or forgot the Canvas group")
	}
	tester.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, d, tester)

	tester.RightClickAt(c.X+c.W/2, c.Y+c.H/2)
	tester.Frame()
	cardID := fixture.ids["c.png"]
	if menu := d.canvasContextMenu; menu == nil || menu.target != (canvasContextTarget{kind: canvasContextCard, id: cardID}) {
		t.Fatalf("right-click on a remembered group member did not target the actual card: %+v", menu)
	}
	requireCanvasMenuItem(t, tester, "Move to trash")
	if d.canvasSelectionUsesAssetsOnUI() || d.selectedID != cardID {
		t.Fatal("the clicked card did not become the Canvas selection")
	}
	tester.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, d, tester)
	if row, ok := tester.AccessByRole(ui.RoleButton, assetLabel); !ok || !row.Checked {
		t.Fatal("the Canvas card menu changed the remembered Assets selection")
	}
}

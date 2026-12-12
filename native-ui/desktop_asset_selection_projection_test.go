package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasDoesNotShowRememberedSelectionWhileAssetsOwnIt(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(680), float32(480))
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	canvasPointerCard(t, tester, fixture, "a.png", true)

	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, d, dispatcher, tester)
	if d.inspector.scope.ids[0] != b || d.drawerAssetsVisibleOnUI() || d.selectedID != a {
		t.Fatal("fixture must show Assets B in the Inspector with Canvas A remembered")
	}
	canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.canvasDrawers.inspectorVisible || d.selectedID != a {
		t.Fatal("closing the Inspector changed the remembered Canvas selection")
	}
	canvasPointerCard(t, tester, fixture, "a.png", false)

	clickCanvasAsset(t, tester, d, a, "a.png")
	canvasPointerCard(t, tester, fixture, "a.png", true)
}

func TestNativeCanvasSelectionProjectionFollowsVisibleAssetsOwner(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	openCatalogDrawer(t, tester)
	canvasPointerCard(t, tester, fixture, "a.png", true)

	// The reference switches surface on a primary click in the drawer body,
	// even when that click does not select any rows.
	clickDrawerPaletteControl(t, tester, "Filters")
	if !d.canvasSelectionUsesAssetsOnUI() || len(d.canvasDrawers.assetsSelection) != 0 || d.selectedID != a {
		t.Fatal("the Filters button did not take Assets ownership without changing Canvas A")
	}
	canvasPointerCard(t, tester, fixture, "a.png", false)

	clickDrawerPaletteControl(t, tester, "Filters")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, d, dispatcher, tester)
	if !d.drawerAssetsVisibleOnUI() || len(d.inspector.scope.ids) != 1 || d.inspector.scope.ids[0] != b || d.selectedID != a {
		t.Fatal("the visible drawer did not show Assets B in Inspector with Canvas A remembered")
	}
	canvasPointerCard(t, tester, fixture, "a.png", false)

	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if !d.canvasSelectionUsesAssetsOnUI() || d.selectedID != a {
		t.Fatal("closing the drawers changed the active selection surface")
	}
	canvasPointerCard(t, tester, fixture, "a.png", false)
	clickCanvasAsset(t, tester, d, a, "a.png")
	canvasPointerCard(t, tester, fixture, "a.png", true)
}

func TestNativeCanvasAssetsOwnerDisablesInvisibleResizeGrip(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	clickCanvasAsset(t, tester, d, fixture.ids["c.png"], "c.png")
	card := canvasPointerCard(t, tester, fixture, "c.png", true)
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["b.png"], "b.png"))
	if !d.canvasSelectionUsesAssetsOnUI() || d.selectedID != fixture.ids["c.png"] {
		t.Fatal("fixture did not establish Assets ownership with remembered Canvas C")
	}
	canvasPointerCard(t, tester, fixture, "c.png", false)
	// The bottom-right grip projects outside the card at 100% zoom. This point
	// is Canvas background while Assets owns selection, not a resize target.
	tester.Press(ui.Point{X: card.X + card.W + 2, Y: card.Y + card.H + 2}, 0)
	if d.canvasPointer.scope.workspace == nil || d.canvasSelectionUsesAssetsOnUI() {
		t.Fatalf("pointer did not reach Canvas background: card=%+v", card)
	}
	if d.canvasPointer.resize != nil {
		tester.CancelPress()
		t.Fatalf("invisible resize grip captured the pointer: card=%+v", card)
	}
	tester.CancelPress()

	clickCanvasAsset(t, tester, d, fixture.ids["c.png"], "c.png")
	canvasPointerCard(t, tester, fixture, "c.png", true)
	tester.Press(ui.Point{X: card.X + card.W + 2, Y: card.Y + card.H + 2}, 0)
	if d.canvasPointer.resize == nil {
		t.Fatal("visible resize grip did not capture the pointer after Canvas reacquired selection")
	}
	tester.CancelPress()
}

func TestNativeCanvasAssetsOwnerDisablesHiddenMarqueeMotion(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	c := canvasPointerCard(t, tester, fixture, "c.png", false)
	x0, y0 := b.X-8, b.Y+b.H/2
	x1, y1 := c.X+c.W/2, c.Y+c.H/2+12
	tester.Press(ui.Point{X: x0, Y: y0}, 0)
	tester.MoveTo(ui.Point{X: x1, Y: y1})
	tester.Release(ui.Point{X: x1, Y: y1})
	canvasPointerCard(t, tester, fixture, "b.png", true)
	canvasPointerCard(t, tester, fixture, "c.png", true)
	if d.canvasMarquee == nil {
		t.Fatal("fixture must retain the Canvas marquee")
	}
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
	if !d.canvasSelectionUsesAssetsOnUI() {
		t.Fatal("fixture must have Assets ownership")
	}
	canvasPointerCard(t, tester, fixture, "b.png", false)
	canvasPointerCard(t, tester, fixture, "c.png", false)
	x, y := (b.X+b.W+c.X)/2, b.Y+b.H/2
	tester.Press(ui.Point{X: x, Y: y}, 0)
	if d.canvasPointer.scope.workspace == nil || d.canvasSelectionUsesAssetsOnUI() {
		t.Fatalf("pointer did not reach Canvas background: B=%+v C=%+v", b, c)
	}
	if d.canvasPointer.group {
		tester.CancelPress()
		t.Fatal("invisible remembered marquee group captured the pointer")
	}
	tester.CancelPress()

	// Reacquire Assets ownership after the canceled Canvas press; only
	// the card deliberately grabbed on Canvas can move the next time.
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
	if !d.canvasSelectionUsesAssetsOnUI() {
		t.Fatal("fixture did not return to Assets ownership")
	}
	x, y = c.X+c.W/2, c.Y+c.H/2
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x + 8, Y: y + 4})
	tester.MoveTo(ui.Point{X: x + 24, Y: y + 12})
	defer tester.CancelPress()
	if d.canvasPointer.move == nil {
		t.Fatal("pointer did not start dragging Canvas C")
	}
	if len(d.canvasPointer.move.ids) != 1 {
		t.Fatalf("drag of one visible Canvas card moved the hidden group: %v", d.canvasPointer.move.ids)
	}
	if _, ok := d.canvasPointer.move.ids[fixture.ids["c.png"]]; !ok {
		t.Fatal("drag did not move Canvas C")
	}
}

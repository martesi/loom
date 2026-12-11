package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativePaletteCentersPlacedAssetWithoutOpeningAssets(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	before := d.workspace.Viewport
	host := committedCanvasBounds(t, tester)
	initial := canvasPointerCard(t, tester, fixture, "b.png", false)
	if nativePointMatches(canvasDrawnPoint{X: initial.X + initial.W/2, Y: initial.Y + initial.H/2},
		canvasDrawnPoint{X: host.X + host.W/2, Y: host.Y + host.H/2}) {
		t.Fatal("palette fixture starts with the target already centered")
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	tester.Type("@b.png")
	awaitPaletteAssets(t, d, tester, dispatcher)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.palette.Open || d.page != canvasPage || d.canvasDrawers.assetsVisible || d.selectedID != fixture.ids["b.png"] {
		t.Fatalf("placed palette action: open=%t page=%d shelf=%t selection=%d", d.palette.Open, d.page, d.canvasDrawers.assetsVisible, d.selectedID)
	}
	centered := canvasPointerCard(t, tester, fixture, "b.png", true)
	if !nativePointMatches(canvasDrawnPoint{X: centered.X + centered.W/2, Y: centered.Y + centered.H/2},
		canvasDrawnPoint{X: host.X + host.W/2, Y: host.Y + host.H/2}) || d.workspace.Viewport.Zoom != before.Zoom {
		t.Fatalf("palette result did not center the existing Canvas card at the same zoom: card=%+v host=%+v zoom=%f", centered, host, d.workspace.Viewport.Zoom)
	}
}

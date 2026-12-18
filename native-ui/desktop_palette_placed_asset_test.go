package nativeui

import (
	"testing"
)

func TestNativePaletteCentersPlacedAssetWithoutOpeningAssets(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	before := d.workspace.Viewport
	host := committedCanvasBounds(t, tester)
	initial := canvasPointerCard(t, tester, fixture, "b.png", false)
	if nativePointMatches(canvasDrawnPoint{X: initial.X + initial.W/2, Y: initial.Y + initial.H/2},
		canvasDrawnPoint{X: host.X + host.W/2, Y: host.Y + host.H/2}) {
		t.Fatal("palette fixture starts with the target already centered")
	}
	runInTestWorkspace(t, d, tester, func() { d.navigateWorkspaceAssetOnUI(fixture.ids["b.png"]) })
	if d.page != canvasPage || d.canvasDrawers.assetsVisible || d.selectedID != fixture.ids["b.png"] {
		t.Fatalf("placed asset navigation: page=%d shelf=%t selection=%d", d.page, d.canvasDrawers.assetsVisible, d.selectedID)
	}
	centered := canvasPointerCard(t, tester, fixture, "b.png", true)
	if !nativePointMatches(canvasDrawnPoint{X: centered.X + centered.W/2, Y: centered.Y + centered.H/2},
		canvasDrawnPoint{X: host.X + host.W/2, Y: host.Y + host.H/2}) || d.workspace.Viewport.Zoom != before.Zoom {
		t.Fatalf("palette result did not center the existing Canvas card at the same zoom: card=%+v host=%+v zoom=%f", centered, host, d.workspace.Viewport.Zoom)
	}
}

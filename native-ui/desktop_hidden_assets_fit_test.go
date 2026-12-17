package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeFitSelectionRequiresTheActiveCanvasSelection(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(680), float32(480))
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	closeCatalogDrawer(t, tester)
	if d.drawerAssetsVisibleOnUI() || !d.canvasSelectionUsesAssetsOnUI() ||
		d.selectedID != a || len(d.canvasDrawers.assetsSelection) != 1 || d.canvasDrawers.assetsSelection[0] != b {
		t.Fatal("expected hidden Assets selection and remembered Canvas selection")
	}

	expectWorkspaceActionAvailability(t, d, tester, "Fit selection", false)

	before := d.workspace.Viewport
	tester.Key(ui.Shift, ui.Key2)
	tester.Frame()
	if d.cameraCommandID != 0 || d.workspace.Viewport != before {
		t.Fatalf("Shift+2 changed the camera with Assets active: before=%+v after=%+v", before, d.workspace.Viewport)
	}

	clickCanvasAsset(t, tester, d, a, "a.png")
	tester.Key(ui.Shift, ui.Key2)
	tester.Frame()
	if d.cameraCommandID == 0 || d.workspace.Viewport == before {
		t.Fatal("Shift+2 did not fit the selected Canvas item after Canvas regained selection")
	}
}

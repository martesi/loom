package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeFitSelectionRequiresTheActiveCanvasSelection(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(680), float32(480))
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, d, dispatcher, tester)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.canvasDrawers.inspectorVisible || !d.canvasSelectionUsesAssetsOnUI() ||
		d.selectedID != a || len(d.canvasDrawers.assetsSelection) != 1 || d.canvasDrawers.assetsSelection[0] != b {
		t.Fatal("expected hidden Assets selection and remembered Canvas selection")
	}

	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("fit selection")
	tester.Frame()
	if item, exists := tester.AccessByRole(ui.RoleListItem, "Fit selection"); exists {
		t.Fatalf("the palette offered Fit Selection for a remembered Canvas item: %+v", item)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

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

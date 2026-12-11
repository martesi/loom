package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasDoesNotShowRememberedSelectionWhileAssetsOwnIt(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	tester.SetSize(680, 480)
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

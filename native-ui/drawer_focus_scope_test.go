package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeDrawerOrdinaryBrowseClickOwnsSelection(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	canvasID := fixture.ids["c.png"]
	clickCanvasAsset(t, tester, d, canvasID, "c.png")
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if _, legacyPin := tester.AccessNamed("Pin Assets drawer"); legacyPin {
		clickDrawerPaletteControl(t, tester, "Pin Assets drawer")
	}
	if d.drawerOwnsAssetSelectionOnUI() {
		t.Fatal("drawer header changed the active selection surface")
	}
	if err := tester.RightClick(assetListItemLabel(fixture.ids["a.png"], "a.png")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if d.drawerOwnsAssetSelectionOnUI() || d.selectedID != canvasID {
		t.Fatal("right click changed selection ownership")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		clickDrawerPaletteControl(t, tester, "Filter assets")
	} else {
		clickDrawerPaletteControl(t, tester, "Filters")
	}
	if _, floating := tester.AccessByRole(ui.RoleDialog, "Asset filters"); floating {
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
	}
	if !d.drawerOwnsAssetSelectionOnUI() || d.selectedID != canvasID || len(d.canvasDrawers.assetsSelection) != 0 {
		t.Fatal("ordinary Assets browse click did not own the surface before selection")
	}
	runWorkspaceCommand(t, d, tester, "select-all")
	if len(d.canvasDrawers.assetsSelection) != len(fixture.ids) || d.selectedID != canvasID || len(d.selectedCanvasIDs) != 0 {
		t.Fatalf("palette selection crossed the Canvas boundary: Assets=%v Canvas=%d/%v",
			d.canvasDrawers.assetsSelection, d.selectedID, d.selectedCanvasIDs)
	}
	card := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	canvasPointerCard(t, tester, fixture, "c.png", true)
	if d.drawerOwnsAssetSelectionOnUI() || len(d.canvasDrawers.assetsSelection) != len(fixture.ids) {
		t.Fatal("clicking the Canvas did not restore its ownership and retain the independent Assets IDs")
	}
}

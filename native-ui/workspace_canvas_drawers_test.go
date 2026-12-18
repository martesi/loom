package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeAssetsCommandsKeepCanvasAndIndependentSelection(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	canvasID, assetID := fixture.ids["c.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, canvasID, "c.png")
	host, camera := committedCanvasBounds(t, tester), d.workspace.Viewport
	runWorkspaceCommand(t, d, tester, "open-assets")
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(assetID, "b.png"))
	runWorkspaceCommand(t, d, tester, "close-assets")
	if d.drawerAssetsVisibleOnUI() || !tester.Focused("Assets") || !d.canvasSelectionUsesAssetsOnUI() {
		t.Fatal("Close Assets did not restore its trigger and retain selection ownership")
	}
	runWorkspaceCommand(t, d, tester, "open-assets")
	row, mounted := tester.AccessNamed(assetListItemLabel(assetID, "b.png"))
	if !d.drawerAssetsVisibleOnUI() || !mounted || !row.Checked || d.selectedID != canvasID ||
		d.workspace.Viewport != camera || committedCanvasBounds(t, tester) != host {
		t.Fatal("Open/Close Assets moved Canvas or lost either selection")
	}
}

func TestNativeOpenAssetsShortcutExitsFocusAndLatchesDrawer(t *testing.T) {
	d, _, tester, _ := openCanvasPointerFixture(t)
	press := func(key ui.Key) {
		t.Helper()
		tester.Advance(time.Second)
		tester.Key(ui.Cmd, key)
		tester.Frame()
	}
	for _, alreadyOpen := range []bool{false, true} {
		if alreadyOpen {
			openCatalogDrawer(t, tester)
		}
		press(ui.KeyBackslash)
		if !d.focusCanvas || d.drawerAssetsVisibleOnUI() {
			t.Fatal("Focus Canvas did not hide Assets")
		}
		press(ui.KeyB)
		if d.focusCanvas || !d.drawerAssetsVisibleOnUI() || !d.canvasDrawers.keepsAssetsOpen() {
			t.Fatal("Open Assets did not exit Focus and latch the drawer")
		}
		press(ui.KeyB)
		if !d.drawerAssetsVisibleOnUI() {
			t.Fatal("Open Assets toggled an already-open drawer closed")
		}
		closeCatalogDrawer(t, tester)
	}
}

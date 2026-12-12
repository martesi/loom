package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeFocusCanvasKeepsAssetsSelectionOwner(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	a, b, c := fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	canvasPointerCard(t, tester, fixture, "a.png", false)
	view := d.workspace.Viewport

	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	if !d.focusCanvas || d.drawerAssetsVisibleOnUI() || !tester.Focused("Canvas viewport") ||
		!d.canvasSelectionUsesAssetsOnUI() || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) || d.selectedID != a {
		t.Fatal("Focus did not preserve Assets selection independently of Canvas keyboard focus")
	}
	canvasPointerCard(t, tester, fixture, "a.png", false)

	tester.Key(ui.Shift, ui.Key2)
	tester.Frame()
	if d.workspace.Viewport != view {
		t.Fatal("Fit Selection moved the camera to a remembered Canvas selection")
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	if len(d.canvasDrawers.assetsSelection) != len(fixture.ids) || d.selectedID != a || len(d.selectedCanvasIDs) != 0 {
		t.Fatal("Select All did not select on the retained Assets surface")
	}
	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	if d.focusCanvas || !d.drawerAssetsVisibleOnUI() || len(d.canvasDrawers.assetsSelection) != len(fixture.ids) {
		t.Fatal("leaving Focus lost the Assets drawer or its selection")
	}

	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	clickCanvasAsset(t, tester, d, c, "c.png")
	tester.Frame()
	if !d.focusCanvas || d.canvasSelectionUsesAssetsOnUI() || d.selectedID != c {
		t.Fatal("a deliberate Canvas click did not restore Canvas ownership")
	}
	canvasPointerCard(t, tester, fixture, "c.png", true)
}

func TestNativeFocusCanvasClipboardUsesRetainedAssets(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = t.TempDir()
	})
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyC)
	awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
	paths, err := clipboard.ReadFiles()
	if err != nil || len(paths) != 1 || filepath.Base(paths[0]) != "b.png" {
		t.Fatalf("Copy selected the wrong file in Focus: %v (%v)", paths, err)
	}
	source, err := os.ReadFile(filepath.Join(fixture.path, "b.png"))
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile(paths[0])
	if err != nil || !bytes.Equal(source, copied) {
		t.Fatalf("Copy did not preserve the selected Assets media: %v", err)
	}

	view := d.workspace.Viewport
	tester.Key(ui.Cmd, ui.KeyV)
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.loading }, nil, "paste to focused Assets")
	tester.Frame()
	selection := d.canvasDrawers.assetsSelection
	if !d.focusCanvas || d.drawerAssetsVisibleOnUI() || len(selection) != 1 || selection[0] == b || d.selectedID != a || d.workspace.Viewport != view {
		t.Fatal("Paste did not keep Focus, camera, and the retained Assets surface")
	}
	pasted, err := (&service.ImageService{}).GetImage(fixture.path, selection[0])
	if err != nil || pasted == nil || pasted.Placed {
		t.Fatalf("Paste placed a file on the remembered Canvas instead of Assets: %+v (%v)", pasted, err)
	}
}

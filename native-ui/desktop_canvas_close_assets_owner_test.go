package nativeui

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCloseAssetsKeepsSelectionOwner(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = t.TempDir()
	})
	tester.Resize(float32(1200), float32(800))
	tester.Frame()

	a, b, c := fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	canvasPointerCard(t, tester, fixture, "a.png", false)

	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if d.focusCanvas || d.drawerAssetsVisibleOnUI() || !tester.Focused("Canvas viewport") ||
		!d.canvasSelectionUsesAssetsOnUI() || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) || d.selectedID != a {
		t.Fatal("closing Assets reactivated the remembered Canvas selection")
	}
	canvasPointerCard(t, tester, fixture, "a.png", false)

	// A closed drawer still owns Copy and Select All, but must not handle
	// destructive shortcuts that require a visible Assets surface.
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatal("Delete opened a Trash action from the closed drawer")
	}
	tester.Key(ui.Cmd, ui.KeyC)
	awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
	paths, err := clipboard.ReadFiles()
	if err != nil || len(paths) != 1 || filepath.Base(paths[0]) != "b.png" {
		t.Fatalf("Copy did not use the retained Assets selection: %v (%v)", paths, err)
	}

	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	closedDuringRead := false
	clipboard.onRead = func() {
		d.runOnUI(func() {
			// TODO(mygo 1.0): setCanvasDrawerOpenOnUI reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			closedDuringRead = d.setCanvasDrawerOpenOnUI(false, false)
		})
	}
	generation := d.generation
	tester.Key(ui.Cmd, ui.KeyV)
	tester.Frame()
	if !closedDuringRead || !d.canvasSelectionUsesAssetsOnUI() || d.generation != generation || d.loading {
		t.Fatal("closing Assets during a clipboard read did not cancel the stale Paste")
	}
	clipboard.onRead = nil
	tester.Key(ui.Cmd, ui.KeyV)
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.loading }, nil, "paste to retained Assets")
	tester.Frame()
	selection := d.canvasDrawers.assetsSelection
	if d.drawerAssetsVisibleOnUI() || len(selection) != 1 || selection[0] == b || d.selectedID != a {
		t.Fatal("Paste did not retain the closed Assets surface")
	}
	pasted, err := (&service.ImageService{}).GetImage(fixture.path, selection[0])
	if err != nil || pasted == nil || pasted.Placed {
		t.Fatalf("Paste placed a file on the remembered Canvas instead of Assets: %+v (%v)", pasted, err)
	}

	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	if len(d.canvasDrawers.assetsSelection) != len(fixture.ids)+1 || d.selectedID != a || len(d.selectedCanvasIDs) != 0 {
		t.Fatal("Select All used the remembered Canvas instead of Assets")
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if !d.drawerAssetsVisibleOnUI() || len(d.canvasDrawers.assetsSelection) != len(fixture.ids)+1 {
		t.Fatal("reopening Assets lost its selection")
	}

	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	clickCanvasAsset(t, tester, d, c, "c.png")
	if d.canvasSelectionUsesAssetsOnUI() || d.selectedID != c {
		t.Fatal("a deliberate Canvas click did not reacquire selection")
	}
	canvasPointerCard(t, tester, fixture, "c.png", true)
}

func TestNativeCloseAssetsKeepsOpenInspectorSelection(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	if !d.inspectorUsesAssetsSelectionOnUI() || !slices.Equal(d.inspectorScopeOnUI().ids, []int64{b}) {
		t.Fatal("open Inspector did not read the selected Assets row")
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if !d.canvasDrawers.inspectorVisible || d.drawerAssetsVisibleOnUI() ||
		!d.canvasSelectionUsesAssetsOnUI() || !slices.Equal(d.inspectorScopeOnUI().ids, []int64{b}) {
		t.Fatal("closing Assets changed the open Inspector to a remembered Canvas item")
	}
}

func TestNativeCloseAssetsKeepsRememberedCanvasEdgeSafe(t *testing.T) {
	fixture, _ := seedCanvasMultiEdgeFixture(t)
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800, recorder)
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	edge := before.Relationships[0]
	selectPaintedRelationship(t, d, tester, recorder, edge.ID)
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["b.png"], "b.png"))
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if !tester.Focused("Canvas viewport") || !d.canvasSelectionUsesAssetsOnUI() ||
		d.drawerAssetsVisibleOnUI() || !slices.Equal(d.selectedCanvasEdges, []int64{edge.ID}) {
		t.Fatal("fixture did not give keyboard focus to Canvas with Assets still selected")
	}

	for _, key := range []ui.Key{ui.KeyDelete, ui.KeyBackspace} {
		tester.Key(0, key)
		tester.Frame()
		if d.arrangeCommandID != 0 {
			awaitCanvasEdit(t, d, dispatcher, tester, "Unlink relationship complete.")
		}
		after := canvasRelationshipFixtureSnapshot(t, fixture.path)
		if len(after.Relationships) != len(before.Relationships) || !slices.Equal(d.selectedCanvasEdges, []int64{edge.ID}) {
			t.Fatalf("%v removed a remembered edge while Assets owned selection", key)
		}
	}

	selectPaintedRelationship(t, d, tester, recorder, edge.ID)
	if d.canvasSelectionUsesAssetsOnUI() {
		t.Fatal("an explicit edge selection did not return ownership to Canvas")
	}
	tester.Key(0, ui.KeyDelete)
	awaitCanvasEdit(t, d, dispatcher, tester, "Unlink relationship complete.")
	after := canvasRelationshipFixtureSnapshot(t, fixture.path)
	if len(after.Relationships) != len(before.Relationships)-1 || after.Relationships[0].ID == edge.ID {
		t.Fatal("Delete did not remove only the selected Canvas edge")
	}
}

package nativeui

import (
	"bytes"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeAssetsTrashRestoreReopenAndCollision(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	target, sibling := fixture.ids["a.png"], fixture.ids["b.png"]
	path := filepath.Join(fixture.path, "a.png")
	trashPath := filepath.Join(fixture.path, ".loom", "trash", "a.png")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	hasCard := func(tester *ui.Tester, id int64, name string) bool {
		_, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, name))
		return found
	}
	click := func(tester *ui.Tester, label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	requireContent := func(path string, want []byte) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("wrong bytes at %q: length=%d err=%v", path, len(got), err)
		}
	}

	fitProjectedCanvas(t, d, dispatcher, tester)
	clickCanvasAsset(t, tester, d, target, "a.png")
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatal("Assets Trash intercepted Delete on Canvas")
	}
	openCatalogDrawer(t, tester)
	click(tester, "Folders")
	for d.assetFolder != nil && d.assetFolder.pending {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	folder := d.assetFolder
	if folder == nil || folder.failed {
		t.Fatalf("fixture's root folder did not load: %q", tester.Texts())
	}
	click(tester, assetListItemLabel(target, "a.png"))
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if _, found := tester.AccessByRole(ui.RoleDialog, "Move 1 asset to trash?"); !found {
		t.Fatalf("Delete did not open a confirmation for the selected row: %q", tester.Texts())
	}
	requireContent(path, original)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 || !hasCard(tester, target, "a.png") {
		t.Fatal("Escape failed to cancel without mutating the target")
	}
	requireContent(path, original)

	openPaletteCommand(t, tester, "trash selected assets")
	if _, found := tester.AccessByRole(ui.RoleDialog, "Move 1 asset to trash?"); !found {
		t.Fatalf("explicit palette action did not open Trash confirmation: %q", tester.Texts())
	}
	cameraBeforeTrash := d.workspace.Viewport
	click(tester, "Move to trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, trashAssetsAction)
	if d.assetFolder != folder || !slices.Equal(folder.deck, []int64{sibling}) || d.workspace.Viewport != cameraBeforeTrash {
		t.Fatalf("Trash replaced the current folder/camera or left a stale deck: folder=%+v camera=%+v", d.assetFolder, d.workspace.Viewport)
	}
	assertNativeTrashLayoutCurrent(t, d, fixture.path)
	if hasCard(tester, target, "a.png") || !hasCard(tester, sibling, "b.png") ||
		len(d.canvasDrawers.assetsSelection) != 0 {
		t.Fatalf("Trash changed the wrong rows or kept hidden details: %q", tester.Texts())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("source still exists after Trash: %v", err)
	}
	requireContent(trashPath, original)
	assertNativeTrashCanvasMembership(t, d, target, false)

	closeDesktopAndWait(t, d)
	requireContent(trashPath, original)
	d, dispatcher, tester = openArchivedAssetBrowser(t, fixture.path)
	chooseNativeDrawerTrash(t, tester)
	if d.assetStatus != assetStatusTrashed || !hasCard(tester, target, "a.png") || hasCard(tester, sibling, "b.png") {
		t.Fatalf("reopened Trash does not contain the exact moved asset: %q", tester.Texts())
	}

	// A different file now occupies the original path. Restore must retain
	// both files and keep the old asset ID rather than replace or rediscover.
	writePNG(t, path, color.RGBA{R: 177, A: 255})
	replacement, err := os.ReadFile(path)
	if err != nil || bytes.Equal(replacement, original) {
		t.Fatalf("collision fixture needs different bytes: %v", err)
	}
	click(tester, assetListItemLabel(target, "a.png"))
	cameraBeforeRestore := d.workspace.Viewport
	rightClickNativeDrawerRow(t, tester, target, "a.png")
	click(tester, "Restore from trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, restoreAssetsAction)
	if d.workspace.Viewport != cameraBeforeRestore {
		t.Fatalf("Restore changed the camera: previous=%+v now=%+v", cameraBeforeRestore, d.workspace.Viewport)
	}
	assertNativeTrashLayoutCurrent(t, d, fixture.path)
	if hasCard(tester, target, "a.png") || len(d.workspace.TrashedAssets) != 0 ||
		len(d.canvasDrawers.assetsSelection) != 0 || !tester.HasText("Trash is empty.") {
		t.Fatalf("Restore did not clear the Trash selection: %q", tester.Texts())
	}
	api := &service.ImageService{}
	restored, err := api.GetImage(fixture.path, target)
	if err != nil || restored.Trashed || restored.FilePath == path || filepath.Dir(restored.FilePath) != filepath.Dir(path) {
		t.Fatalf("restored row did not retain identity at a safe alternate path: %+v, %v", restored, err)
	}
	requireContent(path, replacement)
	requireContent(restored.FilePath, original)
	if _, err := os.Stat(trashPath); !os.IsNotExist(err) {
		t.Fatalf("restored bytes remain in Trash: %v", err)
	}
	assertNativeTrashCanvasMembership(t, d, target, true)
	// The restored row must be immediately editable in the same workspace,
	// without a close, rescan or stale-revision retry.
	restoreLayout := d.workspace.Canvas.Layout
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if d.currentCanvasMode() != "edit" {
		clickNativeCanvasMode(t, d, dispatcher, tester, "edit")
	}
	card := nativeCanvasCardBounds(t, tester, findCanvasImage(t, d.workspace.Canvas, target))
	before, err := api.GetGeometry(fixture.path, []int64{target})
	if err != nil || len(before) != 1 || before[0].X == nil || before[0].Y == nil {
		t.Fatalf("restored geometry = %+v, %v", before, err)
	}
	x, y := card.X+card.W/2, card.Y+card.H/2
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x + 6, Y: y + 3})
	tester.MoveTo(ui.Point{X: x + 54, Y: y + 27})
	tester.Release(ui.Point{X: x + 54, Y: y + 27})
	awaitCanvasEdit(t, d, dispatcher, tester, "Move images complete.")
	moved, err := api.GetGeometry(fixture.path, []int64{target})
	zoom := cameraBeforeRestore.Zoom
	if err != nil || len(moved) != 1 || moved[0].X == nil || moved[0].Y == nil ||
		math.Abs(*moved[0].X-*before[0].X-48/zoom) > 0.05 || math.Abs(*moved[0].Y-*before[0].Y-24/zoom) > 0.05 {
		t.Fatalf("first move after restoring did not commit expected geometry: before=%+v moved=%+v err=%v", before, moved, err)
	}
	assertNativeTrashLayoutCurrent(t, d, fixture.path)
	newer := d.workspace.Canvas
	d.runOnUI(func() {
		if err := d.installTrashCanvasOnUI(&canvasAssetChange{layout: restoreLayout}); err != nil {
			t.Errorf("late prior layout: %v", err)
		}
	})
	if d.workspace.Canvas != newer || d.workspace.Viewport != cameraBeforeRestore {
		t.Fatal("late Restore result replaced newer geometry or camera")
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	tester.Frame()
	awaitCanvasEdit(t, d, dispatcher, tester, "Undo complete.")
	undone, err := api.GetGeometry(fixture.path, []int64{target})
	if err != nil || !reflect.DeepEqual(undone, before) {
		t.Fatalf("Undo did not restore geometry: before=%+v after=%+v err=%v", before, undone, err)
	}
	assertNativeTrashCanvasMembership(t, d, target, true)
	requireContent(restored.FilePath, original)
	_, _, tester = openArchivedAssetBrowser(t, fixture.path)
	openCatalogDrawer(t, tester)
	if !hasCard(tester, target, restored.FileName) || !hasCard(tester, sibling, "b.png") {
		t.Fatalf("the restored asset and unaffected sibling are missing after reopen: %q", tester.Texts())
	}
}

func chooseNativeDrawerTrash(t *testing.T, tester *ui.Tester) {
	t.Helper()
	openCatalogFilters(t, tester)
	clickDrawerPaletteControl(t, tester, "Asset status")
	clickDrawerPaletteControl(t, tester, "Trash")
}

func rightClickNativeDrawerRow(t *testing.T, tester *ui.Tester, id int64, name string) {
	t.Helper()
	if err := tester.RightClick(assetListItemLabel(id, name)); err != nil {
		t.Fatalf("open drawer row menu for %q: %v; %q", name, err, tester.Texts())
	}
	tester.Frame()
}

func assertNativeTrashLayoutCurrent(t *testing.T, desktop *Desktop, path string) {
	t.Helper()
	want, err := (&service.ImageService{}).GetLayoutSnapshot(path)
	if err != nil || !reflect.DeepEqual(desktop.workspace.Canvas.Layout, want) {
		t.Fatalf("mounted layout does not match the complete SQLite snapshot: live=%+v want=%+v err=%v",
			desktop.workspace.Canvas.Layout, want, err)
	}
}

func assertNativeTrashCanvasMembership(t *testing.T, desktop *Desktop, id int64, want bool) {
	t.Helper()
	canvas := desktop.workspace.Canvas
	hasImage := slices.ContainsFunc(canvas.Images, func(image service.ImageInfo) bool { return image.ID == id })
	hasEdge := slices.ContainsFunc(canvas.Relationships, func(edge service.RelationshipInfo) bool {
		return edge.SourceImageID == id || edge.DerivedImageID == id
	})
	if hasImage != want || hasEdge != want {
		t.Fatalf("Canvas membership after lifecycle change: node=%v edge=%v want=%v", hasImage, hasEdge, want)
	}
}

func awaitTrashLifecycle(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, action string) {
	t.Helper()
	id := desktop.assetLifecycleCommandID
	if id == 0 {
		t.Fatalf("%q was not queued; texts=%q", action, tester.Texts())
	}
	awaitCommand(t, desktop.owner, id)
	for range 4 {
		if desktop.assetLifecycleCommandID == 0 {
			break
		}
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	if desktop.assetLifecycleCommandID != 0 || desktop.errorText != "" ||
		len(desktop.paletteRecentIDs) == 0 || desktop.paletteRecentIDs[0] != action {
		t.Fatalf("lifecycle command %q did not reconcile: pending=%d, error=%q", action, desktop.assetLifecycleCommandID, desktop.errorText)
	}
}

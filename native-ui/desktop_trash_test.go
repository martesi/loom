package nativeui

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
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
	chooseTrash := func(tester *ui.Tester) {
		click(tester, "Asset status")
		tester.Key(0, ui.KeyEnd)
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
	}
	requireContent := func(path string, want []byte) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("wrong bytes at %q: length=%d err=%v", path, len(got), err)
		}
	}

	click(tester, "Canvas")
	fitProjectedCanvas(t, d, dispatcher, tester)
	clickCanvasAsset(t, tester, d, target, "a.png")
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatal("Assets Trash intercepted Delete on Canvas")
	}
	click(tester, "Assets")
	clickAssetListItem(t, tester, d, target, "a.png")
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
	click(tester, "Move to trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, trashAssetsAction)
	if hasCard(tester, target, "a.png") || !hasCard(tester, sibling, "b.png") ||
		d.selectedID != 0 || !tester.HasText("Select an asset to inspect its repository record.") {
		t.Fatalf("Trash changed the wrong rows or kept hidden details: %q", tester.Texts())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("source still exists after Trash: %v", err)
	}
	requireContent(trashPath, original)
	assertNativeTrashCanvasMembership(t, d, target, false)

	click(tester, "Recent")
	awaitDesktopLoad(t, d, dispatcher)
	requireContent(trashPath, original)
	d, dispatcher, tester = openArchivedAssetBrowser(t, fixture.path)
	chooseTrash(tester)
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
	clickAssetListItem(t, tester, d, target, "a.png")
	click(tester, "Restore from trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, restoreAssetsAction)
	if hasCard(tester, target, "a.png") || len(d.workspace.TrashedAssets) != 0 ||
		d.selectedID != 0 || !tester.HasText("Trash is empty.") {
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
	_, _, tester = openArchivedAssetBrowser(t, fixture.path)
	if !hasCard(tester, target, restored.FileName) || !hasCard(tester, sibling, "b.png") {
		t.Fatalf("the restored asset and unaffected sibling are missing after reopen: %q", tester.Texts())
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

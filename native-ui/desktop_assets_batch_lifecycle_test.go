package nativeui

import (
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const assetsBatchTrashLabel = "Move 2 assets to trash"
const assetsBatchRestoreLabel = "Restore 2 assets from trash"

func TestNativeAssetsBatchTrashAndRestore(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	repo, before, files := readNativeBatchTrashFixture(t, fixture)
	activeLayout := d.workspace.Canvas.Layout
	camera := d.workspace.Viewport
	// An ordinary batch must not discover a newly added loose file.
	loose := filepath.Join(repo.Path, "not-discovered.png")
	writePNG(t, loose, color.RGBA{R: 241, A: 255})
	clickNativeBatchTrashControl(t, tester, "Assets")
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Ctrl, "a.png", "b.png")
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation == nil || len(d.trashConfirmation.request.batchTargets) != 2 ||
		d.assetLifecycleCommandID != 0 || !tester.HasText("Move 2 assets to trash?") {
		t.Fatal("keyboard Delete did not offer the safe two-asset Trash confirmation")
	}
	clickNativeBatchTrashControl(t, tester, "Cancel")
	assertNativeBatchTrashFiles(t, repo, files, false)
	if after := readNativeBatchTrashHistory(t, repo); !reflect.DeepEqual(before, after) {
		t.Fatalf("cancel changed history: before=%+v after=%+v", before, after)
	}
	tester.Key(0, ui.KeyBackspace)
	tester.Frame()
	if d.trashConfirmation == nil || len(d.trashConfirmation.request.batchTargets) != 2 {
		t.Fatal("Backspace did not offer the same confirmed Trash batch")
	}
	clickNativeBatchTrashControl(t, tester, "Move to trash")
	awaitTrashLifecycle(t, d, dispatch, tester, trashAssetsAction)
	assertNativeBatchTrashFiles(t, repo, files, true)
	assertNativeBatchTrashAssets(t, tester, fixture, false)
	assertNativeTrashLayoutCurrent(t, d, repo.Path)
	afterTrash := readNativeBatchTrashHistory(t, repo)
	assertOneAssetsBatchHistory(t, before, afterTrash)
	if d.selectedID != 0 || len(d.selectedAssetIDs) != 0 || len(d.workspace.Assets) != 1 {
		t.Fatal("hidden rows remained selected or batch Trash discovered the loose file")
	}
	if err := os.Remove(loose); err != nil {
		t.Fatal(err)
	}

	clickNativeBatchTrashControl(t, tester, "Canvas")
	clickNativeBatchTrashControl(t, tester, "Undo")
	awaitCanvasEdit(t, d, dispatch, tester, "Undo complete.")
	assertNativeBatchTrashFiles(t, repo, files, false)
	clickNativeBatchTrashControl(t, tester, "Redo")
	awaitCanvasEdit(t, d, dispatch, tester, "Redo complete.")
	assertNativeBatchTrashFiles(t, repo, files, true)
	if replayed := readNativeBatchTrashHistory(t, repo); !reflect.DeepEqual(replayed, afterTrash) {
		t.Fatalf("Undo and Redo did not replay the same single batch: %+v", replayed)
	}

	clickNativeBatchTrashControl(t, tester, "Assets")
	clickNativeBatchTrashControl(t, tester, "Asset status")
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Shift, "a.png", "b.png")
	tester.Key(ui.Shift, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 || tester.HasText("Permanently delete…") {
		t.Fatal("explicit multi-asset Restore broadened permanent Purge")
	}
	writePNG(t, loose, color.RGBA{R: 241, A: 255})
	clickNativeBatchTrashControl(t, tester, assetsBatchRestoreLabel)
	if d.trashConfirmation != nil {
		t.Fatal("explicit Restore introduced a second confirmation")
	}
	awaitTrashLifecycle(t, d, dispatch, tester, restoreAssetsAction)
	assertNativeBatchTrashFiles(t, repo, files, false)
	assertOneAssetsBatchHistory(t, afterTrash, readNativeBatchTrashHistory(t, repo))
	assertNativeTrashLayoutCurrent(t, d, repo.Path)
	if current := d.workspace.Canvas.Layout; !reflect.DeepEqual(current.Images, activeLayout.Images) ||
		!reflect.DeepEqual(current.Relationships, activeLayout.Relationships) || d.workspace.Viewport != camera {
		t.Fatalf("restored layout or camera changed: current=%+v original=%+v", current, activeLayout)
	}
	if d.selectedID != 0 || len(d.selectedAssetIDs) != 0 || !tester.HasText("Trash is empty.") {
		t.Fatalf("Restore retained removed Trash rows: %q", tester.Texts())
	}
	clickNativeBatchTrashControl(t, tester, "Asset status")
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertNativeBatchTrashAssets(t, tester, fixture, true)
	if len(d.workspace.Assets) != 3 {
		t.Fatalf("unexpected catalog mutation after batch: %+v", d.workspace.Assets)
	}
}

func TestNativeAssetsBatchTrashRejectsStaleRowsAndRollsBack(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	repo, before, files := readNativeBatchTrashFixture(t, fixture)
	canvasBefore := d.workspace.Canvas.Layout
	clickNativeBatchTrashControl(t, tester, "Assets")
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Ctrl, "a.png", "b.png")
	openNativeAssetsBatchTrash(t, tester)

	// This independent SQLite writer changes only the second selected row
	// after the mounted confirmation captured both old rows.
	second := fixture.ids["b.png"]
	if _, err := repo.DB.Exec("UPDATE images SET source_revision = source_revision + 1 WHERE id = ?", second); err != nil {
		t.Fatal(err)
	}
	clickNativeBatchTrashControl(t, tester, "Move to trash")
	err := awaitNativeAssetsBatchFailure(t, d, dispatch, tester)
	if !errors.Is(err, service.ErrTrashBatchScopeChanged) || !tester.HasText("No assets changed. Select the current assets and try again.") {
		t.Fatalf("stale second target did not reject the full batch: err=%v texts=%q", err, tester.Texts())
	}
	assertNativeBatchTrashFiles(t, repo, files, false)
	if after := readNativeBatchTrashHistory(t, repo); !reflect.DeepEqual(before, after) {
		t.Fatalf("stale admission changed history: before=%+v after=%+v", before, after)
	}

	// Reject the second write after the real files move. The first update,
	// both filesystem moves and the unfinished history must all roll back.
	if _, err := repo.DB.Exec(fmt.Sprintf(`CREATE TRIGGER reject_explicit_assets_trash
  BEFORE UPDATE OF trashed ON images WHEN OLD.id = %d AND NEW.trashed = 1
  BEGIN SELECT RAISE(ABORT, 'fixture rejected the second explicit Assets row'); END`, second)); err != nil {
		t.Fatal(err)
	}
	openNativeAssetsBatchTrash(t, tester)
	clickNativeBatchTrashControl(t, tester, "Move to trash")
	err = awaitNativeAssetsBatchFailure(t, d, dispatch, tester)
	if !strings.Contains(err.Error(), "fixture rejected the second explicit Assets row") {
		t.Fatalf("did not reach the expected SQLite failure: %v", err)
	}
	assertNativeBatchTrashFiles(t, repo, files, false)
	assertNativeBatchTrashAssets(t, tester, fixture, true)
	assertNativeTrashLayoutCurrent(t, d, repo.Path)
	if !reflect.DeepEqual(canvasBefore, d.workspace.Canvas.Layout) ||
		!reflect.DeepEqual(before, readNativeBatchTrashHistory(t, repo)) ||
		d.selectedID != fixture.ids["a.png"] || len(d.selectedAssetIDs) != 1 || d.selectedAssetIDs[0] != second {
		t.Fatal("failed batch changed layout, history or mounted selection")
	}
}

func TestNativeAssetsBatchTrashRejectsOldRepositoryAction(t *testing.T) {
	d, dispatch, tester, first := openCanvasPointerFixture(t)
	firstRepo, firstHistory, firstFiles := readNativeBatchTrashFixture(t, first)
	clickNativeBatchTrashControl(t, tester, "Assets")
	selectNativeAssetsBatch(t, d, tester, first, ui.Ctrl, "a.png", "b.png")
	stale := d.assetListTrashActionOnUI(trashAssetsAction)
	if stale.run == nil {
		t.Fatal("fixture did not capture an enabled Assets action")
	}
	openNativeAssetsBatchTrash(t, tester)
	staleConfirm := d.trashConfirmation
	other := seedNativeArrangeFixture(t, "Other repository", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 110, Height: 85}, {ID: "c", Width: 100, Height: 80},
	}}, nativeArrangeFixtureOptions{})
	otherRepo, otherHistory, otherFiles := readNativeBatchTrashFixture(t, other)
	// Parallel discovery assigns row IDs independently of filename order.
	// Select the exact same ID pair in both repos, regardless of its names.
	var sameIDNames [2]string
	for i, id := range []int64{first.ids["a.png"], first.ids["b.png"]} {
		for name, otherID := range other.ids {
			if otherID == id {
				sameIDNames[i] = name
				break
			}
		}
		if sameIDNames[i] == "" {
			t.Fatalf("fixture has no destination row for matching ID %d", id)
		}
	}
	d.openRepository(other.path)
	awaitDesktopLoad(t, d, dispatch)
	tester.Frame()
	clickNativeBatchTrashControl(t, tester, "Assets")
	selectNativeAssetsBatch(t, d, tester, other, ui.Ctrl, sameIDNames[0], sameIDNames[1])
	d.runOnUI(func() {
		if d.trashConfirmationValidOnUI(staleConfirm) {
			t.Error("prior repository confirmation remained valid")
		}
		stale.run()
	})
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatal("prior repository action was admitted in the new repository")
	}
	assertNativeBatchTrashFiles(t, firstRepo, firstFiles, false)
	assertNativeBatchTrashFiles(t, otherRepo, otherFiles, false)
	if !reflect.DeepEqual(readNativeBatchTrashHistory(t, firstRepo), firstHistory) ||
		!reflect.DeepEqual(readNativeBatchTrashHistory(t, otherRepo), otherHistory) {
		t.Fatal("stale action changed either repository history")
	}
}

func selectNativeAssetsBatch(t *testing.T, d *Desktop, tester *ui.Tester, fixture nativeArrangeFixture, mods ui.Modifiers, first, second string) {
	t.Helper()
	for i, name := range []string{first, second} {
		tester.Advance(time.Second)
		row := requirePageButton(t, tester, d, assetsPage, assetListItemLabel(fixture.ids[name], name))
		var mod ui.Modifiers
		if i == 1 {
			mod = mods
		}
		tester.ClickAtWith(mod, row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
		tester.Frame()
	}
	if len(d.selectedAssetIDs) != 1 || len(d.selectedCanvasIDs) != 0 {
		t.Fatalf("fixture did not select two dedicated Assets rows: primary=%d Assets=%v Canvas=%v", d.selectedID, d.selectedAssetIDs, d.selectedCanvasIDs)
	}
	for _, name := range []string{first, second} {
		if row := requirePageButton(t, tester, d, assetsPage, assetListItemLabel(fixture.ids[name], name)); !row.Checked {
			t.Fatalf("mounted asset %q was not checked", name)
		}
	}
}

func openNativeAssetsBatchTrash(t *testing.T, tester *ui.Tester) {
	t.Helper()
	clickNativeBatchTrashControl(t, tester, assetsBatchTrashLabel)
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Move 2 assets to trash?"); !ok {
		t.Fatalf("missing exact Assets confirmation: %q", tester.Texts())
	}
}

func assertOneAssetsBatchHistory(t *testing.T, before, after nativeBatchTrashHistory) {
	t.Helper()
	if len(after.entries) != len(before.entries)+1 || after.cursor != before.cursor+1 ||
		after.entries[len(after.entries)-1].kind != "set_trashed_batch" {
		t.Fatalf("expected one batch history entry: before=%+v after=%+v", before, after)
	}
}

func awaitNativeAssetsBatchFailure(t *testing.T, d *Desktop, dispatch *queuedDispatcher, tester *ui.Tester) error {
	t.Helper()
	id := d.assetLifecycleCommandID
	if id == 0 {
		t.Fatal("explicit Assets batch was not submitted")
	}
	awaitCommand(t, d.owner, id)
	outcome, ok := d.owner.Outcome(id)
	if !ok || outcome.Status != commandFailed || outcome.Err == nil {
		t.Fatalf("expected a rejected full batch: outcome=%+v found=%v", outcome, ok)
	}
	for range 4 {
		if d.assetLifecycleCommandID == 0 {
			break
		}
		awaitUpdate(t, dispatch)()
		tester.Frame()
	}
	if d.assetLifecycleCommandID != 0 {
		t.Fatal("failed Assets batch did not finish reconciliation")
	}
	return outcome.Err
}

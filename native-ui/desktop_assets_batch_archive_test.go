package nativeui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeAssetsBatchArchiveAndUnarchive(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	api := &service.ImageService{}
	before, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	camera := d.workspace.Viewport
	clickNativeBatchTrashControl(t, tester, "Assets")
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Ctrl, "a.png", "b.png")
	queueArchivePaletteAction(t, tester, "Archive")
	// The queued command keeps both selected IDs even if selection changes
	// before the command's outcome reaches the mounted Assets list.
	clickAssetListItem(t, tester, d, fixture.ids["c.png"], "c.png")
	awaitTrashLifecycle(t, d, dispatch, tester, "archive-selection")
	if d.selectedID != fixture.ids["c.png"] || len(d.selectedAssetIDs) != 0 {
		t.Fatal("Archive did not preserve the new visible selection")
	}
	assertNativeBatchArchiveState(t, api, fixture, "a.png", true)
	assertNativeBatchArchiveState(t, api, fixture, "b.png", true)
	assertNativeBatchArchiveState(t, api, fixture, "c.png", false)

	chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Shift, "a.png", "b.png")
	launchArchivePaletteAction(t, d, dispatch, tester, "unarchive-selection", "Unarchive")
	if d.selectedID != 0 || len(d.selectedAssetIDs) != 0 || len(d.workspace.ArchivedAssets) != 0 {
		t.Fatal("Unarchive left hidden rows selected or visible")
	}
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		assertNativeBatchArchiveState(t, api, fixture, name, false)
	}
	after, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil || !reflect.DeepEqual(before, after) || d.workspace.Viewport != camera {
		t.Fatalf("Archive or Unarchive changed placement, links or camera: before=%+v after=%+v err=%v", before, after, err)
	}
}

func TestNativeAssetsBatchArchiveReconcilesPartialSuccess(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	repo, history, _ := readNativeBatchTrashFixture(t, fixture)
	first := fixture.ids["a.png"]
	if _, err := repo.DB.Exec(fmt.Sprintf(`CREATE TRIGGER reject_one_archive
  BEFORE UPDATE OF archived ON images WHEN OLD.id = %d AND NEW.archived = 1
  BEGIN SELECT RAISE(ABORT, 'fixture rejected the first archive row'); END`, first)); err != nil {
		t.Fatal(err)
	}

	clickNativeBatchTrashControl(t, tester, "Assets")
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Ctrl, "a.png", "b.png")
	queueArchivePaletteAction(t, tester, "Archive")
	err := awaitNativeAssetsBatchFailure(t, d, dispatch, tester)
	if !strings.Contains(err.Error(), "fixture rejected the first archive row") ||
		!tester.HasText("Asset update failed. Check the asset state before trying again.") {
		t.Fatalf("Archive did not report the row failure: err=%v texts=%q", err, tester.Texts())
	}
	api := &service.ImageService{}
	assertNativeBatchArchiveState(t, api, fixture, "a.png", false)
	assertNativeBatchArchiveState(t, api, fixture, "b.png", true)
	assertNativeBatchArchiveState(t, api, fixture, "c.png", false)
	if d.selectedID != first || len(d.selectedAssetIDs) != 0 ||
		rowForName(d.workspace.ArchivedAssets, "b.png").ID != fixture.ids["b.png"] {
		t.Fatal("Archive did not reconcile the successful row and keep the failed row selected")
	}
	after := readNativeBatchTrashHistory(t, repo)
	if len(after.entries) != len(history.entries)+1 || after.cursor != history.cursor+1 || after.entries[len(after.entries)-1].kind != "set_archived" {
		t.Fatalf("expected one history operation for the successful row: before=%+v after=%+v", history, after)
	}
}

func TestNativeAssetsBatchArchiveLeavesFoldersUnchanged(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	clickCreateFolderFixture(t, tester, "Assets")
	clickCreateFolderFixture(t, tester, "Folders")
	awaitCreateFolderParent(t, d, dispatch, tester)
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Ctrl, "a.png", "b.png")

	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("hide assets")
	option, found := tester.AccessByRole(ui.RoleListItem, "Archive")
	if !found || !option.Disabled {
		t.Fatalf("Archive should stay disabled for multiple Folders rows: %+v found=%t", option, found)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.assetLifecycleCommandID != 0 {
		t.Fatal("disabled Folders Archive queued a partial mutation")
	}
	api := &service.ImageService{}
	assertNativeBatchArchiveState(t, api, fixture, "a.png", false)
	assertNativeBatchArchiveState(t, api, fixture, "b.png", false)
}

func assertNativeBatchArchiveState(t *testing.T, api *service.ImageService, fixture nativeArrangeFixture, name string, archived bool) {
	t.Helper()
	image, err := api.GetImage(fixture.path, fixture.ids[name])
	if err != nil || image == nil || image.Archived != archived || image.Trashed {
		t.Fatalf("asset %s: got %+v, want archived=%t and not trashed: %v", name, image, archived, err)
	}
}

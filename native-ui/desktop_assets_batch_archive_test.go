package nativeui

import (
	"fmt"
	"reflect"
	"slices"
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
	openCatalogDrawer(t, tester)
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Ctrl, "a.png", "b.png")
	runWorkspaceCommand(t, d, tester, "archive-selection")
	// The queued command keeps both selected IDs even if selection changes
	// before the command's outcome reaches the mounted Assets list.
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["c.png"], "c.png"))
	awaitTrashLifecycle(t, d, dispatch, tester, "archive-selection")
	if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["c.png"]}) {
		t.Fatal("Archive did not preserve the new visible selection")
	}
	assertNativeBatchArchiveState(t, api, fixture, "a.png", true)
	assertNativeBatchArchiveState(t, api, fixture, "b.png", true)
	assertNativeBatchArchiveState(t, api, fixture, "c.png", false)

	openCatalogFilters(t, tester)
	chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Cmd, "a.png", "b.png")
	launchArchivePaletteAction(t, d, dispatch, tester, "unarchive-selection", "Unarchive")
	if len(d.canvasDrawers.assetsSelection) != 0 || len(d.workspace.ArchivedAssets) != 0 {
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

	openCatalogDrawer(t, tester)
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Ctrl, "a.png", "b.png")
	runWorkspaceCommand(t, d, tester, "archive-selection")
	err := awaitNativeAssetsBatchFailure(t, d, dispatch, tester)
	if !strings.Contains(err.Error(), "fixture rejected the first archive row") ||
		!tester.HasText("Asset update failed. Check the asset state before trying again.") {
		t.Fatalf("Archive did not report the row failure: err=%v texts=%q", err, tester.Texts())
	}
	api := &service.ImageService{}
	assertNativeBatchArchiveState(t, api, fixture, "a.png", false)
	assertNativeBatchArchiveState(t, api, fixture, "b.png", true)
	assertNativeBatchArchiveState(t, api, fixture, "c.png", false)
	if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{first}) ||
		rowForName(d.workspace.ArchivedAssets, "b.png").ID != fixture.ids["b.png"] {
		t.Fatal("Archive did not reconcile the successful row and keep the failed row selected")
	}
	after := readNativeBatchTrashHistory(t, repo)
	if len(after.entries) != len(history.entries)+1 || after.cursor != history.cursor+1 || after.entries[len(after.entries)-1].kind != "set_archived" {
		t.Fatalf("expected one history operation for the successful row: before=%+v after=%+v", history, after)
	}
}

func TestNativeArchiveRetryClearsOnlyMatchingFailure(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	repo, _, _ := readNativeBatchTrashFixture(t, fixture)
	if _, err := repo.DB.Exec(fmt.Sprintf(`CREATE TRIGGER reject_archive_retry_fixture
		BEFORE UPDATE OF archived ON images WHEN OLD.id = %d AND NEW.archived = 1
		BEGIN SELECT RAISE(ABORT, 'fixture archive refusal'); END`, fixture.ids["a.png"])); err != nil {
		t.Fatal(err)
	}
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
	runWorkspaceCommand(t, d, tester, "archive-selection")
	if err := awaitNativeAssetsBatchFailure(t, d, dispatch, tester); !strings.Contains(err.Error(), "fixture archive refusal") {
		t.Fatalf("expected first archive failure, got %v", err)
	}
	const reason = "Asset update failed. Check the asset state before trying again."
	assertUnifiedActionFailure(t, d, tester, "Couldn’t update assets", reason)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["b.png"], "b.png"))
	launchArchivePaletteAction(t, d, dispatch, tester, "archive-selection", "Archive")
	assertUnifiedActionFailure(t, d, tester, "Couldn’t update assets", reason)
	if _, err := repo.DB.Exec("DROP TRIGGER reject_archive_retry_fixture"); err != nil {
		t.Fatal(err)
	}
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
	launchArchivePaletteAction(t, d, dispatch, tester, "archive-selection", "Archive")
	if d.revealNotice.Peek().visible() {
		t.Fatal("matching Archive retry retained the previous error")
	}
}

func TestNativeFolderDrawerArchivesExactSelectedRows(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	openCatalogDrawer(t, tester)
	d.runOnUI(func() { d.changeAssetFolderOnUI("") })
	awaitCreateFolderParent(t, d, dispatch, tester)
	selectNativeAssetsBatch(t, d, tester, fixture, ui.Ctrl, "a.png", "b.png")
	folder := d.assetFolder

	// Wails admits Archive for the active Assets selection regardless of browsing mode.
	launchArchivePaletteAction(t, d, dispatch, tester, "archive-selection", "Archive")
	api := &service.ImageService{}
	assertNativeBatchArchiveState(t, api, fixture, "a.png", true)
	assertNativeBatchArchiveState(t, api, fixture, "b.png", true)
	assertNativeBatchArchiveState(t, api, fixture, "c.png", false)
	if d.assetFolder != folder || len(d.assetFolder.rows) != 3 || len(d.canvasDrawers.assetsSelection) != 2 {
		t.Fatalf("Archive disturbed the physical folder or unrelated rows: %q", tester.Texts())
	}
	launchArchivePaletteAction(t, d, dispatch, tester, "unarchive-selection", "Unarchive")
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		assertNativeBatchArchiveState(t, api, fixture, name, false)
	}
}

func assertNativeBatchArchiveState(t *testing.T, api *service.ImageService, fixture nativeArrangeFixture, name string, archived bool) {
	t.Helper()
	image, err := api.GetImage(fixture.path, fixture.ids[name])
	if err != nil || image == nil || image.Archived != archived || image.Trashed {
		t.Fatalf("asset %s: got %+v, want archived=%t and not trashed: %v", name, image, archived, err)
	}
}

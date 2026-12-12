package nativeui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeShowInFoldersRevealsRegisteredNestedAssetWithoutDiscovery(t *testing.T) {
	fixture, parent := seedAssetFolderRevealFixture(t)
	api := &service.ImageService{}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := api.SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	trashedID := fixture.ids["c.png"]
	if err := api.TrashImages(fixture.path, []int64{trashedID}); err != nil {
		t.Fatal(err)
	}
	trashed, err := api.GetImage(fixture.path, trashedID)
	if err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.DB.Exec("UPDATE images SET trashed_at = ? WHERE id = ?", "2000-01-01T00:00:00Z", trashedID); err != nil {
		t.Fatal(err)
	}
	before, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	writePNG(t, filepath.Join(fixture.path, parent, "not-registered.png"), color.RGBA{R: 130, A: 255})
	// Long directory nav puts the selected file below the viewport unless
	// the reveal scrolls to its actual row.
	for n := 0; n < 35; n++ {
		if err := os.Mkdir(filepath.Join(fixture.path, parent, fmt.Sprintf("Child %02d", n)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, d, dispatcher, tester)
	// TODO(mygo 1.0): paletteEligibilityOnUI reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	// TODO(mygo 1.0): paletteActionEligibility reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if enabled, _ := d.paletteActionEligibility("show-in-folders", d.paletteEligibilityOnUI()); !enabled {
		t.Fatal("palette cannot reveal the same valid selection as the docked Inspector")
	}
	clickCreateFolderFixture(t, tester, "Show in Folders")
	awaitAssetFolderRevealFixture(t, d, dispatcher, tester)
	folder, id := d.assetFolder, fixture.ids["a.png"]
	if d.page != canvasPage || d.inspector == nil || !d.inspector.docked || !d.canvasDrawers.inspectorOpen ||
		!d.drawerAssetsVisibleOnUI() || folder == nil || folder.path != parent || folder.mount == nil ||
		d.selectedID != id || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) || !slices.Equal(folder.deck, []int64{id}) {
		t.Fatalf("did not reveal selected asset in its physical parent: page=%v folder=%+v ID=%d", d.page, folder, d.selectedID)
	}
	item, exists := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, "a.png"))
	list, listVisible := tester.AccessByRole(ui.RoleRegion, "Asset list")
	if !exists || !item.Checked || !tester.Focused(assetListItemLabel(id, "a.png")) ||
		!listVisible || !rectContainedBy(item.Bounds, list.Bounds) {
		t.Fatalf("revealed row or workspace focus is absent: item=%+v texts=%q", item, tester.Texts())
	}
	rows, err := (&service.LibraryService{}).ListImages(fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil || len(rows) != 3 {
		t.Fatalf("reveal discovered a sibling or removed metadata: %d rows, %v", len(rows), err)
	}
	if _, err := os.Stat(trashed.FilePath); err != nil {
		t.Fatalf("reveal triggered unrelated expired Trash deletion: %v", err)
	}
	after, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil || !reflect.DeepEqual(before, after) || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatalf("reveal changed geometry or history: %v", err)
	}
}

func TestNativeShowInFoldersRejectsStaleSelectionAndRepository(t *testing.T) {
	fixture, _ := seedAssetFolderRevealFixture(t)
	other, _, _ := seedCachedPreviewRepositoryAt(t, filepath.Join(t.TempDir(), "Other repository"))
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	openCatalogDrawer(t, tester)
	clickCreateFolderFixture(t, tester, "Folders")
	awaitCreateFolderParent(t, d, dispatcher, tester)
	before := d.assetFolder
	b := fixture.ids["b.png"]
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	openPaletteCommand(t, tester, "show in folders")
	if d.assetFolderReveal == nil {
		t.Fatal("palette did not request a reveal")
	}
	waitInspectorWorker(t, d)
	// Hold the actual successful read until after a selection A→none→A.
	d.runOnUI(func() {
		d.setDrawerAssetSelectionOnUI(nil, 0)
		d.setDrawerAssetSelectionOnUI([]int64{b}, b)
	})
	drainInspectorUpdates(dispatcher)
	tester.Frame()
	if d.assetFolderReveal != nil || d.assetFolder != before || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) {
		t.Fatal("an older result changed the current folder or selection")
	}

	openPaletteCommand(t, tester, "show in folders")
	if d.assetFolderReveal == nil {
		t.Fatal("palette did not request the second reveal")
	}
	waitInspectorWorker(t, d)
	d.openRepository(other)
	awaitDesktopLoad(t, d, dispatcher)
	drainInspectorUpdates(dispatcher)
	tester.Frame()
	assertRepositoryPathSameFile(t, other, d.workspace.Repository.Path)
	if d.assetFolderReveal != nil || d.assetFolder != nil || len(d.canvasDrawers.assetsSelection) != 0 {
		t.Fatal("an older result entered the new repository")
	}
}

func TestNativeShowInFoldersKeepsCurrentInspectorWhenFileDisappears(t *testing.T) {
	fixture, parent := seedAssetFolderRevealFixture(t)
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	id := fixture.ids["a.png"]
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(id, "a.png"))
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitInspectorReady(t, d, dispatcher, tester)
	before := d.inspector
	if err := os.Remove(filepath.Join(fixture.path, parent, "a.png")); err != nil {
		t.Fatal(err)
	}
	clickCreateFolderFixture(t, tester, "Show in Folders")
	awaitAssetFolderRevealFixture(t, d, dispatcher, tester)
	if d.inspector != before || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) || d.assetFolder != nil ||
		!tester.HasText("Could not show the file in its folder. Check that it is still available.") {
		t.Fatalf("failed reveal changed visible owner: %q", tester.Texts())
	}
}

func seedAssetFolderRevealFixture(t *testing.T) (nativeArrangeFixture, string) {
	t.Helper()
	fixture := seedNativeArrangeFixture(t, "Reveal Folder Fixture", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 80}, {ID: "b", Width: 110, Height: 85}, {ID: "c", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	parent := filepath.Join("Album", "Nested")
	if _, _, err := (&service.ImageService{}).MoveFile(fixture.path, fixture.ids["a.png"], filepath.Join(parent, "a.png")); err != nil {
		t.Fatal(err)
	}
	return fixture, parent
}

func awaitAssetFolderRevealFixture(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	if d.assetFolderReveal == nil {
		t.Fatal("expected active folder reveal")
	}
	waitInspectorWorker(t, d)
	drainInspectorUpdates(dispatcher)
	tester.Frame()
	if d.assetFolderReveal != nil {
		t.Fatal("folder reveal did not settle")
	}
}

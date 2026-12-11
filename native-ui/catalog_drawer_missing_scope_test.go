package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeDrawerMissingSpansStatusesWithoutFileActions(t *testing.T) {
	fixture := seedArchivedAssetsFixture(t, "explicit missing status")
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	openCatalogFilters(t, tester)
	if d.assetStatus != assetStatusActive {
		t.Fatal("initial drawer should still use Active")
	}
	clickDrawerPaletteControl(t, tester, "Asset status")
	clickDrawerPaletteControl(t, tester, "Missing")
	if d.assetStatus != assetStatusAll || d.availabilityFilter != availabilityMissingActive {
		t.Fatal("Missing did not query all statuses")
	}
	assertVisibleAssetNames(t, tester, fixture, "active-missing.png", "archived-missing.png")
	id := fixture.images["archived-missing.png"].ID
	label := assetListItemLabel(id, "archived-missing.png")
	clickDrawerPaletteControl(t, tester, label)
	if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) || d.selectedID != 0 {
		t.Fatal("Missing selection changed its exact target or the Canvas")
	}
	if err := tester.RightClick(label); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, action := range []string{"Copy original media", "Show in Folders", "Compress…", "Rename…", "Trash selected Assets", "Restore from trash", "Permanently purge selected assets"} {
		if _, found := tester.AccessByRole(ui.RoleMenuItem, action); found {
			t.Fatalf("missing drawer asset offered file action %q", action)
		}
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatal("Delete attempted a missing file mutation")
	}
	clickDrawerPaletteControl(t, tester, "Remove asset state filter: Missing")
	if d.assetStatus != assetStatusActive || d.availabilityFilter != availabilityAllActive ||
		len(d.canvasDrawers.assetsSelection) != 0 {
		t.Fatal("clearing Missing did not restore the original Active scope")
	}
	chooseAssetTagWithKeyboard(t, tester, d, d.currentAssetTagCatalog(), "Active only")
	clickDrawerPaletteControl(t, tester, "Asset status")
	clickDrawerPaletteControl(t, tester, "Missing")
	if d.currentAssetTagKey() == 0 {
		t.Fatal("changing to Missing dropped its existing active tag")
	}
	clickDrawerPaletteControl(t, tester, "Clear filters")
	if d.assetStatus != assetStatusActive || d.currentAssetTagKey() != 0 {
		t.Fatal("Clear resurrected the status-local tag after leaving Missing")
	}
	clickDrawerPaletteControl(t, tester, "Asset status")
	clickDrawerPaletteControl(t, tester, "Missing")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetViews.busy }, tester.Frame, "load saved views")
	clickDrawerPaletteControl(t, tester, "Saved view name")
	tester.Type("My missing assets")
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Save view")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetViews.busy }, tester.Frame, "save missing view")
	raw, err := (&service.SettingsService{}).Get(fixture.path, savedAssetViewsKey)
	if err != nil {
		t.Fatal(err)
	}
	views, err := parseSavedAssetViews(raw)
	if err != nil || len(views) != 1 || views[0].Status != "missing" || views[0].OnlyMissing {
		t.Fatalf("saved view did not persist the Wails Missing query: %#v %v", views, err)
	}
	next, nextDispatch, nextUI := openArchivedAssetBrowser(t, fixture.path)
	openCatalogDrawer(t, nextUI)
	awaitRepositoryPhase(t, nextDispatch, func() bool { return next.assetViews.busy }, nextUI.Frame, "load saved Missing view after restart")
	clickDrawerPaletteControl(t, nextUI, "Saved asset view")
	clickDrawerPaletteControl(t, nextUI, "My missing assets")
	assertVisibleAssetNames(t, nextUI, fixture, "active-missing.png", "archived-missing.png")
}

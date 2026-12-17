package nativeui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func TestAssetsAvailabilityTagPairingAndSortComposeFromLoadedSQLiteRows(t *testing.T) {
	path, images, names, _ := seedTagFilterRepository(t)
	for _, name := range []string{"oldest.png", "tie-a.png"} {
		if err := os.Remove(images[name].FilePath); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(workspaceTagFilterTestWidth), float32(workspaceTagFilterTestHeight))
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open persisted tagged repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	openCatalogFilters(t, tester)
	for _, name := range []string{"oldest.png", "tie-a.png"} {
		found := false
		for _, row := range desktop.workspace.Assets {
			if row.ID == images[name].ID {
				found = true
				if !row.Missing || !row.Paired {
					t.Fatalf("loaded SQLite row lacks missing/paired snapshot for %s: %+v", name, row)
				}
			}
		}
		if !found {
			t.Fatalf("loaded SQLite rows omitted %s", name)
		}
	}

	chooseAvailabilityFilter(t, tester, availabilityMissingActive)
	if desktop.availabilityFilter != availabilityMissingActive {
		t.Fatalf("missing-only selection = %v", desktop.availabilityFilter)
	}
	chooseFloatingFilterChip(t, tester, "Tags", names["Shared"])
	sharedKey := tagFilterKeyForName(t, desktop.currentAssetTagCatalog(), names["Shared"])
	sharedLabel := desktop.currentAssetTagCatalog().labelForKey(sharedKey)
	resolvedSharedKey, foundSharedOption := desktop.currentAssetTagCatalog().keyForLabel(sharedLabel)
	if !foundSharedOption || resolvedSharedKey != sharedKey {
		t.Fatalf("persisted Shared tag option did not resolve to its catalog key: label=%q key=%d found=%v resolved=%d",
			sharedLabel, sharedKey, foundSharedOption, resolvedSharedKey)
	}
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID)
	assertCatalogRowsInOrder(t, tester, "tie-a.png", "oldest.png")
	desktop.assetSortAction()(assetsNameAscending)
	tester.Frame()
	if desktop.assetSort != assetsNameAscending || desktop.availabilityFilter != availabilityMissingActive ||
		!desktop.currentAssetTagCatalog().selected[names["Shared"]] || !tester.HasText("2 assets") {
		t.Fatalf("name sort lost availability/tag choices or count: sort=%v availability=%v tags=%v text=%q",
			desktop.assetSort, desktop.availabilityFilter, desktop.currentAssetTagCatalog().selected, tester.Texts())
	}
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-a.png")

	desktop.assetSortAction()(assetsOldestFirst)
	tester.Frame()
	if desktop.assetSort != assetsOldestFirst {
		t.Fatalf("oldest-first sort was not applied: %v", desktop.assetSort)
	}
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-a.png")

	choosePairingFilter(t, tester, pairingPaired)
	if desktop.pairingFilter != pairingPaired {
		t.Fatalf("paired selection = %v", desktop.pairingFilter)
	}
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID)
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-a.png")
	desktop.assetSortAction()(assetsNameDescending)
	tester.Frame()
	if desktop.assetSort != assetsNameDescending || desktop.pairingFilter != pairingPaired ||
		desktop.availabilityFilter != availabilityMissingActive || !desktop.currentAssetTagCatalog().selected[names["Shared"]] {
		t.Fatalf("descending name sort lost composed filters: sort=%v pairing=%v availability=%v tags=%v",
			desktop.assetSort, desktop.pairingFilter, desktop.availabilityFilter, desktop.currentAssetTagCatalog().selected)
	}
	assertCatalogRowsInOrder(t, tester, "tie-a.png", "oldest.png")

	choosePairingFilter(t, tester, pairingUnpaired)
	if desktop.pairingFilter != pairingUnpaired {
		t.Fatalf("unpaired selection = %v", desktop.pairingFilter)
	}
	assertTagRows(t, tester, desktop)
	if !tester.HasText("No active assets match these filters.") {
		t.Fatalf("three-way empty state missing: %q", tester.Texts())
	}
}

func TestFloatingAssetsComposesExactTagsWithLoadedMissingAndPairing(t *testing.T) {

	path, images, names, _ := seedTagFilterRepository(t)
	for _, name := range []string{"oldest.png", "tie-a.png"} {
		if err := os.Remove(images[name].FilePath); err != nil {
			t.Fatal(err)
		}
	}
	desktop, _, tester := openNativeArrangeJourney(t, path, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	openCatalogDrawer(t, tester)
	chooseFloatingFilterChip(t, tester, "Tags", names["Case"])
	assertTagRows(t, tester, desktop, images["newest.png"].ID, images["tie-b.png"].ID)
	chooseFloatingFilterChip(t, tester, "Tags", names["Case"])
	chooseFloatingFilterChip(t, tester, "Tags", names["case"])
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-b.png"].ID)
	chooseFloatingFilterChip(t, tester, "Tags", names["case"])
	chooseFloatingFilterChip(t, tester, "Tags", names["All tags"])
	assertTagRows(t, tester, desktop, images["newest.png"].ID)
	chooseFloatingFilterChip(t, tester, "Tags", names["All tags"])

	chooseAvailabilityFilter(t, tester, availabilityMissingActive)
	chooseFloatingFilterChip(t, tester, "Tags", names["Shared"])
	choosePairingFilter(t, tester, pairingPaired)
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID)
	assertCatalogRowsInOrder(t, tester, "tie-a.png", "oldest.png")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(images["oldest.png"].ID, "oldest.png"))
	choosePairingFilter(t, tester, pairingUnpaired)
	assertTagRows(t, tester, desktop)
	if len(desktop.canvasDrawers.assetsSelection) != 0 || desktop.selectedID != 0 {
		t.Fatal("the excluded row retained selection or affected Canvas")
	}

	openCatalogFilters(t, tester)
	if err := tester.Focus("Clear filters"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID, images["tie-b.png"].ID, images["newest.png"].ID)
}

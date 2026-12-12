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

	if err := tester.Click("Asset status"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.availabilityFilter != availabilityMissingActive {
		t.Fatalf("missing-only selection = %v", desktop.availabilityFilter)
	}
	chooseAssetTagWithKeyboard(t, tester, desktop, desktop.currentAssetTagCatalog(), names["Shared"])
	sharedKey := tagFilterKeyForName(t, desktop.currentAssetTagCatalog(), names["Shared"])
	sharedLabel := desktop.currentAssetTagCatalog().labelForKey(sharedKey)
	resolvedSharedKey, foundSharedOption := desktop.currentAssetTagCatalog().keyForLabel(sharedLabel)
	if !foundSharedOption || resolvedSharedKey != sharedKey {
		t.Fatalf("persisted Shared tag option did not resolve to its catalog key: label=%q key=%d found=%v resolved=%d",
			sharedLabel, sharedKey, foundSharedOption, resolvedSharedKey)
	}
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID)
	assertCatalogRowsInOrder(t, tester, "tie-a.png", "oldest.png")
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Name A to Z"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.assetSort != assetsNameAscending || desktop.availabilityFilter != availabilityMissingActive ||
		desktop.currentAssetTagKey() != sharedKey || !tester.HasText("2 assets") {
		t.Fatalf("name sort lost availability/tag choices or count: sort=%v availability=%v tag=%d text=%q",
			desktop.assetSort, desktop.availabilityFilter, desktop.currentAssetTagKey(), tester.Texts())
	}
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-a.png")

	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.assetSort != assetsOldestFirst {
		t.Fatalf("oldest-first sort was not applied: %v", desktop.assetSort)
	}
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-a.png")

	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingPaired {
		t.Fatalf("paired selection = %v", desktop.pairingFilter)
	}
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID)
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-a.png")
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Name Z to A"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.assetSort != assetsNameDescending || desktop.pairingFilter != pairingPaired ||
		desktop.availabilityFilter != availabilityMissingActive || desktop.currentAssetTagKey() != sharedKey {
		t.Fatalf("descending name sort lost composed filters: sort=%v pairing=%v availability=%v tag=%d",
			desktop.assetSort, desktop.pairingFilter, desktop.availabilityFilter, desktop.currentAssetTagKey())
	}
	assertCatalogRowsInOrder(t, tester, "tie-a.png", "oldest.png")

	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingUnpaired {
		t.Fatalf("unpaired selection = %v", desktop.pairingFilter)
	}
	assertTagRows(t, tester, desktop)
	if !tester.HasText("No assets match these filters.") {
		t.Fatalf("three-way empty state missing: %q", tester.Texts())
	}
}

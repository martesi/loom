package nativeui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/store"
)

func TestAssetsAvailabilityTagPairingAndSortComposeFromLoadedSQLiteRows(t *testing.T) {
	path, images, names, _ := seedTagFilterRepository(t)
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`,
		images["oldest.png"].ID, images["tie-a.png"].ID); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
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
	tester := ui.NewTester(desktop.View, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open persisted tagged repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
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

	if err := tester.Click("Source availability"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.availabilityFilter != availabilityMissingActive {
		t.Fatalf("missing-only selection = %v", desktop.availabilityFilter)
	}
	chooseAssetTagWithKeyboard(t, tester, desktop, desktop.tagFilterCatalog, names["Shared"])
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID)
	assertAssetNamesInOrder(t, tester, "tie-a.png", "oldest.png")

	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.assetSort != assetsOldestFirst {
		t.Fatalf("oldest-first sort was not applied: %v", desktop.assetSort)
	}
	assertAssetNamesInOrder(t, tester, "oldest.png", "tie-a.png")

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
	assertAssetNamesInOrder(t, tester, "oldest.png", "tie-a.png")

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
	if !tester.HasText("No active assets match these filters.") {
		t.Fatalf("three-way empty state missing: %q", tester.Texts())
	}
}

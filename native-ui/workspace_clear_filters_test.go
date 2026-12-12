package nativeui

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/store"
)

func TestNativeAssetsClearFiltersRestoresRowsAndKeepsSort(t *testing.T) {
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
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	openCatalogFilters(t, tester)
	allRows := len(desktop.workspace.Assets)
	if allRows == 0 {
		t.Fatal("SQLite fixture loaded no active asset rows")
	}

	if err := tester.Click("Asset status"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	chooseAssetTagWithKeyboard(t, tester, desktop, desktop.currentAssetTagCatalog(), names["Shared"])
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Name Z to A"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || desktop.availabilityFilter != availabilityMissingActive ||
		desktop.currentAssetTagKey() != tagFilterKeyForName(t, desktop.currentAssetTagCatalog(), names["Shared"]) ||
		desktop.assetSort != assetsNameDescending {
		t.Fatalf("pre-clear state = pairing %v availability %v tag %d sort %v", desktop.pairingFilter,
			desktop.availabilityFilter, desktop.tagFilterKey, desktop.assetSort)
	}
	assertCatalogRowsInOrder(t, tester, "tie-a.png", "oldest.png")
	if !tester.HasText("2 assets") {
		t.Fatalf("pre-clear count missing: %q", tester.Texts())
	}
	clear, ok := tester.AccessNamed("Clear filters")
	if !ok || clear.Role != ui.RoleButton {
		t.Fatalf("clear control is not an accessible button: %#v, found=%v", clear, ok)
	}
	if clear.Bounds.H != 23 {
		t.Fatalf("Clear filters height = %g, want 23", clear.Bounds.H)
	}
	for _, name := range []string{"Remove asset state filter: Missing", "Remove relationship filter: Paired", "Remove tag filter: Shared"} {
		chip, ok := tester.AccessByRole(ui.RoleButton, name)
		if !ok || chip.Bounds.H != clear.Bounds.H {
			t.Fatalf("filter chip %q is not the same height as Clear filters: %+v", name, chip)
		}
	}
	writeScreenshot(t, "workspace-clear-filters", tester.Image())
	// Record after repository loading and filter setup. The subsequent keyboard
	// clear must not produce a write to the repository database.
	auditRepo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	// Keep data_version reads on one audit connection. Commits from the
	// repository's other SQLite connections then remain observable.
	auditConn, err := auditRepo.DB.Conn(context.Background())
	if err != nil {
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	var dataVersionBefore int
	if err := auditConn.QueryRowContext(context.Background(), `PRAGMA data_version`).Scan(&dataVersionBefore); err != nil {
		_ = auditConn.Close()
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	if err := tester.Click("Asset tags"); err != nil {
		_ = auditConn.Close()
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	for range 8 {
		if tester.Focused("Clear filters") {
			break
		}
		tester.Key(0, ui.KeyTab)
	}
	if !tester.Focused("Clear filters") {
		_ = auditConn.Close()
		_ = auditRepo.Close()
		t.Fatal("Tab did not focus the clear control after Asset tags")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	var dataVersionAfter int
	if err := auditConn.QueryRowContext(context.Background(), `PRAGMA data_version`).Scan(&dataVersionAfter); err != nil {
		_ = auditConn.Close()
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	if err := auditConn.Close(); err != nil {
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	if err := auditRepo.Close(); err != nil {
		t.Fatal(err)
	}
	if dataVersionAfter != dataVersionBefore {
		t.Fatalf("clearing filters changed SQLite data_version: %d -> %d", dataVersionBefore, dataVersionAfter)
	}
	if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 {
		t.Fatalf("filters after clear = pairing %v availability %v tag %d", desktop.pairingFilter,
			desktop.availabilityFilter, desktop.tagFilterKey)
	}
	if desktop.assetSort != assetsNameDescending || !tester.HasText("4 assets") {
		t.Fatalf("clear changed sort or active-row count: sort=%v text=%q", desktop.assetSort, tester.Texts())
	}
	if len(desktop.workspace.Assets) != allRows {
		t.Fatalf("loaded rows changed during clear: %d -> %d", allRows, len(desktop.workspace.Assets))
	}
	assertCatalogRowsInOrder(t, tester, "tie-b.png", "tie-a.png", "oldest.png", "newest.png")
	if _, ok := tester.AccessNamed("Clear filters"); ok {
		t.Fatal("clear control remained visible after all native filters were reset")
	}
}

func TestClearAssetFiltersKeepsVisibleSelectionAndCachedPreview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	path, images, names, _ := seedTagFilterRepository(t)
	seedPreviewCache(t, path, images["tie-a.png"], canvasPosterTier)
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(workspaceTagFilterTestWidth), float32(workspaceTagFilterTestHeight))
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	openCatalogFilters(t, tester)
	chooseAssetTagWithKeyboard(t, tester, desktop, desktop.tagFilterCatalog, names["Shared"])
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	asset := images["tie-a.png"]
	label := assetListItemLabel(asset.ID, filepath.Base(asset.FilePath))
	clickDrawerPaletteControl(t, tester, label)
	key := canvasPosterKey{id: asset.ID}
	poster := awaitCatalogPoster(t, desktop, dispatcher, tester, key)
	pixels := snapshotTagFilterPoster(t, tester, label)
	clickDrawerPaletteControl(t, tester, "Clear filters")
	if desktop.selectedID != 0 || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{asset.ID}) ||
		desktop.canvasPosterBitmaps[key] != poster || !bytes.Equal(snapshotTagFilterPoster(t, tester, label), pixels) {
		t.Fatalf("Clear retained wrong state: canvas=%d drawer=%v sameBitmap=%t samePixels=%t", desktop.selectedID, desktop.canvasDrawers.assetsSelection, desktop.canvasPosterBitmaps[key] == poster, bytes.Equal(snapshotTagFilterPoster(t, tester, label), pixels))
	}
	if !tester.HasText("4 assets") {
		t.Fatalf("clear did not restore the catalog: %q", tester.Texts())
	}
	choosePairingFilter(t, tester, pairingUnpaired)
	if len(desktop.canvasDrawers.assetsSelection) != 0 || desktop.selectedID != 0 {
		t.Fatal("excluding filter retained or redirected selection")
	}
	clickDrawerPaletteControl(t, tester, "Clear filters")
	if len(desktop.canvasDrawers.assetsSelection) != 0 || desktop.selectedID != 0 {
		t.Fatal("clear resurrected the excluded selection")
	}
}

func TestClearFiltersVisibilityForEachNativeFilterAndNoMatches(t *testing.T) {
	path, _, _, _ := seedTagFilterRepository(t)
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(workspaceTagFilterTestWidth), float32(workspaceTagFilterTestHeight))
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	openCatalogDrawer(t, tester)
	if _, ok := tester.AccessNamed("Clear filters"); ok {
		t.Fatal("clear control was visible with no active native filters")
	}
	sharedKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, "Shared")
	for _, filter := range []struct {
		name  string
		apply func()
	}{
		{name: "pairing", apply: func() { desktop.pairingFilter = pairingPaired }},
		{name: "availability", apply: func() { desktop.availabilityFilter = availabilityMissingActive }},
		{name: "tag", apply: func() { desktop.tagFilterKey = sharedKey }},
	} {
		t.Run(filter.name, func(t *testing.T) {
			desktop.runOnUI(filter.apply)
			tester.Frame()
			if _, ok := tester.AccessNamed("Clear filters"); !ok {
				t.Fatalf("clear control was hidden for the single %s filter", filter.name)
			}
			if err := tester.Click("Clear filters"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 {
				t.Fatalf("single %s clear did not reset all offered filters", filter.name)
			}
			if _, ok := tester.AccessNamed("Clear filters"); ok {
				t.Fatalf("clear control remained visible after clearing single %s filter", filter.name)
			}
		})
	}
	desktop.runOnUI(func() {
		desktop.pairingFilter = pairingUnpaired
		desktop.availabilityFilter = availabilityMissingActive
		desktop.tagFilterKey = sharedKey
	})
	tester.Frame()
	if !tester.HasText("No active assets match these filters.") {
		t.Fatalf("no-match state is not rendered safely: %q", tester.Texts())
	}
	if _, ok := tester.AccessNamed("Clear filters"); !ok {
		t.Fatal("clear control was hidden in the no-match state")
	}
	if err := tester.Click("Clear filters"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("4 assets") {
		t.Fatalf("no-match clear did not restore SQLite rows: %q", tester.Texts())
	}
}

func TestClearFiltersEmptyRepositoryIsSafe(t *testing.T) {
	isolateConfigDir(t)
	path := filepath.Join(t.TempDir(), "empty repository")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	opened, err := repoapp.New(nil).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := LoadWorkspace(*opened)
	if err != nil {
		t.Fatal(err)
	}
	if len(workspace.Assets) != 0 {
		t.Fatal("empty SQLite fixture unexpectedly loaded assets")
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(workspaceTagFilterTestWidth), float32(workspaceTagFilterTestHeight))
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	openCatalogDrawer(t, tester)
	if !tester.HasText("0 assets") || !tester.HasText("No image assets in this repository.") {
		t.Fatalf("empty repository state is unsafe: %q", tester.Texts())
	}
	if _, ok := tester.AccessNamed("Clear filters"); ok {
		t.Fatal("clear control was visible in the empty repository with no filters")
	}
}

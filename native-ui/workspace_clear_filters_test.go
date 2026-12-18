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
	openCatalogDrawer(t, tester)
	allRows := len(desktop.workspace.Assets)
	if allRows == 0 {
		t.Fatal("SQLite fixture loaded no active asset rows")
	}

	chooseAvailabilityFilter(t, tester, availabilityMissingActive)
	chooseFloatingFilterChip(t, tester, "Tags", names["Shared"])
	choosePairingFilter(t, tester, pairingPaired)
	desktop.assetSortAction()(assetsNameDescending)
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || desktop.availabilityFilter != availabilityMissingActive ||
		!desktop.canvasDrawers.floating.tags[names["Shared"]] || desktop.assetSort != assetsNameDescending {
		t.Fatal("fixture did not establish source, tag, pairing, and sort state")
	}
	assertCatalogRowsInOrder(t, tester, "tie-a.png", "oldest.png")
	if !tester.HasText("2 assets") {
		t.Fatalf("pre-clear count missing: %q", tester.Texts())
	}
	openCatalogFilters(t, tester)
	clear, ok := tester.AccessNamed("Clear filters")
	if !ok || clear.Role != ui.RoleButton || clear.Bounds.H != 26 {
		t.Fatalf("invalid accessible Clear filters button: %+v", clear)
	}
	for _, name := range []string{"No source", "Paired", names["Shared"]} {
		chip, ok := tester.AccessByRole(ui.RoleToggleButton, name)
		// Accessibility bounds are clipped by the scroll viewport. Reveal
		// the tag before comparing its full height with the Clear control.
		if name == names["Shared"] && (!ok || chip.Bounds.H != clear.Bounds.H) {
			panel, found := tester.AccessByRole(ui.RoleDialog, "Asset filters")
			if !found {
				t.Fatal("floating filter panel is missing")
			}
			const scrollStep, scrollAttempts = 32, 8
			for range scrollAttempts {
				tester.Scroll(panel.Bounds.Center(), 0, scrollStep)
				tester.Frame()
				chip, ok = tester.AccessByRole(ui.RoleToggleButton, name)
				if ok && chip.Bounds.H == clear.Bounds.H {
					break
				}
			}
			tester.Scroll(panel.Bounds.Center(), 0, -scrollStep*scrollAttempts)
			tester.Frame()
		}
		if !ok || !chip.Checked || chip.Bounds.H != clear.Bounds.H {
			t.Fatalf("filter chip %q is not active or aligned: %+v", name, chip)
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
	if err := tester.Focus("Clear filters"); err != nil {
		_ = auditConn.Close()
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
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
	if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || len(desktop.canvasDrawers.floating.tags) != 0 {
		t.Fatalf("filters after clear = pairing %v availability %v tag %d", desktop.pairingFilter,
			desktop.availabilityFilter, len(desktop.canvasDrawers.floating.tags))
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
	openCatalogDrawer(t, tester)
	chooseFloatingFilterChip(t, tester, "Tags", names["Shared"])
	choosePairingFilter(t, tester, pairingPaired)
	clear := func() {
		t.Helper()
		openCatalogFilters(t, tester)
		if err := tester.Focus("Clear filters"); err != nil {
			t.Fatal(err)
		}
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
	}
	asset := images["tie-a.png"]
	label := assetListItemLabel(asset.ID, filepath.Base(asset.FilePath))
	clickDrawerPaletteControl(t, tester, label)
	key := canvasPosterKey{id: asset.ID}
	poster := awaitCatalogPoster(t, desktop, dispatcher, tester, key)
	pixels := snapshotTagFilterPoster(t, tester, label)
	clear()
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
	clear()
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
	clear := func() {
		t.Helper()
		openCatalogFilters(t, tester)
		if err := tester.Focus("Clear filters"); err != nil {
			t.Fatal(err)
		}
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
	}
	for _, filter := range []struct{ group, value string }{
		{"Relationships", "Paired"},
		{"Source availability", "No source"},
		{"Tags", "Shared"},
	} {
		t.Run(filter.group, func(t *testing.T) {
			chooseFloatingFilterChip(t, tester, filter.group, filter.value)
			control, ok := tester.AccessNamed("Filter assets")
			if !ok || control.Description != "Extra filters: 1" {
				t.Fatalf("single %s filter was not reflected on the trigger: %+v", filter.group, control)
			}
			clear()
			if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.currentAssetTagKey() != 0 {
				t.Fatalf("single %s clear did not reset all offered filters", filter.group)
			}
			if control, ok := tester.AccessNamed("Filter assets"); !ok || control.Description != "Active assets" {
				t.Fatalf("trigger still reports an active extra filter: %+v", control)
			}
		})
	}
	chooseFloatingFilterChip(t, tester, "Relationships", "Unpaired")
	chooseFloatingFilterChip(t, tester, "Source availability", "No source")
	chooseFloatingFilterChip(t, tester, "Tags", "Shared")
	if !tester.HasText("No active assets match these filters.") {
		t.Fatalf("no-match state is not rendered safely: %q", tester.Texts())
	}
	clear()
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

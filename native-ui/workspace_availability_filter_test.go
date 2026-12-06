package nativeui

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestAssetsAvailabilityFilterUsesLoadedSQLiteSnapshotAndComposes(t *testing.T) {
	path, images := seedChronologicalAssets(t)
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`, images["newest.png"].ID, images["tie-a.png"].ID); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	missingRows := []store.Image{images["oldest.png"], images["newest.png"]}
	for _, missing := range missingRows {
		if err := os.Remove(missing.FilePath); err != nil {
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
	tester := ui.NewTester(desktop.View, 1200, 800)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open Recent repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()

	missingSnapshot := make(map[int64]service.LibraryRow, len(missingRows))
	for _, row := range desktop.workspace.Assets {
		if row.Missing {
			missingSnapshot[row.ID] = row
		} else {
			if row.ID == images["oldest.png"].ID || row.ID == images["newest.png"].ID {
				t.Fatalf("removed source was not marked missing in the snapshot: %+v", row)
			}
		}
		if row.ID != images["oldest.png"].ID && row.ID != images["newest.png"].ID && row.Missing {
			t.Fatalf("existing source was marked missing in the snapshot: %+v", row)
		}
	}
	if len(missingSnapshot) != len(missingRows) {
		t.Fatalf("removed sources missing from opened snapshot: %#v", missingSnapshot)
	}
	if !tester.HasText("4 shown of 4 active") || !tester.HasText("Availability uses the snapshot from the last repository load.") {
		t.Fatalf("availability snapshot explanation/count missing: %q", tester.Texts())
	}
	control, ok := tester.Access("Source availability")
	if !ok || control.Value != "All active assets" || control.HasPopup != ui.PopupListBox || !control.Focusable {
		t.Fatalf("source availability control = %#v, found=%v", control, ok)
	}
	if err := tester.Click("Source availability"); err != nil {
		t.Fatal(err)
	}
	if expanded, found := tester.Access("Source availability"); !found || !expanded.Expanded {
		t.Fatalf("availability popup did not open: %#v, found=%v", expanded, found)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if closed, found := tester.Access("Source availability"); !found || closed.Expanded || desktop.availabilityFilter != availabilityAllActive {
		t.Fatalf("Escape did not dismiss availability popup: %#v, found=%v filter=%v", closed, found, desktop.availabilityFilter)
	}
	if err := tester.Click("Source availability"); err != nil {
		t.Fatal(err)
	}
	popup, found := tester.AccessByRole(ui.RoleListBox, "")
	if !found || popup.Bounds.W <= 0 || popup.Bounds.H <= 0 {
		t.Fatalf("availability popup bounds = %#v, found=%v", popup, found)
	}
	const outsideX, outsideY = float32(1100), float32(700)
	if outsideX >= popup.Bounds.X && outsideX < popup.Bounds.X+popup.Bounds.W &&
		outsideY >= popup.Bounds.Y && outsideY < popup.Bounds.Y+popup.Bounds.H {
		t.Fatalf("outside click (%v, %v) falls inside availability popup %#v", outsideX, outsideY, popup.Bounds)
	}
	tester.ClickAt(outsideX, outsideY)
	tester.Frame()
	if closed, found := tester.Access("Source availability"); !found || closed.Expanded || desktop.availabilityFilter != availabilityAllActive {
		t.Fatalf("outside click changed availability or left popup open: %#v, found=%v filter=%v", closed, found, desktop.availabilityFilter)
	}

	// Recreating the source after the repository load must not change the
	// already-loaded Missing snapshot used by this filter.
	writePNG(t, images["oldest.png"].FilePath, color.RGBA{R: 70, G: 90, B: 170, A: 255})
	selected := images["tie-a.png"]
	desktop.selectAsset(selected.ID)
	desktop.ensurePreviewBitmap()
	desktop.previewPixels.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := tester.Click("Source availability"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.availabilityFilter != availabilityMissingActive || desktop.selectedID != 0 ||
		desktop.previewStatus.Kind != previewViewIdle || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatalf("missing filter did not clear excluded selection normally: filter=%v selected=%d preview=%+v pixel=%v",
			desktop.availabilityFilter, desktop.selectedID, desktop.previewStatus, desktop.previewPixels.RGBAAt(0, 0))
	}
	if !tester.HasText("2 shown of 4 active") {
		t.Fatalf("missing-only count incorrect: %q", tester.Texts())
	}
	for _, missing := range missingRows {
		label := assetListItemLabel(missing.ID, filepath.Base(missing.FilePath))
		if _, found := tester.AccessByRole(ui.RoleButton, label); !found {
			t.Fatalf("missing-only Assets list omitted exact row %q: accessibility=%#v", label, tester.AccessAll())
		}
	}
	for name, image := range images {
		if image.ID == images["oldest.png"].ID || image.ID == images["newest.png"].ID {
			continue
		}
		label := assetListItemLabel(image.ID, name)
		if _, found := tester.AccessByRole(ui.RoleButton, label); found {
			t.Fatalf("missing-only Assets list unexpectedly included non-missing row %q", label)
		}
	}
	assertAssetNamesInOrder(t, tester, "newest.png", "oldest.png")
	for _, row := range desktop.workspace.Assets {
		if (row.ID == images["oldest.png"].ID || row.ID == images["newest.png"].ID) && !row.Missing {
			t.Fatalf("filter refreshed Missing after source recreation: %+v", row)
		}
	}
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.assetSort != assetsOldestFirst {
		t.Fatalf("Oldest first sort was not applied with Missing active: %v", desktop.assetSort)
	}
	assertAssetNamesInOrder(t, tester, "oldest.png", "newest.png")

	// Availability and pairing intersect without changing the active count.
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || !tester.HasText("2 shown of 4 active") {
		t.Fatalf("paired missing count incorrect: pairing=%v availability=%v text=%q",
			desktop.pairingFilter, desktop.availabilityFilter, tester.Texts())
	}
	assertAssetNamesInOrder(t, tester, "oldest.png", "newest.png")
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingUnpaired || !tester.HasText("0 shown of 4 active") ||
		!tester.HasText("No active assets match these filters.") {
		t.Fatalf("composed empty state incorrect: pairing=%v availability=%v text=%q",
			desktop.pairingFilter, desktop.availabilityFilter, tester.Texts())
	}

	// Selecting a visible missing row is allowed; restoring All retains it.
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	desktop.selectAsset(images["oldest.png"].ID)
	if err := tester.Click("Source availability"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != images["oldest.png"].ID || desktop.availabilityFilter != availabilityAllActive {
		t.Fatalf("restoring All did not preserve visible selection: selected=%d availability=%v", desktop.selectedID, desktop.availabilityFilter)
	}
	if !tester.HasText("4 shown of 4 active") {
		t.Fatalf("restoring All count incorrect: %q", tester.Texts())
	}
}

func TestAvailabilityFilterLifecycleRetainsFailedSwitchAndRejectsStaleAction(t *testing.T) {
	pathA, imagesA := seedChronologicalAssets(t)
	pathB, imagesB := seedChronologicalAssets(t)
	if imagesA["tie-a.png"].ID != imagesB["tie-a.png"].ID || imagesA["tie-a.png"].FilePath == imagesB["tie-a.png"].FilePath {
		t.Fatalf("fixture same-ID provenance mismatch: A=%+v B=%+v", imagesA["tie-a.png"], imagesB["tie-a.png"])
	}
	if _, err := repoapp.New(nil).Open(pathA); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	if err := tester.Click(filepath.Base(pathA)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	staleAction := desktop.availabilityFilterAction()
	staleAction(availabilityMissingActive)
	if desktop.availabilityFilter != availabilityMissingActive {
		t.Fatal("current availability action did not update the filter")
	}
	desktop.switchRecentRepository(pathB)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace.Repository.Path != pathB || desktop.availabilityFilter != availabilityAllActive {
		t.Fatalf("successful repository replacement did not reset availability: path=%q filter=%v", desktop.workspace.Repository.Path, desktop.availabilityFilter)
	}
	var rowFromB *service.LibraryRow
	for i := range desktop.workspace.Assets {
		if desktop.workspace.Assets[i].ID == imagesA["tie-a.png"].ID {
			rowFromB = &desktop.workspace.Assets[i]
			break
		}
	}
	if rowFromB == nil || rowFromB.ID != imagesB["tie-a.png"].ID || rowFromB.FilePath != imagesB["tie-a.png"].FilePath ||
		rowFromB.FilePath == imagesA["tie-a.png"].FilePath || filepath.Clean(filepath.Dir(rowFromB.FilePath)) != filepath.Clean(pathB) {
		t.Fatalf("same-ID row after switch did not preserve repository B provenance: A=%+v B=%+v", imagesA["tie-a.png"], rowFromB)
	}
	staleAction(availabilityMissingActive)
	if desktop.availabilityFilter != availabilityAllActive {
		t.Fatal("stale repository A callback changed repository B availability")
	}
	if action := desktop.availabilityFilterAction(); action != nil {
		action(availabilityMissingActive)
	}
	badPath := filepath.Join(t.TempDir(), "not-a-repository")
	if err := os.WriteFile(badPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop.switchRecentRepository(badPath)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace.Repository.Path != pathB || desktop.availabilityFilter != availabilityMissingActive {
		t.Fatalf("failed switch changed current availability: path=%q filter=%v", desktop.workspace.Repository.Path, desktop.availabilityFilter)
	}
	desktop.backToRecent()
	for desktop.loading {
		select {
		case update := <-dispatcher.updates:
			update()
		case <-time.After(3 * time.Second):
			t.Fatal("Back did not finish")
		}
	}
	if desktop.availabilityFilter != availabilityAllActive {
		t.Fatalf("Back retained availability filter %v", desktop.availabilityFilter)
	}
	staleAction(availabilityMissingActive)
	if desktop.availabilityFilter != availabilityAllActive {
		t.Fatal("stale callback changed availability after Back")
	}
	desktop.availabilityFilter = availabilityMissingActive
	desktop.Close()
	if desktop.availabilityFilter != availabilityAllActive {
		t.Fatalf("Close retained availability filter %v", desktop.availabilityFilter)
	}
}

func TestAvailabilityFilterRejectsStalePathLoadingAndClosedActions(t *testing.T) {
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: "/repo-a"}, Assets: []service.LibraryRow{{ID: 1}}}
	stalePathAction := desktop.availabilityFilterAction()
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: "/repo-b"}, Assets: []service.LibraryRow{{ID: 1}}}
	stalePathAction(availabilityMissingActive)
	if desktop.availabilityFilter != availabilityAllActive {
		t.Fatal("action from a different repository path changed availability")
	}

	loadingAction := desktop.availabilityFilterAction()
	desktop.loading = true
	loadingAction(availabilityMissingActive)
	desktop.loading = false
	if desktop.availabilityFilter != availabilityAllActive {
		t.Fatal("availability action changed state while repository loading")
	}

	closedAction := desktop.availabilityFilterAction()
	desktop.Close()
	closedAction(availabilityMissingActive)
	if desktop.availabilityFilter != availabilityAllActive {
		t.Fatal("availability action changed state after Close")
	}
}

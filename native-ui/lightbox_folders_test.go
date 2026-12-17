package nativeui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestLightboxFolderNavigationUsesFilenameOrder(t *testing.T) {
	isolateConfigDir(t)
	path := t.TempDir()
	album := filepath.Join(path, "album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(path, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	const root = "lightbox-alpha.png"
	const delta = "lightbox-delta.png"
	const epsilon = "lightbox-epsilon.png"
	const zeta = "lightbox-zeta.png"
	pixel := color.RGBA{R: 80, A: 255}
	writePNG(t, filepath.Join(path, root), pixel)
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]int64)
	for i, name := range []string{zeta, epsilon, delta} {
		// Register in reverse filename order and give Zeta the newest timestamp.
		writePNG(t, filepath.Join(album, name), pixel)
		listing, err := repo.ListDirectory("album")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range listing.Files {
			if filepath.Base(file.FilePath) != name {
				continue
			}
			ids[name] = file.ID
			if _, err := repo.DB.Exec("UPDATE images SET created_at = ? WHERE id = ?", fmt.Sprintf("2025-01-0%dT00:00:00Z", 3-i), file.ID); err != nil {
				t.Fatal(err)
			}
		}
		if ids[name] == 0 {
			t.Fatalf("folder did not register %q", name)
		}
	}
	listing, err := repo.ListDirectory("")
	if err != nil || len(listing.Files) != 1 {
		t.Fatalf("root fixture: %+v (%v)", listing, err)
	}
	ids[root] = listing.Files[0].ID
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	// Open the workspace before creating the next file.
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	awaitFolder := func(displayed string) {
		t.Helper()
		timer := time.NewTimer(4 * time.Second)
		defer timer.Stop()
		for !slices.Contains(tester.Texts(), displayed) {
			select {
			case update := <-dispatcher.updates:
				update()
				tester.Frame()
			case <-timer.C:
				t.Fatalf("folder text %q missing: %q", displayed, tester.Texts())
			}
		}
	}
	row := func(name string, want bool) ui.AccessInfo {
		t.Helper()
		got, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(ids[name], name))
		if found != want {
			t.Fatalf("asset %q visible = %t, want %t: %q", name, found, want, tester.Texts())
		}
		return got
	}

	writePNG(t, filepath.Join(path, "empty", "newly-added.png"), pixel)
	openCatalogDrawer(t, tester)
	loadFolder := func(path, displayed string) {
		t.Helper()
		desktop.runOnUI(func() { desktop.changeAssetFolderOnUI(path) })
		awaitCreateFolderParent(t, desktop, dispatcher, tester)
		awaitFolder(displayed)
	}
	loadFolder("", root)
	row(root, true)
	row(delta, false)
	loadFolder("album", delta)
	if !(row(zeta, true).Bounds.Y < row(epsilon, true).Bounds.Y && row(epsilon, true).Bounds.Y < row(delta, true).Bounds.Y) {
		t.Fatal("folder list did not use recency independently of carousel order")
	}
	row(root, false)
	if _, found := tester.AccessNamed("Asset sort"); found {
		t.Fatal("the All assets sort control remained visible in folder view")
	}

	label := assetListItemLabel(ids[delta], delta)
	click(label)
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{ids[delta]}) || desktop.lightbox != nil {
		t.Fatal("single click did not select without opening a preview")
	}
	if bounds, found := tester.Find(label); found {
		tester.ClickCount(bounds.Center(), 2)
		tester.Frame()
	} else {
		t.Fatalf("missing double-click option %q", label)
	}
	if _, found := tester.AccessByRole(ui.RoleDialog, "Image preview"); !found {
		t.Fatal("folder row double click did not open the preview")
	}
	assertSlide := func(name string) {
		t.Helper()
		if desktop.lightbox == nil || desktop.lightbox.position.id != ids[name] ||
			!slices.Contains(tester.Texts(), name) {
			t.Fatalf("expected slide %q: %q", name, tester.Texts())
		}
	}
	assertSlide(delta)
	click("Show info panel")
	for _, name := range []string{epsilon, zeta, delta} {
		click("Next image")
		assertSlide(name)
	}
	click("Previous image")
	assertSlide(zeta)
	click("Close preview")
	if _, found := tester.AccessByRole(ui.RoleDialog, "Image preview"); found {
		t.Fatal("Close did not dismiss the folder preview")
	}
	row(zeta, true)
	row(root, false)

	loadFolder("", root)
	row(root, true)
	loadFolder("empty", "newly-added.png")
	desktop.runOnUI(func() { desktop.resetAssetFolderOnUI() })
	tester.Frame()
	row(root, true)
	row(delta, true)
}

func TestLightboxFolderRescanRefreshesCurrentFolder(t *testing.T) {
	isolateConfigDir(t)
	path := t.TempDir()
	album := filepath.Join(path, "album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	const first = "a-added.png"
	const keep = "b-kept.png"
	const removed = "c-removed.png"
	pixel := color.RGBA{R: 80, A: 255}
	writePNG(t, filepath.Join(album, keep), pixel)
	writePNG(t, filepath.Join(album, removed), pixel)

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()

	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	awaitFolder := func(want string) *assetFolderView {
		t.Helper()
		for desktop.assetFolder != nil && desktop.assetFolder.pending {
			awaitUpdate(t, dispatcher)()
			tester.Frame()
		}
		folder := desktop.assetFolder
		if folder == nil || folder.failed || folder.path != want {
			t.Fatalf("folder = %+v; want loaded %q", folder, want)
		}
		return folder
	}
	openCatalogDrawer(t, tester)
	desktop.runOnUI(func() { desktop.changeAssetFolderOnUI("album") })
	oldFolder := awaitFolder("album")
	var keptID int64
	for _, row := range oldFolder.rows {
		if row.FileName == keep {
			keptID = row.ID
		}
	}
	if keptID == 0 || len(oldFolder.rows) != 2 {
		t.Fatalf("initial album rows = %+v", oldFolder.rows)
	}
	keepLabel := assetListItemLabel(keptID, keep)
	click(keepLabel)

	writePNG(t, filepath.Join(album, first), pixel)
	if err := os.Remove(filepath.Join(album, removed)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(album, "new-subfolder"), 0o755); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	click("Repository")
	scrollRepositoryActions(t, tester)
	click("Rescan repository")
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if !tester.HasText("Repository rescanned.") {
		t.Fatalf("missing success feedback: %q", tester.Texts())
	}
	refreshed := awaitFolder("album")
	click("Close settings")
	keptRow, found := tester.AccessByRole(ui.RoleButton, keepLabel)
	if refreshed == oldFolder || !tester.HasText(first) || tester.HasText(removed) ||
		!slices.Contains(refreshed.dirs, "new-subfolder") || !found || !keptRow.Checked {
		t.Fatalf("rescan did not refresh album contents and retain the selected row: %q", tester.Texts())
	}
	openSelectedFolderPreview(t, desktop, dispatcher, tester)
	if _, found := tester.AccessByRole(ui.RoleDialog, "Image preview"); !found || desktop.lightbox.position.id != keptID {
		t.Fatalf("rescan lost the selected slide: %q", tester.Texts())
	}
	click("Next image")
	if !tester.HasText(first) || desktop.lightbox.position.id == keptID {
		t.Fatalf("carousel did not wrap to the new filename: %q", tester.Texts())
	}
	click("Next image")
	if desktop.lightbox.position.id != keptID {
		t.Fatalf("carousel retained a removed slide: %q", tester.Texts())
	}
}
